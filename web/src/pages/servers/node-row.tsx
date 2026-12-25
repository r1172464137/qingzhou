import type { SheetAction } from "@/components/action-sheet";

import { Fragment, memo, type ReactNode } from "react";
import { GripVertical, MoreHorizontal } from "lucide-react";

import { Button } from "@/shadcn-bridge/heroui/button";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import {
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
} from "@/shadcn-bridge/heroui/dropdown";
import { LatencyCell, probePoints } from "@/components/latency-cell";
import { ListRow } from "@/components/page-kit";
import { getConnectionStatusMeta } from "@/pages/servers/display";
import { Node } from "@/pages/servers/types";
import { getNodeExpiryMeta, SortableItem } from "@/pages/servers/helpers";
import { NODE_COLUMN, NodeLiveStats } from "@/pages/servers/node-live-stats";
import { formatUptime } from "@/pages/servers/format";

export interface NodeRowActions {
  toggleSelect: (id: number) => void;
  probeNode: (id: number) => Promise<void>;
  setTargetNodes: (nodes: Node[]) => void;
  setSheetNodeId: (id: number) => void;
  setRouteNode: (node: Node) => void;
  setTrendNode: (node: Node) => void;
  /** Everything that can be done with a server, as in its dialog. */
  listActions: (node: Node) => SheetAction[];
}
interface NodeRowProps {
  node: Node;
  progress?: { stage: string; percent: number; message: string };
  month?: [number, number];
  selected: boolean;
  probing: boolean;
  selectMode: boolean;
  isDisplayFiltered: boolean;
  wide: boolean;
  actions: NodeRowActions;
}

/** Names of the columns above the rows (wide screens only). */
export function NodeListHeader() {
  return (
    <div className="flex items-center gap-3 bg-default-50 px-4 py-2.5 text-xs font-semibold text-default-400">
      <span className="w-1.5 shrink-0" />
      <span className="min-w-0 flex-1">服务器</span>
      <div className="flex shrink-0 items-center gap-3">
        <span className={NODE_COLUMN.usage}>资源占用</span>
        <span className={NODE_COLUMN.speed}>实时网速</span>
        <span className={NODE_COLUMN.month}>本月流量</span>
        <span className={NODE_COLUMN.latency}>延迟</span>
        <span className={`${NODE_COLUMN.actions} pr-16`}>操作</span>
      </div>
    </div>
  );
}

/** Rendered when the menu opens, so the actions are the current ones. */
function MenuItems({
  node,
  except,
  listActions,
}: {
  node: Node;
  except: string[];
  listActions: NodeRowActions["listActions"];
}) {
  return (
    <>
      {listActions(node)
        .filter((a) => !except.includes(a.key))
        .map((a) => (
          <DropdownItem
            key={a.key}
            closeOnSelect
            color={a.color === "danger" ? "danger" : "default"}
            isDisabled={a.disabled}
            onPress={() => setTimeout(a.onPress, 0)}
          >
            {a.label}
          </DropdownItem>
        ))}
    </>
  );
}

export const NodeRow = memo(function NodeRow(props: NodeRowProps) {
  return (
    <SortableItem id={props.node.id}>
      {(listeners) => <NodeRowContent {...props} listeners={listeners} />}
    </SortableItem>
  );
});

