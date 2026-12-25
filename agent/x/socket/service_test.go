package socket

import (
	"io"
	"net"
	"testing"
	"time"

	corelogger "github.com/go-gost/core/logger"
	"github.com/go-gost/core/service"
	"github.com/go-gost/relay"
	"github.com/go-gost/x/config"
	_ "github.com/go-gost/x/connector/http"
	_ "github.com/go-gost/x/dialer/tcp"
	_ "github.com/go-gost/x/handler/auto"
	_ "github.com/go-gost/x/handler/forward/local"
	_ "github.com/go-gost/x/handler/relay"
	_ "github.com/go-gost/x/listener/tcp"
	_ "github.com/go-gost/x/listener/udp"
	xlogger "github.com/go-gost/x/logger"
	"github.com/go-gost/x/registry"
)

type recordingService struct {
	closed int
}

func TestUpdateServicesParseFailureRestoresPreviousRuntime(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	name := "restore_after_failed_update_tdd"
	existing := &recordingService{}
	registry.ServiceRegistry().Unregister(name)
	t.Cleanup(func() { registry.ServiceRegistry().Unregister(name) })
	if err := registry.ServiceRegistry().Register(name, service.Service(existing)); err != nil {
		t.Fatalf("register existing service: %v", err)
	}

	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	serviceConfig := config.ServiceConfig{Name: name, Addr: "127.0.0.1:0"}
	config.Set(&config.Config{Services: []*config.ServiceConfig{&serviceConfig}})

	invalid := serviceConfig
	invalid.Listener = &config.ListenerConfig{Type: "listener-does-not-exist"}
	if err := updateServices(updateServicesRequest{Data: []config.ServiceConfig{invalid}}); err == nil {
		t.Fatalf("expected invalid service update to fail")
	}
	if existing.closed != 1 {
		t.Fatalf("expected old runtime to be closed once, got %d", existing.closed)
	}
	if registry.ServiceRegistry().Get(name) == nil {
		t.Fatalf("expected previous runtime to be restored")
	}

	cfg := config.Global()
	if len(cfg.Services) != 1 || cfg.Services[0] == nil || cfg.Services[0].Name != name {
		t.Fatalf("expected previous config to remain, got %#v", cfg.Services)
	}
	if cfg.Services[0].Listener != nil {
		t.Fatalf("expected previous listener config to remain unchanged")
	}
}

func (s *recordingService) Serve() error   { return nil }
func (s *recordingService) Addr() net.Addr { return nil }
func (s *recordingService) Close() error {
	s.closed++
	return nil
}

func TestUpdateServicesSkipsUnchangedServiceWithoutRestart(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())

	name := "unchanged_service_tdd"
	existing := &recordingService{}

	registry.ServiceRegistry().Unregister(name)
	defer registry.ServiceRegistry().Unregister(name)
	if err := registry.ServiceRegistry().Register(name, service.Service(existing)); err != nil {
		t.Fatalf("register existing service: %v", err)
	}

	originalConfig := config.Global()
	defer config.Set(originalConfig)
	serviceConfig := config.ServiceConfig{Name: name, Addr: "127.0.0.1:0"}
	config.Set(&config.Config{Services: []*config.ServiceConfig{&serviceConfig}})

	if err := updateServices(updateServicesRequest{Data: []config.ServiceConfig{serviceConfig}}); err != nil {
		t.Fatalf("unchanged update should succeed without parsing/restarting: %v", err)
	}
	if existing.closed != 0 {
		t.Fatalf("unchanged service was restarted, closed %d times", existing.closed)
	}
	if got := registry.ServiceRegistry().Get(name); got != service.Service(existing) {
		t.Fatalf("expected existing service to remain registered")
	}
}

// A rejected batch must release the ports of the services it already
// opened, or retrying the same batch fails with "address already in use".
func TestCreateServicesFailureReleasesPorts(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())
	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	config.Set(&config.Config{})

	freePort := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		return addr
	}
	tcp := func(name, addr string) config.ServiceConfig {
		return config.ServiceConfig{Name: name, Addr: addr, Handler: &config.HandlerConfig{Type: "auto"}, Listener: &config.ListenerConfig{Type: "tcp"}}
	}

	existing := "create_batch_existing_tdd"
	registry.ServiceRegistry().Unregister(existing)
	if err := registry.ServiceRegistry().Register(existing, service.Service(&recordingService{})); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.ServiceRegistry().Unregister(existing) })

	for _, c := range []struct {
		name string
		last config.ServiceConfig
	}{
		{"parse failure", config.ServiceConfig{Name: "create_batch_broken_tdd", Listener: &config.ListenerConfig{Type: "listener-does-not-exist"}}},
		{"name taken", config.ServiceConfig{Name: existing}},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr := freePort()
			first := tcp("create_batch_first_tdd", addr)
			t.Cleanup(func() { registry.ServiceRegistry().Unregister(first.Name) })
			if err := createServices(createServicesRequest{Data: []config.ServiceConfig{first, c.last}}); err == nil {
				t.Fatal("expected the batch to fail")
			}
			if registry.ServiceRegistry().IsRegistered(first.Name) {
				t.Fatal("failed batch left a service registered")
			}
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				t.Fatalf("port of the failed batch still in use: %v", err)
			}
			ln.Close()
		})
	}
}

