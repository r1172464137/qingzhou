import type { SplitCategory, SplitRule } from "@/api/types";
import type { TargetPreview } from "@/api/routing-policies";

import { useEffect, useRef, useState } from "react";
import { FilePenLine, Search } from "lucide-react";

import { parseTargets } from "@/api/routing-policies";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

const localNetworks = [
  "10.0.0.0/8",
  "172.16.0.0/12",
  "192.168.0.0/16",
  "127.0.0.0/8",
  "169.254.0.0/16",
  "fc00::/7",
  "fe80::/10",
  "::1/128",
];
const privateSnapshot = [
  "0.0.0.0/8",
  "10.0.0.0/8",
  "100.64.0.0/10",
  "127.0.0.0/8",
  "169.254.0.0/16",
  "172.16.0.0/12",
  "192.0.0.0/24",
  "192.0.2.0/24",
  "192.88.99.0/24",
  "192.168.0.0/16",
  "198.18.0.0/15",
  "198.51.100.0/24",
  "203.0.113.0/24",
  "224.0.0.0/3",
  "::/127",
  "fc00::/7",
  "fe80::/10",
  "ff00::/8",
];
const suggestions = [
  "geosite:geolocation-!cn",
  "geosite:google@cn",
  "geosite:github",
  "geosite:microsoft",
  "geosite:apple",
  "geosite:icloud",
  "geosite:category-ai-!cn",
  "geosite:category-social-media-!cn",
  "geosite:cloudflare",
  "geosite:steam",
  "geosite:discord",
  "geosite:twitter",
  "geosite:reddit",
  "geosite:amazon",
  "geosite:bytedance",
  "geosite:bilibili",
  "geosite:baidu",
  "geoip:private",
  "geoip:cn",
  "geoip:telegram",
  "geoip:cloudflare",
  "geoip:us",
  "geoip:jp",
  "geoip:hk",
  "geoip:sg",
  "geoip:tw",
];
const examples = [
  "domain:example.com",
  "full:api.example.com",
  "keyword:video",
  "geosite:geolocation-!cn",
  "geoip:cn",
  "2001:db8::/32",
  String.raw`regexp:^img[0-9]{1,3}\.example\.com$`,
];

export const policyModal =
  "!w-[calc(100%-24px)] !mx-auto sm:!w-full !max-h-[92dvh] overflow-hidden max-sm:[&>div]:!p-4 max-sm:[&>div]:!gap-3";
export const policyField =
  "w-full min-w-0 rounded-lg border border-divider bg-content1 px-3 py-2 text-base text-foreground outline-none placeholder:text-default-400 focus:border-primary focus:ring-2 focus:ring-primary/10 sm:text-sm";
export const choiceStyle = (picked: boolean) =>
  `min-h-8 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors ${picked ? "border-primary/40 bg-primary/10 text-primary" : "border-divider bg-content1 text-default-600 hover:border-primary/40"}`;

const categoryLines = (c: SplitCategory) => [
  ...(c.geosite ?? []).map((v) => "geosite:" + v),
  ...(c.geoip ?? []).map((v) => "geoip:" + v),
];

export function ruleLines(rule: SplitRule, categories: SplitCategory[]) {
  return [
    ...categories
      .filter((c) => rule.categories?.includes(c.key))
      .flatMap(categoryLines),
    ...(rule.geosite ?? []).map((v) => "geosite:" + v),
    ...(rule.geoip ?? []).map((v) => "geoip:" + v),
    ...(rule.domains ?? []).map((v) => "domain:" + v),
    ...(rule.fullDomains ?? []).map((v) => "full:" + v),
    ...(rule.keywords ?? []).map((v) => "keyword:" + v),
    ...(rule.regexps ?? []).map((v) => "regexp:" + v),
    ...(rule.ips ?? []),
  ];
}

interface ParsedInput {
  text: string;
  keyword: boolean;
  preview?: TargetPreview;
  error?: string;
}

