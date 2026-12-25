package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

// inFront puts something between a panel and the one whose server it uses.
// handled: the request goes no further.
func inFront(t *testing.T, provider, user *fleet, shared int64, handled func(w http.ResponseWriter, r *http.Request) bool) {
	t.Helper()
	mux := http.NewServeMux()
	provider.h.Register(mux)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !handled(w, r) {
			mux.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(api.Close)
	if err := user.r.MoveRemoteNode(shared, api.URL); err != nil {
		t.Fatal(err)
	}
}

func (f *fleet) tunnelTo(name string, entry, exit int64) int64 {
	f.t.Helper()
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":%q,"type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, name, entry, exit))
	return f.idByName("tunnel", name)
}

// portsTaken makes a server refuse ports that something else listens on.
func (a *fleetAgent) portsTaken(by string) {
	a.object = func(service map[string]interface{}) string {
		addr := service["addr"].(string)
		for name, other := range a.services {
			if name != service["name"] && other["addr"] == addr {
				return "listen tcp " + addr + ": bind: address already in use"
			}
		}
		if by != "" && strings.HasSuffix(addr, by) {
			return "listen tcp " + addr + ": bind: address already in use"
		}
		return ""
	}
}

// report is what the agent of a server says it runs.
func (a *fleetAgent) report(more ...string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	config := map[string][]map[string]string{"services": {}, "chains": {}}
	for name := range a.services {
		config["services"] = append(config["services"], map[string]string{"name": name})
	}
	for _, name := range more {
		config["services"] = append(config["services"], map[string]string{"name": name})
	}
	for name := range a.chains {
		config["chains"] = append(config["chains"], map[string]string{"name": name})
	}
	raw, _ := json.Marshal(config)
	return string(raw)
}

