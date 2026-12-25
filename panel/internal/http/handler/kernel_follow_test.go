package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// A server refuses what it cannot use and goes on with what it has. So does
// the panel: members must not be sent to a port nobody listens on.
func TestRefusedNodeChangeIsTakenBack(t *testing.T) {
	const reason = "端口 9443（TCP）已被这台服务器上的其他程序占用"
	for name, answer := range map[string]string{
		"found out beforehand":     "新配置无法使用，仍在运行原来的配置: " + reason,
		"found out by a new start": "新配置无法启动，已恢复上一次的配置: " + reason,
	} {
		t.Run(name, func(t *testing.T) {
			c := newCompany(t)
			told := c.alerts()
			agent := c.agents[c.us]
			set := func(answer string) {
				agent.mu.Lock()
				agent.refuse = answer
				agent.mu.Unlock()
			}
			set(answer)
			before, err := c.r.ListNodeInbounds()
			if err != nil {
				t.Fatal(err)
			}
			for what, out := range map[string]response.R{
				"another port": c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["port"] = 9443 })),
				"a new node":   c.call(c.h.inboundCreate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["port"], m["name"] = 9443, "new"; delete(m, "id") })),
				"another exit": c.call(c.h.inboundSplitSave, `{"id":%d,"outboundId":0,"splitRules":[]}`, c.viaSG.ID),
				"new keys":     c.call(c.h.inboundRegenerate, `{"id":%d}`, c.direct.ID),
				"switched off": c.call(c.h.inboundToggle, `{"id":%d,"enabled":false}`, c.direct.ID),
			} {
				if out.Code == 0 || !strings.Contains(out.Msg, reason) || strings.Contains(out.Msg, "原来的配置") {
					t.Errorf("%s: %+v", what, out)
				}
			}
			batch := c.call(c.h.inboundBatchToggle, `{"ids":[%d,%d],"enabled":false}`, c.direct.ID, c.viaSG.ID)
			if got := fmt.Sprint(batch.Data); !strings.Contains(got, "failCount:2") || !strings.Contains(got, "successCount:0") {
				t.Error(got)
			}
			after, err := c.r.ListNodeInbounds()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(before, after) {
				t.Errorf("kept a refused change:\n%+v\n%+v", before, after)
			}
			k, err := c.r.GetNodeKernel(c.usKernel.ID)
			if err != nil || k.Status != kernelStatusRunning || k.AppliedHash != k.ConfigHash || k.LastError != "" {
				t.Fatalf("%+v %v", k, err)
			}

			if messages := told(); len(messages) != 0 {
				t.Errorf("the owner has the answer already: %+v", messages)
			}

			// A member's change cannot be taken back. It is offered again only
			// if the refusal cost nobody a connection, and the owner is told.
			sub, err := c.r.GetSubscription(c.sub)
			if err != nil {
				t.Fatal(err)
			}
			c.call(c.h.subscriptionAssign, `{"id":%d,"expectedTime":%d,"userId":%d,"enabled":false}`, sub.ID, sub.UpdatedTime, sub.UserID)
			c.settle()
			offered := agent.count("KernelApply")
			for range 3 {
				c.h.pollNodeKernels(c.us, false)
				c.settle()
				c.h.syncSubscriptions(time.Now())
			}
			if again := agent.count("KernelApply") - offered; (again > 0) != strings.Contains(answer, "仍在运行") {
				t.Fatalf("offered %d more times", again)
			}
			if messages := told(); len(messages) != 1 || !strings.Contains(messages[0].Message, reason) {
				t.Fatalf("%+v", messages)
			}
			set("")
			if strings.Contains(answer, "仍在运行") {
				c.h.pollNodeKernels(c.us, false)
				c.settle()
				if strings.Contains(agent.config("xray"), sub.UUID) {
					t.Fatal("the member still gets in")
				}
			}
		})
	}
}

