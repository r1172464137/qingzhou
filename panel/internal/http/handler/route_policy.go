package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"time"
)

type routePolicyView struct {
	UpdatedTime    *int64             `json:"updatedTime,omitempty"`
	ConfirmRemoval bool               `json:"confirmRemoval,omitempty"`
	ID             int64              `json:"id"`
	Name           string             `json:"name"`
	OutboundID     int64              `json:"outboundId"`
	SplitRules     []kernel.SplitRule `json:"splitRules"`
	MemberIDs      []int64            `json:"memberIds"`
	// ExitProblems are exits that cannot carry traffic now; Overridden the
	// entries whose own exit does not apply to the policy's members. Both are
	// for the list only.
	ExitProblems []exitProblem    `json:"exitProblems,omitempty"`
	Overridden   []overriddenExit `json:"overridden,omitempty"`
}

// overriddenExit is a node with an exit of its own that a policy replaces.
type overriddenExit struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ExitID   int64  `json:"exitId"`
	ExitName string `json:"exitName"`
	// Goes is where the policy sends the traffic instead; Rule the position
	// of the rule that does so, 0 for the policy's default.
	Goes string `json:"goes"`
	Rule int    `json:"rule"`
}

// policyRoute is how traffic of a policy's members leaves the server of an
// entry. When the policy names the entry itself as an exit, the traffic has
// arrived: it goes out there, or through the exit that node has.
func policyRoute(row model.NodeInbound, policy model.RoutePolicy) model.NodeInbound {
	own := row.OutboundID
	row.OutboundID, row.SplitRules = policy.OutboundID, policy.SplitRules
	if row.ID == 0 {
		return row
	}
	if row.OutboundID == row.ID {
		row.OutboundID = own
	}
	rules, arrived := policyRules(policy), false
	for i := range rules {
		if r := &rules[i]; r.Action == kernel.SplitProxy && r.OutboundID == row.ID {
			if r.OutboundID, arrived = own, true; own == 0 {
				r.Action = kernel.SplitDirect
			}
		}
	}
	if arrived {
		raw, _ := json.Marshal(rules)
		row.SplitRules = string(raw)
	}
	return row
}

func (h *Handler) routePolicyList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	states, err := h.shownNodeStates(c.rows)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	exits := h.newExitCheck(c.rows, states)
	problems := exits.policies(policies)
	items := make([]routePolicyView, 0, len(policies))
	for _, p := range policies {
		view := routePolicyView{
			ID: p.ID, Name: p.Name, OutboundID: p.OutboundID, UpdatedTime: &p.UpdatedTime,
			SplitRules: rowSplitRules(model.NodeInbound{SplitRules: p.SplitRules}), MemberIDs: p.MemberIDs,
			ExitProblems: problems[p.ID],
		}
		entries := policyEntries(c, subs, p)
		for _, row := range c.rows {
			exit := exits.rows[row.OutboundID]
			if len(entries[row.ID]) == 0 || exit == nil {
				continue
			}
			to, rule, blocked := policyDefault(row, p)
			if to == exit.ID && !blocked {
				continue
			}
			o := overriddenExit{ID: row.ID, Name: row.Name, ExitID: exit.ID, ExitName: exit.Name, Goes: "直连", Rule: rule + 1}
			if blocked {
				o.Goes = "拦截"
			} else if other := exits.rows[to]; other != nil {
				o.Goes = other.Name
			}
			view.Overridden = append(view.Overridden, o)
		}
		items = append(items, view)
	}
	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) routePolicySave(w http.ResponseWriter, r *http.Request) {
	var req routePolicyView
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil || req.ID < 0 || req.OutboundID < 0 || req.MemberIDs == nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		response.WriteJSON(w, response.ErrDefault("请输入策略名称，最多 100 个字"))
		return
	}
	policy := model.RoutePolicy{ID: req.ID, Name: name, MemberIDs: req.MemberIDs, OutboundID: req.OutboundID}
	finish := h.beginRouteEdit()
	defer finish()
	change, err := h.saveRoutePolicy(&policy, req.SplitRules, req.UpdatedTime, req.ConfirmRemoval)
	if errors.Is(err, repo.ErrPolicyChanged) {
		response.WriteJSON(w, response.Err(409, err.Error()))
		return
	}
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	finish()
	h.applyPolicies(w, map[string]int64{"id": policy.ID, "updatedTime": policy.UpdatedTime}, change)
}

