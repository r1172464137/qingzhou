package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/health"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/metrics"
	runtimenft "go-backend/internal/runtime/nftables"
	"go-backend/internal/security"
	"go-backend/internal/statustheme"
	"go-backend/internal/store/repo"
	"go-backend/internal/ws"
)

type Handler struct {
	repo *repo.Repository
	// pingSlots keeps each node's TcpPing commands within the agent's limit.
	pingSlots       *nodePingSlots
	realmTargets    realmTargets
	jwtSecret       string
	wsServer        *ws.Server
	metrics         *metrics.IngestionService
	healthCheck     *health.Checker
	nftablesManager nftablesRuntimeManager

	quotaControlMu    sync.Mutex
	routePolicyMu     sync.Mutex
	routeRevision     uint64
	quotaPauseAcks    map[int64]time.Time
	nftablesNodeState sync.Map // node ID → *nftablesNodeState
	peerResourceMu    sync.Mutex
	captchaMu         sync.Mutex
	captchaTokens     map[string]int64
	signInTries       passwordTries
	usageTries        passwordTries
	passkeyMu         sync.Mutex
	passkeyPending    map[string]passkeyCeremony
	githubMu          sync.Mutex
	githubPending     map[string]githubState

	jobsMu          sync.Mutex
	jobsCancel      context.CancelFunc
	jobsCtx         context.Context
	jobsStarted     bool
	jobsWG          sync.WaitGroup
	reconnectProbes *nodeReconnectProbeQueue

	upgradeMu                   sync.Mutex
	systemUpgradeMu             sync.Mutex
	pendingUpgradeRedeploy      map[int64]struct{}
	nodeOnlineRedeployAt        map[int64]time.Time
	nodeOnlineRedeployQueued    map[int64]struct{}
	nodeOnlineRedeploying       map[int64]struct{}
	nodeLocalRuntimeRetryQueued map[int64]localFailures

	qualityProber *tunnelQualityProber
	reachProbes   *reachProbeStore
	nodeLatency   *nodeLatencyStore
	nodeRoutes    *nodeRouteStore
	relayLatency  *relayLatencyStore
	exitReach     *exitReachStore
	// sharedOnline is what other panels last said about the servers they
	// share with this one: node ID → online.
	sharedOnline  sync.Map
	sharedRefused sync.Map // those whose share could not be used when last asked
	latencyAlerts *latencyAlertTracker
	notifier      *notifier
	bestExit      *bestExitManager
	// statusLive and statusCache serve the public status page.
	statusLive  *statusLiveStore
	statusCache *statusPageCache
	// statusHistory serves the status page's history charts.
	statusHistory *statusHistoryCache
	// statusThemes holds the status page's installed themes.
	statusThemes      *statustheme.Store
	statusThemeChoice statusThemeChoiceCache
}

const monitorTunnelQualityEnabledConfigKey = "monitor_tunnel_quality_enabled"

type flowItem struct {
	N string `json:"n"`
	U int64  `json:"u"`
	D int64  `json:"d"`
}

const (
	pngDataURLPrefix          = "data:image/png;base64,"
	maxBrandAssetDataURLBytes = 1024 * 1024
)

