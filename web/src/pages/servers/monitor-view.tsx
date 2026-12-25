import type {
  NodeMetricApiItem,
  ServiceMonitorApiItem,
  ServiceMonitorLimitsApiData,
  ServiceMonitorMutationPayload,
  ServiceMonitorResultApiItem,
} from "@/api/types";

import {
  Activity,
  ArrowLeft,
  Edit,
  MoreHorizontal,
  Play,
  Plus,
  RefreshCw,
  Server,
  Trash2,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

import {
  createServiceMonitor,
  deleteServiceMonitor,
  getNodeMetrics,
  getServiceMonitorLatestResults,
  getServiceMonitorLimits,
  getServiceMonitorList,
  getServiceMonitorResults,
  runServiceMonitor,
  updateServiceMonitor,
} from "@/api";
import { REQUEST_TIMEOUT } from "@/api/error-message";
import { EmptyHint, ListGroup, ListRow } from "@/components/page-kit";
import { useLatestRequest } from "@/hooks/use-latest-request";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { MonitorFormModal } from "@/pages/servers/monitor-form-modal";
import {
  mergeMonitorResults,
  storeMonitorHistory,
  type MonitorResultsCache,
} from "@/pages/servers/monitor-results";
import { MonitorResultsModal } from "@/pages/servers/monitor-results-modal";
import {
  FULL_METRICS_RANGE_MS,
  METRICS_MAX_ROWS,
  MetricType,
  NodeMetricsChartCard,
  NodeMetricsStrip,
  RealtimeNodeMetric,
  formatBytes,
  formatBytesPerSecond,
  formatTimestamp,
  formatUptime,
  getColorByUsage,
} from "@/pages/servers/node-metrics";
import { useNodeRealtime } from "@/pages/servers/use-node-realtime";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card, CardBody, CardHeader } from "@/shadcn-bridge/heroui/card";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import {
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
} from "@/shadcn-bridge/heroui/dropdown";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";

interface MonitorViewProps {
  nodeMap: Map<
    number,
    { id: number; name: string; connectionStatus: string; version?: string }
  >;
  onRefresh?: () => void;
  refreshing?: boolean;
  /** Opens straight into this node's detail, without the overview. */
  focusNodeId?: number | null;
  /** With focusNodeId: the back button leaves the view. */
  onBack?: () => void;
}

const isSupportedMonitorType = (t: string): t is "tcp" | "icmp" =>
  t === "tcp" || t === "icmp";

const DEFAULT_SERVICE_MONITOR_LIMITS: ServiceMonitorLimitsApiData = {
  checkerScanIntervalSec: 1,
  minIntervalSec: 1,
  defaultIntervalSec: 1,
  minTimeoutSec: 1,
  defaultTimeoutSec: 5,
  maxTimeoutSec: 60,
};

