package handler

import (
	"slices"
	"strings"
)

// Whether a relay line can carry traffic, as far as the panel knows. A rule
// that is switched on forwards nothing while a server on its way is offline.
// Servers in nftables mode forward in the system's kernel, with or without
// the agent.
const (
	relayOK          = "ok"
	relayDeleted     = "deleted" // the forward behind the line is gone
	relayPaused      = "paused"
	relayOffline     = "offline"     // a server on the way is offline
	relayUnreachable = "unreachable" // the last measurement did not get through
	relayPartly      = "partly"      // one of several entry servers is offline
)

// relayCheck works out the state of relay lines, asking for each tunnel's
// servers once.
type relayCheck struct {
	h        *Handler
	forwards func(nodeID int64) bool // whether the server is up
	chains   map[int64][]chainNodeRecord
}

func (h *Handler) newRelayCheck(forwards func(nodeID int64) bool) *relayCheck {
	return &relayCheck{h: h, forwards: forwards, chains: map[int64][]chainNodeRecord{}}
}

// line returns a relay line's state and what is in its way: the offline
// servers, or the leg that did not answer.
//
// Servers side by side stand in for each other, so a stage is down when all of
// its servers are. Entries do not: each is a line of its own in the
// subscriptions.
func (c *relayCheck) line(relayID, tunnelID int64, tunnelType int, forwardExists bool, forwardStatus int) (state, detail string, err error) {
	switch {
	case !forwardExists:
		return relayDeleted, "", nil
	case forwardStatus != 1:
		return relayPaused, "", nil
	}
	chain, loaded := c.chains[tunnelID]
	if !loaded {
		if chain, err = c.h.listChainNodesForTunnel(tunnelID); err != nil {
			return "", "", err
		}
		c.chains[tunnelID] = chain
	}
	entries, hops, exits := splitChainNodeGroups(chain)
	if len(entries) == 0 || tunnelType == 2 && len(exits) == 0 {
		return relayDeleted, "", nil // its tunnel is gone, or an end of it
	}
	names := func(stage []chainNodeRecord) (out []string) {
		for _, n := range stage {
			if !c.forwards(n.NodeID) {
				out = append(out, firstNonEmpty(n.NodeName, "已删除的服务器"))
			}
		}
		return out
	}
	var offline []string
	for _, stage := range append([][]chainNodeRecord{entries, exits}, hops...) {
		if down := names(stage); len(down) == len(stage) {
			offline = append(offline, down...)
		}
	}
	if len(offline) > 0 {
		slices.Sort(offline)
		return relayOffline, strings.Join(slices.Compact(offline), "、"), nil
	}
	if latency, ok := c.h.relayLatency.get(relayID); ok {
		for _, hop := range latency.Hops {
			if hop.unreachable {
				return relayUnreachable, hop.From + " → " + hop.To, nil
			}
		}
	}
	if down := names(entries); len(down) > 0 {
		return relayPartly, strings.Join(down, "、"), nil
	}
	return relayOK, "", nil
}

// serverForwards tells whether a server is up without asking another panel: a
// shared server has the state its own panel gave last (syncRemoteNodeStatuses)
// and counts as up until then.
func (h *Handler) serverForwards() func(nodeID int64) bool {
	nodes := map[int64]*nodeRecord{}
	return func(nodeID int64) bool {
		n, err := h.cachedNode(nodes, nodeID)
		if err != nil {
			return false
		}
		if n.IsRemote == 1 {
			online, known := h.sharedOnline.Load(nodeID)
			return !known || online == true
		}
		return n.Status == 1 || isNftablesForwardMode(n.ForwardMode)
	}
}
