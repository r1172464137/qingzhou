package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/client"
	"go-backend/internal/store/repo"
)

// A shared server has two panels. The one it belongs to takes the lines off it
// when the share may no longer be used. The one that uses it has to notice
// when it may again, and set them up anew.

func peerShareUsable(share *repo.PeerShare, now time.Time) bool {
	return share != nil && peerShareProblem(share, now) == ""
}

// peerShareProblem is why a share may not be used, for the other panel, which
// says it to a person (client.Refusal).
func peerShareProblem(share *repo.PeerShare, now time.Time) string {
	switch {
	case share.IsActive != 1:
		return "Share is disabled"
	case share.ExpiryTime > 0 && share.ExpiryTime <= now.UnixMilli():
		return "Share expired"
	case isPeerShareFlowExceeded(share):
		return "Share traffic limit exceeded"
	default:
		return ""
	}
}

// stopUnusableShares takes the lines of expired shares off their servers. A
// used-up one is stopped at once, when its traffic is reported.
func (h *Handler) stopUnusableShares(now time.Time) {
	shares, err := h.repo.ListPeerShares()
	if err != nil {
		log.Printf("peer share lookup failed: %v", err)
		return
	}
	for i := range shares {
		if peerShareUsable(&shares[i], now) {
			continue
		}
		if err := h.stopShare(shares[i].ID); err != nil {
			log.Printf("lines of an unusable share not removed yet share_id=%d err=%v", shares[i].ID, err)
		}
	}
}

// stopShare takes the lines of a share that may not be used now off its server
// and notes the time for the other panel.
func (h *Handler) stopShare(shareID int64) error {
	active, err := h.repo.ListActivePeerShareRuntimesByShareID(shareID)
	if err != nil {
		return err
	}
	if len(active) > 0 {
		if err := h.repo.MarkPeerShareStopped(shareID, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return h.cleanupPeerShareRuntimes(shareID)
}

// shareRefused is the answer of a panel whose share may not be used now, for
// which it has removed the lines (see authPeer). Unlike a panel that cannot be
// reached, or an address that is not admitted.
func shareRefused(err error) bool {
	var refusal *client.Refusal
	return errors.As(err, &refusal) && refusal.Msg == "Share is inactive, expired, or over quota"
}

// followSharedServers asks other panels about the servers they share with this
// one: whether they are up, the ports that may be used, and whether the lines
// have to be set up again.
func (h *Handler) followSharedServers() {
	nodes, err := h.repo.ListRemoteNodes()
	if err != nil {
		log.Printf("shared server lookup failed: %v", err)
		return
	}
	if len(nodes) == 0 {
		return
	}
	domain, fc := h.federationLocalDomain(), client.NewFederationClientWithTimeout(5*time.Second)
	var wg sync.WaitGroup
	for _, node := range nodes {
		url, token := strings.TrimSpace(node.RemoteURL.String), strings.TrimSpace(node.RemoteToken.String)
		if url == "" || token == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := fc.Connect(url, token, domain)
			h.sharedOnline.Store(node.ID, err == nil && info.Status == 1)
			if err != nil {
				if shareRefused(err) {
					h.sharedRefused.Store(node.ID, true)
				}
				return
			}
			h.rememberShare(node, info, shareStopped(node))
			h.countSharedTraffic(node.ID, info.Services, time.Now())
			if info.Status != 1 {
				return // Nothing can be set up there yet; what runs stays.
			}
			// A stop that began and ended since the last look shows in the
			// time only, one by an older panel only while it lasts.
			_, refused := h.sharedRefused.LoadAndDelete(node.ID)
			if refused || info.StoppedTime != shareStopped(node) {
				h.retryLocalFailures(node.ID, h.redeployLocalNodeRuntime(node.ID))
				h.rememberShare(node, info, info.StoppedTime)
			}
		}()
	}
	wg.Wait()
}

// rememberShare saves what the other panel says. stopped is the last stop after
// which the lines were set up again.
func (h *Handler) rememberShare(node repo.RemoteNodeRow, info *client.RemoteNodeInfo, stopped int64) {
	config, _ := json.Marshal(shareConfig(info, stopped))
	if string(config) == node.RemoteConfig.String {
		return
	}
	if err := h.repo.UpdateRemoteNodeShare(node.ID, sharePorts(info), string(config)); err != nil {
		log.Printf("shared server not updated node_id=%d err=%v", node.ID, err)
	}
}

// shareConfig is what a shared server's row keeps about the share.
func shareConfig(info *client.RemoteNodeInfo, stopped int64) map[string]interface{} {
	return map[string]interface{}{
		"shareId":        info.ShareID,
		"maxBandwidth":   info.MaxBandwidth,
		"currentFlow":    info.CurrentFlow,
		"expiryTime":     info.ExpiryTime,
		"portRangeStart": info.PortRangeStart,
		"portRangeEnd":   info.PortRangeEnd,
		"stoppedTime":    stopped,
	}
}

func shareStopped(node repo.RemoteNodeRow) int64 {
	var config struct {
		StoppedTime int64 `json:"stoppedTime"`
	}
	_ = json.Unmarshal([]byte(node.RemoteConfig.String), &config)
	return config.StoppedTime
}

func sharePorts(info *client.RemoteNodeInfo) string {
	if info.PortRangeStart > 0 && info.PortRangeEnd >= info.PortRangeStart {
		return fmt.Sprintf("%d-%d", info.PortRangeStart, info.PortRangeEnd)
	}
	return "0"
}
