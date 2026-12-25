import type { Dispatch, SetStateAction } from "react";

import {
  ACME_DNS_LABELS,
  CERT_MODE_LABELS,
  sniOptionalProtocols,
  type InboundForm,
} from "@/pages/nodes/presets";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";

export function InboundTls({
  form,
  certMode,
  set,
  certModes,
  setForm,
}: {
  form: InboundForm;
  certMode: string;
  set: <K extends keyof InboundForm>(key: K, value: InboundForm[K]) => void;
  certModes: string[];
  setForm: Dispatch<SetStateAction<InboundForm>>;
}) {
  return (
    <div className="space-y-3 rounded-lg border border-divider p-3">
      <p className="text-sm font-medium">TLS</p>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <Input
          label="域名 (SNI)"
          placeholder={
            sniOptionalProtocols.includes(form.protocol) && certMode === "self"
              ? "留空使用 www.bing.com（自签）"
              : "node.example.com"
          }
          value={form.sni}
          variant="bordered"
          onChange={(e) => set("sni", e.target.value)}
        />
        <Select
          label="证书"
          selectedKeys={[certMode]}
          onSelectionChange={(keys) =>
            set("certMode", String(Array.from(keys)[0] ?? certMode))
          }
        >
          {certModes.map((m) => (
            <SelectItem key={m} textValue={CERT_MODE_LABELS[m] ?? m}>
              {CERT_MODE_LABELS[m] ?? m}
            </SelectItem>
          ))}
        </Select>
      </div>
      {certMode === "acme" && (
        <div className="space-y-3">
          <p className="text-xs text-default-500">
            由 sing-box 向 Let&apos;s Encrypt
            申请并自动续期，域名需要解析到该服务器。 HTTP 验证要求服务器 80
            端口可从公网访问；用 DNS 验证则不需要。
          </p>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <Input
              label="邮箱（可选）"
              placeholder="用于证书到期提醒"
              value={form.acmeEmail}
              variant="bordered"
              onChange={(e) => set("acmeEmail", e.target.value)}
            />
            <Select
              label="验证方式"
              selectedKeys={[form.acmeDns || "http"]}
              onSelectionChange={(keys) => {
                const v = String(Array.from(keys)[0] ?? "http");

                setForm((prev) => ({
                  ...prev,
                  acmeDns: v === "http" ? "" : v,
                  acmeDnsKey: "",
                  acmeDnsSecret: "",
                  acmeDnsSet: false,
                }));
              }}
            >
              {Object.entries(ACME_DNS_LABELS).map(([k, label]) => (
                <SelectItem key={k || "http"} textValue={label}>
                  {label}
                </SelectItem>
              ))}
            </Select>
          </div>
          {form.acmeDns && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label={
                  form.acmeDns === "cloudflare" ? "API Token" : "AccessKey ID"
                }
                placeholder={form.acmeDnsSet ? "已保存，留空不修改" : undefined}
                type="password"
                value={form.acmeDnsKey}
                variant="bordered"
                onChange={(e) => set("acmeDnsKey", e.target.value)}
              />
              {form.acmeDns === "alidns" && (
                <Input
                  label="AccessKey Secret"
                  placeholder={
                    form.acmeDnsSet ? "已保存，留空不修改" : undefined
                  }
                  type="password"
                  value={form.acmeDnsSecret}
                  variant="bordered"
                  onChange={(e) => set("acmeDnsSecret", e.target.value)}
                />
              )}
            </div>
          )}
        </div>
      )}
      {certMode === "file" && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <Input
            label="证书路径"
            placeholder="/etc/ssl/fullchain.pem"
            value={form.certFile}
            variant="bordered"
            onChange={(e) => set("certFile", e.target.value)}
          />
          <Input
            label="私钥路径"
            placeholder="/etc/ssl/privkey.pem"
            value={form.keyFile}
            variant="bordered"
            onChange={(e) => set("keyFile", e.target.value)}
          />
        </div>
      )}
      {form.protocol !== "hysteria2" && form.protocol !== "tuic" && (
        <Input
          label="ALPN（可选）"
          placeholder="h2,http/1.1"
          value={form.alpn}
          variant="bordered"
          onChange={(e) => set("alpn", e.target.value)}
        />
      )}
    </div>
  );
}
