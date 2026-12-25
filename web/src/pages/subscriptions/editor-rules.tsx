import type {
  RemoteSourceItem,
  SubPipeline,
  SubPreviewItem,
  SubRuleGroup,
  SubTemplate,
  SubTemplateSlot,
} from "@/api";

import { Section, ToggleRow } from "@/pages/subscriptions/controls";
import { TEMPLATE_SLOTS } from "@/pages/subscriptions/templates";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import { Input } from "@/shadcn-bridge/heroui/input";

export type ChainRole = "" | "landing" | "relay";

/** 不用 / 落地 / 中转 for a node or a whole source. */
function ChainRoleButtons({
  value,
  onChange,
}: {
  value: ChainRole;
  onChange: (role: ChainRole) => void;
}) {
  return (
    <div className="flex shrink-0 gap-1">
      {(
        [
          ["", "不用"],
          ["landing", "落地"],
          ["relay", "中转"],
        ] as Array<[ChainRole, string]>
      ).map(([r, label]) => (
        <button
          key={r}
          className={`rounded-lg border px-2 py-1 text-xs transition-colors ${
            value === r
              ? r === "landing"
                ? "border-warning bg-warning-50 text-warning-700 dark:bg-warning-500/20"
                : r === "relay"
                  ? "border-secondary bg-secondary-50 text-secondary-700 dark:bg-secondary-500/20"
                  : "border-default-400 bg-default-100 text-default-700"
              : "border-default-200 text-default-500 hover:border-default-400 dark:border-default-100"
          }`}
          type="button"
          onClick={() => onChange(r)}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

/**
 * The panel's filter expression (as the backend parses it): /regex/, or
 * keywords separated by "|", any of them, case-insensitive. Null when
 * empty. Go's leading (?i) becomes the i flag.
 */
export function nameMatcher(expr: string): ((name: string) => boolean) | null {
  const e = expr.trim();

  if (!e) return null;
  if (e.length > 2 && e.startsWith("/") && e.endsWith("/")) {
    let body = e.slice(1, -1);
    let flags = "";

    if (body.startsWith("(?i)")) {
      body = body.slice(4);
      flags = "i";
    }
    try {
      const re = new RegExp(body, flags);

      return (name) => re.test(name);
    } catch {
      return () => false;
    }
  }
  const words = e
    .split("|")
    .map((w) => w.trim().toLowerCase())
    .filter(Boolean);

  return (name) => {
    const lower = name.toLowerCase();

    return words.some((w) => lower.includes(w));
  };
}

export function EditorRules({
  templates,
  picked,
  setTemplate,
  templateOn,
  o,
  setOpts,
  ruleGroups,
  chainOn,
  chainNodes,
  chainCount,
  chainSources,
  sourceFilter,
  setSourceRole,
  chainRole,
  pickedRole,
  setChainRole,
}: {
  templates: SubTemplate[];
  picked: Partial<Record<SubTemplateSlot, number>>;
  setTemplate: (kind: SubTemplateSlot, id: number) => void;
  templateOn: boolean;
  o: SubPipeline;
  setOpts: (patch: Partial<SubPipeline>) => void;
  ruleGroups: SubRuleGroup[];
  chainOn: boolean;
  chainNodes: SubPreviewItem[] | null;
  chainCount: (role: ChainRole) => number;
  chainSources: RemoteSourceItem[];
  sourceFilter: (id: number) => string;
  setSourceRole: (id: number, role: ChainRole) => void;
  chainRole: (n: SubPreviewItem) => ChainRole;
  pickedRole: (original: string) => ChainRole | null;
  setChainRole: (n: SubPreviewItem, role: ChainRole) => void;
}) {
  return (
    <div className="space-y-4">
      <Section
        hint="仅影响客户端收到的配置。成员的分流策略在「策略管理」中设置。"
        title="订阅模板"
      >
        {templates.length === 0 ? (
          <p className="text-xs text-default-500">
            还没有模板，请在订阅管理的「客户端模板」中添加
          </p>
        ) : (
          <div className="space-y-2">
            {TEMPLATE_SLOTS.map(([kind, label, format]) => {
              const options = templates.filter((t) => t.kind === format);

              return (
                <div
                  key={kind}
                  className="grid grid-cols-[7.5rem_1fr] items-center gap-2"
                >
                  <label className="text-sm" htmlFor={`sub-tpl-${kind}`}>
                    {label}
                  </label>
                  <select
                    className="block h-9 w-full rounded-lg border border-divider bg-background px-2 text-sm disabled:opacity-50"
                    disabled={options.length === 0}
                    id={`sub-tpl-${kind}`}
                    value={picked[kind] ?? 0}
                    onChange={(e) => setTemplate(kind, Number(e.target.value))}
                  >
                    <option value={0}>
                      {options.length === 0
                        ? "没有这种格式的模板"
                        : "不使用模板（内置规则）"}
                    </option>
                    {options.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name}
                      </option>
                    ))}
                  </select>
                </div>
              );
            })}
            <p className="text-xs text-default-500">
              Stash、Shadowrocket 用 Mihomo 格式的模板（可以和 Mihomo
              共用），面板会把 include-all / filter
              展开成节点列表；Loon、Quantumult X 暂不支持模板，照旧用内置规则
            </p>
          </div>
        )}
      </Section>
      <Section
        hint={`给 mihomo、Stash、sing-box（1.12 及以上）、Surge、Shadowrocket、Loon、Quantumult X 添加客户端规则，后三个会收到完整配置。通用链接只有节点${
          templateOn
            ? `。${TEMPLATE_SLOTS.filter(([k]) => picked[k])
                .map(([, l]) => l)
                .join("、")} 已用模板，这里的设置对它们不生效`
            : ""
        }`}
        title={templateOn ? "内置客户端配置" : "客户端分组与规则"}
      >
        <ToggleRow
          hint="国内直连、境外走代理，另加下面勾选的分组"
          id="sub-rules"
          label="启用客户端规则"
          value={o.rules}
          onChange={(rules) =>
            setOpts(
              rules && !o.rules && o.ruleGroups.length === 0
                ? { rules, ruleGroups: ruleGroups.map((g) => g.key) }
                : { rules },
            )
          }
        />
        <ToggleRow
          disabled={o.rules}
          hint={
            o.rules
              ? "启用客户端规则后自动包含"
              : "mihomo / Stash / sing-box / Surge 里每个地区一个自动测速组"
          }
          id="sub-groups"
          label="按地区分组"
          value={o.rules || o.regionGroups}
          onChange={(regionGroups) => setOpts({ regionGroups })}
        />
        {o.rules && (
          <div className="space-y-1.5">
            <p className="text-xs font-medium">分组</p>
            <p className="text-xs text-default-500">
              每组可在客户端里单独选节点：AI
              服务默认美国，微软、苹果、游戏默认直连，广告拦截默认拦截
            </p>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
              {ruleGroups.map((g) => (
                <Checkbox
                  key={g.key}
                  isSelected={o.ruleGroups.includes(g.key)}
                  onValueChange={(on) =>
                    setOpts({
                      ruleGroups: on
                        ? [...o.ruleGroups, g.key]
                        : o.ruleGroups.filter((x) => x !== g.key),
                    })
                  }
                >
                  <span className="text-sm">{g.name}</span>
                </Checkbox>
              ))}
            </div>
          </div>
        )}
      </Section>
      <Section
        collapsible
        defaultOpen={false}
        summary={
          !chainOn
            ? "未开启"
            : chainNodes
              ? `已开启 · 落地 ${chainCount("landing")} 个 · 中转 ${chainCount("relay")} 个`
              : "已开启"
        }
        title="链式代理"
      >
        <div className="border-l-2 border-divider py-1 pl-3">
          <div className="flex items-center gap-2">
            <span
              className={`text-xs font-medium ${chainOn ? "text-success" : "text-default-500"}`}
            >
              {chainOn ? "已开启" : "未开启"}
            </span>
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2 text-xs">
            {["客户端", "中转节点", "落地节点", "网站"].map((s, i) => (
              <span key={s} className="flex items-center gap-2">
                {i > 0 && <span className="text-default-400">→</span>}
                <span
                  className={
                    s === "中转节点" || s === "落地节点"
                      ? "font-medium text-foreground"
                      : "text-default-500"
                  }
                >
                  {s}
                </span>
              </span>
            ))}
          </div>
          <p className="mt-3 text-xs leading-relaxed text-default-500">
            网站看到的是落地节点的
            IP。客户端里会多出「落地节点」「中转节点」两个组，分别选出口和中转。落地和中转都至少选一个才生效；通用分享链接（Base64）无法表达链式
          </p>
        </div>

        {o.chainLanding && o.chainRelay && (
          <p className="rounded-lg bg-warning-50 px-3 py-2 text-xs text-warning-700 dark:bg-warning-500/10">
            现在用的是旧的关键词方式（落地：{o.chainLanding}，中转：
            {o.chainRelay}）。在下面勾选节点后会改用勾选的节点
          </p>
        )}

        <div className="space-y-3">
          <p className="text-xs font-medium">按来源</p>
          <ToggleRow
            hint="自己面板上的节点（含它们的中转线路）都作为出口"
            id="chain-landing-own"
            label="自建节点都作为落地"
            value={o.chainLandingOwn}
            onChange={(chainLandingOwn) => {
              setOpts({
                chainLandingOwn,
                chainLanding: "",
                chainRelay: "",
              });
            }}
          />
          {chainSources.length > 0 && (
            <div className="divide-y divide-divider rounded-lg border border-divider">
              {chainSources.map((src) => {
                const role: ChainRole = o.chainLandingSources.includes(src.id)
                  ? "landing"
                  : o.chainRelaySources.includes(src.id)
                    ? "relay"
                    : "";

                const filter = sourceFilter(src.id);
                const ofSource =
                  chainNodes?.filter((n) => n.sourceId === src.id) ?? [];
                const match = nameMatcher(filter);
                const matched = match
                  ? ofSource.filter((n) => match(n.original)).length
                  : ofSource.length;

                return (
                  <div key={src.id} className="space-y-2 px-3 py-2">
                    <div className="flex items-center gap-3">
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-sm">{src.name}</div>
                        <div className="truncate text-xs text-default-400">
                          {role && filter && chainNodes
                            ? `匹配 ${matched} / ${ofSource.length} 个节点`
                            : `${src.nodeCount} 个节点`}
                        </div>
                      </div>
                      <ChainRoleButtons
                        value={role}
                        onChange={(r) => setSourceRole(src.id, r)}
                      />
                    </div>
                    {role && (
                      <Input
                        aria-label={`${src.name} 名称筛选`}
                        placeholder="名称筛选，如 香港|日本；留空用全部"
                        size="sm"
                        value={filter}
                        variant="bordered"
                        onChange={(e) =>
                          setOpts({
                            chainSourceFilters: {
                              ...o.chainSourceFilters,
                              [src.id]: e.target.value,
                            },
                          })
                        }
                      />
                    )}
                  </div>
                );
              })}
            </div>
          )}
          <ToggleRow
            hint="中转节点只出现在「中转节点」组里，不混进节点选择、自动选择和地区组"
            id="chain-hide-relays"
            label="中转节点不单独列出"
            value={o.chainHideRelays}
            onChange={(chainHideRelays) => setOpts({ chainHideRelays })}
          />
          {(o.chainLandingSources.length > 0 ||
            o.chainRelaySources.length > 0) && (
            <ToggleRow
              hint="链式代理里的订阅源，没筛选上（或单独设成不用）的节点不放进订阅；不影响其他来源"
              id="chain-drop-unused"
              label="没用上的节点不放进订阅"
              value={o.chainDropUnused}
              onChange={(chainDropUnused) => setOpts({ chainDropUnused })}
            />
          )}
        </div>

        <div className="space-y-2">
          <p className="text-xs font-medium">按节点</p>
          <p className="text-xs text-default-500">
            单独调整某个节点，优先于来源设置；用的是处理前的原名，改名不影响
          </p>
          {!chainNodes ? (
            <p className="py-6 text-center text-xs text-default-500">
              正在加载节点…
            </p>
          ) : chainNodes.length === 0 ? (
            <p className="py-6 text-center text-xs text-default-500">
              所选节点组里还没有节点
            </p>
          ) : (
            <div className="max-h-80 divide-y divide-divider overflow-y-auto rounded-lg border border-divider">
              {chainNodes.map((n, i) => {
                const role = chainRole(n);
                const overridden = pickedRole(n.original) !== null;

                return (
                  <div
                    key={`${n.original}-${i}`}
                    className="flex items-center gap-3 px-3 py-2"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-sm">{n.original}</div>
                      <div className="truncate text-xs text-default-400">
                        {[
                          overridden && "单独设置",
                          n.region,
                          n.protocol,
                          n.line === "relay" ? "中转线路" : "直连",
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </div>
                    </div>
                    <ChainRoleButtons
                      value={role}
                      onChange={(r) => setChainRole(n, r)}
                    />
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </Section>
    </div>
  );
}
