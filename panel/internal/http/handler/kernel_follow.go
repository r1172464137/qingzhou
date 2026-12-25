package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"go-backend/internal/store/model"
)

// A server judges a configuration before it uses it: a port may belong to
// another program. When it refuses, it goes on with the one it has.
type refusedError struct {
	error
	// reason is what the server objects to.
	reason string
	server string // its name, where several were asked
}

// failedThere is an error that is the server's own answer. After any other
// nobody knows whether the server has done something.
type failedThere struct{ error }

func (e *failedThere) Unwrap() error { return e.error }

const (
	refusedUntouched = "仍在运行原来的配置: " // found out beforehand
	refusedRestored  = "已恢复上一次的配置: " // found out by a failed start
	kernelDown       = "内核启动失败: "    // and there was nothing to go back to
)

// refusedBy recognises the answer of a server that refuses a configuration.
func refusedBy(err error) *refusedError {
	for _, mark := range []string{refusedUntouched, refusedRestored} {
		if _, reason, ok := strings.Cut(err.Error(), mark); ok {
			return &refusedError{error: err, reason: reason}
		}
	}
	return nil
}

// nodeEdit is a stored change of a node, to take back when its server refuses
// it. before is nil for a new node.
type nodeEdit struct {
	id      int64
	changed int64 // the time of the change; a later one stays
	before  *model.NodeInbound
}

// undoRefused goes back to what a server still runs, if err says that it
// refused. Kept in the panel, the change would block every later one on that
// server, and members would be given a port nobody listens on. It returns the
// server's objection, "" when nothing was taken back.
func (h *Handler) undoRefused(kernelID int64, err error, edits ...nodeEdit) string {
	var refused *refusedError
	if !errors.As(err, &refused) {
		return ""
	}
	finish := h.beginRouteEdit()
	defer finish()
	for _, e := range edits {
		row, err := h.repo.GetNodeInbound(e.id)
		if err != nil || row == nil || row.UpdatedTime != e.changed {
			return ""
		}
	}
	for _, e := range edits {
		var err error
		if e.before == nil {
			err = h.repo.DeleteNodeInbound(e.id)
		} else {
			err = h.repo.SaveNodeInbound(e.before)
		}
		if err != nil {
			log.Printf("refused node change not taken back inbound_id=%d err=%v", e.id, err)
			return ""
		}
	}
	finish()
	h.syncPolicyWhitelists()
	if err := h.applyKernel(kernelID, false); err != nil {
		log.Printf("kernel apply after a refusal failed kernel_id=%d err=%v", kernelID, err)
	}
	return refused.reason
}

// undoPolicies is undoRefused for policies, whose rules go to every server
// with an entry of their members.
func (h *Handler) undoPolicies(err error, c policyChange) string {
	var refused *refusedError
	if !errors.As(err, &refused) {
		return ""
	}
	finish := h.beginRouteEdit()
	err = h.repo.RestoreRoutePolicies(c.saved, c.before)
	finish()
	if err != nil {
		log.Printf("refused policy change not taken back: %v", err)
		return ""
	}
	if err := h.applyKernelsForInboundsWith(c.entries, kernelApplyOptions{retryRoute: true, quiet: true}); err != nil {
		log.Printf("apply after a refused policy change failed: %v", err)
	}
	for _, id := range c.targets {
		h.applyWhitelistedTarget(id)
	}
	return "服务器「" + refused.server + "」不接受：" + refused.reason
}

// applyFollowers passes a change of a kernel's nodes on to whatever dials
// them: the relays in front of them, and the servers that use them as an
// exit. It comes after their own server has the change; before that, or when
// it refuses, everybody goes on with what works.
func (h *Handler) applyFollowers(kernelID int64) []string {
	rows, err := h.repo.ListNodeInboundsByKernel(kernelID)
	if err != nil {
		return []string{err.Error()}
	}
	var warnings []string
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
		warnings = append(warnings, h.retargetRelays(&rows[i])...)
	}
	return append(warnings, h.applyChainReferrers(ids...)...)
}

// followLater is applyFollowers for changes that reach a server by themselves.
func (h *Handler) followLater(kernelID int64) {
	for _, w := range h.applyFollowers(kernelID) {
		log.Printf("follow-up of a node change failed kernel_id=%d: %s", kernelID, w)
	}
}

// followRelays runs a change of tunnels, forward rules or servers and then
// brings the nodes behind relay lines up to date: the target of a line that
// now ends somewhere else, and the servers a node lets in. It compares before
// and after, so changes that concern no line cost two look-ups.
func (h *Handler) followRelays(change http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		before := h.relayPaths()
		change(w, r)
		after := h.relayPaths()
		for id := range before {
			if after[id] == before[id] {
				delete(after, id)
			} else if _, ok := after[id]; !ok {
				after[id] = "" // its last line has gone
			}
		}
		for id := range after {
			row, err := h.repo.GetNodeInbound(id)
			if err != nil || row == nil {
				continue
			}
			for _, problem := range h.retargetRelays(row) {
				log.Printf("relay target not updated inbound_id=%d: %s", id, problem)
			}
			h.refreshInboundWhitelist(id)
		}
	}
}

// relayPaths describes for each node with relays which servers connect to it.
func (h *Handler) relayPaths() map[int64]string {
	relays, err := h.repo.ListInboundRelays(0)
	if err != nil {
		log.Printf("relay lookup failed: %v", err)
		return nil
	}
	paths := map[int64]string{}
	for _, rel := range relays {
		ids, err := h.relayDialerNodeIDs(rel.TunnelID, rel.TunnelType)
		if err != nil {
			log.Printf("relay servers lookup failed relay_id=%d err=%v", rel.ID, err)
		}
		slices.Sort(ids)
		paths[rel.InboundID] += fmt.Sprint(rel.ID, rel.ForwardExists, rel.TunnelID, rel.TunnelType, ids, ";")
	}
	return paths
}
