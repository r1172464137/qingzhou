package handler

import (
	"errors"
	runtimenft "go-backend/internal/runtime/nftables"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"log"
	"time"
)

// Shorter ways to the parts of the panel that the tests look at one by one.

func (h *Handler) processFlowItem(nodeID int64, item flowItem) {
	if h == nil || h.repo == nil || nodeID <= 0 {
		return
	}
	metas, err := h.repo.GetFlowUploadForwardMetas(collectFlowUploadForwardIDs([]flowItem{item}))
	if err != nil {
		log.Printf("flow metadata read failed node_id=%d err=%v", nodeID, err)
		return
	}
	if err := validateFlowUploadItems([]flowItem{item}); err != nil {
		log.Printf("flow upload rejected node_id=%d err=%v", nodeID, err)
		return
	}
	h.applyFlowUploadBatch(nodeID, h.buildNodeFlowUploadBatch(nodeID, []flowItem{item}, metas), time.Now())
}

func (h *Handler) cleanOrphanedServices(nodeID int64, services []namedConfigItem) {
	if h == nil || h.repo == nil || nodeID <= 0 {
		return
	}
	protection, err := h.loadForwardServiceProtection(nodeID)
	if err != nil {
		// A failed ownership lookup must never authorize deletion.
		return
	}
	h.cleanOrphanedServicesWithProtection(nodeID, services, protection)
}

func (h *Handler) applyFlowUploadBatch(nodeID int64, batch flowUploadBatch, now time.Time) error {
	if h == nil || h.repo == nil {
		return errors.New("repository unavailable")
	}
	err := h.repo.Transaction(func(tx *repo.Repository) error {
		return (&Handler{repo: tx}).commitFlowUploadBatch(nodeID, &batch, now)
	})
	if err != nil {
		return err
	}
	h.enforceFlowUploadBatch(nodeID, batch)
	return nil
}

// validateChain checks the outbound targets (chained outbound and 分流
// targets) of an inbound about to be saved.
func (h *Handler) validateChain(row model.NodeInbound, kernelType string) error {
	return h.validateChainFor(row, kernelType, "")
}

// accountForwardCounterSamples turns per-forward byte counters (nftables
// rules, realm ports) into forward traffic, quota usage and flow policies.
// hashes identify each forward's counter generation: a change restarts it.
func (h *Handler) accountForwardCounterSamples(nodeID int64, samples []runtimenft.CounterSample, hashes map[int64]string, now time.Time) {
	seq, err := h.repo.NextCounterSnapshot(nodeID, "forward")
	if err != nil {
		log.Printf("counter sequence failed: %v", err)
		return
	}
	h.accountForwardCounterSamplesOrdered(nodeID, samples, hashes, now, "forward", seq, "")
}

// applyRealmCounters credits realm forwards with the traffic the agent
// counted on their ports, the same way nftables forwards are accounted.
func (h *Handler) applyRealmCounters(nodeID int64, epoch string, counters []agentKernelCounter, now time.Time) {
	sequence, err := h.repo.NextCounterSnapshot(nodeID, "kernel")
	if err != nil {
		return
	}
	var batch flowUploadBatch
	applied, err := h.repo.ApplyCounterSnapshot(nodeID, "kernel", sequence, epoch, func(tx *repo.Repository) error {
		var err error
		batch, err = (&Handler{repo: tx}).applyRealmCountersTx(nodeID, epoch, counters, now)
		return err
	})
	if err != nil {
		log.Printf("realm accounting failed: %v", err)
		return
	}
	if applied {
		h.enforceFlowUploadBatch(nodeID, batch)
	}
}

func (h *Handler) consumeNodePendingUpgradeRedeploy(nodeID int64) bool {
	if h == nil || nodeID <= 0 {
		return false
	}
	h.upgradeMu.Lock()
	_, ok := h.pendingUpgradeRedeploy[nodeID]
	if ok {
		delete(h.pendingUpgradeRedeploy, nodeID)
	}
	h.upgradeMu.Unlock()
	return ok
}

func (h *Handler) redeployNodeRuntimeAfterUpgrade(nodeID int64) bool {
	sharedOK := h.reconcileSharedNodeRuntime(nodeID)
	local := h.redeployLocalNodeRuntime(nodeID)
	return sharedOK && local.none()
}
