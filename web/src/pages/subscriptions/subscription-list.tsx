import type { SubscriptionItem } from "@/api";
import type { InboundApiItem } from "@/api/types";

import { Copy, QrCode } from "lucide-react";

import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Dropdown,
  DropdownTrigger,
  DropdownItem,
  DropdownMenu,
} from "@/shadcn-bridge/heroui/dropdown";
import { formatTraffic } from "@/utils/traffic";
import { copyText } from "@/pages/nodes/share";
import { panelOrigin } from "@/api/network";

export function subState(s: SubscriptionItem) {
  if (!s.enabled) return "已停用";
  if (s.expireTime && s.expireTime <= Date.now()) return "已过期";

  return s.overQuota ? "已用完" : "有效";
}

export function ownerText(s: SubscriptionItem) {
  return s.userId ? (s.userName ?? `账号 #${s.userId}`) : "未分配";
}

export function subscriptionLabel(s: SubscriptionItem) {
  return `${s.name} #${s.id} · ${ownerText(s)} · ${subState(s)}`;
}

export function SharedNotice({
  items,
  inbounds,
}: {
  items: SubscriptionItem[];
  inbounds: InboundApiItem[];
}) {
  const ids = Array.from(new Set(items.flatMap((s) => s.sharedIds)));

  if (!ids.length) return null;

  return (
    <p className="break-words rounded-lg bg-warning/10 px-3 py-2 text-sm text-warning-700 dark:text-warning-400">
      以下入口共用凭据或来自外部，已导入的配置仍可能连接。
      {ids
        .map(
          (id) => `${inbounds.find((i) => i.id === id)?.name ?? "入口"} #${id}`,
        )
        .join("、")}
    </p>
  );
}

export type SubAction =
  | "edit"
  | "detail"
  | "qr"
  | "assign"
  | "unbind"
  | "toggle"
  | "copy"
  | "traffic"
  | "reset"
  | "delete"
  | "settings";

