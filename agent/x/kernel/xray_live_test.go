package kernel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const liveBase = `{"log":{"loglevel":"warning"},
"inbounds":[{"tag":"in-1","port":443,"protocol":"vless","settings":{"decryption":"none","clients":[{"id":"own"},{"id":"a","email":"u2@qingzhou"},{"id":"b","email":"u3@qingzhou"}]}},
 {"tag":"in-2","port":8443,"protocol":"shadowsocks","settings":{"clients":[{"password":"a","email":"u2@qingzhou"}]}}],
"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"qingzhou-u2","protocol":"freedom","streamSettings":{"sockopt":{"mark":1180041218}}},{"tag":"qingzhou-u3","protocol":"freedom","streamSettings":{"sockopt":{"mark":1180041219}}}],
"routing":{"rules":[{"type":"field","user":["u2@qingzhou"],"outboundTag":"qingzhou-u2"},{"type":"field","user":["u3@qingzhou"],"outboundTag":"qingzhou-u3"}]}}`

func allowXraySocket(t *testing.T) {
	t.Helper()
	listens, answers, listen := xrayListens, socketAnswers, tryListen
	xrayListens = func(string) bool { return true }
	socketAnswers = func(string) bool { return true }
	tryListen = func(_, _ string) error { return nil }
	t.Cleanup(func() { xrayListens, socketAnswers, tryListen = listens, answers, listen })
}

func TestXrayFixFileAddsTheControlSocket(t *testing.T) {
	allowXraySocket(t)
	fixed := xrayFixFile("/run/x", "config.json", liveBase)
	cfg, err := decodeObject([]byte(fixed))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fixed, `"listen":"/run/x/api.sock,0600"`) || !strings.Contains(fixed, `"mark":1180041218`) {
		t.Fatal(fixed)
	}
	rules := cfg["routing"].(object)["rules"].([]any)
	if len(rules) != 3 || rules[0].(object)["outboundTag"] != xrayAPITag || len(ruleNames(rules)) != 3 {
		t.Fatal(rules)
	}
	if again := xrayFixFile("/run/x", "config.json", liveBase); again != fixed {
		t.Fatal("the same rules got other names")
	}
	for name, content := range map[string]string{"geo.json": liveBase, "config.json": `{"api":{},"inbounds":[1],"outbounds":[1]}`, "config.json ": "", "": "{"} {
		if got := xrayFixFile("/run/x", strings.TrimSpace(name), content); got != content {
			t.Errorf("%q was changed: %s", name, got)
		}
	}
	xrayListens = func(string) bool { return false }
	if got := xrayFixFile("/run/x", "config.json", liveBase); got != liveBase {
		t.Error("added a socket Xray cannot listen on")
	}
}

