import type {
  OverriddenExit,
  PolicyEntry,
  RoutePolicy,
  SplitHit,
} from "@/api/routing-policies";
import type { SplitRule } from "@/api/types";

import { useEffect, useState } from "react";
import toast from "react-hot-toast";
import { useLocation, useNavigate } from "react-router-dom";
import { ChevronRight, Copy, Pencil, Plus, Trash2, Users } from "lucide-react";

import { type PolicyData, rulesForMembers, toPolicyData } from "./policy-data";
import { PolicyTrial } from "./policy-trial";

import { getInboundList, getKernelCapabilities } from "@/api";
import { getMembers } from "@/api/members";
import {
  deleteRoutePolicy,
  getRoutePolicies,
  getPolicyEntries,
  saveRoutePolicy,
} from "@/api/routing-policies";
import { AnimatedPage } from "@/components/animated-page";
import { EmptyHint, PageHeader } from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import { markPageCached, useCachedState } from "@/hooks/use-cached-state";
import { useLatestRequest } from "@/hooks/use-latest-request";
import { useVisiblePolling } from "@/hooks/use-visible-polling";
import { SplitRulesEditor } from "@/pages/nodes/split-rules";
import { TargetButton, TargetPicker } from "@/pages/nodes/target-picker";
import { policyField, policyModal } from "@/pages/nodes/split-targets";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

const PAGE = "policies";

type Dialog = "new" | "edit" | "copy" | "assign" | "delete";
type Save = (
  p: RoutePolicy,
  confirmRemoval?: boolean,
) => Promise<string | void>;

