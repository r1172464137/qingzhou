import type { Member } from "@/api/members";
import type { PolicyEntry, SplitIssue, SplitHit } from "@/api/routing-policies";
import type {
  ExitProblem,
  InboundApiItem,
  SplitCategory,
  SplitProtocol,
  SplitRule,
} from "@/api/types";

import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Ellipsis, Plus } from "lucide-react";

import { TargetButton, TargetPicker, targetSource } from "./target-picker";
import {
  choiceStyle,
  policyField,
  policyModal,
  ruleLines,
  TargetFields,
  useTargetPreview,
} from "./split-targets";

import { inspectRules } from "@/api/routing-policies";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

interface RuleProps {
  rules: SplitRule[];
  categories: SplitCategory[];
  targets: InboundApiItem[];
  policyId?: number;
  inboundId?: number;
  scope?: { members: Member[]; entries: PolicyEntry[] };
  /** Exits that cannot carry traffic now. */
  problems?: ExitProblem[];
  hits?: SplitHit[];
  onChange: (rules: SplitRule[]) => Promise<string | void>;
  onSorting: (sorting: boolean) => void;
  busy: boolean;
}

const protocols: SplitProtocol[] = ["http", "tls", "quic", "bittorrent"];

export const protocolName = (name: string) =>
  name === "bittorrent" ? "BT" : name.toUpperCase();
const entryName = (targets: InboundApiItem[], id: number) =>
  targets.find((t) => t.id === id)?.name ?? `不可用的节点 #${id}`;

export const exitName = (r: SplitRule, targets: InboundApiItem[]) =>
  r.action === "block"
    ? "拦截"
    : r.action === "direct"
      ? "直连"
      : entryName(targets, r.outboundId ?? 0);
const selected = (ids: number[], id: number) =>
  ids.includes(id) ? ids.filter((v) => v !== id) : [...ids, id];

/** Leaves nothing for the rules after it, on the entries it is for. */
const takesEverything = (r: SplitRule) =>
  !!r.allTargets &&
  !r.network &&
  !r.ports &&
  !r.sourcePorts &&
  !r.protocols?.length &&
  !r.sources?.length;

/** Where a new rule goes: last, but before the rules that take everything. */
function insertPlace(rules: SplitRule[]) {
  let at = rules.length;

  while (at > 0 && takesEverything(rules[at - 1])) at -= 1;

  return at;
}

export const isForMember = (r: SplitRule, id: number) =>
  r.memberScope !== "selected" || !!r.memberIds?.includes(id);
export const isForEntry = (r: SplitRule, id: number) =>
  r.inboundScope !== "selected" || !!r.inboundIds?.includes(id);

/** Entries where a rule never applies: an earlier one takes everything there. */
function findTaken(
  rule: SplitRule,
  before: SplitRule[],
  { scope, targets }: Pick<RuleProps, "scope" | "targets">,
) {
  if (rule.disabled) return undefined;
  for (const [i, earlier] of before.entries()) {
    if (earlier.disabled || !takesEverything(earlier)) continue;
    const entries = earlier.inboundIds?.filter((id) => isForEntry(rule, id));
    // Named when the earlier rule is not for everybody.
    const members =
      earlier.memberScope === "selected"
        ? earlier.memberIds?.filter((id) => isForMember(rule, id))
        : undefined;

    if (!entries?.length || members?.length === 0) continue;
    const who = members
      ?.map((id) => scope?.members.find((m) => m.id === id)?.username)
      .join("、");
    const where = entries.map((id) => entryName(targets, id)).join("、");

    return {
      position: i + 1,
      text: `第 ${i + 1} 条已接管${who ? ` ${who} 在` : ""}「${where}」的全部流量，这条规则在那里不生效`,
    };
  }

  return undefined;
}

function scopeMembers(r: SplitRule, scope: RuleProps["scope"]) {
  if (!scope) return [];

  return scope.members.filter(
    (m) =>
      m.enabled &&
      isForMember(r, m.id) &&
      scope.entries.some(
        (e) => e.activeIds.includes(m.id) && isForEntry(r, e.id),
      ),
  );
}

