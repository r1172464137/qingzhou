import type { KernelApiItem, NodeApiItem } from "@/api/types";

import { OutboundIPSelect } from "@/pages/nodes/outbound-ip-select";
import { type InboundForm } from "@/pages/nodes/presets";
import { Input, Textarea } from "@/shadcn-bridge/heroui/input";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Switch } from "@/shadcn-bridge/heroui/switch";

export function InboundAddresses({
  form,
  set,
  shareV4,
  shareV6,
  installedKernel,
  initial,
  selectedNode,
}: {
  form: InboundForm;
  set: <K extends keyof InboundForm>(key: K, value: InboundForm[K]) => void;
  shareV4: string;
  shareV6: string;
  installedKernel: KernelApiItem | undefined;
  initial: InboundForm;
  selectedNode: NodeApiItem | undefined;
}) {
  return (
    <div className="space-y-3 border-t border-divider pt-4">
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <Input
          description="默认 :: 监听所有地址；127.0.0.1 仅本机（配合隧道中转）"
          label="监听地址"
          value={form.listen}
          variant="bordered"
          onChange={(e) => set("listen", e.target.value)}
        />
        <div className="space-y-2">
          <Select
            disabledKeys={[
              ...(shareV4 ? [] : ["ipv4"]),
              ...(shareV6 ? [] : ["ipv6"]),
            ]}
            label="分享地址"
            selectedKeys={[form.shareAddressMode]}
            onSelectionChange={(keys) =>
              set(
                "shareAddressMode",
                String(
                  Array.from(keys)[0] ?? "auto",
                ) as InboundForm["shareAddressMode"],
              )
            }
          >
            <SelectItem key="auto" textValue="自动（服务器默认地址）">
              自动（服务器默认地址）
            </SelectItem>
            <SelectItem
              key="ipv4"
              textValue={`服务器 IPv4${shareV4 ? ` · ${shareV4}` : "（未设置）"}`}
            >
              服务器 IPv4
              {shareV4 ? ` · ${shareV4}` : "（未设置）"}
            </SelectItem>
            <SelectItem
              key="ipv6"
              textValue={`服务器 IPv6${shareV6 ? ` · ${shareV6}` : "（未设置）"}`}
            >
              服务器 IPv6
              {shareV6 ? ` · ${shareV6}` : "（未设置）"}
            </SelectItem>
            <SelectItem key="custom" textValue="自定义域名 / IP">
              自定义域名 / IP
            </SelectItem>
          </Select>
          {form.shareAddressMode === "custom" && (
            <Input
              aria-label="自定义分享地址"
              placeholder="域名或 IP，不含端口"
              value={form.shareHost}
              variant="bordered"
              onChange={(e) => set("shareHost", e.target.value)}
            />
          )}
          <p className="text-xs text-default-500">
            决定分享和订阅中的入口地址，与出站策略独立。IPv4 / IPv6
            随服务器设置更新；监听地址需支持对应类型。
          </p>
        </div>
      </div>
      <OutboundIPSelect
        kernelType={form.kernelType}
        kernelVersion={installedKernel?.installedVersion}
        value={form.outboundIpStrategy}
        onChange={(value) => set("outboundIpStrategy", value)}
      />
      <div className="space-y-3 rounded-lg border border-divider p-3">
        <p className="text-sm font-medium">中转相关</p>
        <div className="flex items-start gap-2">
          <Switch
            isDisabled={form.acceptProxyProtocol}
            isSelected={form.relayOnly || form.acceptProxyProtocol}
            size="sm"
            onValueChange={(v) => set("relayOnly", v)}
          />
          <div>
            <p className="text-sm">仅通过中转提供</p>
            <p className="text-xs text-default-500">
              订阅和分享中不再给出这个节点的直连地址
            </p>
          </div>
        </div>
        <div className="flex items-start gap-2">
          <Switch
            isDisabled={form.kernelType !== "xray" && !form.acceptProxyProtocol}
            isSelected={form.acceptProxyProtocol}
            size="sm"
            onValueChange={(v) => {
              set("acceptProxyProtocol", v);
              // Saved with it, the node became relay only.
              if (!v && initial.acceptProxyProtocol) {
                set("relayOnly", false);
              }
            }}
          />
          <div>
            <p className="text-sm">获取真实客户端 IP（PROXY protocol）</p>
            <p className="text-xs text-default-500">
              {form.kernelType === "xray"
                ? "中转转发会附带客户端地址，节点的内核日志可见真实 IP。开启后直连将无法使用，自动变为仅中转"
                : "目前只有 Xray 内核支持"}
            </p>
          </div>
        </div>
        <div className="flex items-start gap-2">
          <Switch
            isDisabled={!!selectedNode?.nftError && !form.relayWhitelist}
            isSelected={form.relayWhitelist}
            size="sm"
            onValueChange={(v) => set("relayWhitelist", v)}
          />
          <div>
            <p className="text-sm">仅允许中转机访问（防火墙白名单）</p>
            <p className="text-xs text-default-500">
              只放行已对接中转的入口服务器 IP
              和本机，其他来源访问该端口一律丢弃；需要服务器安装 nftables
            </p>
            {selectedNode?.nftError ? (
              <p className="text-xs text-danger mt-0.5">
                该服务器无法使用：{selectedNode.nftError}
                {form.relayWhitelist ? "。请关闭后再保存" : ""}
              </p>
            ) : null}
          </div>
        </div>
        {form.relayWhitelist && (
          <Input
            description="中转机出口 IP 与服务器地址不同时，在此补充；支持 IP 和网段，逗号分隔"
            label="额外放行"
            placeholder="203.0.113.9, 10.0.0.0/8"
            value={form.whitelistExtra}
            variant="bordered"
            onChange={(e) => set("whitelistExtra", e.target.value)}
          />
        )}
      </div>
      <Input
        label="备注"
        value={form.remark}
        variant="bordered"
        onChange={(e) => set("remark", e.target.value)}
      />
      <Textarea
        description="内核原生字段，深度合并到该入站配置中（例如 sniffing、sockopt）"
        label="高级配置 (JSON)"
        minRows={3}
        placeholder='{"streamSettings":{"sockopt":{"tcpFastOpen":true}}}'
        value={form.extra}
        variant="bordered"
        onChange={(e) => set("extra", e.target.value)}
      />
    </div>
  );
}
