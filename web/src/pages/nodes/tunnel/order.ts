import { Node, Tunnel } from "@/pages/nodes/tunnel/types";

export function sortTunnels(
  tunnels: Tunnel[],
  searchKeyword: string,
  nodes: Node[],
  tunnelOrder: number[],
): Tunnel[] {
  if (!tunnels || tunnels.length === 0) return [];

  let filteredTunnels = tunnels;

  if (searchKeyword.trim()) {
    const lowerKeyword = searchKeyword.toLowerCase();

    const addresses = (nodeId: number) => {
      const node = nodes.find((n) => n.id === nodeId);

      return [
        node?.serverIp,
        node?.serverIpV4,
        node?.serverIpV6,
        node?.extraIPs,
      ];
    };

    filteredTunnels = filteredTunnels.filter((t) =>
      [
        t.name,
        t.inIp,
        ...t.inNodeId.flatMap((entry) => addresses(entry.nodeId)),
      ].some((text) => text?.toLowerCase().includes(lowerKeyword)),
    );
  }

  const sortedByDb = [...filteredTunnels].sort((a, b) => {
    const aInx = a.inx ?? 0;
    const bInx = b.inx ?? 0;

    return aInx - bInx;
  });

  // 如果数据库中没有排序信息，则使用本地存储的顺序
  if (
    tunnelOrder &&
    tunnelOrder.length > 0 &&
    sortedByDb.every((t) => t.inx === undefined || t.inx === 0)
  ) {
    const tunnelMap = new Map(filteredTunnels.map((t) => [t.id, t] as const));
    const localSorted: Tunnel[] = [];

    tunnelOrder.forEach((id) => {
      const tunnel = tunnelMap.get(id);

      if (tunnel) localSorted.push(tunnel);
    });

    filteredTunnels.forEach((tunnel) => {
      if (!tunnelOrder.includes(tunnel.id)) {
        localSorted.push(tunnel);
      }
    });

    return localSorted;
  }

  return sortedByDb;
}
