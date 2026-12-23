import type { UserSubscription } from "@/api";

import { useEffect, useState } from "react";
import toast from "react-hot-toast";
import { ChevronDown, Copy, QrCode, RefreshCw } from "lucide-react";

import { getMySubscriptions, resetMySubscription } from "@/api";
import { AnimatedPage } from "@/components/animated-page";
import { EmptyHint, PageHeader } from "@/components/page-kit";
import { PageErrorState, PageLoadingState } from "@/components/page-state";
import { QrImage, copyText } from "@/pages/nodes/share";
import { panelOrigin } from "@/api/network";
import { SubClientGrid } from "@/pages/subscriptions/client-grid";
import { SubTrafficStats } from "@/components/lazy-charts";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { formatTraffic } from "@/utils/traffic";

const DAY = 86400000;

const link = (s: UserSubscription, format = "") =>
  `${panelOrigin()}${s.path}${format ? `?format=${format}` : ""}`;

function ymd(ms: number) {
  const d = new Date(ms);

  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function status(
  s: UserSubscription,
): [string, "ok" | "warn" | "bad" | "muted"] {
  const used = s.uploadBytes + s.downloadBytes;
  const left = s.expireTime ? s.expireTime - Date.now() : Infinity;

  switch (s.status) {
    case "disabled":
      return ["已停用", "muted"];
    case "expired":
      return ["已到期", "bad"];
    case "over_quota":
      return ["流量已用完", "bad"];
  }
  if (s.trafficLimit && used >= s.trafficLimit * 0.9) {
    return ["流量快用完", "warn"];
  }
  if (left < 3 * DAY) return ["快到期", "warn"];

  return ["订阅有效", "ok"];
}

function expiryText(s: UserSubscription) {
  if (!s.expireTime) return "永不过期";
  const days = Math.ceil((s.expireTime - Date.now()) / DAY);

  if (days <= 0) return "已到期";
  if (days <= 7) return `剩 ${days} 天`;

  return ymd(s.expireTime);
}

function Traffic({ s }: { s: UserSubscription }) {
  const used = s.uploadBytes + s.downloadBytes;
  const remaining = s.trafficLimit ? Math.max(0, s.trafficLimit - used) : null;
  const pct = s.trafficLimit ? Math.min(100, (used / s.trafficLimit) * 100) : 0;
  const barTone =
    pct >= 100
      ? "bg-danger"
      : pct >= 90
        ? "bg-warning"
        : "bg-gradient-to-r from-primary to-primary-400";

  return (
    <div className="rounded-xl border border-divider bg-default-50 p-4 sm:p-5">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <div>
          <div className="text-xs text-default-400">本周期已用流量</div>
          <div className="mt-1 whitespace-nowrap font-mono text-[26px] font-bold leading-tight tracking-tight tabular-nums text-foreground sm:text-[30px]">
            {s.hasData ? formatTraffic(used) : "—"}
            <span className="ml-1.5 text-sm font-medium text-default-400">
              {s.trafficLimit
                ? `/ ${formatTraffic(s.trafficLimit)}`
                : "不限流量"}
            </span>
          </div>
        </div>
        {remaining !== null && (
          <div className="sm:text-right">
            <div className="text-xs text-default-400">剩余可用</div>
            <div className="mt-0.5 whitespace-nowrap font-mono text-base font-bold tabular-nums text-primary sm:text-lg">
              {s.hasData ? formatTraffic(remaining) : "—"}{" "}
              {s.hasData && (
                <span className="text-xs font-normal text-default-400">
                  ({Math.max(0, Math.round(100 - pct))}%)
                </span>
              )}
            </div>
          </div>
        )}
      </div>

      {s.hasData && s.trafficLimit > 0 && (
        <div className="mt-3.5 h-2 overflow-hidden rounded-full bg-default-200/80">
          <div
            className={`h-full rounded-full transition-all duration-300 ${barTone}`}
            style={{ width: `${pct}%` }}
          />
        </div>
      )}

      <div className="mt-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-1 font-mono text-xs tabular-nums text-default-500">
        <span className="flex flex-wrap gap-x-3 gap-y-1">
          <span className="whitespace-nowrap">{ymd(s.trafficSince)} 起</span>
          <span className="whitespace-nowrap">
            ↑ 上传 {s.hasData ? formatTraffic(s.uploadBytes) : "—"}
          </span>
          <span className="whitespace-nowrap">
            ↓ 下载 {s.hasData ? formatTraffic(s.downloadBytes) : "—"}
          </span>
        </span>
        {s.nextResetTime ? (
          <span className="whitespace-nowrap">
            下次重置：{ymd(s.nextResetTime)}
          </span>
        ) : null}
      </div>
      {s.coverage && (
        <p className="mt-2 text-xs text-default-500">{s.coverage}</p>
      )}
      {s.trafficSince < s.memberSince && used > 0 && (
        <p className="mt-2 text-xs leading-relaxed text-default-600">
          本期已用和剩余额度可能包含明细起点前的用量。你只能查看{" "}
          {new Date(s.memberSince).toLocaleString()} 之后的完整采样时段。
        </p>
      )}
    </div>
  );
}

function SubscriptionCard({
  s,
  open,
  onToggle,
  onQr,
  onReset,
}: {
  s: UserSubscription;
  open: boolean;
  onToggle?: () => void;
  onQr: () => void;
  onReset: () => void;
}) {
  const [label, tone] = status(s);
  const usable = s.status === "ok";
  const [traffic, setTraffic] = useState(false);
  const expiry = expiryText(s);
  const badgeClass =
    tone === "ok"
      ? "border-success/25 bg-success/10 text-success-700 dark:text-success-400"
      : tone === "warn"
        ? "border-warning/25 bg-warning/10 text-warning-700 dark:text-warning-400"
        : tone === "bad"
          ? "border-danger/25 bg-danger/10 text-danger"
          : "border-divider bg-default-100 text-default-500";

  return (
    <div className="space-y-4">
      <section className="qz-card relative overflow-hidden p-5 sm:p-6">
        <div className="absolute inset-x-0 top-0 h-[3.5px] bg-gradient-to-r from-primary via-primary-400 to-primary" />

        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span
                className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${badgeClass}`}
              >
                <span
                  className={`size-1.5 rounded-full ${
                    tone === "ok"
                      ? "qz-pulse bg-success"
                      : tone === "warn"
                        ? "bg-warning"
                        : tone === "bad"
                          ? "bg-danger"
                          : "bg-default-400"
                  }`}
                />
                {label}
              </span>
              {s.rules && (
                <span className="rounded-md border border-purple/25 bg-purple/10 px-2 py-0.5 text-xs font-medium text-purple">
                  客户端规则
                </span>
              )}
            </div>
            <h2 className="mt-2.5 truncate text-xl font-bold tracking-tight text-foreground">
              {s.name}{" "}
              <span className="font-mono text-sm font-normal text-default-500">
                #{s.id}
              </span>
            </h2>
            <p className="mt-1 text-xs text-default-400">
              {s.nodeCount} 个节点 · {expiry}
              {s.expireTime > 0 && expiry === ymd(s.expireTime) ? " 到期" : ""}
              {" · "}
              {s.resetDay ? `每月 ${s.resetDay} 号自动重置` : "不自动重置"}
            </p>
          </div>

          {usable && (
            <div className="flex shrink-0 flex-wrap items-center gap-2">
              <Button
                size="sm"
                startContent={<QrCode className="size-3.5" />}
                variant="bordered"
                onPress={onQr}
              >
                二维码
              </Button>
              <Button
                color="primary"
                size="sm"
                startContent={<Copy className="size-3.5" />}
                onPress={() => copyText(link(s), "订阅链接已复制")}
              >
                复制订阅链接
              </Button>
            </div>
          )}
        </div>

        {!usable && (
          <p className="mt-3 rounded-lg border border-danger/25 bg-danger/10 px-3 py-2 text-xs font-medium text-danger">
            {s.status === "over_quota"
              ? "流量已用完，可在重置后恢复或联系管理员"
              : s.status === "expired"
                ? "订阅已到期，请联系管理员续期"
                : "订阅已被管理员停用"}
          </p>
        )}
        {s.syncPending && (
          <p
            className="mt-3 rounded-lg bg-warning/10 px-3 py-2 text-sm text-warning-700 dark:text-warning-400"
            role="alert"
          >
            部分节点尚未同步。换发前的独立凭据可能仍能建立新连接，请联系管理员。
          </p>
        )}
        <div className="mt-5">
          <Traffic s={s} />
        </div>
      </section>

      {usable && (
        <section className="qz-card p-5">
          {onToggle ? (
            <button
              aria-expanded={open}
              className="flex w-full items-center justify-between text-left"
              type="button"
              onClick={onToggle}
            >
              <div>
                <div className="text-[14.5px] font-semibold text-foreground">
                  一键导入客户端
                </div>
                <div className="mt-0.5 text-xs text-default-400">
                  自动识别客户端类型并下发适配配置与节点组
                </div>
              </div>
              <ChevronDown
                className={`size-4 text-default-400 transition-transform ${open ? "rotate-180" : ""}`}
              />
            </button>
          ) : (
            <div className="mb-4">
              <div className="text-[14.5px] font-semibold text-foreground">
                一键导入客户端
              </div>
              <div className="mt-0.5 text-xs text-default-400">
                自动识别客户端类型并下发适配配置与节点组
              </div>
            </div>
          )}
          {open && (
            <div className={onToggle ? "mt-4" : ""}>
              <SubClientGrid
                configClients={s.templates}
                link={(format) => link(s, format)}
                name={s.name}
                rules={s.rules}
              />
            </div>
          )}
        </section>
      )}

      <section className="qz-card p-5">
        <button
          aria-expanded={traffic}
          className="flex w-full items-center justify-between text-left"
          type="button"
          onClick={() => setTraffic(!traffic)}
        >
          <div>
            <div className="text-[14.5px] font-semibold text-foreground">
              用量明细
            </div>
            <div className="mt-0.5 text-xs text-default-400">
              查看 24 小时 / 30 天 / 12 个月上传与下载历史
            </div>
          </div>
          <span className="inline-flex items-center gap-1 rounded-md border border-divider bg-default-50 px-2.5 py-1 text-xs font-medium text-default-500">
            {traffic ? "收起" : "展开"}
            <ChevronDown
              className={`size-3.5 transition-transform ${traffic ? "rotate-180" : ""}`}
            />
          </span>
        </button>
        {traffic && (
          <div className="mt-4">
            <SubTrafficStats mine id={s.id} />
          </div>
        )}
      </section>

      <section className="qz-card flex flex-wrap items-center justify-between gap-3 p-4 sm:px-5">
        <div>
          <div className="text-[13.5px] font-semibold text-foreground">
            链接泄露了？
          </div>
          <div className="mt-0.5 text-xs text-default-400">
            换发后旧链接立即失效。节点同步后，旧的独立凭据无法再建立新连接。
            {s.sharedCredentials && (
              <p className="mt-1 text-warning-700 dark:text-warning-400">
                共用密码或导入节点的旧配置仍可能可用。
              </p>
            )}
          </div>
        </div>
        <Button
          color="danger"
          size="sm"
          startContent={<RefreshCw className="size-3.5" />}
          variant="flat"
          onPress={onReset}
        >
          重置订阅链接
        </Button>
      </section>
    </div>
  );
}

export default function MySubscriptionsPage() {
  const [items, setItems] = useState<UserSubscription[]>([]);
  const [loadStatus, setLoadStatus] = useState<"loading" | "failed" | "ready">(
    "loading",
  );
  const [openId, setOpenId] = useState<number | null>(null);
  const [qr, setQr] = useState<UserSubscription | null>(null);
  const [resetting, setResetting] = useState<UserSubscription | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let active = true;

    void getMySubscriptions().then((response) => {
      if (!active) return;
      if (response.code !== 0) {
        setLoadStatus("failed");

        return;
      }
      setItems(response.data);
      setOpenId(response.data[0]?.id ?? null);
      setLoadStatus("ready");
    });

    return () => {
      active = false;
    };
  }, []);

  const reset = async () => {
    if (!resetting || busy) return;
    setBusy(true);

    const response = await resetMySubscription(resetting.id);

    setBusy(false);
    if (response.code !== 0) {
      toast.error(response.msg === "订阅不存在" ? response.msg : "重置失败");

      return;
    }

    const next = response.data;

    setItems((prev) => prev.map((item) => (item.id === next.id ? next : item)));
    setResetting(null);
    if (next.syncPending) {
      toast.error("链接已重置，部分服务器尚未同步，请联系管理员", {
        duration: 6500,
      });

      return;
    }
    toast.success(
      next.status === "ok"
        ? "链接已换发，请重新导入客户端"
        : "链接已换发，订阅状态不变",
    );
    if (next.sharedCredentials) {
      toast("共用密码或导入节点的旧配置仍可能可用。");
    }
  };

  if (loadStatus === "failed") {
    return <PageErrorState message="加载订阅失败，请刷新后重试" />;
  }
  if (loadStatus === "loading") {
    return <PageLoadingState message="正在加载订阅..." />;
  }

  const several = items.length > 1;

  return (
    <AnimatedPage className="mx-auto max-w-[880px] px-4 py-6 sm:px-6 lg:py-8">
      {items.length !== 1 && <PageHeader title="我的订阅" />}
      {items.length === 0 ? (
        <EmptyHint text="还没有分配给你的订阅，请联系管理员" />
      ) : (
        <div className="space-y-6">
          {items.map((s) => (
            <SubscriptionCard
              key={s.id}
              open={!several || openId === s.id}
              s={s}
              onQr={() => setQr(s)}
              onReset={() => setResetting(s)}
              onToggle={
                several
                  ? () => setOpenId((id) => (id === s.id ? null : s.id))
                  : undefined
              }
            />
          ))}
        </div>
      )}

      <Modal
        isOpen={Boolean(qr)}
        placement="center"
        size="sm"
        onOpenChange={(v) => !v && setQr(null)}
      >
        <ModalContent>
          {() => (
            <>
              <ModalHeader closable>
                {qr?.name} #{qr?.id}
              </ModalHeader>
              <ModalBody className="items-center">
                {qr && <QrImage text={link(qr)} />}
                <p className="text-center text-xs text-default-500">
                  用客户端扫码导入（自动识别客户端格式）
                </p>
              </ModalBody>
            </>
          )}
        </ModalContent>
      </Modal>

      <Modal
        isOpen={Boolean(resetting)}
        placement="center"
        size="sm"
        onOpenChange={(v) => !v && !busy && setResetting(null)}
      >
        <ModalContent>
          {(close) => (
            <>
              <ModalHeader>重置订阅链接</ModalHeader>
              <ModalBody>
                <p className="text-sm">
                  「{resetting?.name} #{resetting?.id}
                  」的旧链接将立即失效。节点同步后，旧的独立凭据无法再建立新连接。
                </p>
                {resetting?.sharedCredentials && (
                  <p className="text-sm text-default-600">
                    使用共用凭据或外部来源的节点仍可使用旧配置。
                  </p>
                )}
              </ModalBody>
              <ModalFooter>
                <Button isDisabled={busy} variant="light" onPress={close}>
                  取消
                </Button>
                <Button color="danger" isLoading={busy} onPress={reset}>
                  重置
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>
    </AnimatedPage>
  );
}
