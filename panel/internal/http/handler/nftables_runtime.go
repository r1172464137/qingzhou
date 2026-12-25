package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/response"
	runtimenft "go-backend/internal/runtime/nftables"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type nftablesRuntimeManager interface {
	SetBlocked(context.Context, runtimenft.SSHConfig, int, bool) error
	Test(ctx context.Context, cfg runtimenft.SSHConfig) error
	Reconcile(ctx context.Context, cfg runtimenft.SSHConfig, plan runtimenft.NodePlan) (runtimenft.ApplyResult, error)
	Clear(ctx context.Context, cfg runtimenft.SSHConfig) error
	CollectCounters(ctx context.Context, cfg runtimenft.SSHConfig) ([]runtimenft.CounterSample, error)
	Connect(ctx context.Context, cfg runtimenft.SSHConfig, host string, port int) (float64, error)
}

// nftablesNodeState is what this process knows about a server in nftables mode.
type nftablesNodeState struct {
	sync.Mutex // whatever is done to the server is done one after the other
	// synced: the server has all its rules. Until then, and after something
	// went wrong, the next check gives them to it.
	synced     bool
	generation string // of these rules, "" when there are none
	lost       error  // why the last rule could not be taken off
	lostAt     time.Time
}

func (h *Handler) lockNftablesNode(nodeID int64) *nftablesNodeState {
	v, _ := h.nftablesNodeState.LoadOrStore(nodeID, &nftablesNodeState{})
	state := v.(*nftablesNodeState)
	state.Lock()
	return state
}

func isNftablesForwardMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), runtimenft.ModeNftables)
}

func (h *Handler) nodeUsesNftables(nodeID int64) (bool, error) {
	return h.nodeUsesNftablesTx(nil, nodeID)
}

func (h *Handler) nodeUsesNftablesTx(tx *gorm.DB, nodeID int64) (bool, error) {
	if h == nil || h.repo == nil {
		return false, errors.New("handler not initialized")
	}
	var (
		mode string
		err  error
	)
	if tx != nil {
		mode, err = h.repo.GetNodeForwardModeTx(tx, nodeID)
	} else {
		mode, err = h.repo.GetNodeForwardMode(nodeID)
	}
	if err != nil {
		return false, err
	}
	return isNftablesForwardMode(mode), nil
}

func (h *Handler) tunnelUsesNftables(tunnelID int64) (bool, []int64, error) {
	entryNodeIDs, err := h.tunnelEntryNodeIDs(tunnelID)
	if err != nil {
		return false, nil, err
	}
	for _, nodeID := range entryNodeIDs {
		ok, modeErr := h.nodeUsesNftables(nodeID)
		if modeErr != nil {
			return false, nil, modeErr
		}
		if ok {
			return true, entryNodeIDs, nil
		}
	}
	return false, entryNodeIDs, nil
}

func (h *Handler) validateNftablesForwardRequest(tunnel *tunnelRecord, remoteAddr string, entryNodeIDs []int64) error {
	if tunnel == nil {
		return errors.New("隧道不存在")
	}
	if tunnel.Type != 1 {
		return errors.New("nftables 服务器仅支持直连隧道")
	}
	if len(entryNodeIDs) != 1 {
		return errors.New("nftables 服务器仅支持单入口隧道")
	}
	target, err := runtimenft.ParseSingleTarget(remoteAddr)
	if err != nil {
		return err
	}
	if net.ParseIP(strings.Trim(strings.TrimSpace(target.Host), "[]")) == nil {
		return errors.New("nftables 服务器仅支持 IP 目标地址")
	}
	return nil
}

func sshConfigFromModel(cfg *model.NodeSSHConfig) (runtimenft.SSHConfig, error) {
	if cfg == nil {
		return runtimenft.SSHConfig{}, errors.New("服务器缺少 SSH 配置")
	}
	if strings.TrimSpace(cfg.Host) == "" || strings.TrimSpace(cfg.Username) == "" {
		return runtimenft.SSHConfig{}, errors.New("服务器 SSH 配置不完整")
	}
	return runtimenft.SSHConfig{
		Host:       strings.TrimSpace(cfg.Host),
		Port:       cfg.Port,
		Username:   strings.TrimSpace(cfg.Username),
		AuthType:   strings.TrimSpace(cfg.AuthType),
		Password:   cfg.Password.String,
		PrivateKey: cfg.PrivateKey.String,
		Passphrase: cfg.Passphrase.String,
		SudoMode:   strings.TrimSpace(cfg.SudoMode),
	}, nil
}

