package handler

import (
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"go-backend/internal/http/client"
	runtimenft "go-backend/internal/runtime/nftables"
)

// The rules that enter on a shared server run on the server of another panel.
// That one counts them, and gives the totals along when it is asked about the
// share.

type sharedServiceKey struct {
	shareID int64
	name    string // as the other panel calls it
}

// shareTotals is what the services of a share have carried so far.
func (h *Handler) shareTotals(shareID int64) []client.SharedService {
	rows, err := h.repo.ListPeerShareTraffic(shareID)
	if err != nil {
		log.Printf("traffic of a share not read share_id=%d err=%v", shareID, err)
		return nil
	}
	services := make([]client.SharedService, 0, len(rows))
	for _, row := range rows {
		services = append(services, client.SharedService{Name: row.Service, Since: row.CreatedTime, In: row.InFlow, Out: row.OutFlow})
	}
	return services
}

// startSharedTraffic makes the totals of a rule count from its first byte.
// Otherwise the first ones that come are taken for the beginning, as they have
// to be after a restore from a backup.
func (h *Handler) startSharedTraffic(forwardID int64) {
	ports, err := h.repo.ListForwardPorts(forwardID)
	if err != nil {
		return
	}
	for _, port := range ports {
		if node, err := h.getNodeRecord(port.NodeID); err != nil || node.IsRemote != 1 {
			continue
		}
		if err := h.repo.StartForwardCounters(port.NodeID, []int64{forwardID}, "share:", time.Now().UnixMilli()); err != nil {
			log.Printf("traffic of a rule on a shared server not started forward_id=%d err=%v", forwardID, err)
		}
	}
}

// countSharedTraffic credits the rules on a shared server with what they have
// carried since the last time.
func (h *Handler) countSharedTraffic(nodeID int64, services []client.SharedService, now time.Time) {
	if len(services) == 0 {
		return
	}
	rules, err := h.repo.ListForwardIDsByNode(nodeID)
	if err != nil {
		log.Printf("rules of a shared server not read node_id=%d err=%v", nodeID, err)
		return
	}
	var samples []runtimenft.CounterSample
	since := make(map[int64]int64) // TCP and UDP of a rule are two services
	for _, service := range services {
		forwardID, _, _, ok := parseFlowServiceIDs(service.Name)
		if !ok || service.In < 0 || service.Out < 0 || !slices.Contains(rules, forwardID) {
			continue
		}
		protocol := "tcp"
		if strings.HasSuffix(service.Name, "_udp") {
			protocol = "udp"
		}
		samples = append(samples,
			runtimenft.CounterSample{ForwardID: forwardID, Protocol: protocol, Direction: runtimenft.CounterDirectionToTarget, Bytes: uint64(service.In)},
			runtimenft.CounterSample{ForwardID: forwardID, Protocol: protocol, Direction: runtimenft.CounterDirectionFromTarget, Bytes: uint64(service.Out)})
		if since[forwardID] == 0 {
			since[forwardID] = math.MaxInt64
		}
		since[forwardID] = min(since[forwardID], service.Since)
	}
	if len(samples) == 0 {
		return
	}
	generations := make(map[int64]string, len(since))
	for id, start := range since {
		generations[id] = fmt.Sprintf("share:%d", start)
	}
	sequence, err := h.repo.NextCounterSnapshot(nodeID, "share")
	if err != nil {
		log.Printf("counter sequence failed: %v", err)
		return
	}
	h.accountForwardCounterSamplesOrdered(nodeID, samples, generations, now, "share", sequence, "")
}
