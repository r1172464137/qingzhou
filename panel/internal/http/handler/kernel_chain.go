package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// Chained outbounds: an inbound with OutboundID set leaves through another
// inbound (of this panel, or an imported node) instead of from its own node,
// and its 分流 rules can send part of the traffic through others. Each
// kernel dials only the next hop, so A -> B -> C is A chained to B and B
// chained to C.

// chainEndpoint is the address a kernel on fromNodeID dials to reach the
// target inbound.
func (h *Handler) chainEndpoint(target *model.NodeInbound, fromNodeID int64) (kernel.Endpoint, error) {
	in, err := inboundFromModel(*target)
	if err != nil {
		return kernel.Endpoint{}, err
	}
	// One port: a chained hop never uses Hysteria2 port hopping.
	e := kernel.Endpoint{Name: target.Name, Port: target.Port, Inbound: in, Proxy: importedProxy(target)}
	if isExternalInbound(target) {
		e.Host = firstNonEmpty(strings.TrimSpace(target.ShareHost), target.Listen)
		return e, nil
	}
	if target.AcceptProxyProtocol == 1 {
		return e, fmt.Errorf("出站节点「%s」开启了获取真实 IP（PROXY protocol），只能经中转连接", target.Name)
	}
	if target.NodeID == fromNodeID {
		// Same machine: dial it locally.
		e.Host = "127.0.0.1"
		if ip := net.ParseIP(target.Listen); ip != nil && !ip.IsUnspecified() {
			e.Host = ip.String()
		}
		return e, nil
	}
	if isLoopbackListen(target.Listen) {
		return e, fmt.Errorf("出站节点「%s」只监听本机，其他服务器连不上", target.Name)
	}
	node, _ := h.repo.GetNodeByID(target.NodeID)
	e.Host = inboundShareAddress(target, node)
	if e.Host == "" {
		return e, fmt.Errorf("出站节点「%s」没有可用的地址", target.Name)
	}
	return e, nil
}

// rowSplitRules returns an inbound's stored 分流 rules.
func rowSplitRules(row model.NodeInbound) []kernel.SplitRule {
	if strings.TrimSpace(row.SplitRules) == "" {
		return nil
	}
	var rules []kernel.SplitRule
	if err := json.Unmarshal([]byte(row.SplitRules), &rules); err != nil {
		log.Printf("kernel: inbound %d split rules damaged: %v", row.ID, err)
		return nil
	}
	return rules
}

// outboundTargets lists the inbounds an inbound sends traffic through: its
// chained outbound and the targets of its 分流 rules.
func outboundTargets(row model.NodeInbound) []int64 {
	var ids []int64
	if row.OutboundID != 0 {
		ids = append(ids, row.OutboundID)
	}
	for _, r := range rowSplitRules(row) {
		if !r.Disabled && r.Action == kernel.SplitProxy && r.OutboundID != 0 {
			ids = append(ids, r.OutboundID)
		}
	}
	return ids
}

// resolveTarget resolves an outbound target of an inbound for rendering. A
// missing or disabled target, or one that has lost its address, drops traffic
// instead of falling back to direct. It must not keep the rest of the
// configuration from the server: a member may have to be taken off.
func (h *Handler) resolveTarget(row model.NodeInbound, targetID int64) (*kernel.Endpoint, error) {
	target, err := h.repo.GetNodeInbound(targetID)
	if err != nil {
		return nil, err
	}
	if target == nil || target.Enabled != 1 {
		log.Printf("kernel: inbound %d sends traffic through unavailable inbound %d, dropping it", row.ID, targetID)
		return &kernel.Endpoint{}, nil
	}
	e, err := h.chainEndpoint(target, row.NodeID)
	if err != nil {
		log.Printf("kernel: inbound %d cannot reach its exit %d, dropping the traffic: %v", row.ID, targetID, err)
		return &kernel.Endpoint{}, nil
	}
	return &e, nil
}

// inboundVia resolves the chained outbound of an inbound for rendering.
func (h *Handler) inboundVia(row model.NodeInbound) (*kernel.Endpoint, error) {
	if row.OutboundID == 0 {
		return nil, nil
	}
	return h.resolveTarget(row, row.OutboundID)
}

// inboundSplit returns an inbound's 分流 rules with their targets resolved.
func (h *Handler) inboundSplit(row model.NodeInbound) ([]kernel.SplitRule, error) {
	rules := slices.DeleteFunc(rowSplitRules(row), func(r kernel.SplitRule) bool { return r.Disabled })
	return h.resolveSplit(row, rules)
}

