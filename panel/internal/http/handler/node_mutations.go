package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func (h *Handler) nodeCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	notifyEvents, err := nodeNotifyEventsFromRequest(req)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	name := asString(req["name"])
	serverIP := asString(req["serverIp"])
	if name == "" || serverIP == "" {
		response.WriteJSON(w, response.ErrDefault("服务器名称和地址不能为空"))
		return
	}
	if err := IsValidNodeAddress(serverIP); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	now := time.Now().UnixMilli()
	inx := h.repo.NextIndex("node")
	forwardMode := defaultNodeForwardMode(asString(req["forwardMode"]))
	if err := h.repo.CreateNode(
		name,
		randomToken(16),
		serverIP,
		nullableText(asString(req["serverIpV4"])),
		nullableText(asString(req["serverIpV6"])),
		defaultString(asString(req["port"]), "1000-65535"),
		nullableText(asString(req["interfaceName"])),
		nullableText(""),
		nullableText(strings.TrimSpace(asString(req["remark"]))),
		nullableUnixMilli(asInt64(req["expiryTime"], 0)),
		nullableText(normalizeNodeRenewalCycle(asString(req["renewalCycle"]))),
		asInt(req["http"], 0),
		asInt(req["tls"], 0),
		asInt(req["socks"], 0),
		now,
		0,
		defaultString(asString(req["tcpListenAddr"]), "[::]"),
		defaultString(asString(req["udpListenAddr"]), "[::]"),
		inx,
		asInt(req["isRemote"], 0),
		nullableText(asString(req["remoteUrl"])),
		nullableText(asString(req["remoteToken"])),
		nullableText(asString(req["remoteConfig"])),
		nullableText(asString(req["extraIPs"])),
		forwardMode,
		notifyEvents,
	); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	nodeID, err := h.findCreatedNodeID(name, serverIP)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.persistNodeSSHConfig(nodeID, req, forwardMode, now, false); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.advanceRenewals(now)
	out := response.OKEmpty()
	if forwardMode == "nftables" {
		if err := h.testNftablesNode(nodeID); err != nil {
			out.Msg = "已保存，但面板还不能管理这台服务器：" + err.Error()
		}
	}
	response.WriteJSON(w, out)
}

// advanceRenewals turns the date of the last payment, which the form asks
// for, into that of the next one. Until then the server would count as
// overdue.
func (h *Handler) advanceRenewals(now int64) {
	if _, err := h.repo.AdvanceNodeRenewalCycles(now); err != nil {
		log.Printf("node renewal dates not updated: %v", err)
	}
}

