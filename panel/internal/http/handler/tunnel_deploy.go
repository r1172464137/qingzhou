package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go-backend/internal/http/response"
)

// Setting tunnels up on their servers, and taking them down.

// redeployTunnelAndForwards takes a tunnel down and sets it up again. It
// returns warnings about servers that are offline and get theirs later.
func (h *Handler) redeployTunnelAndForwards(tunnelID int64) ([]string, error) {
	return h.deployTunnelAndForwards(tunnelID, true)
}

// refreshTunnelAndForwards sends a tunnel once more. Servers leave alone what
// they have already, so one of them coming back does not interrupt the others.
func (h *Handler) refreshTunnelAndForwards(tunnelID int64) error {
	_, err := h.deployTunnelAndForwards(tunnelID, false)
	return err
}

func (h *Handler) deployTunnelAndForwards(tunnelID int64, fresh bool) ([]string, error) {
	tunnel, err := h.getTunnelRecord(tunnelID)
	if err != nil {
		return nil, err
	}

	var warnings []string
	if tunnel.Type == 2 {
		state, err := h.reconstructTunnelState(tunnelID)
		if err != nil {
			return nil, err
		}
		if err := validateTunnelRuntimeBeforeApply(state); err != nil {
			return nil, err
		}
		for _, node := range state.Nodes {
			fresh = fresh || node != nil && node.IsRemote == 1 // set up by the other panel
		}
		if !fresh {
			if _, _, err := h.applyTunnelRuntimeUpsert(state); err != nil {
				return nil, err
			}
			return h.syncTunnelForwards(tunnelID)
		}
		if err := h.cleanupFederationRuntime(tunnelID); err != nil {
			return nil, err
		}
		h.cleanupTunnelRuntime(tunnelID)
		federationBindings, federationReleaseRefs, fedErr := h.applyFederationRuntime(state, h.federationLocalDomain())
		if fedErr != nil {
			return nil, errors.Join(fedErr, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		}
		tx := h.repo.BeginTx()
		if tx.Error != nil {
			return nil, errors.Join(tx.Error, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		}
		if replaceErr := h.repo.ReplaceFederationTunnelBindingsTx(tx, tunnelID, federationBindings); replaceErr != nil {
			tx.Rollback()
			return nil, errors.Join(replaceErr, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		}
		if portErr := h.repo.UpdateSharedTunnelPortsTx(tx, tunnelID, federationBindings); portErr != nil {
			tx.Rollback()
			return nil, errors.Join(portErr, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		}
		if commitErr := tx.Commit().Error; commitErr != nil {
			return nil, errors.Join(commitErr, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		}
		chains, services, applyErr := h.applyTunnelRuntime(state)
		if applyErr != nil {
			applyErr = errors.Join(applyErr, h.cleanupFederationRuntime(tunnelID))
			return nil, applyErr
		}
		warnings = missedServers(state, chains, services)
	}
	missed, err := h.syncTunnelForwards(tunnelID)
	return append(warnings, missed...), err
}

// syncTunnelForwards sends the rules of a tunnel. One that is refused does not
// keep the others from their servers.
func (h *Handler) syncTunnelForwards(tunnelID int64) ([]string, error) {
	forwards, err := h.listForwardsByTunnel(tunnelID)
	if err != nil {
		return nil, err
	}
	var warnings []string
	var refused []error
	for i := range forwards {
		missed, err := h.syncForwardServicesWithWarnings(&forwards[i], "UpdateService", true)
		warnings = append(warnings, missed...)
		if err != nil {
			refused = append(refused, fmt.Errorf("规则「%s」：%w", forwards[i].Name, err))
		}
	}
	return warnings, errors.Join(refused...)
}

func (h *Handler) tunnelBatchRedeploy(w http.ResponseWriter, r *http.Request) {
	ids := idsFromBody(r, w)
	if ids == nil {
		return
	}
	success := 0
	fail := 0
	failures := make([]batchFailureDetail, 0)
	for _, tunnelID := range ids {
		tunnel, tunnelErr := h.getTunnelRecord(tunnelID)
		tunnelName := ""
		if tunnelErr == nil && tunnel != nil {
			tunnelName, _ = h.repo.GetTunnelName(tunnelID)
		}
		if tunnelErr != nil {
			fail++
			failures = appendBatchFailure(failures, tunnelID, tunnelName, tunnelErr)
			continue
		}
		if nftMode, entryNodeIDs, modeErr := h.tunnelUsesNftables(tunnelID); modeErr != nil {
			fail++
			failures = appendBatchFailure(failures, tunnelID, tunnelName, modeErr)
			continue
		} else if nftMode {
			if len(entryNodeIDs) == 0 {
				fail++
				failures = appendBatchFailureReason(failures, tunnelID, tunnelName, "nftables 转发缺少入口服务器")
				continue
			}
			if reconcileErr := h.reconcileNftablesNodeByRequest(entryNodeIDs[0]); reconcileErr != nil {
				fail++
				failures = appendBatchFailure(failures, tunnelID, tunnelName, reconcileErr)
				continue
			}
			success++
			continue
		}
		warnings, err := h.redeployTunnelAndForwards(tunnelID)
		if err == nil && len(warnings) > 0 {
			err = errors.New(strings.Join(once(warnings), "；"))
		}
		if err != nil {
			fail++
			failures = appendBatchFailure(failures, tunnelID, tunnelName, err)
			continue
		}
		success++
	}
	response.WriteJSON(w, response.OK(batchOperationResult{SuccessCount: success, FailCount: fail, Failures: failures}))
}

func (h *Handler) cleanupTunnelRuntime(tunnelID int64) {
	tunnel, err := h.getTunnelRecord(tunnelID)
	if err != nil || tunnel.Type != 2 {
		return
	}
	chainRows, err := h.listChainNodesForTunnel(tunnelID)
	if err != nil {
		return
	}

	chainName := fmt.Sprintf("chains_%d", tunnelID)
	serviceNames := tunnelRuntimeServiceNames(tunnelID)

	for _, row := range chainRows {
		if row.ChainType == 1 {
			_, _ = h.sendNodeCommand(row.NodeID, "DeleteChains", map[string]interface{}{"chain": chainName}, false, true)
		} else if row.ChainType == 2 {
			_, _ = h.sendNodeCommand(row.NodeID, "DeleteChains", map[string]interface{}{"chain": chainName}, false, true)
			_, _ = h.sendNodeCommand(row.NodeID, "DeleteService", map[string]interface{}{"services": serviceNames}, false, true)
		} else if row.ChainType == 3 {
			_, _ = h.sendNodeCommand(row.NodeID, "DeleteService", map[string]interface{}{"services": serviceNames}, false, true)
		}
	}
}

func tunnelRuntimeServiceNames(tunnelID int64) []string {
	return []string{
		fmt.Sprintf("tunnel_%d", tunnelID),
		fmt.Sprintf("%d_tls", tunnelID),
		fmt.Sprintf("%d_kcp", tunnelID),
		fmt.Sprintf("%d_wss", tunnelID),
		fmt.Sprintf("%d_mtls", tunnelID),
		fmt.Sprintf("%d_mwss", tunnelID),
		fmt.Sprintf("%d_tcp", tunnelID),
		fmt.Sprintf("%d_mtcp", tunnelID),
	}
}

func tunnelRuntimeNeedsChain(row chainNodeRecord) bool {
	return row.ChainType == 1 || row.ChainType == 2
}

func tunnelRuntimeNeedsService(row chainNodeRecord) bool {
	return row.ChainType == 2 || row.ChainType == 3
}

func removedTunnelRuntimeNodeIDs(oldRows, newRows []chainNodeRecord, needsRuntime func(chainNodeRecord) bool) []int64 {
	if len(oldRows) == 0 || needsRuntime == nil {
		return nil
	}
	newRuntimeNodes := make(map[int64]struct{}, len(newRows))
	for _, row := range newRows {
		if row.NodeID <= 0 || !needsRuntime(row) {
			continue
		}
		newRuntimeNodes[row.NodeID] = struct{}{}
	}
	seen := make(map[int64]struct{}, len(oldRows))
	removed := make([]int64, 0)
	for _, row := range oldRows {
		if row.NodeID <= 0 || !needsRuntime(row) {
			continue
		}
		if _, ok := seen[row.NodeID]; ok {
			continue
		}
		seen[row.NodeID] = struct{}{}
		if _, stillNeeded := newRuntimeNodes[row.NodeID]; stillNeeded {
			continue
		}
		removed = append(removed, row.NodeID)
	}
	return removed
}

func (h *Handler) cleanupObsoleteTunnelRuntime(tunnelID int64, oldRows, newRows []chainNodeRecord) {
	if h == nil || tunnelID <= 0 || len(oldRows) == 0 {
		return
	}
	chainName := fmt.Sprintf("chains_%d", tunnelID)
	for _, nodeID := range removedTunnelRuntimeNodeIDs(oldRows, newRows, tunnelRuntimeNeedsChain) {
		_, _ = h.sendNodeCommand(nodeID, "DeleteChains", map[string]interface{}{"chain": chainName}, false, true)
	}
	serviceNames := tunnelRuntimeServiceNames(tunnelID)
	for _, nodeID := range removedTunnelRuntimeNodeIDs(oldRows, newRows, tunnelRuntimeNeedsService) {
		_, _ = h.sendNodeCommand(nodeID, "DeleteService", map[string]interface{}{"services": serviceNames}, false, true)
	}
}
