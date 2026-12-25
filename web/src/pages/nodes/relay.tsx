import type { InboundApiItem, InboundRelayApiItem } from "@/api/types";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import { useNavigate } from "react-router-dom";

import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { latestProbe } from "@/utils/latest-probe";
import { getInboundList, getInboundRelays, probeInboundRelays } from "@/api";
import { AnimatedPage } from "@/components/animated-page";
import { PageLoadingState } from "@/components/page-state";
import {
  EmptyHint,
  ListRow,
  PageHeader,
  PageTabs,
  PageToolbar,
  ToolbarButton,
} from "@/components/page-kit";
import { RelayLatencyCell } from "@/components/relay-latency";
import ForwardPage from "@/pages/nodes/forward";
import { RelayModal } from "@/pages/nodes/relay-modal";
import {
  relayBroken,
  relayExplanation,
  relayProblem,
  relayRowStatus,
  relayState,
} from "@/pages/nodes/relay-state";
import TunnelPage from "@/pages/nodes/tunnel";
import { TunnelMonitorView } from "@/components/lazy-charts";
import { Chip } from "@/shadcn-bridge/heroui/chip";

type RelayTab = "lines" | "tunnels" | "rules" | "quality";

const TAB_KEY = "qingzhou_relay_tab";

function readTab(): RelayTab {
  try {
    const v = localStorage.getItem(TAB_KEY);

    if (v === "lines" || v === "tunnels" || v === "rules" || v === "quality")
      return v;
  } catch {
    // Remembering the tab is only a convenience.
  }

  return "lines";
}

const TABS: Array<{ key: RelayTab; label: string }> = [
  { key: "lines", label: "线路" },
  { key: "tunnels", label: "隧道" },
  { key: "rules", label: "规则" },
  { key: "quality", label: "质量" },
];

/**
 * A line's own part of its name: "腾讯成都-YT → TW | Seednet FH" is shown
 * under that landing, so only "腾讯成都-YT" is new.
 */
function relayLabel(l: InboundRelayApiItem): string {
  const full = l.name || l.tunnelName || "中转";
  const cut = full.lastIndexOf(" → ");

  return cut > 0 ? full.slice(0, cut) : full;
}

