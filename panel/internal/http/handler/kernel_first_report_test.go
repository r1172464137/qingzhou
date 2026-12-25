package handler

import (
	"sync/atomic"
	"testing"

	"go-backend/internal/store/model"
	"go-backend/internal/ws"
)

func TestCountersFromBeforeTheServerCameAreNotBooked(t *testing.T) {
	var kernels, users, counters atomic.Value
	a := newCleanupAgentWithReply(t, func(c cleanupAgentCommand) ws.CommandResult {
		if c.Type != "KernelStatus" {
			return ws.CommandResult{Success: true}
		}
		return ws.CommandResult{Success: true, Data: map[string]interface{}{
			"kernels": kernels.Load(), "users": users.Load(), "counters": counters.Load(), "epoch": "e1", "nftAvailable": true,
		}}
	})
	h := a.h
	report := func(server int64, running []string, member, node int64) {
		t.Helper()
		list := []map[string]interface{}{}
		for _, k := range running {
			list = append(list, map[string]interface{}{"type": k, "running": true})
		}
		kernels.Store(list)
		if member == 0 {
			users.Store([]map[string]interface{}{})
			counters.Store([]map[string]interface{}{})
		} else {
			users.Store([]map[string]interface{}{{"id": 1, "dir": "down", "bytes": member}, {"id": 40, "dir": "down", "bytes": member}})
			counters.Store([]map[string]interface{}{{"inboundId": 1, "proto": "tcp", "dir": "out", "bytes": node}, {"inboundId": 2, "proto": "tcp", "dir": "out", "bytes": node}})
		}
		h.pollNodeKernels(server, true)
	}
	check := func(member, first, second int) {
		t.Helper()
		for query, want := range map[string]int{
			"SELECT download_bytes FROM subscription WHERE id = 1": member,
			"SELECT download_bytes FROM node_inbound WHERE id = 1": first,
			"SELECT download_bytes FROM node_inbound WHERE id = 2": second,
		} {
			if got := mustQueryInt(t, h.repo, query); got != want {
				t.Errorf("%s: %d, want %d", query, got, want)
			}
		}
	}
	// Node 1 belongs to another server, node 2 to the one that reports.
	for id, server := range map[int64]int64{1: 9, 2: 1} {
		if err := h.repo.CreateNodeInbound(&model.NodeInbound{ID: id, NodeID: server, Name: "n", Protocol: "vless", Port: 443, Enabled: 1}); err != nil {
			t.Fatal(err)
		}
	}

	// It comes from another panel. While its kernel starts it has no counters yet.
	report(1, []string{"xray"}, 0, 0)
	report(1, []string{"xray"}, 700, 900)
	check(0, 0, 0)
	report(1, nil, 705, 906)
	check(5, 0, 6)
	// Number 40 was a member of the other panel; now it is one of this panel.
	s := &model.Subscription{ID: 40, Name: "new", Kind: model.SubscriptionShare, Token: "new", Enabled: 1}
	if err := h.repo.DB().Create(s).Error; err != nil {
		t.Fatal(err)
	}
	report(1, nil, 708, 906)
	check(8, 0, 6)
	if got := mustQueryInt(t, h.repo, "SELECT download_bytes FROM subscription WHERE id = 40"); got != 3 {
		t.Errorf("the new member starts with %d", got)
	}
}

// A new server has nothing to report when it connects, so its first minute counts.
func TestFirstMinuteOfANewServerIsBooked(t *testing.T) {
	var users atomic.Value
	users.Store([]map[string]interface{}{})
	a := newCleanupAgentWithReply(t, func(c cleanupAgentCommand) ws.CommandResult {
		return ws.CommandResult{Success: true, Data: map[string]interface{}{"kernels": []string{}, "users": users.Load(), "epoch": "e1", "nftAvailable": true}}
	})
	a.h.pollNodeKernels(1, true)
	users.Store([]map[string]interface{}{{"id": 1, "dir": "up", "bytes": 50}})
	a.h.pollNodeKernels(1, true)
	if got := mustQueryInt(t, a.h.repo, "SELECT upload_bytes FROM subscription WHERE id = 1"); got != 50 {
		t.Errorf("booked %d, want 50", got)
	}
}
