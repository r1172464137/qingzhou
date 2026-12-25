import { Forward } from "@/pages/nodes/forward/types";
import { loadStoredOrder } from "@/utils/order-storage";

export interface ForwardOrderItem {
  id: number;
  userId?: number;
  inx?: number;
}

export const FORWARD_ORDER_KEY = "forward-order";

export const getUserScopedForwards = <T extends ForwardOrderItem>(
  forwards: T[],
  currentUserId: number | null,
): T[] => {
  if (currentUserId === null) {
    return forwards;
  }

  return forwards.filter((item) => item.userId === currentUserId);
};

export const buildForwardOrder = <T extends ForwardOrderItem>(
  forwards: T[],
  currentUserId: number | null,
): { order: number[]; fromDatabase: boolean } => {
  const userForwards = getUserScopedForwards(forwards, currentUserId);

  const hasDbOrdering = userForwards.some(
    (item) => item.inx !== undefined && item.inx !== 0,
  );

  if (hasDbOrdering) {
    const dbOrder = [...userForwards]
      .sort((a, b) => (a.inx ?? 0) - (b.inx ?? 0))
      .map((item) => item.id);

    return { order: dbOrder, fromDatabase: true };
  }

  return {
    order: loadStoredOrder(
      FORWARD_ORDER_KEY,
      userForwards.map((item) => item.id),
    ),
    fromDatabase: false,
  };
};

export function orderForwards(
  forwards: Forward[],
  searchParams: {
    name: string;
    userId: string;
    tunnelId: string;
    inPort: string;
    remoteAddr: string;
  },
  forwardOrder: number[],
): Forward[] {
  // 确保 forwards 数组存在且有效
  if (!forwards || forwards.length === 0) {
    return [];
  }

  let filteredForwards = forwards;

  if (searchParams.userId !== "all") {
    const targetUserId = parseInt(searchParams.userId);

    filteredForwards = filteredForwards.filter(
      (f) => f.userId === targetUserId || (targetUserId === 0 && !f.userId),
    );
  }
  if (searchParams.tunnelId !== "all") {
    const targetTunnelId = parseInt(searchParams.tunnelId);

    filteredForwards = filteredForwards.filter(
      (f) => f.tunnelId === targetTunnelId,
    );
  }
  if (searchParams.name.trim()) {
    const lowerName = searchParams.name.toLowerCase();

    filteredForwards = filteredForwards.filter(
      (f) => f.name && f.name.toLowerCase().includes(lowerName),
    );
  }
  if (searchParams.inPort.trim()) {
    const targetPort = parseInt(searchParams.inPort.trim());

    if (!isNaN(targetPort)) {
      filteredForwards = filteredForwards.filter(
        (f) => f.inPort === targetPort,
      );
    }
  }
  if (searchParams.remoteAddr.trim()) {
    const lowerAddr = searchParams.remoteAddr.toLowerCase();

    filteredForwards = filteredForwards.filter(
      (f) => f.remoteAddr && f.remoteAddr.toLowerCase().includes(lowerAddr),
    );
  }

  // 确保过滤后的规则列表有效
  if (!filteredForwards || filteredForwards.length === 0) {
    return [];
  }

  // 优先使用数据库中的 inx 字段进行排序
  const sortedByDb = [...filteredForwards].sort((a, b) => {
    const aInx = a.inx ?? 0;
    const bInx = b.inx ?? 0;

    if (aInx !== bInx) {
      return aInx - bInx;
    }

    return (a.id ?? 0) - (b.id ?? 0);
  });

  // 如果数据库中没有排序信息，则使用本地存储的顺序
  if (
    forwardOrder &&
    forwardOrder.length > 0 &&
    sortedByDb.every((f) => f.inx === undefined || f.inx === 0)
  ) {
    const forwardMap = new Map(filteredForwards.map((f) => [f.id, f]));
    const localSortedForwards: Forward[] = [];

    forwardOrder.forEach((id) => {
      const forward = forwardMap.get(id);

      if (forward) {
        localSortedForwards.push(forward);
      }
    });

    // 添加不在排序列表中的规则（新添加的）
    filteredForwards.forEach((forward) => {
      if (!forwardOrder.includes(forward.id)) {
        localSortedForwards.push(forward);
      }
    });

    return localSortedForwards;
  }

  return sortedByDb;
}