/** A landing's relay lines: visual horizontal hop chain per relay. */
function RelayLines({
  lines,
  landingName,
  renderLatency,
}: {
  lines: InboundRelayApiItem[];
  landingName: string;
  renderLatency: (l: InboundRelayApiItem) => React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-2">
      {lines.map((l) => {
        const entry = l.entries[0];
        const problem = relayProblem(l);
        const broken = relayBroken(l);
        const entryText = entry
          ? `${l.shareHost || entry.Host}:${entry.Port}`
          : "-";

        return (
          <div
            key={l.id}
            className="flex flex-col gap-1.5 rounded-[11px] border border-divider bg-default-50 px-3 py-2 sm:flex-row sm:items-center sm:gap-2.5"
          >
            <div className="min-w-0 flex-1 rounded-lg border border-divider bg-content1 px-2.5 py-1.5">
              <div
                className="flex items-center gap-1.5 text-[11px] text-default-400"
                title={relayExplanation(l)}
              >
                <span
                  className={`size-1.5 shrink-0 rounded-full ${broken ? "bg-danger" : problem ? "bg-warning" : "bg-success"}`}
                />
                <span className="shrink-0">中转入口</span>
                {problem && (
                  <span
                    className={`min-w-0 truncate font-medium ${broken ? "text-danger" : "text-warning-600"}`}
                  >
                    {problem}
                  </span>
                )}
              </div>
              <div
                className="truncate text-[13px] font-semibold text-foreground"
                title={l.name || l.tunnelName}
              >
                {relayLabel(l)}
              </div>
              <div className="truncate font-mono text-[11px] text-default-400">
                {entryText}
              </div>
            </div>

            <div className="flex min-w-0 items-center gap-1.5 px-1 sm:shrink-0 sm:flex-col sm:gap-0.5">
              <span className="shrink-0 text-[11px] text-default-400 sm:hidden">
                延迟
              </span>
              <div className="min-w-0 text-xs">{renderLatency(l)}</div>
              <div className="hidden items-center sm:flex">
                <span className="h-[2px] w-8 rounded-full bg-gradient-to-r from-primary/40 to-primary" />
                <span className="h-0 w-0 border-y-[4px] border-l-[6px] border-y-transparent border-l-primary" />
              </div>
            </div>

            <div className="hidden min-w-0 max-w-[11rem] shrink-0 rounded-lg border border-divider bg-content1 px-2.5 py-1.5 sm:block">
              <div className="text-[11px] text-default-400">目标落地</div>
              <div className="truncate text-xs font-semibold text-foreground">
                {landingName}
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}

/** Tunnel latency, throughput and errors over time (was 监控 → 隧道). */
function QualityView() {
  return <TunnelMonitorView />;
}

const LINES_PAGE = "relay-lines";

/** Relay lines grouped by the landing they lead to. */
function LinesView() {
  // A revisit shows the last data at once and reloads in the background.
  const [loading, setLoading] = useState(() => !pageCached(LINES_PAGE));
  const [loadError, setLoadError] = useState("");
  const [inbounds, setInbounds] = useCachedState<InboundApiItem[]>(
    LINES_PAGE,
    "inbounds",
    [],
  );
  const [relays, setRelays] = useCachedState<InboundRelayApiItem[]>(
    LINES_PAGE,
    "relays",
    [],
  );
  const [editing, setEditing] = useState<InboundApiItem | null>(null);
  const [onlyWithRelays, setOnlyWithRelays] = useState(false);
  const [query, setQuery] = useState("");
  const [probingIds, setProbingIds] = useState<Set<number>>(new Set());
  const loadingRef = useRef(false);
  // A reload asked for during a silent poll (after an edit) runs after it.
  const reloadRef = useRef(false);

  const load = useCallback(async (silent = false): Promise<void> => {
    if (loadingRef.current) {
      if (!silent) reloadRef.current = true;

      return;
    }
    loadingRef.current = true;
    try {
      const [inRes, relRes] = await Promise.all([
        getInboundList(),
        getInboundRelays(0),
      ]);

      if (inRes.code === 0) setInbounds(inRes.data ?? []);
      if (relRes.code === 0) {
        setRelays((prev) => {
          const previous = new Map(prev.map((r) => [r.id, r]));

          return (relRes.data ?? []).map((r) => ({
            ...r,
            latency: latestProbe(r.latency, previous.get(r.id)?.latency),
          }));
        });
      }
      if (inRes.code === 0 && relRes.code === 0) {
        setLoadError("");
        markPageCached(LINES_PAGE);
      } else {
        const message =
          (inRes.code !== 0 ? inRes.msg : relRes.msg) || "加载失败";

        // Shown in place of the list as long as there is none.
        setLoadError(message);
        if (!silent && pageCached(LINES_PAGE)) toast.error(message);
      }
    } catch {
      if (!silent) toast.error("加载失败");
    } finally {
      loadingRef.current = false;
      setLoading(false);
      if (reloadRef.current) {
        reloadRef.current = false;
        void load(true);
      }
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);
  useVisiblePolling(useCallback(() => load(true), [load]));

  /** Measures the given lines (all when empty) and merges the results. */
  const probe = useCallback(
    async (ids: number[]) => {
      const busy = ids.length > 0 ? ids : relays.map((r) => r.id);

      setProbingIds((prev) => new Set([...prev, ...busy]));
      try {
        const res = await probeInboundRelays(ids);

        if (res.code !== 0) {
          toast.error(res.msg || "检测失败");

          return;
        }
        const data = res.data ?? {};

        setRelays((prev) =>
          prev.map((r) =>
            data[String(r.id)]
              ? { ...r, latency: latestProbe(data[String(r.id)], r.latency) }
              : r,
          ),
        );
      } catch {
        toast.error("检测失败");
      } finally {
        setProbingIds((prev) => {
          const next = new Set(prev);

          busy.forEach((id) => next.delete(id));

          return next;
        });
      }
    },
    [relays],
  );

  const latencyOf = (l: InboundRelayApiItem) =>
    l.forwardExists ? (
      <RelayLatencyCell
        latency={l.latency}
        probing={probingIds.has(l.id)}
        onProbe={() => probe([l.id])}
      />
    ) : null;

  const byInbound = useMemo(() => {
    const m = new Map<number, InboundRelayApiItem[]>();

    for (const r of relays) {
      m.set(r.inboundId, [...(m.get(r.inboundId) ?? []), r]);
    }

    return m;
  }, [relays]);

  if (loading) return <PageLoadingState message="正在加载..." />;

  const q = query.trim().toLowerCase();
  const shown = inbounds.filter(
    (i) =>
      (!onlyWithRelays || (byInbound.get(i.id)?.length ?? 0) > 0) &&
      (!q || i.name.toLowerCase().includes(q)),
  );

  return (
    <div className="space-y-3">
      <PageToolbar
        placeholder="搜索节点名称"
        search={query}
        onSearch={setQuery}
      >
        <ToolbarButton
          active={onlyWithRelays}
          onPress={() => setOnlyWithRelays((v) => !v)}
        >
          只看有中转的
        </ToolbarButton>
        {relays.length > 0 && (
          <ToolbarButton onPress={() => probe([])}>
            {probingIds.size > 0 ? "测延迟中…" : "测延迟"}
          </ToolbarButton>
        )}
      </PageToolbar>

      {inbounds.length === 0 && loadError ? (
        <EmptyHint
          action={{
            key: "reload",
            label: "重新加载",
            onPress: () => {
              setLoading(true);
              void load();
            },
          }}
          text={loadError}
        />
      ) : shown.length === 0 ? (
        <EmptyHint
          text={
            inbounds.length === 0
              ? "还没有节点。先在“节点”里搭建或导入，再回来对接中转"
              : query
                ? "没有匹配的节点"
                : "还没有中转线路"
          }
        />
      ) : (
        <div className="qz-card flex flex-col overflow-hidden">
          {shown.map((i) => {
            const lines = byInbound.get(i.id) ?? [];
            const broken = lines.filter(relayBroken).length;
            const partly = lines.filter(
              (l) => relayState(l) === "partly",
            ).length;
            const off =
              lines.filter((l) => relayState(l) !== "ok").length - partly;
            const landing = i.external ? "导入的节点" : i.nodeName;
            const summary = [
              landing,
              lines.length === 0
                ? "无中转，点击添加"
                : `${lines.length} 条中转`,
              broken > 0 && `${broken} 条异常`,
              partly > 0 && `${partly} 条部分离线`,
              off > broken && `${off - broken} 条未启用`,
            ]
              .filter(Boolean)
              .join(" · ");
            const lineList = lines.length > 0 && (
              <RelayLines
                landingName={landing}
                lines={lines}
                renderLatency={latencyOf}
              />
            );

            return (
              <ListRow
                key={i.id}
                badges={
                  <>
                    {i.relayOnly && (
                      <Chip className="shrink-0" size="sm" variant="flat">
                        仅中转
                      </Chip>
                    )}
                    {i.outboundName && (
                      <Chip
                        className="shrink-0"
                        color={
                          i.exitProblems?.some((p) => p.default)
                            ? "danger"
                            : "primary"
                        }
                        size="sm"
                        title="这个节点的出口，在节点的「出站」里设置"
                        variant="flat"
                      >
                        经 {i.outboundName}
                      </Chip>
                    )}
                  </>
                }
                footer={
                  lineList && <div className="mt-2.5 lg:hidden">{lineList}</div>
                }
                meta={summary}
                right={
                  lineList && (
                    <div className="hidden w-[30rem] lg:block xl:w-[38rem]">
                      {lineList}
                    </div>
                  )
                }
                status={relayRowStatus(lines)}
                statusTitle={
                  lines.length === 0
                    ? "无中转"
                    : off + partly === 0
                      ? "中转正常"
                      : lines
                          .filter((l) => relayState(l) !== "ok")
                          .map((l) => `${relayLabel(l)}：${relayProblem(l)}`)
                          .join("\n")
                }
                title={i.name}
                onPress={() => setEditing(i)}
              />
            );
          })}
        </div>
      )}

      <RelayModal
        item={editing}
        onChanged={() => load()}
        onClose={() => setEditing(null)}
      />
    </div>
  );
}

/** 中转: relay lines per landing, plus the tunnel and rule pages. */
export default function RelayPage() {
  const navigate = useNavigate();
  const [tab, setTabState] = useState<RelayTab>(readTab);
  const setTab = (t: RelayTab) => {
    setTabState(t);
    try {
      localStorage.setItem(TAB_KEY, t);
    } catch {
      // ignore
    }
  };

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader
        secondary={{
          key: "inbound",
          label: "返回节点管理",
          onPress: () => navigate("/inbound"),
        }}
        title="中转"
      />
      <PageTabs tabs={TABS} value={tab} onChange={setTab} />
      {tab === "lines" ? (
        <LinesView />
      ) : tab === "tunnels" ? (
        <TunnelPage embedded />
      ) : tab === "quality" ? (
        <QualityView />
      ) : (
        <ForwardPage embedded />
      )}
    </AnimatedPage>
  );
}
