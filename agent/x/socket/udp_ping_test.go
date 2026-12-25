package socket

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	corelogger "github.com/go-gost/core/logger"
	"github.com/go-gost/x/config"
	_ "github.com/go-gost/x/dialer/kcp"
	_ "github.com/go-gost/x/handler/relay"
	_ "github.com/go-gost/x/listener/kcp"
	xlogger "github.com/go-gost/x/logger"
	"github.com/go-gost/x/registry"
)

// A tunnel over UDP can be reached when its other end answers, not when there
// is a port to send something to.
func TestUdpPingWaitsForTheTunnelToAnswer(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())
	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	config.Set(&config.Config{})

	exit := config.ServiceConfig{Name: "tunnel_9", Addr: "127.0.0.1:0", Handler: &config.HandlerConfig{Type: "relay"}, Listener: &config.ListenerConfig{Type: "kcp"}}
	if err := createServices(createServicesRequest{Data: []config.ServiceConfig{exit}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.ServiceRegistry().Unregister(exit.Name) })
	tunnel := registry.ServiceRegistry().Get(exit.Name).Addr().(*net.UDPAddr).Port
	other, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	silent := other.LocalAddr().(*net.UDPAddr).Port

	kcp := map[string]interface{}{"type": "kcp"}
	for _, tc := range []struct {
		name   string
		port   int
		dialer interface{}
		reason string
	}{
		{"tunnel", tunnel, kcp, ""},
		{"another program", silent, kcp, "对端没有响应"},
		{"older panel", tunnel, nil, "面板版本过旧"},
	} {
		res, err := (&WebSocketReporter{}).handleUdpPing(map[string]interface{}{"ip": "127.0.0.1", "port": tc.port, "count": 3, "timeout": 1000, "dialer": tc.dialer})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if ok := tc.reason == ""; res.Success != ok || strings.Contains(string(raw), `"answered":true`) != ok || ok && res.AverageTime <= 0 || !strings.Contains(res.ErrorMessage, tc.reason) {
			t.Errorf("%s: %s", tc.name, raw)
		}
	}
}
