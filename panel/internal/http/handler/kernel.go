package handler

import (
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

const (
	kernelApplyTimeout = 5 * time.Minute
	// A small server may take 15 s to find out that a kernel does not start,
	// and as long again to bring the old one back.
	kernelCommandTimeout = 45 * time.Second

	kernelStatusPending = "pending"
	kernelStatusRunning = "running"
	kernelStatusStopped = "stopped"
	kernelStatusError   = "error"
	// kernelStatusOffline is shown, never stored: the node is offline, so
	// the last known state may be stale (e.g. the server was reinstalled).
	kernelStatusOffline = "offline"
)

// kernelStatusOnNode is the status to show for a kernel: what the agent
// last reported, unless the node is offline and the report is out of date.
func kernelStatusOnNode(status string, node *model.Node) string {
	// Imported nodes have no kernel (and no status) to override.
	if status == "" || status == kernelStatusPending {
		return status
	}
	if node == nil || node.Status != 1 {
		return kernelStatusOffline
	}
	return status
}

var kernelStatusInterval = 60 * time.Second

var errSubscriptionRead = errors.New("未能读取订阅或节点组，未下发配置")

type kernelView struct {
	ID               int64  `json:"id"`
	NodeID           int64  `json:"nodeId"`
	NodeName         string `json:"nodeName"`
	NodeOnline       bool   `json:"nodeOnline"`
	KernelType       string `json:"kernelType"`
	Version          string `json:"version"`
	InstalledVersion string `json:"installedVersion"`
	Status           string `json:"status"`
	LastError        string `json:"lastError"`
	Synced           bool   `json:"synced"`
	Enabled          bool   `json:"enabled"`
	InboundCount     int    `json:"inboundCount"`
	UpdatedTime      int64  `json:"updatedTime"`
}

// ---- conversion ----

// ---- kernel endpoints ----

func (h *Handler) kernelCapabilities(w http.ResponseWriter, r *http.Request) {
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"kernels":   kernel.Catalog(),
		"ssMethods": kernel.SSMethods(),
		"defaults": map[string]interface{}{
			"realitySni":  kernel.DefaultRealitySNI,
			"fingerprint": kernel.DefaultFingerprint,
			"ssMethod":    kernel.DefaultSSMethod,
			"flow":        kernel.FlowVision,
		},
		"splitCategories": kernel.SplitCategories,
	}))
}

func (h *Handler) kernelList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		NodeID int64 `json:"nodeId"`
	}
	_ = decodeJSON(r.Body, &req)

	views, err := h.kernelViews(req.NodeID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(views))
}

func (h *Handler) kernelViews(nodeID int64) ([]kernelView, error) {
	kernels, err := h.repo.ListNodeKernels(nodeID)
	if err != nil {
		return nil, err
	}
	inbounds, err := h.repo.ListNodeInbounds()
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int)
	for _, in := range inbounds {
		counts[in.KernelID]++
	}
	nodes := make(map[int64]*model.Node)
	views := make([]kernelView, 0, len(kernels))
	for _, k := range kernels {
		node, ok := nodes[k.NodeID]
		if !ok {
			node, _ = h.repo.GetNodeByID(k.NodeID)
			nodes[k.NodeID] = node
		}
		v := kernelView{
			ID:               k.ID,
			NodeID:           k.NodeID,
			KernelType:       k.KernelType,
			Version:          k.Version,
			InstalledVersion: k.InstalledVersion,
			Status:           kernelStatusOnNode(k.Status, node),
			LastError:        k.LastError,
			Synced:           k.ConfigHash != "" && k.ConfigHash == k.AppliedHash,
			Enabled:          k.Enabled == 1,
			InboundCount:     counts[k.ID],
			UpdatedTime:      k.UpdatedTime,
		}
		if node != nil {
			v.NodeName = node.Name
			v.NodeOnline = node.Status == 1
		}
		views = append(views, v)
	}
	return views, nil
}

