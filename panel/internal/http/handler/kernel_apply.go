package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// Sending configurations to the servers, and following what runs there.

// kernelApplyLocks serializes renders and dispatches per kernel so two edits
// in quick succession cannot reach the agent out of order.
var kernelApplyLocks sync.Map

func lockKernelApply(kernelID int64) func() {
	v, _ := kernelApplyLocks.LoadOrStore(kernelID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// buildKernelApplyPayload renders the kernel's enabled inbounds into the
// KernelApply command body.
func (h *Handler) buildKernelApplyPayload(k *model.NodeKernel) (map[string]interface{}, string, error) {
	return h.buildKernelApplyPayloadWith(k, nil)
}

// buildKernelApplyPayloadWith takes realm forwards to force on or off
// (realm.go).
func (h *Handler) buildKernelApplyPayloadWith(k *model.NodeKernel, realmOverride map[int64]bool) (map[string]interface{}, string, error) {
	info, ok := kernel.Lookup(k.KernelType)
	if !ok || !info.Implemented {
		return nil, "", fmt.Errorf("暂不支持内核 %s", k.KernelType)
	}
	if info.Relay {
		return h.buildRealmApplyPayload(k, info, realmOverride)
	}
	rows, err := h.repo.ListNodeInboundsByKernel(k.ID)
	if err != nil {
		return nil, "", err
	}
	inbounds := make([]kernel.Inbound, 0, len(rows))
	ports := make([]map[string]interface{}, 0, len(rows))
	users, relays, err := h.activeUsersByInbound(time.Now())
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", errSubscriptionRead, err)
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return nil, "", err
	}
	byMember := make(map[int64]model.RoutePolicy)
	for _, policy := range policies {
		for _, id := range policy.MemberIDs {
			byMember[id] = policy
		}
	}
	for _, row := range rows {
		if row.Enabled != 1 {
			continue
		}
		if err := validateOutboundIPVersion(k.KernelType, effectiveKernelVersion(k), row.OutboundIPStrategy); err != nil {
			return nil, "", err
		}
		in, err := inboundFromModel(row)
		if err != nil {
			return nil, "", err
		}
		if in.SupportsUsers() {
			in.Users = users[in.ID]
		}
		in.KeepTarget = relays[in.ID]
		if in.Via, err = h.inboundVia(row); err != nil {
			return nil, "", err
		}
		if in.Split, err = h.inboundSplit(row); err != nil {
			return nil, "", err
		}
		scoped, err := h.memberRules(row, in.Users, byMember)
		if err != nil {
			return nil, "", err
		}
		in.Split = append(scoped, in.Split...)
		inbounds = append(inbounds, in)
		port := map[string]interface{}{"inboundId": in.ID, "port": in.Port, "network": in.NetworkOn(k.KernelType)}
		if lo, hi := in.HopRange(); lo > 0 {
			port["hopFrom"], port["hopTo"] = lo, hi
		}
		if row.RelayWhitelist == 1 {
			port["allow"] = h.inboundAllowList(row)
		}
		ports = append(ports, port)
	}
	proxy := ""
	if enabled, proxyURL := h.getGithubProxyConfig(); enabled {
		proxy = proxyURL
	}
	node, _ := h.repo.GetNodeByID(k.NodeID)
	opts := kernelCaps(effectiveKernelVersion(k))
	opts.RuleSetMirror = proxy
	opts.NoUserMarks = node != nil && nftCannotMark(node.NftError)
	rendered, err := kernel.RenderWith(k.KernelType, inbounds, opts)
	if err != nil {
		return nil, "", err
	}
	download, err := kernel.ResolveDownload(info, k.Version, proxy)
	if err != nil {
		return nil, "", err
	}
	payload := map[string]interface{}{
		"type":     k.KernelType,
		"version":  k.Version,
		"download": download,
		"files":    rendered.Files,
		"args":     rendered.Args,
		"hash":     rendered.Hash,
		"enabled":  k.Enabled == 1 && !rendered.Idle,
		"ports":    ports,
	}
	if len(rendered.UserMarks) > 0 {
		payload["userMarks"] = rendered.UserMarks
	}
	if k.KernelType == kernel.TypeXray {
		// The agent keeps the 分流 data files next to Xray up to date.
		payload["geoData"] = kernel.XrayGeoData(proxy)
	}
	if len(rendered.Processes) > 0 {
		payload["processes"] = rendered.Processes
	}
	if len(rendered.Extras) > 0 {
		extras := make([]map[string]interface{}, 0, len(rendered.Extras))
		for _, name := range rendered.Extras {
			if name != kernel.ShadowTLSExtra {
				return nil, "", fmt.Errorf("未知的附加程序 %s", name)
			}
			d, err := kernel.ExtraDownload(kernel.ShadowTLSDownload(), kernel.ShadowTLSVersion, proxy)
			if err != nil {
				return nil, "", err
			}
			extras = append(extras, map[string]interface{}{"name": name, "version": kernel.ShadowTLSVersion, "download": d})
		}
		payload["extras"] = extras
	}
	return payload, rendered.Hash, nil
}

type kernelApplyOptions struct {
	install       bool
	realmOverride map[int64]bool
	retryRoute    bool
	alone         bool // no one waits for the answer
	quiet         bool // a refusal is dealt with, it needs no alert
}

// applyKernel pushes the current configuration of a kernel to its node. An
// offline node is not an error for persistence: the kernel stays pending and
// is reconciled when the agent reconnects.
func (h *Handler) applyKernel(kernelID int64, install bool) error {
	return h.applyKernelWith(kernelID, kernelApplyOptions{install: install})
}

func (h *Handler) applyKernelWith(kernelID int64, opts kernelApplyOptions) error {
	unlock := lockKernelApply(kernelID)
	defer unlock()

	k, err := h.repo.GetNodeKernel(kernelID)
	if err != nil {
		return err
	}
	if k == nil {
		return errors.New("内核不存在")
	}
	if k.CheckPending == 1 && k.Enabled == 1 {
		if err := h.checkRestoredClassifications(k); err != nil {
			_ = h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{"status": kernelStatusPending, "last_error": err.Error()})
			return err
		}
		if err := h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{"check_pending": 0}); err != nil {
			return err
		}
	}
	payload, hash, err := h.buildKernelApplyPayloadWith(k, opts.realmOverride)
	now := time.Now().UnixMilli()
	if err != nil {
		// The desired hash is unknown. A poll reporting the old hash must not
		// acknowledge this edit; it tries again, until there is something to send.
		reason := err.Error()
		if errors.Is(err, errSubscriptionRead) {
			reason = errSubscriptionRead.Error()
		}
		_ = h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{
			"config_hash": "", "status": kernelStatusPending, "last_error": reason, "updated_time": now,
		})
		return err
	}
	if opts.retryRoute && k.Status == kernelStatusError && k.ConfigHash == hash && strings.Contains(k.LastError, refusedRestored) {
		return refusedBy(errors.New(k.LastError)) // trying it once more would cut off everybody again
	}
	_ = h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{"config_hash": hash, "updated_time": now})

	timeout := kernelCommandTimeout
	if opts.install || k.InstalledVersion == "" || k.Version != "latest" && !strings.Contains(k.InstalledVersion, k.Version) {
		timeout = kernelApplyTimeout
	}
	res, err := h.sendNodeCommandWithTimeout(k.NodeID, "KernelApply", payload, timeout, false, false)
	now = time.Now().UnixMilli()
	if err != nil {
		if res.Message != "" {
			err = errors.New(h.nameNode(k.ID, err.Error()))
		}
		status := kernelStatusError
		if opts.retryRoute || strings.Contains(err.Error(), "不在线") {
			status = kernelStatusPending
		}
		if refused := refusedBy(err); refused != nil {
			if strings.Contains(err.Error(), refusedRestored) {
				// Trying took two restarts, which cut off everybody. That
				// must not happen again until something is changed.
				status = kernelStatusError
			}
			h.reportNotTaken(k, opts, refused.reason)
			err = refused
		} else if strings.Contains(err.Error(), kernelDown) {
			h.reportKernel(k, kernelStatusError, err.Error())
		} else if res.Message != "" {
			// Such as a version that cannot be downloaded there.
			h.reportNotTaken(k, opts, err.Error())
		}
		_ = h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{
			"status": status, "last_error": err.Error(), "updated_time": now,
		})
		if res.Message != "" {
			return &failedThere{err}
		}
		return err
	}

	var state agentKernelState
	_ = remarshal(res.Data, &state)
	fields := map[string]interface{}{
		"applied_hash": hash,
		"status":       kernelStateStatus(state, k.Enabled == 1),
		"last_error":   state.Error,
		"updated_time": now,
	}
	if state.Version != "" {
		fields["installed_version"] = truncate(state.Version, 100)
	}
	h.reportKernel(k, kernelStateStatus(state, k.Enabled == 1), state.Error)
	return h.repo.UpdateNodeKernelFields(k.ID, fields)
}