// policyChange is a stored change of policies.
type policyChange struct {
	saved   []model.RoutePolicy
	before  []model.RoutePolicy // the same ones before it, empty where new
	entries []int64             // the nodes whose servers need it
	targets []int64             // the exits used before or after
}

// applyPolicies sends a change of policies to the servers and answers the
// request.
func (h *Handler) applyPolicies(w http.ResponseWriter, data interface{}, c policyChange) {
	out := response.OK(data)
	var warnings []string
	if err := h.applyKernelsForInboundsWith(c.entries, kernelApplyOptions{retryRoute: true, quiet: true}); err != nil {
		if reason := h.undoPolicies(err, c); reason != "" {
			response.WriteJSON(w, response.ErrDefault("没有保存，"+reason))
			return
		}
		warnings = append(warnings, err.Error())
	}
	for _, id := range c.targets {
		warnings = append(warnings, h.applyWhitelistedTarget(id)...)
	}
	if len(warnings) > 0 {
		out.Msg = "已保存，但部分服务器未同步：" + strings.Join(warnings, "；")
	}
	response.WriteJSON(w, out)
}

// routePolicyAssign gives one member another policy, or none (policyId 0), in
// one step. Taken away first and given later, there would be a time without
// any, in which nothing is blocked.
func (h *Handler) routePolicyAssign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID         int64 `json:"userId"`
		PolicyID       int64 `json:"policyId"`
		ConfirmRemoval bool  `json:"confirmRemoval"`
	}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil || req.UserID <= 0 || req.PolicyID < 0 {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	finish := h.beginRouteEdit()
	defer finish()
	change, err := h.moveToPolicy(req.UserID, req.PolicyID, req.ConfirmRemoval)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	finish()
	h.applyPolicies(w, nil, change)
}

func (h *Handler) moveToPolicy(userID, policyID int64, confirm bool) (c policyChange, err error) {
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return c, err
	}
	var from, to *model.RoutePolicy
	for i := range policies {
		if slices.Contains(policies[i].MemberIDs, userID) {
			from = &policies[i]
		}
		if policies[i].ID == policyID {
			to = &policies[i]
		}
	}
	if to == nil && policyID != 0 {
		return c, errors.New("策略不存在")
	}
	if from == to {
		return c, nil
	}
	groups, err := h.loadSubContext()
	if err != nil {
		return c, err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return c, err
	}
	var changed []*model.RoutePolicy
	if from != nil {
		c.before = append(c.before, *from)
		from.MemberIDs = slices.DeleteFunc(slices.Clone(from.MemberIDs), func(id int64) bool { return id == userID })
		rules := policyRules(*from)
		if remaining, affected := rulesForMembers(rules, from.MemberIDs); len(affected) > 0 {
			if !confirm {
				return c, removalUnconfirmed(affected)
			}
			if rules, err = kernel.NormalizeSplitRules(remaining, rules...); err != nil {
				return c, err
			}
			raw, _ := json.Marshal(rules)
			from.SplitRules = string(raw)
		}
		changed = append(changed, from)
	}
	if to != nil {
		members, err := h.repo.ListMembers()
		if err != nil {
			return c, err
		}
		if !slices.ContainsFunc(members, func(m repo.Member) bool { return m.ID == userID && m.Enabled }) {
			return c, errors.New("成员不存在或已停用")
		}
		previous := *to
		c.before = append(c.before, previous)
		to.MemberIDs = append(slices.Clone(to.MemberIDs), userID)
		if err := h.validatePolicyEntries(groups, policyEntries(groups, subs, *to), *to, policyEntries(groups, subs, previous), previous, true, nil); err != nil {
			return c, err
		}
		changed = append(changed, to)
	}
	if err := h.repo.SaveRoutePolicies(changed...); err != nil {
		return c, err
	}
	for id := range policyEntries(groups, subs, model.RoutePolicy{MemberIDs: []int64{userID}}) {
		c.entries = append(c.entries, id)
	}
	for _, p := range changed {
		c.saved = append(c.saved, *p)
		c.targets = append(c.targets, outboundTargets(policyRoute(model.NodeInbound{}, *p))...)
	}
	slices.Sort(c.targets)
	c.targets = slices.Compact(c.targets)
	return c, nil
}

