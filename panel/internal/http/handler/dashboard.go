package handler

import (
	"net/http"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
)

type dashboardKernel struct {
	ID         int64  `json:"id"`
	NodeName   string `json:"nodeName"`
	KernelType string `json:"kernelType"`
	Status     string `json:"status"`
	Synced     bool   `json:"synced"`
}

type dashboardInbound struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	NodeName      string `json:"nodeName"`
	KernelStatus  string `json:"kernelStatus"`
	Enabled       bool   `json:"enabled"`
	External      bool   `json:"external"`
	ProbeDown     bool   `json:"probeDown"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
}

type dashboardSubscription struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	UserName      string `json:"userName"`
	Kind          string `json:"kind"`
	Enabled       bool   `json:"enabled"`
	Active        bool   `json:"active"`
	OverQuota     bool   `json:"overQuota"`
	TrafficLimit  int64  `json:"trafficLimit"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
	ExpireTime    int64  `json:"expireTime"`
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	nodes, err := h.repo.ListNodes()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取服务器"))
		return
	}
	kernels, err := h.repo.ListNodeKernels(0)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取内核"))
		return
	}
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取节点"))
		return
	}
	relays, err := h.repo.ListInboundRelays(0)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取中转"))
		return
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取订阅"))
		return
	}
	names, err := h.repo.UserNames()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取用户名"))
		return
	}

	h.syncRemoteNodeStatuses(nodes)
	servers := make([]map[string]interface{}, 0, len(nodes))
	byID := make(map[int64]*model.Node, len(nodes))
	for _, n := range nodes {
		id := n["id"].(int64)
		byID[id] = &model.Node{Name: n["name"].(string), Status: n["status"].(int)}
		servers = append(servers, map[string]interface{}{
			"id": id, "name": n["name"], "status": n["status"], "serverIp": n["serverIp"],
			"serverIpV4": n["serverIpV4"], "expiryTime": n["expiryTime"], "expiryReminderDismissed": n["expiryReminderDismissed"],
		})
	}
	kernelStatus := make(map[int64]string, len(kernels))
	kernelViews := make([]dashboardKernel, 0, len(kernels))
	for _, k := range kernels {
		node := byID[k.NodeID]
		kernelStatus[k.ID] = kernelStatusOnNode(k.Status, node)
		view := dashboardKernel{ID: k.ID, KernelType: k.KernelType, Status: kernelStatus[k.ID], Synced: k.ConfigHash != "" && k.ConfigHash == k.AppliedHash}
		if node != nil {
			view.NodeName = node.Name
		}
		kernelViews = append(kernelViews, view)
	}
	inbounds := make([]dashboardInbound, 0, len(rows))
	for _, row := range rows {
		probe := h.inboundProbeView(&row)
		item := dashboardInbound{
			ID: row.ID, Name: row.Name, Enabled: row.Enabled == 1, External: isExternalInbound(&row),
			KernelStatus: kernelStatus[row.KernelID], ProbeDown: probe != nil && !probe.Skipped && !probe.OK,
			UploadBytes: row.UploadBytes, DownloadBytes: row.DownloadBytes,
		}
		if node := byID[row.NodeID]; node != nil {
			item.NodeName = node.Name
		}
		inbounds = append(inbounds, item)
	}
	activeRelays := 0
	for _, rel := range relays {
		if rel.ForwardExists && rel.ForwardStatus == 1 {
			activeRelays++
		}
	}
	now := time.Now()
	subscriptions := make([]dashboardSubscription, 0, len(subs))
	for _, s := range subs {
		subscriptions = append(subscriptions, dashboardSubscription{
			ID: s.ID, Name: s.Name, UserName: names[s.UserID], Kind: s.Kind, Enabled: s.Enabled == 1,
			Active: subActive(&s, now), OverQuota: subOverQuota(&s), TrafficLimit: s.TrafficLimit,
			UploadBytes: s.UploadBytes, DownloadBytes: s.DownloadBytes, ExpireTime: s.ExpireTime,
		})
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"nodes": servers, "kernels": kernelViews, "inbounds": inbounds, "subscriptions": subscriptions,
		"relays": len(relays), "activeRelays": activeRelays,
	}))
}
