package handler

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func routeError(w http.ResponseWriter, err error) {
	if errors.Is(err, repo.ErrPolicyChanged) || errors.Is(err, repo.ErrSubscriptionChanged) {
		response.WriteJSON(w, response.Err(409, err.Error()))
		return
	}
	response.WriteJSON(w, response.ErrDefault(err.Error()))
}

// Keep policy, group and node changes serialized. A read-only check can let
// revocations through and compare the revision again before committing.
func (h *Handler) beginRouteEdit() func() {
	h.routePolicyMu.Lock()
	return sync.OnceFunc(func() {
		h.routeRevision++
		h.routePolicyMu.Unlock()
	})
}

func (h *Handler) checkRemoval(rows []model.NodeInbound) error {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	var uses []string
	for i := range rows {
		if msg := h.chainInUseMessage(&rows[i], ids...); msg != "" {
			uses = append(uses, msg)
		}
	}
	if len(uses) > 0 {
		return errors.New(strings.Join(uses, "。"))
	}
	return nil
}

func checkExitUse(row model.NodeInbound, callers []model.NodeInbound, policies []model.RoutePolicy) error {
	if msg := outboundUseMessage(row, callers, nil); msg != "" {
		return errors.New(msg)
	}
	for _, p := range policies {
		if p.OutboundID == row.ID {
			return fmt.Errorf("策略「%s」使用此默认出口，请先更换", p.Name)
		}
		for i, r := range policyRules(p) {
			if r.Action == kernel.SplitProxy && !r.Disabled && r.OutboundID == row.ID {
				return fmt.Errorf("策略「%s」第 %d 条正在使用此出口", p.Name, i+1)
			}
		}
	}
	return nil
}

// Stopping a kernel takes its own callers offline too. A rule that only
// selects one of its inbounds can keep that reference until restart.
func (h *Handler) checkKernelStop(kernelID int64) error {
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		return err
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return err
	}
	var remaining, stopping []model.NodeInbound
	for _, row := range rows {
		if row.KernelID != kernelID {
			remaining = append(remaining, row)
			continue
		}
		if row.Enabled == 1 {
			stopping = append(stopping, row)
		}
	}
	for _, row := range stopping {
		if err := checkExitUse(row, remaining, policies); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) validateTargetChange(row model.NodeInbound) error {
	for _, ref := range h.chainReferrers(row.ID) {
		k, err := h.repo.GetNodeKernel(ref.KernelID)
		if err != nil {
			return err
		}
		if k == nil {
			continue
		}
		via, err := h.chainEndpoint(&row, ref.NodeID)
		if err != nil {
			return err
		}
		if err := kernel.ValidateOutboundIPServer(ref.OutboundIPStrategy, via.Host); err != nil {
			return err
		}
		if err := kernel.CheckChainWith(k.KernelType, via, kernelCaps(effectiveKernelVersion(k))); err != nil {
			return fmt.Errorf("入口「%s」不能使用修改后的出口，%w", ref.Name, err)
		}
	}
	return nil
}

// Project the new row onto the same node groups used to render credentials.
// A temporary id lets an all-nodes group include an entry not inserted yet.
func (h *Handler) checkRouteRow(row model.NodeInbound, version *model.NodeKernel) error {
	c, err := h.loadSubContext()
	if err != nil {
		return err
	}
	prior := *c
	c.rows = slices.Clone(c.rows)
	var old model.NodeInbound
	if row.ID == 0 {
		row.ID = -1
		c.rows = append(c.rows, row)
	}
	for i, r := range prior.rows {
		if r.ID == row.ID {
			old = r
			c.rows[i] = row
			break
		}
	}
	in := kernel.Inbound{Protocol: row.Protocol}
	was := kernel.Inbound{Protocol: old.Protocol}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return err
	}
	if old.Enabled == 1 && row.Enabled != 1 {
		if err := checkExitUse(old, prior.rows, policies); err != nil {
			return err
		}
	}
	if old.ID != 0 && was.SupportsUsers() && !in.SupportsUsers() {
		if msg := h.chainInUseMessage(&old); msg != "" {
			return errors.New(msg)
		}
	}
	if old.ID != 0 && version == nil && (row.Protocol != old.Protocol || row.AcceptProxyProtocol != old.AcceptProxyProtocol || row.Listen != old.Listen || row.Settings != old.Settings || row.Transport != old.Transport || row.Security != old.Security || row.ShareHost != old.ShareHost || row.ShareAddressMode != old.ShareAddressMode || row.Extra != old.Extra || row.Port != old.Port) {
		if err := h.validateTargetChange(row); err != nil {
			return err
		}
	}
	changedRoute := !slices.Equal(outboundTargets(old), outboundTargets(row))
	if isExternalInbound(&row) || row.Enabled != 1 && version == nil && !changedRoute {
		return nil
	}
	k := version
	if k == nil {
		k, err = h.repo.GetNodeKernel(row.KernelID)
		if err != nil {
			return err
		}
	}
	if k == nil {
		return errors.New("入口内核不存在")
	}
	if version != nil {
		if err := h.validateChainFor(row, k.KernelType, effectiveKernelVersion(k)); err != nil {
			return err
		}
	}
	if row.Enabled == 1 {
		if err := h.checkExpandedClassifications(k, row, rowSplitRules(row), []int64{0}, rowSplitRules(old), []int64{0}, version != nil || old.Enabled != 1 || old.Protocol != row.Protocol); err != nil {
			return err
		}
	}
	if len(policies) == 0 {
		return nil
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return err
	}
	for _, p := range policies {
		after := policyEntries(c, subs, p)
		before := policyEntries(&prior, subs, p)
		explicit := slices.ContainsFunc(policyRules(p), func(r kernel.SplitRule) bool { return slices.Contains(r.InboundIDs, row.ID) })
		if len(after[row.ID]) == 0 && !explicit && !changedRoute {
			continue
		}
		if err := h.validatePolicyEntries(c, after, p, before, p, explicit || changedRoute, version); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) policyWhitelists() []int64 {
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return nil
	}
	var ids []int64
	for _, p := range policies {
		for _, id := range outboundTargets(policyRoute(model.NodeInbound{}, p)) {
			if slices.Contains(ids, id) {
				continue
			}
			row, err := h.repo.GetNodeInbound(id)
			if err == nil && row != nil && row.RelayWhitelist == 1 {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (h *Handler) syncPolicyWhitelists() []string {
	var warnings []string
	for _, id := range h.policyWhitelists() {
		warnings = append(warnings, h.applyWhitelistedTarget(id)...)
	}
	return warnings
}
