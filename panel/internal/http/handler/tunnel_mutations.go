package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/repo"
)

// tunnelFlowBothDirections is what the tunnel's flow column holds now that
// traffic is no longer billed: both directions count.
const tunnelFlowBothDirections = 2

func (h *Handler) tunnelGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	items, err := h.repo.ListTunnels()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.attachBestExitStates(items)
	for _, it := range items {
		if asInt64(it["id"], 0) == id {
			response.WriteJSON(w, response.OK(it))
			return
		}
	}
	response.WriteJSON(w, response.ErrDefault("隧道不存在"))
}

func (h *Handler) tunnelUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	// No billing any more: every tunnel counts both directions, byte for byte.
	flow, trafficRatio := int64(tunnelFlowBothDirections), 1.0
	if err := validateTunnelConnectIPConstraints(req); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	id := asInt64(req["id"], 0)
	if id <= 0 {
		response.WriteJSON(w, response.ErrDefault("隧道ID不能为空"))
		return
	}
	typeVal := asInt(req["type"], 1)
	ipPreference := asString(req["ipPreference"])
	_, hasProbeTargetHost := req["probeTargetHost"]
	_, hasProbeTargetPort := req["probeTargetPort"]
	probeTargetFieldsPresent := hasProbeTargetHost || hasProbeTargetPort
	probeTargetHost := ""
	probeTargetPort := 0
	if probeTargetFieldsPresent {
		probeTarget, probeTargetConfigured, err := parseTunnelProbeTargetFromRequest(req)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		if probeTargetConfigured {
			probeTargetHost = probeTarget.Host
			probeTargetPort = probeTarget.Port
		}
	}
	oldEntryNodeIDs, err := h.tunnelEntryNodeIDs(id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	oldTunnel, err := h.getTunnelRecord(id)
	if err != nil || oldTunnel == nil {
		response.WriteJSON(w, response.ErrDefault("隧道不存在"))
		return
	}
	if !probeTargetFieldsPresent && oldTunnel != nil {
		probeTargetHost = oldTunnel.ProbeTargetHost
		probeTargetPort = oldTunnel.ProbeTargetPort
	}
	name := asString(req["name"])
	if current, _ := h.repo.GetTunnelName(id); name != current {
		if err := h.checkNewTunnelName(name); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	entryAddress := oldTunnel.EntryAddress
	if raw, ok := req["inIp"]; ok {
		if entryAddress, err = parseEntryAddress(asString(raw)); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	oldChainRows, err := h.listChainNodesForTunnel(id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	now := time.Now().UnixMilli()
	localDomain := h.federationLocalDomain()

	// Check the complete request and known database constraints before changing
	// any existing listener or remote binding.
	validationTx := h.repo.BeginTx()
	if validationTx.Error != nil {
		response.WriteJSON(w, response.Err(-2, validationTx.Error.Error()))
		return
	}
	defer validationTx.Rollback()
	runtimeState, err := h.prepareTunnelCreateState(validationTx, req, typeVal, id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	runtimeState.TunnelID = id
	runtimeState.IPPreference = ipPreference
	entryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, inNode := range runtimeState.InNodes {
		if inNode.NodeID > 0 {
			entryNodeIDs = append(entryNodeIDs, inNode.NodeID)
		}
	}
	engine := oldTunnel.Engine
	if raw, ok := req["engine"]; ok {
		if engine, err = normalizeTunnelEngine(asString(raw)); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	if engine == tunnelEngineRealm {
		if err := h.validateRealmTunnelTx(validationTx, typeVal, entryNodeIDs); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}

	if err := h.validateTunnelEntryPortConflictsForNewEntriesTx(validationTx, id, oldEntryNodeIDs, entryNodeIDs); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := validateTunnelRuntimeBeforeApply(runtimeState); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	updateProtocol := "tls"
	if len(runtimeState.OutNodes) > 0 && strings.TrimSpace(runtimeState.OutNodes[0].Protocol) != "" {
		updateProtocol = strings.TrimSpace(runtimeState.OutNodes[0].Protocol)
	} else if len(runtimeState.InNodes) > 0 && strings.TrimSpace(runtimeState.InNodes[0].Protocol) != "" {
		updateProtocol = strings.TrimSpace(runtimeState.InNodes[0].Protocol)
	}
	if err := h.repo.UpdateTunnelTx(validationTx, id, name, typeVal,
		flow, trafficRatio, asInt(req["status"], 1),
		entryAddress, ipPreference, updateProtocol, probeTargetHost, probeTargetPort, now); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.validateTunnelChainReplacementTx(validationTx, runtimeState); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := validationTx.Rollback().Error; err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.validateNftablesTunnelState(entryNodeIDs); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	var warnings []string
	if err := h.cleanupFederationRuntime(id); err != nil {
		var later error
		if warnings, later = h.releaseLater(id, func(nodeID int64) bool { return runtimeState.Nodes[nodeID] != nil }); later != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	if oldTunnel.Type == 2 && typeVal != 2 {
		h.cleanupTunnelRuntime(id)
	}

	var federationBindings []repo.FederationTunnelBinding
	var federationReleaseRefs []federationRuntimeReleaseRef
	federationBindings, federationReleaseRefs, err = h.applyFederationRuntime(runtimeState, localDomain)
	if err != nil {
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	applyTunnelPortsToRequest(req, runtimeState)

	tx := h.repo.BeginTx()
	if tx.Error != nil {
		tx.Rollback()
		err := errors.Join(tx.Error, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	defer func() { tx.Rollback() }()

	if err := h.repo.UpdateTunnelTx(
		tx,
		id,
		name,
		typeVal,
		flow,
		trafficRatio,
		asInt(req["status"], 1),
		entryAddress,
		ipPreference,
		updateProtocol,
		probeTargetHost,
		probeTargetPort,
		now,
	); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	if err := h.repo.SetTunnelEngineTx(tx, id, engine); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.DeleteChainTunnelsByTunnelTx(tx, id); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.replaceTunnelChainsTx(tx, id, req); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.ReplaceFederationTunnelBindingsTx(tx, id, federationBindings); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	newEntryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, in := range runtimeState.InNodes {
		if in.NodeID > 0 {
			newEntryNodeIDs = append(newEntryNodeIDs, in.NodeID)
		}
	}
	if err := h.validateTunnelEntryPortConflictsForNewEntriesTx(tx, id, oldEntryNodeIDs, newEntryNodeIDs); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	newEntryNodeIDs, _ = h.tunnelEntryNodeIDs(id)
	if !sameInt64Set(oldEntryNodeIDs, newEntryNodeIDs) {
		h.cleanupTunnelForwardRuntimesOnRemovedEntryNodes(id, oldEntryNodeIDs, newEntryNodeIDs)
		h.syncTunnelForwardsEntryPorts(id, newEntryNodeIDs)
	}

	rulesNeedSync := tunnelForwardRuntimeNeedsSync(oldTunnel.Type, typeVal, oldEntryNodeIDs, newEntryNodeIDs)
	if typeVal == 2 {
		applyRuntime := h.applyTunnelRuntime
		if oldTunnel != nil && oldTunnel.Type == 2 {
			applyRuntime = h.applyTunnelRuntimeUpsert
		}
		createdChains, createdServices, applyErr := applyRuntime(runtimeState)
		if applyErr != nil {
			updateProtocol := "tls"
			if len(runtimeState.InNodes) > 0 && strings.TrimSpace(runtimeState.InNodes[0].Protocol) != "" {
				updateProtocol = strings.TrimSpace(runtimeState.InNodes[0].Protocol)
			}
			if oldTunnel == nil || oldTunnel.Type != 2 {
				h.rollbackTunnelRuntime(createdChains, createdServices, id, updateProtocol)
			}
			applyErr = errors.Join(applyErr, h.cleanupFederationRuntime(id))
			if len(federationReleaseRefs) == 0 && shouldDeferTunnelRuntimeApplyError(applyErr) {
				response.WriteJSON(w, response.OKEmpty())
				return
			}
			response.WriteJSON(w, response.ErrDefault(applyErr.Error()))
			return
		}
		warnings = append(warnings, missedServers(runtimeState, createdChains, createdServices)...)
		newChainRows, _ := h.listChainNodesForTunnel(id)
		h.cleanupObsoleteTunnelRuntime(id, oldChainRows, newChainRows)
		// The rules know how many servers there are to try.
		rulesNeedSync = rulesNeedSync || nextHopCandidates(oldChainRows) != nextHopCandidates(newChainRows)
	}

	if engine != oldTunnel.Engine {
		writeSaved(w, h.switchTunnelEngine(id, tunnelIsRealm(oldTunnel), oldEntryNodeIDs, newEntryNodeIDs))
		return
	}
	if engine == tunnelEngineRealm {
		// realm renders whole nodes: re-render the old and new entries
		// (forward ports, tunnel status).
		missed, err := h.syncRealmNodes(append(append([]int64{}, oldEntryNodeIDs...), newEntryNodeIDs...), nil)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		writeSaved(w, missed)
		return
	}

	if rulesNeedSync {
		missed, err := h.syncTunnelForwards(id)
		warnings = append(warnings, missed...)
		if err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	writeSaved(w, warnings)
}

func tunnelForwardRuntimeNeedsSync(oldType, newType int, oldEntryNodeIDs, newEntryNodeIDs []int64) bool {
	if oldType != newType {
		return true
	}
	return !sameInt64Set(oldEntryNodeIDs, newEntryNodeIDs)
}

func sameInt64Set(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	m := make(map[int64]int, len(a))
	for _, v := range a {
		m[v]++
	}
	for _, v := range b {
		c, ok := m[v]
		if !ok || c <= 0 {
			return false
		}
		if c == 1 {
			delete(m, v)
			continue
		}
		m[v] = c - 1
	}
	return len(m) == 0
}

func forwardPortNodeIDs(ports []forwardPortRecord) []int64 {
	ids := make([]int64, 0, len(ports))
	for _, fp := range ports {
		if fp.NodeID <= 0 {
			continue
		}
		ids = append(ids, fp.NodeID)
	}
	return uniqueInt64s(ids)
}

func (h *Handler) deleteForwardServicesOnNodeBatch(forward *forwardRecord, nodeID int64) error {
	if h == nil || forward == nil || nodeID <= 0 {
		return errors.New("invalid forward service cleanup context")
	}
	if tunnel, err := h.getTunnelRecord(forward.TunnelID); err == nil && tunnelIsRealm(tunnel) {
		// The forward left a realm tunnel: re-rendering drops it there.
		_, err := h.syncRealmNodes([]int64{nodeID}, nil)
		return err
	}
	if nft, err := h.leaveNftablesNode(forward.ID, nodeID); nft || err != nil {
		return err
	}
	bases, err := h.forwardServiceBaseCandidates(forward)
	if err != nil {
		return err
	}
	if len(bases) == 0 {
		return nil
	}

	names := make([]string, 0, len(bases)*3)
	seen := make(map[string]struct{}, len(bases)*3)
	appendName := func(name string) {
		if strings.TrimSpace(name) == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	for _, base := range bases {
		appendName(base + "_tcp")
		appendName(base + "_udp")
		appendName(base)
	}
	if len(names) == 0 {
		return nil
	}

	payload := map[string]interface{}{"services": names}
	_, err = h.sendNodeCommand(nodeID, "DeleteService", payload, false, true)
	return err
}

func uniqueInt64s(input []int64) []int64 {
	if len(input) <= 1 {
		return input
	}
	seen := make(map[int64]struct{}, len(input))
	out := make([]int64, 0, len(input))
	for _, v := range input {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func diffInt64s(base, subtract []int64) []int64 {
	if len(base) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(subtract))
	for _, v := range subtract {
		seen[v] = struct{}{}
	}
	out := make([]int64, 0, len(base))
	for _, v := range base {
		if _, ok := seen[v]; ok {
			continue
		}
		out = append(out, v)
	}
	return uniqueInt64s(out)
}

func (h *Handler) cleanupTunnelForwardRuntimesOnRemovedEntryNodes(tunnelID int64, oldEntryNodeIDs, newEntryNodeIDs []int64) {
	if h == nil || h.repo == nil || tunnelID <= 0 {
		return
	}

	removedNodeIDs := diffInt64s(oldEntryNodeIDs, newEntryNodeIDs)
	if len(removedNodeIDs) == 0 {
		return
	}

	forwards, err := h.listForwardsByTunnel(tunnelID)
	if err != nil || len(forwards) == 0 {
		return
	}

	for i := range forwards {
		f := &forwards[i]
		if f == nil {
			continue
		}
		for _, nodeID := range removedNodeIDs {
			_ = h.deleteForwardServicesOnNode(f, nodeID)
		}
	}
}

func (h *Handler) syncTunnelForwardsEntryPorts(tunnelID int64, entryNodeIDs []int64) {
	if h == nil || h.repo == nil || tunnelID <= 0 {
		return
	}
	entryNodeIDs = uniqueInt64s(entryNodeIDs)
	if len(entryNodeIDs) == 0 {
		return
	}

	forwards, err := h.listForwardsByTunnel(tunnelID)
	if err != nil || len(forwards) == 0 {
		return
	}

	allowInIP := len(entryNodeIDs) == 1
	for i := range forwards {
		f := &forwards[i]
		if f == nil {
			continue
		}
		oldPorts, err := h.listForwardPorts(f.ID)
		if err != nil {
			continue
		}
		referencePort := pickForwardPortFromRecords(oldPorts)
		if referencePort <= 0 {
			continue
		}

		// Build a map of existing node → port/inIP from old records.
		oldPortByNode := make(map[int64]forwardPortRecord)
		for _, fp := range oldPorts {
			if fp.NodeID > 0 {
				oldPortByNode[fp.NodeID] = fp
			}
		}

		entries := make([]forwardPortReplaceEntry, 0, len(entryNodeIDs))
		for _, nid := range entryNodeIDs {
			if existing, ok := oldPortByNode[nid]; ok && existing.Port > 0 {
				// Existing entry node: keep its current port.
				inIP := existing.InIP
				if !allowInIP {
					inIP = ""
				}
				entries = append(entries, forwardPortReplaceEntry{NodeID: nid, Port: existing.Port, InIP: inIP})
				continue
			}

			// New entry node: try to follow the reference port.
			port := h.resolvePortForNewEntryNode(nid, referencePort, f.ID)
			inIP := ""
			if allowInIP {
				// For single-entry tunnels, try to preserve inIP from old records.
				for _, fp := range oldPorts {
					if strings.TrimSpace(fp.InIP) != "" {
						inIP = fp.InIP
						break
					}
				}
			}
			entries = append(entries, forwardPortReplaceEntry{NodeID: nid, Port: port, InIP: inIP})
		}
		_ = h.repo.ReplaceForwardPorts(f.ID, entries)
	}
}

func (h *Handler) tunnelDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	if err := h.cleanupFederationRuntime(id); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := h.removeTunnel(id); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

// removeTunnel takes a tunnel and its rules off the servers and out of the
// panel. The rules go first: they would stay on their ports, without a way out.
func (h *Handler) removeTunnel(id int64) error {
	nft, entries, err := h.tunnelUsesNftables(id)
	if err != nil {
		return err
	}
	if tunnel, err := h.getTunnelRecord(id); err == nil && !nft && !tunnelIsRealm(tunnel) {
		forwards, err := h.listForwardsByTunnel(id)
		if err != nil {
			return err
		}
		for i := range forwards {
			err := h.controlForwardServices(&forwards[i], "DeleteService", true)
			var lost *noAnswer
			if errors.As(err, &lost) {
				return fmt.Errorf("规则「%s」没能从共享服务器上删掉：%w。如果对方不再恢复，请先强制删除这条规则", forwards[i].Name, err)
			}
			if err != nil {
				log.Printf("rule of a deleted tunnel not removed tunnel_id=%d forward_id=%d err=%v", id, forwards[i].ID, err)
			}
		}
	}
	h.cleanupTunnelRuntime(id)
	if err := h.deleteTunnelByID(id); err != nil {
		return err
	}
	if nft && len(entries) > 0 {
		if err := h.reconcileNftablesNodeByRequest(entries[0]); err != nil {
			log.Printf("rules of a deleted tunnel not removed tunnel_id=%d node_id=%d err=%v", id, entries[0], err)
		}
	}
	return nil
}

func (h *Handler) tunnelDiagnose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := asInt64FromBodyKey(r, w, "tunnelId")
	if id <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), diagnosisRequestTimeout)
	defer cancel()
	result, err := h.diagnoseTunnelRuntime(ctx, id)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "不完整") {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(result))
}

func (h *Handler) tunnelUpdateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		Tunnels []struct {
			ID  int64 `json:"id"`
			Inx int   `json:"inx"`
		} `json:"tunnels"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	for _, t := range req.Tunnels {
		h.repo.UpdateTunnelOrder(t.ID, t.Inx, time.Now().UnixMilli())
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) tunnelBatchDelete(w http.ResponseWriter, r *http.Request) {
	ids := idsFromBody(r, w)
	if ids == nil {
		return
	}
	success := 0
	fail := 0
	failures := make([]batchFailureDetail, 0)
	for _, id := range ids {
		tunnelName, _ := h.repo.GetTunnelName(id)
		if _, err := h.getTunnelRecord(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
			continue
		}
		if err := h.cleanupFederationRuntime(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
			continue
		}
		if err := h.removeTunnel(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
		} else {
			success++
		}
	}
	response.WriteJSON(w, response.OK(batchOperationResult{SuccessCount: success, FailCount: fail, Failures: failures}))
}

func (h *Handler) deleteTunnelByID(id int64) error {
	if h == nil || h.repo == nil {
		return errors.New("repository not initialized")
	}

	tunnelName, _ := h.repo.GetTunnelName(id)
	tunnel, _ := h.repo.GetTunnelRecord(id)
	entryNodeIDs, _ := h.tunnelEntryNodeIDs(id)
	if err := h.repo.DeleteTunnelCascade(id); err != nil {
		return err
	}
	if tunnelIsRealm(tunnel) {
		_, _ = h.syncRealmNodes(entryNodeIDs, nil)
	}

	shareID, port, ok := parsePeerShareInfoFromFederationTunnelName(tunnelName)
	if !ok {
		return nil
	}

	return h.repo.MarkPeerShareRuntimeReleasedByPort(shareID, port, time.Now().UnixMilli())
}

func (h *Handler) tunnelEntryNodeIDs(tunnelID int64) ([]int64, error) {
	return h.repo.TunnelEntryNodeIDs(tunnelID)
}