// reportNotTaken tells the owner that a change which nobody waits for did not
// get to a server, once for each reason.
func (h *Handler) reportNotTaken(k *model.NodeKernel, opts kernelApplyOptions, reason string) {
	if !opts.retryRoute && !opts.alone || opts.quiet || strings.Contains(k.LastError, reason) {
		return
	}
	h.notifyForNode(k.NodeID, notifyEventKernelError, "服务器没有接受配置", fmt.Sprintf(
		"服务器：%s\n内核：%s\n原因：%s\n服务器仍在用原来的配置，成员和节点的变更要等解决后才会生效。",
		h.nodeLabel(k.NodeID), k.KernelType, truncate(reason, 300)))
}

// reportKernel tells the owner once that a server's nodes are down. Changes that
// wait are tried again and again meanwhile, and look like a new error each time.
func (h *Handler) reportKernel(k *model.NodeKernel, status, reason string) {
	n := h.notifier
	if n == nil {
		return
	}
	n.mu.Lock()
	told := n.kernelsDown[k.ID]
	if status == kernelStatusError {
		n.kernelsDown[k.ID] = true
	} else {
		delete(n.kernelsDown, k.ID)
	}
	n.mu.Unlock()
	if told || status != kernelStatusError {
		return
	}
	msg := fmt.Sprintf("服务器：%s\n内核：%s", h.nodeLabel(k.NodeID), k.KernelType)
	if reason != "" {
		msg += "\n错误：" + truncate(reason, 300)
	}
	if !h.notifyForNode(k.NodeID, notifyEventKernelError, "内核运行出错", msg) {
		// Switched off: it is reported once that changes.
		n.mu.Lock()
		delete(n.kernelsDown, k.ID)
		n.mu.Unlock()
	}
}

