import type { DashboardData, DashboardInbound, SubTrafficRange } from "@/api";

import { useCallback, useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Activity,
  ChevronRight,
  CircleCheck,
  Globe2,
  Network,
  Rss,
  Server,
} from "lucide-react";

import { getDashboard } from "@/api";
import { statusPageUrl } from "@/api/network";
import { AnimatedPage } from "@/components/animated-page";
import { useBrandValue } from "@/config/site";
import { useTrafficSummary } from "@/hooks/use-traffic-summary";
import { PageLoadingState } from "@/components/page-state";
import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { kernelStatusText } from "@/pages/nodes/presets";
import { Button } from "@/shadcn-bridge/heroui/button";
import { getSessionName } from "@/utils/session";
import { formatTraffic } from "@/utils/traffic";

const DAY = 86400000;
const SOON = 3 * DAY;

function daysLeft(ms: number): string {
  const d = Math.ceil((ms - Date.now()) / DAY);

  return d <= 0 ? "已到期" : `剩 ${d} 天`;
}

function timeGreeting(): string {
  const h = new Date().getHours();

  if (h < 6) return "夜深了";
  if (h < 12) return "早上好";
  if (h < 18) return "下午好";

  return "晚上好";
}

interface Issue {
  kind: IssueKind;
  id: number;
  level: "danger" | "warning";
  name: string;
  detail: string;
}

type IssueKind =
  | "offline"
  | "expired"
  | "expiring"
  | "kernel"
  | "inbound"
  | "exit"
  | "policyexit"
  | "probe"
  | "subflow"
  | "subexpire";

const KINDS: Record<
  IssueKind,
  { label: (n: number) => string; hint: string; path: string }
> = {
  offline: {
    label: (n) => `${n} 个服务器离线`,
    hint: "请检查服务器上的 Agent 是否在运行",
    path: "/node",
  },
  expired: {
    label: (n) => `${n} 个服务器已到期`,
    hint: "续费后在服务器里更新到期时间",
    path: "/node",
  },
  expiring: {
    label: (n) => `${n} 个服务器即将到期`,
    hint: "3 天内到期",
    path: "/node",
  },
  kernel: {
    label: (n) => `${n} 个内核待同步或出错`,
    hint: "在服务器 → 内核里查看日志",
    path: "/node",
  },
  inbound: {
    label: (n) => `${n} 个节点未运行`,
    hint: "内核已停止、等待下发，或端口被占用，点开节点查看原因",
    path: "/inbound",
  },
  exit: {
    label: (n) => `${n} 个节点的出口不可用`,
    hint: "流量走不出去，请恢复出口或换一个",
    path: "/inbound",
  },
  policyexit: {
    label: (n) => `${n} 条策略的出口不可用`,
    hint: "策略送往这些出口的流量不通",
    path: "/policies",
  },
  probe: {
    label: (n) => `${n} 个节点连不上`,
    hint: "从面板服务器检测",
    path: "/inbound",
  },
  subflow: {
    label: (n) => `${n} 条订阅用量已达 90%`,
    hint: "用量达到上限后自动停用独立凭据",
    path: "/subscription",
  },
  subexpire: {
    label: (n) => `${n} 条订阅临期或已过期`,
    hint: "3 天内到期或已到期",
    path: "/subscription",
  },
};

function KpiCard({
  label,
  icon,
  value,
  total,
  unit,
  foot,
  footTone,
  footRight,
  onPress,
}: {
  label: string;
  icon: React.ReactNode;
  value: number;
  total?: number;
  unit?: string;
  foot: string;
  footTone?: "danger" | "warning" | "success" | "info";
  footRight?: string;
  onPress: () => void;
}) {
  const pillTone =
    footTone === "danger"
      ? "border-danger/25 bg-danger/10 text-danger"
      : footTone === "warning"
        ? "border-warning/25 bg-warning/10 text-warning-700 dark:text-warning-400"
        : footTone === "success"
          ? "border-success/25 bg-success/10 text-success-700 dark:text-success-400"
          : footTone === "info"
            ? "border-info/25 bg-info/10 text-info"
            : "border-divider bg-default-50 text-default-500";

  return (
    <button
      className="qz-card qz-card-hover group flex min-w-0 flex-col justify-between p-4 text-left lg:p-5"
      type="button"
      onClick={onPress}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-medium text-default-500">
          {label}
        </span>
        <span className="grid size-8 shrink-0 place-items-center rounded-[9px] bg-primary/10 text-primary transition-transform group-hover:scale-105">
          {icon}
        </span>
      </div>
      <div className="mt-3 flex items-baseline gap-1 font-mono text-[26px] font-bold leading-none tracking-tight tabular-nums text-foreground lg:text-[28px]">
        {value}
        {total !== undefined && (
          <span className="text-sm font-medium text-default-400">
            / {total}
            {unit ? ` ${unit}` : ""}
          </span>
        )}
      </div>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5 text-xs">
        <span
          className={`inline-flex items-center gap-1 whitespace-nowrap rounded-md border px-2 py-0.5 font-medium ${pillTone}`}
        >
          {foot}
        </span>
        {footRight && (
          <span className="shrink-0 whitespace-nowrap font-mono text-default-400">
            {footRight}
          </span>
        )}
      </div>
    </button>
  );
}

