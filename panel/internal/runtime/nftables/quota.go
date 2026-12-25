package nftables

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Keep quota filtering outside the NAT table: changing a block must neither
// reset traffic counters nor leave established conntrack flows forwarding.
const quotaTable = `table inet qingzhou_quota {
    set blocked_ports { type inet_service; }
    chain incoming {
        type filter hook prerouting priority -110; policy accept;
        fib daddr type local meta l4proto { tcp, udp } th dport @blocked_ports drop
    }
    chain transit {
        type filter hook forward priority -10; policy accept;
        ct status dnat meta l4proto { tcp, udp } ct original proto-dst @blocked_ports drop
    }
    chain outgoing {
        type filter hook output priority -10; policy accept;
        ct status dnat meta l4proto { tcp, udp } ct original proto-dst @blocked_ports drop
    }
}`

func (r *SSHRunner) SetBlocked(ctx context.Context, cfg SSHConfig, port int, blocked bool) error {
	if port < 1 || port > 65535 {
		return errors.New("invalid nftables port")
	}
	return r.run(ctx, cfg, buildSetBlockedCommand(nftBinary(cfg), port, blocked))
}

// ensureQuotaTable begins a script that changes the blocked ports.
func ensureQuotaTable(nft string) string {
	return "set -eu\n" + nft + " list tables >/dev/null\ntable=qingzhou_quota\n" +
		"if ! " + nft + " list table inet \"$table\" >/dev/null 2>&1; then\n" +
		nft + " -f - <<EOF\n" + quotaTable + "\nEOF\nfi\n"
}

// renderBlocks blocks the ports of paused rules and no others. It is applied
// together with the rules, so that a paused one never forwards.
func renderBlocks(rules []Rule) string {
	var ports []string
	for _, rule := range sortedRules(rules) {
		if rule.Paused {
			ports = append(ports, strconv.Itoa(rule.InPort))
		}
	}
	script := "flush set inet qingzhou_quota blocked_ports\n"
	if len(ports) > 0 {
		script += "add element inet qingzhou_quota blocked_ports { " + strings.Join(ports, ", ") + " }\n"
	}
	return script
}

func buildSetBlockedCommand(nft string, port int, blocked bool) string {
	command := ensureQuotaTable(nft)
	element := fmt.Sprintf(" element inet \"$table\" blocked_ports '{ %d }'", port)
	if blocked {
		return command + nft + " add" + element
	}
	return command + "if " + nft + " get" + element + " >/dev/null 2>&1; then\n" + nft + " delete" + element + "\nfi"
}

func (m *Manager) SetBlocked(ctx context.Context, cfg SSHConfig, port int, blocked bool) error {
	if err := m.ensureInitialized(); err != nil {
		return err
	}
	runner, ok := m.runner.(interface {
		SetBlocked(context.Context, SSHConfig, int, bool) error
	})
	if !ok {
		return errors.New("nftables runner does not support traffic blocking")
	}
	return runner.SetBlocked(ctx, cfg, port, blocked)
}