func TestXrayDiff(t *testing.T) {
	allowXraySocket(t)
	fix := func(s string) []byte { return []byte(xrayFixFile("/run/x", "config.json", s)) }
	diff := func(change ...string) (xrayChange, bool) {
		return xrayDiff(fix(liveBase), fix(strings.NewReplacer(change...).Replace(liveBase)))
	}
	if c, ok := diff(); !ok || !c.empty() {
		t.Fatal(c, ok)
	}
	// A new link for member 3.
	c, ok := diff(`"id":"b"`, `"id":"c"`)
	if !ok || len(c.entries) != 1 || c.newRules || len(c.exits)+len(c.dropExits) != 0 {
		t.Fatalf("%+v %v", c, ok)
	}
	if e := c.entries[0]; e.whole() || e.tag != "in-1" || strings.Join(e.remove, " ") != "u3@qingzhou" || len(e.add) != 1 || e.add[0].(object)["id"] != "c" {
		t.Fatalf("%+v", e)
	}
	// Member 3 leaves, with the exit and the rule.
	c, ok = diff(`,{"id":"b","email":"u3@qingzhou"}`, "", `,{"tag":"qingzhou-u3","protocol":"freedom","streamSettings":{"sockopt":{"mark":1180041219}}}`, "",
		`,{"type":"field","user":["u3@qingzhou"],"outboundTag":"qingzhou-u3"}`, "")
	if !ok || len(c.entries) != 1 || len(c.entries[0].add) != 0 || len(c.entries[0].remove) != 1 || !c.newRules || len(c.rules) != 2 || len(c.oldRules) != 3 || strings.Join(c.dropExits, " ") != "qingzhou-u3" || len(c.exits)+len(c.moved) != 0 {
		t.Fatalf("%+v %v", c, ok)
	}
	// An exit that leads elsewhere is taken out and put in again. Whoever uses
	// it has to connect again.
	c, ok = diff(`"mark":1180041219`, `"mark":5`)
	if !ok || strings.Join(c.dropExits, " ") != "qingzhou-u3" || len(c.exits) != 1 || strings.Join(c.moved, " ") != "u3@qingzhou" {
		t.Fatalf("%+v %v", c, ok)
	}
	// A rule for one member, on one entry of two.
	c, ok = diff(`"rules":[`, `"rules":[{"type":"field","inboundTag":["in-2"],"user":["u2@qingzhou"],"protocol":["bittorrent"],"outboundTag":"direct"},`)
	if !ok || !c.newRules || strings.Join(c.moved, " ") != "u2@qingzhou" {
		t.Fatalf("%+v %v", c, ok)
	}
	// A rule for everybody on an entry, and one for an entry nobody is on.
	if c, ok = diff(`"rules":[`, `"rules":[{"type":"field","inboundTag":["in-1"],"port":"25","outboundTag":"direct"},`); !ok || strings.Join(c.moved, " ") != "u2@qingzhou u3@qingzhou" {
		t.Fatalf("%+v %v", c, ok)
	}
	if c, ok = diff(`"rules":[`, `"rules":[{"type":"field","inboundTag":["in-9"],"port":"25","outboundTag":"direct"},`); !ok || !c.newRules || c.moved != nil {
		t.Fatalf("%+v %v", c, ok)
	}
	// Another name for the same exit changes nothing for anybody.
	c, ok = diff(`"qingzhou-u3"`, `"exit-3"`)
	if !ok || !c.newRules || len(c.exits) != 1 || strings.Join(c.dropExits, " ") != "qingzhou-u3" || c.moved != nil {
		t.Fatalf("%+v %v", c, ok)
	}
	for name, change := range map[string][]string{
		"another port":          {`"port":443`, `"port":444`},
		"the owner's key":       {`"id":"own"`, `"id":"other"`},
		"members of a protocol": {`"password":"a"`, `"password":"b"`},
	} {
		c, ok := diff(change...)
		if !ok || len(c.entries) != 1 || !c.entries[0].whole() || c.entries[0].old == nil || c.entries[0].new == nil {
			t.Errorf("%s: %+v %v", name, c, ok)
		}
	}
	c, ok = diff(`"tag":"in-2"`, `"tag":"in-3"`)
	if !ok || len(c.entries) != 2 || c.entries[0].new != nil || c.entries[1].old != nil || c.entries[1].tag != "in-3" {
		t.Fatalf("%+v %v", c, ok)
	}
	for name, change := range map[string][]string{
		"log level":     {`"warning"`, `"info"`},
		"default exit":  {`{"tag":"direct","protocol":"freedom"}`, `{"tag":"direct","protocol":"blackhole"}`},
		"no tag":        {`"tag":"in-2",`, ""},
		"same tag":      {`"tag":"in-2"`, `"tag":"in-1"`},
		"route options": {`"routing":{`, `"routing":{"domainStrategy":"AsIs",`},
	} {
		if c, ok := diff(change...); ok {
			t.Errorf("%s: no restart for %+v", name, c)
		}
	}
	if _, ok := xrayDiff([]byte(liveBase), []byte(liveBase)); ok {
		t.Error("Xray without the control socket cannot be updated")
	}
}