function PanelCard({
  title,
  subtitle,
  badge,
  action,
  children,
}: {
  title: string;
  subtitle?: string;
  badge?: React.ReactNode;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <section className="qz-card flex min-w-0 flex-col p-5">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <h2 className="text-[14.5px] font-semibold tracking-tight text-foreground">
              {title}
            </h2>
            {badge}
          </div>
          {subtitle && (
            <p className="mt-0.5 text-xs text-default-400">{subtitle}</p>
          )}
        </div>
        {action && <div className="shrink-0">{action}</div>}
      </div>
      {children}
    </section>
  );
}

function MoreLink({
  label = "全部",
  onPress,
}: {
  label?: string;
  onPress: () => void;
}) {
  return (
    <button
      className="inline-flex items-center gap-0.5 rounded-lg px-2 py-1 text-xs font-medium text-default-500 transition-colors hover:bg-default-100 hover:text-foreground"
      type="button"
      onClick={onPress}
    >
      {label}
      <ChevronRight className="size-3.5" />
    </button>
  );
}

const PAGE = "admin-overview";

const TRAFFIC_RANGES: Array<{ key: SubTrafficRange; label: string }> = [
  { key: "hour", label: "24H" },
  { key: "day", label: "30D" },
  { key: "month", label: "12M" },
];