func (h *Handler) nodeUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	notifyEvents, err := nodeNotifyEventsFromRequest(req)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	id := asInt64(req["id"], 0)
	if id <= 0 {
		response.WriteJSON(w, response.ErrDefault("服务器ID不能为空"))
		return
	}

	currentStatus, currentHTTP, currentTLS, currentSocks, err := h.repo.GetNodeStatusFields(id)
	if err != nil {
		if err == sql.ErrNoRows {
			response.WriteJSON(w, response.ErrDefault("服务器不存在"))
			return
		}
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	newHTTP := asInt(req["http"], currentHTTP)
	newTLS := asInt(req["tls"], currentTLS)
	newSocks := asInt(req["socks"], currentSocks)
	currentForwardMode, err := h.repo.GetNodeForwardMode(id)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	forwardMode := currentForwardMode
	if mode := asString(req["forwardMode"]); mode != "" {
		forwardMode = defaultNodeForwardMode(mode)
	}
	serverIP := asString(req["serverIp"])
	if asString(req["name"]) == "" || serverIP == "" {
		response.WriteJSON(w, response.ErrDefault("服务器名称和地址不能为空"))
		return
	}
	if err := IsValidNodeAddress(serverIP); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	previous, err := h.repo.GetNodeByID(id)
	if err != nil || previous == nil {
		response.WriteJSON(w, response.ErrDefault("服务器不存在"))
		return
	}
	next := *previous
	next.ServerIP = serverIP
	next.ServerIPV4.String, next.ServerIPV6.String = strings.TrimSpace(asString(req["serverIpV4"])), strings.TrimSpace(asString(req["serverIpV6"]))
	if err := h.checkAddressChange(previous, &next); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	usesNftablesRuntime := forwardMode == "nftables" || currentForwardMode == "nftables"
	if currentStatus == 1 && !usesNftablesRuntime && (newHTTP != currentHTTP || newTLS != currentTLS || newSocks != currentSocks) {
		if err := h.applyNodeProtocolChange(id, newHTTP, newTLS, newSocks); err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	}

	now := time.Now().UnixMilli()
	if err := h.repo.UpdateNode(id,
		asString(req["name"]),
		serverIP,
		nullableText(asString(req["serverIpV4"])),
		nullableText(asString(req["serverIpV6"])),
		defaultString(asString(req["port"]), "1000-65535"),
		nullableText(asString(req["interfaceName"])),
		nullableText(asString(req["extraIPs"])),
		nullableText(strings.TrimSpace(asString(req["remark"]))),
		nullableUnixMilli(asInt64(req["expiryTime"], 0)),
		nullableText(normalizeNodeRenewalCycle(asString(req["renewalCycle"]))),
		forwardMode,
		newHTTP,
		newTLS,
		newSocks,
		defaultString(asString(req["tcpListenAddr"]), "[::]"),
		defaultString(asString(req["udpListenAddr"]), "[::]"),
		now,
		notifyEvents,
	); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	var problems []string
	if currentForwardMode == "nftables" && forwardMode != "nftables" {
		// Its kernel would go on with the rules, in front of the agent.
		if err := h.clearNftablesNode(id); err != nil {
			problems = append(problems, "没能清除它上面的 nftables 规则，重启这台服务器后才会消失："+err.Error())
		}
		h.nftablesNodeState.Delete(id) // out of date when it comes back to this mode
		_, _ = h.repo.SetNodeNftError(id, "")
		_, _ = h.wsServer.SyncStatus(id)
	}
	if err := h.persistNodeSSHConfig(id, req, forwardMode, now, true); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.advanceRenewals(now)
	if forwardMode == "nftables" {
		if err := h.testNftablesNode(id); err != nil {
			problems = append(problems, "面板还不能管理这台服务器："+err.Error())
		}
	}
	if warnings := h.refreshServerAddress(previous); len(warnings) > 0 {
		problems = append(problems, "部分线路还在用旧地址："+strings.Join(warnings, "；"))
	}
	out := response.OKEmpty()
	if len(problems) > 0 {
		out.Msg = "已保存，但" + strings.Join(problems, "；")
	}
	response.WriteJSON(w, out)
}

func (h *Handler) findCreatedNodeID(name, serverIP string) (int64, error) {
	if h == nil || h.repo == nil {
		return 0, errors.New("handler not initialized")
	}
	nodes, err := h.repo.ListNodes()
	if err != nil {
		return 0, err
	}
	for i := len(nodes) - 1; i >= 0; i-- {
		item := nodes[i]
		if asString(item["name"]) != name {
			continue
		}
		if asString(item["serverIp"]) != serverIP {
			continue
		}
		if nodeID := asInt64(item["id"], 0); nodeID > 0 {
			return nodeID, nil
		}
	}
	return 0, errors.New("服务器创建成功，但未能查询到服务器记录")
}

