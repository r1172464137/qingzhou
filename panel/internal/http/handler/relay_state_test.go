package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-backend/internal/store/model"
)

func TestRelayStateFollowsTheServersOnTheWay(t *testing.T) {
	h, r := setupLatencyHandler(t, "")
	front := mustCreateRelayNode(t, r, "front", "198.51.100.1")
	hop := mustCreateRelayNode(t, r, "hop", "198.51.100.2")
	exit := mustCreateRelayNode(t, r, "exit", "198.51.100.3")
	line := mustCreateRelayLine(t, r, "line", 2, "203.0.113.10:443", front, []int64{hop}, exit)
	other := mustCreateRelayLine(t, r, "other", 1, "203.0.113.10:443", exit, nil, 0)

	set := func(row interface{}, column string, value interface{}) {
		t.Helper()
		if err := r.DB().Model(row).Update(column, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	node := func(id int64) *model.Node { return &model.Node{ID: id} }
	want := func(when string, relay int64, state, detail string) {
		t.Helper()
		var list struct {
			Data []struct {
				ID                 int64
				State, StateDetail string
			}
		}
		post(t, h.inboundRelayList, `{}`, &list)
		found := false
		for _, v := range list.Data {
			if v.ID == relay {
				found = true
				if v.State != state || v.StateDetail != detail {
					t.Errorf("%s: %q %q, want %q %q", when, v.State, v.StateDetail, state, detail)
				}
			}
		}
		if !found {
			t.Errorf("%s: relay %d is not listed", when, relay)
		}
	}
	counts := func(when string, active, broken int) {
		t.Helper()
		var out struct {
			Data struct{ Relays, ActiveRelays, BrokenRelays int }
		}
		post(t, h.dashboard, `{}`, &out)
		if out.Data.Relays != 2 || out.Data.ActiveRelays != active || out.Data.BrokenRelays != broken {
			t.Errorf("%s: dashboard %+v, want %d active, %d broken", when, out.Data, active, broken)
		}
	}

	want("everything up", line, relayOK, "")
	counts("everything up", 2, 0)

	set(node(hop), "status", 0)
	want("hop offline", line, relayOffline, "hop")
	want("hop offline", other, relayOK, "")
	counts("hop offline", 1, 1)

	set(node(front), "status", 0)
	want("two offline", line, relayOffline, "front、hop")

	// nftables keeps forwarding without the agent.
	set(node(front), "forward_mode", "nftables")
	set(node(hop), "forward_mode", "nftables")
	want("nftables", line, relayOK, "")
	counts("nftables", 2, 0)

	// Another panel's server: up until that panel says otherwise.
	set(node(exit), "is_remote", 1)
	set(node(exit), "status", 0)
	want("shared, unknown", other, relayOK, "")
	h.sharedOnline.Store(exit, false)
	want("shared, offline", other, relayOffline, "exit")
	h.sharedOnline.Store(exit, true)
	want("shared, online", other, relayOK, "")
	set(node(exit), "is_remote", 0)
	set(node(exit), "status", 1)

	// Each entry is a line of its own in the subscriptions.
	second := model.ChainTunnel{TunnelID: 1, ChainType: "1", NodeID: mustCreateRelayNode(t, r, "second", "198.51.100.4")}
	if err := r.DB().Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	set(node(second.NodeID), "status", 0)
	want("one of two entries", line, relayPartly, "second")
	counts("one of two entries", 2, 0)

	set(node(hop), "forward_mode", "agent")
	set(&model.Forward{ID: 1}, "status", 0)
	want("paused wins over offline", line, relayPaused, "")
	counts("paused", 1, 0)
	if err := r.DB().Delete(&model.Forward{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	want("forward gone", line, relayDeleted, "")
	counts("forward gone", 1, 0)
}

func TestRelayStateFollowsTheLastMeasurement(t *testing.T) {
	h, r := setupLatencyHandler(t, "")
	front := mustCreateRelayNode(t, r, "front", "198.51.100.1")
	tcp := mustCreateRelayLine(t, r, "tcp", 1, "203.0.113.10:443", front, nil, 0)
	udp := mustCreateRelayLine(t, r, "udp", 1, "203.0.113.11:443", front, nil, 0)
	if err := r.DB().Model(&model.NodeInbound{}).Where("name = ?", "udp-landing").Update("protocol", "hysteria2").Error; err != nil {
		t.Fatal(err)
	}
	measure := func(answer map[string]interface{}, failure error) map[int64]string {
		t.Helper()
		stubLatencyPing(t, func(int64, string) (map[string]interface{}, error) { return answer, failure })
		if _, err := h.probeRelayLatency(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		check, out := h.newRelayCheck(h.serverForwards()), map[int64]string{}
		rows, err := r.ListInboundRelays(0)
		if err != nil {
			t.Fatal(err)
		}
		for _, rw := range rows {
			state, detail, err := check.line(rw.ID, rw.TunnelID, rw.TunnelType, rw.ForwardExists, rw.ForwardStatus)
			if err != nil {
				t.Fatal(err)
			}
			out[rw.ID] = strings.TrimSpace(state + " " + detail)
		}
		return out
	}

	refused := map[string]interface{}{"success": false, "errorMessage": "refused"}
	if got := measure(refused, nil); got[tcp] != "unreachable front → tcp-landing" || got[udp] != relayOK {
		t.Errorf("refused: %v; a TCP check says nothing about a UDP landing", got)
	}
	if got := measure(nil, errors.New("agent too old")); got[tcp] != relayOK {
		t.Errorf("a check that could not run is no outage: %v", got)
	}
	if got := measure(okPing(20), nil); got[tcp] != relayOK || got[udp] != relayOK {
		t.Errorf("through: %v", got)
	}
}

func post(t *testing.T, serve func(w http.ResponseWriter, r *http.Request), body string, into interface{}) {
	t.Helper()
	rec := httptest.NewRecorder()
	serve(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
}
