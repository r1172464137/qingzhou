package handler

import (
	"fmt"
	"strings"
	"testing"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
)

// refusing sets what a server cannot listen on, with its answer.
func (a *fleetAgent) refusing(answers map[string]string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.object = func(service map[string]interface{}) string {
		for part, answer := range answers {
			if addr := service["addr"].(string); strings.Contains(addr, part) {
				return "listen tcp " + addr + ": bind: " + answer
			}
		}
		return ""
	}
}

// gaveUp lists the services a server was told to remove. That ends their
// connections.
func (a *fleetAgent) gaveUp() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return " " + strings.Join(a.removed, " ")
}

const (
	portInUse = "address already in use"
	noAddress = "cannot assign requested address"
)

// rules lists all rules with their tunnel and ports.
func (f *fleet) rules() string {
	f.t.Helper()
	var forwards []model.Forward
	if err := f.r.DB().Order("id").Find(&forwards).Error; err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, fwd := range forwards {
		ports, err := f.r.ListForwardPorts(fwd.ID)
		if err != nil {
			f.t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s@%d→%s%v", fwd.Name, fwd.TunnelID, fwd.RemoteAddr, ports))
	}
	return strings.Join(out, " ")
}

func (f *fleet) ruleID(name string) (id int64) {
	f.t.Helper()
	if err := f.r.DB().Model(&model.Forward{}).Where("name = ?", name).Pluck("id", &id).Error; err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fleet) tunnel(body string, args ...interface{}) int64 {
	f.t.Helper()
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), body, args...))
	var row model.Tunnel
	if err := f.r.DB().Last(&row).Error; err != nil {
		f.t.Fatal(err)
	}
	return row.ID
}

func warningsOf(out response.R) string { return fmt.Sprint(out.Data) }

// What a server refuses, the panel refuses: with the reason, and the rule goes
// on as it was, here and on the server.
func TestRefusedRuleStaysAsItWas(t *testing.T) {
	f, hk, us, tunnel := tunnelFleet(t)
	direct := f.tunnel(`{"name":"direct","type":1,"inNodeId":[{"nodeId":%d}]}`, us)
	both := f.tunnel(`{"name":"both","type":1,"inNodeId":[{"nodeId":%d},{"nodeId":%d}]}`, hk, us)
	jp := f.server("JP", "192.0.2.40")
	f.connect(jp)
	others := f.tunnel(`{"name":"others","type":1,"inNodeId":[{"nodeId":%d},{"nodeId":%d}]}`, jp, us)
	f.agents[hk].refusing(map[string]string{":30090": portInUse, "9.9.9.9": noAddress})
	f.agents[us].refusing(map[string]string{":3": portInUse})
	rules, holdsHK, holdsUS := f.rules(), f.agents[hk].holds(), f.agents[us].holds()
	for what, tc := range map[string]struct {
		out    response.R
		reason string
	}{
		"edit to a port in use":      {f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"inPort":30090}`), "服务器 HK 的端口 30090 已被占用"},
		"edit to a missing address":  {f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"inIp":"9.9.9.9"}`), "服务器 HK 没有监听 IP 9.9.9.9"},
		"new on a port in use":       {f.call(asAdmin(f.h.forwardCreate), `{"name":"new","tunnelId":%d,"inPort":30090,"remoteAddr":"203.0.113.7:81"}`, tunnel), "服务器 HK 的端口 30090 已被占用"},
		"new on a missing address":   {f.call(asAdmin(f.h.forwardCreate), `{"name":"new","tunnelId":%d,"inIp":"9.9.9.9","remoteAddr":"203.0.113.7:81"}`, tunnel), "服务器 HK 没有监听 IP 9.9.9.9"},
		"moved to another server":    {f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"tunnelId":%d}`, direct), "服务器 US 的端口"},
		"moved, one of two refuses":  {f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"tunnelId":%d,"inPort":30060}`, others), "服务器 US 的端口 30060 已被占用"},
		"new, one of two refuses it": {f.call(asAdmin(f.h.forwardCreate), `{"name":"new","tunnelId":%d,"inPort":30070,"remoteAddr":"203.0.113.7:81"}`, both), "服务器 US 的端口 30070 已被占用"},
	} {
		if tc.out.Code == 0 || !strings.Contains(tc.out.Msg, tc.reason) {
			t.Errorf("%s: %+v", what, tc.out)
		}
	}
	moved := f.call(asAdmin(f.h.forwardBatchChangeTunnel), `{"forwardIds":[1],"targetTunnelId":%d}`, direct)
	if got := fmt.Sprint(moved.Data); !strings.Contains(got, "failCount:1") || !strings.Contains(got, "服务器 US 的端口 30080 已被占用") {
		t.Error(got)
	}
	if got := f.rules(); got != rules {
		t.Errorf("rules are now %s, were %s", got, rules)
	}
	if a, b, c := f.agents[hk].holds(), f.agents[us].holds(), f.agents[jp].holds(); a != holdsHK || b != holdsUS || c != "" {
		t.Errorf("HK runs %s, had %s; US runs %s, had %s; JP runs %s", a, holdsHK, b, holdsUS, c)
	}
	if got := f.agents[hk].gaveUp(); strings.Contains(got, " 1_1_0") {
		t.Errorf("HK had to interrupt the rule:%s", got)
	}

	f.agents[hk].refusing(map[string]string{":30080": portInUse})
	f.agents[us].refusing(nil)
	for name, out := range map[string]response.R{
		"rule":   f.call(asAdmin(f.h.forwardBatchRedeploy), `{"ids":[1]}`),
		"tunnel": f.call(asAdmin(f.h.tunnelBatchRedeploy), `{"ids":[%d]}`, tunnel),
	} {
		if got := fmt.Sprint(out.Data); !strings.Contains(got, "failCount:1") || !strings.Contains(got, "服务器 HK 的端口 30080 已被占用") {
			t.Errorf("%s sent again: %s", name, got)
		}
	}
	if got := f.rules(); got != rules {
		t.Errorf("rules are now %s, were %s", got, rules)
	}
}