func (h *Handler) resolveSplit(row model.NodeInbound, rules []kernel.SplitRule) ([]kernel.SplitRule, error) {
	for i := range rules {
		if rules[i].Action != kernel.SplitProxy {
			continue
		}
		via, err := h.resolveTarget(row, rules[i].OutboundID)
		if err != nil {
			return nil, err
		}
		rules[i].Via = via
	}
	return rules, nil
}

// kernelCaps is what a kernel version can do, for config and chain checks.
// Agents report the first version line, e.g. "sing-box version 1.12.8".
func effectiveKernelVersion(k *model.NodeKernel) string {
	if k.Version != "" && k.Version != "latest" {
		return k.Version
	}
	for _, v := range strings.Fields(k.InstalledVersion) {
		if installedKernelVersion.MatchString(v) {
			return v
		}
	}
	return k.Version
}

func kernelCaps(version string) kernel.RenderOptions {
	modern := !versionBelow(version, 1, 14)
	return kernel.RenderOptions{
		SingboxHTTPClient: modern, SingboxSnell: modern, SingboxPreferGoDNS: !versionBelow(version, 1, 13),
		XrayNestedOutbounds: versionBelow(version, 25, 10, 15), XrayPlainExits: versionBelow(version, 26, 7, 11),
		XrayResolvesFirst: !versionBelow(version, 26, 5, 3) && versionBelow(version, 26, 9, 9),
	}
}

// validateChainFor is validateChain for an installed kernel version ("" is
// treated as the latest).
func (h *Handler) validateChainFor(row model.NodeInbound, kernelType, version string) error {
	var rows []model.NodeInbound
	if len(outboundTargets(row)) > 0 {
		var err error
		rows, err = h.repo.ListNodeInbounds()
		if err != nil {
			return err
		}
	}
	return h.validateChainUsing(row, kernelType, version, indexInbounds(rows))
}

func indexInbounds(rows []model.NodeInbound) map[int64]*model.NodeInbound {
	indexed := make(map[int64]*model.NodeInbound, len(rows))
	for i := range rows {
		indexed[rows[i].ID] = &rows[i]
	}
	return indexed
}

func (h *Handler) validateChainUsing(row model.NodeInbound, kernelType, version string, indexed map[int64]*model.NodeInbound) error {
	caps := kernelCaps(version)
	check := func(targetID int64, what string) error {
		if targetID == row.ID {
			return fmt.Errorf("%s不能选择自己", what)
		}
		target := indexed[targetID]
		if target == nil {
			return fmt.Errorf("%s所选的节点不存在", what)
		}
		if target.Enabled != 1 {
			return fmt.Errorf("%s所选的节点「%s」已停用", what, target.Name)
		}
		if row.ID != 0 && kernel.ChainReaches(target.ID, row.ID, func(id int64) []int64 {
			if next := indexed[id]; next != nil {
				return outboundTargets(*next)
			}
			return nil
		}) {
			return fmt.Errorf("%s形成了循环，请检查链路", what)
		}
		e, err := h.chainEndpoint(target, row.NodeID)
		if err != nil {
			return fmt.Errorf("%s：%v", what, err)
		}
		if err := kernel.ValidateOutboundIPServer(row.OutboundIPStrategy, e.Host); err != nil {
			return fmt.Errorf("%s：%w", what, err)
		}
		if err := kernel.CheckChainWith(kernelType, e, caps); err != nil {
			return fmt.Errorf("%s：%v", what, err)
		}
		return nil
	}
	if row.OutboundID != 0 {
		if err := check(row.OutboundID, "出站代理"); err != nil {
			return err
		}
	}
	for i, r := range rowSplitRules(row) {
		if r.Disabled {
			continue
		}
		if err := validateRuleKernel(r, kernelType, version); err != nil {
			return fmt.Errorf("第 %d 条分流，%w", i+1, err)
		}
		if r.Action != kernel.SplitProxy {
			continue
		}
		if err := check(r.OutboundID, fmt.Sprintf("第 %d 条分流", i+1)); err != nil {
			return err
		}
	}
	if kernelType == kernel.TypeSnell && strings.TrimSpace(row.SplitRules) != "" {
		return errors.New("Snell 内核不支持分流")
	}
	return nil
}