type agentKernelState struct {
	Type       string   `json:"type"`
	Running    bool     `json:"running"`
	Enabled    bool     `json:"enabled"`
	Pid        int      `json:"pid"`
	Version    string   `json:"version"`
	ConfigHash string   `json:"configHash"`
	Error      string   `json:"error"`
	Restarts   int      `json:"restarts"`
	StartedAt  int64    `json:"startedAt"`
	Logs       []string `json:"logs,omitempty"`
}

type agentKernelCounter struct {
	InboundID int64  `json:"inboundId"`
	Proto     string `json:"proto"`
	Dir       string `json:"dir"`
	Bytes     int64  `json:"bytes"`
}

type agentUserCounter struct {
	ID    int64  `json:"id"`
	Dir   string `json:"dir"`
	Bytes int64  `json:"bytes"`
}

type agentKernelStatus struct {
	Kernels      []agentKernelState   `json:"kernels"`
	Counters     []agentKernelCounter `json:"counters"`
	Users        []agentUserCounter   `json:"users"`
	Epoch        string               `json:"epoch"`
	NftAvailable bool                 `json:"nftAvailable"`
	NftError     string               `json:"nftError"`
}

func kernelStateStatus(state agentKernelState, enabled bool) string {
	switch {
	case state.Running:
		return kernelStatusRunning
	case !enabled:
		return kernelStatusStopped
	case state.Error != "":
		return kernelStatusError
	default:
		return kernelStatusStopped
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// reconcileNodeKernels re-applies every kernel of a node, e.g. after the agent
// reconnects. The agent skips work when the config hash is unchanged.
func (h *Handler) reconcileNodeKernels(nodeID int64) {
	kernels, err := h.repo.ListNodeKernels(nodeID)
	if err != nil {
		return
	}
	for _, k := range kernels {
		// A reconnecting agent may have to download the kernel again (the
		// server was reinstalled), so allow an install's time.
		if err := h.applyKernelWith(k.ID, kernelApplyOptions{install: true, alone: true}); err != nil {
			log.Printf("kernel reconcile failed node_id=%d kernel=%s err=%v", nodeID, k.KernelType, err)
			continue
		}
		// What was changed while the server was away has only now arrived.
		h.followLater(k.ID)
	}
	// Also runs when the panel has no kernel left on the node, so kernels
	// deleted while it was offline get removed.
	h.pollNodeKernels(nodeID, true)
}

// refreshNodeKernelStatus polls one node for kernel state and traffic.
func (h *Handler) refreshNodeKernelStatus(nodeID int64) {
	h.pollNodeKernels(nodeID, false)
}

func (h *Handler) pollNodeKernels(nodeID int64, evenIfNone bool) {
	kernels, err := h.repo.ListNodeKernels(nodeID)
	if err != nil || (len(kernels) == 0 && !evenIfNone) {
		return
	}
	sequence, err := h.repo.NextCounterSnapshot(nodeID, "kernel")
	if err != nil {
		log.Printf("counter sequence failed: %v", err)
		return
	}

	res, err := h.sendNodeCommandWithTimeout(nodeID, "KernelStatus", map[string]interface{}{}, kernelCommandTimeout, false, false)
	if err != nil {
		return // offline, or an agent without kernel support
	}
	var status agentKernelStatus
	if err := remarshal(res.Data, &status); err != nil {
		log.Printf("kernel status decode failed node_id=%d err=%v", nodeID, err)
		return
	}
	nftErr := strings.TrimSpace(status.NftError)
	if status.NftAvailable {
		nftErr = ""
	}
	nftChanged, err := h.repo.SetNodeNftError(nodeID, truncate(nftErr, 500))
	if err != nil {
		log.Printf("nft status save failed node_id=%d err=%v", nodeID, err)
	}
	// Whether users get marked outbounds depends on the node's nftables
	// permission (nftCannotMark). Re-render when that may have changed the
	// config, including the first poll after a panel upgrade.
	reapplied := map[int64]bool{}
	if nftChanged || nftCannotMark(nftErr) {
		for _, k := range kernels {
			if k.AppliedHash != k.ConfigHash || k.ConfigHash == "" {
				continue // never applied, or a failed apply left for the user
			}
			if _, hash, err := h.buildKernelApplyPayload(&k); err == nil && hash != k.ConfigHash {
				reapplied[k.ID] = true
				go func(id int64) {
					if err := h.applyKernel(id, false); err != nil {
						log.Printf("kernel re-apply after nft change failed kernel_id=%d err=%v", id, err)
					}
				}(k.ID)
			}
		}
	}

	now := time.Now().UnixMilli()
	byType := make(map[string]agentKernelState, len(status.Kernels))
	for _, s := range status.Kernels {
		byType[s.Type] = s
	}
	known := make(map[string]struct{}, len(kernels))
	for _, k := range kernels {
		known[k.KernelType] = struct{}{}
	}
	for t := range byType {
		if _, ok := known[t]; ok {
			continue
		}
		// Deleted from the panel while the node was offline: the agent
		// restored it from its local state, so remove it now.
		if _, err := h.sendNodeCommandWithTimeout(nodeID, "KernelControl", map[string]interface{}{
			"type": t, "action": "remove",
		}, kernelCommandTimeout, false, true); err != nil {
			log.Printf("kernel orphan removal failed node_id=%d kernel=%s err=%v", nodeID, t, err)
		}
	}
	for _, k := range kernels {
		if reapplied[k.ID] {
			continue
		}
		s, ok := byType[k.KernelType]
		if !ok || k.ConfigHash == "" || s.ConfigHash != k.ConfigHash {
			// A failed revocation must also reach a server that never
			// disconnected. Ordinary installation failures wait for the operator.
			retry := k.Status == kernelStatusPending && k.CheckPending == 0
			firstApply := k.ConfigHash == "" && k.AppliedHash == ""
			if firstApply && (!retry || k.LastError != errSubscriptionRead.Error()) {
				continue
			}
			if k.AppliedHash != k.ConfigHash && !retry {
				continue
			}
			go func(id int64) {
				if err := h.applyKernelWith(id, kernelApplyOptions{install: !retry, retryRoute: retry}); err != nil {
					log.Printf("kernel drift re-apply failed kernel_id=%d err=%v", id, err)
					return
				}
				h.followLater(id)
			}(k.ID)
			continue
		}
		newStatus, reason := kernelStateStatus(s, k.Enabled == 1), s.Error
		if reason != "" {
			reason = h.nameNode(k.ID, reason)
		}
		fields := map[string]interface{}{
			"status":       newStatus,
			"last_error":   reason,
			"applied_hash": s.ConfigHash,
			"updated_time": now,
		}
		if s.Version != "" {
			fields["installed_version"] = truncate(s.Version, 100)
		}
		recorded, err := h.repo.RecordKernelStatus(k, fields)
		if err != nil {
			log.Printf("kernel status save failed kernel_id=%d err=%v", k.ID, err)
			continue
		}
		if recorded && k.AppliedHash != k.ConfigHash {
			// It took longer than the panel waited for the answer.
			go h.followLater(k.ID)
		}
		if recorded {
			h.reportKernel(&k, newStatus, reason)
		}
	}

	if !status.NftAvailable {
		return
	}
	if len(status.Counters) == 0 && len(status.Users) == 0 &&
		slices.ContainsFunc(status.Kernels, func(s agentKernelState) bool { return s.ConfigHash == "" }) {
		return // A kernel the server had before is only starting: its counters are still to come.
	}
	samples := make([]repo.InboundCounterSample, 0, len(status.Counters))
	var realmCounters []agentKernelCounter
	for _, c := range status.Counters {
		if _, ok := kernel.RealmForwardID(c.InboundID); ok {
			realmCounters = append(realmCounters, c)
			continue
		}
		samples = append(samples, repo.InboundCounterSample{
			InboundID: c.InboundID,
			Protocol:  c.Proto,
			Direction: c.Dir,
			Epoch:     status.Epoch,
			Bytes:     c.Bytes,
		})
	}
	users, err := h.subscriptionSamples(status.Users, time.UnixMilli(now))
	if err != nil {
		log.Printf("kernel subscription lookup failed node_id=%d err=%v", nodeID, err)
		return
	}
	var batch flowUploadBatch
	applied, err := h.repo.ApplyCounterSnapshot(nodeID, "kernel", sequence, status.Epoch, func(tx *repo.Repository) error {
		if err := tx.StartCounters(nodeID, status.Epoch, users, samples, now); err != nil {
			return err
		}
		if err := tx.ApplySubscriptionCounterSamples(nodeID, status.Epoch, users, now); err != nil {
			return err
		}
		if err := tx.ApplyInboundCounterSamples(nodeID, samples, now); err != nil {
			return err
		}
		var err error
		batch, err = (&Handler{repo: tx}).applyRealmCountersTx(nodeID, status.Epoch, realmCounters, time.UnixMilli(now))
		return err
	})
	if err != nil {
		log.Printf("kernel traffic apply failed node_id=%d err=%v", nodeID, err)
		return
	}
	if applied {
		h.enforceFlowUploadBatch(nodeID, batch)
		if len(status.Users) > 0 {
			h.syncSubscriptions(time.UnixMilli(now))
		}
	}

}

func (h *Handler) runKernelStatusLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(kernelStatusInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		nodeIDs, err := h.repo.ListKernelNodeIDs()
		if err != nil {
			log.Printf("kernel status node lookup failed: %v", err)
			continue
		}
		for _, nodeID := range nodeIDs {
			node, err := h.repo.GetNodeByID(nodeID)
			if err != nil || node == nil || node.Status != 1 {
				continue
			}
			h.refreshNodeKernelStatus(nodeID)
		}
	}
}

// nftCannotMark reports whether a node's nftables error (as the agent
// reported it) means the agent lacks CAP_NET_ADMIN: then it may not set
// socket marks either, and marked outbounds fail every dial with
// "operation not permitted".
func nftCannotMark(nftErr string) bool {
	msg := strings.ToLower(nftErr)
	for _, s := range []string{"权限", "operation not permitted", "permission denied", "you must be root"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
