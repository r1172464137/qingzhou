package handler

import (
	"database/sql"
	"testing"
	"time"

	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func TestRestoreReachesConnectedServers(t *testing.T) {
	a := newCleanupAgent(t)
	h := a.h
	for _, row := range []any{
		&model.Node{ID: 2, Name: "absent", Secret: "absent", ServerIP: "127.0.0.2", Port: "30000", Status: 1},
		&model.Tunnel{ID: 4, Name: "tunnel", Type: 1, TrafficRatio: 1, Status: 1},
		&model.ChainTunnel{TunnelID: 4, ChainType: "1", NodeID: 1},
		&model.Forward{ID: 7, UserID: 1, UserName: "admin_user", Name: "rule", TunnelID: 4, RemoteAddr: "192.0.2.9:80", Strategy: "fifo", Status: 1},
		&model.ForwardPort{ForwardID: 7, NodeID: 1, Port: 30000, InIP: sql.NullString{String: "127.0.0.1", Valid: true}},
	} {
		if err := h.repo.DB().Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := h.repo.UpdateNodeStatus(1, 0); err != nil {
		t.Fatal(err)
	}
	status := func(id int64) int {
		return mustQueryInt(t, h.repo, "SELECT status FROM node WHERE id = ?", id)
	}
	backup := &repo.BackupData{Nodes: []model.NodeBackup{{ID: 1}, {ID: 2, Status: 1}}}
	h.reconcileAfterImport(&repo.ImportResult{NodesImported: 2, ForwardsImported: 1}, backup)
	if status(1) != 1 || status(2) != 0 {
		t.Fatalf("connected server has status %d, the other %d", status(1), status(2))
	}
	waitForCondition(t, 3*time.Second, func() bool { return len(a.commandsOfType("UpdateService")) > 0 }, "the restored rule reaches the server")

	// The backup of another panel has a different server under this number.
	if err := h.repo.DB().Model(&model.Node{ID: 1}).Update("secret", "another machine").Error; err != nil {
		t.Fatal(err)
	}
	h.checkRestoredServers(backup.Nodes)
	if status(1) != 0 {
		t.Error("the agent of another server counts as the restored one")
	}
	waitForCondition(t, 3*time.Second, func() bool { return !h.wsServer.IsNodeOnline(1) }, "the other server is disconnected")
}