func (h *Handler) kernelNodeEligible(nodeID int64) (*model.Node, error) {
	node, err := h.repo.GetNodeByID(nodeID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, errors.New("服务器不存在")
	}
	if node.IsRemote == 1 {
		return nil, errors.New("远程服务器不支持部署内核")
	}
	if isNftablesForwardMode(node.ForwardMode) {
		return nil, errors.New("nftables 模式服务器不支持部署内核")
	}
	return node, nil
}

func (h *Handler) kernelInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		NodeID     int64  `json:"nodeId"`
		KernelType string `json:"kernelType"`
		Version    string `json:"version"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if _, err := h.kernelNodeEligible(req.NodeID); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	info, ok := kernel.Lookup(req.KernelType)
	if !ok || !info.Implemented || info.Relay {
		response.WriteJSON(w, response.ErrDefault("暂不支持该内核"))
		return
	}
	version := normalizeKernelVersion(req.Version)
	if version == "" {
		response.WriteJSON(w, response.ErrDefault("版本号格式错误"))
		return
	}
	// Kernels with a closed version list (Snell) store the concrete version
	// so the binary directory and protocol checks agree with what is pinned.
	resolved, err := kernel.ResolveVersion(info, version)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if len(info.Versions) > 0 {
		version = resolved
	}
	if version == "latest" {
		if version, err = h.latestFor(r.Context(), req.NodeID, info); err != nil {
			response.WriteJSON(w, response.ErrDefault("查不到最新版本，可以改选具体的版本号："+err.Error()))
			return
		}
	}

	finish := h.beginRouteEdit()
	defer finish()
	now := time.Now().UnixMilli()
	k, err := h.repo.GetNodeKernelByType(req.NodeID, info.Type)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	var before *model.NodeKernel
	if k != nil && k.InstalledVersion != "" {
		copied := *k
		before = &copied
	}
	if before != nil && before.Version != version && !h.wsServer.IsNodeOnline(req.NodeID) {
		// If it could not be installed later, no other change would arrive.
		response.WriteJSON(w, response.ErrDefault("服务器不在线，等它重新连上后再更换版本"))
		return
	}
	if k != nil && k.Version != version {
		candidate := *k
		candidate.Version = version
		candidate.InstalledVersion = ""
		rows, err := h.repo.ListNodeInboundsByKernel(k.ID)
		if err != nil {
			routeError(w, err)
			return
		}
		for _, row := range rows {
			if err := h.checkRouteRow(row, &candidate); err != nil {
				routeError(w, err)
				return
			}
		}
	}
	if k != nil && (info.Type == kernel.TypeSnell || info.Type == kernel.TypeSingbox) {
		if err := h.checkKernelVersionFits(k.ID, info.Type, version); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	if k == nil {
		k = &model.NodeKernel{
			NodeID:      req.NodeID,
			KernelType:  info.Type,
			Version:     version,
			Status:      kernelStatusPending,
			Enabled:     1,
			CreatedTime: now,
			UpdatedTime: now,
		}
		if err := h.repo.CreateNodeKernel(k); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	}
	if k.Version != version || k.Enabled != 1 {
		fields := map[string]interface{}{"version": version, "enabled": 1, "updated_time": now}
		if k.Version != version {
			fields["installed_version"] = ""
		}
		if err := h.repo.UpdateNodeKernelFields(k.ID, fields); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	}

	finish()
	if err := h.applyKernel(k.ID, true); err != nil {
		if before != nil && before.Version != version && h.keepKernelVersion(before, err) {
			response.WriteJSON(w, response.ErrDefault("没有更换版本，服务器仍使用原来的版本："+err.Error()))
			return
		}
		response.WriteJSON(w, response.ErrDefault("内核已登记，但下发失败: "+err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

// keepKernelVersion goes back to the version a server runs, when err is its
// answer that it cannot use the new one: it would try that again with every
// later change of its nodes, and fail each time.
func (h *Handler) keepKernelVersion(before *model.NodeKernel, err error) bool {
	var failed *failedThere
	if !errors.As(err, &failed) {
		return false
	}
	finish := h.beginRouteEdit()
	err = h.repo.UpdateNodeKernelFields(before.ID, map[string]interface{}{
		"version": before.Version, "installed_version": before.InstalledVersion, "enabled": before.Enabled, "updated_time": time.Now().UnixMilli(),
	})
	finish()
	if err != nil {
		log.Printf("kernel version not taken back kernel_id=%d err=%v", before.ID, err)
		return false
	}
	if err := h.applyKernel(before.ID, false); err != nil {
		log.Printf("kernel apply after a failed version change failed kernel_id=%d err=%v", before.ID, err)
	}
	return true
}

func (h *Handler) kernelControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
		Force  bool   `json:"force"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	k, err := h.repo.GetNodeKernel(req.ID)
	if err != nil || k == nil {
		response.WriteJSON(w, response.ErrDefault("内核不存在"))
		return
	}
	now := time.Now().UnixMilli()

	switch req.Action {
	case "start", "stop":
		finish := h.beginRouteEdit()
		defer finish()
		if req.Action == "stop" && k.Enabled == 1 {
			if err := h.checkKernelStop(k.ID); err != nil {
				routeError(w, err)
				return
			}
		}
		enabled := boolToInt(req.Action == "start")
		if err := h.repo.UpdateNodeKernelFields(k.ID, map[string]interface{}{"enabled": enabled, "updated_time": now}); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		finish()
		if err := h.applyKernel(k.ID, false); err != nil {
			var failed *failedThere
			if !errors.As(err, &failed) {
				// It is stored, and the server gets it when it is back.
				response.WriteJSON(w, response.R{Code: 0, Msg: "已保存，但下发到服务器失败: " + err.Error(), TS: now})
				return
			}
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	case "restart":
		unlock := lockKernelApply(k.ID)
		_, err := h.sendNodeCommandWithTimeout(k.NodeID, "KernelControl", map[string]interface{}{
			"type": k.KernelType, "action": "restart",
		}, kernelCommandTimeout, false, false)
		unlock()
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		h.refreshNodeKernelStatus(k.NodeID)
	case "remove":
		unlock := sync.OnceFunc(lockKernelApply(k.ID))
		defer unlock()
		finish := h.beginRouteEdit()
		defer finish()
		rows, readErr := h.repo.ListNodeInboundsByKernel(k.ID)
		if readErr != nil {
			routeError(w, readErr)
			return
		}
		if err := h.checkRemoval(rows); err != nil {
			routeError(w, err)
			return
		}
		_, err := h.sendNodeCommandWithTimeout(k.NodeID, "KernelControl", map[string]interface{}{
			"type": k.KernelType, "action": "remove",
		}, kernelCommandTimeout, false, true)
		if err != nil && !req.Force {
			response.WriteJSON(w, response.ErrDefault("服务器卸载失败: "+err.Error()+"（可强制删除面板记录）"))
			return
		}
		for _, row := range rows {
			h.removeInboundRelays(row.ID)
		}
		err = h.repo.DeleteNodeKernel(k.ID)
		finish()
		unlock()
		if err == nil {
			h.syncPolicyWhitelists()
		}
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	default:
		response.WriteJSON(w, response.ErrDefault("未知操作"))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) kernelLogs(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	k, err := h.repo.GetNodeKernel(id)
	if err != nil || k == nil {
		response.WriteJSON(w, response.ErrDefault("内核不存在"))
		return
	}
	res, err := h.sendNodeCommandWithTimeout(k.NodeID, "KernelStatus", map[string]interface{}{
		"logs": k.KernelType,
	}, kernelCommandTimeout, false, false)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	var status agentKernelStatus
	if err := remarshal(res.Data, &status); err != nil {
		response.WriteJSON(w, response.ErrDefault("服务器返回数据格式错误"))
		return
	}
	for _, ks := range status.Kernels {
		if ks.Type == k.KernelType {
			response.WriteJSON(w, response.OK(ks))
			return
		}
	}
	response.WriteJSON(w, response.OK(agentKernelState{Type: k.KernelType}))
}

// ---- inbound endpoints ----

// ---- dispatch ----