// What cannot be delivered because a server is offline is saved, the panel says
// so, and the server gets it when it is back.
func TestOfflineServerGetsItsRulesLater(t *testing.T) {
	f, hk, us, tunnel := tunnelFleet(t)
	direct := f.tunnel(`{"name":"direct","type":1,"inNodeId":[{"nodeId":%d}]}`, us)
	f.must("a second rule", f.call(asAdmin(f.h.forwardCreate), `{"name":"paused","tunnelId":%d,"inPort":30081,"remoteAddr":"203.0.113.7:81"}`, tunnel))
	f.must("a third", f.call(asAdmin(f.h.forwardCreate), `{"name":"moving","tunnelId":%d,"inPort":30082,"remoteAddr":"203.0.113.7:82"}`, direct))
	f.must("pause", f.call(asAdmin(f.h.forwardPause), `{"id":2}`))
	f.disconnect(hk)
	const missed = "服务器 HK 不在线"
	for what, out := range map[string]response.R{
		"new rule":           f.call(asAdmin(f.h.forwardCreate), `{"name":"new","tunnelId":%d,"inPort":30083,"remoteAddr":"203.0.113.7:83"}`, tunnel),
		"another target":     f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"remoteAddr":"203.0.113.8:80"}`),
		"paused, new target": f.call(asAdmin(f.h.forwardUpdate), `{"id":2,"remoteAddr":"203.0.113.8:81"}`),
		"moved here":         f.call(asAdmin(f.h.forwardBatchChangeTunnel), `{"forwardIds":[3],"targetTunnelId":%d}`, tunnel),
	} {
		if out.Code != 0 || strings.Contains(warningsOf(out), "failCount:1") || !strings.Contains(warningsOf(out), missed) {
			t.Errorf("%s: %+v", what, out)
		}
	}
	for what, out := range map[string]response.R{
		"rule sent again":   f.call(asAdmin(f.h.forwardBatchRedeploy), `{"ids":[1]}`),
		"tunnel sent again": f.call(asAdmin(f.h.tunnelBatchRedeploy), `{"ids":[%d]}`, tunnel),
	} {
		if got := fmt.Sprint(out.Data); !strings.Contains(got, "failCount:1") || strings.Count(got, missed) != 1 {
			t.Errorf("%s: %s", what, got)
		}
	}
	f.h.upgradeMu.Lock()
	clear(f.h.nodeOnlineRedeployAt) // no waiting for the cooldown
	f.h.upgradeMu.Unlock()
	f.connect(hk)
	a := f.agents[hk]
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, want := range []string{"30080 203.0.113.8:80 false", "30081 203.0.113.8:81 true", "30082 203.0.113.7:82 false", "30083 203.0.113.7:83 false"} {
		name := fmt.Sprintf("%d_1_0_tcp", i+1)
		addr, target := "", ""
		if s := a.services[name]; s != nil {
			addr = s["addr"].(string)
			target = s["forwarder"].(map[string]interface{})["nodes"].([]interface{})[0].(map[string]interface{})["addr"].(string)
		}
		if got := fmt.Sprintf("%s %s %v", strings.TrimPrefix(addr, "[::]:"), target, a.paused[name]); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// The panel does not know the other programs of a server. A port it chose
// itself is no reason to give up.
func TestAutomaticPortGivesWay(t *testing.T) {
	f, hk, us, tunnel := tunnelFleet(t)
	for _, id := range []int64{hk, us} {
		if err := f.r.DB().Model(&model.Node{}).Where("id = ?", id).Update("port", "30080-30082").Error; err != nil {
			t.Fatal(err)
		}
	}
	f.agents[hk].refusing(map[string]string{":30081": portInUse})
	create := func(port string) response.R {
		return f.call(asAdmin(f.h.forwardCreate), `{"name":"auto","tunnelId":%d,%s"remoteAddr":"203.0.113.7:81"}`, tunnel, port)
	}
	if out := create(`"inPort":30081,`); out.Code == 0 {
		t.Fatal("took the port that was asked for from another program")
	}
	f.must("automatic port", create(""))
	if got := f.rules(); !strings.Contains(got, fmt.Sprintf("auto@%d→203.0.113.7:81[{%d 30082 }]", tunnel, hk)) {
		t.Fatal(got)
	}

	// A rule that moves keeps its port, unless that is taken there.
	direct := f.tunnel(`{"name":"direct","type":1,"inNodeId":[{"nodeId":%d}]}`, us)
	f.must("on the same port", f.call(asAdmin(f.h.forwardCreate), `{"name":"there","tunnelId":%d,"inPort":30080,"remoteAddr":"203.0.113.7:80"}`, direct))
	if out := f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"tunnelId":%d,"inPort":30080}`, direct); out.Code == 0 {
		t.Fatal("two rules on one port")
	}
	f.agents[us].refusing(map[string]string{":30082": portInUse})
	f.must("moves", f.call(asAdmin(f.h.forwardUpdate), `{"id":1,"tunnelId":%d,"inPort":null}`, direct))
	f.must("moves the other way", f.call(asAdmin(f.h.forwardUpdate), `{"id":%d,"tunnelId":%d,"inPort":null}`, f.ruleID("there"), tunnel))
	want := fmt.Sprintf("web@%d→203.0.113.7:80[{%d 30081 }] auto@%d→203.0.113.7:81[{%d 30082 }] there@%d→203.0.113.7:80[{%d 30080 }]", direct, us, tunnel, hk, tunnel, hk)
	if got := f.rules(); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

