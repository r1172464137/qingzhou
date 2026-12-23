package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

func TestMemberRoutePolicy(t *testing.T) {
	agent := newCleanupAgent(t)
	r := agent.h.repo
	if err := r.DB().Exec("UPDATE node SET server_ip = '198.51.100.1', server_ip_v4 = '198.51.100.1' WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	h := New(r, "unit-test-secret")
	h.wsServer = agent.h.wsServer
	mux := http.NewServeMux()
	h.Register(mux)
	router := middleware.JWT(middleware.AuthOptions{JWTSecret: "unit-test-secret", GetUserAuthState: h.GetUserAuthState})(mux)
	admin := mustGenerateConfigAccessToken(t, 1, "admin_user", 0)
	post := func(path, body string) response.R {
		t.Helper()
		return githubPost(t, router, admin, "/api/v1/"+path, body)
	}
	front := seedChainKernel(t, r, 1, kernel.TypeXray)
	back := seedChainKernel(t, r, seedRelayTargetNode(t, r, "back", "203.0.113.10"), kernel.TypeSingbox)
	entry := seedChainInbound(t, r, front, "entry", kernel.Inbound{Protocol: kernel.ProtocolVLESS, Port: 8443, Security: kernel.Security{Type: kernel.SecurityNone}}, 0)
	target := seedChainInbound(t, r, back, "landing", kernel.Inbound{Protocol: kernel.ProtocolVLESS, Port: 443, Security: kernel.Security{Type: kernel.SecurityNone}}, 0)
	group := post("subscription/group/save", fmt.Sprintf(`{"name":"入口","inboundIds":[%d]}`, entry.ID))
	gid := int64(group.Data.(map[string]interface{})["id"].(float64))
	sub := post("subscription/save", fmt.Sprintf(`{"name":"移动","groupIds":[%d]}`, gid))
	sid := int64(sub.Data.(map[string]interface{})["id"].(float64))
	if out := post("member/create", fmt.Sprintf(`{"username":"alice","password":"test-pass","subscriptionIds":[%d]}`, sid)); out.Code != 0 {
		t.Fatal(out)
	}
	before, _ := r.GetSubscription(sid)
	save := func(id, via, uid int64) response.R {
		t.Helper()
		return post("route-policy/save", fmt.Sprintf(`{"id":%d,"name":"规则","memberIds":[%d],"outboundId":%d,"splitRules":[{"domains":["example.org"],"action":"block"}]}`, id, uid, via))
	}
	for _, bad := range [][2]int64{{entry.ID, before.UserID}, {99999, before.UserID}, {target.ID, 99999}} {
		if out := save(0, bad[0], bad[1]); out.Code == 0 {
			t.Fatalf("invalid policy accepted: %v", bad)
		}
	}
	if out := save(0, target.ID, before.UserID); out.Code != 0 {
		t.Fatal(out)
	}
	if out := save(0, 0, before.UserID); out.Code == 0 {
		t.Fatal("member assigned twice")
	}
	list := post("route-policy/list", `{}`)
	items := list.Data.([]interface{})
	if len(items) != 1 {
		t.Fatal(list)
	}
	id := int64(items[0].(map[string]interface{})["id"].(float64))
	config := func() string {
		t.Helper()
		commands := agent.commandsOfType("KernelApply")
		if len(commands) == 0 {
			t.Fatal("no configuration received by the entry agent")
		}
		var payload struct {
			Files []kernel.File `json:"files"`
		}
		if err := json.Unmarshal(commands[len(commands)-1].Data, &payload); err != nil || len(payload.Files) == 0 {
			t.Fatal("missing agent configuration", err)
		}
		return payload.Files[0].Content
	}
	cfg := config()
	if !strings.Contains(cfg, "domain:example.org") || !strings.Contains(cfg, "203.0.113.10") || !strings.Contains(cfg, fmt.Sprintf("u%d@qingzhou", sid)) {
		t.Fatal(cfg)
	}
	if h.chainInUseMessage(target) == "" {
		t.Fatal("must protect active exit")
	}
	applies := len(agent.commandsOfType("KernelApply"))
	negated := post("route-policy/save", fmt.Sprintf(`{"id":%d,"name":"否定属性","memberIds":[%d],"splitRules":[{"geosite":["google@!cn"],"action":"block"}]}`, id, before.UserID))
	if negated.Code == 0 || !strings.Contains(negated.Msg, "无法排除 cn") || len(agent.commandsOfType("KernelCheck")) != 0 {
		t.Fatal("Xray has no attribute negation", negated)
	}
	custom := post("route-policy/save", fmt.Sprintf(`{"id":%d,"name":"尝试高级分类","memberIds":[%d],"splitRules":[{"geosite":["geolocation-!cn","google@cn"],"action":"block"}]}`, id, before.UserID))
	if custom.Code == 0 || !strings.Contains(custom.Msg, "升级 Agent") || len(agent.commandsOfType("KernelCheck")) != 1 || len(agent.commandsOfType("KernelApply")) != applies {
		t.Fatal("an agent without KernelCheck must not receive a live apply", custom)
	}
	policies, err := r.ListRoutePolicies()
	if err != nil || len(policies) != 1 || policies[0].Name != "规则" || !strings.Contains(policies[0].SplitRules, "example.org") {
		t.Fatal("failed preflight changed active policy", err, policies)
	}
	if out := post("inbound/split", fmt.Sprintf(`{"id":%d,"outboundId":%d,"splitRules":[]}`, target.ID, entry.ID)); out.Code == 0 || !strings.Contains(out.Msg, "循环") {
		t.Fatal("editing an exit created a loop through the member policy", out)
	}
	if out := post("route-policy/save", fmt.Sprintf(`{"name":"显式","memberIds":[],"splitRules":[{"domains":["a.net"],"action":"direct","inboundScope":"selected","inboundIds":[%d],"disabled":true}]}`, entry.ID)); out.Code != 0 {
		t.Fatal(out)
	}
	shared := *entry
	shared.Enabled = 0
	shared.Protocol = kernel.ProtocolShadowsocks
	if err := h.checkRouteRow(shared, nil); err == nil || !strings.Contains(err.Error(), "指定入口") {
		t.Fatal("disabled rule lost its selected entry", err)
	}
	conflict := post("member/update", fmt.Sprintf(`{"id":%d,"enabled":true,"subscriptionIds":[1,%d]}`, before.UserID, sid))
	if conflict.Code == 0 || !strings.Contains(conflict.Msg, "自己") {
		t.Fatal("all-nodes subscription includes its own exit", conflict)
	}
	if out := post("subscription/group/save", fmt.Sprintf(`{"id":%d,"name":"入口","sourceAll":true}`, gid)); out.Code == 0 {
		t.Fatal("group change created a loop")
	}
	target.RelayWhitelist = 1
	if err := r.SaveNodeInbound(target); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(h.inboundAllowList(*target), ","), "198.51.100.1/32") {
		t.Fatal("missing entry in exit whitelist")
	}
	del := func() response.R { return post("route-policy/delete", fmt.Sprintf(`{"id":%d}`, id)) }
	if del().Code == 0 {
		t.Fatal("cannot delete an assigned policy")
	}
	if out := save(id, 0, before.UserID); out.Code != 0 || strings.Contains(config(), "203.0.113.10") {
		t.Fatal("change exit", out)
	}
	if out := post("route-policy/save", fmt.Sprintf(`{"id":%d,"name":"规则","memberIds":[],"splitRules":[]}`, id)); out.Code != 0 || strings.Contains(config(), "domain:example.org") {
		t.Fatal("inherit entry", out)
	}
	if out := post("route-policy/save", fmt.Sprintf(`{"id":%d,"name":"备用","outboundId":%d,"memberIds":[],"splitRules":[]}`, id, target.ID)); out.Code != 0 {
		t.Fatal(out)
	}
	if h.chainInUseMessage(target) == "" {
		t.Fatal("even unassigned policies must retain their exits")
	}
	if out := del(); out.Code != 0 {
		t.Fatal(out)
	}
	if out := save(0, target.ID, 1); out.Code != 0 {
		t.Fatal("administrator must be able to use a policy", out)
	}
	after, _ := r.GetSubscription(sid)
	if before.Token != after.Token || before.UUID != after.UUID {
		t.Fatal("routing changed subscription credentials")
	}
}

func TestInstalledVersionForLatestRules(t *testing.T) {
	k := &model.NodeKernel{Version: "latest", InstalledVersion: "sing-box version 1.12.8", KernelType: kernel.TypeSingbox}
	if kernelCaps(effectiveKernelVersion(k)).SingboxHTTPClient {
		t.Fatal("sent 1.14-only fields to 1.12")
	}
	k.InstalledVersion = "1.11.9"
	rule := kernel.SplitRule{AllTargets: true, Network: "udp", Ports: "443", Action: kernel.SplitBlock}
	if validateRuleKernel(rule, k.KernelType, effectiveKernelVersion(k)) == nil {
		t.Fatal("ignored installed version")
	}
	k.Version = "1.14.1"
	if !kernelCaps(effectiveKernelVersion(k)).SingboxHTTPClient {
		t.Fatal("upgrade ignored requested version")
	}
}
