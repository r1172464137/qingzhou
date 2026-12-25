package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"go-backend/internal/store/model"
)

// What the pages show without waiting for their own socket or another request.
func TestListsCarryLiveFiguresAndProbeErrors(t *testing.T) {
	h, r := setupLatencyHandler(t, "")
	connected := mustCreateRelayNode(t, r, "connected", "198.51.100.1")
	mustCreateRelayNode(t, r, "silent", "198.51.100.2")
	srv := httptest.NewServer(h.WebSocketHandler())
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/?type=1&secret=connected", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.WriteJSON(map[string]any{"type": "metric", "data": map[string]any{"cpu_usage": 12.5, "mem_total": 1024}}); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 3*time.Second, func() bool { return h.wsServer.LastMetric(connected) != nil }, "the report arrives")

	ask := func(serve http.HandlerFunc, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		serve(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}")))
		if err := json.Unmarshal(rec.Body.Bytes(), &struct{ Data any }{into}); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
	}
	var servers []struct {
		Name string
		Live *struct {
			CPU      float64 `json:"cpu_usage"`
			MemTotal int64   `json:"mem_total"`
		}
	}
	ask(h.nodeList, &servers)
	if len(servers) != 2 || servers[0].Live == nil || servers[0].Live.CPU != 12.5 || servers[0].Live.MemTotal != 1024 || servers[1].Live != nil {
		t.Errorf("servers: %+v", servers)
	}

	for _, name := range []string{"blocked", "fine"} {
		if err := r.CreateNodeInbound(&model.NodeInbound{Name: name, Protocol: "trojan", Listen: "203.0.113.1", Port: 443, Enabled: 1}); err != nil {
			t.Fatal(err)
		}
	}
	h.reachProbes.replace(map[int64]reachProbe{1: {Error: "连接超时"}, 2: {OK: true}}, true)
	var dashboard struct {
		Inbounds []struct {
			ProbeDown  bool
			ProbeError string
		}
	}
	ask(h.dashboard, &dashboard)
	if in := dashboard.Inbounds; len(in) != 2 || !in[0].ProbeDown || in[0].ProbeError != "连接超时" || in[1].ProbeDown || in[1].ProbeError != "" {
		t.Errorf("nodes: %+v", in)
	}
}