func (h *Handler) persistNodeSSHConfig(nodeID int64, req map[string]interface{}, forwardMode string, now int64, preserveSecrets bool) error {
	if h == nil || h.repo == nil {
		return errors.New("handler not initialized")
	}
	if nodeID <= 0 {
		return errors.New("服务器ID不能为空")
	}
	if forwardMode != "nftables" {
		return h.repo.DeleteNodeSSHConfig(nodeID)
	}
	if req["sshConfig"] == nil && preserveSecrets {
		if _, err := h.repo.GetNodeSSHConfig(nodeID); err == nil {
			return nil
		}
	}
	cfgMap := asMap(req["sshConfig"])
	host := strings.TrimSpace(asString(cfgMap["host"]))
	if host == "" {
		host = strings.TrimSpace(asString(req["serverIp"]))
	}
	port := asInt(cfgMap["port"], 22)
	username := strings.TrimSpace(asString(cfgMap["username"]))
	authType := strings.TrimSpace(asString(cfgMap["authType"]))
	password := asString(cfgMap["password"])
	privateKey := asString(cfgMap["privateKey"])
	passphrase := asString(cfgMap["passphrase"])
	sudoMode := strings.TrimSpace(asString(cfgMap["sudoMode"]))

	if preserveSecrets {
		existing, err := h.repo.GetNodeSSHConfig(nodeID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if existing != nil {
			if host == "" {
				host = strings.TrimSpace(existing.Host)
			}
			if port <= 0 {
				port = existing.Port
			}
			if username == "" {
				username = strings.TrimSpace(existing.Username)
			}
			if authType == "" {
				authType = strings.TrimSpace(existing.AuthType)
			}
			if strings.TrimSpace(password) == "" && existing.Password.Valid {
				password = existing.Password.String
			}
			if strings.TrimSpace(privateKey) == "" && existing.PrivateKey.Valid {
				privateKey = existing.PrivateKey.String
			}
			if strings.TrimSpace(passphrase) == "" && existing.Passphrase.Valid {
				passphrase = existing.Passphrase.String
			}
			if sudoMode == "" {
				sudoMode = strings.TrimSpace(existing.SudoMode)
			}
		}
	}

	if host == "" || username == "" {
		return errors.New("nftables 服务器 SSH 配置不完整")
	}
	if port <= 0 || port > 65535 {
		return errors.New("nftables 服务器 SSH 端口无效")
	}

	authType = strings.ToLower(authType)
	switch authType {
	case "password":
		if strings.TrimSpace(password) == "" {
			return errors.New("nftables 服务器 SSH 密码不能为空")
		}
		privateKey = ""
	case "private_key", "":
		authType = "private_key"
		if strings.TrimSpace(privateKey) == "" {
			return errors.New("nftables 服务器 SSH 私钥不能为空")
		}
		password = ""
	default:
		return errors.New("nftables 服务器 SSH 认证方式无效")
	}

	switch strings.ToLower(sudoMode) {
	case "", "none":
		sudoMode = "none"
	case "sudo", "sudo_su":
	default:
		return errors.New("nftables 服务器 sudo 模式无效")
	}

	return h.repo.UpsertNodeSSHConfig(nodeID, repo.NftSSHConfigInput{
		Host:       host,
		Port:       port,
		Username:   username,
		AuthType:   authType,
		Password:   password,
		PrivateKey: privateKey,
		Passphrase: passphrase,
		SudoMode:   sudoMode,
	}, now)
}

func (h *Handler) nodeDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	id := asInt64(req["id"], 0)
	if id <= 0 {
		response.WriteJSON(w, response.ErrDefault("id不能为空"))
		return
	}
	// Without the flag (older API clients) only the panel record is removed.
	result, err := h.deleteNode(id, asBool(req["uninstall"], false))
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(result))
}

// panelAddress is the address agents connect to, as the install command takes it.
func panelAddress(value string) (string, error) {
	address := processServerAddress(value)
	server, err := url.Parse("//" + address)
	if err != nil || server.Hostname() == "" || server.User != nil {
		return "", errors.New("面板后端地址格式不正确")
	}
	scheme, _, hasScheme := strings.Cut(strings.ToLower(strings.TrimSpace(value)), "://")
	if !hasScheme {
		return address, nil
	}
	switch scheme {
	case "https", "wss", "http", "ws":
		return scheme + "://" + address, nil
	}
	return "", errors.New("面板后端地址的协议不受支持")
}

