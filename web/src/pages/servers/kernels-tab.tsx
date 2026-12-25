import type {
  KernelApiItem,
  KernelCapabilitiesApiData,
  NodeApiItem,
} from "@/api/types";

import { useCallback, useEffect, useState, useRef } from "react";

import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { getKernelCapabilities, getKernelList, getNodeList } from "@/api";
import { EmptyHint } from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import { type InstallRequest, KernelPanel } from "@/pages/nodes/kernel-panel";

const PAGE = "kernels";

/** The kernels installed on each node, under 节点 → 内核. */
export function KernelsTab({
  focusKernel,
  installRequest,
  onInstallRequestHandled,
}: {
  focusKernel?: number;
  installRequest: InstallRequest | null;
  onInstallRequestHandled: () => void;
}) {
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

  const loadPending = useRef(0);

  const load = useCallback(async (options?: { silent?: boolean }) => {
    const silent = options?.silent ?? false;

    if (silent && loadPending.current > 0) return;
    loadPending.current += 1;
    try {
      const [capsRes, nodeRes, kernelRes] = await Promise.all([
        getKernelCapabilities(),
        getNodeList(),
        getKernelList(),
      ]);
      const failure = [kernelRes, nodeRes, capsRes].find((r) => r.code !== 0);

      if (capsRes.code === 0) setCaps(capsRes.data);
      if (nodeRes.code === 0) setNodes(nodeRes.data || []);
      if (kernelRes.code === 0) setKernels(kernelRes.data || []);
      setLoadError(failure ? failure.msg || "加载内核失败" : "");
      if (!failure) markPageCached(PAGE);
    } finally {
      loadPending.current -= 1;
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);
  useVisiblePolling(
    useCallback(() => load({ silent: true }), [load]),
    30_000,
  );

  if (loading) return <PageLoadingState message="正在加载..." />;
  if (kernels.length === 0 && loadError)
    return (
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
    );

  return (
    <KernelPanel
      caps={caps}
      focusKernel={focusKernel}
      installRequest={installRequest}
      kernels={kernels}
      nodes={nodes}
      onChanged={load}
      onInstallRequestHandled={onInstallRequestHandled}
    />
  );
}
