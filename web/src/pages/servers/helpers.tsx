import type { NodeApiItem } from "@/api/types";

import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";

import {
  getNodeRenewalSnapshot,
  type NodeRenewalCycle,
} from "@/pages/servers/renewal";
import { buildNodeSystemInfo } from "@/pages/servers/system-info";
import { Node, NodeExpiryState } from "@/pages/servers/types";
import { latestProbe } from "@/utils/latest-probe";
import { loadStoredOrder } from "@/utils/order-storage";

/** Expiry, realtime-merge and sortable-row helpers for the node page (no React state). */
export const EXPIRING_SOON_DAYS = 7;

export const getNodeReminderEnabled = (node: Node): boolean => {
  return !!node.expiryTime && node.expiryTime > 0 && !!node.renewalCycle;
};

export const getNodeExpiryMeta = (
  timestamp?: number,
  cycle?: NodeRenewalCycle,
) => {
  const renewal = getNodeRenewalSnapshot(timestamp, cycle, EXPIRING_SOON_DAYS);

  if (renewal.state === "unset") {
    return {
      state: "permanent" as NodeExpiryState,
      label: "未设置续费周期",
      tone: "default" as const,
      isHighlighted: false,
      sortWeight: 3,
      nextDueTime: undefined,
    };
  }

  if (renewal.state === "expired") {
    return {
      state: "expired" as NodeExpiryState,
      label: "已过期",
      tone: "danger" as const,
      isHighlighted: true,
      sortWeight: 0,
      nextDueTime: renewal.nextDueTime,
    };
  }

  if (renewal.state === "dueSoon") {
    return {
      state: "expiringSoon" as NodeExpiryState,
      label: renewal.label,
      tone: "warning" as const,
      isHighlighted: true,
      sortWeight: 1,
      nextDueTime: renewal.nextDueTime,
    };
  }

  return {
    state: "healthy" as NodeExpiryState,
    label: renewal.label,
    tone: "success" as const,
    isHighlighted: false,
    sortWeight: 2,
    nextDueTime: renewal.nextDueTime,
  };
};

/** The panel's servers as the list keeps them. */
export const toServerRows = (servers: NodeApiItem[]): Node[] =>
  servers.map((server) => ({
    ...(server as unknown as Node),
    inx: server.inx ?? 0,
    connectionStatus:
      !server.syncError && server.status === 1 ? "online" : "offline",
    syncError: server.syncError || undefined,
    systemInfo: buildNodeSystemInfo(server.live, null),
    copyLoading: false,
  }));

/** The order kept by the panel, else the one this browser remembers. */
export const serverOrder = (servers: Node[]): number[] =>
  servers.some((server) => server.inx)
    ? [...servers]
        .sort((a, b) => (a.inx ?? 0) - (b.inx ?? 0))
        .map((server) => server.id)
    : loadStoredOrder(
        "node-order",
        servers.map((server) => server.id),
      );

export const mergeNodeRealtimeState = (
  incomingNode: Node,
  existingNode?: Node,
): Node => {
  return {
    ...incomingNode,
    latency: latestProbe(incomingNode.latency, existingNode?.latency),
    systemInfo: incomingNode.systemInfo ?? existingNode?.systemInfo ?? null,
    copyLoading: existingNode?.copyLoading ?? incomingNode.copyLoading ?? false,
    upgradeLoading:
      existingNode?.upgradeLoading ?? incomingNode.upgradeLoading ?? false,
    rollbackLoading:
      existingNode?.rollbackLoading ?? incomingNode.rollbackLoading ?? false,
  };
};

export const SortableItem = ({
  id,
  children,
}: {
  id: number;
  children: (listeners: any, attributes?: any) => any;
}) => {
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id });

  const style: React.CSSProperties = {
    transform: transform
      ? CSS.Transform.toString({
          ...transform,
          x: Math.round(transform.x),
          y: Math.round(transform.y),
        })
      : undefined,
    transition: isDragging ? undefined : transition || undefined,
    opacity: isDragging ? 0.5 : 1,
    willChange: isDragging ? "transform" : undefined,
  };

  return (
    <div ref={setNodeRef} className="overflow-visible h-full" style={style}>
      {children(listeners, attributes)}
    </div>
  );
};