function describeRule(r: SplitRule, categories: SplitCategory[]) {
  if (r.allTargets) return "全部目标";
  const labels = (r.categories ?? []).map(
    (key) => categories.find((c) => c.key === key)?.label ?? key,
  );
  const terms = [
    ...labels,
    ...ruleLines({ ...r, categories: [] }, categories).map((v) =>
      v.replace(/^domain:/, ""),
    ),
  ];

  return terms.length > 3
    ? terms.slice(0, 2).join("、") + ` 等 ${terms.length} 项`
    : terms.join("、");
}

function restrictions(r: SplitRule, props: RuleProps) {
  const names = props.scope?.members ?? [];

  return [
    r.memberScope === "selected" &&
      "仅 " +
        r.memberIds
          ?.map((id) => names.find((m) => m.id === id)?.username ?? "#" + id)
          .join("、"),
    r.inboundScope === "selected" &&
      "从 " +
        r.inboundIds?.map((id) => entryName(props.targets, id)).join("、"),
    [r.network?.toUpperCase(), r.ports].filter(Boolean).join(" "),
    r.protocols?.map(protocolName).join(" / "),
    r.sources?.length && "来源 " + r.sources.join("、"),
    r.sourcePorts && "来源端口 " + r.sourcePorts,
  ]
    .filter(Boolean)
    .join(" · ");
}

function RuleNotice({
  issue,
  onMove,
}: {
  issue: SplitIssue;
  onMove?: () => void;
}) {
  return (
    <div
      className={`text-xs leading-5 ${issue.blocking ? "text-danger" : "text-default-500"}`}
    >
      第 {issue.later} 条与第 {issue.earlier} 条
      {issue.kind === "shadow" ? "存在遮蔽" : "有重叠"}，{issue.reason}
      {onMove && issue.kind === "shadow" && (
        <button
          className="ml-1 font-medium text-primary"
          type="button"
          onClick={onMove}
        >
          预览移至第 {issue.earlier} 条前
        </button>
      )}
    </div>
  );
}

/** The place of a rule keeps it from some of its entries. */
function TakenNotice({
  taken,
  onMove,
}: {
  taken: NonNullable<ReturnType<typeof findTaken>>;
  onMove: () => void;
}) {
  return (
    <div className="text-xs leading-5 text-warning-700 dark:text-warning-400">
      {taken.text}
      <button
        className="ml-1 font-medium text-primary"
        type="button"
        onClick={onMove}
      >
        移至第 {taken.position} 条前
      </button>
    </div>
  );
}

interface Editing {
  rule: SplitRule;
  index: number;
  insert?: boolean;
}