// chainReferrers returns the inbounds that send traffic through the given
// one, as their chained outbound or a 分流 target.
func (h *Handler) chainReferrers(targetID int64) []model.NodeInbound {
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		log.Printf("chain referrer lookup failed inbound_id=%d err=%v", targetID, err)
		return nil
	}
	refs := make(map[int64]bool)
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		log.Printf("route policies: %v", err)
	}
	for _, p := range policies {
		if !slices.Contains(outboundTargets(policyRoute(model.NodeInbound{}, p)), targetID) {
			continue
		}
		c, err := h.subContextFor(rows)
		if err != nil {
			log.Printf("policy groups: %v", err)
			break
		}
		subs, err := h.repo.ListSubscriptions()
		if err != nil {
			log.Printf("policy subscriptions: %v", err)
			break
		}
		for id, members := range policyEntries(c, subs, p) {
			if id == targetID {
				continue // its members are there already
			}
			if p.OutboundID == targetID {
				refs[id] = true
				continue
			}
			for _, rule := range policyRules(p) {
				if rule.Action == kernel.SplitProxy && rule.OutboundID == targetID && scopeUsed(rule, id, members) {
					refs[id] = true
					break
				}
			}
		}
	}
	var out []model.NodeInbound
	for _, row := range rows {
		if refs[row.ID] || slices.Contains(outboundTargets(row), targetID) {
			out = append(out, row)
		}
	}
	return out
}

// chainInUseMessage explains why an inbound cannot be removed, or "" when
// nothing is chained through it.
func (h *Handler) chainInUseMessage(target *model.NodeInbound, deleting ...int64) string {
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return "无法确认路由策略引用，请稍后重试"
	}
	var reasons []string
	for _, p := range policies {
		if p.OutboundID == target.ID {
			reasons = append(reasons, fmt.Sprintf("策略「%s」默认出口", p.Name))
		}
		for i, r := range policyRules(p) {
			if r.InboundScope == kernel.ScopeSelected && slices.Contains(r.InboundIDs, target.ID) {
				reasons = append(reasons, fmt.Sprintf("策略「%s」第 %d 条指定入口", p.Name, i+1))
			}
			if !r.Disabled && r.Action == kernel.SplitProxy && r.OutboundID == target.ID {
				reasons = append(reasons, fmt.Sprintf("策略「%s」第 %d 条出口", p.Name, i+1))
			}
		}
	}
	if len(reasons) > 0 {
		return fmt.Sprintf("「%s」正在使用中，%s，请先修改策略", target.Name, strings.Join(reasons, "、"))
	}
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		return "无法确认节点出站引用，请稍后重试"
	}
	return outboundUseMessage(*target, rows, deleting)
}