// The same goes for policies, which are part of what a server is sent.
func TestRefusedPolicyIsTakenBack(t *testing.T) {
	c := newCompany(t)
	told := c.alerts()
	agent := c.agents[c.us]
	refuse := func(answer string) {
		agent.mu.Lock()
		agent.refuse = answer
		agent.mu.Unlock()
	}
	policies := func() []model.RoutePolicy {
		t.Helper()
		list, err := c.r.ListRoutePolicies()
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	before := policies()
	draft := fmt.Sprintf(`{"id":%d,"updatedTime":%d,"name":"AI over SG","memberIds":[%d],"outboundId":%d,"splitRules":[]}`, before[0].ID, before[0].UpdatedTime, c.member, c.exit.ID)
	refuse("新配置无法使用，仍在运行原来的配置: no such list")
	for what, out := range map[string]response.R{
		"changed":    c.call(c.h.routePolicySave, "%s", draft),
		"taken away": c.call(c.h.routePolicyAssign, `{"userId":%d,"policyId":0}`, c.member),
	} {
		if out.Code == 0 || !strings.Contains(out.Msg, "服务器「US」不接受：no such list") {
			t.Errorf("%s: %+v", what, out)
		}
		if after := policies(); !reflect.DeepEqual(after, before) {
			t.Fatalf("%s: kept\n%+v\n%+v", what, after, before)
		}
		c.expectFresh(what)
	}
	k, err := c.r.GetNodeKernel(c.usKernel.ID)
	if err != nil || k.Status != kernelStatusRunning || k.LastError != "" {
		t.Fatalf("%+v %v", k, err)
	}
	refuse("")
	c.must("the same draft again", c.call(c.h.routePolicySave, "%s", draft))
	c.must("nobody left", c.call(c.h.routePolicyAssign, `{"userId":%d,"policyId":0}`, c.member))

	refuse("新配置无法使用，仍在运行原来的配置: no such list")
	out := c.call(c.h.routePolicySave, `{"name":"new","memberIds":[%d],"outboundId":%d,"splitRules":[]}`, c.member, c.exit.ID)
	if list := policies(); out.Code == 0 || len(list) != 1 {
		t.Fatalf("%+v %+v", out, list)
	}
	c.expectFresh("no new policy")
	if messages := told(); len(messages) != 0 {
		t.Errorf("the owner has the answer already: %+v", messages)
	}
}

// Whoever dials a node changes over when its server has the change, not
// before, also when that takes until the server is back.
func TestExitUsersFollowItsServer(t *testing.T) {
	c := newCompany(t)
	c.disconnect(c.sg)
	c.must("port", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.exit, func(m map[string]interface{}) { m["port"] = 18600 })))
	c.must("a change on US", c.call(c.h.inboundSplitSave, `{"id":%d,"outboundId":%d,"splitRules":[]}`, c.viaSG.ID, c.exit.ID))
	c.connect(c.sg)
	c.settle()
	c.expectFresh("SG is back")
	if got := c.dials(); got != "map[18600:true]" {
		t.Fatal(got)
	}
	c.disconnect(c.sg)
	c.must("keys", c.call(c.h.inboundRegenerate, `{"id":%d}`, c.exit.ID))
	c.connect(c.sg)
	c.settle()
	c.expectFresh("SG is back with new keys")

	// The answer of SG comes too late: the status check finds out.
	c.disconnect(c.sg)
	c.must("port", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.exit, func(m map[string]interface{}) { m["port"] = 18700 })))
	if got := c.dials(); got != "map[18600:true]" {
		t.Fatalf("US changed over before SG did: %s", got)
	}
	payload, hash, err := c.h.buildKernelApplyPayload(c.sgKernel)
	if err != nil {
		t.Fatal(err)
	}
	payload["hash"] = hash
	sg := c.agents[c.sg]
	sg.mu.Lock()
	sg.applied["xray"] = payload
	sg.applied["xray"]["enabled"] = true
	sg.mu.Unlock()
	c.connect(c.sg)
	c.settle()
	if got := c.dials(); got != "map[18700:true]" {
		t.Fatal(got)
	}
}

