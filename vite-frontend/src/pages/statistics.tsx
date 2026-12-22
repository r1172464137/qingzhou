import type { SubTrafficRange, TrafficSummaryItem } from "@/api";

import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { ArrowDown, ArrowUp, ArrowUpDown, RefreshCw } from "lucide-react";

import { SubTrafficStats } from "@/components/lazy-charts";
import { useTrafficSummary } from "@/hooks/use-traffic-summary";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { AnimatedPage } from "@/components/animated-page";
import { PageHeader, PageTabs, EmptyHint } from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import { formatTraffic } from "@/utils/traffic";

const columns = [
  { key: "up", label: "上传" },
  { key: "down", label: "下载" },
  { key: "total", label: "合计" },
] as const;

type Column = (typeof columns)[number]["key"];

function amount(row: Pick<TrafficSummaryItem, "up" | "down">, column: Column) {
  return column === "total" ? row.up + row.down : row[column];
}

export default function Statistics() {
  const [params, setParams] = useSearchParams();
  const range = params.get("range");
  const period = range === "day" || range === "month" ? range : "hour";
  const { result, error, refresh, measured, estimated, partial } =
    useTrafficSummary(period);
  const [selected, setSelected] = useState<TrafficSummaryItem>();
  const [sort, setSort] = useState<{ key: Column; descending: boolean }>({
    key: "total",
    descending: true,
  });

  const rows = result?.items
    .slice()
    .sort(
      (a, b) =>
        Number(b.hasData) - Number(a.hasData) ||
        (sort.descending ? -1 : 1) *
          (amount(a, sort.key) - amount(b, sort.key)) ||
        a.id - b.id,
    );
  const grid =
    "grid grid-cols-[minmax(0,1fr)_repeat(3,minmax(0,1fr))] sm:grid-cols-[minmax(0,2fr)_repeat(3,minmax(0,1fr))] gap-1 sm:gap-4 items-center";

  const maxTotal =
    rows && rows.length > 0
      ? Math.max(...rows.map((r) => (r.hasData ? r.up + r.down : 0)), 1)
      : 1;

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader
        description="按订阅统计，可能包含转交前的用量。共用凭据、导入节点和未上报的流量不计入。"
        secondary={{
          key: "refresh",
          label: "刷新统计",
          icon: <RefreshCw size={14} />,
          onPress: refresh,
        }}
        title="统计"
      />
      <PageTabs<SubTrafficRange>
        tabs={[
          { key: "hour", label: "近 24 小时" },
          { key: "day", label: "近 30 天" },
          { key: "month", label: "近 12 个月" },
        ]}
        value={period}
        onChange={(range) => setParams({ range }, { replace: true })}
      />
      {error && (
        <EmptyHint
          action={{
            key: "retry",
            label: "重新加载",
            onPress: refresh,
          }}
          text={error}
        />
      )}
      {!result && !error && <PageLoadingState message="正在读取用量…" />}
      {result && rows && (
        <>
          <dl className="mb-5 grid grid-cols-3 gap-3 lg:gap-4">
            {columns.map((col) => (
              <div key={col.key} className="qz-card min-w-0 p-4 sm:p-5">
                <dt className="text-xs font-medium text-default-400">
                  {col.label}
                </dt>
                <dd
                  className={`mt-2 break-words font-mono text-base font-bold tabular-nums sm:text-2xl ${
                    col.key === "total" ? "text-primary" : "text-foreground"
                  }`}
                >
                  {measured && estimated && "≈ "}
                  {measured ? formatTraffic(amount(result, col.key)) : "—"}
                </dd>
              </div>
            ))}
          </dl>
          {measured && partial && (
            <p className="mb-3 text-xs text-default-500">
              部分入口没有计量数据，合计仅包含已上报的用量。
            </p>
          )}
          {estimated && (
            <p className="mb-3 text-xs text-default-400">
              ≈ 表示由旧采样记录估算。
            </p>
          )}
          {!rows.length ? (
            <EmptyHint text="还没有订阅" />
          ) : (
            <div className="qz-card overflow-hidden">
              <div
                className={
                  grid +
                  " border-b border-divider bg-default-50 px-4 py-2.5 text-xs font-semibold text-default-400"
                }
              >
                <span>订阅</span>
                {columns.map(({ key, label }) => {
                  const Icon =
                    sort.key !== key
                      ? ArrowUpDown
                      : sort.descending
                        ? ArrowDown
                        : ArrowUp;

                  return (
                    <button
                      key={key}
                      aria-label={`按${label}${sort.key === key && sort.descending ? "升序" : "降序"}`}
                      className={`flex min-h-7 items-center justify-end gap-1 transition-colors hover:text-foreground ${sort.key === key ? "text-primary" : ""}`}
                      type="button"
                      onClick={() =>
                        setSort({
                          key,
                          descending: sort.key !== key || !sort.descending,
                        })
                      }
                    >
                      {label}
                      <Icon size={13} />
                    </button>
                  );
                })}
              </div>
              <div className="divide-y divide-divider">
                {rows.map((r) => {
                  const rowTotal = r.hasData ? r.up + r.down : 0;
                  const pct =
                    rowTotal > 0 ? Math.max(3, (rowTotal / maxTotal) * 100) : 0;

                  return (
                    <button
                      key={r.id}
                      aria-label={`查看 ${r.name} #${r.id} 用量明细`}
                      className={
                        grid +
                        " w-full px-4 py-3.5 text-left text-xs transition-colors hover:bg-default-50/80 sm:text-sm"
                      }
                      type="button"
                      onClick={() => setSelected(r)}
                    >
                      <div className="col-span-4 flex min-w-0 flex-wrap items-center justify-between gap-x-3 sm:col-span-1 sm:block">
                        <div className="break-all font-semibold text-foreground">
                          {r.name}{" "}
                          <span className="font-mono text-xs font-normal text-default-400">
                            #{r.id}
                          </span>
                        </div>
                        <span className="break-all text-xs text-default-400">
                          {r.userName ? `现属 ${r.userName}` : "未分配"}
                        </span>
                        {r.coverage && (
                          <p className="w-full text-xs text-default-400">
                            {r.coverage}
                          </p>
                        )}
                        {pct > 0 && (
                          <div className="mt-1.5 hidden h-1 w-full max-w-52 overflow-hidden rounded-full bg-default-100 sm:block">
                            <div
                              className="h-full rounded-full bg-gradient-to-r from-primary to-primary-400"
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        )}
                      </div>
                      <span className="text-default-400 sm:hidden">
                        {r.estimated ? "估算" : ""}
                      </span>
                      {columns.map((col) => (
                        <span
                          key={col.key}
                          className={`text-right font-mono tabular-nums ${
                            col.key === "total"
                              ? "font-semibold text-foreground"
                              : "text-default-600"
                          }`}
                        >
                          {r.estimated && (
                            <span className="hidden sm:inline">≈ </span>
                          )}
                          {r.hasData ? formatTraffic(amount(r, col.key)) : "—"}
                        </span>
                      ))}
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </>
      )}
      <Modal
        isOpen={!!selected}
        scrollBehavior="inside"
        size="2xl"
        onOpenChange={(open) => !open && setSelected(undefined)}
      >
        <ModalContent>
          <ModalHeader className="break-all">
            {selected?.name} #{selected?.id} · 用量明细
          </ModalHeader>
          <ModalBody className="pb-5">
            {selected && (
              <SubTrafficStats
                key={`${selected.id}-${period}`}
                id={selected.id}
                initialRange={period}
              />
            )}
          </ModalBody>
        </ModalContent>
      </Modal>
    </AnimatedPage>
  );
}
