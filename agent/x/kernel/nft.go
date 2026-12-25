package kernel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const nftTable = "qingzhou_kernel"

// nftRunner executes `nft` with a script on stdin (or arguments). It is a
// variable so tests can capture scripts without root.
var nftRunner = func(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "nft", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return out, fmt.Errorf("nft: %s", msg)
	}
	return out, nil
}

// errNftDenied: nft is installed but the agent may not use it, as in
// unprivileged LXC/OpenVZ containers. Permissions do not change while the
// agent runs, so this is probed once.
var errNftDenied = errors.New("本机没有 nftables 权限（常见于 LXC、OpenVZ 等容器），无法使用流量统计、入站白名单和端口跳跃")

var nftProbe struct {
	sync.Mutex
	denied bool
	ok     bool
}

var nftAvailable = func() error {
	if _, err := exec.LookPath("nft"); err != nil {
		return err
	}
	return probeNftPermission(nftRunner)
}

// probeNftPermission lists the tables once to tell a usable nft from one the
// kernel refuses. Only a definite answer is cached; a timeout is retried.
func probeNftPermission(run func(ctx context.Context, stdin string, args ...string) ([]byte, error)) error {
	nftProbe.Lock()
	defer nftProbe.Unlock()
	switch {
	case nftProbe.denied:
		return errNftDenied
	case nftProbe.ok:
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := run(ctx, "", "list", "tables")
	if err == nil {
		nftProbe.ok = true
		return nil
	}
	if nftPermissionError(err) {
		nftProbe.denied = true
		return errNftDenied
	}
	return nil // some other failure: let the real call report it
}

func nftPermissionError(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"operation not permitted", "permission denied", "you must be root"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// nftUnavailableText explains why nftables cannot be used.
func nftUnavailableText(err error) string {
	if errors.Is(err, errNftDenied) {
		return errNftDenied.Error()
	}
	return "未安装 nftables，无法统计流量"
}

type counterRule struct {
	InboundID int64
	Port      int
	Proto     string
}

func (c counterRule) name(dir string) string {
	return fmt.Sprintf("%s_%d_%s", dir, c.InboundID, c.Proto)
}

// expandPorts turns inbound ports into one rule per L4 protocol, sorted so
// the generated ruleset (and its signature) is stable.
func expandPorts(ports []Port) []counterRule {
	seen := make(map[counterRule]struct{})
	var rules []counterRule
	for _, p := range ports {
		for _, proto := range strings.Split(p.Network, ",") {
			proto = strings.TrimSpace(proto)
			if proto != "tcp" && proto != "udp" {
				continue
			}
			r := counterRule{InboundID: p.InboundID, Port: p.Port, Proto: proto}
			if _, ok := seen[r]; ok {
				continue
			}
			seen[r] = struct{}{}
			rules = append(rules, r)
		}
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].InboundID != rules[j].InboundID {
			return rules[i].InboundID < rules[j].InboundID
		}
		return rules[i].Proto < rules[j].Proto
	})
	return rules
}

// Users' connections carry the socket mark userMarkBase|id (set by the
// panel-rendered kernel config). Packets out with it are the user's upload;
// the mark is copied to the connection so packets coming back count as the
// download.
const (
	userMarkBase = 0x46560000
	userMarkMax  = 0xffff
)

func userCounterName(dir string, id int64) string { return fmt.Sprintf("u%s_%d", dir, id) }

