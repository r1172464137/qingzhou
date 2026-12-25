package handler

import (
	"errors"
	"testing"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// A server that was offline when a tunnel or rule moved away comes back with
// what it had, open to everybody and counted nowhere.
func TestServerGivesUpWhatHasMovedAway(t *testing.T) {
	f := newFleet(t)
	hk, sg, exit, other := f.server("HK", "192.0.2.10"), f.server("SG", "192.0.2.11"), f.server("exit", "192.0.2.12"), f.server("other", "192.0.2.13")
	for _, id := range []int64{hk, sg, exit, other} {
		f.connect(id)
	}
	tunnel := f.tunnelTo("t", hk, exit)
	rule := f.addRule("web", tunnel, 30080)
	f.disconnect(hk)
	f.disconnect(exit)
	f.must("move", f.call(asAdmin(f.h.tunnelUpdate), `{"id":%d,"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, tunnel, sg, other))
	for _, id := range []int64{hk, exit} {
		f.connect(id)
		if f.agents[id].holds() == "" {
			t.Fatal("nothing left to remove")
		}
	}
	for range 2 { // the chain goes once no service uses it
		for id, agent := range f.agents {
			f.h.cleanNodeConfigs(id, agent.report())
		}
	}
	for _, id := range []int64{hk, exit} {
		if a := f.agents[id]; len(a.services)+len(a.chains) != 0 {
			t.Errorf("server %d still has %v %v", id, a.services, a.chains)
		}
	}
	for _, id := range []int64{sg, other} {
		if len(f.agents[id].services) == 0 {
			t.Errorf("server %d has lost what it needs", id)
		}
	}
	// What the database does not say for certain stays.
	if err := f.r.DB().Where("forward_id = ?", rule).Delete(&model.ForwardPort{}).Error; err != nil {
		t.Fatal(err)
	}
	f.h.cleanNodeConfigs(sg, f.agents[sg].report())
	if len(f.agents[sg].services) == 0 {
		t.Error("removed a rule without ports")
	}
}

// Each rule waiting for a server that is gone kept the new one from its rules
// for minutes.
func TestLostNftablesServerIsAskedOnce(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	next := f.server("next", "192.0.2.50")
	f.connect(next)
	for port := 30080; port < 30085; port++ {
		f.addRule("web", tunnel, port)
	}
	servers.at["192.0.2.40"].away, servers.at["192.0.2.40"].asked = errors.New("dial tcp: i/o timeout"), 0
	f.must("move", f.call(asAdmin(f.h.tunnelUpdate), `{"id":%d,"name":"nft","type":1,"inNodeId":[{"nodeId":%d}]}`, tunnel, next))
	if len(f.agents[next].services) != 10 || servers.at["192.0.2.40"].asked != 1 {
		t.Fatalf("%d services, asked %d times", len(f.agents[next].services), servers.at["192.0.2.40"].asked)
	}
	servers.at["192.0.2.40"].away = nil
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "" {
		t.Fatalf("still open: %s", got)
	}
}

// The counters of a server have run since it started. A panel that has just
// got it, with readings from a backup or none, takes the first ones as given.
func TestRealmCountersOfARestoredServer(t *testing.T) {
	f := newFleet(t)
	server := f.server("HK", "192.0.2.30")
	f.connect(server)
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":"realm","type":1,"engine":"realm","inNodeId":[{"nodeId":%d}]}`, server))
	if err := f.r.DB().Where("1 = 1").Delete(&model.CounterStream{}).Error; err != nil {
		t.Fatal(err)
	}
	rule := f.addRule("web", f.idByName("tunnel", "realm"), 30080)
	for _, bytes := range []int64{90000, 90050} {
		f.h.applyRealmCounters(server, "e1", []agentKernelCounter{{InboundID: kernel.RealmCounterID(rule), Proto: "tcp", Dir: "out", Bytes: bytes}}, time.Now())
	}
	if got := f.downloaded(rule); got != 50 {
		t.Fatalf("counted %d bytes", got)
	}
}
