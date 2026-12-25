package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-backend/internal/store/model"
)

// realm sends each connection to the next of a rule's targets, whether that one
// is up or not. So the panel lets the entry server try them, and leaves out of
// realm's configuration what does not answer while another target does.
//
// A change restarts realm, which ends the connections of all its rules on that
// server. Therefore one lost packet changes nothing, and a target has to stay
// up for a while before it is used again.
const (
	realmTargetsKey     = "realm_targets_down"
	realmTargetInterval = 10 * time.Second
	realmTargetTimeout  = 3 * time.Second
	realmTargetFails    = 2
	realmTargetAnswers  = 4
)

type realmTargets struct {
	mu     sync.Mutex
	loaded bool
	down   map[string]bool // by server and target, kept over a restart of the panel
	streak map[string]int  // answers in a row that say otherwise
}

func realmTargetKey(nodeID int64, target string) string {
	return fmt.Sprintf("%d %s", nodeID, target)
}

func (h *Handler) loadRealmTargetsLocked() {
	t := &h.realmTargets
	if t.loaded {
		return
	}
	t.down, t.streak = map[string]bool{}, map[string]int{}
	cfg, err := h.repo.GetConfigsByNames([]string{realmTargetsKey})
	if err != nil {
		return
	}
	var down []string
	_ = json.Unmarshal([]byte(cfg[realmTargetsKey]), &down)
	for _, key := range down {
		t.down[key] = true
	}
	t.loaded = true
}

// realmTargetsInUse leaves out the targets a server cannot reach, unless it
// reaches none.
func (h *Handler) realmTargetsInUse(nodeID int64, targets []string) []string {
	if len(targets) < 2 {
		return targets
	}
	h.realmTargets.mu.Lock()
	defer h.realmTargets.mu.Unlock()
	h.loadRealmTargetsLocked()
	up := slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return h.realmTargets.down[realmTargetKey(nodeID, target)] })
	if len(up) == 0 {
		return targets
	}
	return up
}

func (h *Handler) runRealmTargetLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(realmTargetInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.checkRealmTargets()
		}
	}
}

// checkRealmTargets tries the targets of all realm rules that have several.
func (h *Handler) checkRealmTargets() {
	kernels, err := h.repo.ListNodeKernels(0)
	if err != nil {
		log.Printf("realm targets: %v", err)
		return
	}
	var wg sync.WaitGroup
	for _, k := range kernels {
		if k.KernelType != "realm" || k.Enabled != 1 || !h.wsServer.IsNodeOnline(k.NodeID) {
			continue
		}
		forwards, err := h.repo.ListRealmForwardsByNode(k.NodeID)
		if err != nil {
			log.Printf("realm targets: %v", err)
			continue
		}
		if targets := balancedTargets(forwards); len(targets) > 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				h.checkRealmTargetsOf(k.NodeID, targets)
			}()
		}
	}
	wg.Wait()
}

func balancedTargets(forwards []model.ForwardRecord) []string {
	var all []string
	for _, f := range forwards {
		if targets := splitRemoteTargets(f.RemoteAddr); f.Status == 1 && len(targets) > 1 {
			all = append(all, targets...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func (h *Handler) checkRealmTargetsOf(nodeID int64, targets []string) {
	answers := make([]*bool, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers[i] = h.tryRealmTarget(nodeID, target)
		}()
	}
	wg.Wait()

	t := &h.realmTargets
	t.mu.Lock()
	h.loadRealmTargetsLocked()
	var changed []string
	for i, target := range targets {
		key := realmTargetKey(nodeID, target)
		if answers[i] == nil {
			continue
		}
		if *answers[i] != t.down[key] { // as it was
			delete(t.streak, key)
			continue
		}
		t.streak[key]++
		if t.down[key] && t.streak[key] >= realmTargetAnswers || !t.down[key] && t.streak[key] >= realmTargetFails {
			delete(t.streak, key)
			if t.down[key] = !t.down[key]; !t.down[key] {
				delete(t.down, key)
			}
			changed = append(changed, target)
		}
	}
	// Targets that no rule has any more are forgotten.
	for key := range t.down {
		if target, here := strings.CutPrefix(key, fmt.Sprintf("%d ", nodeID)); here && !slices.Contains(targets, target) {
			delete(t.down, key)
		}
	}
	if len(changed) > 0 {
		down := make([]string, 0, len(t.down))
		for key := range t.down {
			down = append(down, key)
		}
		slices.Sort(down)
		value, _ := json.Marshal(down)
		if err := h.repo.UpsertConfig(realmTargetsKey, string(value), time.Now().UnixMilli()); err != nil {
			log.Printf("realm targets not stored: %v", err)
		}
	}
	t.mu.Unlock()

	if len(changed) > 0 {
		log.Printf("realm targets up or down node_id=%d targets=%s", nodeID, strings.Join(changed, ","))
		if _, err := h.syncRealmNodes([]int64{nodeID}, nil); err != nil {
			log.Printf("realm not set up without a target that is down node_id=%d err=%v", nodeID, err)
		}
	}
}

// tryRealmTarget: nil when the server gave no answer.
func (h *Handler) tryRealmTarget(nodeID int64, target string) *bool {
	host, rawPort, err := net.SplitHostPort(target)
	if err != nil {
		return nil
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		return nil
	}
	data, err := h.tcpPingViaNode(nodeID, host, port, diagnosisExecOptions{commandTimeout: 2 * realmTargetTimeout, pingTimeoutMS: int(realmTargetTimeout / time.Millisecond), pingCount: 1})
	if err != nil {
		return nil
	}
	answered, known := data["success"].(bool)
	if !known {
		return nil
	}
	return &answered
}
