package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go-backend/internal/store/model"
)

// The other end of a tunnel is there when it answers. Neither a check that
// failed nor one that was not made may show the tunnel as working.
func TestDeadTunnelIsNotShownAsWorking(t *testing.T) {
	f, hk, us, tunnel := tunnelFleet(t)
	landing := model.NodeInbound{Name: "landing", Protocol: "vless", Port: 80}
	if err := f.r.DB().Create(&landing).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.r.DB().Create(&model.NodeInboundRelay{InboundID: landing.ID, ForwardID: 1, Name: "line"}).Error; err != nil {
		t.Fatal(err)
	}
	// The same fields as the agent, whatever the result.
	result := func(success bool, ms float64, reason string) map[string]interface{} {
		return map[string]interface{}{"success": success, "averageTime": ms, "packetLoss": 0.0, "errorMessage": reason}
	}
	answered := result(true, 12, "")
	answered["answered"] = true
	pinged := func(server int64, answer func(kind string) map[string]interface{}) {
		f.agents[server].mu.Lock()
		f.agents[server].ping = answer
		f.agents[server].mu.Unlock()
	}
	pinged(us, func(string) map[string]interface{} { return result(true, 30, "") })
	for _, tc := range []struct {
		protocol, kind string
		answer         map[string]interface{}
		problem        string
	}{
		{"tls", "TcpPing", result(true, 12, ""), ""},
		{"tls", "TcpPing", result(false, 0, "所有TCP连接尝试都失败"), "所有TCP连接尝试都失败"},
		{"kcp", "UdpPing", answered, ""},
		{"kcp", "UdpPing", result(false, 0, "对端没有响应"), "对端没有响应"},
		{"kcp", "UdpPing", result(true, 0.2, ""), "Agent 版本过旧"},
	} {
		t.Run(tc.protocol+" "+tc.problem, func(t *testing.T) {
			if err := f.r.DB().Model(&model.ChainTunnel{}).Where("chain_type = 3").Update("protocol", tc.protocol).Error; err != nil {
				t.Fatal(err)
			}
			pinged(hk, func(kind string) map[string]interface{} {
				if kind != tc.kind {
					t.Errorf("asked for a %s", kind)
				}
				return tc.answer
			})
			works := tc.problem == ""

			diagnosis := f.must("diagnosis", f.call(asAdmin(f.h.tunnelDiagnose), `{"tunnelId":%d}`, tunnel))
			leg := diagnosis.Data.(map[string]interface{})["results"].([]interface{})[0].(map[string]interface{})
			if leg["success"] != works || !strings.Contains(fmt.Sprint(leg["message"]), tc.problem) {
				t.Errorf("diagnosis: %v", leg)
			}

			p := newTunnelQualityProber(f.h)
			p.probeTunnel(tunnel)
			q, latency, loss := p.GetAll()[0], 12.0, 0.0
			if !works {
				latency, loss = -1, 100
			}
			if q.Success != works || q.EntryToExitLatency != latency || q.EntryToExitLoss != loss || q.ExitToBingLatency != 30 || !strings.Contains(q.ErrorMessage, tc.problem) {
				t.Errorf("quality: %+v", q)
			}

			lines, err := f.h.probeRelayLatency(context.Background(), nil)
			if err != nil || len(lines) != 1 {
				t.Fatal(lines, err)
			}
			for _, line := range lines {
				if hop := line.Hops[0]; hop.OK != works || hop.LatencyMs != int64(max(latency, 0)) {
					t.Errorf("relay line: %+v", hop)
				}
			}
		})
	}

	pinged(us, func(string) map[string]interface{} { return result(false, 0, "所有TCP连接尝试都失败") })
	p := newTunnelQualityProber(f.h)
	p.probeTunnel(tunnel)
	if q := p.GetAll()[0]; q.Success || q.ExitToBingLatency != -1 || q.ExitToBingLoss != 100 {
		t.Errorf("no way out: %+v", q)
	}
}