func (h *Handler) validateNftablesTunnelState(entryNodeIDs []int64) error {
	if h == nil || h.repo == nil {
		return errors.New("handler not initialized")
	}
	for _, nodeID := range entryNodeIDs {
		isNft, err := h.nodeUsesNftables(nodeID)
		if err != nil {
			return err
		}
		if !isNft {
			continue
		}
		cfg, err := h.repo.GetNodeSSHConfig(nodeID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("nftables 服务器缺少 SSH 配置")
			}
			return err
		}
		sshCfg, err := sshConfigFromModel(cfg)
		if err != nil {
			return err
		}
		if h.nftablesManager == nil {
			return errors.New("nftables manager not initialized")
		}
		if err := h.nftablesManager.Test(context.Background(), sshCfg); err != nil {
			return fmt.Errorf("nftables 服务器能力校验失败: %w", err)
		}
	}
	return nil
}

// nftablesChange is the rule because of which a server gets its rules again.
type nftablesChange struct {
	saved   int64
	deleted int64 // still in the database, until the server is without it
}

// buildNftablesNodePlan lists the rules that enter on a server.
func (h *Handler) buildNftablesNodePlan(nodeID int64, change nftablesChange) (runtimenft.NodePlan, error) {
	forwards, err := h.repo.ListNftablesForwardsByNode(nodeID)
	if err != nil {
		return runtimenft.NodePlan{}, err
	}
	plan := runtimenft.NodePlan{NodeID: nodeID, Rules: make([]runtimenft.Rule, 0, len(forwards)), Saved: change.saved}
	for i := range forwards {
		forward := &forwards[i]
		if forward.ID == change.deleted {
			continue
		}
		tunnel, err := h.getTunnelRecord(forward.TunnelID)
		if err != nil || tunnel == nil || tunnel.Status != 1 {
			continue
		}
		entryNodeIDs, err := h.tunnelEntryNodeIDs(forward.TunnelID)
		if err != nil {
			return runtimenft.NodePlan{}, err
		}
		if len(entryNodeIDs) != 1 || entryNodeIDs[0] != nodeID {
			continue
		}
		if h.validateNftablesForwardRequest(tunnel, forward.RemoteAddr, entryNodeIDs) != nil {
			continue // From before the server was in this mode. The others go on.
		}
		ports, err := h.listForwardPorts(forward.ID)
		if err != nil {
			return runtimenft.NodePlan{}, err
		}
		for _, fp := range ports {
			if fp.NodeID != nodeID {
				continue
			}
			target, err := runtimenft.ParseSingleTarget(forward.RemoteAddr)
			if err != nil {
				return runtimenft.NodePlan{}, err
			}
			plan.Rules = append(plan.Rules, runtimenft.Rule{
				ForwardID:  forward.ID,
				InPort:     fp.Port,
				BindIP:     strings.TrimSpace(fp.InIP),
				TargetHost: target.Host,
				TargetPort: target.Port,
				Protocols:  []string{"tcp", "udp"},
				Paused:     forward.Status != 1,
			})
		}
	}
	return plan, nil
}

func (h *Handler) syncNftablesNode(nodeID int64) error {
	state := h.lockNftablesNode(nodeID)
	defer state.Unlock()
	return h.syncNftablesNodeLocked(state, nodeID, nftablesChange{})
}

func (h *Handler) syncNftablesNodeLocked(state *nftablesNodeState, nodeID int64, change nftablesChange) error {
	state.synced = false
	sshCfg, err := h.loadNftablesSSHConfig(nodeID)
	if err != nil {
		return err
	}
	plan, err := h.buildNftablesNodePlan(nodeID, change)
	if err != nil {
		return err
	}
	forwardIDs := make([]int64, 0, len(plan.Rules))
	for _, rule := range plan.Rules {
		forwardIDs = append(forwardIDs, rule.ForwardID)
	}
	if len(plan.Rules) > 0 {
		plan.Generation = uuid.NewString()
	}
	// The counters begin again with the new table.
	now := time.Now()
	if _, err := h.collectNftablesNodeTraffic(nodeID, sshCfg, now); err != nil {
		return err
	}
	if err := h.repo.StartForwardCounters(nodeID, forwardIDs, "nft:", now.UnixMilli()); err != nil {
		return err
	}
	result, err := h.nftablesManager.Reconcile(context.Background(), sshCfg, plan)
	if err != nil {
		return err // The server goes on with the rules it had.
	}
	for _, rule := range plan.Rules {
		hash := result.Hashes[rule.ForwardID]
		_ = h.repo.UpsertNftRuleBinding(modelToRuleBindingInput(nodeID, rule, hash), now.UnixMilli())
	}
	_ = h.repo.KeepNftRuleBindings(nodeID, forwardIDs)
	state.synced, state.generation = true, plan.Generation
	return nil
}