// Pausing or deleting a rule ends the connections that are open, also those
// from before its last change. A change does not end them.
func TestPauseAndDeleteEndOpenConnections(t *testing.T) {
	corelogger.SetDefault(xlogger.Nop())
	originalConfig := config.Global()
	t.Cleanup(func() { config.Set(originalConfig) })
	config.Set(&config.Config{})

	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { target.Close() })
	go func() {
		for {
			conn, err := target.Accept()
			if err != nil {
				return
			}
			go io.Copy(conn, conn)
		}
	}()
	targetUDP, err := net.ListenPacket("udp", target.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { targetUDP.Close() })
	go func() {
		b := make([]byte, 100)
		for {
			n, from, err := targetUDP.ReadFrom(b)
			if err != nil {
				return
			}
			targetUDP.WriteTo(b[:n], from)
		}
	}()

	name := func(network string) string { return "7_1_0_" + network }
	names := []string{name("tcp"), name("udp")}
	addr := target.Addr().(*net.TCPAddr)
	rule := func(strategy string) (services []config.ServiceConfig) {
		for _, network := range []string{"tcp", "udp"} {
			services = append(services, config.ServiceConfig{
				Name: name(network), Addr: "127.0.0.1:0",
				Handler:  &config.HandlerConfig{Type: network},
				Listener: &config.ListenerConfig{Type: network, Metadata: map[string]any{"keepalive": true}},
				Forwarder: &config.ForwarderConfig{
					Nodes:    []*config.ForwardNodeConfig{{Name: "target", Addr: addr.String()}},
					Selector: &config.SelectorConfig{Strategy: strategy},
				},
			})
		}
		return services
	}
	t.Cleanup(func() { deleteServices(deleteServicesRequest{Services: names}) })

	alive := func(conn net.Conn) bool {
		t.Helper()
		conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
		if _, err := conn.Write([]byte("ping")); err != nil {
			return false
		}
		b := make([]byte, 4)
		_, err := io.ReadFull(conn, b)
		return err == nil && string(b) == "ping"
	}
	connect := func(network string) net.Conn {
		t.Helper()
		conn, err := net.Dial(network, registry.ServiceRegistry().Get(name(network)).Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if !alive(conn) {
			t.Fatalf("no answer over %s", network)
		}
		return conn
	}
	check := func(step string, conn net.Conn, want bool) {
		t.Helper()
		if got := alive(conn); got != want {
			t.Errorf("%s: open %s connection alive: %v", step, conn.RemoteAddr().Network(), got)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(updateServices(updateServicesRequest{Data: rule("fifo")}))
	before := connect("tcp")
	must(updateServices(updateServicesRequest{Data: rule("round")}))
	check("changed", before, true)
	after, session := connect("tcp"), connect("udp")
	must(pauseServices(pauseServicesRequest{Services: names}))
	check("paused", before, false)
	check("paused", after, false)
	check("paused", session, false)

	must(resumeServices(resumeServicesRequest{Services: names}))
	before, session = connect("tcp"), connect("udp")
	must(deleteServices(deleteServicesRequest{Services: names}))
	check("deleted", before, false)
	check("deleted", session, false)

	// A tunnel is taken down and set up again while it is in use.
	exit := config.ServiceConfig{
		Name: "tunnel_7", Addr: "127.0.0.1:0", Listener: &config.ListenerConfig{Type: "tcp"},
		Handler: &config.HandlerConfig{Type: "relay", Metadata: map[string]any{"nodelay": true}},
	}
	must(createServices(createServicesRequest{Data: []config.ServiceConfig{exit}}))
	through, err := net.Dial("tcp", registry.ServiceRegistry().Get(exit.Name).Addr().String())
	must(err)
	t.Cleanup(func() { through.Close() })
	through.SetDeadline(time.Now().Add(5 * time.Second))
	to := &relay.AddrFeature{}
	must(to.ParseFrom(addr.String()))
	_, err = (&relay.Request{Version: relay.Version1, Cmd: relay.CmdConnect, Features: []relay.Feature{to}}).WriteTo(through)
	must(err)
	_, err = new(relay.Response).ReadFrom(through)
	must(err)
	must(deleteServices(deleteServicesRequest{Services: []string{exit.Name}}))
	check("tunnel deleted", through, true)
}
