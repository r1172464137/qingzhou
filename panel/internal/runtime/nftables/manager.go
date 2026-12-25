package nftables

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type Manager struct {
	runner Runner
}

func NewManager(runner Runner) *Manager {
	if runner == nil {
		runner = NewSSHRunner()
	}
	return &Manager{runner: runner}
}

func (m *Manager) Test(ctx context.Context, cfg SSHConfig) error {
	if err := m.ensureInitialized(); err != nil {
		return err
	}
	return m.runner.Test(ctx, cfg)
}

func (m *Manager) Reconcile(ctx context.Context, cfg SSHConfig, plan NodePlan) (ApplyResult, error) {
	if err := m.ensureInitialized(); err != nil {
		return ApplyResult{}, err
	}
	if plan.Generation == "" {
		plan.Generation = uuid.NewString()
	}
	rules, err := m.bindRules(ctx, cfg, plan)
	if err != nil {
		return ApplyResult{}, err
	}
	plan.Rules = rules
	result := ApplyResult{
		NodeID: plan.NodeID,
		Script: RenderTable(plan) + renderBlocks(plan.Rules),
		Hashes: PlanHashes(plan),
	}
	if err := m.runner.ApplyScript(ctx, cfg, result.Script); err != nil {
		return ApplyResult{}, err
	}
	return result, nil
}

// bindRules leaves a rule its listen address only where packets can match it.
func (m *Manager) bindRules(ctx context.Context, cfg SSHConfig, plan NodePlan) ([]Rule, error) {
	rules := slices.Clone(plan.Rules)
	var addresses []netip.Addr
	for i := range rules {
		rule := &rules[i]
		wanted := rule.BindIP
		rule.BindIP = ""
		address, err := netip.ParseAddr(strings.Trim(wanted, "[]"))
		if wanted == "" || err == nil && address.IsUnspecified() {
			continue
		}
		if addresses == nil {
			if addresses, err = m.runner.Addresses(ctx, cfg); err != nil {
				return nil, err
			}
		}
		var problem error
		if !slices.Contains(addresses, address) {
			problem = fmt.Errorf("服务器的网卡上没有监听 IP %s（云服务器的公网 IP 多半不在网卡上），请换一个，或留空监听全部地址", wanted)
		} else if nftAddressFamily(address.String()) != nftAddressFamily(rule.TargetHost) {
			problem = fmt.Errorf("监听 IP %s 和目标要么都是 IPv4，要么都是 IPv6", wanted)
		}
		if problem == nil {
			rule.BindIP = address.String()
		} else if rule.ForwardID == plan.Saved {
			return nil, problem
		}
	}
	return rules, nil
}

func (m *Manager) Clear(ctx context.Context, cfg SSHConfig) error {
	if err := m.ensureInitialized(); err != nil {
		return err
	}
	return m.runner.Clear(ctx, cfg)
}

func (m *Manager) CollectCounters(ctx context.Context, cfg SSHConfig) ([]CounterSample, error) {
	if err := m.ensureInitialized(); err != nil {
		return nil, err
	}
	listing, err := m.runner.ListTable(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return ParseCounterSamples(listing), nil
}

// Connect opens a connection from the server to a target and returns how many
// milliseconds that took.
func (m *Manager) Connect(ctx context.Context, cfg SSHConfig, host string, port int) (float64, error) {
	if err := m.ensureInitialized(); err != nil {
		return 0, err
	}
	return m.runner.Connect(ctx, cfg, host, port)
}

func (m *Manager) ensureInitialized() error {
	if m == nil || m.runner == nil {
		return errors.New("nftables manager not initialized")
	}
	return nil
}