func (h *Handler) saveRoutePolicy(p *model.RoutePolicy, draft []kernel.SplitRule, expected *int64, confirm bool) (change policyChange, err error) {
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return change, err
	}
	var previous model.RoutePolicy
	occupied := map[int64]string{}
	for _, existing := range policies {
		if existing.ID == p.ID {
			previous = existing
			continue
		}
		for _, id := range existing.MemberIDs {
			occupied[id] = existing.Name
		}
	}
	if p.ID != previous.ID {
		return change, errors.New("策略不存在")
	}
	if expected != nil && *expected != previous.UpdatedTime {
		return change, repo.ErrPolicyChanged
	}
	p.UpdatedTime = previous.UpdatedTime
	oldRules := policyRules(previous)
	rules, err := kernel.NormalizeSplitRules(draft, oldRules...)
	if err != nil {
		return change, err
	}
	raw, _ := json.Marshal(rules)
	p.SplitRules = string(raw)
	remaining, affected := rulesForMembers(oldRules, p.MemberIDs)
	if len(affected) > 0 && !confirm {
		return change, removalUnconfirmed(affected)
	}
	for i, r := range rules {
		for _, id := range r.MemberIDs {
			if !slices.Contains(p.MemberIDs, id) {
				return change, fmt.Errorf("第 %d 条的指定成员未分配到此策略", i+1)
			}
		}
	}
	if len(affected) > 0 {
		expectedRules, err := kernel.NormalizeSplitRules(remaining, oldRules...)
		if err != nil {
			return change, err
		}
		raw, _ := json.Marshal(expectedRules)
		if string(raw) != p.SplitRules {
			return change, errors.New("请单独解除分配，保留其他成员的规则")
		}
	}
	if len(affected) == 0 {
		if err := checkNewShadows(rules, oldRules); err != nil {
			return change, err
		}
	}
	members, err := h.repo.ListMembers()
	if err != nil {
		return change, err
	}
	eligible := map[int64]bool{}
	for _, m := range members {
		if m.Enabled || slices.Contains(previous.MemberIDs, m.ID) {
			eligible[m.ID] = true
		}
	}
	for _, id := range p.MemberIDs {
		if !eligible[id] {
			return change, errors.New("请选择有效且不重复的成员")
		}
		if name, ok := occupied[id]; ok {
			return change, fmt.Errorf("成员已分配到「%s」，请先解除", name)
		}
		delete(eligible, id)
	}
	targets := outboundTargets(policyRoute(model.NodeInbound{}, *p))
	for _, id := range targets {
		target, err := h.repo.GetNodeInbound(id)
		if err != nil {
			return change, err
		}
		if target == nil {
			return change, errors.New("所选出口不存在")
		}
		if target.Enabled != 1 {
			return change, fmt.Errorf("所选出口「%s」已停用", target.Name)
		}
	}
	c, err := h.loadSubContext()
	if err != nil {
		return change, err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return change, err
	}
	before := policyEntries(c, subs, previous)
	after := policyEntries(c, subs, *p)
	if err := h.validatePolicyEntries(c, after, *p, before, previous, true, nil); err != nil {
		return change, err
	}
	if err := h.repo.SaveRoutePolicy(p); err != nil {
		return change, err
	}
	change.saved, change.before = []model.RoutePolicy{*p}, []model.RoutePolicy{previous}
	for _, row := range c.rows {
		if len(before[row.ID])+len(after[row.ID]) > 0 {
			change.entries = append(change.entries, row.ID)
		}
	}
	for _, id := range outboundTargets(policyRoute(model.NodeInbound{}, previous)) {
		if !slices.Contains(targets, id) {
			targets = append(targets, id)
		}
	}
	change.targets = targets
	return change, nil
}

