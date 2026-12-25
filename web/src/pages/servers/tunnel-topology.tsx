import type {
  TunnelQualityCandidateHopApiItem,
  TunnelQualityChainDetailsApiItem,
  TunnelQualityHopApiItem,
} from "@/api/types";

import { Activity, ArrowRight } from "lucide-react";
import React, { useMemo } from "react";

import { Card, CardBody, CardHeader } from "@/shadcn-bridge/heroui/card";
import { Chip } from "@/shadcn-bridge/heroui/chip";

const parseTunnelQualityChainDetails = (
  raw?: string,
): TunnelQualityChainDetailsApiItem => {
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);

    // Backward-compatible with historical rows that stored the primary path
    // directly as a JSON array.
    if (Array.isArray(parsed)) {
      return { primaryPath: parsed as TunnelQualityHopApiItem[] };
    }
    if (parsed && typeof parsed === "object") {
      return parsed as TunnelQualityChainDetailsApiItem;
    }
  } catch {
    return {};
  }

  return {};
};

type TunnelTopologyHop = TunnelQualityHopApiItem & {
  errorMessage?: string;
};

interface TunnelTopologyPath {
  key: string;
  hops: TunnelTopologyHop[];
  alternativeNodeIndex?: number;
}

const tunnelTopologyHopKey = (fromNodeId: number, toNodeId: number) =>
  `${fromNodeId}:${toNodeId}`;

const buildTunnelTopologyPaths = (
  details: TunnelQualityChainDetailsApiItem,
): TunnelTopologyPath[] => {
  const primaryHops = details.primaryPath ?? [];
  const candidates = details.candidateHops ?? [];

  if (primaryHops.length === 0) {
    const publicCandidates = candidates.filter(
      (candidate) => candidate.toRole === "target",
    );
    const selected = publicCandidates.find((candidate) => candidate.selected);
    const paths: TunnelTopologyPath[] = [];

    if (selected) {
      paths.push({ key: "primary-public", hops: [selected] });
    }
    for (const candidate of publicCandidates) {
      if (candidate.selected) continue;
      paths.push({
        key: `alternative-public-${candidate.fromNodeId}`,
        hops: [candidate],
        alternativeNodeIndex: 0,
      });
    }

    return paths;
  }

  const primaryNodeIds = [
    primaryHops[0].fromNodeId,
    ...primaryHops.map((hop) => hop.toNodeId),
  ];
  const internalCandidates = candidates.filter(
    (candidate) => candidate.toRole !== "target",
  );
  const candidateHopMap = new Map<string, TunnelQualityCandidateHopApiItem>();
  const alternativeNodes = new Map<
    string,
    { column: number; nodeId: number }
  >();

  for (const candidate of internalCandidates) {
    candidateHopMap.set(
      tunnelTopologyHopKey(candidate.fromNodeId, candidate.toNodeId),
      candidate,
    );

    const sourceColumn = candidate.hopIndex;
    const targetColumn = candidate.hopIndex + 1;

    if (
      sourceColumn >= 0 &&
      sourceColumn < primaryNodeIds.length &&
      candidate.fromNodeId !== primaryNodeIds[sourceColumn]
    ) {
      alternativeNodes.set(`${sourceColumn}:${candidate.fromNodeId}`, {
        column: sourceColumn,
        nodeId: candidate.fromNodeId,
      });
    }
    if (
      targetColumn >= 0 &&
      targetColumn < primaryNodeIds.length &&
      candidate.toNodeId !== primaryNodeIds[targetColumn]
    ) {
      alternativeNodes.set(`${targetColumn}:${candidate.toNodeId}`, {
        column: targetColumn,
        nodeId: candidate.toNodeId,
      });
    }
  }

  const paths: TunnelTopologyPath[] = [{ key: "primary", hops: primaryHops }];

  for (const alternative of alternativeNodes.values()) {
    const nodeIds = [...primaryNodeIds];

    nodeIds[alternative.column] = alternative.nodeId;
    const hops: TunnelTopologyHop[] = [];

    for (let index = 0; index < nodeIds.length - 1; index += 1) {
      const fromNodeId = nodeIds[index];
      const toNodeId = nodeIds[index + 1];
      const usesPrimaryEdge =
        fromNodeId === primaryNodeIds[index] &&
        toNodeId === primaryNodeIds[index + 1];
      const hop = usesPrimaryEdge
        ? primaryHops[index]
        : candidateHopMap.get(tunnelTopologyHopKey(fromNodeId, toNodeId));

      if (!hop) break;
      hops.push(hop);
    }

    if (hops.length === primaryHops.length) {
      paths.push({
        key: `alternative-${alternative.column}-${alternative.nodeId}`,
        hops,
        alternativeNodeIndex: alternative.column,
      });
    }
  }

  return paths;
};

