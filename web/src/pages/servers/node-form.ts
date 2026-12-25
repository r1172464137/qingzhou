import { NodeForm } from "@/pages/servers/types";

// IPv4/IPv6 格式验证（仅用于判定地址族）
const ipv4Regex =
  /^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)$/;
const ipv6Regex =
  /^(([0-9a-fA-F]{1,4}:){7,7}[0-9a-fA-F]{1,4}|([0-9a-fA-F]{1,4}:){1,7}:|([0-9a-fA-F]{1,4}:){1,6}:[0-9a-fA-F]{1,4}|([0-9a-fA-F]{1,4}:){1,5}(:[0-9a-fA-F]{1,4}){1,2}|([0-9a-fA-F]{1,4}:){1,4}(:[0-9a-fA-F]{1,4}){1,3}|([0-9a-fA-F]{1,4}:){1,3}(:[0-9a-fA-F]{1,4}){1,4}|([0-9a-fA-F]{1,4}:){1,2}(:[0-9a-fA-F]{1,4}){1,5}|[0-9a-fA-F]{1,4}:((:[0-9a-fA-F]{1,4}){1,6})|:((:[0-9a-fA-F]{1,4}){1,7}|:)|fe80:(:[0-9a-fA-F]{0,4}){0,4}%[0-9a-zA-Z]{1,}|::(ffff(:0{1,4}){0,1}:){0,1}((25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3,3}(25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])|([0-9a-fA-F]{1,4}:){1,4}:((25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3,3}(25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9]))$/;

export const validateIpv4Literal = (ip: string): boolean =>
  ipv4Regex.test(ip.trim());
export const validateIpv6Literal = (ip: string): boolean =>
  ipv6Regex.test(ip.trim());

// Hostname/domain validation (no scheme/port)
const hostnameRegex =
  /^(?=.{1,253}$)(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)(?:\.(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?))*$/;

const validateHostname = (host: string): boolean =>
  host === "localhost" || hostnameRegex.test(host);

/** What is wrong with a list like 80,443,100-600, "" when nothing is. */
function portRangeProblem(portStr: string): string {
  if (!portStr || !portStr.trim()) {
    return "请输入端口";
  }

  const trimmed = portStr.trim();
  const parts = trimmed
    .split(",")
    .map((p) => p.trim())
    .filter((p) => p);

  if (parts.length === 0) {
    return "请输入有效的端口";
  }

  for (const part of parts) {
    // 检查是否是端口范围 (如 100-600)
    if (part.includes("-")) {
      const range = part.split("-").map((p) => p.trim());

      if (range.length !== 2) {
        return `端口范围格式错误: ${part}`;
      }

      const start = parseInt(range[0]);
      const end = parseInt(range[1]);

      if (isNaN(start) || isNaN(end)) {
        return `端口必须是数字: ${part}`;
      }

      if (start < 1 || start > 65535 || end < 1 || end > 65535) {
        return `端口范围必须在 1-65535 之间: ${part}`;
      }

      if (start >= end) {
        return `起始端口必须小于结束端口: ${part}`;
      }
    } else {
      // 单个端口
      const port = parseInt(part);

      if (isNaN(port)) {
        return `端口必须是数字: ${part}`;
      }

      if (port < 1 || port > 65535) {
        return `端口必须在 1-65535 之间: ${part}`;
      }
    }
  }

  return "";
}

/** What is wrong with a server's form, by field. */
export function nodeFormErrors(
  form: NodeForm,
  isEdit: boolean,
): Record<string, string> {
  const newErrors: Record<string, string> = {};

  if (!form.name.trim()) {
    newErrors.name = "请输入服务器名称";
  } else if (form.name.trim().length < 2) {
    newErrors.name = "服务器名称长度至少2位";
  } else if (form.name.trim().length > 50) {
    newErrors.name = "服务器名称长度不能超过50位";
  }

  if (
    (form.renewalCycle && !form.expiryTime) ||
    (!form.renewalCycle && form.expiryTime)
  ) {
    newErrors.expiryTime = "请同时设置续费周期和续费基准时间";
  }

  const v4 = form.serverIpV4.trim();
  const v6 = form.serverIpV6.trim();
  const host = form.serverHost.trim();

  if (!v4 && !v6 && !host) {
    const msg = "请至少填写一个 IPv4/IPv6 地址或域名";

    newErrors.serverIpV4 = msg;
    newErrors.serverIpV6 = msg;
    newErrors.serverHost = msg;
  } else {
    if (v4 && !validateIpv4Literal(v4)) {
      newErrors.serverIpV4 = "请输入有效的IPv4地址";
    }
    if (v6 && !validateIpv6Literal(v6)) {
      newErrors.serverIpV6 = "请输入有效的IPv6地址";
    }
    if (host && !validateHostname(host)) {
      newErrors.serverHost = "请输入有效的域名/主机名";
    } else if (host && (v4 || v6)) {
      newErrors.serverHost =
        "已经填写了 IP，域名不会用到，请只留一种。想让客户端用域名连接，可以在节点的「分享地址」里填写";
    }
  }

  const portProblem = portRangeProblem(form.port);

  if (portProblem) newErrors.port = portProblem;

  if (form.forwardMode === "nftables") {
    if (!form.sshHost.trim()) {
      newErrors.sshHost = "请输入 SSH 主机";
    }
    const sshPort = Number(form.sshPort);

    if (!Number.isInteger(sshPort) || sshPort < 1 || sshPort > 65535) {
      newErrors.sshPort = "SSH 端口必须为 1-65535";
    }
    if (!form.sshUsername.trim()) {
      newErrors.sshUsername = "请输入 SSH 用户名";
    }
    if (form.sshAuthType === "password") {
      if (!isEdit && !form.sshPassword.trim()) {
        newErrors.sshPassword = "请输入 SSH 密码";
      }
    } else if (!isEdit && !form.sshPrivateKey.trim()) {
      newErrors.sshPrivateKey = "请输入 SSH 私钥";
    }
  }

  return newErrors;
}
