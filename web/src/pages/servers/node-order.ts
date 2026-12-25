import { Node } from "@/pages/servers/types";

export function sortNodes(nodeList: Node[], nodeOrder: number[]): Node[] {
  if (!nodeList || nodeList.length === 0) return [];

  const sortedByDb = [...nodeList].sort((a, b) => {
    const aInx = a.inx ?? 0;
    const bInx = b.inx ?? 0;

    return aInx - bInx;
  });

  // 如果数据库中没有排序信息，则使用本地存储的顺序
  if (
    nodeOrder &&
    nodeOrder.length > 0 &&
    sortedByDb.every((n) => n.inx === undefined || n.inx === 0)
  ) {
    const nodeMap = new Map(nodeList.map((n) => [n.id, n] as const));
    const localSorted: Node[] = [];

    nodeOrder.forEach((id) => {
      const node = nodeMap.get(id);

      if (node) localSorted.push(node);
    });

    nodeList.forEach((node) => {
      if (!nodeOrder.includes(node.id)) {
        localSorted.push(node);
      }
    });

    return localSorted;
  }

  return sortedByDb;
}