func outboundUseMessage(target model.NodeInbound, rows []model.NodeInbound, deleting []int64) string {
	var names []string
	for _, row := range rows {
		if !slices.Contains(deleting, row.ID) && slices.Contains(outboundTargets(row), target.ID) {
			names = append(names, "「"+row.Name+"」")
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("「%s」正被 %s 用作出站代理或分流出口，请先解除", target.Name, strings.Join(names, "、"))
}

// applyChainReferrers re-applies the kernels of inbounds chained through the
// target after it changed, returning a warning per failure.
func (h *Handler) applyChainReferrers(targetIDs ...int64) []string {
	var warnings []string
	seen := map[int64]bool{}
	for _, id := range targetIDs {
		for _, ref := range h.chainReferrers(id) {
			if isExternalInbound(&ref) || seen[ref.KernelID] {
				continue
			}
			seen[ref.KernelID] = true
			if err := h.applyKernel(ref.KernelID, false); err != nil {
				warnings = append(warnings, fmt.Sprintf("经它出站的「%s」下发失败: %v", ref.Name, err))
			}
		}
	}
	return warnings
}

// applyWhitelistedTarget re-applies a whitelisted target's kernel so its
// allow list follows the nodes chained through it.
func (h *Handler) applyWhitelistedTarget(targetID int64) []string {
	if targetID == 0 {
		return nil
	}
	target, err := h.repo.GetNodeInbound(targetID)
	if err != nil || target == nil || isExternalInbound(target) || target.RelayWhitelist != 1 {
		return nil
	}
	if err := h.applyKernel(target.KernelID, false); err != nil {
		return []string{fmt.Sprintf("出站节点「%s」的白名单下发失败: %v", target.Name, err)}
	}
	return nil
}

// chainDialerNodeIDs returns the nodes that dial the inbound as a chained
// outbound, for its whitelist.
func (h *Handler) chainDialerNodeIDs(inboundID int64) []int64 {
	var ids []int64
	for _, ref := range h.chainReferrers(inboundID) {
		if !isExternalInbound(&ref) {
			ids = append(ids, ref.NodeID)
		}
	}
	return ids
}

// Only visit selected callers. Each delete still checks live references,
// so a failed caller keeps protecting its exit.
func deletionOrder(ids []int64, callers map[int64][]int64) []int64 {
	pending := make(map[int64]bool, len(ids))
	for _, id := range ids {
		pending[id] = true
	}
	var ordered []int64
	var visit func(int64)
	visit = func(id int64) {
		if !pending[id] {
			return
		}
		delete(pending, id)
		for _, caller := range callers[id] {
			visit(caller)
		}
		ordered = append(ordered, id)
	}
	for _, id := range ids {
		visit(id)
	}
	return ordered
}

// changedTargets lists the targets in only one of before and after, once
// each.
func changedTargets(before, after []int64) []int64 {
	count := map[int64]int{}
	for _, id := range before {
		count[id] |= 1
	}
	for _, id := range after {
		count[id] |= 2
	}
	var out []int64
	for _, id := range append(append([]int64{}, before...), after...) {
		if c, ok := count[id]; ok && c != 3 {
			out = append(out, id)
			delete(count, id)
		}
	}
	return out
}

// setInboundRouting sets an inbound's default exit and 分流 rules and checks
// that its kernel can reach every target.
func (h *Handler) setInboundRouting(row *model.NodeInbound, kernelType, version string, outboundID int64, rules []kernel.SplitRule) error {
	if outboundID < 0 {
		outboundID = 0
	}
	before := rowSplitRules(*row)
	split, err := kernel.NormalizeSplitRules(rules, before...)
	if err != nil {
		return err
	}
	for _, rule := range split {
		if rule.MemberScope == kernel.ScopeSelected || rule.InboundScope == kernel.ScopeSelected {
			return errors.New("指定成员和入口请在策略管理设置")
		}
	}
	if err := checkNewShadows(split, before); err != nil {
		return err
	}
	row.OutboundID = outboundID
	row.SplitRules = ""
	if len(split) > 0 {
		raw, _ := json.Marshal(split)
		row.SplitRules = string(raw)
	}
	return h.validateChainFor(*row, kernelType, version)
}

// applyChangedTargets re-applies the whitelists of targets the inbound
// started or stopped using.
func (h *Handler) applyChangedTargets(prevTargets []int64, row model.NodeInbound) []string {
	var warnings []string
	for _, id := range changedTargets(prevTargets, outboundTargets(row)) {
		warnings = append(warnings, h.applyWhitelistedTarget(id)...)
	}
	return warnings
}

// inboundSplitSave saves only an inbound's default exit and 分流 rules.
func (h *Handler) inboundSplitSave(w http.ResponseWriter, r *http.Request) {
	finish := h.beginRouteEdit()
	defer finish()
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID                 int64              `json:"id"`
		OutboundID         int64              `json:"outboundId"`
		SplitRules         []kernel.SplitRule `json:"splitRules"`
		OutboundIPStrategy *string            `json:"outboundIpStrategy"`
		ExpectedTime       *int64             `json:"expectedTime"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	existing, err := h.repo.GetNodeInbound(req.ID)
	if err != nil || existing == nil || isExternalInbound(existing) {
		response.WriteJSON(w, response.ErrDefault("节点服务不存在"))
		return
	}
	changed := *existing
	row := &changed
	k, err := h.repo.GetNodeKernel(row.KernelID)
	if err != nil || k == nil {
		response.WriteJSON(w, response.ErrDefault("内核不存在"))
		return
	}
	if req.ExpectedTime != nil && *req.ExpectedTime != row.UpdatedTime {
		response.WriteJSON(w, response.Err(409, "节点已变更，请刷新后核对草稿"))
		return
	}
	if req.OutboundIPStrategy != nil {
		strategy, err := kernel.NormalizeOutboundIPStrategy(k.KernelType, *req.OutboundIPStrategy)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		row.OutboundIPStrategy = strategy
	}
	if err := validateOutboundIPVersion(k.KernelType, effectiveKernelVersion(k), row.OutboundIPStrategy); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := kernel.ValidateOutboundIPExtra(k.KernelType, row.OutboundIPStrategy, json.RawMessage(row.Extra)); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	prevTargets, before := outboundTargets(*row), *existing
	if err := h.setInboundRouting(row, k.KernelType, effectiveKernelVersion(k), req.OutboundID, req.SplitRules); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	row.UpdatedTime = max(time.Now().UnixMilli(), row.UpdatedTime+1)
	if err := h.checkRouteRow(*row, nil); err != nil {
		routeError(w, err)
		return
	}
	if err := h.repo.SaveNodeInbound(row); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	finish()
	var warnings []string
	if err := h.applyKernel(k.ID, false); err != nil {
		if reason := h.undoRefused(k.ID, err, nodeEdit{row.ID, row.UpdatedTime, &before}); reason != "" {
			response.WriteJSON(w, response.ErrDefault("没有保存，服务器不接受这个设置："+reason))
			return
		}
		warnings = append(warnings, "下发到服务器失败: "+err.Error())
	}
	warnings = append(warnings, h.applyChangedTargets(prevTargets, *row)...)
	if len(warnings) > 0 {
		response.WriteJSON(w, response.R{Code: 0, Msg: "已保存，但" + strings.Join(warnings, "；"), TS: row.UpdatedTime})
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}
