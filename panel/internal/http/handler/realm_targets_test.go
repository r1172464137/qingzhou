package handler

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go-backend/internal/http/client"
	"go-backend/internal/store/model"
	"go-backend/internal/ws"
)

// realm itself would go on sending every second connection to a target that is
// gone.
func TestRealmLeavesOutATargetThatIsDown(t *testing.T) {
	f := newFleet(t)
	server := f.server("HK", "192.0.2.10")
	f.connect(server)
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":"realm","type":1,"engine":"realm","inNodeId":[{"nodeId":%d}]}`, server))
	f.must("rule", f.call(asAdmin(f.h.forwardCreate), `{"name":"web","tunnelId":%d,"inPort":30080,"strategy":"round","remoteAddr":"203.0.113.7:80,203.0.113.8:80"}`, f.idByName("tunnel", "realm")))
	agent := f.agents[server]

	down, silent := "", false
	original := tcpPingSend
	defer func() { tcpPingSend = original }()
	tcpPingSend = func(_ *Handler, _ int64, data interface{}, _ time.Duration) (ws.CommandResult, error) {
		target := data.(map[string]interface{})
		if silent {
			return ws.CommandResult{}, errTCPPingQueueTimeout
		}
		return ws.CommandResult{Success: true, Data: map[string]interface{}{"success": !strings.Contains(down, target["ip"].(string))}}, nil
	}
	uses := func(step string, want ...string) {
		t.Helper()
		config := agent.config("realm")
		for _, ip := range []string{"203.0.113.7", "203.0.113.8"} {
			if strings.Contains(config, ip) != strings.Contains(strings.Join(want, " "), ip) {
				t.Fatalf("%s: want %v in\n%s", step, want, config)
			}
		}
	}
	check := func(times int) {
		for range times {
			f.h.checkRealmTargets()
		}
	}
	check(3)
	uses("both are up", "203.0.113.7", "203.0.113.8")
	applied := agent.count("KernelApply")

	down = "203.0.113.8"
	check(1)
	uses("one lost packet", "203.0.113.7", "203.0.113.8")
	check(1)
	uses("one is down", "203.0.113.7")
	silent = true
	check(5)
	silent = false
	uses("no answer from the server says nothing", "203.0.113.7")

	// The panel remembers it over a restart.
	restarted := New(f.r, "unit-test-secret")
	if got := restarted.realmTargetsInUse(server, []string{"203.0.113.7:80", "203.0.113.8:80"}); len(got) != 1 {
		t.Fatalf("after a restart: %v", got)
	}

	down = ""
	check(3)
	uses("up for a moment", "203.0.113.7")
	check(1)
	uses("up again", "203.0.113.7", "203.0.113.8")
	if got := agent.count("KernelApply") - applied; got != 2 {
		t.Fatalf("realm was set up %d times for two changes", got)
	}
	down = "203.0.113.7 203.0.113.8"
	check(5)
	uses("all are down", "203.0.113.7", "203.0.113.8")
}

func TestRulesOnASharedServerShowTheirTraffic(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	set(map[string]interface{}{"port_range_end": 20010})
	if err := user.r.UpdateRemoteNodeShare(shared, "20000-20010", "{}"); err != nil {
		t.Fatal(err)
	}
	tunnel := user.portForward("p", shared)
	rule := user.addRule("web", tunnel, 20001)
	report := func(down, up int64) {
		t.Helper()
		var items []flowItem
		for name := range provider.agents[owned].services {
			if strings.HasPrefix(name, peerShareResourcePrefix) {
				items = append(items, flowItem{N: name, D: down, U: up})
				break
			}
		}
		if len(items) != 1 {
			t.Fatal("the rule is not on the shared server")
		}
		provider.h.processFlowItem(owned, items[0])
	}
	shows := func(step string, in, out int64) {
		t.Helper()
		user.h.followSharedServers()
		var got model.Forward
		if err := user.r.DB().First(&got, rule).Error; err != nil || got.InFlow != in || got.OutFlow != out {
			t.Fatalf("%s: %d in, %d out, want %d and %d (%v)", step, got.InFlow, got.OutFlow, in, out, err)
		}
	}
	report(100, 5000)
	shows("from the first byte", 100, 5000)
	shows("nothing new", 100, 5000)
	report(1, 10)
	shows("more", 101, 5010)

	// A panel restored elsewhere begins again at zero.
	if err := provider.r.DB().Exec("DELETE FROM peer_share_traffic").Error; err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	report(1, 90)
	shows("counted anew", 102, 5100)

	// After a restore here nobody knows what the total has in common with the backup.
	if err := user.r.DB().Exec("DELETE FROM nft_counter_state").Error; err != nil {
		t.Fatal(err)
	}
	shows("restored", 102, 5100)

	old, _ := json.Marshal(map[string]interface{}{"shareId": 1, "status": 1})
	var info client.RemoteNodeInfo
	if err := json.Unmarshal(old, &info); err != nil || len(info.Services) != 0 {
		t.Fatal(info, err)
	}
}
