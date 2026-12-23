package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

type classDependency struct {
	member int64
	target string
}

// 0 is a node rule. -1 records an explicitly selected entry even before
// the first subscription is assigned there.
func classDependencies(r kernel.SplitRule, entryID int64, members []int64) []classDependency {
	if r.Disabled || len(r.Geosite)+len(r.GeoIP) == 0 {
		return nil
	}
	var users []int64
	for _, id := range members {
		if r.Applies(id, entryID) {
			users = append(users, id)
		}
	}
	if r.InboundScope == kernel.ScopeSelected && slices.Contains(r.InboundIDs, entryID) {
		users = append(users, -1)
	}
	var deps []classDependency
	for _, id := range users {
		for _, name := range r.Geosite {
			deps = append(deps, classDependency{id, "geosite:" + name})
		}
		for _, name := range r.GeoIP {
			deps = append(deps, classDependency{id, "geoip:" + name})
		}
	}
	return deps
}

func expandedClassifications(row model.NodeInbound, rules []kernel.SplitRule, members []int64, prior []kernel.SplitRule, old []int64) ([]kernel.SplitRule, []string) {
	checked := map[classDependency]bool{}
	for _, r := range prior {
		for _, dep := range classDependencies(r, row.ID, old) {
			checked[dep] = true
		}
	}
	var pending []kernel.SplitRule
	var labels []string
	for i, r := range rules {
		var names []string
		for _, dep := range classDependencies(r, row.ID, members) {
			if checked[dep] {
				continue
			}
			checked[dep] = true
			if !slices.Contains(names, dep.target) {
				names = append(names, dep.target)
			}
		}
		if len(names) == 0 {
			continue
		}
		// Only the newly needed resources belong in the check. A broken
		// unrelated feed must not prevent narrowing a policy.
		r.Categories = nil
		r.Geosite = slices.DeleteFunc(slices.Clone(r.Geosite), func(v string) bool { return !slices.Contains(names, "geosite:"+v) })
		r.GeoIP = slices.DeleteFunc(slices.Clone(r.GeoIP), func(v string) bool { return !slices.Contains(names, "geoip:"+v) })
		r.Action, r.OutboundID = kernel.SplitDirect, 0
		pending = append(pending, r)
		labels = append(labels, fmt.Sprintf("第 %d 条 %s", i+1, strings.Join(names, "、")))
	}
	return pending, labels
}

func (h *Handler) checkExpandedClassifications(k *model.NodeKernel, row model.NodeInbound, rules []kernel.SplitRule, members []int64, prior []kernel.SplitRule, old []int64, changedKernel bool) error {
	if changedKernel {
		prior = nil
	}
	pending, labels := expandedClassifications(row, rules, members, prior, old)
	if len(pending) == 0 {
		return nil
	}
	rev := h.routeRevision
	h.routePolicyMu.Unlock()
	err := h.runClassificationCheck(k, row, pending, labels)
	h.routePolicyMu.Lock()
	if rev != h.routeRevision {
		return repo.ErrPolicyChanged
	}
	return err
}

func (h *Handler) runClassificationCheck(k *model.NodeKernel, row model.NodeInbound, rules []kernel.SplitRule, labels []string) error {
	where := fmt.Sprintf("入口「%s」%s", row.Name, strings.Join(labels, "，"))
	if k.KernelType == kernel.TypeXray {
		for _, rule := range rules {
			for _, site := range rule.Geosite {
				if _, attr, found := strings.Cut(site, "@!"); found {
					return fmt.Errorf("%s，Xray 会把 @!%s 当作名为 !%s 的属性，无法排除 %s。请改用明确的分类或优先规则", where, attr, attr, attr)
				}
			}
		}
	}
	if k.KernelType == kernel.TypeSingbox && slices.ContainsFunc(rules, func(r kernel.SplitRule) bool { return slices.Contains(r.GeoIP, "private") }) {
		return fmt.Errorf("%s，sing-box 没有等价的 geoip:private，请限定入口或确认展开网段快照", where)
	}
	if k.KernelType != kernel.TypeSingbox && k.KernelType != kernel.TypeXray {
		return fmt.Errorf("%s，此内核不支持分类", where)
	}
	// Compile the candidate fragments with a loopback-only listener so
	// neither credentials nor certificate and DNS settings enter the check.
	opts := kernelCaps(effectiveKernelVersion(k))
	if enabled, proxy := h.getGithubProxyConfig(); enabled {
		opts.RuleSetMirror = proxy
	}
	in := kernel.Inbound{
		ID: max(row.ID, 1), Listen: "127.0.0.1", Port: 1080, Protocol: kernel.ProtocolVLESS,
		Settings:  kernel.Settings{UUID: "00000000-0000-4000-8000-000000000001"},
		Transport: kernel.Transport{Type: kernel.TransportTCP}, Security: kernel.Security{Type: kernel.SecurityNone},
		Split: rules,
	}
	rendered, err := kernel.RenderWith(k.KernelType, []kernel.Inbound{in}, opts)
	if err != nil {
		return fmt.Errorf("%s，%w", where, err)
	}
	info, _ := kernel.Lookup(k.KernelType)
	download, err := kernel.ResolveDownload(info, k.Version, opts.RuleSetMirror)
	if err != nil {
		return fmt.Errorf("%s，%w", where, err)
	}
	version := k.Version
	if version == "" {
		version = "latest"
	}
	result, err := h.sendNodeCommandWithTimeout(k.NodeID, "KernelCheck", map[string]interface{}{
		"type": k.KernelType, "version": version, "download": download, "config": json.RawMessage(rendered.Files[0].Content),
	}, 80*time.Second, false, false)
	if err == nil && result.Data["checked"] == true {
		return nil
	}
	if err == nil || strings.Contains(err.Error(), "未知命令") || strings.Contains(strings.ToLower(err.Error()), "unknown command") {
		err = errors.New("服务器不支持分类检查，请先升级 Agent")
	}
	return fmt.Errorf("%s 未通过检查，%w", where, err)
}

// Offline restores are allowed, but must not push unverified rule sets on
// reconnect. Resolve the current scopes again in case a rule was revoked.
func (h *Handler) checkRestoredClassifications(k *model.NodeKernel) error {
	c, err := h.loadSubContext()
	if err != nil {
		return err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return err
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return err
	}
	for _, row := range c.rows {
		if row.KernelID != k.ID {
			continue
		}
		var pending []kernel.SplitRule
		var labels []string
		if row.Enabled == 1 {
			pending, labels = expandedClassifications(row, rowSplitRules(row), []int64{0}, nil, nil)
		}
		for _, p := range policies {
			rules, refs := expandedClassifications(row, policyRules(p), policyEntries(c, subs, p)[row.ID], nil, nil)
			if len(rules) > 0 {
				pending = append(pending, rules...)
				labels = append(labels, "策略「"+p.Name+"」"+strings.Join(refs, "，"))
			}
		}
		if len(pending) > 0 {
			if err := h.runClassificationCheck(k, row, pending, labels); err != nil {
				return err
			}
		}
	}
	return nil
}
