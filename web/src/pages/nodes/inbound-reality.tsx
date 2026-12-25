import { type InboundForm } from "@/pages/nodes/presets";
import { Input } from "@/shadcn-bridge/heroui/input";

/** REALITY cannot pass on a handshake with certificates this long. */
const UNUSABLE_REALITY_SITE = /(^|\.)microsoft\.com(:\d+)?$/i;

const UNUSABLE_SITE_HINT = "这个网站的证书过长，客户端会连不上，请换一个";

export function InboundReality({
  form,
  set,
}: {
  form: InboundForm;
  set: <K extends keyof InboundForm>(key: K, value: InboundForm[K]) => void;
}) {
  return (
    <div className="space-y-3 rounded-lg border border-divider p-3">
      <p className="text-sm font-medium">Reality</p>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <Input
          description="客户端使用的 SNI，需是支持 TLS1.3 的大站"
          errorMessage={UNUSABLE_SITE_HINT}
          isInvalid={
            !form.realityDest.trim() &&
            UNUSABLE_REALITY_SITE.test(form.sni.trim())
          }
          label="伪装域名"
          value={form.sni}
          variant="bordered"
          onChange={(e) => set("sni", e.target.value)}
        />
        <Input
          description="握手转发到这里，它要支持伪装域名；留空则跟随伪装域名"
          errorMessage={UNUSABLE_SITE_HINT}
          isInvalid={UNUSABLE_REALITY_SITE.test(form.realityDest.trim())}
          label="目标地址 (dest)"
          placeholder={`${form.sni.trim() || "www.example.com"}:443`}
          value={form.realityDest}
          variant="bordered"
          onChange={(e) => set("realityDest", e.target.value)}
        />
      </div>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <Input
          label="私钥"
          placeholder="留空自动生成"
          value={form.realityPrivateKey}
          variant="bordered"
          onChange={(e) => set("realityPrivateKey", e.target.value)}
        />
        <Input
          label="shortId"
          placeholder="留空自动生成，多个用逗号分隔"
          value={form.realityShortIds}
          variant="bordered"
          onChange={(e) => set("realityShortIds", e.target.value)}
        />
      </div>
      {form.kernelType === "xray" && (
        <Input
          description="低于此版本的客户端会被拒绝。Xray 新版默认 26.3.27，会导致 Clash / Mihomo 等客户端连不上，保持 1.0.0 即可兼容所有客户端"
          label="最低客户端版本"
          placeholder="1.0.0"
          value={form.realityMinClientVer}
          variant="bordered"
          onChange={(e) => set("realityMinClientVer", e.target.value)}
        />
      )}
    </div>
  );
}
