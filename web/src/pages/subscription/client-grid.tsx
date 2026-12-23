import { Copy } from "lucide-react";

import { copyText } from "@/pages/inbound/share";
import { SUB_CLIENTS } from "@/pages/subscription/clients";

function clientMonogram(label: string): string {
  const letters = label
    .replace(/[^A-Za-z0-9]/g, "")
    .slice(0, 2)
    .toUpperCase();

  return letters || label.slice(0, 1);
}

/**
 * One tile per client: pressing it opens the app's own import (or copies
 * the link where the app has none), the button on its right copies the
 * link. With routing rules, clients that take a full configuration get it.
 */
export function SubClientGrid({
  link,
  name,
  rules,
  configClients = [],
}: {
  /** The subscription link for a ?format= value ("" for auto). */
  link: (format: string) => string;
  name: string;
  rules: boolean;
  /** Clients rendered from a template: they get a full configuration too. */
  configClients?: string[];
}) {
  return (
    <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 md:grid-cols-3">
      {SUB_CLIENTS.map((c) => {
        const url = link(c.format);
        const isConfig =
          c.configImportURL !== undefined &&
          (rules || configClients.includes(c.key));
        const importURL = isConfig ? (c.configImportURL ?? null) : c.importURL;
        const open = () => {
          if (importURL) {
            window.location.href = importURL(url, name);
          } else {
            copyText(
              url,
              isConfig
                ? `${c.label}配置链接已复制，在 App 的配置里从 URL 下载`
                : `${c.label}订阅已复制`,
            );
          }
        };

        return (
          <div
            key={c.key}
            className="group relative flex items-center rounded-[11px] border border-border bg-content1 transition-all hover:-translate-y-0.5 hover:border-primary/35 hover:bg-primary/5"
          >
            <button
              className="flex min-w-0 flex-1 items-center gap-3 px-3 py-2.5 pr-9 text-left"
              title={
                importURL
                  ? `导入到 ${c.label}`
                  : isConfig
                    ? `复制 ${c.label} 配置链接`
                    : "复制通用订阅"
              }
              type="button"
              onClick={open}
            >
              <span className="grid size-8 shrink-0 place-items-center rounded-[9px] border border-divider bg-default-50 font-mono text-xs font-bold text-primary">
                {clientMonogram(c.label)}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-semibold text-foreground">
                  {c.label}
                </span>
                <span className="block truncate text-[11.5px] text-default-400">
                  {importURL ? "点击一键导入" : "点击复制链接"}
                </span>
              </span>
            </button>
            <button
              aria-label={`复制 ${c.label} 订阅链接`}
              className="absolute right-2 top-1/2 grid size-7 -translate-y-1/2 place-items-center rounded-lg text-default-400 transition-colors hover:bg-default-100 hover:text-foreground"
              title={`复制 ${c.label} 订阅链接`}
              type="button"
              onClick={() => copyText(url, `${c.label} 订阅已复制`)}
            >
              <Copy className="size-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