// syncNftablesForward gives a server its rules after one of them was saved, if
// it can carry that one.
func (h *Handler) syncNftablesForward(tunnel *tunnelRecord, forward *forwardRecord, entryNodeIDs []int64) error {
	if err := h.validateNftablesForwardRequest(tunnel, forward.RemoteAddr, entryNodeIDs); err != nil {
		return err
	}
	receive, send := normalizeForwardProxyProtocol(forward.ProxyProtocol, forward.ProxyProtocolReceive, forward.ProxyProtocolSend)
	if receive > 0 || send > 0 {
		return errors.New("入口是 nftables 服务器，不能发送或接收 Proxy Protocol")
	}
	state := h.lockNftablesNode(entryNodeIDs[0])
	defer state.Unlock()
	return h.syncNftablesNodeLocked(state, entryNodeIDs[0], nftablesChange{saved: forward.ID})
}

// leaveNftablesNode takes a rule that has moved away off a server in nftables
// mode, by giving it the rules that still enter there. False: the server is in
// another mode.
func (h *Handler) leaveNftablesNode(forwardID, nodeID int64) (bool, error) {
	nft, err := h.nodeUsesNftables(nodeID)
	if err != nil || !nft {
		return false, err
	}
	state := h.lockNftablesNode(nodeID)
	defer state.Unlock()
	bindings, err := h.repo.ListNftRuleBindingsByNode(nodeID)
	if err != nil {
		return true, err
	}
	there := slices.ContainsFunc(bindings, func(b model.NftRuleBinding) bool { return b.ForwardID == forwardID })
	if state.synced && !there {
		return true, nil // It left together with another one.
	}
	// Each of many rules would wait for a server that does not answer. The
	// check every 30 seconds takes them all off once it does.
	if !state.synced && state.lost != nil && time.Since(state.lostAt) < 30*time.Second {
		return true, state.lost
	}
	state.lost = h.syncNftablesNodeLocked(state, nodeID, nftablesChange{})
	state.lostAt = time.Now()
	return true, state.lost
}

// testNftablesNode tries whether the panel can manage a server, and shows the
// result in the list.
func (h *Handler) testNftablesNode(nodeID int64) error {
	sshCfg, err := h.loadNftablesSSHConfig(nodeID)
	if err == nil {
		err = h.nftablesManager.Test(context.Background(), sshCfg)
	}
	h.recordNftablesState(nodeID, err)
	return err
}

func (h *Handler) recordNftablesState(nodeID int64, problem error) {
	reason := ""
	if problem != nil {
		reason = truncateRunes(problem.Error(), 500)
	}
	changed, err := h.repo.SetNftablesNodeState(nodeID, reason)
	if err != nil {
		log.Printf("nftables server state not saved node_id=%d err=%v", nodeID, err)
	} else if changed && problem != nil {
		log.Printf("nftables server cannot be managed node_id=%d err=%v", nodeID, problem)
	}
}

// nftablesRuleProblem tells why a server in nftables mode does not have a rule,
// "" when it has it or is in another mode.
func (h *Handler) nftablesRuleProblem(tunnel *tunnelRecord, forward *forwardRecord, nodeID int64) (string, error) {
	nft, entryNodeIDs, err := h.tunnelUsesNftables(forward.TunnelID)
	if err != nil || !nft {
		return "", err
	}
	if err := h.validateNftablesForwardRequest(tunnel, forward.RemoteAddr, entryNodeIDs); err != nil {
		return "规则没有下发：" + err.Error(), nil
	}
	bindings, err := h.repo.ListNftRuleBindingsByNode(nodeID)
	if err != nil {
		return "", err
	}
	for _, binding := range bindings {
		if binding.ForwardID != forward.ID {
			continue
		}
		if binding.Status == runtimenft.StatusApplied {
			return "", nil
		}
		return "规则没有下发：" + binding.LastError, nil
	}
	return "规则还没有下发到服务器", nil
}

// pingViaNftablesNode tests a target from a server without an agent, over SSH.
func (h *Handler) pingViaNftablesNode(nodeID int64, host string, port int, options diagnosisExecOptions) (map[string]interface{}, error) {
	sshCfg, err := h.loadNftablesSSHConfig(nodeID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), options.commandTimeout)
	defer cancel()
	ms, err := h.nftablesManager.Connect(ctx, sshCfg, host, port)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"success": true, "averageTime": ms, "packetLoss": 0.0}, nil
}