export function useTargetPreview(text: string, keyword = false) {
  const [parsed, setParsed] = useState<ParsedInput>();

  useEffect(() => {
    if (!text.trim()) return;
    const timeout = window.setTimeout(async () => {
      const result = await parseTargets(text, keyword);

      if (!current) return;
      setParsed(
        result.code === 0
          ? { text, keyword, preview: result.data }
          : { text, keyword, error: result.msg || "读取目标失败" },
      );
    }, 210);
    let current = true;

    return () => {
      current = false;
      window.clearTimeout(timeout);
    };
  }, [text, keyword]);
  if (!text.trim())
    return {
      preview: {
        targets: {},
        lines: [],
        errors: [],
        changes: [],
        count: 0,
      } as TargetPreview,
      pending: false,
    };
  if (parsed?.text !== text || parsed.keyword !== keyword)
    return { pending: true };

  return { preview: parsed.preview, error: parsed.error, pending: false };
}

function ParseResult({
  parsed,
  confirmed,
  onConfirm,
}: {
  parsed: ReturnType<typeof useTargetPreview>;
  confirmed: boolean;
  onConfirm: (value: boolean) => void;
}) {
  if (parsed.pending)
    return <p className="text-xs text-default-500">正在检查目标…</p>;
  if (parsed.error)
    return (
      <p className="text-sm text-danger" role="alert">
        {parsed.error}
      </p>
    );
  const preview = parsed.preview;

  if (!preview) return null;

  return (
    <>
      {preview.errors.length > 0 && (
        <div
          className="max-h-36 space-y-1 overflow-y-auto rounded-lg bg-danger/10 p-3 text-xs leading-5 text-danger"
          role="alert"
        >
          {preview.errors.map((error, i) => (
            <p key={i} className="break-all">
              {error}
            </p>
          ))}
        </div>
      )}
      {preview.changes.length > 0 && (
        <div className="space-y-2 rounded-lg border border-warning/40 p-3 text-xs leading-5">
          <strong>请核对以下改动</strong>
          <div className="max-h-32 overflow-y-auto break-all font-mono">
            {preview.changes.map((change, i) => (
              <p key={i}>{change}</p>
            ))}
          </div>
          <Checkbox isSelected={confirmed} onValueChange={onConfirm}>
            确认按右侧的地址匹配
          </Checkbox>
        </div>
      )}
      {!!preview.targets.keywords?.length && (
        <p className="text-xs leading-5 text-warning-700">
          关键词会匹配域名中的任意位置，例如 ai 也会匹配 mail.example。
        </p>
      )}
      {preview.targets.geosite?.some((site) => site.includes("@!")) && (
        <p className="text-xs leading-5 text-warning-700">
          Xray 不支持用 @! 排除属性。若使用同名的 sing-box 规则集，请限定入口。
        </p>
      )}
      {preview.targets.geoip?.includes("private") && (
        <p className="text-xs leading-5 text-default-500">
          geoip:private 跟随 Xray 数据库。可限制为 Xray
          入口，或在批量编辑中展开固定网段。
        </p>
      )}
    </>
  );
}

