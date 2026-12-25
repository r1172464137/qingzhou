package handler

import (
	"net/http"
	"slices"
	"strings"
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
	ProbeError    string `json:"probeError,omitempty"`
	Chained       bool   `json:"chained,omitempty"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
}

// dashboardExit is a node or a policy with an exit that is down.
type dashboardExit struct {
	Kind   string `json:"kind"` // "inbound" or "policy"
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Exit   string `json:"exit"`
	Reason string `json:"reason"`
	// Default: everything goes this way, not just what a rule sends there.
	Default bool `json:"default"`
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
		byID[id] = &model.Node{Name: n["name"].(string), Status: n["status"].(int), ForwardMode: asString(n["forwardMode"])}
		servers = append(servers, map[string]interface{}{
			"id": id, "name": n["name"], "status": n["status"], "serverIp": n["serverIp"],
			"serverIpV4": n["serverIpV4"], "expiryTime": n["expiryTime"], "expiryReminderDismissed": n["expiryReminderDismissed"],
		})
	}
	kernelViews := make([]dashboardKernel, 0, len(kernels))
	for _, k := range kernels {
		node := byID[k.NodeID]
		view := dashboardKernel{ID: k.ID, KernelType: k.KernelType, Status: kernelStatusOnNode(k.Status, node), Synced: k.ConfigHash != "" && k.ConfigHash == k.AppliedHash}
		if node != nil {
			view.NodeName = node.Name
		}
		kernelViews = append(kernelViews, view)
	}
	states := nodeStates(kernels, rows, byID)
	inbounds := make([]dashboardInbound, 0, len(rows))
	for _, row := range rows {
		item := dashboardInbound{
			ID: row.ID, Name: row.Name, Enabled: row.Enabled == 1, External: isExternalInbound(&row),
			KernelStatus: states[row.ID].status, Chained: row.OutboundID != 0,
			UploadBytes: row.UploadBytes, DownloadBytes: row.DownloadBytes,
		}
		if probe := h.inboundProbeView(&row); probe != nil && !probe.Skipped && !probe.OK {
			item.ProbeDown, item.ProbeError = true, probe.Error
		}
		if node := byID[row.NodeID]; node != nil {
			item.NodeName = node.Name
		}
		inbounds = append(inbounds, item)
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("无法读取策略"))
		return
	}
	exits := h.newExitCheck(rows, states)
	brokenExits := []dashboardExit{}
	// One entry for each node or policy, however many of its exits are down.
	report := func(kind, name string, user exitUse, route model.NodeInbound) {
		item := dashboardExit{Kind: kind, ID: user.user, Name: name}
		var names, reasons []string
		for _, p := range exits.problems(user, route) {
			names = append(names, firstNonEmpty(p.Name, "已删除的节点"))
			if !slices.Contains(reasons, p.Reason) {
				reasons = append(reasons, p.Reason)
			}
			item.Default = item.Default || p.Default
		}
		if len(names) > 0 {
			item.Exit, item.Reason = strings.Join(names, "、"), strings.Join(reasons, "；")
			brokenExits = append(brokenExits, item)
		}
	}
	for _, row := range rows {
		if row.Enabled == 1 {
			report("inbound", row.Name, exitUse{user: row.ID}, row)
		}
	}
	for _, p := range policies {
		if len(p.MemberIDs) > 0 {
			report("policy", p.Name, exitUse{policy: true, user: p.ID}, policyRoute(model.NodeInbound{}, p))
		}
	}
	// Broken lines are switched on and still get nothing through; the rest
	// is paused or lost its forward.
	activeRelays, brokenRelays := 0, 0
	check := h.newRelayCheck(func(id int64) bool {
		n := byID[id]
		return n != nil && (n.Status == 1 || isNftablesForwardMode(n.ForwardMode))
	})
	for _, rel := range relays {
		state, _, err := check.line(rel.ID, rel.TunnelID, rel.TunnelType, rel.ForwardExists, rel.ForwardStatus)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault("无法读取中转"))
			return
		}
		switch state {
		case relayOK, relayPartly:
			activeRelays++
		case relayOffline, relayUnreachable:
			brokenRelays++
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
		"relays": len(relays), "activeRelays": activeRelays, "brokenRelays": brokenRelays, "brokenExits": brokenExits,
	}))
}