/** The admin's overview: health of nodes → landings → relays → subscriptions. */
export function AdminOverview() {
  const navigate = useNavigate();
  const [loading, setLoading] = useState(() => !pageCached(PAGE));
  const [overview, setOverview] = useCachedState<DashboardData>(
    PAGE,
    "summary",
    {
      nodes: [],
      kernels: [],
      inbounds: [],
      relays: 0,
      activeRelays: 0,
      brokenRelays: 0,
      brokenExits: [],
      subscriptions: [],
    },
  );
  const {
    nodes,
    kernels,
    inbounds,
    relays,
    activeRelays,
    brokenRelays = 0,
    brokenExits = [],
    subscriptions: subs,
  } = overview;
  const [trafficRange, setTrafficRange] = useState<SubTrafficRange>("day");
  const {
    result: trafficSummary,
    error: trafficError,
    refresh,
    measured,
    partial,
    estimated,
  } = useTrafficSummary(trafficRange);
  const [failed, setFailed] = useState(false);
  const statusPageEnabled = useBrandValue("status_page_enabled");

  const loadPending = useRef(0);

  const load = useCallback(async (options?: { silent?: boolean }) => {
    const silent = options?.silent ?? false;

    if (silent && loadPending.current > 0) return;
    loadPending.current += 1;
    try {
      const result = await getDashboard();

      setFailed(result.code !== 0);
      if (result.code !== 0) return;
      setOverview(result.data);
      markPageCached(PAGE);
    } finally {
      loadPending.current -= 1;
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useVisiblePolling(async () => {
    refresh();
    await load({ silent: true });
  }, 30_000);

  if (loading) return <PageLoadingState message="正在加载..." />;

  const now = Date.now();
  const online = nodes.filter((n) => n.status === 1).length;
  const kernelDown = (i: DashboardInbound) =>
    i.enabled && !i.external && i.kernelStatus !== "running";
  const probeDown = (i: DashboardInbound) =>
    i.enabled && !kernelDown(i) && i.probeDown;
  const exitDown = (i: DashboardInbound) =>
    brokenExits.some((e) => e.kind === "inbound" && e.id === i.id && e.default);
  const badInbound = (i: DashboardInbound) =>
    kernelDown(i) || probeDown(i) || exitDown(i);
  const enabledInbounds = inbounds.filter((i) => i.enabled);
  const chained = enabledInbounds.filter((i) => i.chained).length;
  const runningInbounds = enabledInbounds.filter((i) => !badInbound(i));
  const shares = subs.filter((s) => s.kind === "share");
  const activeSubs = subs.filter((s) => s.active);

  const issues: Issue[] = [];

  for (const n of nodes) {
    if (n.status !== 1) {
      issues.push({
        kind: "offline",
        id: n.id,
        level: "danger",
        name: n.name,
        detail: "未连接面板",
      });
    }
    if (
      n.expiryTime &&
      n.expiryTime - now <= SOON &&
      !n.expiryReminderDismissed
    ) {
      const expired = n.expiryTime <= now;

      issues.push({
        kind: expired ? "expired" : "expiring",
        id: n.id,
        level: expired ? "danger" : "warning",
        name: n.name,
        detail: daysLeft(n.expiryTime),
      });
    }
  }
  for (const k of kernels) {
    if (k.status === "error" || k.status === "pending" || !k.synced) {
      issues.push({
        kind: "kernel",
        id: k.id,
        level: k.status === "error" ? "danger" : "warning",
        name: `${k.nodeName} · ${k.kernelType}`,
        detail: k.status === "error" ? "查看内核日志" : "待同步",
      });
    }
  }
  for (const i of inbounds) {
    if (kernelDown(i) && !["error", "pending"].includes(i.kernelStatus)) {
      issues.push({
        kind: "inbound",
        id: i.id,
        level: "warning",
        name: i.name,
        detail: `${i.nodeName} · ${kernelStatusText(i.kernelStatus)}`,
      });
    }
    if (probeDown(i)) {
      issues.push({
        kind: "probe",
        id: i.id,
        level: "warning",
        name: i.name,
        detail: ["连不上", i.probeError].filter(Boolean).join(" · "),
      });
    }
  }
  for (const e of brokenExits) {
    issues.push({
      kind: e.kind === "policy" ? "policyexit" : "exit",
      id: e.id,
      level: "danger",
      name: e.name,
      detail: `${e.default ? "经" : "部分流量经"} ${e.exit} · ${e.reason}`,
    });
  }
  for (const s of shares) {
    const used = s.uploadBytes + s.downloadBytes;

    if (s.enabled && s.trafficLimit && used >= s.trafficLimit * 0.9) {
      issues.push({
        kind: "subflow",
        id: s.id,
        level: s.overQuota ? "danger" : "warning",
        name: `${s.name} #${s.id}${s.userName ? " · " + s.userName : ""}`,
        detail: `${formatTraffic(used)} / ${formatTraffic(s.trafficLimit)}`,
      });
    }
    if (s.enabled && s.expireTime && s.expireTime - now <= SOON) {
      issues.push({
        kind: "subexpire",
        id: s.id,
        level: s.expireTime <= now ? "danger" : "warning",
        name: `${s.name} #${s.id}${s.userName ? " · " + s.userName : ""}`,
        detail: daysLeft(s.expireTime),
      });
    }
  }

  const groups = (Object.keys(KINDS) as IssueKind[])
    .map((kind) => {
      const items = issues.filter((i) => i.kind === kind);

      return {
        kind,
        items,
        level: items.some((i) => i.level === "danger") ? "danger" : "warning",
      };
    })
    .filter((g) => g.items.length > 0)
    .sort((a, b) => (a.level === b.level ? 0 : a.level === "danger" ? -1 : 1));

  const up = inbounds.reduce((t, i) => t + i.uploadBytes, 0);
  const down = inbounds.reduce((t, i) => t + i.downloadBytes, 0);
  const top = [...inbounds]
    .filter((i) => !i.external && i.uploadBytes + i.downloadBytes > 0)
    .sort(
      (a, b) =>
        b.uploadBytes + b.downloadBytes - (a.uploadBytes + a.downloadBytes),
    )
    .slice(0, 5);
  const topMax = top[0] ? top[0].uploadBytes + top[0].downloadBytes : 1;

  const focus = (path: string, id: number, kernel = false) => {
    const state =
      path === "/node"
        ? kernel
          ? { tab: "kernels", kernel: id }
          : { tab: "nodes", monitor: id }
        : path === "/inbound"
          ? { inbound: id }
          : path === "/policies"
            ? { policy: id }
            : { subscription: id };

    navigate(path, { state });
  };

  const expiring = [
    ...nodes
      .filter(
        (n) =>
          n.expiryTime &&
          n.expiryTime - now <= 30 * DAY &&
          !n.expiryReminderDismissed,
      )
      .map((n) => ({
        key: `n${n.id}`,
        id: n.id,
        kind: "服务器",
        name: n.name,
        at: n.expiryTime ?? 0,
        path: "/node",
      })),
    ...shares
      .filter(
        (s) => s.enabled && s.expireTime && s.expireTime - now <= 30 * DAY,
      )
      .map((s) => ({
        key: `s${s.id}`,
        id: s.id,
        kind: "订阅",
        name: `${s.name} #${s.id}${s.userName ? " · " + s.userName : ""}`,
        at: s.expireTime,
        path: "/subscription",
      })),
  ]
    .sort((a, b) => a.at - b.at)
    .slice(0, 5);

  const shownNodes = [...nodes].sort((a, b) => a.status - b.status).slice(0, 6);
  const summaryRows = (trafficSummary?.items ?? [])
    .filter((item) => item.hasData && item.up + item.down > 0)
    .sort((a, b) => b.up + b.down - (a.up + a.down))
    .slice(0, 5);
  const summaryMax = summaryRows[0]
    ? summaryRows[0].up + summaryRows[0].down
    : 1;
  const sessionName = getSessionName() || "管理员";
  const statisticsLink = `/statistics?range=${trafficRange}`;
  const totalPrefix = estimated ? "≈ " : "";
  const amount = (bytes: number) =>
    measured ? totalPrefix + formatTraffic(bytes) : "—";

  return (
    <AnimatedPage className="space-y-5 px-4 py-5 lg:px-7 lg:py-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-[22px] font-bold tracking-tight text-foreground">
            {timeGreeting()}，{sessionName}
          </h1>
          <p className="mt-1 text-[13px] text-default-500">
            {new Date().toLocaleDateString("zh-CN", {
              year: "numeric",
              month: "long",
              day: "numeric",
              weekday: "long",
            })}
            {" · "}
            {failed
              ? "部分数据未更新"
              : nodes.length > 0
                ? `${online} / ${nodes.length} 台服务器在线`
                : "尚未添加服务器"}
          </p>
        </div>
        <div className="flex items-center gap-2">
          {statusPageEnabled && (
            <Button
              size="sm"
              startContent={<Activity size={14} />}
              variant="bordered"
              onPress={() => window.open(statusPageUrl(), "_blank", "noopener")}
            >
              公开状态页
            </Button>
          )}
          <Button
            color="primary"
            size="sm"
            startContent={<Globe2 size={14} />}
            onPress={() => navigate("/inbound")}
          >
            管理节点
          </Button>
        </div>
      </div>

      {failed && (
        <div
          className="flex items-center justify-between gap-3 rounded-xl bg-warning/10 px-4 py-3 text-sm"
          role="alert"
        >
          <span>部分数据读取失败，以下状态可能已过期。</span>
          <Button
            size="sm"
            variant="bordered"
            onPress={() => {
              refresh();
              void load();
            }}
          >
            重新加载
          </Button>
        </div>
      )}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4 lg:gap-4">
        <KpiCard
          foot={
            failed
              ? "状态未更新"
              : nodes.length === 0
                ? "还没有服务器"
                : online === nodes.length
                  ? "全部在线"
                  : `${nodes.length - online} 台离线`
          }
          footRight={
            nodes.length
              ? `${Math.round((online / nodes.length) * 100)}%`
              : undefined
          }
          footTone={
            nodes.length > online
              ? "danger"
              : nodes.length
                ? "success"
                : undefined
          }
          icon={<Server size={16} />}
          label="服务器在线"
          total={nodes.length}
          unit="台"
          value={online}
          onPress={() => navigate("/node")}
        />
        <KpiCard
          foot={
            enabledInbounds.length === 0
              ? inbounds.length === 0
                ? "还没有节点"
                : "全部停用"
              : runningInbounds.length === enabledInbounds.length
                ? "全部运行正常"
                : `${enabledInbounds.length - runningInbounds.length} 个异常`
          }
          footRight={
            inbounds.length > enabledInbounds.length
              ? `${inbounds.length - enabledInbounds.length} 停用`
              : undefined
          }
          footTone={
            runningInbounds.length < enabledInbounds.length
              ? "warning"
              : enabledInbounds.length
                ? "success"
                : undefined
          }
          icon={<Globe2 size={16} />}
          label="节点运行"
          total={enabledInbounds.length}
          unit="个"
          value={runningInbounds.length}
          onPress={() => navigate("/inbound")}
        />
        <KpiCard
          foot={
            relays === 0
              ? chained > 0
                ? `${chained} 个节点经其他节点出站`
                : "还没有中转"
              : activeRelays === relays
                ? "全部转发正常"
                : brokenRelays > 0
                  ? `${brokenRelays} 条异常`
                  : `${relays - activeRelays} 条未启用`
          }
          footRight={
            brokenRelays > 0 && relays - activeRelays > brokenRelays
              ? `${relays - activeRelays - brokenRelays} 条未启用`
              : undefined
          }
          footTone={
            relays > activeRelays ? "warning" : relays ? "info" : undefined
          }
          icon={<Network size={16} />}
          label="中转线路"
          total={relays || undefined}
          unit="条"
          value={activeRelays}
          onPress={() => navigate("/relay")}
        />
        <KpiCard
          foot={
            subs.length === 0
              ? "还没有订阅"
              : activeSubs.length === subs.length
                ? "全部有效"
                : `${subs.length - activeSubs.length} 条失效`
          }
          footRight={shares.length ? `分享 ${shares.length}` : undefined}
          footTone={
            activeSubs.length < subs.length
              ? "warning"
              : subs.length
                ? "success"
                : undefined
          }
          icon={<Rss size={16} />}
          label="有效订阅"
          total={subs.length}
          unit="条"
          value={activeSubs.length}
          onPress={() => navigate("/subscription")}
        />
      </div>

      {/* 中部 8:4 Bento：团队周期用量 + 智能待处理中心 */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)] lg:gap-5">
        <PanelCard
          action={
            <div className="inline-flex items-center gap-0.5 rounded-lg border border-divider bg-default-100 p-0.5">
              {TRAFFIC_RANGES.map((r) => (
                <button
                  key={r.key}
                  className={`rounded-md px-2.5 py-1 font-mono text-xs font-medium transition-all ${
                    trafficRange === r.key
                      ? "bg-content1 text-foreground shadow-2xs"
                      : "text-default-500 hover:text-foreground"
                  }`}
                  type="button"
                  onClick={() => setTrafficRange(r.key)}
                >
                  {r.label}
                </button>
              ))}
            </div>
          }
          subtitle="全部订阅合计，可能包含转交前的用量"
          title="订阅用量"
        >
          <div className="mb-4 grid grid-cols-3 gap-2.5">
            <div className="rounded-[10px] border border-divider bg-default-50 px-3 py-2.5">
              <div className="text-[11.5px] text-default-400">上传</div>
              <div className="mt-1 font-mono text-sm font-semibold tabular-nums text-foreground sm:text-base">
                {trafficSummary ? amount(trafficSummary.up) : "—"}
              </div>
            </div>
            <div className="rounded-[10px] border border-divider bg-default-50 px-3 py-2.5">
              <div className="text-[11.5px] text-default-400">下载</div>
              <div className="mt-1 font-mono text-sm font-semibold tabular-nums text-foreground sm:text-base">
                {trafficSummary ? amount(trafficSummary.down) : "—"}
              </div>
            </div>
            <div className="rounded-[10px] border border-primary/20 bg-primary/5 px-3 py-2.5">
              <div className="text-[11.5px] text-primary">合计</div>
              <div className="mt-1 font-mono text-sm font-bold tabular-nums text-primary sm:text-base">
                {trafficSummary
                  ? amount(trafficSummary.up + trafficSummary.down)
                  : "—"}
              </div>
            </div>
          </div>

          {measured && (partial || estimated) && (
            <p className="mb-3 text-xs text-default-500">
              {partial && "部分入口无计量，合计仅含已上报的用量。"}
              {estimated && "≈ 表示估算值。"}
            </p>
          )}
          {trafficError ? (
            <div className="py-8 text-center text-sm" role="alert">
              {trafficError}
              <button
                className="ml-3 text-primary"
                type="button"
                onClick={refresh}
              >
                重新加载
              </button>
            </div>
          ) : !trafficSummary ? (
            <div className="py-8 text-center text-xs text-default-400">
              正在读取用量统计…
            </div>
          ) : summaryRows.length === 0 ? (
            <div className="flex flex-col items-center justify-center rounded-[10px] border border-dashed border-divider py-8 text-center text-xs text-default-400">
              <span>
                {!trafficSummary.items.length
                  ? "还没有订阅"
                  : measured
                    ? "本时段已计量的用量为 0 B"
                    : "当前没有可用的计量数据"}
              </span>
              <button
                className="mt-2 font-medium text-primary hover:underline"
                type="button"
                onClick={() => navigate(statisticsLink)}
              >
                查看统计明细 →
              </button>
            </div>
          ) : (
            <div className="space-y-3">
              <div className="text-xs font-medium text-default-500">
                用量前 5
              </div>
              {summaryRows.map((item) => {
                const total = item.up + item.down;
                const pct = Math.max(4, (total / summaryMax) * 100);

                return (
                  <div key={item.id} className="space-y-1.5">
                    <div className="flex items-center justify-between gap-2 text-[13px]">
                      <span className="truncate font-medium text-foreground">
                        {item.name} #{item.id}
                        <span className="ml-1.5 text-xs font-normal text-default-400">
                          {item.userName ? `现属 ${item.userName}` : "未分配"}
                        </span>
                      </span>
                      <span className="shrink-0 font-mono text-xs tabular-nums text-default-500">
                        {item.estimated && "≈ "}
                        {formatTraffic(total)}
                      </span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full bg-default-100">
                      <div
                        className="h-full rounded-full bg-gradient-to-r from-primary to-primary-400"
                        style={{ width: `${pct}%` }}
                      />
                    </div>
                  </div>
                );
              })}
              <div className="pt-1 text-right">
                <MoreLink
                  label="查看全部统计"
                  onPress={() => navigate(statisticsLink)}
                />
              </div>
            </div>
          )}
        </PanelCard>

        <PanelCard
          badge={
            issues.length > 0 ? (
              <span className="rounded-full border border-warning/25 bg-warning/10 px-2 py-0.5 font-mono text-xs font-semibold text-warning-700 dark:text-warning-400">
                {issues.length}
              </span>
            ) : undefined
          }
          subtitle="自动汇总离线、内核、探测与临期提醒"
          title="需要处理"
        >
          {groups.length === 0 && (failed || !nodes.length) ? (
            <div className="py-10 text-center text-sm text-default-500">
              {failed
                ? "暂时无法确认全部运行状态"
                : "添加服务器后可查看运行状态"}
            </div>
          ) : groups.length === 0 ? (
            <div className="flex flex-1 flex-col items-center justify-center gap-2 rounded-[10px] border border-dashed border-divider py-10 text-center">
              <span className="grid size-10 place-items-center rounded-full bg-success/10 text-success">
                <CircleCheck size={20} />
              </span>
              <div className="text-sm font-medium text-foreground">
                未发现异常
              </div>
            </div>
          ) : (
            <div className="relative flex-1 lg:min-h-[300px]">
              <div className="qz-scroll flex max-h-[300px] flex-col gap-2.5 overflow-y-auto pr-0.5 lg:absolute lg:inset-0 lg:max-h-none">
                {groups.map(({ kind, items }) => (
                  <div key={kind} className="space-y-1.5">
                    <div
                      className="px-1 text-[11.5px] font-medium text-default-400"
                      title={KINDS[kind].hint}
                    >
                      {KINDS[kind].label(items.length)}
                    </div>
                    {items.map((issue) => (
                      <button
                        key={`${kind}-${issue.id}`}
                        className="flex w-full items-center gap-2.5 rounded-[10px] border border-divider bg-default-50 px-3 py-2.5 text-left transition-all hover:border-primary/30 hover:bg-default-100"
                        title={issue.detail}
                        type="button"
                        onClick={() =>
                          focus(KINDS[kind].path, issue.id, kind === "kernel")
                        }
                      >
                        <span
                          className={`size-2 shrink-0 rounded-full ${
                            issue.level === "danger"
                              ? "bg-danger shadow-[0_0_0_3px_var(--danger-50)]"
                              : "bg-warning shadow-[0_0_0_3px_var(--warning-50)]"
                          }`}
                        />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-semibold text-foreground">
                            {issue.name}
                          </div>
                          <div className="truncate text-xs text-default-400">
                            {issue.detail}
                          </div>
                        </div>
                        <ChevronRight className="size-4 shrink-0 text-default-400" />
                      </button>
                    ))}
                  </div>
                ))}
              </div>
            </div>
          )}
        </PanelCard>
      </div>

      {/* 底部双栏：服务器状态摘要 + 节点流量 TOP 5 & 即将到期 */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 lg:gap-5">
        <PanelCard
          action={
            <MoreLink label="全部服务器" onPress={() => navigate("/node")} />
          }
          title="服务器状态"
        >
          {shownNodes.length === 0 ? (
            <p className="py-6 text-center text-xs text-default-400">
              还没有添加服务器
            </p>
          ) : (
            <div className="flex flex-col gap-2">
              {shownNodes.map((n) => {
                const isUp = n.status === 1;
                const ip = String(n.serverIpV4 || n.serverIp || "");

                return (
                  <button
                    key={n.id}
                    className="flex w-full items-center gap-3 rounded-[10px] border border-divider/70 bg-default-50 px-3.5 py-2.5 text-left transition-colors hover:border-border hover:bg-default-100"
                    type="button"
                    onClick={() => focus("/node", n.id)}
                  >
                    <span
                      className={`size-2 shrink-0 rounded-full ${
                        isUp ? "qz-pulse bg-success" : "bg-danger"
                      }`}
                      title={isUp ? "在线" : "离线"}
                    />
                    <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium text-foreground">
                      {n.name}
                    </span>
                    <span
                      className={`shrink-0 font-mono text-xs tabular-nums ${
                        isUp ? "text-default-500" : "text-danger"
                      }`}
                    >
                      {isUp ? ip : "离线"}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </PanelCard>

        <div className="flex flex-col gap-4 lg:gap-5">
          <PanelCard
            action={
              <span className="font-mono text-xs tabular-nums text-default-400">
                ↑ {formatTraffic(up)} · ↓ {formatTraffic(down)}
              </span>
            }
            title="节点流量 TOP 5"
          >
            {top.length === 0 ? (
              <p className="py-6 text-center text-xs text-default-400">
                还没有节点流量数据（导入的外部节点不统计流量）
              </p>
            ) : (
              <div className="space-y-3">
                {top.map((item) => {
                  const total = item.uploadBytes + item.downloadBytes;

                  return (
                    <div key={item.id}>
                      <div className="flex items-center justify-between gap-2 text-[13px]">
                        <span className="truncate font-medium text-foreground">
                          {item.name}
                        </span>
                        <span className="shrink-0 font-mono text-xs font-semibold tabular-nums text-default-500">
                          {formatTraffic(total)}
                        </span>
                      </div>
                      <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-default-100">
                        <div
                          className="h-full rounded-full bg-gradient-to-r from-primary to-primary-400"
                          style={{
                            width: `${Math.max(4, (total / topMax) * 100)}%`,
                          }}
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </PanelCard>

          {expiring.length > 0 && (
            <PanelCard title="即将到期（30 天内）">
              <div className="flex flex-col gap-2">
                {expiring.map((e) => {
                  const days = Math.ceil((e.at - now) / DAY);

                  return (
                    <button
                      key={e.key}
                      className="flex w-full items-center gap-3 rounded-[10px] border border-divider/70 bg-default-50 px-3 py-2 text-left text-[13px] transition-colors hover:bg-default-100"
                      type="button"
                      onClick={() => focus(e.path, e.id)}
                    >
                      <span className="min-w-0 flex-1 truncate font-medium text-foreground">
                        {e.name}
                      </span>
                      <span className="shrink-0 rounded bg-default-200/70 px-1.5 py-0.5 text-[11px] text-default-600">
                        {e.kind}
                      </span>
                      <span
                        className={`w-16 shrink-0 text-right font-mono text-xs font-semibold tabular-nums ${
                          days <= 3 ? "text-warning-600" : "text-default-500"
                        }`}
                      >
                        {daysLeft(e.at)}
                      </span>
                    </button>
                  );
                })}
              </div>
            </PanelCard>
          )}
        </div>
      </div>
    </AnimatedPage>
  );
}