func (h *Handler) nodeInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req struct {
		ID         int64  `json:"id"`
		Channel    string `json:"channel"`
		Mode       string `json:"mode"`
		Privileged bool   `json:"privileged"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("参数错误"))
		return
	}

	secret, err := h.repo.GetNodeSecret(req.ID)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("服务器不存在"))
		return
	}
	panelAddr, err := h.repo.GetViteConfigValue("ip")
	if err != nil {
		if err == sql.ErrNoRows {
			response.WriteJSON(w, response.ErrDefault("请先在「系统设置 → 基本」填写面板后端地址"))
			return
		}
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	address, err := panelAddress(panelAddr)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	channel := normalizeReleaseChannel(req.Channel)
	version, err := h.latestRelease(channel)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取最新%s失败: %v", releaseChannelLabel(channel), err)))
		return
	}

	download := fmt.Sprintf("https://github.com/%s/releases/download/%s/install.sh", githubRepo, version)
	proxyEnv := "PROXY_ENABLED=false"
	if enabled, proxyURL := h.getGithubProxyConfig(); enabled {
		download = proxyURL + "/" + download
		proxyEnv = "PROXY_ENABLED=true PROXY_URL=" + quoteInstallArg(proxyURL)
	}
	cmd := fmt.Sprintf("curl -fL %s -o ./install.sh && chmod +x ./install.sh && %s VERSION=%s ./install.sh -a %s -s %s",
		quoteInstallArg(download), proxyEnv, quoteInstallArg(version), quoteInstallArg(address), quoteInstallArg(secret))
	switch strings.ToLower(strings.TrimSpace(req.Mode)) {
	case "docker":
		response.WriteJSON(w, response.OK(dockerInstallCommand(version, address, secret, req.Privileged)))
	case "docker-compose":
		response.WriteJSON(w, response.OK(dockerComposeInstallCommand(version, address, secret, req.Privileged)))
	case "all":
		response.WriteJSON(w, response.OK(nodeInstallCommands{
			Script:                  cmd,
			Docker:                  dockerInstallCommand(version, address, secret, false),
			DockerPrivileged:        dockerInstallCommand(version, address, secret, true),
			DockerCompose:           dockerComposeInstallCommand(version, address, secret, false),
			DockerComposePrivileged: dockerComposeInstallCommand(version, address, secret, true),
		}))
	default:
		response.WriteJSON(w, response.OK(cmd))
	}
}

type nodeInstallCommands struct {
	Script                  string `json:"script"`
	Docker                  string `json:"docker"`
	DockerPrivileged        string `json:"dockerPrivileged"`
	DockerCompose           string `json:"dockerCompose"`
	DockerComposePrivileged string `json:"dockerComposePrivileged"`
}

func quoteInstallArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// dockerInstallCommand runs the agent image published with the release.
// Host networking lets forwards listen on any port, NET_ADMIN is for the
// nftables counters and whitelists, and the restart policy brings the
// container back after a one-click upgrade. An existing container of the
// same name is replaced only after pulling the new image.
func dockerInstallCommand(version, panelAddr, secret string, privileged bool) string {
	owner := strings.ToLower(strings.SplitN(githubRepo, "/", 2)[0])
	privilegedFlag := ""
	if privileged {
		privilegedFlag = " --privileged"
	}
	script := fmt.Sprintf(`set -eu
name=qingzhou-agent
data=/etc/qingzhou-agent
destination=/etc/qingzhou-agent
current=$(docker inspect -f '{{.Name}}' qingzhou-agent 2>/dev/null || true)
if [ -n "$current" ]; then
  data=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/etc/qingzhou-agent"}}{{if eq .Type "volume"}}{{.Name}}{{else}}{{.Source}}{{end}}{{println}}{{end}}{{end}}' "$name")
  case "$data" in ''|*'
'*) echo '无法唯一识别 Agent 数据挂载，重装已停止' >&2; exit 1;; esac
fi
image=%s
docker pull "$image"
if [ -n "$current" ]; then docker rm -f "$name"; fi
docker run -d --name "$name" --restart unless-stopped --network host --cap-add NET_ADMIN%s \
  -v "$data:$destination" -e QINGZHOU_AGENT_DATA_DIR="$destination" \
  -e QINGZHOU_AGENT_ADDR=%s -e QINGZHOU_AGENT_SECRET=%s "$image"`,
		quoteInstallArg("ghcr.io/"+owner+"/qingzhou-agent:"+version), privilegedFlag, quoteInstallArg(panelAddr), quoteInstallArg(secret))
	return "sh -c " + quoteInstallArg(script)
}

// dockerComposeInstallCommand keeps the compose file under a stable directory
// so reinstalling and changing the privileged switch only rewrites one file.
func dockerComposeInstallCommand(version, panelAddr, secret string, privileged bool) string {
	owner := strings.ToLower(strings.SplitN(githubRepo, "/", 2)[0])
	privilegedLine := ""
	if privileged {
		privilegedLine = "    privileged: true\n"
	}
	// Compose interpolates "$" in values; doubling it keeps the secret intact.
	value := func(v string) string { return strconv.Quote(strings.ReplaceAll(v, "$", "$$")) }
	return fmt.Sprintf(`mkdir -p /opt/docker/qingzhou-agent
# The file holds the node secret: create it unreadable to other users.
(umask 077 && cat > /opt/docker/qingzhou-agent/docker-compose.yaml) <<'EOF'
services:
  qingzhou-agent:
    image: ghcr.io/%s/qingzhou-agent:%s
    container_name: qingzhou-agent
    restart: unless-stopped
    network_mode: host
    cap_add:
      - NET_ADMIN
%s    volumes:
      - /etc/qingzhou-agent:/etc/qingzhou-agent
    environment:
      QINGZHOU_AGENT_DATA_DIR: "/etc/qingzhou-agent"
      QINGZHOU_AGENT_ADDR: %s
      QINGZHOU_AGENT_SECRET: %s
EOF
chmod 600 /opt/docker/qingzhou-agent/docker-compose.yaml
if docker container inspect qingzhou-agent >/dev/null 2>&1; then
  docker rm -f qingzhou-agent >/dev/null
fi
docker compose -f /opt/docker/qingzhou-agent/docker-compose.yaml up -d`,
		owner, version, privilegedLine, value(panelAddr), value(secret))
}

func (h *Handler) nodeUpdateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		Nodes []struct {
			ID  int64 `json:"id"`
			Inx int   `json:"inx"`
		} `json:"nodes"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	for _, n := range req.Nodes {
		h.repo.UpdateNodeOrder(n.ID, n.Inx, time.Now().UnixMilli())
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) nodeDismissExpiryReminder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("服务器ID不能为空"))
		return
	}
	if err := h.repo.UpdateNodeExpiryReminderDismissed(req.ID, 1); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) nodeBatchDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	var ids []int64
	for _, x := range asAnySlice(req["ids"]) {
		if id := asInt64(x, 0); id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		response.WriteJSON(w, response.ErrDefault("ids不能为空"))
		return
	}
	uninstall := asBool(req["uninstall"], false)
	rows, err := h.repo.ListNodeInbounds()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	index := indexInbounds(rows)
	callers := map[int64][]int64{}
	for _, row := range rows {
		for _, exit := range outboundTargets(row) {
			if target := index[exit]; target != nil && target.NodeID != row.NodeID {
				callers[target.NodeID] = append(callers[target.NodeID], row.NodeID)
			}
		}
	}
	summary := nodeBatchDeleteResult{}
	for _, id := range deletionOrder(ids, callers) {
		result, err := h.deleteNode(id, uninstall)
		if err != nil {
			summary.Failed++
			summary.Failures = appendBatchFailure(summary.Failures, id, h.nodeLabel(id), err)
			continue
		}
		summary.add(result)
	}
	response.WriteJSON(w, response.OK(summary))
}