const NodeRowContent = memo(function NodeRowContent({
  node,
  progress,
  month,
  selected,
  probing,
  selectMode,
  isDisplayFiltered,
  wide,
  actions,
  listeners,
}: NodeRowProps & { listeners: any }) {
  const {
    toggleSelect,
    probeNode,
    setTargetNodes,
    setSheetNodeId,
    setRouteNode,
    setTrendNode,
    listActions,
  } = actions;
  const renderLatency = (node: Node) =>
    node.isRemote !== 1 && node.connectionStatus === "online" ? (
      node.latencyTargets?.points.length === 0 ? (
        <button
          className="rounded-full bg-default-100 px-2 py-0.5 text-xs text-default-500 hover:text-default-700"
          title="这台服务器没选测试点，点此设置"
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            setTargetNodes([node]);
          }}
        >
          不测延迟
        </button>
      ) : probePoints(node.latency).length === 0 ? null : (
        // Nothing until the first round (every 3 minutes) has a result;
        // re-probing is in the result's menu.
        <LatencyCell
          probe={node.latency}
          probing={probing}
          onEditTargets={() => setTargetNodes([node])}
          onProbe={() => probeNode(node.id)}
          onShowRoute={() => setRouteNode(node)}
          onShowTrend={() => setTrendNode(node)}
        />
      )
    ) : null;

  const isRemoteNode = node.isRemote === 1;
  const online = node.connectionStatus === "online";
  const nftables = node.forwardMode === "nftables";
  const expiryMeta = getNodeExpiryMeta(node.expiryTime, node.renewalCycle);
  const showExpiry = Boolean(
    node.expiryTime &&
      node.expiryTime > 0 &&
      node.renewalCycle &&
      !node.expiryReminderDismissed &&
      expiryMeta.isHighlighted,
  );

  const upgrading = progress && progress.percent < 100;
  const address =
    node.serverIpV4?.trim() || node.serverIpV6?.trim() || node.serverIp.trim();
  const meta = isRemoteNode
    ? [address, node.syncError]
    : [
        address,
        upgrading
          ? `升级中 ${progress.percent}%`
          : nftables
            ? "nftables 模式"
            : node.version || "未连接过",
        online && node.systemInfo
          ? `已运行 ${formatUptime(node.systemInfo.uptime)}`
          : "",
        nftables && !online ? node.nftError : "",
      ];

  // The machine right after the agent version, before the uptime, so a
  // narrow row truncates the uptime first.
  const host = isRemoteNode ? null : hostSummary(node);
  const metaParts: ReactNode[] = meta.filter(Boolean);

  if (host) {
    metaParts.splice(
      Math.min(2, metaParts.length),
      0,
      <span key="host" title={host.full}>
        {host.short}
      </span>,
    );
  }

  // A server that never connected needs its install command first.
  const shown = ["monitor", "install", "edit"].filter(
    (key) =>
      key !== (node.version || online ? "install" : "monitor") &&
      listActions(node).some((a) => a.key === key),
  );
  const buttons = shown.map((key) => (
    <Button
      key={key}
      className="px-2"
      color={key === "edit" ? "primary" : "default"}
      size="sm"
      variant={key === "edit" ? "flat" : "light"}
      onPress={() =>
        listActions(node)
          .find((a) => a.key === key)
          ?.onPress()
      }
    >
      {{ monitor: "监控", install: "安装命令", edit: "编辑" }[key]}
    </Button>
  ));
  const handle = (
    <span
      className={`cursor-grab touch-none p-1 text-default-300 transition-opacity hover:text-default-500 active:cursor-grabbing sm:opacity-0 sm:group-hover:opacity-100 ${isDisplayFiltered ? "hidden xl:invisible xl:block" : ""}`}
      title="拖动排序"
      {...listeners}
    >
      <GripVertical className="h-4 w-4" />
    </span>
  );
  const rowButtons = (
    <>
      <div className="hidden items-center gap-0.5 md:flex">
        {buttons}
        <Dropdown placement="bottom-end">
          <DropdownTrigger>
            <Button className="px-2" size="sm" variant="light">
              更多
            </Button>
          </DropdownTrigger>
          <DropdownMenu aria-label={`${node.name} 的操作`}>
            <MenuItems except={shown} listActions={listActions} node={node} />
          </DropdownMenu>
        </Dropdown>
      </div>
      <Button
        isIconOnly
        aria-label={`${node.name} 的操作`}
        className="h-8 w-8 md:hidden"
        size="sm"
        variant="light"
        onPress={() => setSheetNodeId(node.id)}
      >
        <MoreHorizontal size={16} />
      </Button>
      {handle}
    </>
  );
  const latency = renderLatency(node);

  return (
    <ListRow
      hasActions
      badges={
        <>
          {isRemoteNode && (
            <Chip className="shrink-0" size="sm" variant="flat">
              远程
            </Chip>
          )}
          {!isRemoteNode && !online && !upgrading && (
            <Chip className="shrink-0" color="danger" size="sm" variant="flat">
              离线
            </Chip>
          )}
          {showExpiry && (
            <Chip
              className="shrink-0"
              color={expiryMeta.tone}
              size="sm"
              variant="flat"
            >
              {expiryMeta.label}
            </Chip>
          )}
        </>
      }
      footer={
        !isRemoteNode && !wide && (online || month) ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-default-400">
            <NodeLiveStats
              info={online ? (node.systemInfo ?? null) : null}
              month={month}
              variant="footer"
            />
            {latency && (
              <span className="inline-flex items-center gap-1">
                <span className="sm:hidden">延迟</span>
                {latency}
              </span>
            )}
          </div>
        ) : undefined
      }
      meta={metaParts.map((part, i) => (
        <Fragment key={i}>
          {i > 0 && " · "}
          {part}
        </Fragment>
      ))}
      right={
        wide && !isRemoteNode ? (
          <div className="flex items-center gap-3 text-xs tabular-nums text-default-400">
            <NodeLiveStats
              info={online ? (node.systemInfo ?? null) : null}
              month={month}
              variant="row"
            />
            <div className={NODE_COLUMN.latency}>{latency}</div>
            <div className={NODE_COLUMN.actions}>{rowButtons}</div>
          </div>
        ) : (
          rowButtons
        )
      }
      selectMode={selectMode}
      selected={selected}
      status={upgrading ? "warn" : online ? "ok" : "bad"}
      statusTitle={getConnectionStatusMeta(node.connectionStatus).text}
      title={node.name}
      onPress={() => setSheetNodeId(node.id)}
      onSelect={() => toggleSelect(node.id)}
    />
  );
});

/** "Debian 12 · kvm" for the row, every fact for its tooltip. */
function hostSummary(node: Node): { short: string; full: string } | null {
  const os = node.hostOs?.trim() ?? "";
  const virt = node.hostVirtualization?.trim() ?? "";

  if (!os && !virt) return null;
  const shortOs = os
    .replace(/\s*\(.*\)\s*$/, "")
    .replace(/\s*GNU\/Linux/, "")
    .replace(/\s+LTS$/, "");
  const short = [shortOs, virt && virt !== "none" ? virt : ""]
    .filter(Boolean)
    .join(" · ");
  const full = [
    os && `系统：${os}`,
    node.hostKernel && `内核：${node.hostKernel}`,
    node.hostArch && `架构：${node.hostArch}`,
    node.hostCpuName && `CPU：${node.hostCpuName}`,
    virt && `虚拟化：${virt === "none" ? "无（物理机）" : virt}`,
  ]
    .filter(Boolean)
    .join("\n");

  return { short: short || os, full };
}
