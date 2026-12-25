package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// Backup to a file and restore from it.

type backupExportRequest struct {
	Types []string `json:"types"`
}

func (h *Handler) backupExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req backupExportRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	var backup interface{}
	var err error

	if len(req.Types) == 0 {
		backup, err = h.repo.ExportAll()
	} else {
		backup, err = h.repo.ExportPartial(req.Types)
	}

	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	w.Header().Set("Content-Disposition", "attachment; filename=backup.json")
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(backup); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
}

type backupImportRequest struct {
	Types []string `json:"types"`
	repo.BackupData
}

func (h *Handler) backupImport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req backupImportRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	if len(req.Types) == 0 {
		response.WriteJSON(w, response.Err(500, "请选择要导入的数据类型"))
		return
	}

	if req.BackupData.Version == "" {
		response.WriteJSON(w, response.Err(500, "备份数据格式错误"))
		return
	}

	defer h.beginRouteEdit()()
	result, err := h.repo.Import(&req.BackupData, req.Types)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("导入失败: %v", err)))
		return
	}

	h.reconcileAfterImport(result, &req.BackupData)

	response.WriteJSON(w, response.OK(result))
}

// reconcileAfterImport brings the servers in line with what was restored. One
// that is not connected gets everything when it connects.
func (h *Handler) reconcileAfterImport(result *repo.ImportResult, backup *repo.BackupData) {
	if result.ConfigsImported > 0 {
		h.onStatusConfigChanged(statusPageEnabledKey)
	}
	if result.NodesImported > 0 {
		h.checkRestoredServers(backup.Nodes)
	}
	if result.TunnelsImported+result.ForwardsImported > 0 {
		go h.redeployConnectedServers()
	}
	// Restored kernels have no applied config.
	if result.InboundsImported == 0 && (backup.Inbounds == nil || len(backup.Inbounds.Kernels) == 0) {
		return
	}
	go func() {
		nodeIDs, err := h.repo.ListKernelNodeIDs()
		if err != nil {
			return
		}
		for _, nodeID := range nodeIDs {
			h.reconcileNodeKernels(nodeID)
		}
	}()
}

// checkRestoredServers records which of the restored servers are connected,
// and raises the alarm for one that was when the backup was made and does not
// come.
func (h *Handler) checkRestoredServers(nodes []model.NodeBackup) {
	for _, n := range nodes {
		node, err := h.repo.GetNodeByID(n.ID)
		if err != nil || node == nil || node.IsRemote == 1 || isNftablesForwardMode(node.ForwardMode) {
			continue // Without an agent here.
		}
		online, err := h.wsServer.SyncStatus(n.ID)
		if err != nil {
			log.Printf("restored server %d: %v", n.ID, err)
		} else if !online && n.Status == 1 {
			h.notifyNodeOffline(n.ID)
		}
	}
}

// redeployConnectedServers sets up the tunnels and rules again.
func (h *Handler) redeployConnectedServers() {
	nodes, err := h.repo.ListNodes()
	if err != nil {
		log.Printf("redeploy after restore: %v", err)
		return
	}
	for _, n := range nodes {
		if id := n["id"].(int64); n["isRemote"] == 1 || h.wsServer.IsNodeOnline(id) {
			h.retryLocalFailures(id, h.redeployLocalNodeRuntime(id))
		}
	}
	h.runNftablesStartupReconcile(context.Background())
}
