import type {
  KernelApiItem,
  KernelCapabilitiesApiData,
  KernelInfo,
  KernelTransportCap,
  NodeApiItem,
} from "@/api/types";
import type { Dispatch, SetStateAction } from "react";

import { InboundAddresses } from "@/pages/nodes/inbound-addresses";
import { InboundReality } from "@/pages/nodes/inbound-reality";
import {
  passwordProtocols,
  PROTOCOL_LABELS,
  SECURITY_LABELS,
  TRANSPORT_LABELS,
  usernameProtocols,
  uuidProtocols,
  visionAllowed,
  vlessEncAllowed,
  type InboundForm,
} from "@/pages/nodes/presets";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Switch } from "@/shadcn-bridge/heroui/switch";

const XHTTP_MODES = ["auto", "packet-up", "stream-up", "stream-one"];

export function InboundAdvanced({
  form,
  changeProtocol,
  kernelInfo,
  transports,
  changeTransport,
  securities,
  changeSecurity,
  set,
  setForm,
  caps,
  defaultSnellVersion,
  shareV4,
  shareV6,
  installedKernel,
  initial,
  selectedNode,
}: {
  form: InboundForm;
  changeProtocol: (protocol: string) => void;
  kernelInfo: KernelInfo | undefined;
  transports: KernelTransportCap[];
  changeTransport: (transportType: string) => void;
  securities: string[];
  changeSecurity: (securityType: string) => void;
  set: <K extends keyof InboundForm>(key: K, value: InboundForm[K]) => void;
  setForm: Dispatch<SetStateAction<InboundForm>>;
  caps: KernelCapabilitiesApiData | null;
  defaultSnellVersion: string;
  shareV4: string;
  shareV6: string;
  installedKernel: KernelApiItem | undefined;
  initial: InboundForm;
  selectedNode: NodeApiItem | undefined;
}) {
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <Select
          label="协议"
          selectedKeys={[form.protocol]}
          onSelectionChange={(keys) =>
            changeProtocol(String(Array.from(keys)[0] ?? "vless"))
          }
        >
          {(kernelInfo?.protocols ?? []).map((p) => (
            <SelectItem
              key={p.protocol}
              textValue={PROTOCOL_LABELS[p.protocol] ?? p.protocol}
            >
              {PROTOCOL_LABELS[p.protocol] ?? p.protocol}
            </SelectItem>
          ))}
        </Select>
        <Select
          isDisabled={transports.length <= 1}
          label="传输"
          selectedKeys={[form.transportType]}
          onSelectionChange={(keys) =>
            changeTransport(String(Array.from(keys)[0] ?? "tcp"))
          }
        >
          {transports.map((t) => (
            <SelectItem
              key={t.type}
              textValue={TRANSPORT_LABELS[t.type] ?? t.type}
            >
              {TRANSPORT_LABELS[t.type] ?? t.type}
            </SelectItem>
          ))}
        </Select>
        <Select
          isDisabled={securities.length <= 1}
          label="安全"
          selectedKeys={[form.securityType]}
          onSelectionChange={(keys) =>
            changeSecurity(String(Array.from(keys)[0] ?? "none"))
          }
        >
          {securities.map((s) => (
            <SelectItem key={s} textValue={SECURITY_LABELS[s] ?? s}>
              {SECURITY_LABELS[s] ?? s}
            </SelectItem>
          ))}
        </Select>
      </div>

      {uuidProtocols.includes(form.protocol) && (
        <Input
          label="UUID"
          placeholder="留空自动生成"
          value={form.uuid}
          variant="bordered"
          onChange={(e) => set("uuid", e.target.value)}
        />
      )}
      {vlessEncAllowed(form) && (
        <div className="flex items-start gap-2">
          <Switch
            isSelected={form.vlessEnc}
            size="sm"
            onValueChange={(v) => set("vlessEnc", v)}
          />
          <div>
            <p className="text-sm">VLESS Encryption（抗量子加密）</p>
            <p className="text-xs text-default-500">
              不用证书也能防探测，密钥自动生成。客户端需要 Xray 25.9+（v2rayN
              等）或 Mihomo；sing-box、Surge 等客户端的订阅里会略过它
            </p>
          </div>
        </div>
      )}
      {visionAllowed(form) && (
        <div className="flex items-center gap-2">
          <Switch
            isSelected={form.flowVision}
            size="sm"
            onValueChange={(v) => set("flowVision", v)}
          />
          <span className="text-sm">启用 XTLS Vision 流控</span>
        </div>
      )}
      {form.protocol === "shadowsocks" && (
        <Select
          label="加密方式"
          selectedKeys={[form.method]}
          onSelectionChange={(keys) =>
            setForm((prev) => ({
              ...prev,
              method: String(Array.from(keys)[0] ?? prev.method),
              password: "",
            }))
          }
        >
          {(caps?.ssMethods ?? []).map((m) => (
            <SelectItem key={m} textValue={m}>
              {m}
            </SelectItem>
          ))}
        </Select>
      )}
      {usernameProtocols.includes(form.protocol) && (
        <Input
          label="用户名"
          placeholder="留空自动生成"
          value={form.username}
          variant="bordered"
          onChange={(e) => set("username", e.target.value)}
        />
      )}
      {passwordProtocols.includes(form.protocol) && (
        <Input
          description={
            form.protocol === "shadowsocks" && form.method.startsWith("2022-")
              ? "SS2022 需要 base64 密钥，建议留空自动生成"
              : undefined
          }
          label={form.protocol === "snell" ? "PSK" : "密码"}
          placeholder="留空自动生成"
          value={form.password}
          variant="bordered"
          onChange={(e) => set("password", e.target.value)}
        />
      )}

      {form.protocol === "snell" && (
        <Select
          description={
            form.kernelType === "singbox"
              ? "客户端使用的协议版本；sing-box 内置 Snell 需要 1.14 及以上，v6 的 PSK 至少 12 位"
              : "客户端使用的协议版本，要和服务器上的 Snell 一致：v4 / v5 用 5.x（也可 4.x 跑 v4），v6 用 6.0.0（只接受 v6 客户端）"
          }
          label="Snell 版本"
          selectedKeys={[form.snellVersion || defaultSnellVersion]}
          onSelectionChange={(keys) =>
            set("snellVersion", String(Array.from(keys)[0] ?? "5"))
          }
        >
          {["6", "5", "4"].map((v) => (
            <SelectItem key={v} textValue={`v${v}`}>
              {`v${v}`}
            </SelectItem>
          ))}
        </Select>
      )}
      {form.protocol === "snell" && form.snellVersion === "6" && (
        <Select
          description="客户端要选同样的模式；unshaped 不做流量整形，更快但更容易被识别"
          label="流量整形"
          selectedKeys={[form.snellMode || "default"]}
          onSelectionChange={(keys) => {
            const v = String(Array.from(keys)[0] ?? "default");

            set("snellMode", v === "default" ? "" : v);
          }}
        >
          <SelectItem key="default" textValue="默认">
            默认
          </SelectItem>
          <SelectItem key="unshaped" textValue="unshaped">
            unshaped
          </SelectItem>
        </Select>
      )}
      {form.protocol === "wireguard" && (
        <div className="space-y-2">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Input
              description="服务端用同一网段的 .1"
              label="客户端地址"
              placeholder="10.66.66.2"
              value={form.wgPeerAddress}
              variant="bordered"
              onChange={(e) => set("wgPeerAddress", e.target.value)}
            />
            <Input
              label="MTU"
              placeholder="1420"
              value={form.wgMtu}
              variant="bordered"
              onChange={(e) => set("wgMtu", e.target.value)}
            />
          </div>
          <p className="text-xs text-default-500">
            密钥自动生成，所有人共用一份客户端配置（在“分享”里）；需要更换时用“换密钥”
          </p>
        </div>
      )}
      {form.protocol === "hysteria2" && (
        <Input
          description="非客户端访问时返回此网站内容，留空不伪装"
          label="伪装网站（可选）"
          placeholder="https://www.bing.com"
          value={form.masquerade}
          variant="bordered"
          onChange={(e) => set("masquerade", e.target.value)}
        />
      )}
      {form.protocol === "hysteria2" && (
        <Input
          description="客户端在这段 UDP 端口间随机切换，缓解运营商对单端口 UDP 的限速；服务器上由 nftables 转到入站端口。经中转连接时不跳跃"
          label="端口跳跃（可选）"
          placeholder="例如 20000-30000"
          value={form.portHopping}
          variant="bordered"
          onChange={(e) => set("portHopping", e.target.value)}
        />
      )}

      {(form.transportType === "ws" || form.transportType === "xhttp") && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <Input
            label="路径"
            placeholder="留空随机"
            value={form.path}
            variant="bordered"
            onChange={(e) => set("path", e.target.value)}
          />
          <Input
            label="Host（可选）"
            value={form.host}
            variant="bordered"
            onChange={(e) => set("host", e.target.value)}
          />
        </div>
      )}
      {form.transportType === "xhttp" && (
        <Select
          label="XHTTP 模式"
          selectedKeys={[form.xhttpMode]}
          onSelectionChange={(keys) =>
            set("xhttpMode", String(Array.from(keys)[0] ?? "auto"))
          }
        >
          {XHTTP_MODES.map((m) => (
            <SelectItem key={m} textValue={m}>
              {m}
            </SelectItem>
          ))}
        </Select>
      )}
      {form.transportType === "grpc" && (
        <Input
          label="gRPC serviceName"
          placeholder="grpc"
          value={form.serviceName}
          variant="bordered"
          onChange={(e) => set("serviceName", e.target.value)}
        />
      )}

      {form.securityType === "reality" && (
        <InboundReality form={form} set={set} />
      )}

      {form.securityType === "shadowtls" && (
        <div className="space-y-3 rounded-lg border border-divider p-3">
          <p className="text-sm font-medium">ShadowTLS v3</p>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <Input
              description="握手转发到该网站的 443 端口，需支持 TLS1.3"
              label="伪装网站"
              value={form.sni}
              variant="bordered"
              onChange={(e) => set("sni", e.target.value)}
            />
            <Input
              label="ShadowTLS 密码"
              placeholder="留空自动生成"
              value={form.shadowTlsPassword}
              variant="bordered"
              onChange={(e) => set("shadowTlsPassword", e.target.value)}
            />
          </div>
        </div>
      )}

      <InboundAddresses
        form={form}
        initial={initial}
        installedKernel={installedKernel}
        selectedNode={selectedNode}
        set={set}
        shareV4={shareV4}
        shareV6={shareV6}
      />
    </div>
  );
}
