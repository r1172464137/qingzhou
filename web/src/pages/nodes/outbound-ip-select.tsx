import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";

/** Xray that settles on one address before it connects: 26.5.3 to 26.9.8. */
function picksOneAddress(version: string): string | undefined {
  const [text, major, minor, patch] =
    version.match(/(\d+)\.(\d+)\.(\d+)/) ?? [];
  const n = +major * 10_000 + +minor * 100 + +patch;

  return n >= 260_503 && n < 260_909 ? text : undefined;
}

export function OutboundIPSelect({
  value,
  kernelType,
  kernelVersion = "",
  onChange,
}: {
  value: "auto" | "ipv4_only" | "ipv6_only" | "prefer_ipv4" | "prefer_ipv6";
  kernelType: string;
  /** What the server runs, as its kernel names itself. */
  kernelVersion?: string;
  onChange: (
    value: "auto" | "ipv4_only" | "ipv6_only" | "prefer_ipv4" | "prefer_ipv6",
  ) => void;
}) {
  const supported = kernelType === "xray" || kernelType === "singbox";
  const slow = kernelType === "xray" && picksOneAddress(kernelVersion);

  return (
    <Select
      description={
        supported
          ? value.startsWith("prefer_") && slow
            ? `这台服务器的 Xray ${slow} 会先选定一个地址再连接，所选类型连不上时很久才换到另一类型，或者直接失败。把内核更换到 26.9.9 或更新的版本后，约 250ms 就会切换。`
            : value.startsWith("prefer_")
              ? "优先尝试所选 IP；域名无对应记录或 TCP 连接失败时回退到另一类型（约 250ms 启动备用尝试）。UDP 优先选择解析地址，远端静默不回包时无法可靠自动切换。链式代理的最终出口由目标服务器决定。"
              : "入站地址不变；仅 IPv4 / IPv6 时只解析和连接所选 IP 类型，并拒绝另一类型的目标。仅 IPv6 需要服务器具备 IPv6 连通性。链式代理的最终出口由目标服务器决定。"
          : "此策略需要 Xray 或 sing-box 内核"
      }
      isDisabled={!supported}
      label="出站 IP 策略"
      selectedKeys={[value]}
      variant="bordered"
      onSelectionChange={(keys) =>
        onChange(
          keys.has("prefer_ipv4")
            ? "prefer_ipv4"
            : keys.has("prefer_ipv6")
              ? "prefer_ipv6"
              : keys.has("ipv6_only")
                ? "ipv6_only"
                : keys.has("ipv4_only")
                  ? "ipv4_only"
                  : "auto",
        )
      }
    >
      <SelectItem key="auto">自动（IPv4 / IPv6）</SelectItem>
      <SelectItem key="ipv4_only">仅 IPv4 出站</SelectItem>
      <SelectItem key="ipv6_only">仅 IPv6 出站</SelectItem>
      <SelectItem key="prefer_ipv4">优先 IPv4（失败回退 IPv6）</SelectItem>
      <SelectItem key="prefer_ipv6">优先 IPv6（失败回退 IPv4）</SelectItem>
    </Select>
  );
}
