package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A restart of Xray cuts the connections of everybody on the server. Members
// come and go all the time (a new one, a quota used up, a new link), so a
// running Xray gets such changes over its control interface instead and only
// those concerned notice. Whatever cannot be changed this way, or fails on the
// way, falls back to the restart.
//
// The interface has no password. It listens on a socket file that only root
// can open, not on a port.
const (
	xrayAPITag    = "qz-api"
	xrayAPISocket = "api.sock"
	// A socket path has room for 107 characters.
	xrayAPISocketMax = 100
	xrayAPITimeout   = 5 * time.Second
)

var errXrayRestart = errors.New("restart needed")

func xraySocket(runDir string) string { return filepath.Join(runDir, xrayAPISocket) }

// xrayListens tells whether Xray can listen on the socket file. It is a
// variable for the tests.
var xrayListens = func(socket string) bool {
	return runtime.GOOS == "linux" && len(socket) <= xrayAPISocketMax
}

// xrayReady returns the socket if the configuration in runDir has it.
func xrayReady(runDir string) string {
	raw, err := os.ReadFile(filepath.Join(runDir, "config.json"))
	if socket := xraySocket(runDir); err == nil && strings.Contains(string(raw), socket) {
		return socket
	}
	return ""
}

// Every day at this hour of the server's clock Xray reads its lists again,
// without letting go of anybody. The agent looks for new ones shortly before.
const (
	xrayRereadHour = 5
	xrayReread     = "0 5 * * *"
)

// xrayFixFile adds the control interface to the panel's configuration, and the
// time to read the lists again.
func xrayFixFile(runDir, name, content string) string {
	socket := xraySocket(runDir)
	if name != "config.json" || !xrayListens(socket) {
		return content
	}
	cfg, err := decodeObject([]byte(content))
	if err != nil || cfg["api"] != nil {
		return content
	}
	inbounds, _ := cfg["inbounds"].([]any)
	outbounds, _ := cfg["outbounds"].([]any)
	if len(inbounds) == 0 || len(outbounds) == 0 {
		return content
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
	}
	rules, _ := routing["rules"].([]any)
	entry := xrayAPITag + "-in"
	rules = append([]any{map[string]any{"type": "field", "inboundTag": []any{entry}, "outboundTag": xrayAPITag}}, rules...)
	routing["rules"] = nameRules(rules)
	cfg["routing"] = routing
	if cfg["geodata"] == nil {
		cfg["geodata"] = map[string]any{"cron": xrayReread}
	}
	cfg["api"] = map[string]any{"tag": xrayAPITag, "services": []any{"HandlerService", "RoutingService"}}
	cfg["inbounds"] = append(inbounds, map[string]any{
		"tag": entry, "listen": socket + ",0600", "protocol": "dokodemo-door", "settings": map[string]any{"address": "127.0.0.1"},
	})
	out, err := json.Marshal(cfg)
	if err != nil {
		return content
	}
	return string(out)
}

// nameRules names every rule after the list it belongs to. By its name a rule
// can be taken out of a running Xray, so one list can follow on another
// without a moment in between (see xrayAPI.replaceRules).
func nameRules(rules []any) []any {
	raw, err := json.Marshal(rules)
	if err != nil {
		return rules
	}
	list := hashString(string(raw))[:12]
	out := make([]any, len(rules))
	for i, r := range rules {
		rule, ok := r.(object)
		if !ok {
			return rules
		}
		named := without(rule)
		named["ruleTag"] = fmt.Sprintf("qz-%s-%d", list, i)
		out[i] = named
	}
	return out
}