export function SubscriptionList({
  items,
  personal,
  onAction,
}: {
  items: SubscriptionItem[];
  personal: boolean;
  onAction: (act: SubAction, s: SubscriptionItem) => void;
}) {
  const row =
    "xl:grid xl:grid-cols-[minmax(9rem,1.3fr)_4rem_minmax(5rem,.7fr)_minmax(5rem,.7fr)_minmax(6rem,.85fr)_minmax(6rem,.8fr)_8.75rem] xl:items-center xl:gap-3";

  return (
    <div className="qz-card divide-y divide-divider overflow-hidden">
      <div
        className={
          row +
          " hidden bg-default-50 px-4 py-2.5 text-xs font-semibold text-default-400"
        }
      >
        <span>订阅{personal ? "" : " / 归属"}</span>
        <span>状态</span>
        <span>上传</span>
        <span>下载</span>
        <span>已用 / 上限</span>
        <span>到期 / 重置</span>
        <span className="text-right">操作</span>
      </div>
      {items.map((s) => {
        const go = (act: SubAction) => onAction(act, s);
        const status = subState(s);
        const value = (bytes: number) => formatTraffic(bytes);
        const usedBytes = s.uploadBytes + s.downloadBytes;
        const pct = s.trafficLimit
          ? Math.min(100, Math.round((usedBytes / s.trafficLimit) * 100))
          : 0;
        const limit = s.trafficLimit ? value(s.trafficLimit) : "不限";

        return (
          <div
            key={s.id}
            className={
              row +
              " grid grid-cols-[minmax(0,1fr)_auto] gap-3 px-4 py-3.5 text-sm transition-colors hover:bg-default-50/90"
            }
          >
            <div className="min-w-0">
              <button
                className="max-w-full break-all text-left font-semibold text-foreground transition-colors hover:text-primary"
                type="button"
                onClick={() => go("detail")}
              >
                {s.name}{" "}
                <span className="font-mono text-xs font-normal text-default-400">
                  #{s.id}
                </span>
              </button>
              <div className="mt-0.5 break-all text-xs text-default-400">
                {!personal && ownerText(s) + " · "}
                {s.nodeCount} 个节点
              </div>
            </div>
            <span
              className={`self-center justify-self-end rounded-md border px-2 py-0.5 text-xs font-medium xl:justify-self-start ${
                s.active
                  ? "border-success/25 bg-success/10 text-success-700 dark:text-success-400"
                  : s.enabled
                    ? "border-danger/25 bg-danger/10 text-danger"
                    : "border-divider bg-default-100 text-default-500"
              }`}
            >
              {status}
            </span>
            <div className="col-span-2 grid grid-cols-3 gap-2 font-mono text-xs tabular-nums xl:contents">
              <div>
                <div className="font-sans text-[11px] text-default-400 xl:hidden">
                  上传
                </div>
                <span className="text-default-600">{value(s.uploadBytes)}</span>
              </div>
              <div>
                <div className="font-sans text-[11px] text-default-400 xl:hidden">
                  下载
                </div>
                <span className="text-default-600">
                  {value(s.downloadBytes)}
                </span>
              </div>
              <div>
                <div className="font-sans text-[11px] text-default-400 xl:hidden">
                  已用 / 上限
                </div>
                <span
                  className={`font-semibold ${s.overQuota ? "text-danger" : "text-foreground"}`}
                >
                  {value(usedBytes)}
                </span>
                <span className="block text-[11px] text-default-400">
                  / {limit}
                </span>
                {s.trafficLimit > 0 && (
                  <div className="mt-1 h-1 w-full max-w-24 overflow-hidden rounded-full bg-default-100">
                    <div
                      className={`h-full rounded-full ${
                        pct >= 100
                          ? "bg-danger"
                          : pct >= 85
                            ? "bg-warning"
                            : "bg-primary"
                      }`}
                      style={{ width: `${Math.max(3, pct)}%` }}
                    />
                  </div>
                )}
              </div>
            </div>
            <div className="self-center text-xs tabular-nums">
              <span className="font-mono text-foreground">
                {s.expireTime
                  ? new Date(s.expireTime).toLocaleDateString()
                  : "永久"}
              </span>
              <p className="mt-0.5 text-default-400">
                {s.resetDay ? `每月 ${s.resetDay} 日重置` : "不重置"}
              </p>
            </div>
            <div className="flex items-center justify-end gap-1">
              <Button
                isIconOnly
                aria-label={`复制 ${s.name} #${s.id} 链接`}
                size="sm"
                title="复制链接"
                variant="light"
                onPress={() =>
                  copyText(panelOrigin() + s.path, "订阅链接已复制")
                }
              >
                <Copy size={15} />
              </Button>
              <Button
                color="primary"
                size="sm"
                variant="flat"
                onPress={() => go("edit")}
              >
                编辑
              </Button>
              <Dropdown placement="bottom-end">
                <DropdownTrigger>
                  <Button size="sm" variant="light">
                    更多
                  </Button>
                </DropdownTrigger>
                <DropdownMenu aria-label={subscriptionLabel(s)}>
                  <DropdownItem
                    closeOnSelect
                    startContent={<QrCode size={15} />}
                    onPress={() => go("qr")}
                  >
                    二维码与导入
                  </DropdownItem>
                  {personal ? (
                    <DropdownItem closeOnSelect onPress={() => go("settings")}>
                      前往订阅管理编辑
                    </DropdownItem>
                  ) : (
                    <DropdownItem closeOnSelect onPress={() => go("copy")}>
                      复制配置
                    </DropdownItem>
                  )}
                  {!s.userId && (
                    <DropdownItem closeOnSelect onPress={() => go("assign")}>
                      分配给账号
                    </DropdownItem>
                  )}
                  <DropdownItem closeOnSelect onPress={() => go("traffic")}>
                    重置本期流量
                  </DropdownItem>
                  <DropdownItem closeOnSelect onPress={() => go("reset")}>
                    重置链接和凭据
                  </DropdownItem>
                  <DropdownItem closeOnSelect onPress={() => go("toggle")}>
                    {s.enabled ? "停用这条订阅" : "启用这条订阅"}
                  </DropdownItem>
                  {s.userId !== 0 && (
                    <DropdownItem
                      closeOnSelect
                      color="danger"
                      onPress={() => go("unbind")}
                    >
                      解除分配
                    </DropdownItem>
                  )}
                  {!personal && (
                    <DropdownItem
                      closeOnSelect
                      color="danger"
                      onPress={() => go("delete")}
                    >
                      删除订阅
                    </DropdownItem>
                  )}
                </DropdownMenu>
              </Dropdown>
            </div>
          </div>
        );
      })}
    </div>
  );
}
