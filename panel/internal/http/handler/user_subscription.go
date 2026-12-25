package handler

import (
	"net/http"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// A panel user's view of the subscriptions assigned to them: links, traffic
// and expiry, without the admin's settings (sources, processing, remark).

type userSubscriptionView struct {
	trafficCoverage
	MemberSince int64  `json:"memberSince"`
	SyncPending bool   `json:"syncPending"`
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	// Status is "ok", "disabled", "expired" or "over_quota".
	Status        string `json:"status"`
	ExpireTime    int64  `json:"expireTime"`
	NodeCount     int    `json:"nodeCount"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
	TrafficLimit  int64  `json:"trafficLimit"`
	ResetDay      int    `json:"resetDay"`
	// TrafficSince is when the traffic above started counting (unix ms).
	TrafficSince int64 `json:"trafficSince"`
	// NextResetTime is the next monthly traffic reset (unix ms; 0 none).
	NextResetTime int64 `json:"nextResetTime"`
	// Rules: routing rules are on, so some clients import a full config.
	Rules bool `json:"rules"`
	// Templates are the client slots rendered from a template (a
	// Shadowrocket template, like rules, makes it import a full config).
	SharedCredentials bool     `json:"sharedCredentials"`
	Templates         []string `json:"templates"`
}

func subStatus(s *model.Subscription, now time.Time) string {
	switch {
	case s.Enabled != 1:
		return "disabled"
	case s.ExpireTime > 0 && s.ExpireTime <= now.UnixMilli():
		return "expired"
	case subOverQuota(s):
		return "over_quota"
	}
	return "ok"
}

// nextResetAt is the monthly reset after now for reset day d.
func nextResetAt(d int, now time.Time) time.Time {
	thisMonth := time.Date(now.Year(), now.Month(), d, 0, 0, 0, 0, now.Location())
	if thisMonth.After(now) {
		return thisMonth
	}
	return thisMonth.AddDate(0, 1, 0)
}

// handedOver is when the member got a subscription that somebody else may have
// used before; 0 when it was made for this member.
func handedOver(s *model.Subscription) int64 {
	if s.MemberSince <= s.CreatedTime {
		return 0
	}
	return s.MemberSince
}

func (h *Handler) userSubscriptionView(s *model.Subscription, c *subContext, meters trafficMeters, pending map[int64]bool, now time.Time) userSubscriptionView {
	view := h.subscriptionView(s, c, now)
	pipe := view.Options
	v := userSubscriptionView{
		ID: s.ID, Name: s.Name, Path: view.Path, Status: subStatus(s, now),
		ExpireTime: s.ExpireTime, UploadBytes: s.UploadBytes, DownloadBytes: s.DownloadBytes,
		TrafficLimit: s.TrafficLimit, ResetDay: s.ResetDay, TrafficSince: subTrafficSince(s), Rules: pipe.Rules, Templates: templateSlots(pipe),
		NodeCount: view.NodeCount, SharedCredentials: len(view.SharedIDs) > 0,
	}
	v.MemberSince = s.MemberSince
	ids := c.inboundIDs(s)
	v.trafficCoverage = meters.coverage(s.ID, ids, v.TrafficSince, handedOver(s), now, subUsed(s) > 0)
	for _, id := range ids {
		if pending[id] {
			v.SyncPending = true
			break
		}
	}
	if s.ResetDay > 0 {
		v.NextResetTime = nextResetAt(s.ResetDay, now).UnixMilli()
	}
	return v
}

// subscriptionTotals adds up the subscriptions of a member. There is a limit (0 =
// none) when each has one; expire is the first expiry (unix ms; 0 none).
func subscriptionTotals(subs []model.Subscription) (up, down, limit, expire int64) {
	unlimited := false
	for _, s := range subs {
		up += s.UploadBytes
		down += s.DownloadBytes
		limit += s.TrafficLimit
		unlimited = unlimited || s.TrafficLimit == 0
		if expire == 0 || s.ExpireTime != 0 && s.ExpireTime < expire {
			expire = s.ExpireTime
		}
	}
	if unlimited {
		limit = 0
	}
	return up, down, limit, expire
}

// userSubscriptionList returns the subscriptions assigned to the caller.
func (h *Handler) userSubscriptionList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	uid, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("未登录"))
		return
	}
	subs, err := h.repo.ListUserSubscriptions(uid)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取订阅失败"))
		return
	}
	items := make([]userSubscriptionView, 0, len(subs))
	if len(subs) > 0 {
		c, err := h.loadSubContext()
		if err != nil {
			response.WriteJSON(w, response.ErrDefault("读取订阅失败"))
			return
		}
		kernels, err := h.repo.ListNodeKernels(0)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault("读取同步状态失败"))
			return
		}
		unsynced := make(map[int64]bool, len(kernels))
		for _, k := range kernels {
			unsynced[k.ID] = k.Status == kernelStatusPending || k.Status == kernelStatusError || k.ConfigHash == "" || k.ConfigHash != k.AppliedHash
		}
		pending := map[int64]bool{}
		for _, entry := range c.rows {
			in := kernel.Inbound{Protocol: entry.Protocol}
			if !isExternalInbound(&entry) && in.SupportsUsers() && unsynced[entry.KernelID] {
				pending[entry.ID] = true
			}
		}
		meters, err := h.loadTrafficMeters(c, 0)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault("读取计量状态失败"))
			return
		}
		now := time.Now()
		for i := range subs {
			items = append(items, h.userSubscriptionView(&subs[i], c, meters, pending, now))
		}
	}
	response.WriteJSON(w, response.OK(items))
}

// userSubscriptionReset gives one of the caller's subscriptions a new link
// and rotates credentials on managed, per-user inbounds.
func (h *Handler) userSubscriptionReset(w http.ResponseWriter, r *http.Request) {
	uid, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("未登录"))
		return
	}
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	finish := h.beginRouteEdit()
	defer finish()
	s, err := h.repo.GetSubscription(id)
	if err != nil || s == nil || s.UserID != uid {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	c, push, err := h.resetSubscriptionLink(s)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("重置失败，请刷新后重试"))
		return
	}
	finish()
	pushErr := h.applyKernelsForInbounds(push)
	meters, meterErr := h.loadTrafficMeters(c, subTrafficSince(s))
	view := h.userSubscriptionView(s, c, meters, nil, time.Now())
	if meterErr != nil {
		view.Coverage = "暂时无法读取计量状态"
	}
	view.SyncPending = pushErr != nil
	out := response.OK(view)
	if view.SyncPending {
		out.Msg = "链接已换发，部分节点尚未同步，请联系管理员"
	}
	response.WriteJSON(w, out)
}

func templateSlots(p subPipeline) []string {
	out := []string{}
	for _, slot := range kernel.TemplateSlots {
		if p.Templates[slot] > 0 {
			out = append(out, slot)
		}
	}
	return out
}
