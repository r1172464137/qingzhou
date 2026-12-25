import type { RemoteSourceItem } from "@/api";
import type {
  InboundApiItem,
  KernelApiItem,
  KernelCapabilitiesApiData,
  NodeApiItem,
} from "@/api/types";

import { Copy } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import { useLocation, useNavigate } from "react-router-dom";

import {
  batchDeleteInbounds,
  batchToggleInbounds,
  deleteInbound,
  getInboundList,
  getKernelCapabilities,
  getKernelList,
  getNodeList,
  getRemoteSources,
  probeInbounds,
  regenerateInbound,
  resetInboundTraffic,
  toggleInbound,
} from "@/api";
import { ActionSheet, type SheetAction } from "@/components/action-sheet";
import {
  AnimatedPage,
  StaggerItem,
  StaggerList,
} from "@/components/animated-page";
import { LatencyCell } from "@/components/latency-cell";
import { LatencyTrendModal } from "@/components/lazy-charts";
import {
  EmptyHint,
  PageHeader,
  PageTabs,
  PageToolbar,
} from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import { RouteModal } from "@/components/route-modal";
import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useLocalStorageState } from "@/hooks/use-local-storage-state";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { exitBadge, exitDetail } from "@/pages/nodes/exit-state";
import {
  EXTERNAL_LABEL,
  ExternalEditModal,
  ImportModal,
} from "@/pages/nodes/external";
import { GroupHeader, groupItems, useCollapsed } from "@/pages/nodes/group";
import { InboundFormModal } from "@/pages/nodes/inbound-form-modal";
import { InboundRow } from "@/pages/nodes/inbound-row";
import {
  CONFIRM_TEXT,
  ConfirmAction,
  detailRows,
  groupKeyOf,
  groupLabelOf,
  groupRank,
  inboundState,
  kernelNotices,
} from "@/pages/nodes/inbound-state";
import {
  type InboundForm,
  KERNEL_LABELS,
  describeInbound,
  emptyForm,
  formFromItem,
  kernelStatusText,
} from "@/pages/nodes/presets";
import { RelayModal } from "@/pages/nodes/relay-modal";
import { ShareModal, copyText } from "@/pages/nodes/share";
import { RemoteSourcesSection } from "@/pages/nodes/sources";
import { SplitModal } from "@/pages/nodes/split-modal";
import { TagChips, TagsModal, collectTags } from "@/pages/nodes/tags";
import { type NodeHubState } from "@/pages/servers";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card, CardBody } from "@/shadcn-bridge/heroui/card";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { latestProbe } from "@/utils/latest-probe";
import { MULTI_USER_PROTOCOLS } from "@/utils/protocols";
import { formatTraffic } from "@/utils/traffic";

const modalBase = "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden";

type PageTab = "inbounds" | "sources";

const TAB_KEY = "qingzhou_inbound_tab";

/** Remembers the selected tab; a convenience only, so storage errors are ignored. */
function usePageTab(): [PageTab, (t: PageTab) => void] {
  const [tab, setTabState] = useState<PageTab>(() => {
    try {
      const v = localStorage.getItem(TAB_KEY);

      return v === "sources" ? v : "inbounds";
    } catch {
      return "inbounds";
    }
  });
  const setTab = useCallback((t: PageTab) => {
    setTabState(t);
    try {
      localStorage.setItem(TAB_KEY, t);
    } catch {
      // Ignored.
    }
  }, []);

  return [tab, setTab];
}

const PAGE = "inbound";