func sortedUsers(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && id <= userMarkMax && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// hopRule redirects a UDP port range to an inbound port (port hopping).
type hopRule struct {
	From, To, Port int
}

func expandHops(ports []Port) []hopRule {
	var hops []hopRule
	for _, p := range ports {
		if p.HopFrom > 0 && p.HopTo > p.HopFrom {
			hops = append(hops, hopRule{From: p.HopFrom, To: p.HopTo, Port: p.Port})
		}
	}
	sort.Slice(hops, func(i, j int) bool { return hops[i].From < hops[j].From })
	return hops
}

// allowGuard is the source whitelist of one inbound, split by family.
type allowGuard struct {
	v4, v6 []string
}

// expandGuards collects the whitelists keyed by inbound. Entries were
// validated as CIDRs; they are re-rendered from the parsed form so nothing
// but an address can reach the nft script.
func expandGuards(ports []Port) map[int64]allowGuard {
	guards := make(map[int64]allowGuard)
	for _, p := range ports {
		if p.Allow == nil {
			continue
		}
		g := guards[p.InboundID]
		for _, c := range p.Allow {
			_, ipnet, err := net.ParseCIDR(c)
			if err != nil {
				continue
			}
			if ipnet.IP.To4() != nil {
				g.v4 = append(g.v4, ipnet.String())
			} else {
				g.v6 = append(g.v6, ipnet.String())
			}
		}
		sort.Strings(g.v4)
		sort.Strings(g.v6)
		guards[p.InboundID] = g
	}
	return guards
}

func writeSet(b *strings.Builder, name, typ string, elems []string) {
	fmt.Fprintf(b, "\tset %s {\n\t\ttype %s\n\t\tflags interval\n\t\tauto-merge\n", name, typ)
	if len(elems) > 0 {
		fmt.Fprintf(b, "\t\telements = { %s }\n", strings.Join(elems, ", "))
	}
	b.WriteString("\t}\n")
}

// nftScript builds the atomic ruleset. Chains have policy accept and only
// count, except that a port with a whitelist drops packets from sources not
// on it (only that port; nothing else on the host is affected).
//
// Hop ranges are redirected before filtering, so counters and whitelists see
// the inbound port. Only traffic addressed to this host is redirected; the
// output hook covers clients running on the node itself.
//
// start gives counters the value to go on from.
func nftScript(rules []counterRule, guards map[int64]allowGuard, hops []hopRule, users []int64, start map[string]int64) string {
	var b strings.Builder
	counter := func(name string) {
		if bytes := start[name]; bytes > 0 {
			fmt.Fprintf(&b, "\tcounter %s { packets 0 bytes %d }\n", name, bytes)
			return
		}
		fmt.Fprintf(&b, "\tcounter %s {}\n", name)
	}
	fmt.Fprintf(&b, "table inet %s {}\n", nftTable)
	fmt.Fprintf(&b, "delete table inet %s\n", nftTable)
	if len(rules) == 0 && len(users) == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "table inet %s {\n", nftTable)
	for _, r := range rules {
		counter(r.name("in"))
		counter(r.name("out"))
	}
	for _, id := range users {
		counter(userCounterName("up", id))
		counter(userCounterName("down", id))
	}
	guarded := make([]int64, 0, len(guards))
	for id := range guards {
		guarded = append(guarded, id)
	}
	sort.Slice(guarded, func(i, j int) bool { return guarded[i] < guarded[j] })
	for _, id := range guarded {
		writeSet(&b, fmt.Sprintf("allow4_%d", id), "ipv4_addr", guards[id].v4)
		writeSet(&b, fmt.Sprintf("allow6_%d", id), "ipv6_addr", guards[id].v6)
	}
	b.WriteString("\tchain input {\n\t\ttype filter hook input priority -150; policy accept;\n")
	for _, r := range rules {
		if _, ok := guards[r.InboundID]; !ok {
			continue
		}
		fmt.Fprintf(&b, "\t\tmeta nfproto ipv4 %s dport %d ip saddr != @allow4_%d drop\n", r.Proto, r.Port, r.InboundID)
		fmt.Fprintf(&b, "\t\tmeta nfproto ipv6 %s dport %d ip6 saddr != @allow6_%d drop\n", r.Proto, r.Port, r.InboundID)
	}
	for _, r := range rules {
		fmt.Fprintf(&b, "\t\t%s dport %d counter name %s\n", r.Proto, r.Port, r.name("in"))
	}
	// Answers are downloads, and so is what a peer sends that spoke first, as in
	// calls and games. The upload to an exit on the same server passes here as
	// well: it goes the way of the first packet and has the mark of its socket.
	for _, id := range users {
		fmt.Fprintf(&b, "\t\tct direction reply ct mark 0x%08x counter name %s\n", userMarkBase|id, userCounterName("down", id))
		fmt.Fprintf(&b, "\t\tct direction original meta mark != 0x%08[1]x ct mark 0x%08[1]x counter name %[2]s\n", userMarkBase|id, userCounterName("down", id))
	}
	b.WriteString("\t}\n\tchain output {\n\t\ttype filter hook output priority -150; policy accept;\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "\t\t%s sport %d counter name %s\n", r.Proto, r.Port, r.name("out"))
	}
	for _, id := range users {
		fmt.Fprintf(&b, "\t\tmeta mark 0x%08x ct mark set meta mark counter name %s\n", userMarkBase|id, userCounterName("up", id))
	}
	b.WriteString("\t}\n")
	if len(hops) > 0 {
		for _, hook := range []string{"prerouting", "output"} {
			fmt.Fprintf(&b, "\tchain hop_%s {\n\t\ttype nat hook %s priority -100; policy accept;\n", hook, hook)
			for _, h := range hops {
				fmt.Fprintf(&b, "\t\tfib daddr type local udp dport %d-%d redirect to :%d\n", h.From, h.To, h.Port)
			}
			b.WriteString("\t}\n")
		}
	}
	b.WriteString("}\n")
	return b.String()
}

