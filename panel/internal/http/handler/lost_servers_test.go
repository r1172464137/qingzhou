package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestServersThatDidNotComeBackAreOffline(t *testing.T) {
	old := agentReconnectGrace
	agentReconnectGrace = 300 * time.Millisecond
	t.Cleanup(func() { agentReconnectGrace = old })

	h, r := setupLatencyHandler(t, "")
	back := mustCreateRelayNode(t, r, "back", "198.51.100.1")
	lost := mustCreateRelayNode(t, r, "lost", "198.51.100.2")
	shared := mustCreateRelayNode(t, r, "shared", "198.51.100.3")
	nft := mustCreateRelayNode(t, r, "nft", "198.51.100.4")
	for id, change := range map[int64]string{shared: "is_remote = 1", nft: "forward_mode = 'nftables'"} {
		if err := r.DB().Exec("UPDATE node SET "+change+" WHERE id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
	}
	h.nftablesManager = &fakeNftablesManager{}
	seedNftablesSSHConfig(t, h, nft)
	srv := httptest.NewServer(h.WebSocketHandler())
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/?type=1&secret=back", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	h.StartBackgroundJobs()
	t.Cleanup(h.StopBackgroundJobs)
	status := func(id int64) int {
		t.Helper()
		n, err := r.GetNodeByID(id)
		if err != nil || n == nil {
			t.Fatal(id, err)
		}
		return n.Status
	}
	for deadline := time.Now().Add(5 * time.Second); status(lost) != 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the lost server still counts as online")
		}
	}
	time.Sleep(100 * time.Millisecond)
	for name, id := range map[string]int64{"back": back, "shared": shared, "nft": nft} {
		if status(id) != 1 {
			t.Errorf("%s was marked offline", name)
		}
	}
}