func modelToRuleBindingInput(nodeID int64, rule runtimenft.Rule, hash string) repo.NftRuleBindingInput {
	return repo.NftRuleBindingInput{
		ForwardID:  rule.ForwardID,
		NodeID:     nodeID,
		InPort:     rule.InPort,
		Protocols:  strings.Join(rule.Protocols, ","),
		TargetAddr: fmt.Sprintf("%s:%d", rule.TargetHost, rule.TargetPort),
		BindIP:     rule.BindIP,
		RuleHash:   hash,
		Status:     runtimenft.StatusApplied,
	}
}

func (h *Handler) nftablesNodeIDFromRequest(r *http.Request, w http.ResponseWriter) (int64, bool) {
	nodeID := asInt64FromBodyKey(r, w, "nodeId")
	if nodeID <= 0 {
		return 0, false
	}
	return nodeID, true
}

func (h *Handler) loadNftablesSSHConfig(nodeID int64) (runtimenft.SSHConfig, error) {
	cfg, err := h.repo.GetNodeSSHConfig(nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return runtimenft.SSHConfig{}, errors.New("nftables 服务器缺少 SSH 配置")
		}
		return runtimenft.SSHConfig{}, err
	}
	return sshConfigFromModel(cfg)
}

func (h *Handler) clearNftablesNode(nodeID int64) error {
	state := h.lockNftablesNode(nodeID)
	defer state.Unlock()
	sshCfg, err := h.loadNftablesSSHConfig(nodeID)
	if err != nil {
		return err
	}
	if h.nftablesManager == nil {
		return errors.New("nftables manager not initialized")
	}
	if err := h.nftablesManager.Clear(context.Background(), sshCfg); err != nil {
		return err
	}
	// It stays empty until a rule changes.
	state.synced, state.generation = true, ""
	return h.repo.KeepNftRuleBindings(nodeID, nil)
}

func (h *Handler) reconcileNftablesNodeByRequest(nodeID int64) error {
	usesNft, err := h.nodeUsesNftables(nodeID)
	if err != nil {
		return err
	}
	if !usesNft {
		return errors.New("服务器未启用 nftables 转发模式")
	}
	return h.syncNftablesNode(nodeID)
}

func (h *Handler) nodeNftablesTest(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := h.nftablesNodeIDFromRequest(r, w)
	if !ok {
		return
	}
	usesNft, err := h.nodeUsesNftables(nodeID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if !usesNft {
		response.WriteJSON(w, response.ErrDefault("服务器未启用 nftables 转发模式"))
		return
	}
	if err := h.testNftablesNode(nodeID); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) nodeNftablesReconcile(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := h.nftablesNodeIDFromRequest(r, w)
	if !ok {
		return
	}
	err := h.reconcileNftablesNodeByRequest(nodeID)
	h.recordNftablesState(nodeID, err)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) nodeNftablesClear(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := h.nftablesNodeIDFromRequest(r, w)
	if !ok {
		return
	}
	usesNft, err := h.nodeUsesNftables(nodeID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if !usesNft {
		response.WriteJSON(w, response.ErrDefault("服务器未启用 nftables 转发模式"))
		return
	}
	if err := h.clearNftablesNode(nodeID); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) controlNftablesForward(forward *forwardRecord, nodes []int64, command string) error {
	state := h.lockNftablesNode(nodes[0])
	defer state.Unlock()
	if command == "DeleteService" {
		return h.syncNftablesNodeLocked(state, nodes[0], nftablesChange{deleted: forward.ID})
	}
	if h.nftablesManager == nil {
		return errors.New("nftables manager not initialized")
	}
	blocked := command == "PauseService"
	if !blocked && command != "ResumeService" {
		return fmt.Errorf("unsupported nftables command: %s", command)
	}
	ports, err := h.listForwardPorts(forward.ID)
	if err != nil {
		return err
	}
	if len(nodes) != 1 || len(ports) == 0 {
		return errors.New("nftables forward has no valid entry port")
	}
	cfg, err := h.loadNftablesSSHConfig(nodes[0])
	if err != nil {
		return err
	}
	if !blocked {
		bindings, err := h.repo.ListNftRuleBindingsByNode(nodes[0])
		if err != nil {
			return err
		}
		found := false
		for _, binding := range bindings {
			if binding.ForwardID == forward.ID && binding.Status == runtimenft.StatusApplied {
				found = true
			}
		}
		if !found {
			if err := h.syncNftablesNodeLocked(state, nodes[0], nftablesChange{}); err != nil {
				return err
			}
		}
	}
	for _, port := range ports {
		if port.NodeID != nodes[0] {
			continue
		}
		if err := h.nftablesManager.SetBlocked(context.Background(), cfg, port.Port, blocked); err != nil {
			return err
		}
	}
	status := 1
	if blocked {
		status = 0
	}
	return h.repo.UpdateForwardStatus(forward.ID, status, time.Now().UnixMilli())
}
