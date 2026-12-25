package handler

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go-backend/internal/store/model"
)

// tunnelFleet is a tunnel from HK to US with a rule, sent to the servers.
func tunnelFleet(t *testing.T) (f *fleet, hk, us, tunnel int64) {
	f = newFleet(t)
	hk, us = f.server("HK", "192.0.2.30"), f.server("US", "198.51.100.10")
	f.connect(hk)
	f.connect(us)
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":"tls","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, hk, us))
	var row model.Tunnel
	if err := f.r.DB().First(&row).Error; err != nil {
		t.Fatal(err)
	}
	f.must("rule", f.call(asAdmin(f.h.forwardCreate), `{"name":"web","tunnelId":%d,"inPort":30080,"remoteAddr":"203.0.113.7:80","strategy":"fifo"}`, row.ID))
	var fwd model.Forward
	if err := f.r.DB().First(&fwd).Error; err != nil {
		t.Fatal(err)
	}
	if got := f.agents[hk].holds(); got != fmt.Sprintf("%d_1_0_tcp %d_1_0_udp chains_%d", fwd.ID, fwd.ID, row.ID) {
		t.Fatal(got)
	}
	return f, hk, us, row.ID
}

func asAdmin(serve http.HandlerFunc) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) { serve(w, withClaims(r, 1)) }
}

// holds lists what a server has been given.
func (a *fleetAgent) holds() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var names []string
	for name := range a.services {
		names = append(names, name)
	}
	for name := range a.chains {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// told lists the commands that set up or remove something, since a mark.
func (a *fleetAgent) told(since int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, cmd := range a.log[since:] {
		if strings.HasSuffix(cmd, "Service") || strings.HasSuffix(cmd, "Chains") {
			out = append(out, cmd)
		}
	}
	return strings.Join(out, " ")
}

func (a *fleetAgent) mark() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.log)
}

// The rules of a deleted tunnel must not stay on their ports, where they would
// block the next rule. They go before the tunnel does.
func TestDeletedTunnelTakesItsRulesAlong(t *testing.T) {
	for name, remove := range map[string]func(h *Handler) (http.HandlerFunc, string){
		"with its rules": func(h *Handler) (http.HandlerFunc, string) {
			return h.tunnelDeleteWithForwards, `{"id":%d,"action":"delete_forwards"}`
		},
		"alone":            func(h *Handler) (http.HandlerFunc, string) { return h.tunnelDelete, `{"id":%d}` },
		"several together": func(h *Handler) (http.HandlerFunc, string) { return h.tunnelBatchDelete, `{"ids":[%d]}` },
	} {
		t.Run(name, func(t *testing.T) {
			f, hk, us, tunnel := tunnelFleet(t)
			since := f.agents[hk].mark()
			serve, body := remove(f.h)
			f.must("delete", f.call(asAdmin(serve), body, tunnel))
			if a, b := f.agents[hk].holds(), f.agents[us].holds(); a != "" || b != "" {
				t.Fatalf("left on the entry: %q, on the exit: %q", a, b)
			}
			if got := f.agents[hk].told(since); got != "DeleteService DeleteChains" {
				t.Fatal(got)
			}
		})
	}
}

// Two tunnels of the same name cannot be told apart in any list.
func TestTunnelNamesStayUnique(t *testing.T) {
	f, _, us, _ := tunnelFleet(t)
	id := f.tunnel(`{"name":"direct","type":1,"inNodeId":[{"nodeId":%d}]}`, us)
	for _, tc := range []struct{ name, reason string }{
		{"tls", "隧道名称重复"}, {"", "隧道名称不能为空"}, {"direct", ""}, {"another", ""},
	} {
		out := f.call(asAdmin(f.h.tunnelUpdate), `{"id":%d,"name":%q,"type":1,"inNodeId":[{"nodeId":%d}]}`, id, tc.name, us)
		if (out.Code == 0) != (tc.reason == "") || tc.reason != "" && out.Msg != tc.reason {
			t.Errorf("renamed to %q: %+v", tc.name, out)
		}
	}
}

// A server that comes back gets what it lacks. The others keep their tunnels,
// and with them the connections of everybody.
func TestReturningServerLeavesTunnelsAlone(t *testing.T) {
	f, hk, us, _ := tunnelFleet(t)
	restart := func(id int64) {
		f.disconnect(id)
		a := f.agents[id]
		a.mu.Lock()
		clear(a.services)
		clear(a.chains)
		a.mu.Unlock()
		f.h.upgradeMu.Lock()
		clear(f.h.nodeOnlineRedeployAt) // no waiting for the cooldown
		f.h.upgradeMu.Unlock()
		f.connect(id)
	}
	for name, server := range map[string][2]int64{"entry": {hk, us}, "exit": {us, hk}} {
		back, other := f.agents[server[0]], f.agents[server[1]]
		had, others := back.holds(), other.holds()
		sinceBack, sinceOther := back.mark(), other.mark()
		restart(server[0])
		if got := back.holds(); got != had {
			t.Errorf("%s: has %q again, had %q", name, got, had)
		}
		for who, got := range map[string]string{"back": back.told(sinceBack), "other": other.told(sinceOther)} {
			if strings.Contains(got, "Delete") || strings.Contains(got, "Add") {
				t.Errorf("%s: %s was told %q", name, who, got)
			}
		}
		if got := other.holds(); got != others {
			t.Errorf("%s: the other server has %q, had %q", name, got, others)
		}
	}
}