type nftState struct {
	Table     string `json:"table,omitempty"`
	Signature string `json:"signature"`
	Epoch     string `json:"epoch"`
	// Retired holds the last value of counters that left the table. They are
	// still reported: what a member used right before being taken off would be
	// lost otherwise. A counter that comes back goes on from there.
	Retired map[string]int64 `json:"retired,omitempty"`
}

// nftCounters owns the Qingzhou kernel table. Every change of a member or an
// entry rebuilds the table; the counters go on in the new one. The epoch
// changes when they start from zero (after a reboot), so the panel knows.
type nftCounters struct {
	mu        sync.Mutex
	statePath string
	state     nftState
	lastErr   string
}

func newNftCounters(baseDir string) *nftCounters {
	n := &nftCounters{statePath: filepath.Join(baseDir, "nft.json"), state: nftState{Table: nftTable}}
	if b, err := os.ReadFile(n.statePath); err == nil {
		var state nftState
		if json.Unmarshal(b, &state) == nil && state.Table == nftTable {
			n.state = state
		}
	}
	return n
}

// Listings use nft's text output: older nft builds (1.0.6 in Debian bookworm
// images) can segfault printing JSON on newer kernels, and some lack JSON.
func nftTableExists(ctx context.Context) (bool, error) {
	out, err := nftRunner(ctx, "", "list", "tables")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "table" || fields[1] != "inet" {
			continue
		}
		if strings.Trim(fields[2], `"`) == nftTable {
			return true, nil
		}
	}
	return false, nil
}

func (n *nftCounters) removeTables() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if nftAvailable() != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exists, err := nftTableExists(ctx)
	if err != nil {
		return err
	}
	if exists {
		if _, err := nftRunner(ctx, "", "delete", "table", "inet", nftTable); err != nil {
			return err
		}
	}
	n.state = nftState{Table: nftTable}
	_ = os.Remove(n.statePath)
	return nil
}

func (n *nftCounters) sync(ports []Port, users []int64) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := nftAvailable(); err != nil {
		n.lastErr = nftUnavailableText(err)
		if errors.Is(err, errNftDenied) {
			return err
		}
		return fmt.Errorf("未安装 nftables: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exists, err := nftTableExists(ctx)
	if err != nil {
		n.lastErr = err.Error()
		return err
	}
	rules := expandPorts(ports)
	users = sortedUsers(users)
	script := func(start map[string]int64) string {
		return nftScript(rules, expandGuards(ports), expandHops(ports), users, start)
	}
	sig := hashString(script(nil))

	if sig == n.state.Signature && ((len(rules) == 0 && len(users) == 0) || exists) {
		n.lastErr = ""
		return nil
	}
	state := nftState{Table: nftTable, Signature: sig, Epoch: newEpoch()}
	var values map[string]int64
	switch {
	case n.state.Epoch == "":
	case exists:
		if current, err := n.values(ctx); err == nil {
			state.Epoch, values = n.state.Epoch, current
		}
	case n.state.Signature == nothingToCount:
		// The last entry was taken away, and the table with it.
		state.Epoch, values = n.state.Epoch, maps.Clone(n.state.Retired)
	}
	if _, err := nftRunner(ctx, script(values), "-f", "-"); err != nil {
		n.lastErr = err.Error()
		return err
	}
	n.lastErr = ""
	for _, r := range rules {
		delete(values, r.name("in"))
		delete(values, r.name("out"))
	}
	for _, id := range users {
		delete(values, userCounterName("up", id))
		delete(values, userCounterName("down", id))
	}
	state.Retired = values
	n.state = state
	if b, err := json.Marshal(n.state); err == nil {
		_ = writeFileAtomic(n.statePath, b, 0o600)
	}
	return nil
}

// nothingToCount signs the state without an entry, for which there is no table.
var nothingToCount = hashString(nftScript(nil, nil, nil, nil, nil))

// retired returns what the counters held when the last entry was taken away.
func (n *nftCounters) retired() ([]Counter, []UserCounter, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.state.Retired) == 0 {
		return nil, nil, ""
	}
	counters, users := sortCounters(n.state.Retired)
	return counters, users, n.state.Epoch
}