func (h *Handler) nodeCheckStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	items, err := h.repo.ListNodes()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	for _, item := range items {
		item["notifyEvents"] = parseNodeNotifyEvents(asString(item["notifyEvents"]))
	}
	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) deleteNodeByID(id int64) error {
	return h.repo.DeleteNodeCascade(id)
}

// Agent uninstall outcomes reported to the panel when a server is deleted.
const (
	nodeUninstallDone        = "done"        // the agent confirmed and is removing itself
	nodeUninstallPending     = "pending"     // offline: it uninstalls when it reconnects
	nodeUninstallUnsupported = "unsupported" // the agent is too old to uninstall itself
)

type nodeDeleteResult struct {
	Uninstall string   `json:"uninstall,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

type nodeBatchDeleteResult struct {
	Deleted     int                  `json:"deleted"`
	Failed      int                  `json:"failed"`
	Failures    []batchFailureDetail `json:"failures,omitempty"`
	Uninstalled int                  `json:"uninstalled"`
	Pending     int                  `json:"pending"`
	Unsupported int                  `json:"unsupported"`
	Warnings    []string             `json:"warnings,omitempty"`
}

func (s *nodeBatchDeleteResult) add(r nodeDeleteResult) {
	s.Deleted++
	switch r.Uninstall {
	case nodeUninstallDone:
		s.Uninstalled++
	case nodeUninstallPending:
		s.Pending++
	case nodeUninstallUnsupported:
		s.Unsupported++
	}
	s.Warnings = append(s.Warnings, r.Warnings...)
}

// deleteNode uninstalls the agent first, when asked, while the server record
// and its SSH configuration still exist.
func (h *Handler) deleteNode(id int64, uninstall bool) (nodeDeleteResult, error) {
	finish := h.beginRouteEdit()
	defer finish()
	var result nodeDeleteResult
	rows, err := h.repo.ListNodeInboundsByNode(id)
	if err != nil {
		return result, err
	}
	if err := h.checkRemoval(rows); err != nil {
		return result, err
	}
	// Without one of its servers a tunnel fails, and is tried again and again.
	tunnels, err := h.repo.ListTunnelNamesByNode(id)
	if err != nil {
		return result, err
	}
	if len(tunnels) > 0 {
		return result, fmt.Errorf("隧道「%s」还在使用这台服务器，请先更换或删除隧道", strings.Join(tunnels, "」「"))
	}
	node, err := h.repo.GetNodeByID(id)
	if err != nil {
		return result, err
	}
	if node == nil {
		return result, errors.New("服务器不存在")
	}
	nft := isNftablesForwardMode(node.ForwardMode)
	if uninstall && nft {
		// Only the panel can take its rules off it, and only as long as it knows
		// how to get there.
		if err := h.clearNftablesNode(id); err != nil {
			return result, fmt.Errorf("没能清除这台服务器上的转发规则，所以没有删除它：%w。如果它已经停用，请取消勾选「同时卸载」再删除", err)
		}
	}
	if uninstall && (!nft || node.Version.String != "") {
		result = h.uninstallNodeAgent(node)
	}
	// The relays in front of its nodes run on other servers, and the exits
	// its nodes used admit its addresses.
	var exits []int64
	for _, row := range rows {
		h.removeInboundRelays(row.ID)
		exits = append(exits, outboundTargets(row)...)
	}
	if err := h.deleteNodeByID(id); err != nil {
		return result, err
	}
	finish()
	if len(rows) > 0 {
		h.syncPolicyWhitelists()
	}
	for _, exit := range changedTargets(exits, nil) {
		result.Warnings = append(result.Warnings, h.applyWhitelistedTarget(exit)...)
	}
	return result, nil
}

func (h *Handler) uninstallNodeAgent(node *model.Node) nodeDeleteResult {
	var result nodeDeleteResult
	warn := func(format string, args ...interface{}) {
		result.Warnings = append(result.Warnings, node.Name+"："+fmt.Sprintf(format, args...))
	}
	if h.wsServer != nil && h.wsServer.IsNodeOnline(node.ID) {
		_, err := h.wsServer.SendCommand(node.ID, "UninstallAgent", nil, 15*time.Second)
		if err == nil {
			result.Uninstall = nodeUninstallDone
			return result
		}
		if strings.Contains(err.Error(), "未知命令") {
			warn("Agent 版本过旧，不支持自动卸载，请在服务器上手动卸载")
			result.Uninstall = nodeUninstallUnsupported
			return result
		}
		warn("卸载命令未确认（%v），将在 Agent 重新连接时卸载", err)
	}
	if err := h.repo.AddNodeUninstall(node.Secret, node.Name, time.Now()); err != nil {
		warn("记录待卸载失败：%v，请在服务器上手动卸载", err)
		return result
	}
	result.Uninstall = nodeUninstallPending
	return result
}

func normalizeNodeRenewalCycle(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "month", "quarter", "year":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return ""
	}
}

func defaultNodeForwardMode(mode string) string {
	switch strings.TrimSpace(strings.ToLower(mode)) {
	case "nftables":
		return "nftables"
	default:
		return "agent"
	}
}
