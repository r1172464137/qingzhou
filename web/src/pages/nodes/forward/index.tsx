import type { BatchOperationFailure } from "@/api/types";

import {
  DndContext,
  DragEndEvent,
  KeyboardSensor,
  MouseSensor,
  pointerWithin,
  TouchSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  arrayMove,
  rectSortingStrategy,
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";

import {
  createForward,
  deleteForward,
  diagnoseForward,
  forceDeleteForward,
  getConfigByName,
  getForwardList,
  getNodeList,
  getTunnelList,
  pauseForwardService,
  resetForwardFlow,
  resumeForwardService,
  updateForward,
  updateForwardOrder,
  userTunnel,
} from "@/api";
import { diagnoseForwardStream } from "@/api/diagnosis-stream";
import { ActionSheet } from "@/components/action-sheet";
import { BatchActionResultModal } from "@/components/batch-action-result-modal";
import {
  EmptyHint,
  formatDate,
  ListGroup,
  ListRow,
  PageHeader,
  PageToolbar,
  SelectionBar,
} from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import {
  formatInAddress,
  formatRemoteAddress,
  hasMultipleAddresses,
  resolveForwardAddressAction,
  type ForwardAddressItem,
} from "@/pages/nodes/forward/address";
import {
  executeForwardBatchChangeTunnel,
  executeForwardBatchDelete,
  executeForwardBatchRedeploy,
  executeForwardBatchToggleService,
} from "@/pages/nodes/forward/batch-actions";
import {
  buildForwardDiagnosisFallbackResult,
  type ForwardDiagnosisResult,
} from "@/pages/nodes/forward/diagnosis";
import {
  buildForwardOrder,
  FORWARD_ORDER_KEY,
} from "@/pages/nodes/forward/order";
import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Progress } from "@/shadcn-bridge/heroui/progress";
import { copyWithToast } from "@/utils/clipboard";
import { formatTraffic } from "@/utils/traffic";
import { toastWarnings } from "@/utils/warnings";
// import { useMobileBreakpoint } from "@/hooks/useMobileBreakpoint";
import {
  AddressListModal,
  BatchChangeTunnelModal,
  BatchDeleteModal,
  DeleteForwardModal,
  ResetFlowModal,
} from "@/pages/nodes/forward/confirm-modals";
import { DiagnosisModal } from "@/pages/nodes/forward/diagnosis-modal";
import { ForwardFilterModal } from "@/pages/nodes/forward/filter-modal";
import { ForwardFormModal } from "@/pages/nodes/forward/forward-form-modal";
import {
  buildAvailableGroupData,
  buildForwardTunnelGroupKey,
  buildTunnelGroupCollapseKey,
  buildTunnelGroupSortableId,
  FORWARD_COMPACT_MODE_CONFIG_KEY,
  FORWARD_COMPACT_MODE_EVENT,
  groupForwards,
  isSameGroupCollapsedMap,
  isSameGroupOrderMap,
  mapForwardApiItems,
  normalizeForwardItems,
  parseTunnelGroupSortableId,
  sanitizeGroupCollapsedMap,
  sanitizeGroupOrderMap,
  UNCATEGORIZED_FORWARD_TUNNEL_NAME,
} from "@/pages/nodes/forward/grouping";
import { ExportModal, ImportModal } from "@/pages/nodes/forward/import-export";
import { orderForwards } from "@/pages/nodes/forward/order";
import {
  ForwardPageShell,
  getForwardRowStatus,
  SortableForwardRow,
  SortableTunnelGroup,
} from "@/pages/nodes/forward/sortable";
import {
  BatchProgressState,
  BatchResultModalState,
  EMPTY_BATCH_RESULT_MODAL_STATE,
  Forward,
  ForwardForm,
  ForwardGroupCollapsedMap,
  ForwardGroupOrderMap,
  ForwardUserGroup,
  Node,
  Tunnel,
} from "@/pages/nodes/forward/types";
import { useGroupPreferences } from "@/pages/nodes/forward/use-group-preferences";
import { useExport, useImport } from "@/pages/nodes/forward/use-transfer";
import { forwardFormErrors } from "@/pages/nodes/forward/validate";
import { useDiagnosis } from "@/pages/nodes/use-diagnosis";
import { JwtUtil } from "@/utils/jwt";
import { saveOrder } from "@/utils/order-storage";

// A revisit shows the last data at once and reloads in the background.
const PAGE = "forward";