func New(repo *repo.Repository, jwtSecret string) *Handler {
	h := &Handler{
		repo:                     repo,
		jwtSecret:                jwtSecret,
		wsServer:                 ws.NewServer(repo),
		metrics:                  metrics.NewIngestionService(repo),
		healthCheck:              nil,
		nftablesManager:          runtimenft.NewManager(nil),
		captchaTokens:            make(map[string]int64),
		passkeyPending:           make(map[string]passkeyCeremony),
		githubPending:            make(map[string]githubState),
		pendingUpgradeRedeploy:   make(map[int64]struct{}),
		nodeOnlineRedeployAt:     make(map[int64]time.Time),
		nodeOnlineRedeployQueued: make(map[int64]struct{}),
		nodeOnlineRedeploying:    make(map[int64]struct{}),
		bestExit:                 newBestExitManager(),
		reachProbes:              newReachProbeStore(),
		nodeLatency:              newNodeLatencyStore(),
		nodeRoutes:               newNodeRouteStore(),
		relayLatency:             newRelayLatencyStore(),
		exitReach:                &exitReachStore{},
		latencyAlerts:            newLatencyAlertTracker(),
		notifier:                 newNotifier(),
		pingSlots:                newNodePingSlots(),
		statusLive:               newStatusLiveStore(),
		statusCache:              &statusPageCache{},
		statusHistory:            &statusHistoryCache{},
		statusThemes:             &statustheme.Store{},
	}
	h.installGithubTokenSource()
	h.healthCheck = health.NewChecker(repo, h.wsServer)
	h.qualityProber = newTunnelQualityProber(h)
	h.wsServer.SetNodeOnlineHook(h.onNodeOnline)
	h.wsServer.SetNodeOfflineHook(h.notifyNodeOffline)
	h.wsServer.SetNodeMetricHook(func(nodeID int64, info ws.SystemInfo) {
		metricInfo := metrics.SystemInfo{
			Uptime:           info.Uptime,
			BytesReceived:    info.BytesReceived,
			BytesTransmitted: info.BytesTransmitted,
			CPUUsage:         info.CPUUsage,
			MemoryUsage:      info.MemoryUsage,
			DiskUsage:        info.DiskUsage,
			Load1:            info.Load1,
			Load5:            info.Load5,
			Load15:           info.Load15,
			TCPConns:         info.TCPConns,
			UDPConns:         info.UDPConns,
			NetInSpeed:       info.NetInSpeed,
			NetOutSpeed:      info.NetOutSpeed,
			SwapUsage:        swapUsage(info.SwapUsed, info.SwapTotal),
			ProcessCount:     info.ProcessCount,
		}
		h.metrics.RecordNodeMetric(nodeID, metricInfo)
		if info.Host != nil {
			h.storeNodeHostFacts(nodeID, info.Host)
		}
		h.statusLive.set(nodeID, statusLiveSample{
			cpu: info.CPUUsage, mem: info.MemoryUsage, disk: info.DiskUsage,
			load: [3]float64{info.Load1, info.Load5, info.Load15},
			up:   info.NetOutSpeed, down: info.NetInSpeed, uptime: info.Uptime,
			tcp: info.TCPConns, udp: info.UDPConns,
			cores: info.CPUCores, memUsed: info.MemUsed, memTotal: info.MemTotal,
			diskUsed: info.DiskUsed, diskTotal: info.DiskTotal,
			swapUsed: info.SwapUsed, swapTotal: info.SwapTotal, procs: info.ProcessCount,
		})
	})
	h.wsServer.SetUserAuthStateLookup(h.GetUserAuthState)
	return h
}

func (h *Handler) WebSocketHandler() http.Handler {
	return h.wsServer
}

func (h *Handler) GetUserAuthState(userID int64) (*auth.UserAuthState, error) {
	return h.repo.GetUserAuthState(userID)
}