function RuleDialog({
  editing,
  context,
  onClose,
}: {
  editing: Editing;
  context: RuleProps;
  onClose: () => void;
}) {
  const { targets, scope, categories, rules, policyId, inboundId } = context;
  const rule = editing.rule;
  const [position, setPosition] = useState(editing.index);
  const [draft, setDraft] = useState(rule);
  const [text, setText] = useState(() =>
    ruleLines(rule, categories).join("\n"),
  );
  const [bt, setBT] = useState(rule.categories?.includes("bt") ?? false);
  const [confirmed, setConfirmed] = useState(false);
  const [picking, setPicking] = useState(false);
  const [sources, setSources] = useState(rule.sources?.join(", ") ?? "");
  const [conflict, setConflict] = useState<SplitIssue>();
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [query, setQuery] = useState("");
  const parsed = useTargetPreview(draft.allTargets ? "" : text);
  const others = editing.insert
    ? rules
    : rules.filter((_, i) => i !== editing.index);
  const active = scopeMembers(draft, scope);
  const taken = findTaken(draft, others.slice(0, position), context);
  const patch = (next: Partial<SplitRule>) => {
    setDraft((s) => ({ ...s, ...next }));
    setConflict(undefined);
    setError("");
  };
  const setTargetText = (value: string) => {
    setConfirmed(false);
    setText(value);
    setError("");
    setConflict(undefined);
  };
  const selectedMembers = draft.memberScope === "selected";
  const selectedEntries = draft.inboundScope === "selected";
  const target =
    draft.action === "proxy" ? String(draft.outboundId ?? "") : draft.action;
  const missing =
    draft.action === "proxy" && !targets.some((t) => t.id === draft.outboundId);
  const entries =
    scope?.entries
      .filter((e) => e.eligible)
      .map((e) => ({ ...e, target: targets.find((t) => t.id === e.id) }))
      .filter(
        (e) =>
          e.target &&
          [e.target.name, targetSource(e.target), e.target.kernelType]
            .join(" ")
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
      ) ?? [];
  const submit = async () => {
    const preview = parsed.preview;

    if (
      !preview ||
      preview.errors.length ||
      (preview.changes.length && !confirmed)
    )
      return;
    if (!draft.allTargets && !bt && !preview.lines.length) {
      setError("请选择目标或明确开启全部目标");

      return;
    }
    if (selectedMembers && !draft.memberIds?.length) {
      setError("请选择成员");

      return;
    }
    if (selectedEntries && !draft.inboundIds?.length) {
      setError("请选择入口");

      return;
    }
    if (missing && !draft.disabled) {
      setError("请选择有效的出口节点");

      return;
    }
    const input: SplitRule = {
      ...preview.targets,
      categories: [
        ...(preview.targets.categories ?? []),
        ...(!draft.allTargets && bt ? ["bt"] : []),
      ],
      allTargets: !!draft.allTargets,
      network: draft.network,
      ports: draft.ports,
      protocols: draft.protocols,
      sourcePorts: draft.sourcePorts,
      sources: sources.split(/[\s,，]+/).filter(Boolean),
      memberScope: selectedMembers ? "selected" : "all",
      memberIds: selectedMembers ? draft.memberIds : undefined,
      inboundScope: selectedEntries ? "selected" : "all",
      inboundIds: selectedEntries ? draft.inboundIds : undefined,
      remark: draft.remark?.trim(),
      disabled: draft.disabled,
      action: draft.action,
      outboundId: draft.action === "proxy" ? draft.outboundId : undefined,
    };
    const next = others.slice();

    next.splice(position, 0, input);
    setSaving(true);
    setConflict(undefined);
    setError("");
    const check = await inspectRules(next, { id: policyId, inboundId });

    if (check.code !== 0) {
      setError(check.msg || "请检查规则设置");
      setSaving(false);

      return;
    }
    const blocking = check.data.issues.find((i) => i.blocking);

    if (blocking) {
      setConflict(blocking);
      setSaving(false);

      return;
    }
    const message = await context.onChange(check.data.rules);

    setSaving(false);
    if (message) {
      setError(message);

      return;
    }
    onClose();
  };

  return (
    <Modal
      isOpen
      classNames={{ base: policyModal }}
      isDismissable={false}
      scrollBehavior="inside"
      size="lg"
      onOpenChange={(open) => !open && !saving && onClose()}
    >
      <ModalContent>
        <ModalHeader>
          {editing.insert
            ? "添加分流规则"
            : `编辑第 ${editing.index + 1} 条规则`}
        </ModalHeader>
        <ModalBody className="space-y-5">
          {scope && (
            <section className="space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <strong className="text-sm">适用范围</strong>
                <span className="text-xs text-default-500">
                  {draft.disabled
                    ? "已停用"
                    : active.length
                      ? `适用 ${active.map((m) => m.username).join("、")}`
                      : "当前没有适用的成员或入口"}
                </span>
              </div>
              <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.12fr)] gap-2">
                <select
                  aria-label="成员范围"
                  className={policyField}
                  value={selectedMembers ? "selected" : "all"}
                  onChange={(e) =>
                    patch({
                      memberScope:
                        e.target.value === "all" ? "all" : "selected",
                    })
                  }
                >
                  <option value="all">全部成员</option>
                  <option value="selected">指定成员</option>
                </select>
                <select
                  aria-label="入口范围"
                  className={policyField}
                  value={selectedEntries ? "selected" : "all"}
                  onChange={(e) =>
                    patch({
                      inboundScope:
                        e.target.value === "all" ? "all" : "selected",
                    })
                  }
                >
                  <option value="all">全部入口</option>
                  <option value="selected">指定入口</option>
                </select>
              </div>
              {selectedMembers && (
                <div className="flex flex-wrap gap-3 rounded-lg bg-default-50 p-3">
                  {scope.members.length === 0 && (
                    <p className="text-xs text-default-500">
                      请先分配成员，或选择「全部成员」。
                    </p>
                  )}
                  {scope.members.map((m) => (
                    <Checkbox
                      key={m.id}
                      isDisabled={
                        !m.enabled && !draft.memberIds?.includes(m.id)
                      }
                      isSelected={draft.memberIds?.includes(m.id) ?? false}
                      onValueChange={() =>
                        patch({
                          memberIds: selected(draft.memberIds ?? [], m.id),
                        })
                      }
                    >
                      {m.username}
                      {!m.enabled && "（已停用）"}
                    </Checkbox>
                  ))}
                </div>
              )}
              {selectedEntries && (
                <div className="space-y-2 rounded-lg bg-default-50 p-3">
                  {entries.length >= 6 || query ? (
                    <input
                      aria-label="搜索入口"
                      className={policyField}
                      placeholder="搜索入口或服务器"
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                    />
                  ) : null}
                  {entries.length === 0 && (
                    <p className="text-xs text-default-500">
                      没有匹配的独立身份入口。
                    </p>
                  )}
                  <div className="grid max-h-48 gap-2 overflow-y-auto sm:grid-cols-2">
                    {entries.map((e) => (
                      <Checkbox
                        key={e.id}
                        isSelected={draft.inboundIds?.includes(e.id) ?? false}
                        onValueChange={() =>
                          patch({
                            inboundIds: selected(draft.inboundIds ?? [], e.id),
                          })
                        }
                      >
                        <span className="block break-all">
                          {e.target?.name}{" "}
                          <span className="text-xs text-default-500">
                            #{e.id}
                          </span>
                        </span>
                        <span className="block text-xs text-default-500">
                          {e.target?.kernelType} ·{" "}
                          {e.reason ||
                            scope.members
                              .filter((m) => e.activeIds.includes(m.id))
                              .map((m) => m.username)
                              .join("、") ||
                            "暂时无人使用"}
                        </span>
                      </Checkbox>
                    ))}
                  </div>
                </div>
              )}
            </section>
          )}
          <section className="space-y-3">
            <div className="flex items-center justify-between gap-3">
              <strong className="text-sm">匹配目标</strong>
              <Checkbox
                isSelected={!!draft.allTargets}
                onValueChange={(v) => patch({ allTargets: v })}
              >
                全部目标
              </Checkbox>
            </div>
            {draft.allTargets ? (
              <p className="rounded-lg bg-primary/5 p-3 text-xs leading-5">
                {scope
                  ? "不限制目标，请指定入口，或至少限制网络、端口、识别协议或来源中的一项。"
                  : "不限制目标，请至少限制网络、端口、识别协议或来源中的一项。"}
              </p>
            ) : (
              <TargetFields
                bt={bt}
                categories={categories}
                confirmed={confirmed}
                parsed={parsed}
                text={text}
                onBT={setBT}
                onChange={setTargetText}
                onConfirm={setConfirmed}
              />
            )}
          </section>
          <section className="space-y-3 border-t border-divider pt-4">
            <div className="flex flex-wrap items-center gap-2">
              <strong className="text-sm">附加条件</strong>
              <span className="text-xs text-default-500">
                所选条件需同时满足
              </span>
            </div>
            <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.7fr)] gap-3">
              <label className="space-y-1 text-xs text-default-600">
                <span>网络</span>
                <select
                  className={policyField}
                  value={draft.network ?? ""}
                  onChange={(e) =>
                    patch({ network: e.target.value as SplitRule["network"] })
                  }
                >
                  <option value="">不限</option>
                  <option value="tcp">TCP</option>
                  <option value="udp">UDP</option>
                </select>
              </label>
              <label className="space-y-1 text-xs text-default-600">
                <span>目标端口</span>
                <input
                  className={policyField}
                  placeholder="如 443, 8000-8099"
                  value={draft.ports ?? ""}
                  onChange={(e) => patch({ ports: e.target.value })}
                />
              </label>
            </div>
            <details
              className="space-y-3"
              open={
                !!(
                  rule.protocols?.length ||
                  rule.sources?.length ||
                  rule.sourcePorts
                )
              }
            >
              <summary className="cursor-pointer text-sm font-medium">
                识别协议与来源
              </summary>
              <div className="flex flex-wrap gap-1.5">
                {protocols.map((p) => {
                  const on = draft.protocols?.includes(p) ?? false;

                  return (
                    <button
                      key={p}
                      aria-pressed={on}
                      className={choiceStyle(on)}
                      type="button"
                      onClick={() =>
                        patch({
                          protocols: on
                            ? draft.protocols?.filter((v) => v !== p)
                            : [...(draft.protocols ?? []), p],
                        })
                      }
                    >
                      {protocolName(p)}
                    </button>
                  );
                })}
              </div>
              <p className="text-xs leading-5 text-default-500">
                协议按入口识别结果匹配。中转连接的来源地址和端口可能属于中转服务器。
              </p>
              <div className="grid gap-3 sm:grid-cols-2">
                <label className="space-y-1 text-xs text-default-600">
                  <span>来源 IP 或网段</span>
                  <input
                    className={policyField}
                    placeholder="如 192.0.2.0/24"
                    value={sources}
                    onChange={(e) => setSources(e.target.value)}
                  />
                </label>
                <label className="space-y-1 text-xs text-default-600">
                  <span>来源端口</span>
                  <input
                    className={policyField}
                    placeholder="不限"
                    value={draft.sourcePorts ?? ""}
                    onChange={(e) => patch({ sourcePorts: e.target.value })}
                  />
                </label>
              </div>
            </details>
          </section>
          <section className="space-y-2 border-t border-divider pt-4">
            <div className="flex items-center justify-between gap-2">
              <strong className="text-sm">去向</strong>
              <Checkbox
                isSelected={!draft.disabled}
                onValueChange={(v) => patch({ disabled: !v })}
              >
                启用规则
              </Checkbox>
            </div>
            <TargetButton
              missing={missing}
              targets={targets}
              value={target}
              onPress={() => setPicking(true)}
            />
            {missing && (
              <p className="text-xs text-danger">
                原出口已停用或删除，重新启用前请更换。
              </p>
            )}
            {picking && (
              <TargetPicker
                isOpen
                withBlock
                targets={targets.filter((t) => t.enabled)}
                title="选择去向"
                value={target}
                onClose={() => setPicking(false)}
                onPick={(key) =>
                  patch(
                    key === "direct" || key === "block"
                      ? { action: key, outboundId: undefined }
                      : { action: "proxy", outboundId: Number(key) },
                  )
                }
              />
            )}
          </section>
          <div className="grid gap-3 sm:grid-cols-[1.5fr_1fr]">
            <label className="space-y-1 text-xs text-default-600">
              <span>备注</span>
              <input
                className={policyField}
                maxLength={160}
                placeholder="可选"
                value={draft.remark ?? ""}
                onChange={(e) => patch({ remark: e.target.value })}
              />
            </label>
            <label className="space-y-1 text-xs text-default-600">
              <span>位置</span>
              <select
                className={policyField}
                value={position}
                onChange={(e) => {
                  setPosition(Number(e.target.value));
                  setConflict(undefined);
                }}
              >
                {others.map((other, i) => (
                  <option key={i} value={i}>
                    {i + 1} · 放在{" "}
                    {(other.remark || describeRule(other, categories)).slice(
                      0,
                      22,
                    )}{" "}
                    前
                  </option>
                ))}
                <option value={others.length}>
                  {others.length + 1} · 默认去向之前
                </option>
              </select>
            </label>
          </div>
        </ModalBody>
        <ModalFooter error={error}>
          {conflict && (
            <div className="w-full">
              <RuleNotice
                issue={conflict}
                onMove={
                  conflict.later === position + 1
                    ? () => {
                        setPosition(conflict.earlier - 1);
                        setConflict(undefined);
                        setError("");
                      }
                    : undefined
                }
              />
            </div>
          )}
          {taken && !conflict && (
            <div className="w-full">
              <TakenNotice
                taken={taken}
                onMove={() => setPosition(taken.position - 1)}
              />
            </div>
          )}
          {position !== editing.index && (
            <p className="w-full text-xs text-default-500">
              新位置 · 第 {position + 1} 条，
              {others[position]
                ? "在 " +
                  (
                    others[position].remark ||
                    describeRule(others[position], categories)
                  ).slice(0, 40) +
                  " 之前"
                : "紧接默认去向之前"}
            </p>
          )}
          <Button isDisabled={saving} variant="light" onPress={onClose}>
            取消
          </Button>
          <Button
            color="primary"
            isDisabled={
              !parsed.preview ||
              !!parsed.preview.errors.length ||
              (!!parsed.preview.changes.length && !confirmed)
            }
            isLoading={saving}
            onPress={submit}
          >
            {scope ? "保存规则" : "应用到节点"}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