export default function ForwardPage({
  embedded = false,
}: {
  /** Shown as a tab inside another page: no header or page padding. */
  embedded?: boolean;
} = {}) {
  const tokenUserId = JwtUtil.getUserIdFromToken();
  const tokenRoleId = JwtUtil.getRoleIdFromToken();
  const isAdmin = tokenRoleId === 0;

  const [compactMode, setCompactMode] = useState(false);

  // 在非精简模式下（compactMode=false），管理员默认展示全部用户规则（与 2.1.8-beta9 行为一致）。
  // 精简模式下默认仅展示管理员本人规则，避免在表格里混看不清所属用户。
  const defaultSearchUserId = useMemo(() => {
    if (isAdmin) {
      if (!compactMode) {
        return "all";
      }

      return tokenUserId ? tokenUserId.toString() : "all";
    }

    return tokenUserId ? tokenUserId.toString() : "all";
  }, [compactMode, isAdmin, tokenUserId]);

  const [searchParams, setSearchParams] = useState({
    name: "",
    userId: defaultSearchUserId,
    tunnelId: "all",
    inPort: "",
    remoteAddr: "",
  });
  const [isSearchModalOpen, setIsSearchModalOpen] = useState(false);

  const resetSearchParams = useCallback(() => {
    setSearchParams({
      name: "",
      userId: defaultSearchUserId,
      tunnelId: "all",
      inPort: "",
      remoteAddr: "",
    });
  }, [defaultSearchUserId]);

  const lastDefaultSearchUserIdRef = useRef(defaultSearchUserId);

  useEffect(() => {
    const previousDefault = lastDefaultSearchUserIdRef.current;

    lastDefaultSearchUserIdRef.current = defaultSearchUserId;

    if (!isAdmin || previousDefault === defaultSearchUserId) {
      return;
    }

    setSearchParams((prev) => {
      const hasOtherFilters =
        Boolean(prev.name.trim()) ||
        prev.tunnelId !== "all" ||
        Boolean(prev.inPort.trim()) ||
        Boolean(prev.remoteAddr.trim());

      if (hasOtherFilters) {
        return prev;
      }

      if (prev.userId !== previousDefault) {
        return prev;
      }

      return {
        ...prev,
        userId: defaultSearchUserId,
      };
    });
  }, [defaultSearchUserId, isAdmin]);

  const activeFilterCount =
    (searchParams.name.trim() ? 1 : 0) +
    (searchParams.userId !== defaultSearchUserId ? 1 : 0) +
    (searchParams.tunnelId !== "all" ? 1 : 0) +
    (searchParams.inPort.trim() ? 1 : 0) +
    (searchParams.remoteAddr.trim() ? 1 : 0);
  const [loading, setLoading] = useState(true);
  const [forwards, setForwards] = useCachedState<Forward[]>(
    PAGE,
    "forwards",
    [],
  );
  const [tunnels, setTunnels] = useCachedState<Tunnel[]>(PAGE, "tunnels", []);
  const [allTunnels, setAllTunnels] = useCachedState<Tunnel[]>(
    PAGE,
    "allTunnels",
    [],
  );
  const [nodes, setNodes] = useCachedState<Node[]>(PAGE, "nodes", []);
  //   const isMobile = useMobileBreakpoint();
  // searchKeyword removed
  // isSearchVisible removed

  // 筛选状态
  // filterUserId removed
  // filterTunnelId removed

  // 拖拽排序相关状态
  const [forwardOrder, setForwardOrder] = useCachedState<number[]>(
    PAGE,
    "forwardOrder",
    [],
  );

  // 模态框状态
  const [modalOpen, setModalOpen] = useState(false);
  // isFilterModalOpen removed
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [resetFlowModalOpen, setResetFlowModalOpen] = useState(false);
  const [addressModalOpen, setAddressModalOpen] = useState(false);
  const [isEdit, setIsEdit] = useState(false);
  const [submitLoading, setSubmitLoading] = useState(false);
  const [deleteLoading, setDeleteLoading] = useState(false);
  const [resetFlowLoading, setResetFlowLoading] = useState(false);
  const [forwardToDelete, setForwardToDelete] = useState<Forward | null>(null);
  const [forwardToResetFlow, setForwardToResetFlow] = useState<Forward | null>(
    null,
  );
  const diagnosis = useDiagnosis<Forward, ForwardDiagnosisResult>();
  const groups = useGroupPreferences(PAGE, tokenUserId, isAdmin);
  const exporting = useExport(forwards);
  const [addressModalTitle, setAddressModalTitle] = useState("");
  const [addressList, setAddressList] = useState<ForwardAddressItem[]>([]);

  // 表单状态
  const [form, setForm] = useState<ForwardForm>({
    name: "",
    tunnelId: null,
    inPort: null,
    inIp: "",
    remoteAddr: "",
    interfaceName: "",
    strategy: "fifo",
    proxyProtocol: 0,
    proxyProtocolReceive: 0,
    proxyProtocolSend: 0,
  });
  const [inIpTouched, setInIpTouched] = useState(false);

  // 表单验证错误
  const [errors, setErrors] = useState<{ [key: string]: string }>({});

  // 批量操作相关状态
  const [selectMode, setSelectMode] = useState(false);
  const [sheetForwardId, setSheetForwardId] = useState<number | null>(null);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  const [batchDeleteModalOpen, setBatchDeleteModalOpen] = useState(false);
  const [batchChangeTunnelModalOpen, setBatchChangeTunnelModalOpen] =
    useState(false);
  const [batchTargetTunnelId, setBatchTargetTunnelId] = useState<number | null>(
    null,
  );
  const [batchLoading, setBatchLoading] = useState(false);
  const [batchProgress, setBatchProgress] = useState<BatchProgressState>({
    active: false,
    label: "",
    percent: 0,
  });
  const [batchResultModal, setBatchResultModal] =
    useState<BatchResultModalState>(EMPTY_BATCH_RESULT_MODAL_STATE);

  const parseNodeIPs = (node?: Node): string[] => {
    if (!node) {
      return [];
    }

    const ips: string[] = [];
    const add = (value?: string) => {
      const trimmed = (value || "").trim();

      if (trimmed) {
        ips.push(trimmed);
      }
    };

    add(node.serverIpV4);
    add(node.serverIpV6);
    add(node.serverIp);

    (node.extraIPs || "")
      .split(",")
      .map((v) => v.trim())
      .filter((v) => v)
      .forEach((v) => ips.push(v));

    return Array.from(new Set(ips));
  };

  const tunnelInIpOptionMap = useMemo(() => {
    const map = new Map<number, string[]>();
    const nodeMap = new Map<number, Node>(nodes.map((n) => [n.id, n]));

    for (const tunnel of allTunnels) {
      const collected: string[] = [];
      const entryNodes = tunnel.inNodeId || [];

      for (const entry of entryNodes) {
        collected.push(...parseNodeIPs(nodeMap.get(entry.nodeId)));
      }

      if (collected.length === 0) {
        (tunnel.inIp || "")
          .split(",")
          .map((v) => v.trim())
          .filter((v) => v)
          .forEach((v) => collected.push(v));
      }

      map.set(tunnel.id, Array.from(new Set(collected)));
    }

    // Normal users cannot read the admin tunnel and server lists; their
    // tunnel list carries the choices instead.
    for (const tunnel of tunnels) {
      if (!map.has(tunnel.id) && tunnel.inIps) {
        map.set(tunnel.id, Array.from(new Set(tunnel.inIps)));
      }
    }

    return map;
  }, [allTunnels, tunnels, nodes]);

  // Another panel's server is counted there, and only for the whole share.
  const sharedEntryTunnels = useMemo(() => {
    const shared = new Set(
      nodes.filter((node) => node.isRemote === 1).map((node) => node.id),
    );

    return new Set(
      allTunnels
        .filter((tunnel) =>
          tunnel.inNodeId?.some((entry) => shared.has(entry.nodeId)),
        )
        .map((tunnel) => tunnel.id),
    );
  }, [allTunnels, nodes]);

  const findFormTunnel = useCallback(
    (id: number) =>
      allTunnels.find((tunnel) => tunnel.id === id) ??
      tunnels.find((tunnel) => tunnel.id === id),
    [allTunnels, tunnels],
  );

  const currentTunnelIpOptions = useMemo(() => {
    if (!form.tunnelId) {
      return [];
    }

    return tunnelInIpOptionMap.get(form.tunnelId) || [];
  }, [form.tunnelId, tunnelInIpOptionMap]);

  const isCurrentTunnelMultiEntrance = useMemo(() => {
    if (!form.tunnelId) {
      return false;
    }

    const currentTunnel = findFormTunnel(form.tunnelId);
    const entries =
      currentTunnel?.inNodeId?.length ?? currentTunnel?.inNodeNum ?? 0;

    return entries > 1;
  }, [findFormTunnel, form.tunnelId]);

  const isRealmTunnel = (id: number | null) =>
    id !== null && findFormTunnel(id)?.engine === "realm";

  // realm takes turns or hashes the client's address, whatever is saved.
  const effectiveStrategy = (tunnelId: number | null, strategy: string) =>
    isRealmTunnel(tunnelId) && strategy !== "hash" ? "round" : strategy;

  const currentTunnelPortRange = useMemo(() => {
    if (!form.tunnelId) {
      return null;
    }

    const currentTunnel = findFormTunnel(form.tunnelId);

    if (
      currentTunnel?.portRangeMin &&
      currentTunnel?.portRangeMax &&
      currentTunnel.portRangeMin > 0 &&
      currentTunnel.portRangeMax > 0
    ) {
      return {
        min: currentTunnel.portRangeMin,
        max: currentTunnel.portRangeMax,
      };
    }

    return null;
  }, [findFormTunnel, form.tunnelId]);

  useEffect(() => {
    const loadForwardCompactMode = async () => {
      try {
        const response = await getConfigByName(FORWARD_COMPACT_MODE_CONFIG_KEY);
        const enabled =
          response.code === 0 &&
          typeof response.data?.value === "string" &&
          response.data.value === "true";

        setCompactMode(enabled);
      } catch {
        setCompactMode(false);
      }
    };

    const handleCompactModeChanged = (event: Event) => {
      const customEvent = event as CustomEvent<{ enabled?: boolean }>;

      if (typeof customEvent.detail?.enabled === "boolean") {
        setCompactMode(customEvent.detail.enabled);
      }
    };

    loadForwardCompactMode();
    window.addEventListener(
      FORWARD_COMPACT_MODE_EVENT,
      handleCompactModeChanged,
    );

    return () => {
      window.removeEventListener(
        FORWARD_COMPACT_MODE_EVENT,
        handleCompactModeChanged,
      );
    };
  }, []);

  const applyForwardList = useCallback((items: Forward[]) => {
    const normalized = normalizeForwardItems(items);

    setForwards(normalized);

    const currentUserId = JwtUtil.getUserIdFromToken();
    const { order, fromDatabase } = buildForwardOrder(
      normalized,
      currentUserId,
    );

    setForwardOrder(order);

    if (fromDatabase) {
      saveOrder(FORWARD_ORDER_KEY, order);
    }
  }, []);

  const refreshForwardList = useCallback(
    async (lod = true) => {
      if (lod) {
        setLoading(true);
      }

      try {
        const forwardsRes = await getForwardList();

        if (forwardsRes.code === 0) {
          applyForwardList(mapForwardApiItems(forwardsRes.data || []));
        } else {
          toast.error(forwardsRes.msg || "获取规则列表失败");
        }
      } catch {
        toast.error("获取规则列表失败");
      } finally {
        if (lod) {
          setLoading(false);
        }
      }
    },
    [applyForwardList],
  );
  const importing = useImport(() => refreshForwardList(false));

  // 加载所有数据
  const loadData = useCallback(
    async (lod = true) => {
      setLoading(lod);
      try {
        // One round trip: the lists don't depend on each other.
        const [tunnelsRes, [allTunnelsRes, nodesRes]] = await Promise.all([
          userTunnel(),
          Promise.allSettled([getTunnelList(), getNodeList()]),
          refreshForwardList(false),
        ]);

        if (tunnelsRes.code === 0) {
          setTunnels(tunnelsRes.data || []);
        } else {
        }

        if (
          allTunnelsRes.status === "fulfilled" &&
          allTunnelsRes.value.code === 0
        ) {
          setAllTunnels((allTunnelsRes.value.data || []) as Tunnel[]);
        }

        if (nodesRes.status === "fulfilled" && nodesRes.value.code === 0) {
          setNodes((nodesRes.value.data || []) as Node[]);
        }

        markPageCached(PAGE);
      } catch {
        toast.error("加载数据失败");
      } finally {
        setLoading(false);
      }
    },
    [refreshForwardList],
  );

  useEffect(() => {
    loadData();
  }, [loadData]);

  // 表单验证
  const validateForm = (): boolean => {
    const problems = forwardFormErrors(form, currentTunnelPortRange);

    setErrors(problems);

    return Object.keys(problems).length === 0;
  };

  // 新增规则
  const handleAdd = () => {
    setIsEdit(false);
    setInIpTouched(false);
    setForm({
      name: "",
      tunnelId: null,
      inPort: null,
      inIp: "",
      remoteAddr: "",
      interfaceName: "",
      strategy: "fifo",
      proxyProtocol: 0,
      proxyProtocolReceive: 0,
      proxyProtocolSend: 0,
    });
    setErrors({});
    setModalOpen(true);
  };

  // 编辑规则
  const handleEdit = (forward: Forward) => {
    setIsEdit(true);
    setInIpTouched(false);
    setForm({
      id: forward.id,
      userId: forward.userId,
      name: forward.name,
      tunnelId: forward.tunnelId,
      inPort: forward.inPort,
      inIp: forward.listenIp,
      remoteAddr: forward.remoteAddr.split(",").join("\n"),
      interfaceName: forward.interfaceName || "",
      strategy: forward.strategy || "fifo",
      proxyProtocol: forward.proxyProtocol ?? 0,
      proxyProtocolReceive: forward.proxyProtocolReceive ?? 0,
      proxyProtocolSend:
        forward.proxyProtocolSend ?? forward.proxyProtocol ?? 0,
    });
    setErrors({});
    setModalOpen(true);
  };

  // 显示删除确认
  const handleDelete = (forward: Forward) => {
    setForwardToDelete(forward);
    setDeleteModalOpen(true);
  };

  const handleResetFlow = (forward: Forward) => {
    if ((forward.inFlow || 0) + (forward.outFlow || 0) <= 0) return;

    setForwardToResetFlow(forward);
    setResetFlowModalOpen(true);
  };

  const handleResetFlowModalOpenChange = (isOpen: boolean) => {
    if (resetFlowLoading) return;

    setResetFlowModalOpen(isOpen);
    if (!isOpen) {
      setForwardToResetFlow(null);
    }
  };

  const confirmResetFlow = async () => {
    if (!forwardToResetFlow) return;

    setResetFlowLoading(true);
    try {
      const res = await resetForwardFlow(forwardToResetFlow.id);

      if (res.code !== 0) {
        toast.error(res.msg || "流量清零失败");

        return;
      }

      toast.success("规则流量已清零");
      setResetFlowModalOpen(false);
      setForwardToResetFlow(null);
      await refreshForwardList(false);
    } catch {
      toast.error("流量清零失败");
    } finally {
      setResetFlowLoading(false);
    }
  };

  // 确认删除规则
  const confirmDelete = async () => {
    if (!forwardToDelete) return;

    setDeleteLoading(true);
    try {
      const res = await deleteForward(forwardToDelete.id);

      if (res.code === 0) {
        toast.success("删除成功");
        setDeleteModalOpen(false);
        setForwardToDelete(null);
        setForwards((prev) =>
          prev.filter((forward) => forward.id !== forwardToDelete.id),
        );
        setForwardOrder((prev) => {
          const next = prev.filter((id) => id !== forwardToDelete.id);

          saveOrder(FORWARD_ORDER_KEY, next);

          return next;
        });
        setSelectedIds((prev) => {
          const next = new Set(prev);

          next.delete(forwardToDelete.id);

          return next;
        });
      } else {
        // 删除失败，询问是否强制删除
        const confirmed = window.confirm(
          `常规删除失败：${res.msg || "删除失败"}\n\n是否需要强制删除？\n\n⚠️ 注意：强制删除不会去验证节点端是否已经删除对应的规则服务。`,
        );

        if (confirmed) {
          const forceRes = await forceDeleteForward(forwardToDelete.id);

          if (forceRes.code === 0) {
            toast.success("强制删除成功");
            setDeleteModalOpen(false);
            setForwardToDelete(null);
            setForwards((prev) =>
              prev.filter((forward) => forward.id !== forwardToDelete.id),
            );
            setForwardOrder((prev) => {
              const next = prev.filter((id) => id !== forwardToDelete.id);

              saveOrder(FORWARD_ORDER_KEY, next);

              return next;
            });
            setSelectedIds((prev) => {
              const next = new Set(prev);

              next.delete(forwardToDelete.id);

              return next;
            });
          } else {
            toast.error(forceRes.msg || "强制删除失败");
          }
        }
      }
    } catch {
      toast.error("删除失败");
    } finally {
      setDeleteLoading(false);
    }
  };

  // 处理隧道选择变化
  const handleTunnelChange = (tunnelId: string) => {
    const nextTunnelId = parseInt(tunnelId);
    const options = tunnelInIpOptionMap.get(nextTunnelId) || [];

    setInIpTouched(false);

    setForm((prev) => {
      const tunnelChanged = prev.tunnelId !== nextTunnelId;

      return {
        ...prev,
        tunnelId: nextTunnelId,
        inIp: tunnelChanged ? "" : options.includes(prev.inIp) ? prev.inIp : "",
      };
    });
  };

  // 提交表单
  const handleSubmit = async () => {
    if (!validateForm()) return;

    setSubmitLoading(true);
    try {
      const processedRemoteAddr = form.remoteAddr
        .split("\n")
        .map((addr) => addr.trim())
        .filter((addr) => addr)
        .join(",");

      const addressCount = processedRemoteAddr.split(",").length;
      const strategy =
        addressCount > 1
          ? effectiveStrategy(form.tunnelId, form.strategy)
          : "fifo";

      let res: { code: number; msg: string; data?: unknown };

      if (isEdit) {
        const updateData = {
          id: form.id,
          name: form.name,
          tunnelId: form.tunnelId,
          inPort: form.inPort,
          ...(inIpTouched ? { inIp: form.inIp || "" } : {}),
          remoteAddr: processedRemoteAddr,
          strategy,
          proxyProtocol: form.proxyProtocolSend,
          proxyProtocolReceive: form.proxyProtocolReceive,
          proxyProtocolSend: form.proxyProtocolSend,
        };

        res = await updateForward(updateData);
      } else {
        const createData = {
          name: form.name,
          tunnelId: form.tunnelId,
          inPort: form.inPort,
          inIp: form.inIp || undefined,
          remoteAddr: processedRemoteAddr,
          strategy,
          proxyProtocol: form.proxyProtocolSend,
          proxyProtocolReceive: form.proxyProtocolReceive,
          proxyProtocolSend: form.proxyProtocolSend,
        };

        res = await createForward(createData);
      }
      if (res.code === 0) {
        toastWarnings(res.data);
        toast.success(isEdit ? "修改成功" : "创建成功");
        setModalOpen(false);
        await refreshForwardList(false);
      } else {
        toast.error(res.msg || "操作失败", { duration: 8000 });
      }
    } catch {
      toast.error("操作失败");
    } finally {
      setSubmitLoading(false);
    }
  };

  // 处理服务开关
  const handleServiceToggle = async (forward: Forward) => {
    if (forward.status !== 1 && forward.status !== 0) {
      toast.error("规则状态异常，无法操作");

      return;
    }

    const targetState = !forward.serviceRunning;

    try {
      // 乐观更新UI
      setForwards((prev) =>
        prev.map((f) =>
          f.id === forward.id ? { ...f, serviceRunning: targetState } : f,
        ),
      );

      let res: { code: number; msg: string };

      if (targetState) {
        res = await resumeForwardService(forward.id);
      } else {
        res = await pauseForwardService(forward.id);
      }

      if (res.code === 0) {
        toast.success(targetState ? "服务已启动" : "服务已暂停");
        // 更新规则状态
        setForwards((prev) =>
          prev.map((f) =>
            f.id === forward.id ? { ...f, status: targetState ? 1 : 0 } : f,
          ),
        );
      } else {
        // 操作失败，恢复UI状态
        setForwards((prev) =>
          prev.map((f) =>
            f.id === forward.id ? { ...f, serviceRunning: !targetState } : f,
          ),
        );
        toast.error(res.msg || "操作失败");
      }
    } catch {
      // 操作失败，恢复UI状态
      setForwards((prev) =>
        prev.map((f) =>
          f.id === forward.id ? { ...f, serviceRunning: !targetState } : f,
        ),
      );
      toast.error("网络错误，操作失败");
    }
  };

  // 诊断规则
  const handleDiagnose = (forward: Forward) =>
    diagnosis.run({
      subject: forward,
      empty: ({ forwardName }) => ({
        forwardName: String(forwardName ?? "").trim() || forward.name,
        timestamp: Date.now(),
        results: [],
      }),
      stream: (handlers, signal) =>
        diagnoseForwardStream(forward.id, handlers, signal),
      atOnce: () => diagnoseForward(forward.id),
      failed: (description, message) =>
        buildForwardDiagnosisFallbackResult({
          forwardName: forward.name,
          remoteAddr: forward.remoteAddr,
          description,
          message,
        }),
    });

  // 格式化流量
  const formatFlow = (value: number): string => {
    return formatTraffic(value);
  };

  // 显示地址列表弹窗
  const showAddressModal = (
    addressString: string,
    port: number | null,
    title: string,
  ) => {
    const action = resolveForwardAddressAction(addressString, port, title);

    if (action.type === "none") {
      return;
    }

    if (action.type === "copy") {
      copyToClipboard(action.text, action.label);

      return;
    }

    setAddressList(action.items);
    setAddressModalTitle(action.title);
    setAddressModalOpen(true);
  };

  // 复制到剪贴板
  const copyToClipboard = async (text: string, label: string = "内容") => {
    await copyWithToast(text, `已复制${label}`);
  };

  // 复制地址
  const copyAddress = async (addressItem: ForwardAddressItem) => {
    try {
      setAddressList((prev) =>
        prev.map((item) =>
          item.id === addressItem.id ? { ...item, copying: true } : item,
        ),
      );
      await copyToClipboard(addressItem.address, "地址");
    } catch {
      toast.error("复制失败");
    } finally {
      setAddressList((prev) =>
        prev.map((item) =>
          item.id === addressItem.id ? { ...item, copying: false } : item,
        ),
      );
    }
  };

  // 复制所有地址
  const copyAllAddresses = async () => {
    if (addressList.length === 0) return;
    const allAddresses = addressList.map((item) => item.address).join("\n");

    await copyToClipboard(allAddresses, "所有地址");
  };

  // 获取状态显示
  const getStatusDisplay = (status: number) => {
    switch (status) {
      case 1:
        return { color: "success", text: "正常" };
      case 0:
        return { color: "warning", text: "暂停" };
      case -1:
        return { color: "danger", text: "异常" };
      default:
        return { color: "default", text: "未知" };
    }
  };

  // 获取策略显示
  const getStrategyDisplay = ({ tunnelId, strategy }: Forward) => {
    switch (effectiveStrategy(tunnelId, strategy)) {
      case "fifo":
        return { color: "primary", text: "主备" };
      case "round":
        return { color: "success", text: "轮询" };
      case "rand":
        return { color: "warning", text: "随机" };
      case "hash":
        return { color: "secondary", text: "哈希" };
      default:
        return { color: "default", text: "未知" };
    }
  };

  // 获取地址数量
  const getAddressCount = (addressString: string): number => {
    if (!addressString) return 0;
    const addresses = addressString
      .split("\n")
      .map((addr) => addr.trim())
      .filter((addr) => addr);

    return addresses.length;
  };

  // 处理拖拽结束
  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event;

    if (!active || !over || active.id === over.id) return;

    const activeGroup = parseTunnelGroupSortableId(active.id);
    const overGroup = parseTunnelGroupSortableId(over.id);

    if (activeGroup && overGroup) {
      if (compactMode || !groups.ready) {
        return;
      }

      if (activeGroup.userId !== overGroup.userId) {
        return;
      }

      const userIdKey = activeGroup.userId.toString();
      const currentOrder = groups.order[userIdKey] || [];
      const oldIndex = currentOrder.indexOf(activeGroup.tunnelKey);
      const newIndex = currentOrder.indexOf(overGroup.tunnelKey);

      if (oldIndex < 0 || newIndex < 0 || oldIndex === newIndex) {
        return;
      }

      const moved = arrayMove(currentOrder, oldIndex, newIndex);
      const nextOrderMap: ForwardGroupOrderMap = {
        ...groups.order,
        [userIdKey]: moved,
      };

      groups.saveOrder(nextOrderMap);

      return;
    }

    // 确保 forwardOrder 存在且有效
    if (!forwardOrder || forwardOrder.length === 0) return;

    const activeId = Number(active.id);
    const overId = Number(over.id);

    // 检查 ID 是否有效
    if (isNaN(activeId) || isNaN(overId)) return;

    const activeForward = forwards.find((forward) => forward.id === activeId);
    const overForward = forwards.find((forward) => forward.id === overId);
    const activeUserId = activeForward?.userId ?? 0;
    const overUserId = overForward?.userId ?? 0;
    const activeTunnelGroupKey = buildForwardTunnelGroupKey(
      activeForward?.tunnelName,
    );
    const overTunnelGroupKey = buildForwardTunnelGroupKey(
      overForward?.tunnelName,
    );

    // 非精简模式仅允许在同一用户+隧道分组内拖拽，避免混排
    if (!compactMode) {
      if (
        activeUserId !== overUserId ||
        activeTunnelGroupKey !== overTunnelGroupKey
      ) {
        return;
      }
    }

    let oldIndex: number;
    let newIndex: number;
    let currentOrder: number[];

    if (compactMode) {
      currentOrder = sortedForwards.map((f) => f.id);
      oldIndex = currentOrder.indexOf(activeId);
      newIndex = currentOrder.indexOf(overId);
    } else {
      currentOrder = forwardOrder;
      oldIndex = forwardOrder.indexOf(activeId);
      newIndex = forwardOrder.indexOf(overId);
    }

    if (oldIndex !== -1 && newIndex !== -1 && oldIndex !== newIndex) {
      const newOrder = arrayMove(currentOrder, oldIndex, newIndex);

      if (!compactMode) {
        setForwardOrder(newOrder);
        saveOrder(FORWARD_ORDER_KEY, newOrder);
      }

      // 持久化到数据库
      try {
        const forwardsToUpdate = newOrder.map((id, index) => ({
          id,
          inx: index,
        }));

        const response = await updateForwardOrder({
          forwards: forwardsToUpdate,
        });

        if (response.code === 0) {
          // 更新本地数据中的 inx 字段
          setForwards((prev) =>
            prev.map((forward) => {
              const updatedForward = forwardsToUpdate.find(
                (f) => f.id === forward.id,
              );

              if (updatedForward) {
                return { ...forward, inx: updatedForward.inx };
              }

              return forward;
            }),
          );
        } else {
          toast.error("保存排序失败：" + (response.msg || "未知错误"));
        }
      } catch {
        toast.error("保存排序失败，请重试");
      }
    }
  };
  const toggleSelect = (id: number, explicitSelected?: boolean) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      const shouldSelect =
        typeof explicitSelected === "boolean"
          ? explicitSelected
          : !next.has(id);

      if (shouldSelect) {
        next.add(id);
      } else {
        next.delete(id);
      }

      return next;
    });
  };
  const deselectAll = () => {
    setSelectedIds(new Set());
  };

  const presentBatchOutcome = useCallback(
    (outcome: {
      failureDetails?: BatchOperationFailure[];
      resultSummary?: string;
      resultTitle?: string;
      toastMessage: string;
      toastVariant: "success" | "error";
    }) => {
      const failureDetails = outcome.failureDetails || [];

      if (failureDetails.length > 0) {
        setBatchResultModal({
          failures: failureDetails,
          open: true,
          summary: outcome.resultSummary || outcome.toastMessage,
          title: outcome.resultTitle || "批量操作结果",
        });

        return;
      }

      if (outcome.toastVariant === "success") {
        toast.success(outcome.toastMessage);
      } else {
        toast.error(outcome.toastMessage);
      }
    },
    [],
  );

  const handleBatchDelete = async () => {
    if (selectedIds.size === 0) return;
    setBatchLoading(true);
    setBatchProgress({
      active: true,
      label: `正在删除 ${selectedIds.size} 项规则...`,
      percent: 30,
    });
    try {
      const outcome = await executeForwardBatchDelete(Array.from(selectedIds));

      presentBatchOutcome(outcome);

      if (outcome.shouldRefresh) {
        setBatchProgress({
          active: true,
          label: outcome.progressLabel || "正在刷新规则列表...",
          percent: outcome.progressPercent ?? 75,
        });
        setSelectedIds(new Set());
        setSelectMode(false);
        if (outcome.closeDeleteModal) {
          setBatchDeleteModalOpen(false);
        }
        await refreshForwardList(false);
      }
    } finally {
      setBatchProgress({ active: false, label: "", percent: 0 });
      setBatchLoading(false);
    }
  };

  const handleBatchToggleService = async (enable: boolean) => {
    if (selectedIds.size === 0) return;
    setBatchLoading(true);
    setBatchProgress({
      active: true,
      label: `正在${enable ? "启用" : "停用"} ${selectedIds.size} 项规则...`,
      percent: 30,
    });
    try {
      const outcome = await executeForwardBatchToggleService(
        Array.from(selectedIds),
        enable,
      );

      if (outcome.toastVariant === "success") {
        toast.success(outcome.toastMessage);
      } else {
        toast.error(outcome.toastMessage);
      }

      if (outcome.shouldRefresh) {
        setBatchProgress({
          active: true,
          label: outcome.progressLabel || "正在刷新规则列表...",
          percent: outcome.progressPercent ?? 75,
        });
        setSelectedIds(new Set());
        setSelectMode(false);
        await refreshForwardList(false);
      }
    } finally {
      setBatchProgress({ active: false, label: "", percent: 0 });
      setBatchLoading(false);
    }
  };

  const handleBatchRedeploy = async () => {
    if (selectedIds.size === 0) return;
    setBatchLoading(true);
    setBatchProgress({
      active: true,
      label: `正在重新下发 ${selectedIds.size} 项规则...`,
      percent: 30,
    });
    try {
      const outcome = await executeForwardBatchRedeploy(
        Array.from(selectedIds),
      );

      if (outcome.toastVariant === "success") {
        toast.success(outcome.toastMessage);
      } else {
        toast.error(outcome.toastMessage);
      }

      if (outcome.shouldRefresh) {
        setBatchProgress({
          active: true,
          label: outcome.progressLabel || "正在刷新规则列表...",
          percent: outcome.progressPercent ?? 75,
        });
        setSelectedIds(new Set());
        setSelectMode(false);
        await refreshForwardList(false);
      }
    } finally {
      setBatchProgress({ active: false, label: "", percent: 0 });
      setBatchLoading(false);
    }
  };

  const handleBatchChangeTunnel = async () => {
    if (selectedIds.size === 0 || !batchTargetTunnelId) return;
    setBatchLoading(true);
    setBatchProgress({
      active: true,
      label: `正在为 ${selectedIds.size} 项规则切换隧道...`,
      percent: 30,
    });
    try {
      const outcome = await executeForwardBatchChangeTunnel(
        Array.from(selectedIds),
        batchTargetTunnelId,
      );

      toastWarnings(outcome);
      if (outcome.toastVariant === "success") {
        toast.success(outcome.toastMessage);
      } else {
        toast.error(outcome.toastMessage);
      }

      if (outcome.shouldRefresh) {
        setBatchProgress({
          active: true,
          label: outcome.progressLabel || "正在刷新规则列表...",
          percent: outcome.progressPercent ?? 75,
        });
        setSelectedIds(new Set());
        setSelectMode(false);
        if (outcome.closeChangeTunnelModal) {
          setBatchChangeTunnelModalOpen(false);
        }
        if (outcome.resetTargetTunnel) {
          setBatchTargetTunnelId(null);
        }
        await refreshForwardList(false);
      }
    } finally {
      setBatchProgress({ active: false, label: "", percent: 0 });
      setBatchLoading(false);
    }
  };

  // 传感器配置 - 使用默认配置避免错误
  const sensors = useSensors(
    useSensor(MouseSensor, {
      activationConstraint: {
        distance: 8,
      },
    }),
    useSensor(TouchSensor, {
      activationConstraint: {
        delay: 250,
        tolerance: 8,
      },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  // 根据排序顺序获取规则列表
  const orderedForwards = useMemo(
    (): Forward[] => orderForwards(forwards, searchParams, forwardOrder),
    [forwards, forwardOrder, searchParams],
  );

  const availableGroupData = useMemo(
    () => buildAvailableGroupData(forwards),
    [forwards],
  );

  const sanitizedGroupOrderMap = useMemo(
    () =>
      sanitizeGroupOrderMap(
        groups.order,
        availableGroupData.availableTunnelKeysByUser,
      ),
    [groups.order, availableGroupData],
  );

  const sanitizedCollapsedTunnelGroups = useMemo(
    () =>
      sanitizeGroupCollapsedMap(
        groups.collapsed,
        availableGroupData.availableCollapseKeys,
      ),
    [groups.collapsed, availableGroupData],
  );

  useEffect(() => {
    if (!groups.ready || tokenUserId === null) {
      return;
    }

    if (forwards.length === 0) {
      return;
    }

    if (!isSameGroupOrderMap(groups.order, sanitizedGroupOrderMap)) {
      groups.saveOrder(sanitizedGroupOrderMap);
    }

    if (
      !isSameGroupCollapsedMap(groups.collapsed, sanitizedCollapsedTunnelGroups)
    ) {
      groups.saveCollapsed(sanitizedCollapsedTunnelGroups);
    }
  }, [
    groups.ready,
    tokenUserId,
    forwards,
    groups.order,
    sanitizedGroupOrderMap,
    groups.collapsed,
    sanitizedCollapsedTunnelGroups,
  ]);

  const groupedForwards = useMemo(
    (): ForwardUserGroup[] =>
      groupForwards(
        orderedForwards,
        sanitizedGroupOrderMap,
        isAdmin,
        tokenUserId,
      ),
    [orderedForwards, isAdmin, tokenUserId, sanitizedGroupOrderMap],
  );

  const sortedForwards = useMemo(() => {
    if (compactMode) {
      return orderedForwards;
    }

    return groupedForwards.flatMap((group) =>
      group.tunnels.flatMap((tunnel) => tunnel.items),
    );
  }, [compactMode, orderedForwards, groupedForwards]);

  const sortableForwardIds = useMemo(
    () => sortedForwards.map((f) => f.id).filter((id) => id > 0),
    [sortedForwards],
  );

  const selectAll = () => {
    const allIds = sortedForwards.map((f) => f.id);

    setSelectedIds(new Set(allIds));
  };

  const isAllSelected = useMemo(() => {
    return (
      sortedForwards &&
      sortedForwards.length > 0 &&
      selectedIds.size === sortedForwards.length
    );
  }, [sortedForwards, selectedIds]);

  const toggleTunnelGroupCollapsed = (userId: number, tunnelKey: string) => {
    const collapseKey = buildTunnelGroupCollapseKey(userId, tunnelKey);
    const nextCollapsedMap: ForwardGroupCollapsedMap = {
      ...sanitizedCollapsedTunnelGroups,
    };

    if (nextCollapsedMap[collapseKey] === true) {
      delete nextCollapsedMap[collapseKey];
    } else {
      nextCollapsedMap[collapseKey] = true;
    }

    groups.saveCollapsed(nextCollapsedMap);
  };

  const exitSelectMode = () => {
    setSelectMode(false);
    setSelectedIds(new Set());
  };

  const addAction = { key: "add", label: "新建规则", onPress: handleAdd };
  const filterCount = activeFilterCount - (searchParams.name.trim() ? 1 : 0);

  const getForwardFlowText = (forward: Forward): string => {
    const shared = sharedEntryTunnels.has(forward.tunnelId);

    if (forward.inFlow + forward.outFlow > 0) {
      return `↑${formatFlow(forward.inFlow)} ↓${formatFlow(forward.outFlow)}${
        shared ? "，不含共享服务器" : ""
      }`;
    }

    return shared ? "共享服务器只统计整个分享，见面板共享" : formatFlow(0);
  };

  // 渲染规则行
  const renderForwardRow = (forward: Forward, showTunnel: boolean) => {
    const statusDisplay = getStatusDisplay(forward.status);
    const flow = forward.inFlow + forward.outFlow;
    const meta = [
      `${formatInAddress(forward.inIp, forward.inPort) || "-"} → ${
        formatRemoteAddress(forward.remoteAddr) || "-"
      }`,
      showTunnel ? forward.tunnelName : "",
      flow > 0 || !sharedEntryTunnels.has(forward.tunnelId)
        ? formatFlow(flow)
        : "",
    ];

    return (
      <SortableForwardRow key={forward.id} id={forward.id}>
        {(handle) => (
          <ListRow
            badges={
              <>
                {forward.status !== 1 && (
                  <Chip
                    className="shrink-0"
                    color={forward.status === -1 ? "danger" : "default"}
                    size="sm"
                    variant="flat"
                  >
                    {statusDisplay.text}
                  </Chip>
                )}
                {hasMultipleAddresses(forward.remoteAddr) && (
                  <Chip className="shrink-0" size="sm" variant="flat">
                    {getStrategyDisplay(forward).text}
                  </Chip>
                )}
              </>
            }
            meta={meta.filter(Boolean).join(" · ")}
            right={handle}
            selectMode={selectMode}
            selected={selectedIds.has(forward.id)}
            status={getForwardRowStatus(forward.status)}
            statusTitle={statusDisplay.text}
            title={forward.name}
            onPress={() => setSheetForwardId(forward.id)}
            onSelect={() => toggleSelect(forward.id)}
          />
        )}
      </SortableForwardRow>
    );
  };

  if ((loading && !pageCached(PAGE)) || !groups.ready) {
    return <PageLoadingState message="正在加载..." />;
  }

  return (
    <ForwardPageShell embedded={embedded}>
      {!embedded && (
        <PageHeader
          description="把入口端口收到的流量经隧道转发到目标地址"
          primary={addAction}
          title="转发规则"
        />
      )}

      {selectMode ? (
        <SelectionBar
          actions={[
            {
              key: "enable",
              label: "启用",
              disabled: batchLoading,
              onPress: () => handleBatchToggleService(true),
            },
            {
              key: "disable",
              label: "停用",
              disabled: batchLoading,
              onPress: () => handleBatchToggleService(false),
            },
            {
              key: "redeploy",
              label: "重新下发",
              disabled: batchLoading,
              onPress: handleBatchRedeploy,
            },
            {
              key: "tunnel",
              label: "换隧道",
              disabled: batchLoading,
              onPress: () => setBatchChangeTunnelModalOpen(true),
            },
            {
              key: "delete",
              label: "删除",
              danger: true,
              disabled: batchLoading,
              onPress: () => setBatchDeleteModalOpen(true),
            },
          ]}
          allSelected={isAllSelected}
          count={selectedIds.size}
          onExit={exitSelectMode}
          onToggleAll={() => (isAllSelected ? deselectAll() : selectAll())}
        />
      ) : (
        <PageToolbar
          more={[
            { key: "import", label: "导入", onPress: importing.start },
            {
              key: "export",
              label: "导出",
              disabled: exporting.loading,
              onPress: exporting.start,
            },
            {
              key: "batch",
              label: "批量操作",
              disabled: sortedForwards.length === 0,
              onPress: () => setSelectMode(true),
            },
          ]}
          placeholder="搜索规则名称"
          primary={embedded ? addAction : undefined}
          search={searchParams.name}
          onSearch={(name) => setSearchParams((prev) => ({ ...prev, name }))}
        >
          <Button
            className="shrink-0"
            color={filterCount > 0 ? "primary" : "default"}
            size="sm"
            variant="flat"
            onPress={() => setIsSearchModalOpen(true)}
          >
            {filterCount > 0 ? `筛选 · ${filterCount}` : "筛选"}
          </Button>
        </PageToolbar>
      )}

      {batchProgress.active && (
        <div className="mb-3">
          <Alert
            color="primary"
            description={batchProgress.label}
            variant="flat"
          />
          <Progress
            aria-label={batchProgress.label}
            className="mt-3"
            color="primary"
            size="sm"
            value={batchProgress.percent}
          />
        </div>
      )}

      {forwards.length === 0 ? (
        <EmptyHint
          action={addAction}
          text="还没有转发规则。新建一条，把入口端口的流量转发到目标地址"
        />
      ) : sortedForwards.length === 0 ? (
        <EmptyHint
          action={{
            key: "reset",
            label: "清空条件",
            onPress: resetSearchParams,
          }}
          text="没有匹配的规则"
        />
      ) : compactMode ? (
        <DndContext
          collisionDetection={pointerWithin}
          sensors={sensors}
          onDragEnd={handleDragEnd}
        >
          <SortableContext
            items={sortableForwardIds}
            strategy={rectSortingStrategy}
          >
            <ListGroup>
              {sortedForwards.map((forward) => renderForwardRow(forward, true))}
            </ListGroup>
          </SortableContext>
        </DndContext>
      ) : (
        <div className="space-y-6">
          {groupedForwards.map((group) => {
            const isSelfGroup =
              isAdmin && tokenUserId !== null && group.userId === tokenUserId;
            const groupForwardCount = group.tunnels.reduce(
              (total, tunnel) => total + tunnel.items.length,
              0,
            );

            return (
              <section
                key={`group-${group.userId}-${group.userName}`}
                className="space-y-4"
              >
                {groupedForwards.length > 1 && (
                  <div className="flex items-center gap-2 px-1">
                    <span className="text-sm font-semibold">
                      {group.userName}
                    </span>
                    {isSelfGroup && (
                      <Chip size="sm" variant="flat">
                        我的
                      </Chip>
                    )}
                    <span className="text-xs text-default-400">
                      {groupForwardCount} 条规则
                    </span>
                  </div>
                )}
                <DndContext
                  collisionDetection={pointerWithin}
                  sensors={sensors}
                  onDragEnd={handleDragEnd}
                >
                  <SortableContext
                    items={group.tunnels.map((tunnel) =>
                      buildTunnelGroupSortableId(
                        group.userId,
                        tunnel.tunnelKey,
                      ),
                    )}
                    strategy={verticalListSortingStrategy}
                  >
                    <div className="space-y-4">
                      {group.tunnels.map((tunnel) => (
                        <SortableTunnelGroup
                          key={`group-${group.userId}-${tunnel.tunnelKey}`}
                          collapsed={
                            sanitizedCollapsedTunnelGroups[
                              buildTunnelGroupCollapseKey(
                                group.userId,
                                tunnel.tunnelKey,
                              )
                            ] === true
                          }
                          groupUserId={group.userId}
                          sensors={sensors}
                          tunnel={tunnel}
                          onDragEnd={handleDragEnd}
                          onToggleCollapsed={() =>
                            toggleTunnelGroupCollapsed(
                              group.userId,
                              tunnel.tunnelKey,
                            )
                          }
                        >
                          {tunnel.items.map((forward) =>
                            renderForwardRow(forward, false),
                          )}
                        </SortableTunnelGroup>
                      ))}
                    </div>
                  </SortableContext>
                </DndContext>
              </section>
            );
          })}
        </div>
      )}

      {(() => {
        const forward = forwards.find((f) => f.id === sheetForwardId) ?? null;
        const close = () => setSheetForwardId(null);
        const directFlow = forward
          ? (forward.inFlow || 0) + (forward.outFlow || 0)
          : 0;
        const rows: Array<[string, React.ReactNode]> = forward
          ? ([
              [
                "入口",
                forward.inIp
                  .split(",")
                  .map((ip) => ip.trim())
                  .filter(Boolean)
                  .map((ip) => formatInAddress(ip, forward.inPort))
                  .join("\n") || "-",
              ],
              [
                "目标",
                forward.remoteAddr
                  .split(",")
                  .map((addr) => addr.trim())
                  .filter(Boolean)
                  .join("\n") || "-",
              ],
              ["隧道", forward.tunnelName || UNCATEGORIZED_FORWARD_TUNNEL_NAME],
              hasMultipleAddresses(forward.remoteAddr)
                ? ["策略", getStrategyDisplay(forward).text]
                : null,
              ["流量", getForwardFlowText(forward)],
              formatDate(forward.createdTime, true)
                ? ["创建时间", formatDate(forward.createdTime, true)]
                : null,
            ].filter(Boolean) as Array<[string, React.ReactNode]>)
          : [];

        return (
          <ActionSheet
            actions={
              !forward
                ? []
                : [
                    {
                      key: "edit",
                      label: "编辑",
                      color: "primary" as const,
                      onPress: () => handleEdit(forward),
                    },
                    {
                      key: "toggle",
                      label: forward.serviceRunning ? "暂停" : "启用",
                      disabled: forward.status !== 1 && forward.status !== 0,
                      onPress: () => handleServiceToggle(forward),
                    },
                    {
                      key: "diagnose",
                      label: "诊断",
                      onPress: () => handleDiagnose(forward),
                    },
                    {
                      key: "copy-in",
                      label: "复制入口",
                      disabled: !formatInAddress(forward.inIp, forward.inPort),
                      onPress: () =>
                        showAddressModal(
                          forward.inIp,
                          forward.inPort,
                          "入口端口",
                        ),
                    },
                    {
                      key: "copy-target",
                      label: "复制目标",
                      disabled: !forward.remoteAddr,
                      onPress: () =>
                        showAddressModal(forward.remoteAddr, null, "目标地址"),
                    },
                    {
                      key: "copy-name",
                      label: "复制名称",
                      onPress: () => copyToClipboard(forward.name, "规则名"),
                    },
                    {
                      key: "reset-flow",
                      label: "流量清零",
                      disabled: directFlow <= 0,
                      onPress: () => handleResetFlow(forward),
                    },
                    {
                      key: "delete",
                      label: "删除",
                      color: "danger" as const,
                      onPress: () => handleDelete(forward),
                    },
                  ]
            }
            isOpen={Boolean(forward)}
            subtitle={forward && getStatusDisplay(forward.status).text}
            title={forward?.name ?? ""}
            onClose={close}
          >
            {forward && (
              <div className="space-y-2 text-sm">
                {rows.map(([k, v]) => (
                  <div key={k} className="flex justify-between gap-3">
                    <span className="shrink-0 text-default-500">{k}</span>
                    <span className="min-w-0 whitespace-pre-line break-all text-right tabular-nums text-xs leading-5">
                      {v}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </ActionSheet>
        );
      })()}

      {/* 新增/编辑模态框 */}
      <ForwardFormModal
        currentTunnelIpOptions={currentTunnelIpOptions}
        currentTunnelPortRange={currentTunnelPortRange}
        errors={errors}
        form={form}
        getAddressCount={getAddressCount}
        handleSubmit={handleSubmit}
        handleTunnelChange={handleTunnelChange}
        isCurrentTunnelMultiEntrance={isCurrentTunnelMultiEntrance}
        isCurrentTunnelRealm={isRealmTunnel(form.tunnelId)}
        isEdit={isEdit}
        modalOpen={modalOpen}
        setForm={setForm}
        setInIpTouched={setInIpTouched}
        setModalOpen={setModalOpen}
        strategy={effectiveStrategy(form.tunnelId, form.strategy)}
        submitLoading={submitLoading}
        tunnels={tunnels}
      />

      {/* 删除确认模态框 */}
      <DeleteForwardModal
        confirmDelete={confirmDelete}
        deleteLoading={deleteLoading}
        deleteModalOpen={deleteModalOpen}
        forwardToDelete={forwardToDelete}
        setDeleteModalOpen={setDeleteModalOpen}
      />

      {/* 规则流量清零确认模态框 */}
      <ResetFlowModal
        confirmResetFlow={confirmResetFlow}
        forwardToResetFlow={forwardToResetFlow}
        handleResetFlowModalOpenChange={handleResetFlowModalOpenChange}
        resetFlowLoading={resetFlowLoading}
        resetFlowModalOpen={resetFlowModalOpen}
      />

      {/* 地址列表弹窗 */}
      <AddressListModal
        addressList={addressList}
        addressModalOpen={addressModalOpen}
        addressModalTitle={addressModalTitle}
        copyAddress={copyAddress}
        copyAllAddresses={copyAllAddresses}
        setAddressModalOpen={setAddressModalOpen}
      />

      {/* 导出数据模态框 */}
      <ExportModal {...exporting.modal} tunnels={tunnels} />

      {/* 导入数据模态框 */}
      <ImportModal {...importing.modal} tunnels={tunnels} />

      {/* 诊断结果模态框 */}
      <DiagnosisModal
        currentDiagnosisForward={diagnosis.subject}
        diagnosisAbortRef={diagnosis.abortRef}
        diagnosisLoading={diagnosis.loading}
        diagnosisModalOpen={diagnosis.open}
        diagnosisProgress={diagnosis.progress}
        diagnosisResult={diagnosis.result}
        handleDiagnose={handleDiagnose}
        setDiagnosisLoading={diagnosis.setLoading}
        setDiagnosisModalOpen={diagnosis.setOpen}
      />

      {/* 批量删除确认模态框 */}
      <BatchDeleteModal
        batchDeleteModalOpen={batchDeleteModalOpen}
        batchLoading={batchLoading}
        handleBatchDelete={handleBatchDelete}
        selectedIds={selectedIds}
        setBatchDeleteModalOpen={setBatchDeleteModalOpen}
      />

      {/* 批量换隧道模态框 */}
      <BatchChangeTunnelModal
        batchChangeTunnelModalOpen={batchChangeTunnelModalOpen}
        batchLoading={batchLoading}
        batchTargetTunnelId={batchTargetTunnelId}
        handleBatchChangeTunnel={handleBatchChangeTunnel}
        selectedIds={selectedIds}
        setBatchChangeTunnelModalOpen={setBatchChangeTunnelModalOpen}
        setBatchTargetTunnelId={setBatchTargetTunnelId}
        tunnels={tunnels}
      />

      {/* 搜索与筛选五合一模态框 */}
      <ForwardFilterModal
        isSearchModalOpen={isSearchModalOpen}
        resetSearchParams={resetSearchParams}
        searchParams={searchParams}
        setIsSearchModalOpen={setIsSearchModalOpen}
        setSearchParams={setSearchParams}
        tunnels={tunnels}
      />

      <BatchActionResultModal
        failures={batchResultModal.failures}
        isOpen={batchResultModal.open}
        summary={batchResultModal.summary}
        title={batchResultModal.title}
        onOpenChange={(open) => {
          if (open) {
            setBatchResultModal((prev) => ({ ...prev, open: true }));

            return;
          }

          setBatchResultModal(EMPTY_BATCH_RESULT_MODAL_STATE);
        }}
      />
    </ForwardPageShell>
  );
}
