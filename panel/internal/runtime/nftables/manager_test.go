package nftables

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

type fakeRunner struct {
	scripts   []string
	err       error
	testErr   error
	table     []byte
	addresses []netip.Addr
}

func (f *fakeRunner) ApplyScript(ctx context.Context, cfg SSHConfig, script string) error {
	f.scripts = append(f.scripts, script)
	return f.err
}

func (f *fakeRunner) Clear(ctx context.Context, cfg SSHConfig) error {
	return f.err
}

func (f *fakeRunner) Test(ctx context.Context, cfg SSHConfig) error {
	return f.testErr
}

func (f *fakeRunner) ListTable(ctx context.Context, cfg SSHConfig) ([]byte, error) {
	return f.table, nil
}

func (f *fakeRunner) Addresses(ctx context.Context, cfg SSHConfig) ([]netip.Addr, error) {
	return f.addresses, nil
}

func (f *fakeRunner) Connect(ctx context.Context, cfg SSHConfig, host string, port int) (float64, error) {
	return 0, nil
}

func TestManagerReconcileAppliesRenderedScript(t *testing.T) {
	runner := &fakeRunner{}
	manager := NewManager(runner)
	plan := NodePlan{
		NodeID: 7,
		Rules:  []Rule{{ForwardID: 42, InPort: 24000, TargetHost: "198.51.100.20", TargetPort: 443, Protocols: []string{"tcp", "udp"}}},
	}

	result, err := manager.Reconcile(context.Background(), SSHConfig{Host: "203.0.113.10", Port: 22, Username: "root"}, plan)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(runner.scripts) != 1 {
		t.Fatalf("expected 1 script, got %d", len(runner.scripts))
	}
	if !strings.Contains(runner.scripts[0], `qingzhou forward:42 dnat tcp`) {
		t.Fatalf("script missing forward comment:\n%s", runner.scripts[0])
	}
	if result.NodeID != 7 || result.Hashes[42] == "" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestManagerReconcileReturnsRunnerError(t *testing.T) {
	runner := &fakeRunner{err: errors.New("ssh failed")}
	manager := NewManager(runner)

	_, err := manager.Reconcile(context.Background(), SSHConfig{Host: "203.0.113.10", Port: 22, Username: "root"}, NodePlan{NodeID: 7})
	if !errors.Is(err, runner.err) {
		t.Fatalf("expected original runner error, got %v", err)
	}
}

func TestManagerTestPassesThroughRunnerError(t *testing.T) {
	runner := &fakeRunner{testErr: errors.New("probe failed")}
	manager := NewManager(runner)

	err := manager.Test(context.Background(), SSHConfig{Host: "203.0.113.10", Port: 22, Username: "root"})
	if !errors.Is(err, runner.testErr) {
		t.Fatalf("expected original runner error, got %v", err)
	}
}

func TestManagerCollectCountersParsesRunnerTable(t *testing.T) {
	runner := &fakeRunner{table: []byte(`counter packets 3 bytes 2048 comment "qingzhou forward:77 to-target tcp"`)}
	manager := NewManager(runner)

	samples, err := manager.CollectCounters(context.Background(), SSHConfig{Host: "203.0.113.10", Port: 22, Username: "root"})
	if err != nil {
		t.Fatalf("CollectCounters: %v", err)
	}
	if len(samples) != 1 {
		t.Fatalf("expected 1 sample, got %d: %+v", len(samples), samples)
	}
	want := CounterSample{
		ForwardID: 77,
		Direction: CounterDirectionToTarget,
		Protocol:  "tcp",
		Bytes:     2048,
		Packets:   3,
	}
	if samples[0] != want {
		t.Fatalf("expected %+v, got %+v", want, samples[0])
	}
}

// The blocked ports change in the same batch as the rules: a paused rule must
// not forward for a moment after a restart, and a deleted one leaves no block.
func TestManagerReconcileBlocksPausedRulesOnly(t *testing.T) {
	runner := &fakeRunner{}
	rule := func(id int64, paused bool) Rule {
		return Rule{ForwardID: id, Paused: paused, InPort: 30000 + int(id), TargetHost: "198.51.100.20", TargetPort: 80}
	}
	for want, rules := range map[string][]Rule{
		"}\nflush set inet qingzhou_quota blocked_ports\nadd element inet qingzhou_quota blocked_ports { 30001, 30003 }\n": {rule(3, true), rule(2, false), rule(1, true)},
		"}\nflush set inet qingzhou_quota blocked_ports\n":                                                                 {rule(2, false)},
	} {
		result, err := NewManager(runner).Reconcile(context.Background(), SSHConfig{}, NodePlan{Rules: rules})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(result.Script, want) || runner.scripts[len(runner.scripts)-1] != result.Script {
			t.Errorf("missing %q in\n%s", want, result.Script)
		}
	}
}

// A rule answers on the address chosen for it only when the server has it: the
// public one of a cloud server would match no packet at all. Rules from before
// that was checked go on, on all addresses.
func TestManagerReconcileBindsToAddressesOfTheServer(t *testing.T) {
	runner := &fakeRunner{addresses: []netip.Addr{netip.MustParseAddr("192.0.2.5"), netip.MustParseAddr("2001:db8::5")}}
	manager := NewManager(runner)
	rule := func(id int64, bind, target string) Rule {
		return Rule{ForwardID: id, InPort: 30000 + int(id), BindIP: bind, TargetHost: target, TargetPort: 80, Protocols: []string{"tcp"}}
	}
	plan := NodePlan{Rules: []Rule{
		rule(1, "192.0.2.5", "198.51.100.20"),
		rule(2, "[2001:DB8::5]", "2001:db8:1::20"),
		rule(3, "0.0.0.0", "198.51.100.20"),
		rule(4, "203.0.113.9", "198.51.100.20"),
		rule(5, "2001:db8::5", "198.51.100.20"),
		rule(6, "entry.example.com", "198.51.100.20"),
	}}

	for saved, reason := range map[int64]string{1: "", 2: "", 3: "", 4: "网卡上没有监听 IP 203.0.113.9", 5: "都是 IPv6", 6: "没有监听 IP entry.example.com"} {
		plan.Saved = saved
		if _, err := manager.Reconcile(context.Background(), SSHConfig{}, plan); (err != nil) != (reason != "") || err != nil && !strings.Contains(err.Error(), reason) {
			t.Errorf("rule %d saved: %v, want %q", saved, err, reason)
		}
	}
	script := runner.scripts[len(runner.scripts)-1]
	for _, want := range []string{
		"    ip daddr 192.0.2.5 tcp dport 30001 counter",
		"    ip6 daddr 2001:db8::5 tcp dport 30002 counter",
		"\n    tcp dport 30003 counter",
		"\n    tcp dport 30004 counter",
		"\n    tcp dport 30005 counter",
		"\n    tcp dport 30006 counter",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("missing %q in\n%s", want, script)
		}
	}
}

func TestManagerMethodsRequireInitializedRunner(t *testing.T) {
	cfg := SSHConfig{Host: "203.0.113.10", Port: 22, Username: "root"}
	plan := NodePlan{NodeID: 7}
	expected := errors.New("nftables manager not initialized")

	var nilManager *Manager
	if err := nilManager.Test(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from nil manager Test, got %v", err)
	}

	if _, err := nilManager.Reconcile(context.Background(), cfg, plan); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from nil manager Reconcile, got %v", err)
	}

	if err := nilManager.Clear(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from nil manager Clear, got %v", err)
	}

	if _, err := nilManager.CollectCounters(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from nil manager CollectCounters, got %v", err)
	}

	manager := &Manager{}
	if err := manager.Test(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from Test, got %v", err)
	}

	if _, err := manager.Reconcile(context.Background(), cfg, plan); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from Reconcile, got %v", err)
	}

	if err := manager.Clear(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from Clear, got %v", err)
	}

	if _, err := manager.CollectCounters(context.Background(), cfg); err == nil || err.Error() != expected.Error() {
		t.Fatalf("expected not initialized error from CollectCounters, got %v", err)
	}
}
