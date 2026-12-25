import type {
  NodeGroupItem,
  RemoteSourceItem,
  SubPipeline,
  SubPreview,
  SubPreviewItem,
  SubRuleGroup,
  SubTemplate,
  SubTemplateSlot,
  SubscriptionItem,
} from "@/api";
import type { InboundApiItem } from "@/api/types";

import { ChevronRight } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import toast from "react-hot-toast";

import { previewSubscription } from "@/api";
import {
  EditorTabs,
  QuickPickRow,
  Section,
  ToggleRow,
} from "@/pages/subscriptions/controls";
import { Draft, toPayload } from "@/pages/subscriptions/draft";
import { EditorNodes } from "@/pages/subscriptions/editor-nodes";
import { EditorPreview } from "@/pages/subscriptions/editor-preview";
import {
  ChainRole,
  EditorRules,
  nameMatcher,
} from "@/pages/subscriptions/editor-rules";
import { expiryLabel, toDateInput } from "@/pages/subscriptions/parts";
import {
  SharedNotice,
  ownerText,
  subState,
  subscriptionLabel,
} from "@/pages/subscriptions/subscription-list";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  ModalBody,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { formatTraffic } from "@/utils/traffic";

type EditorPage = "basic" | "nodes" | "rules" | "preview";

function TermsEditor({
  draft,
  set,
  item,
  reset = false,
}: {
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
  item?: SubscriptionItem;
  reset?: boolean;
}) {
  const payload = toPayload(draft);
  const total = item && !reset ? item.uploadBytes + item.downloadBytes : 0;

  return (
    <>
      {item && (
        <dl className="grid grid-cols-2 gap-2 rounded-lg bg-default-50 px-3 py-2 text-sm tabular-nums">
          <div>
            <dt className="text-xs text-default-500">上传</dt>
            <dd>{formatTraffic(item.uploadBytes)}</dd>
          </div>
          <div>
            <dt className="text-xs text-default-500">下载</dt>
            <dd>{formatTraffic(item.downloadBytes)}</dd>
          </div>
        </dl>
      )}
      <div className="space-y-1">
        <label className="text-sm font-medium" htmlFor="sub-expire">
          到期日期
        </label>
        <QuickPickRow
          picks={[30, 90, 365].map((d) => ({
            label: d === 365 ? "1年" : `${d}天`,
            onPick: () =>
              set({ expire: toDateInput(Date.now() + d * 86400000) }),
          }))}
        >
          {/* appearance-none: iOS otherwise draws the date field
                      taller than a text field. */}
          <input
            className="block h-10 w-full appearance-none rounded-lg border border-divider bg-background px-2 text-left text-base sm:text-sm"
            id="sub-expire"
            max="9999-12-31"
            min="1970-01-02"
            type="date"
            value={draft.expire}
            onChange={(e) => set({ expire: e.target.value })}
          />
        </QuickPickRow>
        <div className="flex items-center justify-between text-xs text-default-500">
          {draft.expire ? "有效至所选日期当天结束" : "留空表示永久有效"}
          {draft.expire && (
            <button
              className="py-1 text-primary"
              type="button"
              onClick={() => set({ expire: "" })}
            >
              设为永久
            </button>
          )}
        </div>
      </div>
      <div className="space-y-1">
        <label className="text-sm font-medium" htmlFor="sub-limit">
          流量上限
        </label>
        <QuickPickRow
          picks={[50, 100, 500].map((g) => ({
            label: `${g}G`,
            onPick: () => set({ limitGB: String(g) }),
          }))}
        >
          <input
            className="block h-10 w-full rounded-lg border border-divider bg-background px-2 pr-9 text-base sm:text-sm"
            id="sub-limit"
            inputMode="decimal"
            placeholder="不限"
            value={draft.limitGB}
            onChange={(e) => set({ limitGB: e.target.value })}
          />
          <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 text-xs text-default-500">
            GB
          </span>
        </QuickPickRow>
        <div className="flex items-center justify-between gap-2 pt-1">
          <label className="text-sm" htmlFor="sub-reset-day">
            每月重置
          </label>
          <select
            className="h-10 rounded-lg border border-divider bg-background px-2 text-base sm:text-sm"
            id="sub-reset-day"
            value={draft.resetDay}
            onChange={(e) => set({ resetDay: Number(e.target.value) })}
          >
            <option value={0}>不重置</option>
            {Array.from({ length: 28 }, (_, i) => i + 1).map((d) => (
              <option key={d} value={d}>
                每月 {d} 号
              </option>
            ))}
          </select>
        </div>
        <p className="text-xs text-default-500">
          上限按上传和下载合计。留空或填 0 表示不限。
        </p>
      </div>

      {item &&
        Number.isSafeInteger(payload.trafficLimit) &&
        payload.trafficLimit >= 0 && (
          <p className="text-sm tabular-nums">
            保存后已用 {formatTraffic(total)} · 剩余{" "}
            {payload.trafficLimit
              ? formatTraffic(Math.max(0, payload.trafficLimit - total))
              : "不限"}
          </p>
        )}
      {payload.expireTime > 0 && payload.expireTime <= Date.now() && (
        <p className="text-sm text-danger">
          已过到期日，保存后这条订阅将无法使用。
        </p>
      )}
      {payload.trafficLimit > 0 && payload.trafficLimit <= total && (
        <p className="text-sm text-danger">
          已用 {formatTraffic(total)}
          ，达到或超过上限，保存后这条订阅将无法使用。
        </p>
      )}
    </>
  );
}