// rulesForMembers returns a policy's rules when only these members are left in
// it: a rule for certain members keeps those of them, and goes when nobody is
// left. affected are the numbers of the rules that change.
func rulesForMembers(rules []kernel.SplitRule, members []int64) (remaining []kernel.SplitRule, affected []string) {
	for i, r := range rules {
		if r.MemberScope == kernel.ScopeSelected {
			kept := slices.DeleteFunc(slices.Clone(r.MemberIDs), func(id int64) bool { return !slices.Contains(members, id) })
			if len(kept) != len(r.MemberIDs) {
				affected = append(affected, fmt.Sprint(i+1))
			}
			if len(kept) == 0 {
				continue
			}
			r.MemberIDs = kept
		}
		remaining = append(remaining, r)
	}
	return remaining, affected
}

func removalUnconfirmed(affected []string) error {
	return fmt.Errorf("解除分配将影响第 %s 条指定成员规则，请确认后重试", strings.Join(affected, "、"))
}

func policyRules(p model.RoutePolicy) []kernel.SplitRule {
	return rowSplitRules(model.NodeInbound{SplitRules: p.SplitRules})
}

func scopeUsed(rule kernel.SplitRule, id int64, members []int64) bool {
	for _, uid := range members {
		if rule.Applies(uid, id) {
			return true
		}
	}
	return false
}

func checkNewShadows(rules, previous []kernel.SplitRule) error {
	for _, issue := range kernel.SplitIssues(rules, previous) {
		if issue.Blocking {
			return fmt.Errorf("第 %d 条与第 %d 条冲突，%s", issue.Earlier, issue.Later, issue.Reason)
		}
	}
	return nil
}

func validateRuleKernel(r kernel.SplitRule, kind, version string) error {
	if kind == kernel.TypeSnell {
		return errors.New("Snell 内核不支持分流")
	}
	if kind == kernel.TypeSingbox {
		if versionBelow(version, 1, 12) && (len(r.Protocols)+len(r.Geosite)+len(r.GeoIP)+len(r.Regexps)+len(r.FullDomains)+len(r.Keywords) > 0 || r.AllTargets || r.Network != "" || r.Ports != "" || r.SourcePorts != "" || len(r.Sources) > 0) {
			return errors.New("高级分流需要 sing-box 1.12 或更高版本")
		}
	}
	return nil
}

type entryMembers map[int64][]int64

func (h *Handler) validatePolicyEntries(c *subContext, entries entryMembers, p model.RoutePolicy, before entryMembers, previous model.RoutePolicy, explicit bool, override *model.NodeKernel) error {
	prior := policyRules(previous)
	indexed := indexInbounds(c.rows)
	selected := map[int64]int{}
	if explicit {
		for i, rule := range policyRules(p) {
			for _, id := range rule.InboundIDs {
				selected[id] = i + 1
			}
		}
	}
	for _, row := range c.rows {
		index := selected[row.ID]
		if len(entries[row.ID]) == 0 && index == 0 {
			continue
		}
		if index != 0 {
			in := kernel.Inbound{Protocol: row.Protocol}
			if isExternalInbound(&row) || !in.SupportsUsers() {
				return fmt.Errorf("策略「%s」第 %d 条指定的入口「%s」不支持按人分流", p.Name, index, row.Name)
			}
			delete(selected, row.ID)
		}
		k := override
		if k == nil || k.ID != row.KernelID {
			found, err := h.repo.GetNodeKernel(row.KernelID)
			if err != nil {
				return err
			}
			k = found
		}
		if k == nil {
			return fmt.Errorf("入口「%s」缺少内核", row.Name)
		}
		candidate := policyRoute(row, p)
		if len(entries[row.ID]) == 0 {
			candidate.OutboundID = 0
		}
		matched := rowSplitRules(candidate)
		for i, rule := range matched {
			if !scopeUsed(rule, row.ID, entries[row.ID]) && !(explicit && slices.Contains(rule.InboundIDs, row.ID)) {
				matched[i].Disabled = true
			}
		}
		raw, _ := json.Marshal(matched)
		candidate.SplitRules = string(raw)
		if err := h.validateChainUsing(candidate, k.KernelType, effectiveKernelVersion(k), indexed); err != nil {
			return fmt.Errorf("策略「%s」入口「%s」，%w", p.Name, row.Name, err)
		}
		if err := h.checkExpandedClassifications(k, row, matched, entries[row.ID], prior, before[row.ID], override != nil && override.ID == k.ID); err != nil {
			return fmt.Errorf("策略「%s」，%w", p.Name, err)
		}
	}
	for id, i := range selected {
		return fmt.Errorf("策略「%s」第 %d 条指定入口 #%d 不存在", p.Name, i, id)
	}
	return nil
}