// With several servers to choose from, the one that has just gone away must not
// cost a connection.
func TestRulesTryEveryExit(t *testing.T) {
	f, hk, us, tunnel := tunnelFleet(t)
	sg := f.server("SG", "203.0.113.20")
	f.connect(sg)
	retries := func() string {
		a := f.agents[hk]
		a.mu.Lock()
		defer a.mu.Unlock()
		handler := func(name string) interface{} {
			return a.services[name]["handler"].(map[string]interface{})["retries"]
		}
		return fmt.Sprint(handler("1_1_0_tcp"), handler("1_1_0_udp"))
	}
	exits := `[{"nodeId":%[2]d,"protocol":"tls"},{"nodeId":%[3]d,"protocol":"tls"}]`
	for i, tc := range []struct{ what, exits, hops, want string }{
		{"one exit", `[{"nodeId":%[2]d,"protocol":"tls"}]`, `[]`, "<nil> <nil>"},
		{"two exits", exits, `[]`, "1 1"},
		{"one again", `[{"nodeId":%[3]d,"protocol":"tls"}]`, `[]`, "<nil> <nil>"},
		{"two servers in between", `[{"nodeId":%[4]d,"protocol":"tls"}]`, `[` + exits + `]`, "1 1"},
	} {
		last := f.server(fmt.Sprint("last", i), "203.0.113.21")
		f.connect(last)
		f.must(tc.what, f.call(asAdmin(f.h.tunnelUpdate), `{"id":%[5]d,"name":"tls","type":2,"inNodeId":[{"nodeId":%[1]d}],"outNodeId":`+tc.exits+`,"chainNodes":`+tc.hops+`}`, hk, us, sg, last, tunnel))
		if got := retries(); got != tc.want {
			t.Errorf("%s: retries %s, want %s", tc.what, got, tc.want)
		}
	}
}
