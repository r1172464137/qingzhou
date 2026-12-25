import type { InboundApiItem } from "@/api/types";

import { exitDetail } from "@/pages/nodes/exit-state";
import { EXTERNAL_LABEL } from "@/pages/nodes/external";
import {
  KERNEL_LABELS,
  describeInbound,
  kernelStatusText,
} from "@/pages/nodes/presets";

export type ConfirmAction = "delete" | "regenerate" | "reset";

export const CONFIRM_TEXT: Record<
  ConfirmAction,
  { title: string; body: string; button: string; color: "danger" | "warning" }
> = {
  delete: {
    title: "删除入站",
    body: "删除后服务器上的该服务会立即停止，且无法恢复。",
    button: "确认删除",
    color: "danger",
  },
  regenerate: {
    title: "重新生成密钥",
    body: "会更换这个节点的 UUID / 密码 / Reality 密钥。用节点分享链接的客户端需要重新导入，用订阅的成员更新一次订阅即可。成员在订阅里的凭据不变，要让某个成员的旧配置失效，请在他的订阅里「重置链接和凭据」。",
    button: "重新生成",
    color: "warning",
  },
  reset: {
    title: "重置流量",
    body: "将该入站的上传和下载流量清零。",
    button: "重置",
    color: "warning",
  },
};

export function detailRows(item: InboundApiItem): Array<[string, string]> {
  const host = item.shareAddress || item.shareHost || item.nodeServerIp;

  if (item.importedParams) {
    return [
      ["地址", host],
      ["端口", String(item.port)],
      ["协议", describeInbound(item)],
      ...item.importedParams,
    ];
  }
  const rows: Array<[string, string]> = [
    ["地址", host],
    ["端口", String(item.port)],
    ["协议", describeInbound(item)],
  ];
  const s = item.settings;
  const t = item.transport;
  const sec = item.security;

  if (s.uuid) rows.push(["UUID", s.uuid]);
  if (s.username) rows.push(["用户名", s.username]);
  if (s.flow) rows.push(["Flow", s.flow]);
  if (s.method) rows.push(["加密方式", s.method]);
  if (s.password)
    rows.push([item.protocol === "snell" ? "PSK" : "密码", s.password]);
  if (s.snellVersion) rows.push(["Snell 版本", `v${s.snellVersion}`]);
  if (s.snellMode) rows.push(["流量整形", s.snellMode]);
  if (s.masquerade) rows.push(["伪装网站", s.masquerade]);
  if (s.portHopping) rows.push(["端口跳跃", `${s.portHopping}（UDP）`]);
  if (t.path) rows.push(["路径", t.path]);
  if (t.host) rows.push(["Host", t.host]);
  if (t.serviceName) rows.push(["serviceName", t.serviceName]);
  if (t.mode) rows.push(["XHTTP 模式", t.mode]);
  if (sec.sni) {
    rows.push([
      sec.type === "shadowtls" ? "ShadowTLS 伪装网站" : "SNI",
      sec.sni,
    ]);
  }
  if (sec.shadowTlsPassword) {
    rows.push(["ShadowTLS 密码", sec.shadowTlsPassword]);
    rows.push(["ShadowTLS 版本", "3"]);
  }
  if (sec.fingerprint) rows.push(["指纹 (fp)", sec.fingerprint]);
  if (sec.realityPublicKey)
    rows.push(["Reality 公钥 (pbk)", sec.realityPublicKey]);
  if (sec.realityShortIds?.length) {
    rows.push(["shortId (sid)", sec.realityShortIds[0]]);
  }
  if (sec.type === "tls" && sec.certMode === "self") {
    rows.push(["证书", "自签（客户端需允许不安全证书或固定证书）"]);
  }
  if (sec.type === "tls" && sec.certMode === "acme") {
    rows.push([
      "证书",
      `自动申请（${sec.acmeDns ? `${sec.acmeDns} DNS 验证` : "HTTP 验证"}）`,
    ]);
  }

  return rows;
}

/** How a node is doing: for its dot, its badges and its dialog. */
export function inboundState(item: InboundApiItem) {
  const probe = item.probe?.skipped ? undefined : item.probe;
  const kernelBad =
    item.enabled && !item.external && item.kernelStatus !== "running";
  const failed = kernelBad && item.kernelStatus === "failed";
  // A stopped kernel explains a failed probe, so it is shown instead.
  const unreachable =
    item.enabled && !kernelBad && probe !== undefined && !probe.ok;
  // It runs, but what comes in has nowhere to go.
  const exitDown = item.enabled
    ? item.exitProblems?.find((p) => p.default)
    : undefined;
  const running = item.enabled && !kernelBad && !unreachable && !exitDown;
  const text = !item.enabled
    ? "已停用"
    : kernelBad
      ? [kernelStatusText(item.kernelStatus), item.kernelProblem]
          .filter(Boolean)
          .join("，")
      : unreachable
        ? ["连不上", probe.error].filter(Boolean).join(" · ")
        : exitDown
          ? `出口不可用，${exitDetail([exitDown])}`
          : !probe
            ? "运行中"
            : item.external
              ? `可连接 · ${probe.latencyMs} ms`
              : "可连接";

  return { probe, kernelBad, failed, unreachable, exitDown, running, text };
}

/** What servers object to, once for each kernel. */
export function kernelNotices(items: InboundApiItem[]): string[] {
  const byKernel = new Map<number, InboundApiItem>();

  for (const i of items) {
    if (!i.enabled || !i.kernelProblem) continue;
    // The nodes that are not to blame show whether the kernel still runs.
    if (!byKernel.has(i.kernelId) || i.kernelStatus !== "failed") {
      byKernel.set(i.kernelId, i);
    }
  }

  return [...byKernel.values()].map((i) => {
    const state =
      i.kernelStatus === "running"
        ? "没有接受最近的修改，仍在用原来的配置。"
        : i.kernelStatus === "failed"
          ? ""
          : `${kernelStatusText(i.kernelStatus)}。`;

    return `${i.nodeName} · ${KERNEL_LABELS[i.kernelType] ?? i.kernelType}：${state}${i.kernelProblem}`;
  });
}

/** Servers first, then hand-imported nodes, then each remote source. */
export function groupKeyOf(i: InboundApiItem): string {
  if (!i.external) return String(i.nodeId);

  return i.sourceId ? `source:${i.sourceId}` : "external";
}

export function groupLabelOf(i: InboundApiItem): string {
  if (!i.external) return i.nodeName || `服务器 ${i.nodeId}`;

  return i.sourceId ? `订阅源 · ${i.sourceName || i.sourceId}` : EXTERNAL_LABEL;
}

export function groupRank(key: string): number {
  return key.startsWith("source:") ? 2 : key === "external" ? 1 : 0;
}