function PolicyDialog({
  mode,
  policy,
  data,
  save,
  busy,
  onClose,
  onRemove,
}: {
  mode: Dialog;
  policy?: RoutePolicy;
  data: PolicyData;
  save: Save;
  busy: boolean;
  onClose: () => void;
  onRemove: (p: RoutePolicy) => Promise<string | void>;
}) {
  const base = policy ?? {
    id: 0,
    name: "",
    outboundId: 0,
    memberIds: [],
    splitRules: [],
  };
  const [name, setName] = useState(
    mode === "new" ? "" : base.name + (mode === "copy" ? " 副本" : ""),
  );
  const [outboundId, setOutboundId] = useState(
    mode === "new" ? 0 : base.outboundId,
  );
  const [ids, setIds] = useState<number[]>(base.memberIds);
  const [picking, setPicking] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [error, setError] = useState("");
  const labels = {
    new: "新建策略",
    copy: "复制策略",
    edit: "编辑策略",
    assign: "分配成员",
    delete: "删除策略",
  };
  const creating = mode === "copy" || mode === "new";
  const taken = new Map(
    data.policies
      .filter((p) => p.id !== base.id)
      .flatMap((p) => p.memberIds.map((id) => [id, p.name] as const)),
  );
  const removed = data.members.filter(
    (m) => base.memberIds.includes(m.id) && !ids.includes(m.id),
  );
  const assigned = data.members.filter(
    (m) => base.memberIds.includes(m.id) && m.enabled,
  );
  const {
    named: skipped,
    changes,
    remaining,
  } = rulesForMembers(base.splitRules, ids, data.members);
  const canDelete = base.memberIds.length === 0;
  const submit = async () => {
    setError("");
    if (mode === "delete") {
      const message = await onRemove(base);

      if (message) setError(message);

      return;
    }
    if (mode === "assign" && removed.length && !confirmed) {
      setConfirmed(true);

      return;
    }
    const input: RoutePolicy = creating
      ? {
          id: 0,
          name: name.trim(),
          outboundId,
          memberIds: [],
          splitRules:
            mode === "new"
              ? []
              : base.splitRules.filter((r) => r.memberScope !== "selected"),
        }
      : {
          ...base,
          name: name.trim(),
          outboundId,
          memberIds: ids,
          splitRules: remaining,
        };
    const message = await save(input, confirmed);

    if (message) setError(message);
  };
  const primary =
    mode === "delete"
      ? "删除策略"
      : mode === "assign" && removed.length
        ? confirmed
          ? "确认解除"
          : "核对变更"
        : creating
          ? labels[mode]
          : "保存";

  return (
    <Modal
      isOpen
      classNames={{ base: policyModal }}
      isDismissable={false}
      scrollBehavior="inside"
      size="md"
      onOpenChange={(open) => !open && !busy && onClose()}
    >
      <ModalContent>
        <ModalHeader>{labels[mode]}</ModalHeader>
        <ModalBody className="space-y-2 break-all text-sm">
          {mode === "delete" ? (
            <p>
              {canDelete
                ? `删除「${base.name}」及其中的 ${base.splitRules.length} 条规则？`
                : "请先解除全部成员的分配，包括已停用的账号。"}
            </p>
          ) : mode === "assign" ? (
            <>
              <p className="font-medium">{base.name}</p>
              {!confirmed && (
                <div className="divide-y divide-divider">
                  {data.members.map((m) => {
                    const allocated = base.memberIds.includes(m.id);
                    const status = taken.has(m.id)
                      ? "已分配「" + taken.get(m.id) + "」，请先解除"
                      : !m.enabled
                        ? "已停用"
                        : !m.subscriptionIds.length
                          ? "无订阅"
                          : "";

                    return (
                      <div
                        key={m.id}
                        className="flex min-h-11 items-center py-2"
                      >
                        <Checkbox
                          isDisabled={
                            busy ||
                            taken.has(m.id) ||
                            (!m.enabled && !allocated)
                          }
                          isSelected={ids.includes(m.id)}
                          onValueChange={(on) => {
                            setError("");
                            setIds(
                              on
                                ? [...ids, m.id]
                                : ids.filter((id) => id !== m.id),
                            );
                          }}
                        >
                          <span>{m.username}</span>
                          {status && (
                            <span className="ml-2 text-xs text-default-500">
                              {status}
                            </span>
                          )}
                        </Checkbox>
                      </div>
                    );
                  })}
                </div>
              )}
              {confirmed && (
                <>
                  <p>
                    解除 {removed.map((m) => m.username).join("、")}{" "}
                    的分配，恢复按节点规则处理。更换策略需重新分配。
                  </p>
                  {!!changes.length && (
                    <ul className="space-y-1 rounded-lg bg-warning/10 p-3">
                      {changes.map((line) => (
                        <li key={line}>{line}</li>
                      ))}
                    </ul>
                  )}
                </>
              )}
              <p className="text-xs leading-5 text-default-500">
                每人只能有一条策略。分配后，支持识别成员的入口只执行本策略，未命中时走策略默认去向。
              </p>
            </>
          ) : (
            <>
              <label className="block space-y-1.5">
                <span>策略名称</span>
                <input
                  className={policyField}
                  maxLength={100}
                  placeholder="例如 日常分流"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <div className="space-y-1.5">
                <p>默认去向</p>
                <TargetButton
                  missing={
                    !!outboundId &&
                    !data.targets.some((t) => t.id === outboundId)
                  }
                  targets={data.targets}
                  value={String(outboundId || "direct")}
                  onPress={() => setPicking(true)}
                />
              </div>
              {picking && (
                <TargetPicker
                  isOpen
                  targets={data.targets.filter((t) => t.enabled)}
                  title="默认去向"
                  value={String(outboundId || "direct")}
                  onClose={() => setPicking(false)}
                  onPick={(value) =>
                    setOutboundId(value === "direct" ? 0 : Number(value))
                  }
                />
              )}
              {mode === "copy" && (
                <div className="space-y-1 rounded-lg bg-default-50 p-3 text-sm">
                  <p>保留默认去向和通用规则的入口限制，不分配成员。</p>
                  {skipped.length > 0 && (
                    <p>跳过指定成员的规则，含{skipped.join("、")}。</p>
                  )}
                </div>
              )}
              {mode === "edit" && !!assigned.length && (
                <p className="text-xs text-default-500">
                  更改将影响 {assigned.map((m) => m.username).join("、")}。
                </p>
              )}
            </>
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
            onPress={
              confirmed
                ? () => {
                    setConfirmed(false);
                    setError("");
                  }
                : onClose
            }
          >
            {confirmed ? "返回" : "取消"}
          </Button>
          <Button
            color={mode === "delete" || confirmed ? "danger" : "primary"}
            isDisabled={mode === "delete" ? !canDelete : !name.trim()}
            isLoading={busy}
            onPress={submit}
          >
            {primary}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

export function RoutingPolicies() {
  // A revisit shows the last data at once and reloads in the background.
  const [data, setData] = useCachedState<PolicyData | undefined>(
    PAGE,
    "data",
    undefined,
  );
  const [loadError, setLoadError] = useState("");
  const location = useLocation();
  const navigate = useNavigate();
  const focus = (location.state as { policy?: number } | null)?.policy;
  const [selectedId, setSelectedId] = useState<number | undefined>(focus);
  const [dialog, setDialog] = useState<Dialog>();
  const [busy, setBusy] = useState(false);
  const [sorting, setSorting] = useState(false);
  const [hits, setHits] = useState<SplitHit[]>([]);
  const locked = busy || sorting;

  const beginLoad = useLatestRequest(PAGE);
  const load = async () => {
    const isLatest = beginLoad();

    setLoadError("");
    const [policies, members, inbounds, caps, entries] = await Promise.all([
      getRoutePolicies(),
      getMembers(),
      getInboundList(),
      getKernelCapabilities(),
      getPolicyEntries(),
    ]);

    // Asked again after an edit: this may be from before it.
    if (!isLatest()) return;
    const failure = [policies, members, inbounds, caps, entries].find(
      (res) => res.code !== 0,
    );

    if (failure) {
      setLoadError(failure.msg || "加载策略失败");

      return;
    }
    setData(
      toPolicyData({
        policies: policies.data,
        members: members.data,
        inbounds: inbounds.data,
        caps: caps.data,
        entries: entries.data,
      }),
    );
    markPageCached(PAGE);
  };

  useEffect(() => {
    void load();
  }, []);
  // Exits go down and come back while the page is open. Nothing else is taken
  // over: it may be in the middle of an edit.
  useVisiblePolling(
    async () => {
      const res = await getRoutePolicies();

      if (res.code !== 0) return;
      setData(
        (prev) =>
          prev && {
            ...prev,
            policies: prev.policies.map((p) => {
              const now = res.data.find((v) => v.id === p.id);

              if (now?.updatedTime !== p.updatedTime) return p;

              return {
                ...p,
                exitProblems: now?.exitProblems,
                overridden: now?.overridden,
              };
            }),
          },
      );
    },
    15_000,
    !!data && !dialog && !locked,
  );
  useEffect(() => {
    if (!focus) return;
    setSelectedId(focus);
    setHits([]);
    navigate(location.pathname, { replace: true });
  }, [focus, location.pathname, navigate]);
  const save: Save = async (input, confirmRemoval) => {
    setBusy(true);
    const res = await saveRoutePolicy(input, confirmRemoval);

    if (res.code !== 0) {
      setBusy(false);

      return res.msg || "保存策略失败";
    }
    if (res.msg && res.msg !== "操作成功") toast(res.msg, { duration: 8000 });
    if (!res.msg || res.msg === "操作成功") toast.success("已保存策略");
    setDialog(undefined);
    await load();
    setSelectedId(res.data.id);
    setBusy(false);
  };
  const remove = async (p: RoutePolicy) => {
    setBusy(true);
    const res = await deleteRoutePolicy(p);

    if (res.code !== 0) {
      setBusy(false);

      return res.msg || "删除策略失败";
    }
    toast.success("已删除策略");
    setDialog(undefined);
    await load();
    setBusy(false);
  };
  const failed = loadError && (
    <EmptyHint
      action={{ key: "reload", label: "重新加载", onPress: () => void load() }}
      text={loadError}
    />
  );

  if (!data) return failed || <PageLoadingState message="正在加载策略…" />;
  const { policies, members, targets, entries, categories } = data;
  const policy = policies.find((p) => p.id === selectedId) ?? policies[0];
  const assigned = members.filter((m) => policy?.memberIds.includes(m.id));
  const exit = targets.find((t) => t.id === policy?.outboundId);
  const entryName = (entry: PolicyEntry) =>
    targets.find((t) => t.id === entry.id)?.name || "#" + entry.id;
  const defaultHit = hits.some((h) => !h.position);
  const exitDown = policy?.exitProblems?.find((p) => p.default);
  const keepExit = async (o: OverriddenExit) => {
    const splitRules = policy.splitRules.slice();
    const own: SplitRule = {
      allTargets: true,
      memberScope: "all",
      inboundScope: "selected",
      inboundIds: [o.id],
      action: "proxy",
      outboundId: o.exitId,
      remark: `「${o.name}」沿用节点自己的出口`,
    };
    // 0 is the default: the new rule goes to the end. A rule for this entry
    // alone gets the other exit, one for several gets the new one before it.
    const at = o.rule ? o.rule - 1 : splitRules.length;
    const alone = o.rule > 0 && splitRules[at].inboundIds?.length === 1;

    splitRules.splice(at, alone ? 1 : 0, own);
    const message = await save({ ...policy, splitRules });

    if (message) toast.error(message, { duration: 8000 });
  };

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <div>
        <PageHeader
          primary={{
            key: "new",
            label: "新建策略",
            icon: <Plus size={16} />,
            disabled: locked,
            onPress: () => setDialog("new"),
          }}
          title="策略管理"
        />
        {failed && <div className="mb-4">{failed}</div>}
        {!policy ? (
          <EmptyHint text="还没有策略，成员当前按各节点的规则连接。" />
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <select
                aria-label="当前策略"
                className={
                  policyField + " max-w-sm flex-1 !text-base font-medium"
                }
                disabled={locked}
                value={policy.id}
                onChange={(e) => {
                  setSelectedId(Number(e.target.value));
                  setHits([]);
                }}
              >
                {policies.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                    {p.exitProblems?.length ? "（出口不可用）" : ""}
                  </option>
                ))}
              </select>
              <div className="flex shrink-0 items-center">
                <Button
                  isDisabled={locked}
                  size="sm"
                  startContent={<Pencil size={14} />}
                  variant="light"
                  onPress={() => setDialog("edit")}
                >
                  编辑
                </Button>
                <Button
                  isDisabled={locked}
                  size="sm"
                  startContent={<Copy size={14} />}
                  variant="light"
                  onPress={() => setDialog("copy")}
                >
                  复制
                </Button>
                <Button
                  isIconOnly
                  aria-label="删除策略"
                  isDisabled={locked}
                  size="sm"
                  variant="light"
                  onPress={() => setDialog("delete")}
                >
                  <Trash2 size={15} />
                </Button>
              </div>
            </div>
            <section className="qz-card mt-4 px-5 py-4">
              <div className="mb-1 flex items-center justify-between gap-2">
                <h2 className="flex items-center gap-2 text-sm font-medium">
                  <Users className="text-primary" size={16} />
                  适用成员
                </h2>
                <Button
                  color="primary"
                  isDisabled={locked}
                  size="sm"
                  variant="light"
                  onPress={() => setDialog("assign")}
                >
                  分配成员
                </Button>
              </div>
              {!assigned.length && (
                <p className="py-1 text-sm text-default-500">
                  尚未分配，本策略暂不生效。
                </p>
              )}
              {assigned.map((member) => {
                const eligible = entries.filter((e) =>
                  e.activeIds.includes(member.id),
                );
                const unavailable = entries.filter(
                  (e) => e.memberIds.includes(member.id) && !!e.reason,
                );
                const hasEntry = entries.some(
                  (e) =>
                    e.memberIds.includes(member.id) && e.eligible && !e.reason,
                );
                const reason = !member.enabled
                  ? "已停用"
                  : !member.subscriptionIds.length
                    ? "没有订阅"
                    : !eligible.length
                      ? hasEntry
                        ? "订阅已停用、过期或用量已满"
                        : "没有可用的独立入口"
                      : "";

                return (
                  <div
                    key={member.id}
                    className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-1 text-sm"
                  >
                    <span className="min-w-16 break-all font-medium">
                      {member.username}
                    </span>
                    <span className="flex min-w-0 flex-1 flex-wrap gap-x-4 basis-44 break-all text-xs leading-5 text-default-500">
                      {reason || eligible.map(entryName).join("、")}
                      {unavailable.length > 0 && (
                        <span className="block">
                          不参与分流 ·{" "}
                          {unavailable
                            .map((e) => entryName(e) + "（" + e.reason + "）")
                            .join("、")}
                        </span>
                      )}
                    </span>
                  </div>
                );
              })}
              {!!assigned.length && (
                <p className="mt-2 border-t border-divider pt-2 text-xs leading-5 text-default-500">
                  独立入口只使用此策略，未命中时走默认去向。
                </p>
              )}
              {!!assigned.length &&
                policy.overridden?.map((o) => (
                  <div
                    key={o.id}
                    className="mt-2 flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-lg bg-warning/10 px-3 py-2 text-xs leading-5"
                  >
                    <span className="min-w-0 flex-1 basis-64 break-all">
                      「{o.name}」设了出口「{o.exitName}
                      」，对这些成员不生效：
                      {o.rule ? `第 ${o.rule} 条规则` : "本策略的默认去向"}
                      {o.goes === "拦截"
                        ? "拦截了它的流量。"
                        : `让它的流量走「${o.goes}」。`}
                    </span>
                    <Button
                      isDisabled={locked}
                      size="sm"
                      variant="bordered"
                      onPress={() => void keepExit(o)}
                    >
                      保留节点的出口
                    </Button>
                  </div>
                ))}
            </section>
            {!sorting && (
              <PolicyTrial
                key={`trial-${policy.id}-${policy.updatedTime}`}
                entries={entries}
                hits={hits}
                members={assigned}
                policy={policy}
                targets={targets}
                onResult={setHits}
              />
            )}
            <SplitRulesEditor
              key={`${policy.id}-${policy.updatedTime}`}
              busy={busy}
              categories={categories}
              hits={hits}
              policyId={policy.id}
              problems={policy.exitProblems}
              rules={policy.splitRules}
              scope={{ members: assigned, entries }}
              targets={targets}
              onChange={(rules) => save({ ...policy, splitRules: rules })}
              onSorting={(active) => {
                setSorting(active);
                setHits([]);
              }}
            />
            <button
              className={`qz-card qz-card-hover mt-3 flex w-full items-center gap-3 px-5 py-3.5 text-sm ${defaultHit ? "!border-primary/40 !bg-primary/10" : ""}`}
              disabled={locked}
              type="button"
              onClick={() => setDialog("edit")}
            >
              <span className="shrink-0">默认去向</span>
              {defaultHit && (
                <span className="text-xs text-default-500">试算结果</span>
              )}
              <span
                className={`ml-auto break-all text-right font-medium ${exitDown ? "text-danger" : "text-primary"}`}
              >
                {policy.outboundId ? (exit?.name ?? "出口缺失") : "直连"}
                {exitDown && ` · ${exitDown.reason}`}
              </span>
              <ChevronRight className="shrink-0 text-default-400" size={15} />
            </button>
          </>
        )}
        {dialog && (
          <PolicyDialog
            busy={busy}
            data={data}
            mode={dialog}
            policy={policy}
            save={save}
            onClose={() => setDialog(undefined)}
            onRemove={remove}
          />
        )}
      </div>
    </AnimatedPage>
  );
}