// A policy says "AI through SG". For a member who enters at that very node the
// traffic has arrived.
func TestPolicyExitThatIsTheEntryItself(t *testing.T) {
	c := newCompany(t)
	c.disconnect(c.us) // only SG matters here
	in := realityEntry
	in.Port = 9443
	both := seedChainInbound(t, c.r, c.sgKernel, "SG for all", in, 0)
	group := idOf(c.must("group", c.call(c.h.nodeGroupSave, `{"name":"SG","inboundIds":[%d]}`, both.ID)))
	bob := idOf(c.must("member", c.call(c.h.memberCreate, `{"username":"bob","password":"Passw0rd-1","subscriptionIds":[%d]}`,
		idOf(c.must("subscription", c.call(c.h.subscriptionSave, `{"name":"bob","groupIds":[%d]}`, group))))))
	policy := idOf(c.must("policy", c.call(c.h.routePolicySave,
		`{"name":"through SG","memberIds":[%d],"outboundId":%d,"splitRules":[{"categories":["openai"],"action":"proxy","outboundId":%d},{"categories":["bt"],"action":"block"}]}`, bob, both.ID, both.ID)))
	c.expectFresh("policy")
	leaves := func() string {
		t.Helper()
		row, err := c.r.GetNodeInbound(both.ID)
		if err != nil {
			t.Fatal(err)
		}
		list, err := c.r.ListRoutePolicies()
		if err != nil {
			t.Fatal(err)
		}
		p := list[slices.IndexFunc(list, func(p model.RoutePolicy) bool { return p.ID == policy })]
		route := policyRoute(*row, p)
		out := fmt.Sprint(route.OutboundID)
		for _, r := range rowSplitRules(route) {
			out += fmt.Sprint(" ", r.Action, r.OutboundID)
		}
		return out
	}
	if got := leaves(); got != "0 direct0 block0" {
		t.Fatal(got)
	}
	if cfg := c.agents[c.sg].config("xray"); strings.Contains(cfg, "203.0.113.20") || strings.Contains(cfg, `"address": "127.0.0.1"`) {
		t.Fatal("SG dials itself:\n" + cfg)
	}

	// The node has an exit of its own: that is where its traffic goes on to.
	next := seedChainInbound(t, c.r, c.usKernel, "next", kernel.Inbound{Protocol: kernel.ProtocolShadowsocks, Port: 18444}, 0)
	c.must("own exit", c.call(c.h.inboundSplitSave, `{"id":%d,"outboundId":%d,"splitRules":[]}`, both.ID, next.ID))
	c.expectFresh("own exit")
	if got, want := leaves(), fmt.Sprintf("%d proxy%d block0", next.ID, next.ID); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	if cfg := c.agents[c.sg].config("xray"); !strings.Contains(cfg, "198.51.100.10") {
		t.Fatal("SG does not use its exit:\n" + cfg)
	}
}

func TestMemberMovesToAnotherPolicy(t *testing.T) {
	c := newCompany(t)
	other := idOf(c.must("policy", c.call(c.h.routePolicySave, `{"name":"no BT","memberIds":[],"outboundId":0,"splitRules":[{"categories":["bt"],"action":"block"}]}`)))
	members := func() string {
		t.Helper()
		list, err := c.r.ListRoutePolicies()
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, p := range list {
			out += fmt.Sprint(p.Name, p.MemberIDs, " ")
		}
		return strings.TrimSpace(out)
	}
	move := func(policy int64) response.R {
		return c.call(c.h.routePolicyAssign, `{"userId":%d,"policyId":%d}`, c.member, policy)
	}
	alice := fmt.Sprintf("[%d]", c.member)

	before := c.agents[c.us].count("KernelApply")
	c.must("move", move(other))
	c.expectFresh("moved")
	if got := members(); got != "AI over SG[] no BT"+alice {
		t.Fatal(got)
	}
	if n := c.agents[c.us].count("KernelApply") - before; n != 1 {
		t.Errorf("%d pushes instead of one", n)
	}
	if cfg := c.agents[c.us].config("xray"); !strings.Contains(cfg, "bittorrent") || strings.Contains(cfg, "openai") {
		t.Fatal(cfg)
	}
	c.must("none", move(0))
	c.expectFresh("no policy")
	if got := members(); got != "AI over SG[] no BT[]" {
		t.Fatal(got)
	}
	c.must("again", move(0))

	// A rule that names the member would be left without anybody.
	list, err := c.r.ListRoutePolicies()
	if err != nil {
		t.Fatal(err)
	}
	c.must("named", c.call(c.h.routePolicySave, `{"id":%d,"updatedTime":%d,"name":"no BT","memberIds":[%d],"outboundId":0,"splitRules":[{"categories":["bt"],"action":"block","memberScope":"selected","memberIds":[%d]}]}`,
		other, list[1].UpdatedTime, c.member, c.member))
	if out := move(0); out.Code == 0 || !strings.Contains(out.Msg, "将影响第 1 条") {
		t.Fatal(out)
	}
	if out := c.call(c.h.routePolicyAssign, `{"userId":999,"policyId":%d}`, other); out.Code == 0 {
		t.Fatal(out)
	}
	if got := members(); got != "AI over SG[] no BT"+alice {
		t.Fatal(got)
	}
	c.must("confirmed", c.call(c.h.routePolicyAssign, `{"userId":%d,"policyId":0,"confirmRemoval":true}`, c.member))
	if list, err = c.r.ListRoutePolicies(); err != nil || members() != "AI over SG[] no BT[]" || list[1].SplitRules != "[]" {
		t.Fatal(members(), list[1].SplitRules, err)
	}
}

