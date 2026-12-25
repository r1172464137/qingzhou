package handler

import (
	"errors"
	"slices"
	"strings"

	"go-backend/internal/store/model"
)

// refreshServerAddress passes a server's new address on to whatever dials it
// or lets it in: the tunnels it is part of, the relays and exits that lead to
// its nodes, and the allowlists of the nodes it connects to. It returns what
// could not be updated.
func (h *Handler) refreshServerAddress(previous *model.Node) []string {
	current, err := h.repo.GetNodeByID(previous.ID)
	if err != nil || current == nil {
		return []string{"无法读取服务器"}
	}
	if slices.Equal(nodeAddresses(previous), nodeAddresses(current)) {
		return nil
	}
	warnings := h.refreshTunnelAddress(previous)
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		return append(warnings, err.Error())
	}
	gone := func(address string) bool {
		return address != "" && slices.Contains(nodeAddresses(previous), address) && !slices.Contains(nodeAddresses(current), address)
	}
	for i := range rows {
		row := &rows[i]
		if row.NodeID == current.ID && !isExternalInbound(row) {
			warnings = append(warnings, h.retargetRelays(row)...)
			warnings = append(warnings, h.applyChainReferrers(row.ID)...)
			if inboundShareMode(row) == "custom" && gone(strings.TrimSpace(row.ShareHost)) {
				warnings = append(warnings, "节点「"+row.Name+"」的分享地址仍是 "+row.ShareHost+"，请到节点里修改")
			}
		}
		if row.RelayWhitelist == 1 && !isExternalInbound(row) && h.dialsInto(row.ID, current.ID) {
			if err := h.applyKernel(row.KernelID, false); err != nil {
				warnings = append(warnings, "「"+row.Name+"」的白名单："+err.Error())
			}
		}
	}
	ids, err := h.repo.ListActiveTunnelIDsByNode(current.ID)
	if err != nil {
		return append(warnings, err.Error())
	}
	for _, id := range ids {
		tunnel, err := h.getTunnelRecord(id)
		if err != nil {
			return append(warnings, err.Error())
		}
		for _, address := range strings.Split(tunnel.EntryAddress, ",") {
			if gone(address) {
				name, _ := h.repo.GetTunnelName(id)
				warnings = append(warnings, "隧道「"+name+"」的入口IP 仍是 "+address+"，请到隧道里修改")
			}
		}
		chain, err := h.listChainNodesForTunnel(id)
		if err != nil {
			return append(warnings, err.Error())
		}
		for _, n := range chain {
			if n.NodeID == current.ID && gone(strings.TrimSpace(n.ConnectIP)) {
				name, _ := h.repo.GetTunnelName(id)
				warnings = append(warnings, "隧道「"+name+"」的连接地址仍是 "+n.ConnectIP+"，请到隧道里修改")
			}
		}
	}
	return warnings
}

// checkAddressChange refuses to take away the address a node is shared by:
// members would lose the node, and servers that use it as an exit could not
// be given a configuration any more.
func (h *Handler) checkAddressChange(previous, next *model.Node) error {
	rows, err := h.repo.ListNodeInboundsByNode(previous.ID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		mode := inboundShareMode(&row)
		if row.Enabled == 1 && mode != "custom" && validateShareAddress(mode, row.ShareHost, previous) == nil {
			if err := validateShareAddress(mode, row.ShareHost, next); err != nil {
				return errors.New("节点「" + row.Name + "」的分享地址会失效，" + err.Error() + "。请先到节点里换一种分享地址")
			}
		}
	}
	return nil
}

// dialsInto tells whether a server connects to a node, as part of a relay or
// because one of its nodes uses it as an exit.
func (h *Handler) dialsInto(inboundID, nodeID int64) bool {
	if slices.Contains(h.chainDialerNodeIDs(inboundID), nodeID) {
		return true
	}
	relays, err := h.repo.ListInboundRelays(inboundID)
	if err != nil {
		return true // better to apply once too often
	}
	for _, rel := range relays {
		if ids, err := h.relayDialerNodeIDs(rel.TunnelID, rel.TunnelType); err != nil || slices.Contains(ids, nodeID) {
			return true
		}
	}
	return false
}

func (h *Handler) refreshTunnelAddress(previous *model.Node) []string {
	ids, err := h.repo.ListActiveTunnelIDsByNode(previous.ID)
	if err != nil {
		return []string{err.Error()}
	}
	var warnings []string
	fail := func(id int64, err error) {
		name, _ := h.repo.GetTunnelName(id)
		warnings = append(warnings, "隧道「"+name+"」："+err.Error())
	}
	for _, id := range ids {
		state, err := h.reconstructTunnelState(id)
		if err != nil {
			fail(id, err)
			continue
		}
		// Only the servers behind the entry are dialled by others.
		dialled := slices.ContainsFunc(append([][]tunnelRuntimeNode{state.OutNodes}, state.ChainHops...), func(hop []tunnelRuntimeNode) bool {
			return slices.ContainsFunc(hop, func(n tunnelRuntimeNode) bool {
				return n.NodeID == previous.ID && strings.TrimSpace(n.ConnectIP) == ""
			})
		})
		if dialled {
			if err := h.refreshTunnelAndForwards(id); err != nil {
				fail(id, err)
			}
		}
	}
	return warnings
}