function TunnelTopologyPathRow({ path }: { path: TunnelTopologyPath }) {
  return (
    <div className="flex min-w-max items-center py-2">
      {path.hops.map((hop, index) => {
        const hasError =
          Boolean(hop.errorMessage) || hop.latency < 0 || hop.loss > 0;
        const colorClass =
          hop.latency < 0 || hop.errorMessage
            ? "text-danger"
            : hop.loss > 0
              ? "text-warning"
              : "text-success";
        const borderColor = hasError ? "border-danger" : "";

        return (
          <React.Fragment
            key={`${path.key}-${hop.fromNodeId}-${hop.toNodeId}-${index}`}
          >
            {index === 0 ? (
              <TopologyNodeChip
                isAlternative={path.alternativeNodeIndex === 0}
                name={hop.fromNodeName}
              />
            ) : null}
            <div
              className="relative mx-1 flex min-w-[70px] shrink-0 flex-col items-center justify-center"
              title={hop.errorMessage}
            >
              <span
                className={`mb-1 text-[10px] font-mono leading-none ${colorClass}`}
              >
                {hop.latency >= 0 && !hop.errorMessage
                  ? `${hop.latency.toFixed(0)}ms`
                  : "超时"}
              </span>
              <div
                className={`relative flex h-[2px] w-full items-center justify-end bg-default-200 ${hop.latency < 0 || hop.errorMessage ? "!bg-danger" : ""}`}
              >
                <ArrowRight
                  className={`absolute -right-2 z-10 h-3.5 w-3.5 rounded-full bg-background p-[1px] ${colorClass}`}
                />
              </div>
              <span
                className={`mt-1.5 text-[10px] font-mono leading-none ${hop.errorMessage || hop.loss > 0 ? "text-warning" : "text-default-400"}`}
              >
                {hop.errorMessage ? "探测失败" : `${hop.loss.toFixed(0)}% 丢包`}
              </span>
            </div>
            <TopologyNodeChip
              borderColor={borderColor}
              isAlternative={path.alternativeNodeIndex === index + 1}
              name={hop.toNodeName}
            />
          </React.Fragment>
        );
      })}
    </div>
  );
}

function TopologyNodeChip({
  name,
  isAlternative = false,
  borderColor = "",
}: {
  name: string;
  isAlternative?: boolean;
  borderColor?: string;
}) {
  return (
    <Chip
      className={`shrink-0 font-mono ${borderColor}`}
      size="sm"
      variant="flat"
    >
      <span className="flex items-center gap-1.5">
        <span>{name}</span>
        {isAlternative ? (
          <span className="rounded-full bg-warning/20 px-1.5 py-0.5 text-[9px] font-semibold leading-none text-warning">
            备选
          </span>
        ) : null}
      </span>
    </Chip>
  );
}

export const ForwardingChainTopology = React.memo(
  function ForwardingChainTopology({ hopsStr }: { hopsStr?: string }) {
    const details = useMemo(
      () => parseTunnelQualityChainDetails(hopsStr),
      [hopsStr],
    );
    const topologyPaths = useMemo(
      () => buildTunnelTopologyPaths(details),
      [details],
    );

    if (topologyPaths.length === 0) return null;

    return (
      <Card className="mt-4">
        <CardHeader className="py-3 px-4 flex flex-row items-center justify-between pb-1">
          <h3 className="text-sm font-semibold flex items-center gap-1.5 text-default-700">
            <Activity className="w-4 h-4 text-primary" />
            全链路拓扑状态 (实时)
          </h3>
        </CardHeader>
        <CardBody className="py-2 px-4 pb-4">
          <div className="max-h-80 space-y-1 overflow-auto pb-1">
            {topologyPaths.map((path, index) => (
              <div
                key={path.key}
                className={
                  index === 0
                    ? "overflow-x-auto"
                    : "overflow-x-auto border-t border-dashed border-divider/60"
                }
              >
                <TunnelTopologyPathRow path={path} />
              </div>
            ))}
          </div>
        </CardBody>
      </Card>
    );
  },
);
