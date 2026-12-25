import type { SubscriptionItem } from "@/api";

export function toDateInput(ms: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");

  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export const modalBase =
  "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden";

export function expiryLabel(ms: number): string {
  if (!ms) return "永不过期";
  const days = Math.ceil((ms - Date.now()) / 86400000);

  if (days <= 0) return `${toDateInput(ms)} 已过期`;

  return `${toDateInput(ms)} 到期 · 剩 ${days} 天`;
}

/** How much of its traffic limit a subscription has used. */
export function UsageBar({ s, track }: { s: SubscriptionItem; track: string }) {
  const used = s.uploadBytes + s.downloadBytes;
  const pct = s.trafficLimit ? Math.min(100, (used / s.trafficLimit) * 100) : 0;
  const tone =
    pct >= 100 ? "bg-danger" : pct >= 90 ? "bg-warning" : "bg-foreground";

  return (
    <div className={`h-[3px] overflow-hidden rounded-full ${track}`}>
      <div
        className={`h-full rounded-full ${tone}`}
        style={{ width: `${Math.max(2, pct)}%` }}
      />
    </div>
  );
}