func (h *Handler) realtimeTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !requirePost(w, r) {
		return
	}
	claims := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	ticket := h.wsServer.IssueAdminTicket(claims, r.Header.Get("Origin"))
	response.WriteJSON(w, response.OK(map[string]string{"ticket": ticket}))
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/realtime/ticket", h.realtimeTicket)
	mux.HandleFunc("/api/v1/user/login", h.login)
	mux.HandleFunc("/api/v1/user/login/methods", h.loginMethods)
	mux.HandleFunc("/api/v1/public/bootstrap", h.loginMethods)
	mux.HandleFunc("/api/v1/user/passkey/status", h.passkeyStatus)
	mux.HandleFunc("/api/v1/user/passkey/login/begin", h.passkeyLoginBegin)
	mux.HandleFunc("/api/v1/user/passkey/login/finish", h.passkeyLoginFinish)
	mux.HandleFunc("/api/v1/user/passkey/register/begin", h.passkeyRegisterBegin)
	mux.HandleFunc("/api/v1/user/passkey/register/finish", h.passkeyRegisterFinish)
	mux.HandleFunc("/api/v1/user/passkey/list", h.passkeyList)
	mux.HandleFunc("/api/v1/user/passkey/delete", h.passkeyDelete)
	mux.HandleFunc("/api/v1/user/github/status", h.githubStatus)
	mux.HandleFunc("/api/v1/user/github/login/begin", h.githubLoginBegin)
	mux.HandleFunc("/api/v1/user/github/login/finish", h.githubLoginFinish)
	mux.HandleFunc("/api/v1/user/github/info", h.githubInfo)
	mux.HandleFunc("/api/v1/user/github/bind/begin", h.githubBindBegin)
	mux.HandleFunc("/api/v1/user/github/bind/finish", h.githubBindFinish)
	mux.HandleFunc("/api/v1/user/github/unbind", h.githubUnbind)
	mux.HandleFunc("/api/v1/public/config/get", h.getPublicConfigByName)
	mux.HandleFunc("/api/v1/public/status", h.publicStatus)
	mux.HandleFunc("/api/v1/public/status/history", h.publicStatusHistory)
	mux.HandleFunc("/api/v1/public/status/ping-history", h.publicStatusPingHistory)
	mux.HandleFunc("/status", h.serveStatusTheme)
	mux.HandleFunc("/status/", h.serveStatusTheme)
	mux.HandleFunc("/api/v1/status-theme/list", h.statusThemeList)
	mux.HandleFunc("/api/v1/status-theme/select", h.statusThemeSelect)
	mux.HandleFunc("/api/v1/status-theme/delete", h.statusThemeDelete)
	mux.HandleFunc("/api/v1/status-theme/upload", h.statusThemeUpload)
	mux.HandleFunc("/api/v1/status-theme/install", h.statusThemeInstall)
	mux.HandleFunc("/api/v1/status-theme/update", h.statusThemeUpdate)
	mux.HandleFunc("/api/v1/status-theme/preview", h.statusThemePreview)
	mux.HandleFunc("/api/v1/status-theme/config/get", h.statusThemeConfigGet)
	mux.HandleFunc("/api/v1/status-theme/config/save", h.statusThemeConfigSave)
	mux.HandleFunc("/api/v1/public/status/theme-config", h.publicStatusThemeConfig)
	mux.HandleFunc("/api/v1/config/get", h.getConfigByName)
	mux.HandleFunc("/api/v1/config/list", h.getConfigs)
	mux.HandleFunc("/api/v1/config/update", h.updateConfigs)
	mux.HandleFunc("/api/v1/config/update-single", h.updateSingleConfig)
	mux.HandleFunc("/api/v1/system/storage", h.storageSummary)
	mux.HandleFunc("/api/v1/system/version", h.systemVersion)
	mux.HandleFunc("/api/v1/system/check-updates", h.systemCheckUpdates)
	mux.HandleFunc("/api/v1/system/upgrade", h.systemUpgrade)
	mux.HandleFunc("/api/v1/backup/export", h.backupExport)
	mux.HandleFunc("/api/v1/backup/import", h.backupImport)
	mux.HandleFunc("/api/v1/backup/restore", h.backupImport)
	mux.HandleFunc("/api/v1/config/github-token/status", h.githubTokenStatus)
	mux.HandleFunc("/api/v1/config/github-token/save", h.githubTokenSave)
	mux.HandleFunc("/api/v1/backup/gist/status", h.gistBackupStatus)
	mux.HandleFunc("/api/v1/backup/gist/save", h.gistBackupSave)
	mux.HandleFunc("/api/v1/backup/gist/upload", h.gistBackupUpload)
	mux.HandleFunc("/api/v1/backup/gist/versions", h.gistBackupVersions)
	mux.HandleFunc("/api/v1/backup/gist/restore", h.gistBackupRestore)
	mux.HandleFunc("/api/v1/api/v1/backup/export", h.backupExport)
	mux.HandleFunc("/api/v1/api/v1/backup/import", h.backupImport)
	mux.HandleFunc("/api/v1/api/v1/backup/restore", h.backupImport)
	mux.HandleFunc("/api/v1/captcha/check", h.checkCaptcha)
	mux.HandleFunc("/api/v1/captcha/verify", h.captchaVerify)
	mux.HandleFunc("/api/v1/user/updatePassword", h.updatePassword)
	mux.HandleFunc("/api/v1/user/logout", h.logout)
	mux.HandleFunc("/api/v1/member/list", h.memberList)
	mux.HandleFunc("/api/v1/member/create", h.memberCreate)
	mux.HandleFunc("/api/v1/member/update", h.memberUpdate)
	mux.HandleFunc("/api/v1/member/delete", h.memberDelete)
	mux.HandleFunc("/api/v1/route-policy/list", h.routePolicyList)
	mux.HandleFunc("/api/v1/route-policy/save", h.routePolicySave)
	mux.HandleFunc("/api/v1/route-policy/assign", h.routePolicyAssign)
	mux.HandleFunc("/api/v1/route-policy/delete", h.routePolicyDelete)
	mux.HandleFunc("/api/v1/route-policy/targets", h.routePolicyTargets)
	mux.HandleFunc("/api/v1/route-policy/inspect", h.routePolicyInspect)
	mux.HandleFunc("/api/v1/route-policy/entries", h.routePolicyEntries)
	mux.HandleFunc("/api/v1/user/subscription/list", h.userSubscriptionList)
	mux.HandleFunc("/api/v1/user/subscription/reset", h.userSubscriptionReset)
	mux.HandleFunc("/api/v1/user/subscription/traffic", h.userSubscriptionTraffic)
	mux.HandleFunc("/api/v1/dashboard", h.dashboard)
	mux.HandleFunc("/api/v1/node/list", h.nodeList)
	mux.HandleFunc("/api/v1/node/create", h.nodeCreate)
	mux.HandleFunc("/api/v1/node/update", h.nodeUpdate)
	mux.HandleFunc("/api/v1/node/delete", h.followRelays(h.nodeDelete))
	mux.HandleFunc("/api/v1/node/install", h.nodeInstall)
	mux.HandleFunc("/api/v1/node/update-order", h.nodeUpdateOrder)
	mux.HandleFunc("/api/v1/node/dismiss-expiry-reminder", h.nodeDismissExpiryReminder)
	mux.HandleFunc("/api/v1/node/batch-delete", h.followRelays(h.nodeBatchDelete))
	mux.HandleFunc("/api/v1/node/check-status", h.nodeCheckStatus)
	mux.HandleFunc("/api/v1/node/upgrade", h.nodeUpgrade)
	mux.HandleFunc("/api/v1/node/batch-upgrade", h.nodeBatchUpgrade)
	mux.HandleFunc("/api/v1/node/rollback", h.nodeRollback)
	mux.HandleFunc("/api/v1/node/tune", h.nodeTune)
	mux.HandleFunc("/api/v1/node/releases", h.listReleases)
	mux.HandleFunc("/api/v1/node/nftables/test", h.nodeNftablesTest)
	mux.HandleFunc("/api/v1/node/nftables/reconcile", h.nodeNftablesReconcile)
	mux.HandleFunc("/api/v1/node/nftables/clear", h.nodeNftablesClear)
	mux.HandleFunc("/api/v1/kernel/capabilities", h.kernelCapabilities)
	mux.HandleFunc("/api/v1/kernel/list", h.kernelList)
	mux.HandleFunc("/api/v1/kernel/install", h.kernelInstall)
	mux.HandleFunc("/api/v1/kernel/versions", h.kernelVersions)
	mux.HandleFunc("/api/v1/kernel/control", h.kernelControl)
	mux.HandleFunc("/api/v1/kernel/logs", h.kernelLogs)
	mux.HandleFunc("/api/v1/inbound/list", h.inboundList)
	mux.HandleFunc("/api/v1/inbound/create", h.inboundCreate)
	mux.HandleFunc("/api/v1/inbound/update", h.inboundUpdate)
	mux.HandleFunc("/api/v1/inbound/delete", h.inboundDelete)
	mux.HandleFunc("/api/v1/inbound/batch-delete", h.inboundBatchDelete)
	mux.HandleFunc("/api/v1/inbound/probe", h.inboundProbe)
	mux.HandleFunc("/api/v1/node/latency/probe", h.nodeLatencyProbe)
	mux.HandleFunc("/api/v1/node/latency/targets", h.nodeLatencyTargetsSet)
	mux.HandleFunc("/api/v1/node/latency/history", h.nodeLatencyHistory)
	mux.HandleFunc("/api/v1/node/route", h.nodeRouteGet)
	mux.HandleFunc("/api/v1/node/route/probe", h.nodeRouteProbe)
	mux.HandleFunc("/api/v1/inbound/batch-toggle", h.inboundBatchToggle)
	mux.HandleFunc("/api/v1/notify/test", h.notifyTest)
	mux.HandleFunc("/api/v1/subscription/list", h.subscriptionList)
	mux.HandleFunc("/api/v1/subscription/save", h.subscriptionSave)
	mux.HandleFunc("/api/v1/subscription/assign", h.subscriptionAssign)
	mux.HandleFunc("/api/v1/subscription/traffic/summary", h.subscriptionTrafficSummary)
	mux.HandleFunc("/api/v1/subscription/delete", h.subscriptionDelete)
	mux.HandleFunc("/api/v1/subscription/reset", h.subscriptionReset)
	mux.HandleFunc("/api/v1/subscription/reset-traffic", h.subscriptionResetTraffic)
	mux.HandleFunc("/api/v1/subscription/traffic", h.subscriptionTraffic)
	mux.HandleFunc("/api/v1/subscription/source/list", h.remoteSourceList)
	mux.HandleFunc("/api/v1/subscription/source/save", h.remoteSourceSave)
	mux.HandleFunc("/api/v1/subscription/source/refresh", h.remoteSourceRefresh)
	mux.HandleFunc("/api/v1/subscription/source/delete", h.remoteSourceDelete)
	mux.HandleFunc("/api/v1/subscription/preview", h.subscriptionPreview)
	mux.HandleFunc("/api/v1/subscription/group/list", h.nodeGroupList)
	mux.HandleFunc("/api/v1/subscription/group/save", h.nodeGroupSave)
	mux.HandleFunc("/api/v1/subscription/group/delete", h.nodeGroupDelete)
	mux.HandleFunc("/api/v1/subscription/group/order", h.nodeGroupOrder)
	mux.HandleFunc("/api/v1/subscription/group/preview", h.nodeGroupPreview)
	mux.HandleFunc("/api/v1/subscription/template/catalog", h.subscriptionTemplateCatalog)
	mux.HandleFunc("/api/v1/subscription/template/list", h.subscriptionTemplateList)
	mux.HandleFunc("/api/v1/subscription/template/check", h.subscriptionTemplateCheck)
	mux.HandleFunc("/api/v1/subscription/template/save", h.subscriptionTemplateSave)
	mux.HandleFunc("/api/v1/subscription/template/refresh", h.subscriptionTemplateRefresh)
	mux.HandleFunc("/api/v1/subscription/template/delete", h.subscriptionTemplateDelete)
	mux.HandleFunc("/api/v1/subscription/icon-library/list", h.subscriptionIconLibraryList)
	mux.HandleFunc("/api/v1/subscription/icon-library/icons", h.subscriptionIconLibraryIcons)
	mux.HandleFunc("/api/v1/subscription/icon-library/save", h.subscriptionIconLibrarySave)
	mux.HandleFunc("/api/v1/subscription/icon-library/delete", h.subscriptionIconLibraryDelete)
	mux.HandleFunc("/api/v1/inbound/toggle", h.inboundToggle)
	mux.HandleFunc("/api/v1/inbound/tags", h.inboundTags)
	mux.HandleFunc("/api/v1/inbound/split", h.inboundSplitSave)
	mux.HandleFunc("/api/v1/inbound/reset-traffic", h.inboundResetTraffic)
	mux.HandleFunc("/api/v1/inbound/regenerate", h.inboundRegenerate)
	mux.HandleFunc("/api/v1/inbound/share", h.inboundShare)
	mux.HandleFunc("/api/v1/inbound/import", h.inboundImport)
	mux.HandleFunc("/api/v1/inbound/external/update", h.inboundExternalUpdate)
	mux.HandleFunc("/api/v1/inbound/sub/info", h.inboundSubInfo)
	mux.HandleFunc("/api/v1/inbound/relay/list", h.inboundRelayList)
	mux.HandleFunc("/api/v1/inbound/relay/create", h.inboundRelayCreate)
	mux.HandleFunc("/api/v1/inbound/relay/update", h.inboundRelayUpdate)
	mux.HandleFunc("/api/v1/inbound/relay/delete", h.inboundRelayDelete)
	mux.HandleFunc("/api/v1/inbound/relay/probe", h.inboundRelayProbe)
	mux.HandleFunc("/s/", h.openSubscription)
	mux.HandleFunc("/api/v1/open_api/sub/", h.openSubscription)
	mux.HandleFunc(ghMirrorPath, h.githubMirror)
	mux.HandleFunc("/api/v1/tunnel/list", h.tunnelList)
	mux.HandleFunc("/api/v1/tunnel/create", h.tunnelCreate)
	mux.HandleFunc("/api/v1/tunnel/get", h.tunnelGet)
	mux.HandleFunc("/api/v1/tunnel/update", h.followRelays(h.tunnelUpdate))
	mux.HandleFunc("/api/v1/tunnel/delete", h.followRelays(h.tunnelDelete))
	mux.HandleFunc("/api/v1/tunnel/delete-preview", h.tunnelDeletePreview)
	mux.HandleFunc("/api/v1/tunnel/delete-with-forwards", h.followRelays(h.tunnelDeleteWithForwards))
	mux.HandleFunc("/api/v1/tunnel/batch-delete-preview", h.tunnelBatchDeletePreview)
	mux.HandleFunc("/api/v1/tunnel/batch-delete-with-forwards", h.followRelays(h.tunnelBatchDeleteWithForwards))
	mux.HandleFunc("/api/v1/tunnel/diagnose", h.tunnelDiagnose)
	mux.HandleFunc("/api/v1/tunnel/diagnose/stream", h.tunnelDiagnoseStream)
	mux.HandleFunc("/api/v1/tunnel/update-order", h.tunnelUpdateOrder)
	mux.HandleFunc("/api/v1/tunnel/batch-delete", h.followRelays(h.tunnelBatchDelete))
	mux.HandleFunc("/api/v1/tunnel/batch-redeploy", h.tunnelBatchRedeploy)
	mux.HandleFunc("/api/v1/forward/list", h.forwardList)
	mux.HandleFunc("/api/v1/forward/create", h.forwardCreate)
	mux.HandleFunc("/api/v1/forward/update", h.followRelays(h.forwardUpdate))
	mux.HandleFunc("/api/v1/forward/delete", h.followRelays(h.forwardDelete))
	mux.HandleFunc("/api/v1/forward/force-delete", h.followRelays(h.forwardForceDelete))
	mux.HandleFunc("/api/v1/forward/pause", h.forwardPause)
	mux.HandleFunc("/api/v1/forward/resume", h.forwardResume)
	mux.HandleFunc("/api/v1/forward/reset-flow", h.forwardResetFlow)
	mux.HandleFunc("/api/v1/forward/diagnose", h.forwardDiagnose)
	mux.HandleFunc("/api/v1/forward/diagnose/stream", h.forwardDiagnoseStream)
	mux.HandleFunc("/api/v1/forward/update-order", h.forwardUpdateOrder)
	mux.HandleFunc("/api/v1/forward/batch-delete", h.followRelays(h.forwardBatchDelete))
	mux.HandleFunc("/api/v1/forward/batch-pause", h.forwardBatchPause)
	mux.HandleFunc("/api/v1/forward/batch-resume", h.forwardBatchResume)
	mux.HandleFunc("/api/v1/forward/batch-redeploy", h.forwardBatchRedeploy)
	mux.HandleFunc("/api/v1/forward/batch-change-tunnel", h.followRelays(h.forwardBatchChangeTunnel))
	mux.HandleFunc("/api/v1/tunnel/user/tunnel", h.userTunnelVisibleList)
	mux.HandleFunc("/api/v1/open_api/sub_store", h.openAPISubStore)
	mux.HandleFunc("/api/v1/federation/share/list", h.federationShareList)
	mux.HandleFunc("/api/v1/federation/share/create", h.federationShareCreate)
	mux.HandleFunc("/api/v1/federation/share/update", h.federationShareUpdate)
	mux.HandleFunc("/api/v1/federation/share/delete", h.federationShareDelete)
	mux.HandleFunc("/api/v1/federation/share/reset-flow", h.federationShareResetFlow)
	mux.HandleFunc("/api/v1/federation/share/remote-usage/list", h.federationRemoteUsageList)
	mux.HandleFunc("/api/v1/federation/connect", h.authPeer(h.federationConnect))
	mux.HandleFunc("/api/v1/federation/tunnel/create", h.authPeer(h.federationTunnelCreate))
	mux.HandleFunc("/api/v1/federation/runtime/reserve-port", h.authPeer(h.federationRuntimeReservePort))
	mux.HandleFunc("/api/v1/federation/runtime/apply-role", h.authPeer(h.federationRuntimeApplyRole))
	mux.HandleFunc("/api/v1/federation/runtime/release-role", h.authPeer(h.federationRuntimeReleaseRole))
	mux.HandleFunc("/api/v1/federation/runtime/diagnose", h.authPeer(h.federationRuntimeDiagnose))
	mux.HandleFunc("/api/v1/federation/runtime/command", h.authPeer(h.federationRuntimeCommand))
	mux.HandleFunc("/api/v1/federation/node/import", h.nodeImport)

	mux.HandleFunc("/api/v1/node/traffic/month", h.nodeTrafficMonth)
	mux.HandleFunc("/api/v1/monitor/nodes/", h.monitorNodeMetricsHandler)
	mux.HandleFunc("/api/v1/monitor/nodes", h.monitorNodeListHandler)
	mux.HandleFunc("/api/v1/monitor/tunnels", h.monitorTunnelListHandler)
	mux.HandleFunc("/api/v1/monitor/tunnels/quality", h.monitorTunnelQualityHandler)
	mux.HandleFunc("/api/v1/monitor/tunnels/", h.monitorTunnelMetrics)
	mux.HandleFunc("/api/v1/monitor/services", h.monitorServiceListHandler)
	mux.HandleFunc("/api/v1/monitor/services/create", h.monitorServiceCreate)
	mux.HandleFunc("/api/v1/monitor/services/update", h.monitorServiceUpdate)
	mux.HandleFunc("/api/v1/monitor/services/delete", h.monitorServiceDelete)
	mux.HandleFunc("/api/v1/monitor/services/run", h.monitorServiceRun)
	mux.HandleFunc("/api/v1/monitor/services/latest-results", h.monitorServiceLatestResultsHandler)
	mux.HandleFunc("/api/v1/monitor/services/limits", h.monitorServiceLimitsHandler)
	mux.HandleFunc("/api/v1/monitor/services/", h.monitorServiceResultsHandler)

	mux.HandleFunc("/flow/test", h.flowTest)
	mux.HandleFunc("/flow/config", h.flowConfig)
	mux.HandleFunc("/flow/upload", h.flowUpload)
	mux.HandleFunc("/flow/upload/v2", func(w http.ResponseWriter, r *http.Request) { h.serveFlowUpload(w, r, true) })
	mux.HandleFunc("/error", h.errorPage)
}