// fakeXray answers the control commands and records them next to itself. The
// members it claims to serve are in the file "serves", its rules in "rules".
// A configuration with "invalid" does not pass its test, one with "too-late"
// ends a while after the start.
const fakeXray = `#!/bin/sh
here=$(dirname "$0")
names() { grep -o '"ruleTag":"[^"]*"' "$1" | cut -d'"' -f4; }
case "$1" in
version) echo "Xray $(cat "$here/version" 2>/dev/null || echo 26.7.28) (fake)"; exit 0;;
run)
	if [ "$2" = "-test" ]; then
		echo "test" >> "$here/calls"
		if grep -q invalid "$4"; then echo "Failed to start: no such rule"; exit 23; fi
		if grep -q useless "$here/geosite.dat" 2>/dev/null; then echo "Failed to start: failed to check code OPENAI"; exit 23; fi
		exit 0
	fi
	names "$3" > "$here/rules"
	if grep -q too-late "$3"; then sleep 2; echo "address already in use"; exit 1; fi
	exec sleep 300;;
esac
shift; cmd=$1; shift 2
echo "$cmd $*" | sed "s#/[^ ]*/##g; s/ *\$//" >> "$here/calls"
[ -f "$here/broken" ] && { echo "rpc error"; exit 1; }
case "$cmd" in
adu) n=$(grep -o '"email"' "$1" | wc -l); echo "Added $((n)) user(s) in total.";;
rmu) echo "Removed $(($# - 1)) user(s) in total.";;
inbounduser) cat "$here/serves";;
adrules) names "$2" >> "$here/rules";;
rmrules) for r; do grep -vx -- "$r" "$here/rules" > "$here/rules.new"; mv "$here/rules.new" "$here/rules"; done;;
lsrules) [ -f "$here/lost" ] && : > "$here/rules"; echo "{\"rules\":[$(sed 's/.*/{"ruleTag":"&"}/' "$here/rules" | paste -sd, -)]}";;
*) echo "{}";;
esac
`

var ruleName = regexp.MustCompile(`qz-[0-9a-f]{12}-(\d+)`)

func TestMemberChangeKeepsXrayRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	var cut []string
	oldCut := cutSockets
	cutSockets = func(filter string) error { cut = append(cut, filter); return nil }
	t.Cleanup(func() { cutSockets = oldCut })

	srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
	base := t.TempDir()
	m := NewManager(base)
	defer m.Shutdown()
	apply := func(config string) State {
		t.Helper()
		req := applyRequest(srv, config, true)
		req.UserMarks = []int64{2, 3}
		st, err := m.Apply(req)
		if err != nil || !st.Running || st.ConfigHash != req.Hash {
			t.Fatal(st, err)
		}
		return st
	}
	here := filepath.Join(base, "xray", "bin", "latest")
	calls := func() string {
		raw, _ := os.ReadFile(filepath.Join(here, "calls"))
		_ = os.Remove(filepath.Join(here, "calls"))
		return ruleName.ReplaceAllString(strings.ReplaceAll(strings.TrimSpace(string(raw)), "\n", "; "), "r$1")
	}
	serves := func(names ...string) {
		type user struct {
			Email string `json:"email,omitempty"`
		}
		users := []user{{}} // the owner's, without a name
		for _, n := range names {
			users = append(users, user{n})
		}
		raw, _ := json.Marshal(map[string]any{"users": users})
		if err := os.WriteFile(filepath.Join(here, "serves"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	first := apply(liveBase)

	// Member 3 leaves: only that member's connections end.
	left := strings.NewReplacer(`,{"id":"b","email":"u3@qingzhou"}`, "", `,{"type":"field","user":["u3@qingzhou"],"outboundTag":"qingzhou-u3"}`, "").Replace(liveBase)
	serves("u2@qingzhou")
	st := apply(left)
	const rules3to2 = "adrules -append adrules.json; rmrules r2 r1 r0; lsrules"
	if got := calls(); got != "rmu -tag=in-1 u3@qingzhou; "+rules3to2+"; inbounduser -tag=in-1" || st.Pid != first.Pid {
		t.Fatalf("pid %d -> %d, calls %q", first.Pid, st.Pid, got)
	}
	if strings.Join(cut, " ") != "fwmark = 0x46560003" {
		t.Fatal(cut)
	}
	// The file on disk is what the next start uses.
	raw, err := os.ReadFile(filepath.Join(base, "xray", "run", "config.json"))
	if err != nil || strings.Contains(string(raw), "u3@") || !strings.Contains(string(raw), xrayAPISocket) {
		t.Fatal(string(raw), err)
	}
	if leftover, _ := filepath.Glob(filepath.Join(base, "xray", "run", "live-*")); len(leftover) > 0 {
		t.Fatal(leftover)
	}

	// Back again: nobody is cut off.
	cut = nil
	serves("u2@qingzhou", "u3@qingzhou")
	if st = apply(liveBase); st.Pid != first.Pid || calls() != "adrules -append adrules.json; rmrules r1 r0; lsrules; adu adu.json; inbounduser -tag=in-1" || cut != nil {
		t.Fatal(st.Pid, first.Pid, cut)
	}

	// Member 2 gets another rule and connects again. Nobody else does.
	blocked := strings.Replace(liveBase, `"rules":[`, `"rules":[{"type":"field","user":["u2@qingzhou"],"protocol":["bittorrent"],"outboundTag":"direct"},`, 1)
	if st = apply(blocked); st.Pid != first.Pid || calls() != rules3to2 || strings.Join(cut, " ") != "fwmark = 0x46560002" {
		t.Fatal(st.Pid, first.Pid, cut)
	}
	// Where connections cannot be cut, the old ones go on until they end. A
	// restart would cut off everybody.
	works := cutSockets
	cutSockets = func(string) error { return errors.New("not permitted") }
	if st = apply(liveBase); st.Pid != first.Pid || !strings.Contains(strings.Join(m.state("xray", true).Logs, "\n"), "仍走原来的出口：not permitted") {
		t.Fatal(st.Pid, first.Pid, m.state("xray", true).Logs)
	}
	cutSockets = works
	apply(blocked)
	calls()

	// Both members' exits change: one call each way.
	cut = nil
	exits := strings.NewReplacer(`"mark":1180041218`, `"mark":1`, `"mark":1180041219`, `"mark":2`).Replace(blocked)
	if st = apply(exits); st.Pid != first.Pid || calls() != "rmo qingzhou-u2 qingzhou-u3; ado ado.json" || strings.Join(cut, " ") != "fwmark = 0x46560002 or fwmark = 0x46560003" {
		t.Fatal(st.Pid, first.Pid, cut)
	}
	serves("u2@qingzhou", "u3@qingzhou")
	apply(liveBase)
	calls()
	cut = nil

	// Another port: the entry is replaced, its connections end, the others stay.
	serves("u2@qingzhou")
	if st = apply(strings.Replace(liveBase, `"port":8443`, `"port":8444`, 1)); st.Pid != first.Pid || calls() != "rmi in-2; adi adi.json; inbounduser -tag=in-2" || strings.Join(cut, " ") != "sport = :8443" {
		t.Fatal(st.Pid, first.Pid, cut)
	}
}

func TestXrayUpdateFallsBackToARestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	oldCut := cutSockets
	t.Cleanup(func() { cutSockets = oldCut })
	left := strings.NewReplacer(`,{"id":"b","email":"u3@qingzhou"}`, "", `,{"type":"field","user":["u3@qingzhou"],"outboundTag":"qingzhou-u3"}`, "").Replace(liveBase)
	for name, broken := range map[string]func(here string){
		"no answer": func(here string) { _ = os.WriteFile(filepath.Join(here, "broken"), nil, 0o600) },
		"still serves": func(here string) {
			_ = os.WriteFile(filepath.Join(here, "serves"), []byte(`{"users":[{"email":"u2@qingzhou"},{"email":"u3@qingzhou"}]}`), 0o600)
		},
		"connections stay":    func(string) { cutSockets = func(string) error { return errors.New("2 connections stay open") } },
		"answer is not clear": func(here string) { _ = os.WriteFile(filepath.Join(here, "serves"), []byte("nothing"), 0o600) },
		"rules are missing":   func(here string) { _ = os.WriteFile(filepath.Join(here, "lost"), nil, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			cutSockets = func(string) error { return nil }
			srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
			base := t.TempDir()
			m := NewManager(base)
			defer m.Shutdown()
			req := applyRequest(srv, liveBase, true)
			req.UserMarks = []int64{2, 3}
			first, err := m.Apply(req)
			if err != nil {
				t.Fatal(err)
			}
			here := filepath.Join(base, "xray", "bin", "latest")
			_ = os.WriteFile(filepath.Join(here, "serves"), []byte(`{"users":[{"email":"u2@qingzhou"}]}`), 0o600)
			broken(here)
			req = applyRequest(srv, left, true)
			req.UserMarks = []int64{2}
			st, err := m.Apply(req)
			if err != nil || !st.Running || st.Pid == first.Pid || st.ConfigHash != req.Hash {
				t.Fatalf("not restarted: %+v %v", st, err)
			}
			if logs := strings.Join(m.state("xray", true).Logs, "\n"); !strings.Contains(logs, "改为重启内核") {
				t.Fatal(logs)
			}
		})
	}
}

// The rules of an allowlist change while Xray is stopped, so that nobody gets
// in between the old entry and the new rules.
func TestAllowlistChangeRestartsXray(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
	m := NewManager(t.TempDir())
	defer m.Shutdown()
	req := applyRequest(srv, liveBase, true)
	req.Ports[0].Allow = []string{"192.0.2.1/32"}
	first, err := m.Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	next := applyRequest(srv, strings.Replace(liveBase, `"port":443`, `"port":444`, 1), true)
	next.Ports[0].Port, next.Ports[0].Allow = 444, req.Ports[0].Allow
	if st, err := m.Apply(next); err != nil || !st.Running || st.Pid == first.Pid {
		t.Fatal(st, err)
	}
}

// A configuration the server cannot use must not cost anybody a connection:
// the panel may send it again with every change of a member.
func TestUselessConfigurationLeavesXrayAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	tryListen = func(network, address string) error {
		if network == "tcp" && address == "[::1]:8445" {
			return &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
		}
		return nil
	}
	srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
	base := t.TempDir()
	m := NewManager(base)
	defer m.Shutdown()
	good := applyRequest(srv, liveBase, true)
	good.Ports = []Port{{InboundID: 1, Port: 443, Network: "tcp"}, {InboundID: 2, Port: 8443, Network: "tcp,udp"}}
	first, err := m.Apply(good)
	if err != nil {
		t.Fatal(err)
	}
	disk := func() string {
		raw, _ := os.ReadFile(filepath.Join(base, "xray", "run", "config.json"))
		return string(raw)
	}
	before := disk()
	taken := applyRequest(srv, strings.Replace(liveBase, `"port":8443,`, `"port":8445,"listen":"::1",`, 1), true)
	taken.Ports = []Port{{InboundID: 1, Port: 443, Network: "tcp"}, {InboundID: 2, Port: 8445, Network: "tcp,udp"}}
	invalid := applyRequest(srv, strings.Replace(liveBase, `"loglevel":"warning"`, `"loglevel":"invalid"`, 1), true)
	for want, req := range map[string]ApplyRequest{"端口 8445（TCP）已被": taken, "no such rule": invalid} {
		st, err := m.Apply(req)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "仍在运行原来的配置") {
			t.Fatal(err)
		}
		if !st.Running || st.Pid != first.Pid || st.ConfigHash != good.Hash || disk() != before {
			t.Fatalf("%s: %+v\n%s", want, st, disk())
		}
	}
	// The kernel has kept what it needs for the next change.
	next := strings.Replace(liveBase, `"id":"b"`, `"id":"c"`, 1)
	if err := os.WriteFile(filepath.Join(base, "xray", "bin", "latest", "serves"), []byte(`{"users":[{"email":"u2@qingzhou"},{"email":"u3@qingzhou"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cutBefore := cutSockets
	cutSockets = func(string) error { return nil }
	t.Cleanup(func() { cutSockets = cutBefore })
	req := applyRequest(srv, next, true)
	req.Ports, req.UserMarks = good.Ports, []int64{2, 3}
	m.instances["xray"].req.UserMarks = []int64{2, 3}
	if st, err := m.Apply(req); err != nil || st.Pid != first.Pid || st.Error != "" {
		t.Fatal(st, err)
	}
}

// On a small server it takes Xray a while to find out that it cannot start.
func TestLateFailureGoesBackToTheOldConfiguration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	socketAnswers = func(path string) bool {
		raw, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "config.json"))
		return !strings.Contains(string(raw), "too-late")
	}
	srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
	m := NewManager(t.TempDir())
	defer m.Shutdown()
	good := applyRequest(srv, liveBase, true)
	if _, err := m.Apply(good); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	st, err := m.Apply(applyRequest(srv, strings.Replace(liveBase, `"loglevel":"warning"`, `"loglevel":"too-late"`, 1), true))
	if err == nil || !strings.Contains(err.Error(), "已恢复上一次的配置") || !strings.Contains(err.Error(), "address already in use") {
		t.Fatal(err)
	}
	if !st.Running || st.ConfigHash != good.Hash || time.Since(began) > 10*time.Second {
		t.Fatalf("%+v after %s", st, time.Since(began))
	}
}

// The panel may send a configuration before the agent has started again what
// ran before. If it does not work, the old one still has to be there.
func TestConfigurationBeforeTheRestoreCanGoBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	stubNft(t)
	srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray}))
	base := t.TempDir()
	before := NewManager(base)
	good := applyRequest(srv, liveBase, true)
	if _, err := before.Apply(good); err != nil {
		t.Fatal(err)
	}
	before.Shutdown()

	m := NewManager(base)
	defer m.Shutdown()
	st, err := m.Apply(applyRequest(srv, strings.Replace(liveBase, `"loglevel":"warning"`, `"loglevel":"invalid"`, 1), true))
	if err == nil || !strings.Contains(err.Error(), "仍在运行原来的配置") || !st.Running || st.ConfigHash != good.Hash {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := m.Control("xray", "stop"); err != nil || st.Running {
		t.Fatalf("%+v %v", st, err)
	}
}

// New lists arrive about once a day. Nobody is to be cut off for them where
// Xray reads them again by itself.
func TestNewListsKeepXrayRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake kernel")
	}
	allowXraySocket(t)
	uses := strings.Replace(liveBase, `"rules":[`, `"rules":[{"type":"field","domain":["geosite:openai"],"outboundTag":"qingzhou-u2"},`, 1)
	for name, tc := range map[string]struct {
		config, version, file string
		restarts              bool
		log                   string
	}{
		"no rule uses them":        {config: liveBase, version: "26.3.27", file: "new", log: "分流数据已更新: geosite.dat"},
		"Xray reads them again":    {config: uses, version: "26.7.28", file: "new", log: "分流数据已更新: geosite.dat，运行中的内核在服务器时间 5:00 换用，连接不断开"},
		"an older one does not":    {config: uses, version: "26.3.27", file: "new", restarts: true, log: "分流数据已更新: geosite.dat"},
		"a list in use is missing": {config: uses, version: "26.7.28", file: "useless", log: "新的分流数据不能用，已恢复原来的文件: Failed to start: failed to check code OPENAI"},
	} {
		t.Run(name, func(t *testing.T) {
			stubNft(t)
			srv, _ := serveKernel(t, zipWith(t, map[string]string{"xray": fakeXray, "geosite.dat": "old", "version": tc.version}))
			m := NewManager(t.TempDir())
			defer m.Shutdown()
			first, err := m.Apply(applyRequest(srv, tc.config, true))
			if err != nil {
				t.Fatal(err)
			}
			here := m.binDir("xray", "latest")
			if err := os.WriteFile(filepath.Join(here, "geosite.dat.new"), []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			m.swapGeoFiles(geoJob{kernelType: "xray", binDir: here}, []string{"geosite.dat"})
			data, _ := os.ReadFile(filepath.Join(here, "geosite.dat"))
			if want := map[string]string{"new": "new", "useless": "old"}[tc.file]; string(data) != want {
				t.Fatalf("file %q, want %q", data, want)
			}
			if st := m.state("xray", false); !st.Running || (st.Pid != first.Pid) != tc.restarts {
				t.Fatalf("pid %d -> %d", first.Pid, st.Pid)
			}
			if logs := m.state("xray", true).Logs; !strings.HasSuffix(logs[len(logs)-1], "[青舟] "+tc.log) {
				t.Fatal(logs)
			}
			if left, _ := filepath.Glob(filepath.Join(here, "geosite.dat.*")); len(left) > 0 {
				t.Fatal(left)
			}
		})
	}
}

func TestListsAreCheckedBeforeXrayReadsThem(t *testing.T) {
	for now, day := range map[string]int{"02:00": 24, "05:30": 25, "15:10": 25} {
		at, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-24 "+now, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if next := nextGeoCheck(at); next.Day() != day || next.Hour() != xrayRereadHour-1 {
			t.Errorf("at %s: %s", now, next)
		}
	}
	for version, want := range map[string]bool{
		"Xray 26.4.25 (Xray, Penetrates Everything.) 5ca6f4b (go1.26.5 linux/arm64)": true,
		"Xray 26.4.17 (x)": false, "Xray 25.12.8 (x)": false, "Xray 27.1.1 (x)": true, "": false,
	} {
		if got := versionSince(version, 26, 4, 25); got != want {
			t.Errorf("%q: %v", version, got)
		}
	}
}

// Only what was open before may count as left open: whoever stays connects
// again at once.
func TestCutSocketsToleratesNewConnections(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as ss")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
here=$(dirname "$0")
echo "$*" >> "$here/calls"
case "$1" in -K) touch "$here/cut"; exit 0;; esac
case "$*" in
*unconnected*) if [ -f "$here/cut" ]; then echo "0 0 *:7001 *:*"; else echo "0 0 *:7000 *:*"; fi;;
*) if [ -f "$here/cut" ]; then cat "$here/after"; else echo "tcp ESTAB 0 0 192.0.2.1:50000 198.51.100.1:443"; fi;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ss"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for after, want := range map[string]string{
		"tcp ESTAB 0 0 192.0.2.1:50001 198.51.100.1:443":      "",
		"tcp ESTAB 0 5 192.0.2.1:50000 198.51.100.1:443":      "1 connections stay open",
		"tcp FIN-WAIT-1 0 5 192.0.2.1:50000 198.51.100.1:443": "",
	} {
		_ = os.Remove(filepath.Join(dir, "cut"))
		_ = os.Remove(filepath.Join(dir, "calls"))
		if err := os.WriteFile(filepath.Join(dir, "after"), []byte(after+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := cutMembers([]string{"u2@qingzhou", "u3", "u2"}, []int64{2, 3}); fmt.Sprint(err) != want && !(err == nil && want == "") {
			t.Fatalf("%s: %v", after, err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "calls"))
		const both = "fwmark = 0x46560002 or fwmark = 0x46560003"
		if got := string(raw); !strings.Contains(got, "-K -Hntu "+both+"\n-K -Hnu state unconnected "+both+"\n") {
			t.Fatal(got)
		}
	}
	for _, name := range []string{"owner", "u4@qingzhou"} {
		if err := cutMembers([]string{name}, []int64{2, 3}); err == nil {
			t.Errorf("%s has no mark", name)
		}
	}
}

// A connection that is being closed has no program any more. Counting it as
// one that stays open would lead to a restart, for everybody.
func TestClosingConnectionsAreNotHeld(t *testing.T) {
	all, held := readSockets(0, `
tcp   ESTAB      0      0            [::ffff:192.0.2.1]:443      [::ffff:198.51.100.7]:50001
tcp   FIN-WAIT-1 0      31           [::ffff:192.0.2.1]:443      [::ffff:198.51.100.7]:50002
tcp   FIN-WAIT-2 0      0            [::ffff:192.0.2.1]:443      [::ffff:198.51.100.7]:50003
tcp   LAST-ACK   0      25                    192.0.2.1:40000             203.0.113.5:443
tcp   CLOSING    0      1                     192.0.2.1:40001             203.0.113.5:443
tcp   CLOSE-WAIT 1      0                     192.0.2.1:40002             203.0.113.5:443
udp   ESTAB      0      0                     192.0.2.1:40003             203.0.113.5:53
`)
	if len(all) != 7 || !slices.Equal(held, []string{all[0], all[5], all[6]}) {
		t.Fatal(all, held)
	}
	// Asked for one state only, ss leaves the column out.
	if all, held = readSockets(1, "0      0            *:52000            *:*\n"); len(all) != 1 || len(held) != 1 {
		t.Fatal(all, held)
	}
}