// Two new panels number their tunnels and servers alike, and the form offers
// the same ports for every share.
func TestTwoPanelsShareAServer(t *testing.T) {
	provider, first, owned, shared, set := sharedFleet(t)
	set(map[string]interface{}{"port_range_end": 20003})
	exit := provider.agents[owned]
	exit.portsTaken(":20001") // by another program
	if err := provider.r.CreatePeerShare(&model.PeerShare{Name: "second", NodeID: owned, Token: "second-token", PortRangeStart: 20000, PortRangeEnd: 20003, IsActive: 1}); err != nil {
		t.Fatal(err)
	}
	second := newFleet(t)
	remote, _ := first.r.GetNodeByID(shared)
	if err := second.r.CreateRemoteNode("owned（远程）", "secret", "198.51.100.20", "20000-20003", 0, 1, 0, remote.RemoteURL.String, "second-token", "{}"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []*fleet{first, second} {
		local := user.server("local", "192.0.2.30")
		user.connect(local)
		user.must("tunnel", user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls","port":20001}]}`, local, shared))
	}
	if len(exit.services) != 2 {
		t.Fatalf("%v", exit.services)
	}

	var file struct {
		Shares []struct {
			Lines map[string]int64 `json:"lines"`
		} `json:"peerShares"`
	}
	next := newFleet(t)
	backup := provider.backup()
	if err := json.Unmarshal([]byte(backup), &file); err != nil || len(file.Shares) != 2 {
		t.Fatal(backup, err)
	}
	for _, share := range file.Shares {
		for key := range share.Lines {
			if key != federationRuntimeResourceKey(1, 1, 3, 0) {
				t.Errorf("key %q in the backup", key)
			}
		}
	}
	next.restore(backup)
	for share := int64(1); share <= 2; share++ {
		if line, err := next.r.GetPeerShareRuntimeByResourceKey(share, federationRuntimeResourceKey(1, 1, 3, 0)); err != nil || line == nil {
			t.Errorf("share %d has lost its line: %v", share, err)
		}
	}
}

func TestRebuiltTunnelKeepsItsNewPort(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	set(map[string]interface{}{"port_range_end": 20001})
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	tunnel := user.tunnelTo("t", local, shared)
	port := func() (port int64) {
		var row model.ChainTunnel
		if err := user.r.DB().Where("tunnel_id = ? AND chain_type = '3'", tunnel).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row.Port.Int64
	}
	before := port()
	provider.agents[owned].portsTaken(fmt.Sprintf(":%d", before))
	user.must("redeploy", user.call(asAdmin(user.h.tunnelBatchRedeploy), `{"ids":[%d]}`, tunnel))
	var addr interface{}
	for _, service := range provider.agents[owned].services {
		addr = service["addr"]
	}
	if after := port(); after == before || addr != fmt.Sprintf("[::]:%d", after) {
		t.Fatalf("%d, then %d in the database and %v on the server", before, after, addr)
	}
}

// A service whose line is not in the backup would keep its port for ever.
func TestForgottenShareServicesAreRemoved(t *testing.T) {
	provider, user, owned, shared, _ := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	user.tunnelTo("t", local, shared)
	agent := provider.agents[owned]
	ours, gone, line := peerShareResourceName(1, "service", "1_1_0_tcp"), peerShareResourceName(7, "service", "1_1_0_tcp"), "fed_svc_9"
	for _, name := range []string{ours, gone, line} {
		agent.services[name] = map[string]interface{}{"name": name, "addr": name}
	}
	provider.h.cleanNodeConfigs(owned, agent.report())
	if len(agent.services) != 2 || agent.services["fed_svc_1"] == nil || agent.services[ours] == nil {
		t.Fatalf("%v", agent.services)
	}
}

// A panel that does not answer does not know of a change, and nobody tells it
// later. One that says that its server is offline does.
func TestSilentPanelIsNoOfflineServer(t *testing.T) {
	provider, user, owned, shared, _ := sharedFleet(t)
	node, err := user.h.getNodeRecord(shared)
	if err != nil {
		t.Fatal(err)
	}
	provider.disconnect(owned)
	services := []map[string]interface{}{{"name": "1_1_0_tcp", "addr": "[::]:20000"}}
	if _, err := user.h.sendRemoteNodeCommandWithTimeout(node, "UpdateService", services, 0); !isNodeOfflineOrTimeoutError(err) {
		t.Fatalf("offline: %v", err)
	}
	over := make(chan struct{})
	inFront(t, provider, user, shared, func(http.ResponseWriter, *http.Request) bool { <-over; return true })
	defer close(over)
	node, _ = user.h.getNodeRecord(shared)
	_, err = user.h.sendRemoteNodeCommandWithTimeout(node, "UpdateService", services, 100*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "超时") || isNodeOfflineOrTimeoutError(fmt.Errorf("rule: %w", err)) {
		t.Fatalf("silent: %v", err)
	}
}

func TestTunnelGoesWithoutItsSharedServer(t *testing.T) {
	provider, user, owned, shared, _ := sharedFleet(t)
	local, other := user.server("local", "192.0.2.30"), user.server("other", "192.0.2.31")
	user.connect(local)
	user.connect(other)
	exit := provider.agents[owned]
	var down atomic.Bool
	inFront(t, provider, user, shared, func(w http.ResponseWriter, _ *http.Request) bool {
		if down.Load() {
			http.Error(w, "restarting", http.StatusBadGateway)
		}
		return down.Load()
	})
	for _, change := range []func(tunnel int64) interface{}{
		func(tunnel int64) interface{} {
			return user.must("delete", user.call(asAdmin(user.h.tunnelDeleteWithForwards), `{"id":%d,"action":"delete_forwards"}`, tunnel)).Data
		},
		func(tunnel int64) interface{} {
			return user.must("update", user.call(asAdmin(user.h.tunnelUpdate), `{"id":%d,"name":"moved","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, tunnel, local, other)).Data
		},
	} {
		tunnel := user.tunnelTo("t", local, shared)
		down.Store(true)
		if out := user.call(asAdmin(user.h.tunnelUpdate), `{"id":%d,"name":"renamed","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, tunnel, local, shared); out.Code == 0 {
			t.Fatal("changed a tunnel that still needs the server")
		}
		if said, _ := json.Marshal(change(tunnel)); !strings.Contains(string(said), "等它恢复后会自动清除") {
			t.Fatalf("%s", said)
		}
		down.Store(false)
		if exit.holds() == "" {
			t.Fatal("nothing left to remove")
		}
		if err := user.h.retryPendingFederationRuntimeCleanup(); err != nil || exit.holds() != "" {
			t.Fatal(exit.holds(), err)
		}
	}
}

func TestTunnelLeavesADeletedShare(t *testing.T) {
	provider, user, _, shared, _ := sharedFleet(t)
	local, other := user.server("local", "192.0.2.30"), user.server("other", "192.0.2.31")
	user.connect(local)
	user.connect(other)
	tunnel := user.tunnelTo("t", local, shared)
	provider.must("delete", provider.call(asAdmin(provider.h.federationShareDelete), `{"id":1}`))
	user.must("update", user.call(asAdmin(user.h.tunnelUpdate), `{"id":%d,"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, tunnel, local, other))
	if pending, err := user.r.ListPendingFederationReleases(); err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
}

// The panel that shares was restored elsewhere, and its server is not there
// yet: a tunnel that works is not taken down before it can be set up.
func TestTunnelWaitsForTheSharedServer(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	user.tunnelTo("t", local, shared)
	if err := user.r.DB().Model(&model.Node{}).Where("id = ?", shared).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	user.h.followSharedServers()
	provider.disconnect(owned)
	set(map[string]interface{}{"stopped_time": time.Now().UnixMilli()})
	entry, exit := user.agents[local], provider.agents[owned]
	since := entry.mark()
	user.h.followSharedServers()
	if got := entry.told(since); got != "" {
		t.Fatalf("touched while the server is offline: %s", got)
	}
	provider.connect(owned)
	since = exit.mark()
	user.h.followSharedServers()
	if got := exit.told(since); !strings.Contains(got, "UpdateService") || len(entry.chains) != 1 {
		t.Fatalf("not set up again: %s, chains %v", got, entry.chains)
	}
}

// Asking another machine must not keep everybody else from the database, nor
// two panels that use each other's servers waiting for one another.
func TestDatabaseIsFreeWhileATunnelIsSetUp(t *testing.T) {
	provider, user, _, shared, _ := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	var asked, blocked atomic.Bool
	refuse := true
	inFront(t, provider, user, shared, func(w http.ResponseWriter, r *http.Request) bool {
		asked.Store(true)
		read := make(chan struct{})
		go func() {
			var on int64
			_ = user.r.DB().Model(&model.Tunnel{}).Where("status = 1").Count(&on).Error
			if on == 0 {
				close(read)
			}
		}()
		select {
		case <-read:
		case <-time.After(2 * time.Second):
			blocked.Store(true)
		}
		if refuse {
			http.Error(w, "", http.StatusBadGateway)
		}
		return refuse
	})
	if out := user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, local, shared); out.Code == 0 {
		t.Fatal("created without the other panel")
	}
	var left int64
	if err := user.r.DB().Model(&model.Tunnel{}).Count(&left).Error; err != nil || left != 0 {
		t.Fatal(left, err)
	}
	refuse = false
	tunnel, err := user.h.getTunnelRecord(user.tunnelTo("t", local, shared))
	if err != nil || tunnel.Status != 1 || !asked.Load() || blocked.Load() {
		t.Fatal(tunnel, err, asked.Load(), blocked.Load())
	}
}

func TestRestoreReachesRulesOnSharedServers(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	set(map[string]interface{}{"port_range_end": 20010})
	if err := user.r.DB().Model(&model.Node{}).Where("id = ?", shared).Update("port", "20000-20010").Error; err != nil {
		t.Fatal(err)
	}
	rule := user.addRule("web", user.portForward("p", shared), 20001)
	before := provider.agents[owned].holds()
	rec := httptest.NewRecorder()
	user.h.backupExport(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"types":["nodes","tunnels","forwards"]}`)))
	user.must("delete", user.call(asAdmin(user.h.forwardDelete), `{"id":%d}`, rule))
	if got := provider.agents[owned].holds(); got != "" || before == "" {
		t.Fatalf("%q, then %q", before, got)
	}
	user.restore(`{"types":["nodes","tunnels","forwards"],` + strings.TrimPrefix(rec.Body.String(), "{"))
	user.waitFor("the rule", func() bool { return provider.agents[owned].holds() == before })
}

func TestNoAnswerKeepsItsReason(t *testing.T) {
	reason := errors.New("连接对方面板超时")
	if err := (&noAnswer{reason}); !errors.Is(err, reason) || err.Error() != reason.Error() {
		t.Fatal(err)
	}
}