function BatchTargets({
  initial,
  categories,
  onApply,
  onClose,
}: {
  initial: string;
  categories: SplitCategory[];
  onApply: (text: string) => void;
  onClose: () => void;
}) {
  const [text, setText] = useState(initial);
  const [keyword, setKeyword] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [search, setSearch] = useState("");
  const [showSnapshot, setShowSnapshot] = useState(false);
  const parsed = useTargetPreview(text, keyword);
  const preview = parsed.preview;
  const field = useRef<HTMLTextAreaElement>(null);
  const catalog = Array.from(
    new Set([...categories.flatMap(categoryLines), ...suggestions]),
  );
  const result = catalog.filter((t) =>
    (
      t +
      " " +
      (categories.find((c) => categoryLines(c).includes(t))?.label ?? "")
    )
      .toLowerCase()
      .includes(search.trim().toLowerCase()),
  );
  const update = (value: string) => {
    setConfirmed(false);
    setText(value);
  };
  const insert = (line: string) => {
    update([text.trim(), line].filter(Boolean).join("\n"));
    field.current?.focus();
  };
  const ready =
    preview &&
    preview.errors.length === 0 &&
    (!preview.changes.length || confirmed);

  return (
    <Modal
      isOpen
      classNames={{ base: policyModal }}
      isDismissable={false}
      scrollBehavior="inside"
      size="lg"
      onOpenChange={(open) => !open && onClose()}
    >
      <ModalContent>
        <ModalHeader>批量编辑目标</ModalHeader>
        <ModalBody>
          <div className="space-y-2">
            <textarea
              ref={field}
              aria-label="批量目标"
              className={policyField + " min-h-36 font-mono leading-6"}
              placeholder={
                "geosite:google\nfull:api.example.com\n2001:db8::/32"
              }
              spellCheck={false}
              value={text}
              onChange={(e) => update(e.target.value)}
            />
            <p className="text-xs leading-5 text-default-500">
              域名默认包含子域名。逗号、空格或换行分隔，正则表达式独占一行。
            </p>
            <Checkbox
              isSelected={keyword}
              onValueChange={(value) => {
                setKeyword(value);
                setConfirmed(false);
              }}
            >
              本次将无前缀的域名按关键词导入
            </Checkbox>
          </div>
          <ParseResult
            confirmed={confirmed}
            parsed={parsed}
            onConfirm={setConfirmed}
          />
          {preview?.targets.geoip?.includes("private") && (
            <div className="space-y-2 rounded-xl border border-divider p-3">
              <button
                aria-expanded={showSnapshot}
                className="text-sm font-medium text-primary"
                type="button"
                onClick={() => setShowSnapshot(!showSnapshot)}
              >
                查看 V2Fly 的 18 段固定地址
              </button>
              {showSnapshot && (
                <>
                  <p className="text-xs leading-5 text-default-500">
                    版本 29cda5e · 展开后所有适用入口都使用以下地址，占用 18
                    个匹配项，不再随规则库更新。
                  </p>
                  <div className="grid grid-cols-2 gap-y-1 break-all font-mono text-xs sm:grid-cols-3">
                    {privateSnapshot.map((v) => (
                      <span key={v}>{v}</span>
                    ))}
                  </div>
                  <Button
                    color="primary"
                    isDisabled={!ready}
                    size="sm"
                    onPress={() =>
                      update(
                        preview.lines
                          .flatMap((v) =>
                            v === "geoip:private" ? privateSnapshot : [v],
                          )
                          .join("\n"),
                      )
                    }
                  >
                    确认替换 geoip:private
                  </Button>
                </>
              )}
            </div>
          )}
          <details className="rounded-xl border border-divider p-3">
            <summary className="cursor-pointer text-sm font-medium">
              查找常用分类
            </summary>
            <div className="relative my-3">
              <Search
                className="absolute left-2.5 top-3 text-default-400"
                size={16}
              />
              <input
                aria-label="搜索分类"
                className={policyField + " pl-9"}
                placeholder="搜索名称或分类标签"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
            <div className="flex max-h-36 flex-wrap gap-1.5 overflow-y-auto">
              {result.map((v) => (
                <button
                  key={v}
                  className={
                    choiceStyle(!!preview?.lines.includes(v)) +
                    " max-w-full break-all font-mono"
                  }
                  type="button"
                  onClick={() => insert(v)}
                >
                  {v}
                </button>
              ))}
            </div>
            <p className="mt-2 text-xs text-default-500">
              也可直接输入其他分类，保存启用规则时由服务器核实。
            </p>
          </details>
          <details className="text-sm">
            <summary className="cursor-pointer font-medium">插入示例</summary>
            <div className="mt-2 flex flex-wrap gap-1.5">
              {examples.map((v) => (
                <button
                  key={v}
                  className={
                    choiceStyle(false) +
                    " max-w-full break-all text-left font-mono"
                  }
                  type="button"
                  onClick={() => insert(v)}
                >
                  {v}
                </button>
              ))}
            </div>
          </details>
          {preview && (
            <div className="rounded-xl bg-default-50 p-3">
              <p className="mb-2 text-sm font-medium">
                应用后 · {preview.lines.length} 个目标
              </p>
              <div className="max-h-40 overflow-y-auto break-all font-mono text-xs leading-5">
                {preview.lines.map((line) => (
                  <p key={line}>{line}</p>
                ))}
              </div>
              <p className="mt-2 text-xs text-default-500">
                占 {preview.count} 个自定义匹配项。只更改目标，保留 BT
                下载和其他条件。
              </p>
            </div>
          )}
        </ModalBody>
        <ModalFooter>
          <Button variant="light" onPress={onClose}>
            取消
          </Button>
          <Button
            color="primary"
            isDisabled={!ready}
            onPress={() => preview && onApply(preview.lines.join("\n"))}
          >
            应用到规则
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

export function TargetFields({
  text,
  bt,
  confirmed,
  categories,
  parsed,
  onChange,
  onBT,
  onConfirm,
}: {
  text: string;
  bt: boolean;
  confirmed: boolean;
  categories: SplitCategory[];
  parsed: ReturnType<typeof useTargetPreview>;
  onChange: (text: string) => void;
  onBT: (value: boolean) => void;
  onConfirm: (value: boolean) => void;
}) {
  const [batch, setBatch] = useState<string | null>(null);
  const lines = parsed.preview?.lines ?? [];
  const toggle = (parts: string[], picked: boolean) => {
    const next = picked
      ? lines.filter((v) => !parts.includes(v))
      : [...new Set([...lines, ...parts])];

    onChange(next.join("\n"));
  };
  const needsReview =
    parsed.pending ||
    !!parsed.error ||
    !!parsed.preview?.errors.length ||
    (!!parsed.preview?.changes.length && !confirmed);

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap gap-1.5">
        {categories.map((c) => {
          const parts = categoryLines(c);
          const picked =
            c.key === "bt"
              ? bt
              : parts.length > 0 && parts.every((v) => lines.includes(v));

          return (
            <button
              key={c.key}
              aria-pressed={picked}
              className={choiceStyle(picked)}
              disabled={c.key !== "bt" && needsReview}
              type="button"
              onClick={() =>
                c.key === "bt" ? onBT(!bt) : toggle(parts, picked)
              }
            >
              {c.label}
            </button>
          );
        })}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-1 pt-1">
        <span className="text-xs font-medium text-default-600">
          域名、分类或 IP
        </span>
        <button
          className="flex items-center gap-1 py-1 text-xs font-medium text-primary"
          type="button"
          onClick={() => setBatch(text)}
        >
          <FilePenLine size={14} />
          高级 · 批量编辑
        </button>
      </div>
      <textarea
        aria-label="域名、分类或 IP"
        className={policyField + " min-h-20 font-mono"}
        placeholder="example.com、geosite:google 或 192.0.2.0/24"
        rows={Math.min(6, Math.max(2, text.split("\n").length))}
        spellCheck={false}
        value={text}
        onChange={(e) => onChange(e.target.value)}
        onPaste={(e) => {
          const value = e.clipboardData.getData("text");

          if (!/[\r\n,，\s]/.test(value.trim())) return;
          e.preventDefault();
          const el = e.currentTarget;

          setBatch(
            [
              text.slice(0, el.selectionStart).trim(),
              value.trim(),
              text.slice(el.selectionEnd).trim(),
            ]
              .filter(Boolean)
              .join("\n"),
          );
        }}
      />
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs">
        <span className="text-default-500">
          域名含子域名，多个目标匹配其一。
        </span>
        <button
          className="py-1 text-primary"
          disabled={needsReview}
          type="button"
          onClick={() =>
            toggle(
              localNetworks,
              localNetworks.every((v) => lines.includes(v)),
            )
          }
        >
          {localNetworks.every((v) => lines.includes(v)) ? "移除" : "填入"}
          局域网、回环与链路本地（8 段）
        </button>
      </div>
      {((parsed.preview?.targets.ips?.length ?? 0) > 0 ||
        (parsed.preview?.targets.geoip?.length ?? 0) > 0) && (
        <p className="text-xs leading-5 text-default-500">
          仅按入口实际获得的目标 IP 匹配，不保证拦截解析到内网的域名。
        </p>
      )}
      <ParseResult
        confirmed={confirmed}
        parsed={parsed}
        onConfirm={onConfirm}
      />
      {batch !== null && (
        <BatchTargets
          categories={categories}
          initial={batch}
          onApply={(v) => {
            onChange(v);
            setBatch(null);
          }}
          onClose={() => setBatch(null)}
        />
      )}
    </div>
  );
}