export default function InboundPage() {
  // A revisit shows the last data at once and reloads in the background.
  const [loading, setLoading] = useState(() => !pageCached(PAGE));
  const [loadError, setLoadError] = useState("");
  const [caps, setCaps] = useCachedState<KernelCapabilitiesApiData | null>(
    PAGE,
    "caps",
    null,
  );
  const [nodes, setNodes] = useCachedState<NodeApiItem[]>(PAGE, "nodes", []);
  const [kernels, setKernels] = useCachedState<KernelApiItem[]>(
    PAGE,
    "kernels",
    [],
  );
  const [inbounds, setInbounds] = useCachedState<InboundApiItem[]>(
    PAGE,
    "inbounds",
    [],
  );
  const [isCollapsed, toggleCollapsed] = useCollapsed();
  const [searchKeyword, setSearchKeyword] = useLocalStorageState(
    "inbound-search-keyword",
    "",
  );
  const [nodeFilter, setNodeFilter] = useState("");
  const [tagFilter, setTagFilter] = useLocalStorageState(
    "inbound-tag-filter",
    "",
  );
  const [tagTarget, setTagTarget] = useState<{
    ids: number[];
    tags: string[];
    title: string;
  } | null>(null);
  const [tab, setTab] = usePageTab();
  const location = useLocation();
  const focused = (location.state as { inbound?: number } | null)?.inbound;
  const navigate = useNavigate();
  const [sheetFor, setSheetFor] = useState<number | null>(focused ?? null);

  useEffect(() => {
    if (!focused) return;
    setTab("inbounds");
    setSheetFor(focused);
    navigate(location.pathname + location.search, { replace: true });
  }, [focused, location.pathname, location.search, navigate, setTab]);
  const [importOpen, setImportOpen] = useState(false);
  const [externalEdit, setExternalEdit] = useState<InboundApiItem | null>(null);

  const [formOpen, setFormOpen] = useState(false);
  const [formInitial, setFormInitial] = useState<InboundForm>(() =>
    emptyForm(null),
  );
  const [details, setDetails] = useState<InboundApiItem | null>(null);
  const [sharing, setSharing] = useState<InboundApiItem | null>(null);
  const [relaying, setRelaying] = useState<InboundApiItem | null>(null);
  const [splitting, setSplitting] = useState<InboundApiItem | null>(null);
  const [confirm, setConfirm] = useState<{
    action: ConfirmAction;
    item: InboundApiItem;
  } | null>(null);
  const [confirmLoading, setConfirmLoading] = useState(false);
  const [toggling, setToggling] = useState<number | null>(null);
  const [selectMode, setSelectMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false);
  const [batchDeleting, setBatchDeleting] = useState(false);
  const [batchToggling, setBatchToggling] = useState(false);
  const [probing, setProbing] = useState(false);
  const [probingIds, setProbingIds] = useState<Set<number>>(new Set());
  const [routeNode, setRouteNode] = useState<{
    id: number;
    name: string;
  } | null>(null);
  const [trendNode, setTrendNode] = useState<{
    id: number;
    name: string;
  } | null>(null);
  const [sources, setSources] = useCachedState<RemoteSourceItem[]>(
    PAGE,
    "sources",
    [],
  );
  const loadingRef = useRef(false);
  const reloadPendingRef = useRef(false);
  const metadataLoadedAtRef = useRef(0);

  const loadData = useCallback(
    async (initial = false, options?: { silent?: boolean }): Promise<void> => {
      const silent = options?.silent ?? false;

      if (loadingRef.current) {
        if (!silent && !initial) reloadPendingRef.current = true;

        return;
      }
      loadingRef.current = true;
      if (initial) setLoading(true);
      try {
        // Status comes with every poll; form capabilities and subscription
        // sources at most every thirty seconds.
        const metadata =
          !silent || Date.now() - metadataLoadedAtRef.current >= 30_000;
        const [capsRes, nodeRes, kernelRes, inboundRes, sourceRes] =
          await Promise.all([
            metadata ? getKernelCapabilities() : null,
            metadata ? getNodeList() : null,
            metadata ? getKernelList() : null,
            getInboundList(),
            metadata ? getRemoteSources() : null,
          ]);

        // Something changed meanwhile: these answers may be from before it.
        if (reloadPendingRef.current) return;
        if (metadata) metadataLoadedAtRef.current = Date.now();
        if (capsRes?.code === 0) setCaps(capsRes.data);
        if (sourceRes?.code === 0) setSources(sourceRes.data ?? []);
        if (nodeRes?.code === 0) setNodes(nodeRes.data || []);
        if (kernelRes?.code === 0) setKernels(kernelRes.data || []);
        if (inboundRes.code === 0) {
          const rows = inboundRes.data || [];

          setInbounds((prev) => {
            const previous = new Map(prev.map((i) => [i.id, i]));

            return rows.map((i) => ({
              ...i,
              probe: latestProbe(i.probe, previous.get(i.id)?.probe),
            }));
          });
          setLoadError("");
          markPageCached(PAGE);
          setSelectedIds((prev) => {
            if (prev.size === 0) return prev;
            const alive = new Set(rows.map((i) => i.id));

            return new Set([...prev].filter((id) => alive.has(id)));
          });
        } else {
          // Shown in place of the list as long as there is none.
          setLoadError(inboundRes.msg || "获取入站列表失败");
          if (!silent && pageCached(PAGE)) {
            toast.error(inboundRes.msg || "获取入站列表失败");
          }
        }
      } catch {
        if (!silent) toast.error("加载数据失败");
      } finally {
        loadingRef.current = false;
        if (initial) setLoading(false);
        if (reloadPendingRef.current) {
          reloadPendingRef.current = false;
          void loadData(false);
        }
      }
    },
    [],
  );

  useEffect(() => {
    // With cached data on screen, reload without the loading state.
    loadData(!pageCached(PAGE));
  }, [loadData]);
  useVisiblePolling(
    useCallback(() => loadData(false, { silent: true }), [loadData]),
  );

  const nodeOptions = useMemo(() => {
    const map = new Map<string, string>();

    for (const i of inbounds) {
      map.set(groupKeyOf(i), groupLabelOf(i));
    }

    return [...map.entries()].sort((a, b) => a[1].localeCompare(b[1], "zh-CN"));
  }, [inbounds]);

  const allTags = useMemo(() => collectTags(inbounds), [inbounds]);
  // A remembered tag that no node carries any more filters nothing.
  const activeTag = allTags.includes(tagFilter) ? tagFilter : "";

  const filtered = useMemo(() => {
    const kw = searchKeyword.trim().toLowerCase();

    return inbounds.filter(
      (i) =>
        (!nodeFilter || groupKeyOf(i) === nodeFilter) &&
        (!activeTag || (i.tags ?? []).includes(activeTag)) &&
        (!kw ||
          [
            i.name,
            i.nodeName,
            i.protocol,
            String(i.port),
            i.remark,
            ...(i.tags ?? []),
          ]
            .join(" ")
            .toLowerCase()
            .includes(kw)),
    );
  }, [inbounds, searchKeyword, nodeFilter, activeTag]);

  // Grouped by server, imported nodes last; one group shows as a flat list.
  const inboundGroups = groupItems(filtered, groupKeyOf, (_key, i) =>
    groupLabelOf(i),
  ).sort((a, b) => groupRank(a.key) - groupRank(b.key));
  const grouped = new Set(inbounds.map(groupKeyOf)).size > 1;

  const openCreate = () => {
    const firstKernelNode = kernels[0]?.nodeId;

    setFormInitial(
      emptyForm(caps, firstKernelNode ? String(firstKernelNode) : ""),
    );
    setFormOpen(true);
  };

  const openTags = (item: InboundApiItem) =>
    setTagTarget({ ids: [item.id], tags: item.tags ?? [], title: item.name });

  const openEdit = (item: InboundApiItem) => {
    setFormInitial(formFromItem(item));
    setFormOpen(true);
  };

  // Kernels live under 节点 → 内核.
  const handleInstallFromForm = useCallback(
    (nodeId: number, kernelType: string) => {
      setFormOpen(false);
      navigate("/node", {
        state: { install: { nodeId, kernelType } } satisfies NodeHubState,
      });
    },
    [navigate],
  );

  const handleToggle = async (item: InboundApiItem) => {
    setToggling(item.id);
    try {
      const res = await toggleInbound(item.id, !item.enabled);

      if (res.code !== 0) {
        toast.error(res.msg || "操作失败", { duration: 8000 });
      } else {
        setInbounds((prev) =>
          prev.map((i) =>
            i.id === item.id ? { ...i, enabled: !item.enabled } : i,
          ),
        );
        if (res.msg && res.msg !== "操作成功") toast(res.msg, { icon: "⚠️" });
      }
      void loadData(false);
    } finally {
      setToggling(null);
    }
  };

  const runConfirm = async () => {
    if (!confirm) return;
    setConfirmLoading(true);
    try {
      const { action, item } = confirm;
      const res =
        action === "delete"
          ? await deleteInbound(item.id)
          : action === "regenerate"
            ? await regenerateInbound(item.id)
            : await resetInboundTraffic(item.id);

      if (res.code !== 0) {
        toast.error(res.msg || "操作失败");

        return;
      }
      if (res.msg && res.msg !== "操作成功") {
        toast(res.msg, { icon: "⚠️" });
      } else {
        toast.success("操作成功");
      }
      setConfirm(null);
      await loadData(false);
    } finally {
      setConfirmLoading(false);
    }
  };

  const allFilteredSelected =
    filtered.length > 0 && filtered.every((i) => selectedIds.has(i.id));

  const toggleSelect = (id: number) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);

      if (next.has(id)) next.delete(id);
      else next.add(id);

      return next;
    });
  };

  const toggleSelectAll = () => {
    setSelectedIds((prev) => {
      const next = new Set(prev);

      for (const i of filtered) {
        if (allFilteredSelected) next.delete(i.id);
        else next.add(i.id);
      }

      return next;
    });
  };

  const exitSelectMode = () => {
    setSelectMode(false);
    setSelectedIds(new Set());
  };

  const runBatchDelete = async () => {
    if (selectedIds.size === 0) return;
    setBatchDeleting(true);
    try {
      const res = await batchDeleteInbounds([...selectedIds]);

      if (res.code !== 0) {
        toast.error(res.msg || "删除失败");

        return;
      }
      const { successCount = 0, failCount = 0 } = res.data ?? {};

      if (res.msg && res.msg !== "操作成功") {
        toast(res.msg, { icon: "⚠️" });
      } else if (failCount > 0) {
        toast(`已删除 ${successCount} 个，${failCount} 个失败`, {
          icon: "⚠️",
        });
      } else {
        toast.success(`已删除 ${successCount} 个入站`);
      }
      setBatchDeleteOpen(false);
      exitSelectMode();
      await loadData(false);
    } catch {
      toast.error("删除失败");
    } finally {
      setBatchDeleting(false);
    }
  };

  const runBatchToggle = async (enabled: boolean) => {
    if (selectedIds.size === 0) return;
    setBatchToggling(true);
    try {
      const res = await batchToggleInbounds([...selectedIds], enabled);

      if (res.code !== 0) {
        toast.error(res.msg || "操作失败");

        return;
      }
      const { successCount = 0, failCount = 0 } = res.data ?? {};
      const verb = enabled ? "启用" : "停用";

      if (res.msg && res.msg !== "操作成功") {
        toast(res.msg, { icon: "⚠️" });
      } else if (failCount > 0) {
        toast(`已${verb} ${successCount} 个，${failCount} 个失败`, {
          icon: "⚠️",
        });
      } else {
        toast.success(`已${verb} ${successCount} 个入站`);
      }
      exitSelectMode();
      await loadData(false);
    } catch {
      toast.error("操作失败");
    } finally {
      setBatchToggling(false);
    }
  };

  const runProbe = async () => {
    setProbing(true);
    try {
      const res = await probeInbounds();

      if (res.code !== 0) {
        toast.error(res.msg || "检测失败");

        return;
      }
      const results = Object.values(res.data ?? {}).filter((p) => !p.skipped);
      const down = results.filter((p) => !p.ok).length;

      if (down > 0) {
        toast(`${results.length - down} 个可连接，${down} 个连不上`, {
          icon: "⚠️",
        });
      } else {
        toast.success(`${results.length} 个节点都能连接`);
      }
      await loadData(false);
    } catch {
      toast.error("检测失败");
    } finally {
      setProbing(false);
    }
  };

  // Probes one inbound again and patches its result in place.
  const probeOne = async (id: number) => {
    setProbingIds((prev) => new Set(prev).add(id));
    try {
      const res = await probeInbounds([id]);
      const probe = res.code === 0 ? res.data?.[String(id)] : undefined;

      if (!probe) {
        toast.error(res.msg || "检测失败");

        return;
      }
      setInbounds((prev) =>
        prev.map((i) =>
          i.id === id ? { ...i, probe: latestProbe(probe, i.probe) } : i,
        ),
      );
    } catch {
      toast.error("检测失败");
    } finally {
      setProbingIds((prev) => {
        const next = new Set(prev);

        next.delete(id);

        return next;
      });
    }
  };

  const gridClass = "flex flex-col";

  /** What can be done with a node: its dialog and its row's menu. */
  const listActions = (item: InboundApiItem): SheetAction[] => {
    const share = {
      key: "share",
      label: "分享",
      onPress: () => setSharing(item),
    };
    const relay = {
      key: "relay",
      label: "中转",
      onPress: () => setRelaying(item),
    };
    const details = {
      key: "details",
      label: "参数",
      onPress: () => setDetails(item),
    };
    const tags = { key: "tags", label: "标签", onPress: () => openTags(item) };
    const remove: SheetAction = {
      key: "delete",
      label: "删除",
      color: "danger",
      onPress: () => setConfirm({ action: "delete", item }),
    };

    if (item.external) {
      return [
        share,
        relay,
        details,
        { key: "edit", label: "编辑", onPress: () => setExternalEdit(item) },
        tags,
        remove,
      ];
    }

    return [
      share,
      relay,
      ...(item.kernelType === "snell"
        ? []
        : [{ key: "split", label: "出站", onPress: () => setSplitting(item) }]),
      details,
      { key: "edit", label: "编辑", onPress: () => openEdit(item) },
      tags,
      {
        key: "reset",
        label: "重置流量",
        onPress: () => setConfirm({ action: "reset", item }),
      },
      {
        key: "regenerate",
        label: "换密钥",
        onPress: () => setConfirm({ action: "regenerate", item }),
      },
      remove,
    ];
  };

  const renderInbound = (item: InboundApiItem) => {
    const { probe, kernelBad, failed, unreachable, exitDown, running, text } =
      inboundState(item);
    const ruleExitsDown = item.exitProblems?.filter((p) => !p.default) ?? [];
    // The group header already names the server.
    const where = item.external
      ? grouped
        ? item.listen
        : EXTERNAL_LABEL
      : grouped
        ? (KERNEL_LABELS[item.kernelType] ?? item.kernelType)
        : item.nodeName;

    const selected = selectMode && selectedIds.has(item.id);
    // Built inbounds show their node's latency and routes on the 节点
    // page; only imported nodes, which have no node here, measure their own.
    const latency =
      item.external && item.enabled && item.probe?.skipped !== true ? (
        <LatencyCell
          probe={probe}
          probing={probingIds.has(item.id)}
          onProbe={() => probeOne(item.id)}
        />
      ) : null;
    const activate = () =>
      selectMode ? toggleSelect(item.id) : setSheetFor(item.id);
    const dotClass =
      failed || unreachable || (exitDown && !kernelBad)
        ? "bg-danger"
        : running
          ? "bg-success"
          : item.enabled
            ? "bg-warning"
            : "bg-default-300";

    const actions = listActions(item);
    const badges = (
      <>
        <TagChips max={3} tags={item.tags} />
        {item.outboundIpStrategy && item.outboundIpStrategy !== "auto" && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="primary"
            size="sm"
            variant="flat"
          >
            {
              {
                ipv4_only: "IPv4 出站",
                ipv6_only: "IPv6 出站",
                prefer_ipv4: "优先 IPv4",
                prefer_ipv6: "优先 IPv6",
              }[item.outboundIpStrategy]
            }
          </Chip>
        )}
        {item.relayCount > 0 && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="secondary"
            size="sm"
            variant="flat"
          >
            {item.relayCount} 中转
          </Chip>
        )}
        {item.outboundId > 0 && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color={item.outboundMissing ? "danger" : "primary"}
            size="sm"
            title="流量不从本服务器直接出去，在「出站」里设置"
            variant="flat"
          >
            {item.outboundMissing ? "出口已删除" : `经 ${item.outboundName}`}
          </Chip>
        )}
        {unreachable && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="danger"
            size="sm"
            title={probe?.from || "从面板服务器检测"}
            variant="flat"
          >
            {text}
          </Chip>
        )}
        {exitDown && !item.outboundMissing && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="danger"
            size="sm"
            title={exitDetail([exitDown])}
            variant="flat"
          >
            {exitBadge(exitDown)}
          </Chip>
        )}
        {ruleExitsDown.length > 0 && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="warning"
            size="sm"
            title={exitDetail(ruleExitsDown)}
            variant="flat"
          >
            分流出口不可用
          </Chip>
        )}
        {item.splitRules?.length > 0 && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color="primary"
            size="sm"
            variant="flat"
          >
            分流
          </Chip>
        )}
        {item.relayOnly && (
          <Chip className="shrink-0 whitespace-nowrap" size="sm" variant="flat">
            仅中转
          </Chip>
        )}
        {kernelBad && (
          <Chip
            className="shrink-0 whitespace-nowrap"
            color={failed ? "danger" : "warning"}
            size="sm"
            title={text}
            variant="flat"
          >
            {kernelStatusText(item.kernelStatus)}
          </Chip>
        )}
      </>
    );

    return (
      <InboundRow
        key={item.id}
        actions={actions}
        activate={activate}
        badges={badges}
        dotClass={dotClass}
        handleToggle={handleToggle}
        item={item}
        latency={latency}
        selectMode={selectMode}
        selected={selected}
        setSheetFor={setSheetFor}
        text={text}
        toggleSelect={toggleSelect}
        toggling={toggling}
        where={where}
      />
    );
  };

  if (loading) {
    return <PageLoadingState message="正在加载..." />;
  }

  const sheetItem = inbounds.find((i) => i.id === sheetFor) ?? null;
  const sheetState = sheetItem && inboundState(sheetItem);
  const notices = kernelNotices(inbounds);
  const tabs: Array<{
    key: PageTab | "relay";
    label: string;
    badge?: React.ReactNode;
  }> = [
    { key: "inbounds", label: "入站节点", badge: inbounds.length || undefined },
    {
      key: "sources",
      label: "外部订阅源",
      badge: sources.some((s) => s.lastError) ? (
        <span className="text-danger">异常</span>
      ) : (
        sources.length || undefined
      ),
    },
    { key: "relay", label: "中转" },
  ];

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader
        description="按服务器一键创建多协议入站节点，或导入外部节点统一纳管"
        title="节点管理"
      />
      <PageTabs<PageTab | "relay">
        tabs={tabs}
        value={tab}
        onChange={(key) => (key === "relay" ? navigate("/relay") : setTab(key))}
      />

      {tab === "sources" && (
        <RemoteSourcesSection
          sources={sources}
          onChanged={() => loadData(false)}
        />
      )}

      {tab === "inbounds" && (
        <>
          {!selectMode && (
            <PageToolbar
              more={[
                {
                  key: "probe",
                  label: probing ? "检测中…" : "检测节点连通性",
                  disabled: probing || inbounds.length === 0,
                  onPress: runProbe,
                },
                {
                  key: "import",
                  label: "导入节点",
                  onPress: () => setImportOpen(true),
                },
                {
                  key: "batch",
                  label: "批量操作",
                  disabled: inbounds.length === 0,
                  onPress: () => setSelectMode(true),
                },
              ]}
              placeholder="搜索名称、服务器、协议、端口、标签"
              primary={{
                key: "create",
                label: "新建入站",
                disabled: kernels.length === 0,
                onPress: openCreate,
              }}
              search={searchKeyword}
              onSearch={setSearchKeyword}
            >
              {nodeOptions.length > 1 && (
                <select
                  aria-label="按服务器筛选"
                  className="select-chevron h-9 max-w-[10rem] shrink-0 truncate rounded-[9px] border border-border bg-content1 pl-3 text-[13px] text-default-600 outline-none transition-colors hover:border-default-300 focus:border-primary"
                  value={nodeFilter}
                  onChange={(e) => setNodeFilter(e.target.value)}
                >
                  <option value="">全部服务器</option>
                  {nodeOptions.map(([id, name]) => (
                    <option key={id} value={id}>
                      {name}
                    </option>
                  ))}
                </select>
              )}
              {allTags.length > 0 && (
                <select
                  aria-label="按标签筛选"
                  className="select-chevron h-9 max-w-[8rem] shrink-0 truncate rounded-[9px] border border-border bg-content1 pl-3 text-[13px] text-default-600 outline-none transition-colors hover:border-default-300 focus:border-primary"
                  value={activeTag}
                  onChange={(e) => setTagFilter(e.target.value)}
                >
                  <option value="">全部标签</option>
                  {allTags.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              )}
            </PageToolbar>
          )}

          {selectMode && (
            <div className="sticky top-0 z-10 mb-2 flex flex-wrap items-center gap-2 border-b border-divider bg-background py-2">
              <span className="text-sm text-default-600">
                已选 {selectedIds.size} 个
              </span>
              <div className="ml-auto flex flex-wrap justify-end gap-2">
                <Button
                  color="primary"
                  isDisabled={filtered.length === 0}
                  size="sm"
                  variant="flat"
                  onPress={toggleSelectAll}
                >
                  {allFilteredSelected ? "取消全选" : "全选"}
                </Button>
                <Button
                  color="success"
                  isDisabled={selectedIds.size === 0 || batchToggling}
                  size="sm"
                  variant="flat"
                  onPress={() => runBatchToggle(true)}
                >
                  启用
                </Button>
                <Button
                  color="warning"
                  isDisabled={selectedIds.size === 0 || batchToggling}
                  size="sm"
                  variant="flat"
                  onPress={() => runBatchToggle(false)}
                >
                  停用
                </Button>
                <Button
                  isDisabled={selectedIds.size === 0}
                  size="sm"
                  variant="flat"
                  onPress={() => {
                    const chosen = inbounds.filter((i) =>
                      selectedIds.has(i.id),
                    );
                    // Start from the tags they all share.
                    const shared = (chosen[0]?.tags ?? []).filter((t) =>
                      chosen.every((i) => (i.tags ?? []).includes(t)),
                    );

                    setTagTarget({
                      ids: chosen.map((i) => i.id),
                      tags: shared,
                      title: `已选 ${chosen.length} 个`,
                    });
                  }}
                >
                  标签
                </Button>
                <Button
                  color="danger"
                  isDisabled={selectedIds.size === 0}
                  size="sm"
                  variant="flat"
                  onPress={() => setBatchDeleteOpen(true)}
                >
                  删除
                </Button>
                <Button size="sm" variant="light" onPress={exitSelectMode}>
                  完成
                </Button>
              </div>
            </div>
          )}

          {notices.length > 0 && (
            <div className="mb-4 space-y-1 break-words rounded-xl bg-warning/10 p-3 text-sm">
              {notices.map((n) => (
                <p key={n}>{n}</p>
              ))}
            </div>
          )}

          {inbounds.length === 0 && loadError ? (
            <EmptyHint
              action={{
                key: "reload",
                label: "重新加载",
                onPress: () => void loadData(true),
              }}
              text={loadError}
            />
          ) : filtered.length === 0 ? (
            <Card className="shadow-sm bg-default-50/50">
              <CardBody className="text-center py-16 flex flex-col items-center justify-center gap-3">
                <h3 className="text-lg font-medium">
                  {inbounds.length === 0 ? "暂无入站" : "没有匹配的入站"}
                </h3>
                <p className="text-default-500 text-sm max-w-sm">
                  {kernels.length === 0 && inbounds.length === 0
                    ? "先在服务器上安装内核，然后在这里创建 VLESS-Reality、SS2022 等入站；也可以点“导入”，导入别处搭好的 ss 节点用来对接中转。"
                    : inbounds.length === 0
                      ? "点击“新建入站”，选择一个模板即可快速创建。"
                      : "换个关键词、服务器或标签试试。"}
                </p>
                {kernels.length === 0 && inbounds.length === 0 && (
                  <Button
                    color="primary"
                    size="sm"
                    variant="flat"
                    onPress={() =>
                      navigate("/node", {
                        state: { tab: "kernels" } satisfies NodeHubState,
                      })
                    }
                  >
                    去安装内核
                  </Button>
                )}
              </CardBody>
            </Card>
          ) : !grouped ? (
            <div className="qz-card overflow-hidden">
              <StaggerList className={gridClass}>
                {filtered.map((i) => (
                  <StaggerItem key={i.id}>{renderInbound(i)}</StaggerItem>
                ))}
              </StaggerList>
            </div>
          ) : (
            <div className="space-y-3">
              {inboundGroups.map((g) => {
                const id = `inbound:node:${g.key}`;
                const folded = isCollapsed(id);
                const off = g.items.filter((i) => !i.enabled).length;

                return (
                  <div key={g.key}>
                    <GroupHeader
                      collapsed={folded}
                      count={g.items.length}
                      extra={
                        off > 0 ? (
                          <Chip size="sm" variant="flat">
                            {off} 个已停用
                          </Chip>
                        ) : undefined
                      }
                      title={g.title}
                      unit="个入站"
                      onToggle={() => toggleCollapsed(id)}
                    />
                    {!folded && (
                      <div
                        className={`qz-card mt-1.5 overflow-hidden ${gridClass}`}
                      >
                        {g.items.map(renderInbound)}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </>
      )}

      <ActionSheet
        actions={sheetItem ? listActions(sheetItem) : []}
        isOpen={Boolean(sheetItem)}
        subtitle={
          sheetItem &&
          `${sheetItem.external ? EXTERNAL_LABEL : sheetItem.nodeName} · ${
            sheetItem.listen === "::" || sheetItem.listen === "0.0.0.0"
              ? ""
              : `${sheetItem.listen}:`
          }${sheetItem.port}`
        }
        title={sheetItem?.name ?? ""}
        onClose={() => setSheetFor(null)}
      >
        {sheetItem && sheetState && (
          <div className="space-y-2">
            {sheetItem.enabled && !sheetState.running && (
              <p
                className={`break-words text-sm ${sheetState.kernelBad && !sheetState.failed ? "text-warning-700 dark:text-warning-400" : "text-danger"}`}
              >
                {sheetState.text}
                {sheetState.failed &&
                  "。请修改或先停用这个节点，这台服务器才能用上最新的配置"}
              </p>
            )}
            <div className="flex flex-wrap gap-1.5">
              <Chip color="primary" size="sm" variant="flat">
                {describeInbound(sheetItem)}
              </Chip>
              <TagChips tags={sheetItem.tags} />
              <Chip size="sm" variant="flat">
                {sheetItem.external
                  ? "导入"
                  : (KERNEL_LABELS[sheetItem.kernelType] ??
                    sheetItem.kernelType)}
              </Chip>
              {sheetItem.relayOnly && (
                <Chip size="sm" variant="flat">
                  仅中转
                </Chip>
              )}
              {sheetItem.acceptProxyProtocol && (
                <Chip size="sm" variant="flat">
                  真实 IP
                </Chip>
              )}
              {sheetItem.relayWhitelist && (
                <Chip color="warning" size="sm" variant="flat">
                  白名单
                </Chip>
              )}
            </div>
            <div className="flex justify-between text-sm">
              <span className="text-default-500">流量</span>
              <span className="tabular-nums text-xs">
                ↑ {formatTraffic(sheetItem.uploadBytes)} · ↓{" "}
                {formatTraffic(sheetItem.downloadBytes)}
              </span>
            </div>
            {sheetItem.external && (
              <p className="text-xs text-default-500">
                没有流量统计；原服务器上的配置变了，请在“编辑”里同步
              </p>
            )}
            {sheetItem.remark && (
              <p className="text-xs text-default-500">{sheetItem.remark}</p>
            )}
          </div>
        )}
      </ActionSheet>

      <ShareModal item={sharing} onClose={() => setSharing(null)} />
      <SplitModal
        categories={caps?.splitCategories ?? []}
        inbounds={inbounds}
        item={splitting}
        kernelVersion={
          kernels.find((k) => k.id === splitting?.kernelId)?.installedVersion
        }
        onClose={() => setSplitting(null)}
        onSaved={() => loadData(false)}
      />
      <ImportModal
        isOpen={importOpen}
        ssMethods={caps?.ssMethods ?? []}
        tagSuggestions={allTags}
        onClose={() => setImportOpen(false)}
        onImported={() => loadData(false)}
        onSourceAdded={() => {
          setTab("sources");
          loadData(false);
        }}
      />
      <TagsModal
        suggestions={allTags}
        target={tagTarget}
        onClose={() => setTagTarget(null)}
        onSaved={() => loadData(false)}
      />
      <ExternalEditModal
        item={externalEdit}
        ssMethods={caps?.ssMethods ?? []}
        onClose={() => setExternalEdit(null)}
        onSaved={() => loadData(false)}
      />
      <RelayModal
        item={relaying}
        onChanged={() => loadData(false)}
        onClose={() => setRelaying(null)}
      />

      <InboundFormModal
        caps={caps}
        inbounds={inbounds}
        initial={formInitial}
        isOpen={formOpen}
        kernels={kernels}
        nodes={nodes}
        onInstallKernel={handleInstallFromForm}
        onOpenChange={setFormOpen}
        onSaved={() => loadData(false)}
      />

      <Modal
        classNames={{ base: modalBase }}
        isOpen={Boolean(details)}
        placement="center"
        scrollBehavior="inside"
        size="2xl"
        onOpenChange={(open) => !open && setDetails(null)}
      >
        <ModalContent>
          {() => (
            <>
              <ModalHeader closable className="flex flex-col gap-1">
                <h2 className="text-lg font-bold">{details?.name}</h2>
                <p className="text-small text-default-500">
                  手动配置客户端时使用；一般直接用“分享”或订阅导入即可
                </p>
              </ModalHeader>
              <ModalBody>
                <div className="divide-y divide-divider">
                  {details &&
                    detailRows(details).map(([k, v]) => (
                      <div
                        key={k}
                        className="flex items-center justify-between gap-3 py-2"
                      >
                        <span className="text-sm text-default-500 shrink-0">
                          {k}
                        </span>
                        <div className="flex items-center gap-1 min-w-0">
                          <span className="text-sm tabular-nums break-all text-right">
                            {v}
                          </span>
                          <Button
                            isIconOnly
                            aria-label={`复制${k}`}
                            size="sm"
                            variant="light"
                            onPress={() => copyText(v)}
                          >
                            <Copy className="w-3.5 h-3.5" />
                          </Button>
                        </div>
                      </div>
                    ))}
                </div>
              </ModalBody>
            </>
          )}
        </ModalContent>
      </Modal>

      <Modal
        classNames={{ base: modalBase }}
        isOpen={Boolean(confirm)}
        placement="center"
        onOpenChange={(open) => !open && setConfirm(null)}
      >
        <ModalContent>
          {(onClose) =>
            confirm && (
              <>
                <ModalHeader>
                  <h2
                    className={`text-lg font-bold ${
                      confirm.action === "delete" ? "text-danger" : ""
                    }`}
                  >
                    {CONFIRM_TEXT[confirm.action].title}
                  </h2>
                </ModalHeader>
                <ModalBody>
                  <p className="text-default-600">
                    入站{" "}
                    <span className="font-semibold text-foreground">
                      {confirm.item.name}
                    </span>
                  </p>
                  <p className="text-small text-default-500">
                    {confirm.item.external && confirm.action === "delete"
                      ? "只删除面板里的记录和相关中转，原服务器上的节点不受影响。"
                      : confirm.action === "regenerate" &&
                          !MULTI_USER_PROTOCOLS.has(confirm.item.protocol)
                        ? "会更换这个节点的密码或密钥。这种协议所有人共用一份，大家原来的配置都会失效：用节点分享链接的客户端需要重新导入，用订阅的成员要更新一次订阅。"
                        : CONFIRM_TEXT[confirm.action].body}
                  </p>
                </ModalBody>
                <ModalFooter>
                  <Button variant="light" onPress={onClose}>
                    取消
                  </Button>
                  <Button
                    color={CONFIRM_TEXT[confirm.action].color}
                    isLoading={confirmLoading}
                    onPress={runConfirm}
                  >
                    {CONFIRM_TEXT[confirm.action].button}
                  </Button>
                </ModalFooter>
              </>
            )
          }
        </ModalContent>
      </Modal>

      <Modal
        classNames={{ base: modalBase }}
        isOpen={batchDeleteOpen}
        placement="center"
        onOpenChange={(open) => !open && setBatchDeleteOpen(false)}
      >
        <ModalContent>
          {(onClose) => {
            const chosen = inbounds.filter((i) => selectedIds.has(i.id));
            const panelOnly = chosen.every((i) => i.external);

            return (
              <>
                <ModalHeader>
                  <h2 className="text-lg font-bold text-danger">
                    删除 {chosen.length} 个入站
                  </h2>
                </ModalHeader>
                <ModalBody>
                  <p className="max-h-40 overflow-y-auto text-small text-default-600 break-all">
                    {chosen.map((i) => i.name).join("、")}
                  </p>
                  <p className="text-small text-default-500">
                    {panelOnly
                      ? "只删除面板里的记录和相关中转，原服务器上的节点不受影响。"
                      : "相关中转会一并删除；面板创建的入站会在服务器上立即停止，且无法恢复。"}
                  </p>
                </ModalBody>
                <ModalFooter>
                  <Button variant="light" onPress={onClose}>
                    取消
                  </Button>
                  <Button
                    color="danger"
                    isLoading={batchDeleting}
                    onPress={runBatchDelete}
                  >
                    删除
                  </Button>
                </ModalFooter>
              </>
            );
          }}
        </ModalContent>
      </Modal>
      <RouteModal
        nodeId={routeNode?.id ?? null}
        nodeName={routeNode?.name}
        onClose={() => setRouteNode(null)}
      />
      <LatencyTrendModal
        nodeId={trendNode?.id ?? null}
        nodeName={trendNode?.name}
        onClose={() => setTrendNode(null)}
      />
    </AnimatedPage>
  );
}
