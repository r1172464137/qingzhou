package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go-backend/internal/http/client"
	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func (h *Handler) tunnelCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	// No billing any more: every tunnel counts both directions, byte for byte.
	flow, trafficRatio := int64(tunnelFlowBothDirections), 1.0
	if err := validateTunnelConnectIPConstraints(req); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	name := asString(req["name"])
	if err := h.checkNewTunnelName(name); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	typeVal := asInt(req["type"], 1)
	status := asInt(req["status"], 1)
	entryAddress, err := parseEntryAddress(asString(req["inIp"]))
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	ipPreference := asString(req["ipPreference"])
	probeTarget, probeTargetConfigured, err := parseTunnelProbeTargetFromRequest(req)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	probeTargetHost := ""
	probeTargetPort := 0
	if probeTargetConfigured {
		probeTargetHost = probeTarget.Host
		probeTargetPort = probeTarget.Port
	}
	now := time.Now().UnixMilli()
	inx := h.repo.NextIndex("tunnel")
	localDomain := h.federationLocalDomain()

	tx := h.repo.BeginTx()
	if tx.Error != nil {
		response.WriteJSON(w, response.Err(-2, tx.Error.Error()))
		return
	}
	defer func() { tx.Rollback() }()

	runtimeState, err := h.prepareTunnelCreateState(tx, req, typeVal, 0)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	runtimeState.IPPreference = ipPreference
	entryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, inNode := range runtimeState.InNodes {
		if inNode.NodeID > 0 {
			entryNodeIDs = append(entryNodeIDs, inNode.NodeID)
		}
	}
	engine, err := normalizeTunnelEngine(asString(req["engine"]))
	if err == nil && engine == tunnelEngineRealm {
		err = h.validateRealmTunnelTx(tx, typeVal, entryNodeIDs)
	}
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := validateTunnelRuntimeBeforeApply(runtimeState); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	// Other machines may take long to answer. A transaction would keep
	// everybody else from the database meanwhile: SQLite has one connection.
	tx.Rollback()
	if err := h.validateNftablesTunnelState(entryNodeIDs); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	if len(runtimeState.InNodes) > 0 {
		firstNodeID := runtimeState.InNodes[0].NodeID
		if first := runtimeState.Nodes[firstNodeID]; first != nil && first.IsRemote == 1 {
			fc := client.NewFederationClient()

			targetProto := "tcp"
			targetPort := 0
			targetAddr := ""

			if typeVal == 1 {
				if len(runtimeState.OutNodes) > 0 {
					outNode := runtimeState.OutNodes[0]
					outNodeRec := runtimeState.Nodes[outNode.NodeID]
					targetAddr = processServerAddress(outNodeRec.ServerIP)
					if outNode.Port > 0 {
						targetAddr = fmt.Sprintf("%s:%d", targetAddr, outNode.Port)
					}
				}
				if len(runtimeState.InNodes) > 0 {
					inNodesRaw := asMapSlice(req["inNodeId"])
					if len(inNodesRaw) > 0 {
						targetPort = asInt(inNodesRaw[0]["port"], 0)
						targetProto = defaultString(asString(inNodesRaw[0]["protocol"]), "tcp")
					}
				}

				if targetPort > 0 && targetAddr != "" {
					inNodeRec := runtimeState.Nodes[firstNodeID]
					if err := validateRemoteNodePort(inNodeRec, targetPort); err != nil {
						response.WriteJSON(w, response.ErrDefault(err.Error()))
						return
					}
					domainCfg, _ := h.repo.GetConfigByName("panel_domain")
					localDomain := ""
					if domainCfg != nil {
						localDomain = domainCfg.Value
					}
					_, err := fc.CreateTunnel(first.RemoteURL, first.RemoteToken, localDomain, targetProto, targetPort, targetAddr)
					if err != nil {
						response.WriteJSON(w, response.ErrDefault("在远程服务器上创建隧道失败："+err.Error()))
						return
					}
				}
			}
		}
	}

	tunnelProtocol := "tls"
	if len(runtimeState.InNodes) > 0 && strings.TrimSpace(runtimeState.InNodes[0].Protocol) != "" {
		tunnelProtocol = strings.TrimSpace(runtimeState.InNodes[0].Protocol)
	}
	tunnel := model.Tunnel{
		Name:            name,
		TrafficRatio:    trafficRatio,
		Type:            typeVal,
		Protocol:        tunnelProtocol,
		Flow:            flow,
		CreatedTime:     now,
		UpdatedTime:     now,
		Status:          status,
		Inx:             inx,
		IPPreference:    ipPreference,
		ProbeTargetHost: probeTargetHost,
		ProbeTargetPort: probeTargetPort,
		Engine:          engine,
		EntryAddress:    entryAddress,
	}
	if tx = h.repo.BeginTx(); tx.Error != nil {
		response.WriteJSON(w, response.Err(-2, tx.Error.Error()))
		return
	}
	if err := tx.Create(&tunnel).Error; err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	tunnelID := tunnel.ID
	runtimeState.TunnelID = tunnelID
	var federationBindings []repo.FederationTunnelBinding
	var federationReleaseRefs []federationRuntimeReleaseRef
	shared := runtimeState.usesSharedServers()
	undo := func(err error) error {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		if shared {
			err = errors.Join(err, h.repo.DeleteTunnelCascade(tunnelID))
		}
		return err
	}
	if shared {
		// Switched off until the other panels have set up their part.
		if err := h.repo.SetTunnelStatusTx(tx, tunnelID, 0); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		if err := tx.Commit().Error; err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		federationBindings, federationReleaseRefs, err = h.applyFederationRuntime(runtimeState, localDomain)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(undo(err).Error()))
			return
		}
		if tx = h.repo.BeginTx(); tx.Error != nil {
			response.WriteJSON(w, response.Err(-2, undo(tx.Error).Error()))
			return
		}
		if err := h.repo.SetTunnelStatusTx(tx, tunnelID, status); err != nil {
			response.WriteJSON(w, response.Err(-2, undo(err).Error()))
			return
		}
	}
	applyTunnelPortsToRequest(req, runtimeState)
	if err := h.replaceTunnelChainsTx(tx, tunnelID, req); err != nil {
		response.WriteJSON(w, response.Err(-2, undo(err).Error()))
		return
	}
	if err := h.repo.ReplaceFederationTunnelBindingsTx(tx, tunnelID, federationBindings); err != nil {
		response.WriteJSON(w, response.Err(-2, undo(err).Error()))
		return
	}
	if err := tx.Commit().Error; err != nil {
		response.WriteJSON(w, response.Err(-2, undo(err).Error()))
		return
	}
	if typeVal == 2 {
		createdChains, createdServices, applyErr := h.applyTunnelRuntime(runtimeState)
		if applyErr != nil {
			h.rollbackTunnelRuntime(createdChains, createdServices, tunnelID, tunnelProtocol)
			if cleanupErr := h.cleanupFederationRuntime(tunnelID); cleanupErr != nil {
				applyErr = errors.Join(applyErr, cleanupErr)
			} else {
				_ = h.deleteTunnelByID(tunnelID)
			}
			response.WriteJSON(w, response.ErrDefault(applyErr.Error()))
			return
		}
		writeSaved(w, missedServers(runtimeState, createdChains, createdServices))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

// parseEntryAddress reads what clients are to be given instead of the entry
// servers' own addresses: IPs and host names, separated by commas.
func parseEntryAddress(raw string) (string, error) {
	var hosts []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		host, ok := normalizeTunnelProbeTargetHost(part)
		if !ok {
			return "", fmt.Errorf("入口IP「%s」不是 IP 或域名，不要带协议和端口", part)
		}
		hosts = append(hosts, host)
	}
	return strings.Join(hosts, ","), nil
}

func (h *Handler) checkNewTunnelName(name string) error {
	if name == "" {
		return errors.New("隧道名称不能为空")
	}
	taken, err := h.repo.TunnelNameExists(name)
	if err == nil && taken {
		err = errors.New("隧道名称重复")
	}
	return err
}