// read returns the current counters together with the epoch they belong to.
func (n *nftCounters) read() ([]Counter, []UserCounter, string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := nftAvailable(); err != nil {
		return nil, nil, "", errors.New(nftUnavailableText(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	values, err := n.values(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	counters, users := sortCounters(values)
	return counters, users, n.state.Epoch, nil
}

// tableGone tells for sure that the table does not exist.
func (n *nftCounters) tableGone() bool {
	if nftAvailable() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exists, err := nftTableExists(ctx)
	return err == nil && !exists
}

// values returns every counter of the current epoch by name, with those that
// left the table.
func (n *nftCounters) values(ctx context.Context) (map[string]int64, error) {
	out, err := nftRunner(ctx, "", "list", "counters", "table", "inet", nftTable)
	if err != nil {
		return nil, err
	}
	values, err := parseCounters(out)
	if err != nil {
		return nil, err
	}
	for name, bytes := range n.state.Retired {
		if _, ok := values[name]; !ok {
			values[name] = bytes
		}
	}
	return values, nil
}

type nftCounterValue struct {
	table, name string
	bytes       int64
}

// parseCounterListing reads `nft list counters` text:
//
//	table inet qingzhou_kernel {
//		counter in_7_tcp {
//			packets 3 bytes 1200
//		}
//	}
func parseCounterListing(raw []byte) ([]nftCounterValue, error) {
	var values []nftCounterValue
	var table, counter string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case fields[0] == "table" && len(fields) >= 3:
			table, counter = strings.Trim(fields[2], `"`), ""
		case fields[0] == "counter" && len(fields) >= 2 && fields[1] != "{":
			counter = strings.Trim(fields[1], `"`)
		case fields[0] == "}":
			counter = ""
		case counter != "":
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] != "bytes" {
					continue
				}
				bytes, err := strconv.ParseInt(fields[i+1], 10, 64)
				if err != nil {
					return nil, fmt.Errorf("解析 nft 计数失败: %q", strings.TrimSpace(line))
				}
				values = append(values, nftCounterValue{table: table, name: counter, bytes: bytes})
				counter = ""
				break
			}
		}
	}
	return values, nil
}

// parseCounters returns the listed counters of the Qingzhou table by name.
func parseCounters(raw []byte) (map[string]int64, error) {
	listed, err := parseCounterListing(raw)
	if err != nil {
		return nil, err
	}
	values := make(map[string]int64, len(listed))
	for _, c := range listed {
		if c.table == nftTable {
			values[c.name] = c.bytes
		}
	}
	return values, nil
}

// sortCounters tells the entries' counters from the members' by their names.
func sortCounters(values map[string]int64) ([]Counter, []UserCounter) {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var counters []Counter
	var users []UserCounter
	for _, name := range names {
		parts := strings.Split(name, "_")
		if len(parts) == 2 && (parts[0] == "uup" || parts[0] == "udown") {
			if id, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
				users = append(users, UserCounter{ID: id, Dir: parts[0][1:], Bytes: values[name]})
			}
			continue
		}
		if len(parts) != 3 || (parts[0] != "in" && parts[0] != "out") {
			continue
		}
		id, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			continue
		}
		counters = append(counters, Counter{InboundID: id, Proto: parts[2], Dir: parts[0], Bytes: values[name]})
	}
	return counters, users
}

func newEpoch() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