function moved(rules: SplitRule[], from: number, to: number) {
  const next = rules.slice();
  const [item] = next.splice(from, 1);

  next.splice(to, 0, item);

  return next;
}

export function SplitRulesEditor(props: RuleProps) {
  const {
    categories,
    targets,
    scope,
    onChange,
    onSorting,
    busy,
    hits,
    problems,
    policyId,
    inboundId,
  } = props;
  const [editing, setEditing] = useState<Editing | null>(null);
  const [more, setMore] = useState<number>();
  const [confirm, setConfirm] = useState<{ index: number; remove: boolean }>();
  const [order, setOrder] = useState<SplitRule[]>();
  const [inspection, setInspection] = useState<{
    /** The rules it is about, as JSON: a reload brings the same ones anew. */
    input: string;
    issues: SplitIssue[];
    message?: string;
  }>();
  const [error, setError] = useState("");
  const rules = order ?? props.rules;
  const input = JSON.stringify(rules);
  const issues = inspection?.input === input ? inspection.issues : [];
  const checking = rules.length > 1 && inspection?.input !== input;
  const create = (index: number, rule: SplitRule = { action: "direct" }) => {
    setMore(undefined);
    setEditing({ rule, index, insert: true });
  };
  const sort = (next?: SplitRule[]) => {
    setMore(undefined);
    setError("");
    setOrder(next);
    onSorting(!!next);
  };
  const commit = async (next: SplitRule[]) => {
    setError("");
    const check = await inspectRules(next, { id: policyId, inboundId });

    if (check.code !== 0) {
      setError(check.msg || "无法检查规则");

      return;
    }
    const conflict = check.data.issues.find((issue) => issue.blocking);

    if (conflict) {
      setError(
        `第 ${conflict.earlier} 条与第 ${conflict.later} 条冲突，${conflict.reason}`,
      );

      return;
    }
    const message = await onChange(check.data.rules);

    if (message) {
      setError(message);

      return;
    }
    setConfirm(undefined);
    sort(undefined);
  };

  useEffect(() => {
    if (rules.length < 2) return;
    let current = true;
    const timer = window.setTimeout(async () => {
      const res = await inspectRules(rules, { id: policyId, inboundId });

      if (current)
        setInspection(
          res.code === 0
            ? { input, issues: res.data.issues }
            : { input, issues: [], message: res.msg || "无法检查规则" },
        );
    }, 150);

    return () => {
      current = false;
      window.clearTimeout(timer);
    };
  }, [input, policyId, inboundId]);
  // The page is locked while sorting; not any longer when other rules take
  // the place of these.
  useEffect(() => () => onSorting(false), []);
  const confirming = confirm && rules[confirm.index];
  const confirmVerb = confirm?.remove
    ? "删除"
    : confirming?.disabled
      ? "启用"
      : "停用";
  const enabledCount = rules.filter((r) => !r.disabled).length;
  const impact = confirming
    ? scopeMembers({ ...confirming, disabled: false }, scope)
    : [];

  return (
    <section className="min-w-0">
      <div
        className={`flex flex-wrap items-center justify-between gap-2 py-3 ${order ? "sticky top-0 z-10 bg-content1" : ""}`}
      >
        <h2 className="text-base font-semibold">
          {order ? "调整顺序" : "分流规则"}{" "}
          <span className="ml-1 font-mono text-sm font-normal text-default-400">
            {rules.length}/50
          </span>
        </h2>
        <div className="flex gap-1.5">
          {order ? (
            <>
              <Button
                isDisabled={busy}
                size="sm"
                variant="light"
                onPress={() => sort()}
              >
                取消
              </Button>
              <Button
                color="primary"
                isDisabled={checking || issues.some((v) => v.blocking)}
                isLoading={busy}
                size="sm"
                onPress={() => commit(order)}
              >
                {scope ? "保存顺序" : "应用顺序"}
              </Button>
            </>
          ) : (
            <>
              {rules.length >= 2 && (
                <Button
                  isDisabled={busy}
                  size="sm"
                  startContent={<ArrowUpDown size={15} />}
                  variant="light"
                  onPress={() => sort(rules.slice())}
                >
                  调序
                </Button>
              )}
              <Button
                color="primary"
                isDisabled={busy || rules.length >= 50}
                size="sm"
                startContent={<Plus size={16} />}
                onPress={() => create(insertPlace(rules))}
              >
                添加规则
              </Button>
            </>
          )}
        </div>
      </div>
      {!!rules.length && (
        <p className="mb-3 text-xs text-default-500">
          从上到下，首条匹配后结束。
          {enabledCount < rules.length &&
            `已停用 ${rules.length - enabledCount} 条。`}
        </p>
      )}
      {order && error && (
        <p className="mb-2 text-sm text-danger" role="alert">
          {error}
        </p>
      )}
      {inspection?.input === input && inspection.message && (
        <p className="mb-2 text-sm text-danger">{inspection.message}</p>
      )}
      <div className="divide-y divide-divider overflow-hidden rounded-xl border border-divider bg-content1">
        {!rules.length && (
          <div className="px-4 py-8 text-center text-sm text-default-500">
            还没有规则，所有流量走默认去向。
          </div>
        )}
        {rules.map((rule, i) => {
          const hit = hits?.find((h) => h.position === i + 1);
          const match = describeRule(rule, categories);
          const detail = restrictions(rule, props);
          const missing =
            rule.action === "proxy" &&
            !targets.some((t) => t.id === rule.outboundId);
          const down =
            rule.action === "proxy" && !rule.disabled
              ? problems?.find((p) => p.id === rule.outboundId)
              : undefined;
          const alerts = issues.filter((v) => v.later === i + 1);
          const warning =
            alerts.find((v) => v.blocking) ??
            alerts.find((v) => v.kind === "shadow" || v.kind === "duplicate");
          const taken = findTaken(rule, rules.slice(0, i), props);
          const active = scopeMembers(rule, scope);
          const custom = !!(rule.geosite?.length || rule.geoip?.length);

          return (
            <div
              key={i}
              className={`px-3 py-2 sm:px-4 ${hit ? (hit.possible ? "bg-warning/5" : "bg-primary/5") : ""}`}
            >
              <div className="flex items-center gap-1 sm:gap-3">
                <span className="w-5 shrink-0 self-start pt-2 font-mono text-xs tabular-nums text-default-400">
                  {i + 1}
                </span>
                <button
                  className="min-w-0 flex-1 py-1 text-left disabled:cursor-default"
                  disabled={!!order || busy}
                  type="button"
                  onClick={() => {
                    setMore(undefined);
                    setEditing({ rule, index: i });
                  }}
                >
                  <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <span
                      className={`min-w-[45%] flex-1 break-all text-sm font-medium ${rule.disabled ? "text-default-400" : ""}`}
                    >
                      {rule.remark || match}
                    </span>
                    <span
                      className={`max-w-full break-all text-sm font-medium sm:max-w-[38%] ${missing || down || rule.action === "block" ? "text-danger" : rule.disabled ? "text-default-400" : "text-primary"}`}
                    >
                      → {exitName(rule, targets)}
                      {down && !missing && ` · ${down.reason}`}
                    </span>
                  </span>
                  <span className="mt-0.5 block break-all text-xs leading-5 text-default-500">
                    {rule.remark && match + (detail ? " · " : "")}
                    {detail}
                    {rule.disabled && (
                      <span className="ml-1 text-default-500">已停用</span>
                    )}
                    {scope && !rule.disabled && active.length === 0 && (
                      <span className="ml-1 text-warning-700">
                        当前未生效
                        {custom && rule.inboundScope !== "selected"
                          ? " · 分类待验证"
                          : ""}
                      </span>
                    )}
                    {custom && rule.disabled && (
                      <span className="ml-1">分类待验证</span>
                    )}
                    {hit && (
                      <span className="ml-1 font-medium text-foreground">
                        {hit.possible ? "可能先匹配" : "试算命中"}
                      </span>
                    )}
                  </span>
                </button>
                {order ? (
                  <div className="flex shrink-0">
                    <Button
                      isIconOnly
                      aria-label={`上移第 ${i + 1} 条`}
                      isDisabled={i === 0 || busy}
                      size="sm"
                      variant="light"
                      onPress={() => sort(moved(rules, i, i - 1))}
                    >
                      <ArrowUp size={16} />
                    </Button>
                    <Button
                      isIconOnly
                      aria-label={`下移第 ${i + 1} 条`}
                      isDisabled={i === rules.length - 1 || busy}
                      size="sm"
                      variant="light"
                      onPress={() => sort(moved(rules, i, i + 1))}
                    >
                      <ArrowDown size={16} />
                    </Button>
                  </div>
                ) : (
                  <div className="flex shrink-0 items-center">
                    <button
                      aria-checked={!rule.disabled}
                      aria-label={`${rule.disabled ? "启用" : "停用"}第 ${i + 1} 条`}
                      className="p-1.5"
                      disabled={busy}
                      role="switch"
                      type="button"
                      onClick={() => {
                        setError("");
                        setMore(undefined);
                        setConfirm({ index: i, remove: false });
                      }}
                    >
                      <span
                        className={`block w-8 rounded-full p-0.5 transition-colors ${rule.disabled ? "bg-default-300" : "bg-primary"}`}
                      >
                        <span
                          className={`block h-4 w-4 rounded-full bg-white transition-transform ${rule.disabled ? "" : "translate-x-3"}`}
                        />
                      </span>
                    </button>
                    <Button
                      isIconOnly
                      aria-expanded={more === i}
                      aria-label={`第 ${i + 1} 条更多操作`}
                      isDisabled={busy}
                      size="sm"
                      variant="light"
                      onPress={() => setMore(more === i ? undefined : i)}
                    >
                      <Ellipsis size={17} />
                    </Button>
                  </div>
                )}
              </div>
              {warning && (
                <div className="pl-6 sm:pl-8">
                  <RuleNotice
                    issue={warning}
                    onMove={() => sort(moved(rules, i, warning.earlier - 1))}
                  />
                </div>
              )}
              {taken && !warning && (
                <div className="pl-6 sm:pl-8">
                  <TakenNotice
                    taken={taken}
                    onMove={() => sort(moved(rules, i, taken.position - 1))}
                  />
                </div>
              )}
              {alerts.length > 0 && !warning && (
                <details className="pl-6 text-xs leading-5 text-default-500 sm:pl-8">
                  <summary className="cursor-pointer">
                    {alerts.some((v) => v.kind === "partial")
                      ? "与前面的规则部分重叠"
                      : "有分类或正则可能先匹配"}
                  </summary>
                  {alerts.map((v) => (
                    <RuleNotice key={v.earlier} issue={v} />
                  ))}
                </details>
              )}
              {more === i && !order && (
                <div className="flex flex-wrap justify-end gap-1 pt-1">
                  <Button
                    isDisabled={rules.length >= 50}
                    size="sm"
                    variant="light"
                    onPress={() => create(i)}
                  >
                    在上方插入
                  </Button>
                  <Button
                    isDisabled={rules.length >= 50}
                    size="sm"
                    variant="light"
                    onPress={() => create(i + 1, rule)}
                  >
                    复制
                  </Button>
                  <Button
                    color="danger"
                    size="sm"
                    variant="light"
                    onPress={() => {
                      setError("");
                      setMore(undefined);
                      setConfirm({ index: i, remove: true });
                    }}
                  >
                    删除
                  </Button>
                </div>
              )}
            </div>
          );
        })}
      </div>
      {editing && (
        <RuleDialog
          context={props}
          editing={editing}
          onClose={() => setEditing(null)}
        />
      )}
      {confirm && confirming && (
        <Modal
          isOpen
          classNames={{ base: policyModal }}
          onOpenChange={(open) => !open && !busy && setConfirm(undefined)}
        >
          <ModalContent>
            <ModalHeader>
              {confirmVerb}第 {confirm.index + 1} 条规则？
            </ModalHeader>
            <ModalBody className="break-all text-sm">
              <p>
                {describeRule(confirming, categories)} →{" "}
                {exitName(confirming, targets)}
              </p>
              {impact.length > 0 && (
                <p>涉及 {impact.map((m) => m.username).join("、")}。</p>
              )}
              {(confirm.remove || !confirming.disabled) && (
                <p className="text-default-500">
                  之后将继续匹配下一条规则，最后走默认去向。
                </p>
              )}
              {error && (
                <p className="text-danger" role="alert">
                  {error}
                </p>
              )}
            </ModalBody>
            <ModalFooter>
              <Button
                isDisabled={busy}
                variant="light"
                onPress={() => setConfirm(undefined)}
              >
                取消
              </Button>
              <Button
                color={confirm.remove ? "danger" : "primary"}
                isLoading={busy}
                onPress={() =>
                  commit(
                    confirm.remove
                      ? rules.filter((_, i) => i !== confirm.index)
                      : rules.map((r, i) =>
                          i === confirm.index
                            ? { ...r, disabled: !r.disabled }
                            : r,
                        ),
                  )
                }
              >
                {confirmVerb}规则
              </Button>
            </ModalFooter>
          </ModalContent>
        </Modal>
      )}
    </section>
  );
}
