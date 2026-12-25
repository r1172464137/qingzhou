package handler

import (
	"slices"
	"strings"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// A node or a policy can send traffic out through another node, its exit.
// While that one is down the node keeps running and lets clients in, but
// nothing gets through, so the panel has to look at the exits as well.

// exitProblem is an exit that cannot carry traffic at the moment.
type exitProblem struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Default marks the exit of everything no rule sends elsewhere.
	Default bool `json:"default,omitempty"`
}

type exitCheck struct {
	rows map[int64]*model.NodeInbound
	// states is how the nodes stand, offline the servers without connection,
	// probe the panel's last reachability check of a node and reach that of
	// the servers which use it.
	states  map[int64]nodeState
	offline map[int64]bool
	probe   func(*model.NodeInbound) *reachProbe
	reach   *exitReachStore
}

func (h *Handler) newExitCheck(rows []model.NodeInbound, states map[int64]nodeState) *exitCheck {
	c := &exitCheck{rows: make(map[int64]*model.NodeInbound, len(rows)), states: states, offline: map[int64]bool{}, probe: h.inboundProbeView, reach: h.exitReach}
	up := h.serverForwards()
	for i := range rows {
		c.rows[rows[i].ID] = &rows[i]
		if id := rows[i].NodeID; !isExternalInbound(&rows[i]) {
			if _, known := c.offline[id]; !known {
				c.offline[id] = !up(id)
			}
		}
	}
	return c
}

// problems lists the broken exits of a route: a node's own, or a policy's.
func (c *exitCheck) problems(user exitUse, route model.NodeInbound) []exitProblem {
	var out []exitProblem
	add := func(id int64, isDefault bool) {
		if slices.ContainsFunc(out, func(p exitProblem) bool { return p.ID == id }) {
			return
		}
		user.exit = id
		if reason := c.reason(user); reason != "" {
			p := exitProblem{ID: id, Reason: reason, Default: isDefault}
			if row := c.rows[id]; row != nil {
				p.Name = row.Name
			}
			out = append(out, p)
		}
	}
	if route.OutboundID != 0 {
		add(route.OutboundID, true)
	}
	for _, id := range outboundTargets(model.NodeInbound{SplitRules: route.SplitRules}) {
		add(id, false)
	}
	return out
}

// reason says why traffic handed to an exit does not get out, "" when nothing
// is known to be wrong. A node with an exit of its own depends on that too.
func (c *exitCheck) reason(use exitUse, passed ...int64) string {
	row := c.rows[use.exit]
	blocked, tried := c.reach.get(use)
	switch {
	case row == nil:
		return "已删除"
	case row.Enabled != 1:
		return "已停用"
	case isExternalInbound(row) && !tried:
		if p := c.probe(row); p != nil && !p.Skipped && !p.OK {
			return "连不上"
		}
	case isExternalInbound(row):
	case c.offline[row.NodeID] || c.states[row.ID].status == kernelStatusOffline:
		return "服务器离线"
	case c.states[row.ID].status == kernelStatusFailed:
		return "没有启动"
	case c.states[row.ID].status != kernelStatusRunning:
		return "内核未运行"
	}
	if len(blocked) > 0 {
		return "从「" + strings.Join(blocked, "」「") + "」连不上"
	}
	if row.OutboundID == 0 || slices.Contains(passed, use.exit) {
		return ""
	}
	if reason := c.reason(exitUse{user: row.ID, exit: row.OutboundID}, append(passed, use.exit)...); reason != "" {
		if next := c.rows[row.OutboundID]; next != nil {
			return "它的出口「" + next.Name + "」" + reason
		}
		return "它的出口" + reason
	}
	return ""
}

// policyExitProblems lists each policy's broken exits.
func (c *exitCheck) policies(list []model.RoutePolicy) map[int64][]exitProblem {
	out := map[int64][]exitProblem{}
	for _, p := range list {
		if problems := c.problems(exitUse{policy: true, user: p.ID}, policyRoute(model.NodeInbound{}, p)); len(problems) > 0 {
			out[p.ID] = problems
		}
	}
	return out
}

// policyDefault is where a policy sends what no narrower rule takes, on one
// entry: the exit, 0 for straight out, and the rule that says so, -1 for the
// policy's own default. blocked means that it goes nowhere.
func policyDefault(entry model.NodeInbound, p model.RoutePolicy) (exit int64, rule int, blocked bool) {
	route := policyRoute(entry, p)
	for i, r := range rowSplitRules(route) {
		if r.Disabled || !r.AllTargets || r.MemberScope == kernel.ScopeSelected || r.InboundScope == kernel.ScopeSelected && !slices.Contains(r.InboundIDs, entry.ID) ||
			r.Network != "" || r.Ports != "" || r.SourcePorts != "" || len(r.Protocols)+len(r.Sources) > 0 {
			continue
		}
		return r.OutboundID, i, r.Action == kernel.SplitBlock
	}
	return route.OutboundID, -1, false
}
