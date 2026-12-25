import type { ForwardForm } from "@/pages/nodes/forward/types";

/** What is wrong with a rule's form, by field. */
export function forwardFormErrors(
  form: ForwardForm,
  currentTunnelPortRange: { min: number; max: number } | null,
): Record<string, string> {
  const newErrors: Record<string, string> = {};

  if (!form.name.trim()) {
    newErrors.name = "请输入规则名称";
  } else if (form.name.length < 2 || form.name.length > 50) {
    newErrors.name = "规则名称长度应在2-50个字符之间";
  }

  if (!form.tunnelId) {
    newErrors.tunnelId = "请选择关联隧道";
  }

  if (
    form.inPort !== null &&
    form.inPort !== undefined &&
    form.inPort > 0 &&
    currentTunnelPortRange
  ) {
    if (
      form.inPort < currentTunnelPortRange.min ||
      form.inPort > currentTunnelPortRange.max
    ) {
      newErrors.inPort = `端口 ${currentTunnelPortRange.min}-${currentTunnelPortRange.max} 超出允许范围`;
    }
  }

  if (!form.remoteAddr.trim()) {
    newErrors.remoteAddr = "请输入落地地址";
  } else {
    // 验证地址格式
    const addresses = form.remoteAddr
      .split("\n")
      .map((addr) => addr.trim())
      .filter((addr) => addr);
    const ipv4Pattern =
      /^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?):\d+$/;
    const ipv6FullPattern =
      /^\[((([0-9a-fA-F]{1,4}:){7}([0-9a-fA-F]{1,4}|:))|(([0-9a-fA-F]{1,4}:){6}(:[0-9a-fA-F]{1,4}|((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9a-fA-F]{1,4}:){5}(((:[0-9a-fA-F]{1,4}){1,2})|:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9a-fA-F]{1,4}:){4}(((:[0-9a-fA-F]{1,4}){1,3})|((:[0-9a-fA-F]{1,4})?:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9a-fA-F]{1,4}:){3}(((:[0-9a-fA-F]{1,4}){1,4})|((:[0-9a-fA-F]{1,4}){0,2}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9a-fA-F]{1,4}:){2}(((:[0-9a-fA-F]{1,4}){1,5})|((:[0-9a-fA-F]{1,4}){0,3}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9a-fA-F]{1,4}:){1}(((:[0-9a-fA-F]{1,4}){1,6})|((:[0-9a-fA-F]{1,4}){0,4}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(:(((:[0-9a-fA-F]{1,4}){1,7})|((:[0-9a-fA-F]{1,4}){0,5}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:)))\]:\d+$/;
    const domainPattern =
      /^[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*:\d+$/;

    for (let i = 0; i < addresses.length; i++) {
      const addr = addresses[i];

      if (
        !ipv4Pattern.test(addr) &&
        !ipv6FullPattern.test(addr) &&
        !domainPattern.test(addr)
      ) {
        newErrors.remoteAddr = `第${i + 1}行地址格式错误`;
        break;
      }
    }
  }

  return newErrors;
}