func ruleNames(rules []any) []string {
	names := make([]string, 0, len(rules))
	for _, r := range rules {
		rule, _ := r.(object)
		if name, _ := rule["ruleTag"].(string); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func decodeObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // marks and ports stay as they are written
	var out map[string]any
	return out, dec.Decode(&out)
}

type object = map[string]any

// xrayEntry is a change of one inbound.
type xrayEntry struct {
	tag  string
	port string
	// add and remove are members; without them the whole inbound changes.
	add    []any
	remove []string
	old    object // nil: new
	new    object // nil: gone
}

func (e xrayEntry) whole() bool { return e.add == nil && e.remove == nil }

// xrayChange leads from one configuration to another.
type xrayChange struct {
	entries   []xrayEntry
	exits     []object // new or changed outbounds
	dropExits []string // outbounds that are gone or change
	rules     []any    // the new list, when it changed
	oldRules  []string // the names of the one it replaces
	newRules  bool
	// moved are members who stay, but whose traffic goes another way now.
	moved []string
}

func (c xrayChange) empty() bool {
	return len(c.entries) == 0 && len(c.exits) == 0 && len(c.dropExits) == 0 && !c.newRules
}

// xrayDiff compares two configurations. ok is false when the step between them
// takes a restart.
func xrayDiff(before, after []byte) (change xrayChange, ok bool) {
	a, errA := decodeObject(before)
	b, errB := decodeObject(after)
	if errA != nil || errB != nil || b["api"] == nil {
		return change, false
	}
	entriesA, okA := byTag(a["inbounds"])
	entriesB, okB := byTag(b["inbounds"])
	exitsA, okC := byTag(a["outbounds"])
	exitsB, okD := byTag(b["outbounds"])
	if !okA || !okB || !okC || !okD || len(exitsA) == 0 || len(exitsB) == 0 {
		return change, false
	}
	// Unmatched traffic takes the first outbound of the start.
	if !reflect.DeepEqual(exitsA[0], exitsB[0]) {
		return change, false
	}
	routeA, _ := a["routing"].(object)
	routeB, _ := b["routing"].(object)
	if !reflect.DeepEqual(without(a, "inbounds", "outbounds", "routing"), without(b, "inbounds", "outbounds", "routing")) ||
		!reflect.DeepEqual(without(routeA, "rules"), without(routeB, "rules")) {
		return change, false
	}
	if !reflect.DeepEqual(routeA["rules"], routeB["rules"]) {
		old, _ := routeA["rules"].([]any)
		change.rules, _ = routeB["rules"].([]any)
		change.oldRules = ruleNames(old)
		change.newRules = true
		if len(change.oldRules) != len(old) || len(ruleNames(change.rules)) != len(change.rules) {
			return change, false // rules without a name cannot follow on each other
		}
	}
	for _, exit := range exitsB {
		old := find(exitsA, tagOf(exit))
		if reflect.DeepEqual(old, exit) {
			continue
		}
		if old != nil {
			change.dropExits = append(change.dropExits, tagOf(exit))
		}
		change.exits = append(change.exits, exit)
	}
	for _, exit := range exitsA {
		if find(exitsB, tagOf(exit)) == nil {
			change.dropExits = append(change.dropExits, tagOf(exit))
		}
	}
	for _, entry := range entriesA {
		if next := find(entriesB, tagOf(entry)); next == nil {
			change.entries = append(change.entries, xrayEntry{tag: tagOf(entry), port: portOf(entry), old: entry})
		} else if !reflect.DeepEqual(entry, next) {
			change.entries = append(change.entries, entryChange(entry, next))
		}
	}
	for _, entry := range entriesB {
		if find(entriesA, tagOf(entry)) == nil {
			change.entries = append(change.entries, xrayEntry{tag: tagOf(entry), port: portOf(entry), new: entry})
		}
	}
	change.moved = movedMembers(a, b, entriesA, entriesB)
	return change, true
}

// movedMembers lists who is on an entry before and after while the rules for
// them, or the exits these lead to, have changed. What they have open would
// keep going the old way: past a new block, or out of the wrong country.
func movedMembers(a, b object, entriesA, entriesB []object) []string {
	wayA, wayB := ways(a), ways(b)
	var moved []string
	for _, entry := range entriesA {
		next := find(entriesB, tagOf(entry))
		if next == nil {
			continue
		}
		settingsA, _ := entry["settings"].(object)
		settingsB, _ := next["settings"].(object)
		namedA, _, _ := members(settingsA["clients"])
		namedB, _, _ := members(settingsB["clients"])
		for _, name := range sortedKeys(namedA) {
			if namedB[name] != nil && !slices.Contains(moved, name) && wayA(tagOf(entry), name) != wayB(tagOf(entry), name) {
				moved = append(moved, name)
			}
		}
	}
	return moved
}

// ways returns a function that spells out the way a member's traffic takes
// from an entry: the rules that apply, in order, with the exits themselves in
// place of their names.
func ways(cfg object) func(entry, member string) string {
	exits, _ := byTag(cfg["outbounds"])
	spelled := make(map[string]string, len(exits))
	for _, exit := range exits {
		raw, _ := json.Marshal(without(exit, "tag"))
		spelled[tagOf(exit)] = string(raw)
	}
	type rule struct {
		entries, members []string
		text             string
	}
	routing, _ := cfg["routing"].(object)
	list, _ := routing["rules"].([]any)
	rules := make([]rule, 0, len(list))
	for _, r := range list {
		o, _ := r.(object)
		raw, _ := json.Marshal(without(o, "inboundTag", "user", "outboundTag", "ruleTag"))
		exit, _ := o["outboundTag"].(string)
		rules = append(rules, rule{texts(o["inboundTag"]), texts(o["user"]), string(raw) + spelled[exit]})
	}
	return func(entry, member string) string {
		var b strings.Builder
		for _, r := range rules {
			if (len(r.entries) == 0 || slices.Contains(r.entries, entry)) && (len(r.members) == 0 || slices.Contains(r.members, member)) {
				b.WriteString(r.text)
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
}

func texts(list any) []string {
	items, _ := list.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// entryChange tells a change of members, whose names the panel knows, from one
// of the inbound itself.
func entryChange(old, next object) xrayEntry {
	e := xrayEntry{tag: tagOf(old), port: portOf(old), old: old, new: next}
	switch old["protocol"] {
	case "vless", "vmess", "trojan":
	default:
		return e
	}
	settingsA, _ := old["settings"].(object)
	settingsB, _ := next["settings"].(object)
	if !reflect.DeepEqual(without(old, "settings"), without(next, "settings")) ||
		!reflect.DeepEqual(without(settingsA, "clients"), without(settingsB, "clients")) {
		return e
	}
	namedA, restA, okA := members(settingsA["clients"])
	namedB, restB, okB := members(settingsB["clients"])
	if !okA || !okB || !reflect.DeepEqual(restA, restB) {
		return e
	}
	e.add, e.remove = []any{}, []string{}
	for _, name := range sortedKeys(namedA) {
		if !reflect.DeepEqual(namedA[name], namedB[name]) {
			e.remove = append(e.remove, name)
		}
	}
	for _, name := range sortedKeys(namedB) {
		if !reflect.DeepEqual(namedA[name], namedB[name]) {
			e.add = append(e.add, namedB[name])
		}
	}
	return e
}

// members sorts clients into those with a name and the owner's, without one.
func members(list any) (named map[string]any, rest []any, ok bool) {
	clients, _ := list.([]any)
	named = make(map[string]any, len(clients))
	for _, c := range clients {
		client, _ := c.(object)
		name, _ := client["email"].(string)
		if name == "" {
			rest = append(rest, c)
			continue
		}
		if named[name] != nil {
			return nil, nil, false
		}
		named[name] = c
	}
	return named, rest, true
}

func byTag(list any) ([]object, bool) {
	items, _ := list.([]any)
	out := make([]object, 0, len(items))
	for _, item := range items {
		o, _ := item.(object)
		if tag := tagOf(o); tag == "" || find(out, tag) != nil {
			return nil, false
		}
		out = append(out, o)
	}
	return out, true
}

func tagOf(o object) string { tag, _ := o["tag"].(string); return tag }

func portOf(o object) string {
	if port, ok := o["port"].(json.Number); ok {
		return port.String()
	}
	return ""
}

func find(list []object, tag string) object {
	for _, o := range list {
		if tagOf(o) == tag {
			return o
		}
	}
	return nil
}

func without(o object, keys ...string) object {
	out := make(object, len(o))
	for k, v := range o {
		if !slices.Contains(keys, k) {
			out[k] = v
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// xrayAPI calls the control interface with the kernel's own commands.
type xrayAPI struct {
	bin, socket, dir string
}

func (a xrayAPI) call(command string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), xrayAPITimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, a.bin, append([]string{"api", command, "--server=unix://" + a.socket}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %v %s", command, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// send calls a command that reads a piece of configuration.
func (a xrayAPI) send(command string, cfg object, flags ...string) (string, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	path := filepath.Join(a.dir, command+".json")
	if err := writeFileAtomic(path, raw, 0o600); err != nil {
		return "", err
	}
	return a.call(command, append(flags, path)...)
}

// Commands about members succeed even when they changed nobody; they print
// how many it were.
var xrayMembersDone = regexp.MustCompile(`(?:Added|Removed) (\d+) user\(s\) in total`)

func expectMembers(out string, err error, want int) error {
	if err != nil {
		return err
	}
	if m := xrayMembersDone.FindStringSubmatch(out); m == nil || m[1] != strconv.Itoa(want) {
		return fmt.Errorf("want %d members: %s", want, strings.TrimSpace(out))
	}
	return nil
}

// apply carries the change out: new exits and rules first, so that a member
// who is let in has them.
func (a xrayAPI) apply(c xrayChange) error {
	var replaced, gone []string
	for _, tag := range c.dropExits {
		if find(c.exits, tag) != nil {
			replaced = append(replaced, tag)
		} else {
			gone = append(gone, tag)
		}
	}
	if len(replaced) > 0 {
		if _, err := a.call("rmo", replaced...); err != nil {
			return err
		}
	}
	if len(c.exits) > 0 {
		if _, err := a.send("ado", object{"outbounds": c.exits}); err != nil {
			return err
		}
	}
	for _, e := range c.entries {
		if e.whole() && e.old != nil {
			if _, err := a.call("rmi", e.tag); err != nil {
				return err
			}
			if err := cutSockets("sport = :" + e.port); err != nil {
				return err
			}
		}
		if len(e.remove) > 0 {
			out, err := a.call("rmu", append([]string{"-tag=" + e.tag}, e.remove...)...)
			if err := expectMembers(out, err, len(e.remove)); err != nil {
				return err
			}
		}
	}
	if c.newRules {
		if err := a.replaceRules(c.oldRules, c.rules); err != nil {
			return err
		}
	}
	for _, e := range c.entries {
		if e.whole() && e.new != nil {
			if _, err := a.send("adi", object{"inbounds": []any{e.new}}); err != nil {
				return err
			}
		}
		if len(e.add) > 0 {
			entry := without(e.new)
			settings, _ := e.new["settings"].(object)
			entry["settings"] = without(settings, "clients")
			entry["settings"].(object)["clients"] = e.add
			out, err := a.send("adu", object{"inbounds": []any{entry}})
			if err := expectMembers(out, err, len(e.add)); err != nil {
				return err
			}
		}
	}
	if len(gone) > 0 {
		if _, err := a.call("rmo", gone...); err != nil {
			return err
		}
	}
	return a.check(c)
}

// replaceRules lets the new list follow on the old one. Replacing the list in
// one call empties it first: a connection that starts right then finds no rule
// and leaves by the default exit, past every block and in the wrong country.
// So the new rules go behind the old ones, which are then taken out from the
// last to the first. At any moment a connection is judged by the old list or,
// where that has nothing to say any more, by the new one.
func (a xrayAPI) replaceRules(old []string, rules []any) error {
	if _, err := a.send("adrules", object{"routing": object{"rules": rules}}, "-append"); err != nil {
		return err
	}
	backwards := slices.Clone(old)
	slices.Reverse(backwards)
	if _, err := a.call("rmrules", backwards...); err != nil {
		return err
	}
	out, err := a.call("lsrules")
	if err != nil {
		return err
	}
	var got struct {
		Rules []struct {
			RuleTag string `json:"ruleTag"`
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		return fmt.Errorf("lsrules: %w", err)
	}
	have := make([]string, 0, len(got.Rules))
	for _, r := range got.Rules {
		have = append(have, r.RuleTag)
	}
	if want := ruleNames(rules); !slices.Equal(have, want) {
		return fmt.Errorf("%d rules instead of %d, or in another order", len(have), len(want))
	}
	return nil
}

// check asks Xray whether it now serves whom it should.
func (a xrayAPI) check(c xrayChange) error {
	for _, e := range c.entries {
		if e.new == nil {
			continue
		}
		settings, _ := e.new["settings"].(object)
		named, _, _ := members(settings["clients"])
		if len(named) == 0 {
			continue
		}
		out, err := a.call("inbounduser", "-tag="+e.tag)
		if err != nil {
			return err
		}
		var got struct {
			Users []struct {
				Email string `json:"email"`
			} `json:"users"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			return fmt.Errorf("inbounduser: %w", err)
		}
		count := 0
		for _, u := range got.Users {
			if u.Email == "" {
				continue
			}
			if named[u.Email] == nil {
				return fmt.Errorf("%s still serves %s", e.tag, u.Email)
			}
			count++
		}
		if count != len(named) {
			return fmt.Errorf("%s serves %d of %d members", e.tag, count, len(named))
		}
	}
	return nil
}

// cutSockets closes the connections open at this moment that match; new ones
// may follow. It is a variable so tests need no root.
var cutSockets = func(filter string) error {
	ctx, cancel := context.WithTimeout(context.Background(), xrayAPITimeout)
	defer cancel()
	before, _, err := openSockets(ctx, filter)
	if err != nil || len(before) == 0 {
		return err
	}
	for _, kinds := range socketKinds {
		if _, err := ss(ctx, append(append([]string{"-K"}, kinds...), filter)...); err != nil {
			return err
		}
	}
	_, after, err := openSockets(ctx, filter)
	if err != nil {
		return err
	}
	left := 0
	for _, socket := range after {
		if slices.Contains(before, socket) {
			left++
		}
	}
	if left > 0 {
		return fmt.Errorf("%d connections stay open", left)
	}
	return nil
}

// Xray sends a member's UDP from sockets without a peer, which ss leaves out
// unless asked.
var socketKinds = [][]string{{"-Hntu"}, {"-Hnu", "state", "unconnected"}}

// openSockets lists matching connections by kind and addresses: all of them,
// and those a program still has. The others only wait for the other side to
// confirm the end. There are always some, for a minute or two when a phone has
// lost its network, and not every Linux takes them away when asked to.
func openSockets(ctx context.Context, filter string) (all, held []string, err error) {
	for i, kinds := range socketKinds {
		raw, err := ss(ctx, append(slices.Clone(kinds), filter)...)
		if err != nil {
			return nil, nil, err
		}
		some, ours := readSockets(i, raw)
		all, held = append(all, some...), append(held, ours...)
	}
	return all, held, nil
}

func readSockets(kind int, listing string) (all, held []string) {
	for _, line := range strings.Split(listing, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		// The addresses come last; what stands before them varies.
		socket := fmt.Sprint(kind, f[len(f)-2:])
		all = append(all, socket)
		if !slices.ContainsFunc(f[:2], func(state string) bool {
			return strings.HasPrefix(state, "FIN-WAIT") || state == "LAST-ACK" || state == "CLOSING"
		}) {
			held = append(held, socket)
		}
	}
	return all, held
}

func ss(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "ss", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("ss: %v %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

var memberName = regexp.MustCompile(`^u(\d+)(?:@|$)`)

// cutMembers closes what members have open: letting it go on would undo a
// quota, a new link or a new rule. marked are the members whose connections
// carry their mark.
func cutMembers(names []string, marked []int64) error {
	var marks []string
	for _, name := range names {
		m := memberName.FindStringSubmatch(name)
		if m == nil {
			return fmt.Errorf("unknown member %q", name)
		}
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || !slices.Contains(marked, id) {
			return fmt.Errorf("connections of %q are not marked", name)
		}
		if mark := fmt.Sprintf("fwmark = 0x%08x", userMarkBase|id); !slices.Contains(marks, mark) {
			marks = append(marks, mark)
		}
	}
	for some := range slices.Chunk(marks, 32) {
		if err := cutSockets(strings.Join(some, " or ")); err != nil {
			return err
		}
	}
	return nil
}

// updateXray takes a running Xray from one configuration to the next without a
// restart. It reports what it did; an error means Xray may be in between and
// has to be restarted.
func updateXray(bin, runDir string, before, after []byte, marked []int64, ready func() error) (string, error) {
	change, ok := xrayDiff(before, after)
	if !ok {
		return "", errXrayRestart
	}
	if err := ready(); err != nil {
		return "", err
	}
	if change.empty() {
		return "配置无变化", nil
	}
	dir, err := os.MkdirTemp(runDir, "live-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	var added, removed []string
	whole := 0
	for _, e := range change.entries {
		if e.whole() {
			whole++
			continue
		}
		removed = append(removed, e.remove...)
		for _, c := range e.add {
			added = append(added, c.(object)["email"].(string))
		}
	}
	if err := (xrayAPI{bin: bin, socket: xraySocket(runDir), dir: dir}).apply(change); err != nil {
		return "", err
	}
	if err := cutMembers(removed, marked); err != nil {
		return "", err
	}
	parts := []string{"配置已更新，未重启"}
	for _, p := range []struct {
		n    int
		text string
	}{{len(unique(added)), "加入或更新 %d 人"}, {len(unique(removed)), "断开 %d 人"}, {whole, "变更 %d 个入口"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf(p.text, p.n))
		}
	}
	if n := len(change.moved); n > 0 {
		// Not worth a restart, which would cut off everybody: new connections
		// go the new way in any case.
		if err := cutMembers(change.moved, marked); err != nil {
			parts = append(parts, fmt.Sprintf("去向改变 %d 人，已打开的连接仍走原来的出口：%v", n, err))
		} else {
			parts = append(parts, fmt.Sprintf("去向改变，重新连接 %d 人", n))
		}
	}
	return strings.Join(parts, "，"), nil
}

// xrayRereads: Xray does it at the time set by xrayFixFile, since 26.4.25.
// Giving it the rules anew is not enough. It would take the lists from memory.
func xrayRereads(version, config string) bool {
	return !usesGeoData(config) || versionSince(version, 26, 4, 25) && strings.Contains(config, xrayReread)
}

var versionNumber = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

func versionSince(version string, want ...int) bool {
	m := versionNumber.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	for i, w := range want {
		if n, _ := strconv.Atoi(m[i+1]); n != w {
			return n > w
		}
	}
	return true
}

func usesGeoData(config string) bool {
	return strings.Contains(config, `"geosite:`) || strings.Contains(config, `"geoip:`) || strings.Contains(config, `"!geoip:`) || strings.Contains(config, `"ext:`)
}

func unique(names []string) []string {
	names = slices.Clone(names)
	slices.Sort(names)
	return slices.Compact(names)
}
