import type { NodeSystemInfo } from "@/pages/servers/system-info";

function bytes(v: number): string {
  const units = ["B", "K", "M", "G", "T", "P"];
  let i = 0;

  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }

  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)}${units[i]}`;
}

const capacity = (used?: number, total?: number) =>
  total ? `${bytes(used ?? 0)} / ${bytes(total)}` : "";

/** The columns of a wide row; their names above the list line up with them. */
export const NODE_COLUMN = {
  usage: "w-[12.25rem] shrink-0",
  speed: "w-[4.5rem] shrink-0",
  month: "w-16 shrink-0 text-right",
  latency: "flex w-40 shrink-0 justify-end",
  actions: "flex w-40 shrink-0 items-center justify-end gap-0.5",
};

/**
 * A node's live resources on its list row: CPU, memory and disk, speed
 * and this month's traffic. "row" is the columns of a wide row, "footer"
 * sits under the name on narrow screens.
 */
export function NodeLiveStats({
  info,
  month,
  variant,
}: {
  info: NodeSystemInfo | null;
  /** This month's [in, out] bytes. */
  month?: [number, number];
  variant: "row" | "footer";
}) {
  const up = info ? (info.netOutSpeed ?? info.uploadSpeed) : undefined;
  const down = info ? (info.netInSpeed ?? info.downloadSpeed) : undefined;
  const rate = (v?: number) => (v === undefined ? "—" : `${bytes(v)}/s`);
  const total = month ? bytes(month[0] + month[1]) : "—";
  const monthHint =
    new Date().getTimezoneOffset() % 60 !== 0
      ? "按本地时区统计；跨月的旧小时记录按时长估算"
      : "按本地时区统计";
  const split = month ? `↑${bytes(month[1])} ↓${bytes(month[0])}` : "";

  // List rows: one quiet line, and nothing for data the node has not sent.
  const usage = info
    ? (
        [
          ["CPU", info.cpuUsage, info.cpuCores ? `${info.cpuCores} 核` : ""],
          ["内存", info.memoryUsage, capacity(info.memUsed, info.memTotal)],
          ["磁盘", info.diskUsage, capacity(info.diskUsed, info.diskTotal)],
        ] as const
      ).filter(([, v]) => v !== undefined)
    : [];
  const usageLine = usage.length > 0 && (
    <span className="inline-flex flex-wrap items-center gap-1.5 whitespace-nowrap">
      {usage.map(([label, v, hint]) => (
        <span
          key={label}
          className="inline-flex items-center gap-1 rounded-md border border-divider bg-default-50 px-1.5 py-0.5 font-mono text-[11.5px]"
          title={hint || undefined}
        >
          <span className="text-default-400">{label}</span>
          <span
            className={`font-semibold ${
              v! >= 85
                ? "text-danger"
                : v! >= 60
                  ? "text-warning-600"
                  : "text-foreground"
            }`}
          >
            {Math.round(v!)}%
          </span>
        </span>
      ))}
    </span>
  );
  const hasSpeed = info && (up !== undefined || down !== undefined);

  if (variant === "footer") {
    return (
      <>
        {usageLine}
        {hasSpeed && (
          <span className="whitespace-nowrap font-mono text-default-500">
            ↑ {rate(up)} · ↓ {rate(down)}
          </span>
        )}
        {month && (
          <span
            className="font-mono font-medium text-foreground"
            title={`${split} ${monthHint}`}
          >
            本月 {total}
          </span>
        )}
      </>
    );
  }

  return (
    <>
      <div className={NODE_COLUMN.usage}>{usageLine}</div>
      <div
        className={`${NODE_COLUMN.speed} whitespace-nowrap font-mono text-default-500`}
      >
        {hasSpeed && (
          <>
            <div>↑ {rate(up)}</div>
            <div>↓ {rate(down)}</div>
          </>
        )}
      </div>
      <div
        className={`${NODE_COLUMN.month} font-mono text-[13px] font-semibold text-foreground`}
        title={`${split} ${monthHint}`}
      >
        {month ? total : "—"}
      </div>
    </>
  );
}
