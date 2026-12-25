export type TrafficUnit = "MB" | "GB" | "TB" | "PB";

export const MIB = 1024 * 1024;

export const TRAFFIC_UNIT_MIB: Record<TrafficUnit, number> = {
  MB: 1,
  GB: 1024,
  TB: 1024 ** 2,
  PB: 1024 ** 3,
};

const BYTE_UNITS = ["B", "KB", "MB", "GB", "TB", "PB"];

export function formatTraffic(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";

  let value = bytes;
  let unit = 0;

  while (value >= 1024 && unit < BYTE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }

  return `${unit === 0 ? Math.floor(value) : value.toFixed(2)} ${BYTE_UNITS[unit]}`;
}

export function preferredTrafficUnit(mib: number): TrafficUnit {
  if (mib <= 0) return "GB";
  if (mib > 0 && mib % TRAFFIC_UNIT_MIB.PB === 0) return "PB";
  if (mib > 0 && mib % TRAFFIC_UNIT_MIB.TB === 0) return "TB";
  if (mib > 0 && mib % TRAFFIC_UNIT_MIB.GB === 0) return "GB";

  return "MB";
}

export function parseTrafficInput(
  value: string,
  unit: TrafficUnit,
): number | null {
  const amount = Number(value);
  const mib = amount * TRAFFIC_UNIT_MIB[unit];

  if (
    !value.trim() ||
    !Number.isFinite(amount) ||
    amount <= 0 ||
    !Number.isSafeInteger(mib)
  ) {
    return null;
  }

  // Backend stores bytes as int64. Keep the converted value within that range.
  if (mib > 8_796_093_022_207) return null;

  return mib;
}