func (h *Handler) subscriptionRouteTargets(c *subContext, subs []model.Subscription, memberID int64) ([]int64, error) {
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return nil, err
	}
	var push []int64
	var prior *subContext
	var current []model.Subscription
	if len(subs) > 0 {
		prior, err = h.loadSubContext()
		if err != nil {
			return nil, err
		}
		current, err = h.repo.ListSubscriptions()
		if err != nil {
			return nil, err
		}
	}
	for _, p := range policies {
		affected := slices.Contains(p.MemberIDs, memberID)
		for _, s := range subs {
			if slices.Contains(p.MemberIDs, s.UserID) {
				affected = true
				break
			}
		}
		if !affected {
			continue
		}
		if len(subs) > 0 {
			if err := h.validatePolicyEntries(c, policyEntries(c, subs, p), p, policyEntries(prior, current, p), p, false, nil); err != nil {
				return nil, err
			}
		}
		targets := outboundTargets(policyRoute(model.NodeInbound{}, p))
		for _, row := range c.rows {
			if row.RelayWhitelist == 1 && slices.Contains(targets, row.ID) {
				push = append(push, row.ID)
			}
		}
	}
	return push, nil
}

func policyEntries(c *subContext, subs []model.Subscription, p model.RoutePolicy) entryMembers {
	entries := entryMembers{}
	now := time.Now()
	for i, s := range subs {
		if !slices.Contains(p.MemberIDs, s.UserID) || !subActive(&s, now) {
			continue
		}
		for _, id := range c.inboundIDs(&subs[i]) {
			if !slices.Contains(entries[id], s.UserID) {
				entries[id] = append(entries[id], s.UserID)
			}
		}
	}
	for _, row := range c.rows {
		in := kernel.Inbound{Protocol: row.Protocol}
		if row.Enabled != 1 || isExternalInbound(&row) || !in.SupportsUsers() {
			delete(entries, row.ID)
		}
	}
	return entries
}

func (h *Handler) routePolicyDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          int64  `json:"id"`
		UpdatedTime *int64 `json:"updatedTime"`
	}
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil || req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	h.routePolicyMu.Lock()
	defer h.routePolicyMu.Unlock()
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	for _, p := range policies {
		if p.ID != req.ID {
			continue
		}
		if req.UpdatedTime != nil && *req.UpdatedTime != p.UpdatedTime {
			response.WriteJSON(w, response.Err(409, repo.ErrPolicyChanged.Error()))
			return
		}
		if len(p.MemberIDs) > 0 {
			response.WriteJSON(w, response.ErrDefault("请先取消成员分配"))
			return
		}
		if err := h.repo.DeleteRoutePolicy(req.ID); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		h.routeRevision++
		response.WriteJSON(w, response.OKEmpty())
		return
	}
	response.WriteJSON(w, response.ErrDefault("策略不存在"))
}

// Policies match authenticated subscription credentials before the common
// inbound rules, including when socket accounting is unavailable.
func (h *Handler) memberRules(row model.NodeInbound, users []kernel.User, policies map[int64]model.RoutePolicy) ([]kernel.SplitRule, error) {
	var scoped []kernel.SplitRule
	for _, u := range users {
		p, ok := policies[u.MemberID]
		if !ok {
			continue
		}
		source := policyRoute(row, p)
		via, err := h.inboundVia(source)
		if err != nil {
			return nil, err
		}
		filtered := slices.DeleteFunc(rowSplitRules(source), func(rule kernel.SplitRule) bool { return !rule.Applies(u.MemberID, row.ID) })
		rules, err := h.resolveSplit(source, filtered)
		if err != nil {
			return nil, err
		}
		scoped = append(scoped, kernel.MemberRules(u.ID, rules, via)...)
	}
	return scoped, nil
}