export function MonitorView({
  nodeMap,
  onRefresh,
  refreshing,
  focusNodeId = null,
  onBack,
}: MonitorViewProps) {
  const [detailNodeId, setDetailNodeId] = useState<number | null>(focusNodeId);
  const [selectedNodeId, setSelectedNodeId] = useState<number | null>(
    focusNodeId,
  );
  const loadMetricsPending = useRef(0);
  const loadServiceMonitorsPending = useRef(0);
  const loadLatestMonitorResultsPending = useRef(0);

  const [metrics, setMetrics] = useState<NodeMetricApiItem[]>([]);
  const [metricsLoading, setMetricsLoading] = useState(false);
  const [metricsTruncated, setMetricsTruncated] = useState(false);
  const [metricsError, setMetricsError] = useState<string | null>(null);
  const [activeMetricType, setActiveMetricType] = useState<MetricType>("cpu");

  const [metricsRangeMs, setMetricsRangeMs] = useState(60 * 60 * 1000);
  const allReports = metricsRangeMs <= FULL_METRICS_RANGE_MS;
  /** When the newest report on the chart was made. */
  const newestMetric = useRef(0);

  const [serviceMonitors, setServiceMonitors] = useState<
    ServiceMonitorApiItem[]
  >([]);
  const [monitorsLoading, setMonitorsLoading] = useState(false);
  const [, setMonitorsError] = useState<string | null>(null);
  const [, setLatestResultsError] = useState<string | null>(null);
  const [resultCache, setResultCache] = useState<MonitorResultsCache>({
    latest: {},
    chart: null,
    modal: null,
  });
  const historyRequests = useRef({ chart: 0, modal: 0 });

  const [serviceMonitorLimits, setServiceMonitorLimits] =
    useState<ServiceMonitorLimitsApiData | null>(null);

  const [editModalOpen, setEditModalOpen] = useState(false);
  const [editingMonitor, setEditingMonitor] =
    useState<ServiceMonitorApiItem | null>(null);
  const [monitorForm, setMonitorForm] = useState({
    name: "",
    type: "tcp" as "tcp" | "icmp",
    target: "",
    intervalSec: DEFAULT_SERVICE_MONITOR_LIMITS.defaultIntervalSec,
    timeoutSec: DEFAULT_SERVICE_MONITOR_LIMITS.defaultTimeoutSec,
    nodeId: 0,
    enabled: true,
  });
  const [submitLoading, setSubmitLoading] = useState(false);
  const [activeServiceMonitorId, setActiveServiceMonitorId] = useState<
    number | null
  >(null);
  const [serviceMonitorRangeMs, setServiceMonitorRangeMs] = useState(
    60 * 60 * 1000,
  );

  const chartMonitorId =
    detailNodeId == null
      ? null
      : ((
          serviceMonitors.find(
            (m) =>
              m.id === activeServiceMonitorId &&
              (m.nodeId === detailNodeId || m.nodeId === 0),
          ) ??
          serviceMonitors.find(
            (m) => m.nodeId === detailNodeId || m.nodeId === 0,
          )
        )?.id ?? null);

  const [accessDenied, setAccessDenied] = useState<string | null>(null);
  const [resultsModalOpen, setResultsModalOpen] = useState(false);
  const [resultsMonitorId, setResultsMonitorId] = useState<number | null>(null);
  const [resultsLimit, setResultsLimit] = useState(50);
  const [resultsLoading, setResultsLoading] = useState(false);

  const [realtimeNodeStatus, setRealtimeNodeStatus] = useState<
    Record<number, "online" | "offline">
  >({});
  const [realtimeNodeMetrics, setRealtimeNodeMetrics] = useState<
    Record<number, RealtimeNodeMetric>
  >({});

  const nodes = useMemo(() => {
    return Array.from(nodeMap.values()).map((n) => {
      const status = realtimeNodeStatus[n.id];

      if (!status) {
        return n;
      }

      return {
        ...n,
        connectionStatus: status,
      };
    });
  }, [nodeMap, realtimeNodeStatus]);

  const onlineNodes = nodes.filter((n) => n.connectionStatus === "online");
  const preferredNodeId = onlineNodes[0]?.id ?? nodes[0]?.id ?? 0;

  const resolvedServiceMonitorLimits =
    serviceMonitorLimits ?? DEFAULT_SERVICE_MONITOR_LIMITS;

  const handleRealtimeMessage = useCallback((message: any) => {
    const nodeId = Number(message?.id ?? 0);

    if (!nodeId || Number.isNaN(nodeId)) {
      return;
    }

    const type = String(message?.type ?? "");
    const payload = message?.data;

    if (type === "status") {
      const status = Number(payload);

      setRealtimeNodeStatus((prev) => ({
        ...prev,
        [nodeId]: status === 1 ? "online" : "offline",
      }));

      return;
    }

    if (type === "metric") {
      let raw = payload;

      if (typeof raw === "string") {
        try {
          raw = JSON.parse(raw);
        } catch {
          return;
        }
      }
      if (!raw || typeof raw !== "object") {
        return;
      }

      const metric = raw as Record<string, unknown>;
      const receivedAt = Date.now();
      const incomingUptime = Number(metric.uptime ?? 0);

      setRealtimeNodeMetrics((prev) => {
        const normalized: RealtimeNodeMetric = {
          receivedAt,
          cpuUsage: Number(metric.cpuUsage ?? metric.cpu_usage ?? 0),
          memoryUsage: Number(metric.memoryUsage ?? metric.memory_usage ?? 0),
          diskUsage: Number(metric.diskUsage ?? metric.disk_usage ?? 0),
          netInBytes: Number(metric.netInBytes ?? metric.bytes_received ?? 0),
          netOutBytes: Number(
            metric.netOutBytes ?? metric.bytes_transmitted ?? 0,
          ),
          netInSpeed: Number(metric.netInSpeed ?? metric.net_in_speed ?? 0),
          netOutSpeed: Number(metric.netOutSpeed ?? metric.net_out_speed ?? 0),
          load1: Number(metric.load1 ?? 0),
          load5: Number(metric.load5 ?? 0),
          load15: Number(metric.load15 ?? 0),
          tcpConns: Number(metric.tcpConns ?? metric.tcp_conns ?? 0),
          udpConns: Number(metric.udpConns ?? metric.udp_conns ?? 0),
          uptime: incomingUptime || prev[nodeId]?.uptime || 0,
        };

        return {
          ...prev,
          [nodeId]: normalized,
        };
      });
      setRealtimeNodeStatus((prev) => ({
        ...prev,
        [nodeId]: "online",
      }));

      return;
    }

    if (type === "info") {
      setRealtimeNodeStatus((prev) => ({
        ...prev,
        [nodeId]: "online",
      }));
    }
  }, []);

  const realtime = useNodeRealtime({
    onMessage: handleRealtimeMessage,
    enabled: !accessDenied,
  });
  const { wsConnected } = realtime;
  // The small status dot shows the first connection too.
  const wsConnecting = realtime.wsConnecting || realtime.wsStarting;

  useEffect(() => {
    if (!selectedNodeId && preferredNodeId > 0) {
      setSelectedNodeId(preferredNodeId);
    }
  }, [preferredNodeId, selectedNodeId]);

  const beginMetricsRequest = useLatestRequest(
    `${selectedNodeId}:${metricsRangeMs}`,
  );

  const loadMetrics = useCallback(
    async (nodeId: number, options?: { silent?: boolean }) => {
      if (options?.silent && loadMetricsPending.current > 0) return;
      loadMetricsPending.current += 1;
      const silent = options?.silent ?? false;
      const isCurrent = beginMetricsRequest();

      if (!silent) setMetricsLoading(true);
      try {
        const end = Date.now();
        const oldest = end - metricsRangeMs;
        // A poll asks only for what is new. Averages are different every
        // time, so they are read as a whole.
        const append = silent && allReports && newestMetric.current > 0;
        const start = append
          ? Math.max(oldest, newestMetric.current + 1)
          : oldest;
        const response = await getNodeMetrics(nodeId, start, end).finally(
          () => {
            loadMetricsPending.current -= 1;
          },
        );

        if (!isCurrent()) return;

        if (response.code === 0 && Array.isArray(response.data)) {
          setAccessDenied(null);
          setMetricsError(null);
          const ordered = [...response.data].sort(
            (a, b) => a.timestamp - b.timestamp,
          );

          if (ordered.length) {
            newestMetric.current = ordered[ordered.length - 1].timestamp;
          }
          if (append) {
            setMetrics((held) => [
              ...held.filter((m) => m.timestamp >= oldest),
              ...ordered,
            ]);
          } else {
            setMetricsTruncated(ordered.length >= METRICS_MAX_ROWS);
            setMetrics(ordered);
          }

          return;
        }
        if (response.code === 403) {
          setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");
          setMetricsTruncated(false);
          setMetricsError(null);

          return;
        }
        setMetricsTruncated(false);
        const msg = response.msg || "加载指标失败";
        const friendlyMsg =
          msg === REQUEST_TIMEOUT ? "加载指标超时，请缩小时间范围后重试" : msg;

        setMetricsError(friendlyMsg);
        if (!silent) toast.error(friendlyMsg);
      } catch {
        if (!isCurrent()) return;
        setMetricsTruncated(false);
        if (!silent) setMetricsError("加载指标失败");
      } finally {
        if (isCurrent()) setMetricsLoading(false);
      }
    },
    [metricsRangeMs, allReports, beginMetricsRequest],
  );

  useEffect(() => {
    newestMetric.current = 0;
    setMetrics([]);
    setMetricsError(null);
    setMetricsTruncated(false);
    setMetricsLoading(false);
  }, [selectedNodeId, metricsRangeMs]);

  const loadServiceMonitors = useCallback(
    async (options?: { silent?: boolean }) => {
      if (options?.silent && loadServiceMonitorsPending.current > 0) return;
      loadServiceMonitorsPending.current += 1;
      const silent = options?.silent ?? false;

      if (!silent) setMonitorsLoading(true);
      try {
        const response = await getServiceMonitorList();

        if (response.code === 0 && response.data) {
          setAccessDenied(null);
          setMonitorsError(null);
          setServiceMonitors(response.data);

          return;
        }
        if (response.code === 403) {
          setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");
          setMonitorsError(null);

          return;
        }
        setMonitorsError(response.msg || "加载服务监控失败");
        if (!silent) toast.error(response.msg || "加载服务监控失败");
      } catch {
        if (!silent) setMonitorsError("加载服务监控失败");
      } finally {
        if (!silent) setMonitorsLoading(false);
        loadServiceMonitorsPending.current -= 1;
      }
    },
    [],
  );

  const loadServiceMonitorLimits = useCallback(async () => {
    try {
      const response = await getServiceMonitorLimits();

      if (response.code === 0 && response.data) {
        setAccessDenied(null);
        setServiceMonitorLimits(response.data);

        return;
      }
      if (response.code === 403) {
        setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");

        return;
      }
    } catch {
      toast.error("加载服务监控限制失败，已使用默认值");
    }
  }, []);

  const loadMonitorResults = useCallback(
    async (
      monitorId: number,
      options?: { rangeMs?: number; limit?: number },
    ) => {
      const target = options?.rangeMs != null ? "chart" : "modal";
      const request = ++historyRequests.current[target];
      const current = () => request === historyRequests.current[target];
      const end = Date.now();

      if (target === "modal") setResultsLoading(true);
      try {
        const response = await getServiceMonitorResults(
          monitorId,
          options?.rangeMs != null
            ? { start: end - options.rangeMs, end }
            : { limit: options?.limit ?? 100 },
        );

        if (!current()) return;
        if (response.code === 0 && response.data) {
          setResultCache((prev) =>
            storeMonitorHistory(
              prev,
              target,
              { monitorId, ...options },
              response.data,
              Date.now(),
            ),
          );

          return;
        }
        if (response.code === 403) {
          setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");
        }
      } catch {
        if (current()) toast.error("加载监控记录失败");
      } finally {
        if (target === "modal" && current()) setResultsLoading(false);
      }
    },
    [],
  );

  const loadLatestMonitorResults = useCallback(async (silent = false) => {
    if (silent && loadLatestMonitorResultsPending.current > 0) return;
    loadLatestMonitorResultsPending.current += 1;

    try {
      const response = await getServiceMonitorLatestResults();

      if (response.code === 0 && Array.isArray(response.data)) {
        setAccessDenied(null);
        setLatestResultsError(null);
        setResultCache((prev) =>
          mergeMonitorResults(prev, response.data, Date.now(), true),
        );

        return;
      }
      if (response.code === 403) {
        setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");
        setLatestResultsError(null);

        return;
      }

      setLatestResultsError(response.msg || "加载最新监控结果失败");
    } catch {
      setLatestResultsError("加载最新监控结果失败");
    } finally {
      loadLatestMonitorResultsPending.current -= 1;
    }
  }, []);

  const loadResultsForModal = useCallback(async () => {
    if (!resultsMonitorId) return;
    await loadMonitorResults(resultsMonitorId, { limit: resultsLimit });
  }, [loadMonitorResults, resultsLimit, resultsMonitorId]);

  useEffect(() => {
    void loadServiceMonitors();
    void loadServiceMonitorLimits();
    void loadLatestMonitorResults();
  }, [loadLatestMonitorResults, loadServiceMonitorLimits, loadServiceMonitors]);

  useVisiblePolling(
    useCallback(
      () => loadServiceMonitors({ silent: true }),
      [loadServiceMonitors],
    ),
    60_000,
  );
  useVisiblePolling(
    useCallback(
      () => loadLatestMonitorResults(true),
      [loadLatestMonitorResults],
    ),
    5_000,
    serviceMonitors.length > 0,
  );

  useEffect(() => {
    if (selectedNodeId) {
      loadMetrics(selectedNodeId);
    }
  }, [selectedNodeId, loadMetrics]);

  useVisiblePolling(
    useCallback(async () => {
      if (selectedNodeId) await loadMetrics(selectedNodeId, { silent: true });
    }, [selectedNodeId, loadMetrics]),
    allReports ? 15_000 : 60_000,
  );

  useEffect(() => {
    if (resultsModalOpen && resultsMonitorId) void loadResultsForModal();
    else setResultsLoading(false);

    return () => {
      historyRequests.current.modal += 1;
    };
  }, [resultsModalOpen, resultsMonitorId, resultsLimit, loadResultsForModal]);

  useEffect(() => {
    setResultCache((prev) => ({ ...prev, chart: null }));
    if (chartMonitorId)
      void loadMonitorResults(chartMonitorId, {
        rangeMs: serviceMonitorRangeMs,
      });

    return () => {
      historyRequests.current.chart += 1;
    };
  }, [chartMonitorId, serviceMonitorRangeMs, loadMonitorResults]);

  const chartData = useMemo(
    () =>
      metrics.map((m) => ({
        time: formatTimestamp(m.timestamp, metricsRangeMs),
        cpu: m.cpuUsage,
        memory: m.memoryUsage,
        disk: m.diskUsage,
        netIn: m.netInSpeed,
        netOut: m.netOutSpeed,
        load1: m.load1,
        load5: m.load5,
        load15: m.load15,
        tcp: m.tcpConns,
        udp: m.udpConns,
      })),
    [metrics, metricsRangeMs],
  );

  const handleOpenEditModal = (monitor?: ServiceMonitorApiItem) => {
    if (monitor) {
      if (!isSupportedMonitorType(monitor.type)) {
        toast.error("该监控类型已不支持，仅支持删除");

        return;
      }
      setEditingMonitor(monitor);
      setMonitorForm({
        name: monitor.name,
        type: monitor.type as "tcp" | "icmp",
        target: monitor.target,
        intervalSec: monitor.intervalSec,
        timeoutSec: monitor.timeoutSec,
        nodeId: monitor.nodeId,
        enabled: monitor.enabled === 1,
      });
    } else {
      setEditingMonitor(null);
      setMonitorForm({
        name: "",
        type: "tcp",
        target: "",
        intervalSec: resolvedServiceMonitorLimits.defaultIntervalSec,
        timeoutSec: resolvedServiceMonitorLimits.defaultTimeoutSec,
        nodeId: 0,
        enabled: true,
      });
    }
    setEditModalOpen(true);
  };

  const handleSubmitMonitor = async () => {
    if (!monitorForm.name || !monitorForm.target) {
      toast.error("请填写完整信息");

      return;
    }

    if (
      monitorForm.type === "icmp" &&
      (!monitorForm.nodeId || monitorForm.nodeId <= 0)
    ) {
      toast.error("ICMP 监控必须选择执行服务器");

      return;
    }

    if (monitorForm.intervalSec < resolvedServiceMonitorLimits.minIntervalSec) {
      toast.error(
        `检查间隔不能小于 ${resolvedServiceMonitorLimits.minIntervalSec}s`,
      );

      return;
    }

    if (
      monitorForm.timeoutSec < resolvedServiceMonitorLimits.minTimeoutSec ||
      monitorForm.timeoutSec > resolvedServiceMonitorLimits.maxTimeoutSec
    ) {
      toast.error(
        `超时时间需在 ${resolvedServiceMonitorLimits.minTimeoutSec}-${resolvedServiceMonitorLimits.maxTimeoutSec}s 范围内`,
      );

      return;
    }

    setSubmitLoading(true);
    try {
      const payload: ServiceMonitorMutationPayload = {
        name: monitorForm.name,
        type: monitorForm.type,
        target: monitorForm.target,
        intervalSec: monitorForm.intervalSec,
        timeoutSec: monitorForm.timeoutSec,
        nodeId: monitorForm.nodeId,
        enabled: monitorForm.enabled ? 1 : 0,
      };

      if (editingMonitor) {
        const response = await updateServiceMonitor({
          ...payload,
          id: editingMonitor.id,
        });

        if (response.code === 0) {
          toast.success("更新成功");
        } else {
          toast.error(response.msg || "更新失败");
        }
      } else {
        const response = await createServiceMonitor(payload);

        if (response.code === 0) {
          toast.success("创建成功");
        } else {
          toast.error(response.msg || "创建失败");
        }
      }

      setEditModalOpen(false);
      void loadServiceMonitors();
      void loadLatestMonitorResults();
    } catch {
      toast.error("操作失败");
    } finally {
      setSubmitLoading(false);
    }
  };

  const handleDeleteMonitor = async (id: number) => {
    if (!confirm("确定删除该监控项?")) return;
    try {
      const response = await deleteServiceMonitor(id);

      if (response.code === 0) {
        toast.success("删除成功");
        void loadServiceMonitors();
        void loadLatestMonitorResults();
      } else {
        toast.error(response.msg || "删除失败");
      }
    } catch {
      toast.error("删除失败");
    }
  };

  const handleRunMonitor = async (id: number) => {
    try {
      const response = await runServiceMonitor(id);

      if (response.code === 0) {
        const ok = response.data?.success === 1;

        if (ok) {
          toast.success("检查成功");
        } else {
          toast.error(response.data?.errorMessage || "检查失败");
        }

        if (response.data) {
          const latest = response.data;

          setResultCache((prev) =>
            mergeMonitorResults(prev, [latest], Date.now()),
          );
        }

        void loadLatestMonitorResults();
        if (resultsMonitorId === id && resultsModalOpen) {
          void loadResultsForModal();
        }
      } else if (response.code === 403) {
        setAccessDenied(response.msg || "暂无监控权限，请联系管理员授权");
      } else {
        toast.error(response.msg || "执行失败");
      }
    } catch {
      toast.error("执行失败");
    }
  };

  const openResultsModal = (monitorId: number) => {
    setResultsMonitorId(monitorId);
    setResultsModalOpen(true);
  };

  const getLatestResult = (
    monitorId: number,
  ): ServiceMonitorResultApiItem | null => {
    return resultCache.latest[monitorId] ?? null;
  };

  const resultsMonitor =
    resultsMonitorId != null
      ? serviceMonitors.find((m) => m.id === resultsMonitorId) || null
      : null;
  const modalResults =
    resultCache.modal?.monitorId === resultsMonitorId &&
    resultCache.modal?.limit === resultsLimit
      ? resultCache.modal.results
      : [];

  const resolveMonitorIntervalSec = useCallback(
    (monitor: ServiceMonitorApiItem) => {
      let interval = Number(monitor.intervalSec ?? 0);

      if (!interval || interval <= 0) {
        interval = resolvedServiceMonitorLimits.defaultIntervalSec;
      }

      return Math.max(interval, resolvedServiceMonitorLimits.minIntervalSec);
    },
    [
      resolvedServiceMonitorLimits.defaultIntervalSec,
      resolvedServiceMonitorLimits.minIntervalSec,
    ],
  );

  // Backend batches DB writes every 30s, but latest API reads from in-memory cache.
  // The cache timestamp reflects the real check time (every ~1s), so stale detection
  // should still allow for the batch report interval + scan jitter.
  const SERVICE_MONITOR_REPORT_INTERVAL_MS = 30_000; // matches backend serviceMonitorReportInterval

  const isResultStale = useCallback(
    (
      monitor: ServiceMonitorApiItem,
      latestResult: ServiceMonitorResultApiItem | null,
    ) => {
      if (monitor.enabled !== 1) {
        return false;
      }
      if (!latestResult || !latestResult.timestamp) {
        return false;
      }

      const intervalMs = resolveMonitorIntervalSec(monitor) * 1000;
      // Budget = batch report interval + one check interval + scan jitter + grace
      const budgetMs =
        SERVICE_MONITOR_REPORT_INTERVAL_MS +
        intervalMs +
        resolvedServiceMonitorLimits.checkerScanIntervalSec * 1000 +
        5000;

      return Date.now() - latestResult.timestamp > budgetMs;
    },
    [
      resolveMonitorIntervalSec,
      resolvedServiceMonitorLimits.checkerScanIntervalSec,
    ],
  );

  const monitorSummary = useMemo(() => {
    let disabled = 0;
    let ok = 0;
    let fail = 0;
    let unknown = 0;
    let stale = 0;

    serviceMonitors.forEach((m) => {
      if (m.enabled !== 1) {
        disabled += 1;

        return;
      }

      const latest = getLatestResult(m.id);

      if (!latest) {
        unknown += 1;

        return;
      }

      if (isResultStale(m, latest)) {
        stale += 1;
      }
      if (latest.success === 1) {
        ok += 1;
      } else {
        fail += 1;
      }
    });

    return { disabled, ok, fail, unknown, stale };
  }, [getLatestResult, isResultStale, serviceMonitors]);

  const detailNode =
    detailNodeId != null ? nodes.find((n) => n.id === detailNodeId) : null;
  const detailRealtimeMetric =
    detailNodeId != null ? realtimeNodeMetrics[detailNodeId] || null : null;

  // Service monitors filtered for the detail node (0 = panel-executed, show all in that case)
  const detailServiceMonitors =
    detailNodeId != null
      ? serviceMonitors.filter(
          (m) => m.nodeId === detailNodeId || m.nodeId === 0,
        )
      : serviceMonitors;

  return (
    <div className="space-y-4">
      {accessDenied && (
        <Card>
          <CardHeader className="flex flex-row items-center gap-2">
            <Activity className="w-5 h-5 text-warning" />
            <h3 className="text-lg font-semibold">监控权限</h3>
          </CardHeader>
          <CardBody>
            <div className="text-sm text-default-600">{accessDenied}</div>
            <div className="text-xs text-default-500 mt-2">
              如需使用监控功能，请联系管理员在用户页面授予监控权限。
            </div>
          </CardBody>
        </Card>
      )}

      {/* ====== GRID/LIST VIEW ====== */}
      {!accessDenied && !detailNodeId && (
        <>
          <div className="flex items-center gap-2">
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-default-500">
              <span className="flex items-center gap-1.5">
                <span
                  className={`h-2 w-2 rounded-full ${wsConnected ? "bg-success" : wsConnecting ? "bg-warning" : "bg-default-300"}`}
                />
                {wsConnected
                  ? "实时已连接"
                  : wsConnecting
                    ? "实时连接中"
                    : "实时未连接"}
              </span>
              <span>
                在线 {onlineNodes.length}/{nodes.length}
              </span>
              <span>
                服务监控 成功 {monitorSummary.ok} · 失败 {monitorSummary.fail}
              </span>
              {monitorSummary.stale > 0 && (
                <span className="text-warning">
                  陈旧 {monitorSummary.stale}
                </span>
              )}
            </div>
            {onRefresh && (
              <Button
                className="shrink-0 gap-1"
                isLoading={refreshing}
                size="sm"
                startContent={
                  refreshing ? undefined : <RefreshCw className="h-4 w-4" />
                }
                variant="flat"
                onPress={onRefresh}
              >
                刷新
              </Button>
            )}
          </div>

          {nodes.length === 0 ? (
            <EmptyHint text="暂无服务器" />
          ) : (
            <ListGroup>
              {nodes.map((node) => {
                const metric = realtimeNodeMetrics[node.id] || null;
                const isOnline = node.connectionStatus === "online";
                const live = isOnline && metric;

                return (
                  <ListRow
                    key={node.id}
                    footer={live ? <NodeMetricsStrip metric={metric} /> : null}
                    meta={
                      live ? (
                        // Wider screens show these in the metrics strip.
                        <span className="md:hidden">
                          {[
                            `TCP ${metric.tcpConns} · UDP ${metric.udpConns}`,
                            `运行 ${formatUptime(metric.uptime)}`,
                            `流量 ↑${formatBytes(metric.netOutBytes)} ↓${formatBytes(metric.netInBytes)}`,
                          ].join(" · ")}
                        </span>
                      ) : isOnline ? (
                        "在线 · 等待指标"
                      ) : (
                        "离线"
                      )
                    }
                    status={isOnline ? "ok" : "bad"}
                    statusTitle={isOnline ? "在线" : "离线"}
                    title={node.name}
                    onPress={() => {
                      setDetailNodeId(node.id);
                      setSelectedNodeId(node.id);
                    }}
                  />
                );
              })}
            </ListGroup>
          )}
        </>
      )}

      {/* ====== DETAIL VIEW ====== */}
      {!accessDenied && detailNodeId && (
        <>
          {/* Header */}
          <div className="flex items-center gap-3 flex-wrap">
            <Button
              size="sm"
              variant="flat"
              onPress={() => (onBack ? onBack() : setDetailNodeId(null))}
            >
              <ArrowLeft className="w-4 h-4" />
              {onBack ? "返回服务器" : "返回总览"}
            </Button>
            <div className="flex items-center gap-2">
              <Server
                className={`w-5 h-5 ${detailNode?.connectionStatus === "online" ? "text-success" : "text-default-400"}`}
              />
              <h3 className="text-lg font-semibold">
                {detailNode?.name || `服务器 #${detailNodeId}`}
              </h3>
              <Chip
                color={
                  detailNode?.connectionStatus === "online"
                    ? "success"
                    : "danger"
                }
                size="sm"
                variant="flat"
              >
                {detailNode?.connectionStatus === "online" ? "在线" : "离线"}
              </Chip>
            </div>
            <div className="flex items-center gap-2 text-xs text-default-500 ml-auto">
              <div
                className={`w-2 h-2 rounded-full ${wsConnected ? "bg-success" : wsConnecting ? "bg-warning" : "bg-default-300"}`}
              />
              <span>
                {wsConnected
                  ? "实时已连接"
                  : wsConnecting
                    ? "实时连接中"
                    : "实时未连接"}
              </span>
            </div>
          </div>

          {/* Realtime KPI cards */}
          {detailRealtimeMetric && (
            <div className="grid grid-cols-3 gap-2 lg:grid-cols-6">
              {[
                {
                  label: "CPU",
                  value: `${detailRealtimeMetric.cpuUsage.toFixed(1)}%`,
                  color: getColorByUsage(detailRealtimeMetric.cpuUsage),
                },
                {
                  label: "内存",
                  value: `${detailRealtimeMetric.memoryUsage.toFixed(1)}%`,
                  color: getColorByUsage(detailRealtimeMetric.memoryUsage),
                },
                {
                  label: "磁盘",
                  value: `${detailRealtimeMetric.diskUsage.toFixed(1)}%`,
                  color: getColorByUsage(detailRealtimeMetric.diskUsage),
                },
                {
                  label: "↓ 下行",
                  value: formatBytesPerSecond(detailRealtimeMetric.netInSpeed),
                  color: "success" as const,
                },
                {
                  label: "↑ 上行",
                  value: formatBytesPerSecond(detailRealtimeMetric.netOutSpeed),
                  color: "primary" as const,
                },
                {
                  label: "运行时间",
                  value: formatUptime(detailRealtimeMetric.uptime),
                  color: "default" as const,
                },
              ].map((item) => (
                <div
                  key={item.label}
                  className="min-w-0 rounded-lg border border-divider px-3 py-2"
                >
                  <div className="truncate text-xs text-default-500">
                    {item.label}
                  </div>
                  <div
                    className={`truncate font-mono text-sm font-semibold ${item.color === "danger" ? "text-danger" : item.color === "warning" ? "text-warning" : ""}`}
                  >
                    {item.value}
                  </div>
                </div>
              ))}
            </div>
          )}

          {/* Node metrics chart */}
          <NodeMetricsChartCard
            activeMetricType={activeMetricType}
            data={chartData}
            error={metricsError}
            loading={metricsLoading}
            maxRows={METRICS_MAX_ROWS}
            nodeId={selectedNodeId}
            rangeMs={metricsRangeMs}
            truncated={metricsTruncated}
            onMetricTypeChange={setActiveMetricType}
            onRangeChange={setMetricsRangeMs}
            onRefresh={loadMetrics}
          />

          {/* Service monitors chart – same style as node metrics */}
          {(() => {
            // Resolve which monitor is active
            const resolvedActiveMonitor =
              detailServiceMonitors.find(
                (m) => m.id === activeServiceMonitorId,
              ) ||
              detailServiceMonitors[0] ||
              null;
            const resolvedActiveMonitorId = resolvedActiveMonitor?.id ?? null;
            const activeLatestResult =
              resolvedActiveMonitorId != null
                ? getLatestResult(resolvedActiveMonitorId)
                : null;
            const activeStale = resolvedActiveMonitor
              ? isResultStale(resolvedActiveMonitor, activeLatestResult)
              : false;
            const activeResults =
              resultCache.chart?.monitorId === resolvedActiveMonitorId &&
              resultCache.chart?.rangeMs === serviceMonitorRangeMs
                ? resultCache.chart.results
                : [];
            const activeLatencyData = [...activeResults].reverse().map((r) => ({
              time: formatTimestamp(r.timestamp, serviceMonitorRangeMs),
              latency: r.success === 1 ? r.latencyMs : null,
              success: r.success,
            }));

            return (
              <Card>
                <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
                  <h3 className="text-base font-semibold">服务监控图表</h3>
                  <div className="flex items-center gap-2">
                    <Select
                      className="w-28"
                      selectedKeys={[String(serviceMonitorRangeMs)]}
                      onSelectionChange={(keys) => {
                        const v = Number(Array.from(keys)[0]);

                        if (v > 0) setServiceMonitorRangeMs(v);
                      }}
                    >
                      <SelectItem key={String(60 * 60 * 1000)}>
                        1小时
                      </SelectItem>
                      <SelectItem key={String(6 * 60 * 60 * 1000)}>
                        6小时
                      </SelectItem>
                      <SelectItem key={String(24 * 60 * 60 * 1000)}>
                        24小时
                      </SelectItem>
                    </Select>
                    {resolvedActiveMonitorId != null && (
                      <Button
                        size="sm"
                        variant="flat"
                        onPress={() => {
                          void loadMonitorResults(resolvedActiveMonitorId, {
                            rangeMs: serviceMonitorRangeMs,
                          });
                        }}
                      >
                        <RefreshCw className="w-4 h-4" />
                        刷新
                      </Button>
                    )}
                    <Button
                      color="primary"
                      size="sm"
                      variant="flat"
                      onPress={() => handleOpenEditModal()}
                    >
                      <Plus className="w-4 h-4" />
                      添加监控
                    </Button>
                  </div>
                </CardHeader>
                <CardBody className="space-y-4">
                  {monitorsLoading ? (
                    <div className="flex justify-center py-8">
                      <RefreshCw className="w-6 h-6 animate-spin" />
                    </div>
                  ) : detailServiceMonitors.length > 0 ? (
                    <>
                      {/* Monitor switcher buttons – like metric type tabs */}
                      <div className="flex flex-wrap gap-2">
                        {detailServiceMonitors.map((monitor) => {
                          const lr = getLatestResult(monitor.id);
                          const isActive =
                            monitor.id === resolvedActiveMonitorId;

                          return (
                            <Button
                              key={monitor.id}
                              color={isActive ? "primary" : "default"}
                              size="sm"
                              variant={isActive ? "solid" : "flat"}
                              onPress={() => {
                                setActiveServiceMonitorId(monitor.id);
                              }}
                            >
                              <div
                                className={`w-2 h-2 rounded-full shrink-0 mr-1 ${
                                  monitor.enabled !== 1
                                    ? "bg-default-300"
                                    : !lr
                                      ? "bg-default-400"
                                      : lr.success === 1
                                        ? isActive
                                          ? "bg-white"
                                          : "bg-success"
                                        : isActive
                                          ? "bg-white"
                                          : "bg-danger"
                                }`}
                              />
                              {monitor.name}
                            </Button>
                          );
                        })}
                      </div>

                      {/* Active monitor info bar */}
                      {resolvedActiveMonitor && (
                        <div className="flex items-center justify-between gap-3 rounded-lg border border-divider px-3 py-2">
                          <div className="flex items-center gap-3 min-w-0 flex-wrap">
                            <Chip color="primary" size="sm" variant="flat">
                              {resolvedActiveMonitor.type.toUpperCase()}
                            </Chip>
                            <span className="font-mono text-xs text-default-500">
                              {resolvedActiveMonitor.target}
                            </span>
                            <span className="text-xs text-default-500">
                              每 {resolvedActiveMonitor.intervalSec} 秒测试一次
                            </span>
                            {activeLatestResult?.success === 1 ? (
                              <span className="font-mono text-xs font-semibold text-success">
                                {activeLatestResult.latencyMs.toFixed(0)}ms
                              </span>
                            ) : activeLatestResult ? (
                              <span className="text-xs font-semibold text-danger">
                                连不上
                              </span>
                            ) : null}
                            {activeStale ? (
                              <Chip color="warning" size="sm" variant="flat">
                                陈旧
                              </Chip>
                            ) : null}
                            {resolvedActiveMonitor.enabled !== 1 ? (
                              <Chip color="default" size="sm" variant="flat">
                                已禁用
                              </Chip>
                            ) : null}
                          </div>
                          <Dropdown>
                            <DropdownTrigger>
                              <Button
                                className="shrink-0"
                                size="sm"
                                startContent={
                                  <MoreHorizontal className="h-4 w-4" />
                                }
                                variant="flat"
                              >
                                操作
                              </Button>
                            </DropdownTrigger>
                            <DropdownMenu>
                              <DropdownItem
                                startContent={<Play className="w-4 h-4" />}
                                onPress={() =>
                                  resolvedActiveMonitorId != null &&
                                  handleRunMonitor(resolvedActiveMonitorId)
                                }
                              >
                                立即检查
                              </DropdownItem>
                              <DropdownItem
                                startContent={<Activity className="w-4 h-4" />}
                                onPress={() =>
                                  resolvedActiveMonitorId != null &&
                                  openResultsModal(resolvedActiveMonitorId)
                                }
                              >
                                查看记录
                              </DropdownItem>
                              <DropdownItem
                                startContent={<Edit className="w-4 h-4" />}
                                onPress={() =>
                                  resolvedActiveMonitor &&
                                  handleOpenEditModal(resolvedActiveMonitor)
                                }
                              >
                                编辑
                              </DropdownItem>
                              <DropdownItem
                                className="text-danger"
                                color="danger"
                                startContent={<Trash2 className="w-4 h-4" />}
                                onPress={() =>
                                  resolvedActiveMonitorId != null &&
                                  handleDeleteMonitor(resolvedActiveMonitorId)
                                }
                              >
                                删除
                              </DropdownItem>
                            </DropdownMenu>
                          </Dropdown>
                        </div>
                      )}

                      {/* Chart area – same h-64 as node metrics */}
                      {activeLatencyData.length > 0 ? (
                        <div className="h-64">
                          <ResponsiveContainer height="100%" width="100%">
                            <LineChart data={activeLatencyData}>
                              <CartesianGrid
                                stroke="currentColor"
                                strokeDasharray="3 3"
                                strokeOpacity={0.15}
                                vertical={false}
                              />
                              <XAxis dataKey="time" fontSize={12} />
                              <YAxis
                                fontSize={12}
                                tickFormatter={(v: number) =>
                                  `${Math.round(v)}ms`
                                }
                              />
                              <Tooltip
                                contentStyle={{
                                  backgroundColor: "rgba(0,0,0,0.8)",
                                  border: "none",
                                  borderRadius: "8px",
                                }}
                                formatter={(value: unknown) => [
                                  `${Number(value).toFixed(0)}ms`,
                                  "延迟",
                                ]}
                                labelStyle={{ color: "#fff" }}
                              />
                              <Line
                                connectNulls={false}
                                dataKey="latency"
                                dot={false}
                                name="延迟"
                                stroke="#10b981"
                                strokeWidth={2}
                                type="monotone"
                              />
                            </LineChart>
                          </ResponsiveContainer>
                        </div>
                      ) : (
                        <div className="text-center py-8 text-default-500">
                          暂无检查记录
                        </div>
                      )}
                    </>
                  ) : (
                    <div className="text-center py-8 text-default-500">
                      暂无服务监控，点击&quot;添加监控&quot;创建
                    </div>
                  )}
                </CardBody>
              </Card>
            );
          })()}
        </>
      )}

      <MonitorResultsModal
        handleRunMonitor={handleRunMonitor}
        loadResultsForModal={loadResultsForModal}
        modalResults={modalResults}
        nodeMap={nodeMap}
        resultsLimit={resultsLimit}
        resultsLoading={resultsLoading}
        resultsModalOpen={resultsModalOpen}
        resultsMonitor={resultsMonitor}
        resultsMonitorId={resultsMonitorId}
        setResultsLimit={setResultsLimit}
        setResultsModalOpen={setResultsModalOpen}
        setResultsMonitorId={setResultsMonitorId}
      />

      <MonitorFormModal
        editModalOpen={editModalOpen}
        editingMonitor={editingMonitor}
        handleSubmitMonitor={handleSubmitMonitor}
        monitorForm={monitorForm}
        onlineNodes={onlineNodes}
        resolvedServiceMonitorLimits={resolvedServiceMonitorLimits}
        setEditModalOpen={setEditModalOpen}
        setMonitorForm={setMonitorForm}
        submitLoading={submitLoading}
      />
    </div>
  );
}