export interface SubscriptionEditor {
  mode: "new" | "copy" | "edit" | "terms" | "assign";
  original?: SubscriptionItem;
  owner?: number;
  reset?: boolean;
}

export function Editor({
  draft,
  edit,
  owner,
  inbounds,
  setReset,
  setDraft,
  groups,
  sources,
  ruleGroups,
  templates,
  saving,
  onSave,
  onClose,
}: {
  draft: Draft;
  edit: SubscriptionEditor;
  owner: string;
  inbounds: InboundApiItem[];
  setReset: (reset: boolean) => void;
  setDraft: (d: Draft) => void;
  groups: NodeGroupItem[];
  sources: RemoteSourceItem[];
  ruleGroups: SubRuleGroup[];
  templates: SubTemplate[];
  saving: boolean;
  onSave: () => void;
  onClose: () => void;
}) {
  const original = edit.original;
  const narrow = edit.mode === "terms" || edit.mode === "assign";
  const [preview, setPreview] = useState<SubPreview | null>(null);
  const [previewKind, setPreviewKind] = useState<SubTemplateSlot | null>(null);
  // Nodes to pick the chain from; loaded when the chain page opens and kept
  // while roles are picked (picking changes options, which drops preview).
  const [chainNodes, setChainNodes] = useState<SubPreviewItem[] | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [page, setPage] = useState<EditorPage>("basic");
  const o = draft.options;
  const setOpts = (patch: Partial<SubPipeline>) => {
    setDraft({ ...draft, options: { ...o, ...patch } });
    setPreview(null);
  };
  const set = (patch: Partial<Draft>) => {
    setDraft({ ...draft, ...patch });
    setPreview(null);
  };

  const setGroupIds = (groupIds: number[]) => {
    set({ groupIds });
    // The chain picks among the groups' nodes.
    setChainNodes(null);
  };
  const groupById = useMemo(
    () => new Map(groups.map((g) => [g.id, g])),
    [groups],
  );
  const pickedGroups = draft.groupIds
    .map((id) => groupById.get(id))
    .filter((g): g is NodeGroupItem => Boolean(g));
  const moveGroup = (i: number, delta: -1 | 1) => {
    const ids = [...draft.groupIds];

    [ids[i], ids[i + delta]] = [ids[i + delta], ids[i]];
    setGroupIds(ids);
  };

  const runPreview = async () => {
    // The chain editor lists the nodes dropping would hide too, so they
    // can be picked back in.
    const forChain = page === "rules" && o.chainDropUnused;

    setPreviewing(true);
    try {
      const res = await previewSubscription(
        toPayload(
          forChain
            ? { ...draft, options: { ...o, chainDropUnused: false } }
            : draft,
        ),
      );

      if (res.code !== 0) {
        toast.error(res.msg || "预览失败");

        return;
      }
      if (!forChain) setPreview(res.data);
      if (page === "rules") setChainNodes(res.data.items);
    } finally {
      setPreviewing(false);
    }
  };

  // The preview, and the rules page (for the chain node list), load by
  // themselves when opened.
  useEffect(() => {
    if (page === "preview" && !preview && !previewing) void runPreview();
    if (page === "rules" && !chainNodes && !previewing) void runPreview();
  }, [page, preview, chainNodes]);

  const sourceFilter = (id: number) => o.chainSourceFilters?.[id] ?? "";
  // The role a node gets from its source (narrowed by the source's name
  // filter) or being self-built, before any per-node choice.
  const groupRole = (n: SubPreviewItem): ChainRole => {
    if (n.sourceId) {
      const match = nameMatcher(sourceFilter(n.sourceId));

      if (match && !match(n.original)) return "";
      if (o.chainLandingSources.includes(n.sourceId)) return "landing";
      if (o.chainRelaySources.includes(n.sourceId)) return "relay";
    }

    return n.own && o.chainLandingOwn ? "landing" : "";
  };
  const pickedRole = (original: string): ChainRole | null =>
    o.chainLandingNames.includes(original)
      ? "landing"
      : o.chainRelayNames.includes(original)
        ? "relay"
        : o.chainNoneNames.includes(original)
          ? ""
          : null;
  const chainRole = (n: SubPreviewItem): ChainRole =>
    pickedRole(n.original) ?? groupRole(n);
  // A choice equal to what the source gives follows the source again.
  const setChainRole = (n: SubPreviewItem, role: ChainRole) => {
    const without = (list: string[]) => list.filter((x) => x !== n.original);
    const own = role !== groupRole(n);

    setOpts({
      chainLandingNames:
        own && role === "landing"
          ? [...without(o.chainLandingNames), n.original]
          : without(o.chainLandingNames),
      chainRelayNames:
        own && role === "relay"
          ? [...without(o.chainRelayNames), n.original]
          : without(o.chainRelayNames),
      chainNoneNames:
        own && role === ""
          ? [...without(o.chainNoneNames), n.original]
          : without(o.chainNoneNames),
      // Picking replaces the older name expressions.
      chainLanding: "",
      chainRelay: "",
    });
  };
  const setSourceRole = (id: number, role: ChainRole) => {
    const without = (list: number[]) => list.filter((x) => x !== id);

    const filters = { ...o.chainSourceFilters };

    if (!role) delete filters[id];
    setOpts({
      chainLandingSources:
        role === "landing"
          ? [...without(o.chainLandingSources), id]
          : without(o.chainLandingSources),
      chainRelaySources:
        role === "relay"
          ? [...without(o.chainRelaySources), id]
          : without(o.chainRelaySources),
      chainSourceFilters: filters,
      chainLanding: "",
      chainRelay: "",
    });
  };
  // Sources with nodes in the picked groups, and any already in the chain.
  const chainSources = sources.filter(
    (src) =>
      o.chainLandingSources.includes(src.id) ||
      o.chainRelaySources.includes(src.id) ||
      chainNodes?.some((n) => n.sourceId === src.id),
  );
  const picked = o.templates ?? {};
  const templateOn = Object.values(picked).some(Boolean);
  const setTemplate = (kind: SubTemplateSlot, id: number) =>
    setOpts({ templates: { ...picked, [kind]: id || undefined } });
  const chainPicked =
    o.chainLandingNames.length > 0 ||
    o.chainRelayNames.length > 0 ||
    o.chainLandingSources.length > 0 ||
    o.chainRelaySources.length > 0 ||
    o.chainLandingOwn;
  const chainCount = (role: ChainRole) =>
    chainNodes?.filter((n) => chainRole(n) === role).length ?? 0;
  const chainOn = chainNodes
    ? chainCount("landing") > 0 && chainCount("relay") > 0
    : chainPicked
      ? (o.chainLandingNames.length > 0 ||
          o.chainLandingSources.length > 0 ||
          o.chainLandingOwn) &&
        (o.chainRelayNames.length > 0 || o.chainRelaySources.length > 0)
      : Boolean(o.chainLanding && o.chainRelay);

  if (narrow && original) {
    const assigning = edit.mode === "assign";
    const used = original.uploadBytes + original.downloadBytes;

    return (
      <>
        <ModalHeader>{assigning ? "分配已有订阅" : "编辑订阅"}</ModalHeader>
        <ModalBody className="space-y-3">
          <div className="space-y-1 break-all">
            <p className="font-medium">
              {original.name} #{original.id}
            </p>
            <p className="text-sm text-default-500">
              {assigning ? `未分配 → ${owner}` : ownerText(original)} ·{" "}
              {subState(original)}
            </p>
          </div>
          {assigning && (
            <>
              <p className="text-sm">
                已用 {formatTraffic(used)} /{" "}
                {original.trafficLimit
                  ? formatTraffic(original.trafficLimit)
                  : "不限"}
                {" · "}剩余{" "}
                {original.trafficLimit
                  ? formatTraffic(Math.max(0, original.trafficLimit - used))
                  : "不限"}
                {" · "}
                {expiryLabel(original.expireTime)}
              </p>
              <p className="text-sm text-default-500">
                {edit.reset
                  ? "本期用量将清零，历史统计保留。"
                  : "默认沿用本期用量，已用部分会占用新成员的额度。"}
                分配后原链接立即失效，服务器同步后旧独立凭据无法建立新连接。订阅保留原启停状态，新成员只能查看交接后的完整时段。如需独立历史，请复制配置新建。
              </p>
              <SharedNotice inbounds={inbounds} items={[original]} />
              <Checkbox
                isSelected={edit.reset ?? false}
                onValueChange={setReset}
              >
                同时清零本期用量
              </Checkbox>
            </>
          )}
          <TermsEditor
            draft={draft}
            item={original}
            reset={edit.reset}
            set={set}
          />
          {!assigning && (
            <p className="text-xs text-default-500">
              修改名称、节点组或客户端模板，请从「更多」前往订阅管理。
            </p>
          )}
        </ModalBody>
        <ModalFooter>
          <Button variant="light" onPress={onClose}>
            取消
          </Button>
          <Button color="primary" isLoading={saving} onPress={onSave}>
            {assigning ? "分配并换发" : "保存"}
          </Button>
        </ModalFooter>
      </>
    );
  }

  return (
    <>
      <ModalHeader className="flex-col items-start gap-1">
        <h2 className="break-all text-lg font-bold">
          {draft.id
            ? `编辑订阅 #${draft.id}`
            : edit.mode === "copy"
              ? "复制配置"
              : "新建订阅"}{" "}
          · {owner}
        </h2>
        {edit.mode === "copy" && original && (
          <p className="break-all text-xs font-normal text-default-500">
            来源 {subscriptionLabel(original)}
            。使用独立链接，用量从零开始，请确认新到期日。
          </p>
        )}
      </ModalHeader>
      {/* A steady height, so switching pages doesn't resize the dialog. */}
      <ModalBody className="min-h-[min(65vh,34rem)] space-y-4">
        <div className="sticky top-0 z-10">
          <EditorTabs
            tabs={[
              { key: "basic", label: "基本" },
              {
                key: "nodes",
                label: "节点",
                badge: draft.groupIds.length || "",
              },
              {
                key: "rules",
                label: "客户端配置",
                badge: o.rules || chainOn || templateOn ? "开" : "",
              },
              {
                key: "preview",
                label: "预览",
                badge: preview ? preview.items.length : "",
              },
            ]}
            value={page}
            onChange={setPage}
          />
        </div>

        {page === "basic" && (
          <div className="space-y-4">
            <Section title="基本">
              <Input
                label="名称"
                placeholder="例如 我的手机 / 小明"
                value={draft.name}
                variant="bordered"
                onChange={(e) => set({ name: e.target.value })}
              />
              <button
                className="flex w-full items-center gap-3 rounded-md border border-input px-3 py-2 text-left text-sm transition-colors hover:bg-default-50"
                type="button"
                onClick={() => setPage("nodes")}
              >
                <span className="shrink-0 text-default-500">节点组</span>
                <span className="min-w-0 flex-1 break-all">
                  {pickedGroups
                    .map((g) => `${g.name}（${g.nodeCount} 个节点）`)
                    .join("、") || "还没有选择"}
                </span>
                <ChevronRight className="shrink-0 text-default-400" size={16} />
              </button>
              <p className="text-xs text-default-500">
                每条订阅有独立链接。停用、过期或超限时停止分发。
              </p>
              <TermsEditor
                draft={draft}
                item={edit.mode === "edit" ? original : undefined}
                set={set}
              />
            </Section>
            <Input
              label="备注"
              placeholder="可选"
              value={draft.remark}
              variant="bordered"
              onChange={(e) => set({ remark: e.target.value })}
            />
            <ToggleRow
              hint="在节点列表里加两个占位节点，名字显示到期日期和剩余流量，给不显示订阅信息的客户端看；它们连不上，不要选。停用、到期或流量用完后，订阅只返回一个写明原因的占位节点（不受这个开关影响）"
              id="sub-info-nodes"
              label="在节点列表显示到期和流量"
              value={!!o.infoNodes}
              onChange={(infoNodes) => setOpts({ infoNodes })}
            />
          </div>
        )}

        {page === "nodes" && (
          <EditorNodes
            draft={draft}
            groups={groups}
            moveGroup={moveGroup}
            pickedGroups={pickedGroups}
            setGroupIds={setGroupIds}
          />
        )}

        {page === "rules" && (
          <EditorRules
            chainCount={chainCount}
            chainNodes={chainNodes}
            chainOn={chainOn}
            chainRole={chainRole}
            chainSources={chainSources}
            o={o}
            picked={picked}
            pickedRole={pickedRole}
            ruleGroups={ruleGroups}
            setChainRole={setChainRole}
            setOpts={setOpts}
            setSourceRole={setSourceRole}
            setTemplate={setTemplate}
            sourceFilter={sourceFilter}
            templateOn={templateOn}
            templates={templates}
          />
        )}

        {page === "preview" && (
          <EditorPreview
            preview={preview}
            previewKind={previewKind}
            previewing={previewing}
            runPreview={runPreview}
            setPreviewKind={setPreviewKind}
          />
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="light" onPress={onClose}>
          取消
        </Button>
        <Button color="primary" isLoading={saving} onPress={onSave}>
          保存
        </Button>
      </ModalFooter>
    </>
  );
}
