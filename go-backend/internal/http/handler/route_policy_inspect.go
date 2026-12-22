package handler

import (
	"net/http"
	"slices"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
)

func (h *Handler) routePolicyTargets(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text    string `json:"text"`
		Keyword bool   `json:"keyword"`
	}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil {
		response.WriteJSON(w, response.ErrDefault("请检查目标文本"))
		return
	}
	response.WriteJSON(w, response.OK(kernel.ParseSplitTargets(req.Text, req.Keyword)))
}

type policyEntry struct {
	ID        int64   `json:"id"`
	Eligible  bool    `json:"eligible"`
	Reason    string  `json:"reason"`
	MemberIDs []int64 `json:"memberIds"`
	ActiveIDs []int64 `json:"activeIds"`
}

func (h *Handler) routePolicyEntries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	entries, err := h.policyEntryList()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(entries))
}

func (h *Handler) policyEntryList() ([]policyEntry, error) {
	c, err := h.loadSubContext()
	if err != nil {
		return nil, err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return nil, err
	}
	list := make([]policyEntry, len(c.rows))
	byID := make(map[int64]*policyEntry, len(c.rows))
	for i, row := range c.rows {
		in := kernel.Inbound{Protocol: row.Protocol}
		entry := &list[i]
		entry.ID = row.ID
		entry.MemberIDs, entry.ActiveIDs = []int64{}, []int64{}
		entry.Eligible = !isExternalInbound(&row) && in.SupportsUsers()
		switch {
		case isExternalInbound(&row):
			entry.Reason = "外部导入"
		case !entry.Eligible:
			entry.Reason = "共用凭据"
		case row.Enabled != 1:
			entry.Reason = "入口已停用"
		}
		byID[row.ID] = entry
	}
	now := time.Now()
	for _, s := range subs {
		if s.UserID == 0 {
			continue
		}
		for _, id := range c.inboundIDs(&s) {
			entry := byID[id]
			if entry == nil {
				continue
			}
			if !slices.Contains(entry.MemberIDs, s.UserID) {
				entry.MemberIDs = append(entry.MemberIDs, s.UserID)
			}
			if entry.Reason == "" && subActive(&s, now) && !slices.Contains(entry.ActiveIDs, s.UserID) {
				entry.ActiveIDs = append(entry.ActiveIDs, s.UserID)
			}
		}
	}
	return list, nil
}

func (h *Handler) routePolicyInspect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        int64              `json:"id"`
		InboundID int64              `json:"inboundId"`
		Rules     []kernel.SplitRule `json:"rules"`
		Trial     *kernel.SplitTrial `json:"trial"`
	}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	var previous []kernel.SplitRule
	var members []int64
	if req.ID != 0 {
		policies, err := h.repo.ListRoutePolicies()
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		for _, p := range policies {
			if p.ID == req.ID {
				previous, members = policyRules(p), p.MemberIDs
				break
			}
		}
	}
	if req.InboundID != 0 {
		row, err := h.repo.GetNodeInbound(req.InboundID)
		if err != nil || row == nil {
			response.WriteJSON(w, response.ErrDefault("入口不存在"))
			return
		}
		previous = rowSplitRules(*row)
	}
	rules, err := kernel.NormalizeSplitRules(req.Rules, previous...)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	var hits []kernel.SplitHit
	if trial := req.Trial; trial != nil {
		entries, err := h.policyEntryList()
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		if !slices.Contains(members, trial.MemberID) || !slices.ContainsFunc(entries, func(e policyEntry) bool {
			return trial.InboundID == e.ID && slices.Contains(e.ActiveIDs, trial.MemberID)
		}) {
			response.WriteJSON(w, response.ErrDefault("请选择已分配成员及其有效入口"))
			return
		}
		hits, err = kernel.TrySplit(rules, *trial)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	response.WriteJSON(w, response.OK(struct {
		Rules  []kernel.SplitRule  `json:"rules"`
		Issues []kernel.SplitIssue `json:"issues"`
		Hits   []kernel.SplitHit   `json:"hits,omitempty"`
	}{rules, kernel.SplitIssues(rules, previous), hits}))
}
