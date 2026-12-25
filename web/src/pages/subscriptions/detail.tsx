import type { SubscriptionItem } from "@/api";
import type { SubAction } from "@/pages/subscriptions/subscription-list";
import type { Dispatch, SetStateAction } from "react";

import { Copy, QrCode } from "lucide-react";

import { SubTrafficStats } from "@/components/lazy-charts";
import { QrImage, copyText } from "@/pages/nodes/share";
import { SubClientGrid } from "@/pages/subscriptions/client-grid";
import { Segmented } from "@/pages/subscriptions/controls";
import { UsageBar, expiryLabel, modalBase } from "@/pages/subscriptions/parts";
import { ownerText } from "@/pages/subscriptions/subscription-list";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { formatTraffic } from "@/utils/traffic";

export function SubscriptionDetail({
  detail,
  confirm,
  setDetail,
  setConfirmation,
  detailTab,
  setDetailTab,
  url,
  qrFor,
  setQrFor,
  membersOnly,
  act,
}: {
  detail: SubscriptionItem | null;
  confirm: string | undefined;
  setDetail: Dispatch<SetStateAction<SubscriptionItem | null>>;
  setConfirmation: Dispatch<
    SetStateAction<
      | {
          action: "reset" | "delete" | "unbind" | "toggle" | "traffic";
          item: SubscriptionItem;
        }
      | undefined
    >
  >;
  detailTab: "traffic" | "import";
  setDetailTab: Dispatch<SetStateAction<"traffic" | "import">>;
  url: (s: SubscriptionItem, format?: string) => string;
  qrFor: number | null;
  setQrFor: Dispatch<SetStateAction<number | null>>;
  membersOnly: boolean;
  act: (action: SubAction, s: SubscriptionItem) => any;
}) {
  return (
    <Modal
      classNames={{ base: modalBase }}
      isOpen={Boolean(detail) && !confirm}
      placement="center"
      scrollBehavior="inside"
      size="lg"
      onOpenChange={(open) => !open && setDetail(null)}
    >
      <ModalContent>
        {(onClose) =>
          detail && (
            <>
              <ModalHeader closable className="flex flex-col gap-1">
                <h2 className="break-all text-base font-semibold">
                  {detail.name} #{detail.id}
                </h2>
                <p className="text-small font-normal text-default-500">
                  {ownerText(detail)} · {detail.nodeCount} 个节点 · 创建于{" "}
                  {new Date(detail.createdTime).toLocaleDateString()}
                  {detail.expireTime
                    ? ` · ${expiryLabel(detail.expireTime)}`
                    : ""}
                </p>
              </ModalHeader>
              <ModalBody className="space-y-3">
                <div className="space-y-1.5 rounded-lg border border-divider px-3 py-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm tabular-nums">
                      {formatTraffic(detail.uploadBytes + detail.downloadBytes)}
                      <span className="text-default-500">
                        {detail.trafficLimit
                          ? ` / ${formatTraffic(detail.trafficLimit)}`
                          : " · 不限流量"}
                      </span>
                    </span>
                    <Button
                      className="h-7 min-w-0 px-2 text-xs"
                      isDisabled={
                        detail.uploadBytes + detail.downloadBytes === 0
                      }
                      size="sm"
                      variant="flat"
                      onPress={() =>
                        setConfirmation({ action: "traffic", item: detail })
                      }
                    >
                      重置流量
                    </Button>
                  </div>
                  {detail.trafficLimit > 0 && (
                    <UsageBar s={detail} track="bg-default-200" />
                  )}
                  <p
                    className={`text-xs ${detail.overQuota ? "text-danger" : "text-default-500"}`}
                  >
                    {detail.overQuota
                      ? "已用完本期额度"
                      : [
                          `↑ ${formatTraffic(detail.uploadBytes)} ↓ ${formatTraffic(detail.downloadBytes)}`,
                          `${new Date(detail.trafficSince).toLocaleDateString(undefined, { month: "numeric", day: "numeric" })} 起`,
                          detail.resetDay
                            ? `每月 ${detail.resetDay} 号重置`
                            : "不自动重置",
                        ].join(" · ")}
                  </p>
                </div>
                <Segmented
                  options={[
                    ["import", "导入"],
                    ["traffic", "流量统计"],
                  ]}
                  value={detailTab}
                  onChange={setDetailTab}
                />
                {detailTab === "traffic" ? (
                  <SubTrafficStats id={detail.id} />
                ) : (
                  <>
                    <div className="flex gap-2">
                      <Button
                        className="flex-1"
                        color="primary"
                        size="sm"
                        startContent={<Copy className="h-3.5 w-3.5" />}
                        onPress={() => copyText(url(detail), "订阅链接已复制")}
                      >
                        复制订阅链接（自动识别客户端）
                      </Button>
                      <Button
                        isIconOnly
                        aria-expanded={qrFor === detail.id}
                        aria-label="订阅二维码"
                        size="sm"
                        title="订阅二维码"
                        variant={qrFor === detail.id ? "flat" : "bordered"}
                        onPress={() =>
                          setQrFor((id) =>
                            id === detail.id ? null : detail.id,
                          )
                        }
                      >
                        <QrCode className="h-4 w-4" />
                      </Button>
                    </div>
                    {qrFor === detail.id && (
                      <div className="flex flex-col items-center gap-2 py-2">
                        <QrImage text={url(detail)} />
                        <p className="text-xs text-default-400">
                          用客户端扫码导入（自动识别客户端格式）
                        </p>
                      </div>
                    )}
                    <SubClientGrid
                      configClients={Object.entries(
                        detail.options.templates ?? {},
                      )
                        .filter(([, id]) => id)
                        .map(([slot]) => slot)}
                      link={(format) => url(detail, format)}
                      name={detail.name}
                      rules={detail.options.rules}
                    />
                    <div className="space-y-1 text-xs leading-relaxed text-default-500">
                      <p>
                        点客户端直接导入
                        <span className="hidden sm:inline">
                          ，右侧按钮复制该客户端的链接
                        </span>
                        {detail.options.rules &&
                          "。已启用客户端规则，Shadowrocket、Loon、Quantumult X 会用完整配置替换原配置"}
                      </p>
                      {detail.sharedIds.length > 0 && (
                        <p className="text-warning">
                          {detail.sharedIds.length}{" "}
                          个节点是共用凭据，停用后已导入的配置仍能连接
                        </p>
                      )}
                    </div>
                  </>
                )}
              </ModalBody>
              <ModalFooter className="flex-wrap">
                {!membersOnly && (
                  <Button
                    color="danger"
                    size="sm"
                    variant="light"
                    onPress={() =>
                      setConfirmation({ action: "delete", item: detail })
                    }
                  >
                    删除
                  </Button>
                )}
                <Button
                  color="warning"
                  size="sm"
                  variant="light"
                  onPress={() =>
                    setConfirmation({ action: "reset", item: detail })
                  }
                >
                  重置链接和凭据
                </Button>
                <Button
                  color="primary"
                  size="sm"
                  onPress={() => {
                    const s = detail;

                    onClose();
                    act("edit", s);
                  }}
                >
                  编辑
                </Button>
              </ModalFooter>
            </>
          )
        }
      </ModalContent>
    </Modal>
  );
}
