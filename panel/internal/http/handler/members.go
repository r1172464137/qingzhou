package handler

import (
	"net/http"
	"slices"
	"strings"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func (h *Handler) memberList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	selfID, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	items, err := h.repo.ListMembers()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"items": items, "selfId": selfID, "adminPasswordDisabled": h.adminPasswordLoginDisabled(),
	}))
}

func (h *Handler) memberCreate(w http.ResponseWriter, r *http.Request) {
	req := struct {
		Username        string  `json:"username"`
		Password        string  `json:"password"`
		RoleID          int     `json:"roleId"`
		SubscriptionIDs []int64 `json:"subscriptionIds"`
	}{RoleID: auth.RoleMember}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := validateUsername(req.Username); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if req.RoleID != auth.RoleMember && req.RoleID != 0 {
		response.WriteJSON(w, response.ErrDefault("账号角色错误"))
		return
	}
	h.saveMember(w, repo.Member{
		Username: req.Username, RoleID: req.RoleID, Enabled: true, SubscriptionIDs: req.SubscriptionIDs,
	}, &req.Password, nil)
}

func (h *Handler) memberUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID              int64             `json:"id"`
		Username        *string           `json:"username"`
		Enabled         *bool             `json:"enabled"`
		Password        *string           `json:"password"`
		Original        *repo.MemberState `json:"original"`
		SubscriptionIDs []int64           `json:"subscriptionIds"`
	}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil || req.ID <= 0 || req.Enabled == nil || req.SubscriptionIDs == nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	selfID, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	if req.ID == selfID {
		response.WriteJSON(w, response.ErrDefault("不能在成员管理中修改自己的账号"))
		return
	}
	member := repo.Member{ID: req.ID, Enabled: *req.Enabled, SubscriptionIDs: req.SubscriptionIDs}
	if req.Username != nil {
		member.Username = strings.TrimSpace(*req.Username)
		if err := validateUsername(member.Username); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}
	h.saveMember(w, member, req.Password, req.Original)
}

func (h *Handler) memberDelete(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	selfID, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	if id == selfID {
		response.WriteJSON(w, response.ErrDefault("不能删除自己的账号"))
		return
	}
	// Policies name their members: none may be saved with this one meanwhile.
	defer h.beginRouteEdit()()
	if err := h.repo.DeleteMember(id); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) saveMember(w http.ResponseWriter, member repo.Member, password *string, original *repo.MemberState) {
	var hash string
	if password != nil {
		if err := validateNewPassword(*password); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		var err error
		hash, err = security.HashPassword(*password)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault("密码过长，请缩短后重试"))
			return
		}
	}
	finish := h.beginRouteEdit()
	defer finish()
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	var push []int64
	if member.ID != 0 {
		var proposed []model.Subscription
		if member.Enabled && len(member.SubscriptionIDs) > 0 {
			subs, err := h.repo.ListSubscriptions()
			if err != nil {
				response.WriteJSON(w, response.Err(-2, err.Error()))
				return
			}
			for _, s := range subs {
				if slices.Contains(member.SubscriptionIDs, s.ID) {
					s.UserID = member.ID
					proposed = append(proposed, s)
				}
			}
		}
		push, err = h.subscriptionRouteTargets(c, proposed, member.ID)
		if err != nil {
			routeError(w, err)
			return
		}
	}
	changed, err := h.repo.SaveMember(&member, hash, original)
	if err == repo.ErrMemberChanged {
		response.WriteJSON(w, response.Err(409, err.Error()))
		return
	}
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	finish()
	if len(changed) == 0 {
		response.WriteJSON(w, response.OK(map[string]int64{"id": member.ID}))
		return
	}
	for i := range changed {
		push = append(push, c.inboundIDs(&changed[i])...)
	}
	respondAfterSubPush(w, map[string]int64{"id": member.ID}, h.applyKernelsForInbounds(push))
}