func (h *Handler) nodeList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	items, err := h.repo.ListNodes()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	h.syncRemoteNodeStatuses(items)
	for _, item := range items {
		id := asInt64(item["id"], 0)
		item["notifyEvents"] = parseNodeNotifyEvents(asString(item["notifyEvents"]))
		if c := parseNodeTargetChoice(asString(item["latencyTargets"])); c != nil {
			item["latencyTargets"] = c
		} else {
			item["latencyTargets"] = nil
		}
		if p, ok := h.nodeLatency.get(id); ok {
			item["latency"] = h.withRoutes(id, p)
		}
		if live := h.wsServer.LastMetric(id); live != nil {
			item["live"] = live
		}
	}

	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) tunnelList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	items, err := h.repo.ListTunnels()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.attachBestExitStates(items)
	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) forwardList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	userID, roleID, err := userRoleFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}

	items, err := h.repo.ListForwards()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if roleID != 0 {
		filtered := make([]map[string]interface{}, 0, len(items))
		for _, item := range items {
			if asInt64(item["userId"], 0) == userID {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	response.WriteJSON(w, response.OK(items))
}

func (h *Handler) openAPISubStore(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		User     string `json:"user"`
		Password string `json:"pwd"`
		Tunnel   string `json:"tunnel"`
	}
	switch r.Method {
	case http.MethodPost:
		if err := decodeJSON(r.Body, &req); err != nil {
			response.WriteJSON(w, response.ErrDefault("请求格式不正确"))
			return
		}
	case http.MethodGet:
		if os.Getenv("QINGZHOU_LEGACY_USAGE_GET") != "1" {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "请改用 POST，在请求正文中提交账号和密码", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		req.User, req.Password, req.Tunnel = q.Get("user"), q.Get("pwd"), q.Get("tunnel")
	default:
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	username := strings.TrimSpace(req.User)
	password := req.Password
	tunnel := strings.TrimSpace(req.Tunnel)
	if tunnel == "" {
		tunnel = "-1"
	}

	if username == "" {
		response.WriteJSON(w, response.ErrDefault("用户不能为空"))
		return
	}
	if strings.TrimSpace(password) == "" {
		response.WriteJSON(w, response.ErrDefault("密码不能为空"))
		return
	}

	// Counted apart from sign-ins: a tool that still has an old password must
	// not lock out the person behind the same address.
	address := signInAddress(r)
	if h.usageTries.start(username, address) > 0 {
		refuseSignIn(w, r, username, 429, "查询过于频繁，请稍后再试")
		return
	}
	user, err := h.repo.GetUserByUsername(username)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if user == nil || user.RoleID != 0 && user.RoleID != auth.RoleMember || user.RoleID == 0 && h.adminPasswordLoginDisabled() {
		checkMissingAccount(password)
		refuseSignIn(w, r, username, -1, "鉴权失败")
		return
	}
	passwordMatched, passwordWasLegacy := security.VerifyPassword(user.Pwd, password)
	if !passwordMatched {
		refuseSignIn(w, r, username, -1, "鉴权失败")
		return
	}
	h.usageTries.passed(username, address)
	if user.Status == 0 {
		response.WriteJSON(w, response.ErrDefault("账号被停用"))
		return
	}
	if passwordWasLegacy {
		hashedPassword, err := security.HashPassword(password)
		if err != nil {
			log.Printf("legacy password rehash skipped user_id=%d path=sub_store err=%v", user.ID, err)
		} else if err := h.repo.UpdateUserPassword(user.ID, hashedPassword, time.Now().UnixMilli()); err != nil {
			log.Printf("legacy password rehash update skipped user_id=%d path=sub_store err=%v", user.ID, err)
		}
	}

	const giga = int64(1024 * 1024 * 1024)
	headerValue := ""

	if tunnel == "-1" && user.RoleID == auth.RoleMember {
		subs, err := h.repo.ListUserSubscriptions(user.ID)
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		up, down, limit, expire := subscriptionTotals(subs)
		headerValue = buildSubscriptionHeader(up, down, limit, expire/1000)
	} else if tunnel == "-1" {
		headerValue = buildSubscriptionHeader(user.InFlow, user.OutFlow, user.Flow*giga, user.ExpTime/1000)
	} else {
		tunnelID, parseErr := strconv.ParseInt(tunnel, 10, 64)
		if parseErr != nil || tunnelID <= 0 {
			response.WriteJSON(w, response.ErrDefault("隧道不存在"))
			return
		}

		ut, err := h.repo.GetUserTunnelByID(tunnelID)
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		if ut == nil {
			response.WriteJSON(w, response.ErrDefault("隧道不存在"))
			return
		}
		if ut.UserID != user.ID {
			response.WriteJSON(w, response.ErrDefault("隧道不存在"))
			return
		}

		headerValue = buildSubscriptionHeader(ut.InFlow, ut.OutFlow, ut.Flow*giga, ut.ExpTime/1000)
	}

	w.Header().Set("subscription-userinfo", headerValue)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(headerValue))
}

func (h *Handler) errorPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("<!DOCTYPE html><html lang='zh-CN'><head><meta charset='UTF-8'><meta name='viewport' content='width=device-width, initial-scale=1.0'><title>错误 404</title></head><body><div style='min-height:100vh;display:flex;align-items:center;justify-content:center;flex-direction:column;font-family:-apple-system,BlinkMacSystemFont,Segoe UI,Arial,sans-serif;'><div style='font-size:6rem;color:#333;font-weight:300;'>404</div><div style='font-size:1.2rem;color:#666;'>你推开了后端的大门，却发现里面只有寂寞。</div></div></body></html>"))
}

func buildSubscriptionHeader(upload, download, total, expire int64) string {
	return fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", upload, download, total, expire)
}

func (h *Handler) userTunnelVisibleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	items, err := h.repo.ListEnabledTunnelSummaries()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(items))
}

func isAdminRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	return ok && claims.RoleID == 0
}

func decodeJSON(body io.ReadCloser, out interface{}) error {
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(out)
}

func parseUserID(sub string) (int64, error) {
	id, err := strconv.ParseInt(sub, 10, 64)
	if err != nil || id <= 0 {
		return 0, strconv.ErrSyntax
	}
	return id, nil
}

func userIDFromRequest(r *http.Request) (int64, error) {
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	if !ok {
		return 0, strconv.ErrSyntax
	}
	return parseUserID(claims.Sub)
}

func userRoleFromRequest(r *http.Request) (int64, int, error) {
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	if !ok {
		return 0, 0, strconv.ErrSyntax
	}
	userID, err := parseUserID(claims.Sub)
	if err != nil {
		return 0, 0, err
	}
	return userID, claims.RoleID, nil
}
