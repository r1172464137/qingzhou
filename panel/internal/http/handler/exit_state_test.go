package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

func TestBrokenExitsShowUpWhereTheyAreUsed(t *testing.T) {
	h, r := setupLatencyHandler(t, "")
	vless := kernel.Inbound{Protocol: kernel.ProtocolVLESS, Port: 443, Security: kernel.Security{Type: kernel.SecurityNone}}
	servers, kernels := map[string]int64{}, map[string]*model.NodeKernel{}
	for i, name := range []string{"front", "back", "far"} {
		servers[name] = mustCreateRelayNode(t, r, name, fmt.Sprintf("198.51.100.%d", i+1))
		kernels[name] = seedChainKernel(t, r, servers[name], kernel.TypeXray)
	}
	exit := seedChainInbound(t, r, kernels["back"], "exit", vless, 0)
	entry := seedChainInbound(t, r, kernels["front"], "entry", vless, exit.ID)
	plainIn := vless
	plainIn.Port = 8443
	plain := seedChainInbound(t, r, kernels["front"], "plain", plainIn, 0)

	set := func(row interface{}, column string, value interface{}) {
		t.Helper()
		if err := r.DB().Model(row).Update(column, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range kernels {
		set(&model.NodeKernel{ID: k.ID}, "status", "running")
	}
	// A member whose policy sends one site through the exit.
	now := time.Now().UnixMilli()
	user := model.User{User: "alice", RoleID: 2, Status: 1, CreatedTime: now}
	if err := r.DB().Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Code int
		Msg  string
		Data struct {
			ID          int64
			UpdatedTime int64
		}
	}
	call := func(body string) {
		t.Helper()
		if saved.Code != 0 {
			t.Fatalf("%s: %+v", body, saved)
		}
	}
	post(t, h.nodeGroupSave, fmt.Sprintf(`{"name":"all","inboundIds":[%d,%d]}`, entry.ID, plain.ID), &saved)
	call("group")
	post(t, h.subscriptionSave, fmt.Sprintf(`{"name":"phone","groupIds":[%d],"assignTo":%d}`, saved.Data.ID, user.ID), &saved)
	call("subscription")
	rule := fmt.Sprintf(`{"domains":["a.org"],"action":"proxy","outboundId":%d}`, exit.ID)
	policy := func(id, updated int64, rules string) string {
		return fmt.Sprintf(`{"id":%d,"updatedTime":%d,"name":"vip","memberIds":[%d],"outboundId":0,"splitRules":[%s]}`, id, updated, user.ID, rules)
	}
	post(t, h.routePolicySave, fmt.Sprintf(`{"name":"vip","memberIds":[%d],"outboundId":0,"splitRules":[%s]}`, user.ID, rule), &saved)
	call("policy")
	vip, vipTime := saved.Data.ID, saved.Data.UpdatedTime

	type problem struct {
		ID           int64
		Name, Reason string
		Default      bool
	}
	want := func(when, reason string) {
		t.Helper()
		var nodes struct {
			Data []struct {
				ID           int64
				ExitProblems []problem
			}
		}
		post(t, h.inboundList, `{}`, &nodes)
		for _, n := range nodes.Data {
			got := ""
			if len(n.ExitProblems) > 0 {
				if p := n.ExitProblems[0]; p.ID != exit.ID || !p.Default {
					t.Errorf("%s: %+v", when, p)
				}
				got = n.ExitProblems[0].Reason
			}
			if expected := map[bool]string{true: reason}[n.ID == entry.ID]; got != expected {
				t.Errorf("%s: node %d says %q, want %q", when, n.ID, got, expected)
			}
		}
		var policies struct {
			Data []struct {
				ExitProblems []problem
			}
		}
		post(t, h.routePolicyList, `{}`, &policies)
		if p := policies.Data[0].ExitProblems; (len(p) > 0) != (reason != "") || len(p) > 0 && (p[0].Reason != reason || p[0].Default || p[0].Name != "exit") {
			t.Errorf("%s: policy says %+v", when, p)
		}
		var dash struct {
			Data struct {
				BrokenExits []struct {
					Kind, Name, Exit, Reason string
					Default                  bool
				}
			}
		}
		post(t, h.dashboard, `{}`, &dash)
		var got []string
		for _, e := range dash.Data.BrokenExits {
			got = append(got, fmt.Sprintf("%s %s %s %v", e.Kind, e.Name, e.Exit, e.Default))
		}
		expected := "inbound entry exit true, policy vip exit false"
		if reason == "" {
			expected = ""
		}
		if strings.Join(got, ", ") != expected {
			t.Errorf("%s: dashboard says %q", when, got)
		}
	}
	want("everything up", "")
	set(&model.Node{ID: servers["back"]}, "status", 0)
	want("server offline", "服务器离线")
	// Not the kernel is to blame for a change that waits for the server.
	set(&model.NodeKernel{ID: kernels["back"].ID}, "status", "pending")
	want("server offline, a change waits", "服务器离线")
	set(&model.NodeKernel{ID: kernels["back"].ID}, "status", "running")
	set(&model.Node{ID: servers["back"]}, "status", 1)
	set(&model.NodeKernel{ID: kernels["back"].ID}, "status", "stopped")
	want("kernel stopped", "内核未运行")
	set(&model.NodeKernel{ID: kernels["back"].ID}, "status", "running")

	// Both servers are up, but there is no way from one to the other.
	set(&model.Node{ID: servers["front"]}, "status", 1)
	ping, through := nodeLatencyPing, false
	var dialled []string
	nodeLatencyPing = func(_ *Handler, node int64, host string, port int) (map[string]interface{}, error) {
		dialled = append(dialled, fmt.Sprint(node == servers["front"], " ", host, ":", port))
		return map[string]interface{}{"success": through, "averageTime": 5.0}, nil
	}
	retry := exitProbeRetry
	exitProbeRetry = 0
	t.Cleanup(func() { nodeLatencyPing, exitProbeRetry = ping, retry })
	round := func() {
		t.Helper()
		if err := h.probeExits(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	round()
	want("no way to the exit", "从「front」连不上")
	if strings.Join(dialled, ", ") != "true 198.51.100.2:443, true 198.51.100.2:443" {
		t.Error(dialled)
	}
	through = true
	round()
	want("the way is back", "")

	// The exit passes the traffic on: its own exit counts as well.
	next := seedChainInbound(t, r, kernels["far"], "next", vless, 0)
	set(&model.NodeInbound{ID: exit.ID}, "outbound_id", next.ID)
	want("two exits, both up", "")
	set(&model.NodeInbound{ID: next.ID}, "enabled", 0)
	var nodes struct {
		Data []struct {
			ID           int64
			ExitProblems []problem
		}
	}
	post(t, h.inboundList, `{}`, &nodes)
	for _, n := range nodes.Data {
		reason := map[int64]string{exit.ID: "已停用", entry.ID: "它的出口「next」已停用"}[n.ID]
		if (len(n.ExitProblems) > 0) != (reason != "") || reason != "" && n.ExitProblems[0].Reason != reason {
			t.Errorf("node %d: %+v, want %q", n.ID, n.ExitProblems, reason)
		}
	}
	// Two nodes that lead to each other must not keep the panel busy.
	set(&model.NodeInbound{ID: next.ID}, "enabled", 1)
	set(&model.NodeInbound{ID: next.ID}, "outbound_id", exit.ID)
	if got := h.newExitCheck([]model.NodeInbound{{ID: 1, Enabled: 1, OutboundID: 2}, {ID: 2, Enabled: 1, OutboundID: 1}}, map[int64]nodeState{1: {status: "running"}, 2: {status: "running"}}).reason(exitUse{exit: 1}); got != "" {
		t.Error(got)
	}
	set(&model.NodeInbound{ID: next.ID}, "outbound_id", 0)

	// The policy replaces the exit of "entry". A rule for all of its traffic
	// brings it back, and such a rule can be saved.
	overridden := func() string {
		t.Helper()
		var list struct {
			Data []struct {
				UpdatedTime int64
				Overridden  []struct {
					ID, ExitID           int64
					Name, ExitName, Goes string
					Rule                 int
				}
			}
		}
		post(t, h.routePolicyList, `{}`, &list)
		vipTime = list.Data[0].UpdatedTime
		var out []string
		for _, o := range list.Data[0].Overridden {
			if o.ID != entry.ID || o.ExitID != exit.ID {
				t.Errorf("%+v", o)
			}
			out = append(out, fmt.Sprintf("%s > %s, goes %s by %d", o.Name, o.ExitName, o.Goes, o.Rule))
		}
		return strings.Join(out, ", ")
	}
	if got := overridden(); got != "entry > exit, goes 直连 by 0" {
		t.Fatal(got)
	}
	// A rule for some of its traffic does not.
	mail := fmt.Sprintf(`{"allTargets":true,"inboundScope":"selected","inboundIds":[%d],"network":"tcp","ports":"25,465","action":"block"}`, entry.ID)
	post(t, h.routePolicySave, policy(vip, vipTime, rule+","+mail), &saved)
	call("rule for the mail ports of an entry")
	if got := overridden(); got != "entry > exit, goes 直连 by 0" {
		t.Fatal(got)
	}
	keep := fmt.Sprintf(`{"allTargets":true,"inboundScope":"selected","inboundIds":[%d],"action":"proxy","outboundId":%d}`, entry.ID, exit.ID)
	post(t, h.routePolicySave, policy(vip, vipTime, rule+","+keep), &saved)
	call("rule for all traffic of an entry")
	if got := overridden(); got != "" {
		t.Fatal(got)
	}
	// The node gets another exit, the rule still leads to the old one.
	set(&model.NodeInbound{ID: entry.ID}, "outbound_id", next.ID)
	exit, next = next, exit
	if got := overridden(); got != "entry > next, goes exit by 2" {
		t.Fatal(got)
	}
	exit, next = next, exit
	set(&model.NodeInbound{ID: entry.ID}, "outbound_id", exit.ID)
	// Without the entries it would be a second default exit.
	post(t, h.routePolicySave, policy(vip, vipTime, rule+`,{"allTargets":true,"action":"block"}`), &saved)
	if saved.Code == 0 {
		t.Fatal("a rule for all traffic was accepted")
	}
}
