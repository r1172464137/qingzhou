package handler

import (
	"context"
	"slices"
	"sync"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// Whether an exit runs says nothing about the way to it: that may lead over a
// private network which is down, or the exit may admit only some addresses.
// So every server that sends traffic to an exit tries to reach it, like the
// legs of relay lines.

// exitUse is an exit as a node or a policy uses it.
type exitUse struct {
	policy bool
	user   int64 // the node or the policy
	exit   int64
}

type exitReachStore struct {
	mu sync.RWMutex
	// blocked lists for each use the servers that did not get through in the
	// last round, "" when all did.
	blocked map[exitUse][]string
}

func (s *exitReachStore) get(use exitUse) (servers []string, tried bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	servers, tried = s.blocked[use]
	return servers, tried
}

var exitProbeRetry = 10 * time.Second

// exitPath is what one server dials to reach an exit.
type exitPath struct{ server, exit int64 }

// exitUses finds the servers behind every use of an exit.
func (h *Handler) exitUses() (map[exitUse][]int64, map[int64]*model.NodeInbound, error) {
	c, err := h.loadSubContext()
	if err != nil {
		return nil, nil, err
	}
	policies, err := h.repo.ListRoutePolicies()
	if err != nil {
		return nil, nil, err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return nil, nil, err
	}
	rows := indexInbounds(c.rows)
	uses := map[exitUse][]int64{}
	add := func(use exitUse, server int64) {
		if !slices.Contains(uses[use], server) {
			uses[use] = append(uses[use], server)
		}
	}
	for _, row := range c.rows {
		if row.Enabled != 1 || isExternalInbound(&row) {
			continue
		}
		for _, exit := range outboundTargets(row) {
			add(exitUse{user: row.ID, exit: exit}, row.NodeID)
		}
	}
	for _, p := range policies {
		targets := outboundTargets(policyRoute(model.NodeInbound{}, p))
		if len(targets) == 0 {
			continue
		}
		for entry := range policyEntries(c, subs, p) {
			for _, exit := range targets {
				if row := rows[entry]; row != nil && entry != exit {
					add(exitUse{policy: true, user: p.ID, exit: exit}, row.NodeID)
				}
			}
		}
	}
	return uses, rows, nil
}

// probeExits measures all of them. What cannot be measured counts as fine: a
// server that is offline shows as that, and an exit on UDP does not answer.
func (h *Handler) probeExits(ctx context.Context) error {
	uses, rows, err := h.exitUses()
	if err != nil {
		return err
	}
	tried := map[exitPath]*bool{}
	var wg sync.WaitGroup
	sem := make(chan struct{}, latencyParallel)
	cache := map[int64]*nodeRecord{}
	for use, servers := range uses {
		exit := rows[use.exit]
		if exit == nil || exit.Enabled != 1 || (kernel.Inbound{Protocol: exit.Protocol}).Network() == "udp" {
			continue
		}
		for _, server := range servers {
			path := exitPath{server, use.exit}
			if tried[path] != nil || ctx.Err() != nil {
				continue
			}
			node, err := h.cachedNode(cache, server)
			if err != nil || node.IsRemote == 1 || node.Status != 1 {
				continue
			}
			through := new(bool)
			tried[path] = through
			endpoint, err := h.chainEndpoint(exit, server)
			if err != nil {
				continue // it has no address this server could use
			}
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				for again := range 2 {
					if again > 0 {
						time.Sleep(exitProbeRetry) // a short break is no fault
					}
					data, err := nodeLatencyPing(h, server, endpoint.Host, endpoint.Port)
					if *through = err != nil || latencyPointFrom(latencyTarget{}, data, err).OK; *through {
						return
					}
				}
			}()
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	blocked := map[exitUse][]string{}
	for use, servers := range uses {
		for _, server := range servers {
			through := tried[exitPath{server, use.exit}]
			if through == nil {
				continue
			}
			if blocked[use] == nil {
				blocked[use] = []string{}
			}
			if !*through {
				name := "服务器"
				if node, _ := h.cachedNode(cache, server); node != nil {
					name = node.Name
				}
				blocked[use] = append(blocked[use], name)
			}
		}
		slices.Sort(blocked[use])
	}
	h.exitReach.mu.Lock()
	h.exitReach.blocked = blocked
	h.exitReach.mu.Unlock()
	return nil
}