// Relay lines lead to a node over tunnels and rules that can be changed on
// their own pages.
func TestNodesFollowTheirRelayLines(t *testing.T) {
	c := newCompany(t)
	hk, jp := c.server("HK", "192.0.2.30"), c.server("JP", "192.0.2.40")
	c.connect(hk)
	c.connect(jp)
	admin := func(serve http.HandlerFunc) func(http.ResponseWriter, *http.Request) {
		serve = c.h.followRelays(serve)
		return func(w http.ResponseWriter, r *http.Request) { serve(w, withClaims(r, 1)) }
	}
	tunnel := func(name string) int64 {
		t.Helper()
		var row model.Tunnel
		if err := c.r.DB().Where("name = ?", name).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	c.must("port forward", c.call(admin(c.h.tunnelCreate), `{"name":"front","type":1,"inNodeId":[{"nodeId":%d}],"outNodeId":[]}`, hk))
	c.must("tunnel", c.call(admin(c.h.tunnelCreate), `{"name":"tls","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, hk, c.us))
	for _, name := range []string{"front", "tls"} {
		c.must("relay", c.call(admin(c.h.inboundRelayCreate), `{"inboundId":%d,"tunnelId":%d}`, c.direct.ID, tunnel(name)))
	}
	c.must("allowlist", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["relayWhitelist"] = true })))
	targets := func() string {
		t.Helper()
		relays, err := c.r.ListInboundRelays(c.direct.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, rel := range relays {
			out = append(out, rel.RemoteAddr)
		}
		return strings.Join(out, " ")
	}
	c.expectFresh("relays")
	if got := targets(); got != "198.51.100.10:443 127.0.0.1:443" {
		t.Fatal(got)
	}
	// The relays send PROXY protocol once the node expects it: not earlier,
	// and also when its server gets the change after a break.
	sending := func() string {
		t.Helper()
		var forwards []model.Forward
		if err := c.r.DB().Order("id").Find(&forwards).Error; err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, f := range forwards {
			out += fmt.Sprint(f.ProxyProtocolSend)
		}
		return out
	}
	expects := func(on bool) response.R {
		return c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["acceptProxyProtocol"] = on }))
	}
	c.must("PROXY protocol", expects(true))
	if got := sending(); got != "11" {
		t.Fatal(got)
	}
	c.disconnect(c.us)
	c.must("off while US is away", expects(false))
	if got := sending(); got != "11" {
		t.Fatal(got)
	}
	c.connect(c.us)
	c.settle()
	if got := sending(); got != "00" {
		t.Fatal(got)
	}
	c.expectFresh("US is back")
	c.must("another entry", c.call(admin(c.h.tunnelUpdate), `{"id":%d,"name":"front","type":1,"inNodeId":[{"nodeId":%d}],"outNodeId":[]}`, tunnel("front"), jp))
	c.expectFresh("the line enters at JP")
	c.must("another exit", c.call(admin(c.h.tunnelUpdate), `{"id":%d,"name":"tls","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, tunnel("tls"), hk, jp))
	c.expectFresh("the tunnel leaves at JP")
	if got := targets(); got != "198.51.100.10:443 198.51.100.10:443" {
		t.Fatal(got)
	}

	// The server of a relay that is away during a change gets it when it is back.
	dials := func(server int64) string {
		c.agents[server].mu.Lock()
		defer c.agents[server].mu.Unlock()
		raw, err := json.Marshal(c.agents[server].services)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	c.disconnect(jp)
	c.must("port", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["port"] = 8555 })))
	if got := dials(jp); !strings.Contains(got, "198.51.100.10:443") || strings.Contains(got, "8555") {
		t.Fatal(got)
	}
	c.h.upgradeMu.Lock()
	delete(c.h.nodeOnlineRedeployAt, jp) // no waiting for the cooldown
	c.h.upgradeMu.Unlock()
	c.connect(jp)
	c.settle()
	if got := dials(jp); !strings.Contains(got, "198.51.100.10:8555") || strings.Contains(got, "198.51.100.10:443") {
		t.Fatal(got)
	}
	c.expectFresh("JP is back")

	// A server that is part of a tunnel stays.
	if out := c.call(admin(c.h.nodeDelete), `{"id":%d}`, jp); out.Code == 0 || !strings.Contains(out.Msg, "「front」") || !strings.Contains(out.Msg, "「tls」") {
		t.Fatal(out)
	}
	relays, err := c.r.ListInboundRelays(c.direct.ID)
	if err != nil {
		t.Fatal(err)
	}
	c.must("rule deleted", c.call(admin(c.h.forwardDelete), `{"id":%d}`, relays[0].ForwardID))
	c.expectFresh("one line less")

	// A line goes with its tunnel. The nodes that lose one are named before.
	preview := c.must("preview", c.call(c.h.tunnelDeletePreview, `{"id":%d}`, tunnel("tls")))
	if got := fmt.Sprint(preview.Data); !strings.Contains(got, "relayNodes:[direct]") {
		t.Fatal(got)
	}
	c.must("tunnel deleted", c.call(admin(c.h.tunnelDelete), `{"id":%d}`, tunnel("tls")))
	c.expectFresh("no line left")
	if left, err := c.r.ListInboundRelays(0); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}

	// The server with the node goes, and with it the rules on other servers.
	c.must("relay", c.call(admin(c.h.inboundRelayCreate), `{"inboundId":%d,"tunnelId":%d}`, c.direct.ID, tunnel("front")))
	c.must("US deleted", c.call(admin(c.h.nodeDelete), `{"id":%d}`, c.us))
	c.expectFresh("US deleted")
	var forwards int64
	if err := c.r.DB().Model(&model.Forward{}).Count(&forwards).Error; err != nil || forwards != 0 || len(c.agents[jp].services) != 0 {
		t.Fatal(forwards, c.agents[jp].services, err)
	}
}

// A member who reaches another node through this one speaks TLS under that
// node's name, often a borrowed one. Xray must not go to the borrowed site.
func TestChainedMembersReachTheNodeTheyAskFor(t *testing.T) {
	c := newCompany(t)
	keeps := func() string {
		t.Helper()
		var cfg struct {
			Inbounds []struct {
				Port     json.Number `json:"port"`
				Sniffing struct {
					RouteOnly bool `json:"routeOnly"`
				} `json:"sniffing"`
			} `json:"inbounds"`
		}
		if err := json.Unmarshal([]byte(c.agents[c.us].config("xray")), &cfg); err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, in := range cfg.Inbounds {
			out += fmt.Sprint(in.Port, in.Sniffing.RouteOnly, " ")
		}
		return strings.TrimSpace(out)
	}
	save := func(options string) {
		t.Helper()
		sub, err := c.r.GetSubscription(c.sub)
		if err != nil {
			t.Fatal(err)
		}
		c.must("subscription", c.call(c.h.subscriptionSave, `{"id":%d,"expectedTime":%d,"name":"phone","groupIds":[%d],"options":%s}`, sub.ID, sub.UpdatedTime, c.group, options))
		c.expectFresh(options)
	}
	if got := keeps(); got != "443false 8443false" {
		t.Fatal(got)
	}
	save(`{"chainRelayNames":["direct"],"chainLandingNames":["via SG"]}`)
	if got := keeps(); got != "443true 8443true" {
		t.Fatal(got)
	}
	save(`{"chainRelaySources":[7],"chainLandingOwn":true}`) // through other people's nodes
	if got := keeps(); got != "443false 8443false" {
		t.Fatal(got)
	}
}
