import type { InboundRelayApiItem, RelayState } from "@/api/types";
import type { RowStatus } from "@/components/page-kit";

/** Panels before this one, and the demo's recording, only tell the rule. */
export const relayState = (l: InboundRelayApiItem): RelayState =>
  l.state ||
  (!l.forwardExists ? "deleted" : l.forwardStatus === 1 ? "ok" : "paused");

/** Switched on, and still nothing gets through. */
export const relayBroken = (l: InboundRelayApiItem) =>
  relayState(l) === "offline" || relayState(l) === "unreachable";

export const relayRowStatus = (lines: InboundRelayApiItem[]): RowStatus =>
  lines.length === 0
    ? "off"
    : lines.some(relayBroken)
      ? "bad"
      : lines.some((l) => relayState(l) !== "ok")
        ? "warn"
        : "ok";

/** What is wrong with a line in a few words, "" when nothing is. */
export function relayProblem(l: InboundRelayApiItem): string {
  switch (relayState(l)) {
    case "ok":
      return "";
    case "offline":
      return `${l.stateDetail || "服务器"} 离线`;
    case "unreachable":
      return `${l.stateDetail || "线路"} 不通`;
    case "partly":
      return `入口 ${l.stateDetail || "服务器"} 离线`;
    case "paused":
      return "已暂停";
    default:
      return "转发已删除";
  }
}

/** The same as a sentence, with what it means for the subscriptions. */
export function relayExplanation(l: InboundRelayApiItem): string {
  switch (relayState(l)) {
    case "ok":
      return "沿途服务器都在线，转发正常";
    case "offline":
      return `${l.stateDetail || "沿途服务器"} 离线，这条中转现在用不了，恢复在线后自动好转`;
    case "unreachable":
      return `上次检测时 ${l.stateDetail || "线路"} 连不上，点延迟可以重测`;
    case "partly":
      return `入口 ${l.stateDetail || "服务器"} 离线，订阅里经过它的线路连不上，其他入口正常`;
    case "paused":
      return "转发已暂停，这条中转暂不出现在订阅和分享链接中";
    default:
      return "转发已删除，这条中转不会出现在订阅和分享链接中";
  }
}
