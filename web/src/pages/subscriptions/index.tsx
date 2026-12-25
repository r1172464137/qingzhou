import type {
  NodeGroupDraft,
  NodeGroupItem,
  RemoteSourceItem,
  SubRuleGroup,
  SubTemplate,
  SubscriptionItem,
} from "@/api";
import type { MemberList } from "@/api/members";
import type { RoutePolicy } from "@/api/routing-policies";
import type { InboundApiItem, KernelApiItem } from "@/api/types";
import type { SubAction } from "@/pages/subscriptions/subscription-list";

import { X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import toast from "react-hot-toast";
import { useLocation, useNavigate } from "react-router-dom";

import {
  changeSubscription,
  deleteSubscription,
  getInboundList,
  getKernelList,
  getNodeGroups,
  getRemoteSources,
  getSubTemplates,
  getSubscriptions,
  orderNodeGroups,
  resetSubscription,
  resetSubscriptionTraffic,
  saveSubscription,
} from "@/api";
import { getMembers } from "@/api/members";
import { subOrigin } from "@/api/network";
import { getRoutePolicies } from "@/api/routing-policies";
import { AnimatedPage } from "@/components/animated-page";
import {
  EmptyHint,
  PageHeader,
  PageTabs,
  PageToolbar,
} from "@/components/page-kit";
import { PageLoadingState } from "@/components/page-state";
import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useLatestRequest } from "@/hooks/use-latest-request";
import { toPolicies } from "@/pages/policies/policy-data";
import { SubscriptionDetail } from "@/pages/subscriptions/detail";
import {
  Draft,
  draftFrom,
  startGroup,
  toPayload,
} from "@/pages/subscriptions/draft";
import { Editor, SubscriptionEditor } from "@/pages/subscriptions/editor";
import {
  NodeGroupEditor,
  NodeGroupList,
  groupDraftFrom,
} from "@/pages/subscriptions/node-groups";
import { expiryLabel, modalBase } from "@/pages/subscriptions/parts";
import {
  SharedNotice,
  SubscriptionList,
  ownerText,
  subState,
  subscriptionLabel,
} from "@/pages/subscriptions/subscription-list";
import { TemplatesModal } from "@/pages/subscriptions/templates";
import { Members } from "@/pages/users";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { formatTraffic } from "@/utils/traffic";

const PAGE = "subscription";

export default function SubscriptionPage({
  membersOnly = false,
}: {
  membersOnly?: boolean;
}) {
  const location = useLocation();
  const navigate = useNavigate();
  const focus = location.state as {
    subscription?: number;
    edit?: number;
  } | null;
  // A revisit shows the last data at once and reloads in the background.
  const [loading, setLoading] = useState(() => !pageCached(PAGE));
  const [subs, setSubs] = useCachedState<SubscriptionItem[]>(PAGE, "subs", []);
  const [regions, setRegions] = useCachedState<string[]>(PAGE, "regions", []);
  const [ruleGroups, setRuleGroups] = useCachedState<SubRuleGroup[]>(
    PAGE,
    "ruleGroups",
    [],
  );
  const [inbounds, setInbounds] = useCachedState<InboundApiItem[]>(
    PAGE,
    "inbounds",
    [],
  );
  const [sources, setSources] = useCachedState<RemoteSourceItem[]>(
    PAGE,
    "sources",
    [],
  );
  const [groups, setGroups] = useCachedState<NodeGroupItem[]>(
    PAGE,
    "groups",
    [],
  );
  const [groupDraft, setGroupDraft] = useState<NodeGroupDraft | null>(null);
  const [tab, setTab] = useState<"subs" | "groups">("subs");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("全部");
  const [accounts, setAccounts] = useCachedState<MemberList | undefined>(
    PAGE,
    "accounts",
    undefined,
  );
  const [policies, setPolicies] = useCachedState<RoutePolicy[] | undefined>(
    PAGE,
    "policies",
    undefined,
  );
  const [failed, setFailed] = useState("");
  /** null: the panel could not tell. */
  const [kernels, setKernels] = useCachedState<KernelApiItem[] | null>(
    PAGE,
    "kernels",
    [],
  );
  const [notice, setNotice] = useState<{
    text: string;
    items: SubscriptionItem[];
    entries: InboundApiItem[];
  }>();
  const selected = (accounts?.items ?? []).find(
    (m) => m.id === Number(new URLSearchParams(location.search).get("member")),
  );
  const [edit, setEdit] = useState<SubscriptionEditor>({ mode: "new" });
  const [picker, setPicker] = useState<
    "add" | "copy" | "assign" | "owner" | null
  >(null);
  const [source, setSource] = useState<SubscriptionItem>();
  const [resumeAfterGroup, setResumeAfterGroup] = useState(false);
  const openEditor = (
    mode: SubscriptionEditor["mode"],
    original?: SubscriptionItem,
    owner?: number,
  ) => {
    const form = draftFrom(original, sources, startGroup(groups, subs));

    if (mode === "new" && !groups.length) {
      setResumeAfterGroup(true);
      setGroupDraft(groupDraftFrom());
      setPicker(null);

      return;
    }
    setEdit({ mode, original, owner });
    setPicker(null);
    if (mode === "copy") {
      setDraft({
        ...form,
        id: undefined,
        expectedTime: undefined,
        enabled: true,
        remark: "",
        expire: "",
        expireTime: 0,
        assignTo: owner,
      });

      return;
    }
    if (mode === "new") {
      const name = accounts?.items.find((m) => m.id === owner)?.username ?? "";

      setDraft({ ...form, name, assignTo: owner });

      return;
    }
    setDraft(form);
  };
  const [draft, setDraft] = useState<Draft | null>(null);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState<SubscriptionItem | null>(null);
  const [detailTab, setDetailTab] = useState<"import" | "traffic">("import");
  // The subscription whose QR code is open in the detail dialog.
  const [qrFor, setQrFor] = useState<number | null>(null);

  useEffect(() => {
    if (!detail) setDetailTab("import");
  }, [detail]);
  const [confirmation, setConfirmation] = useState<{
    action: "reset" | "delete" | "unbind" | "toggle" | "traffic";
    item: SubscriptionItem;
  }>();
  const confirm = confirmation?.action;
  const target = confirmation?.item;
  const [templates, setTemplates] = useCachedState<SubTemplate[]>(
    PAGE,
    "templates",
    [],
  );
  const [templatesOpen, setTemplatesOpen] = useState(false);
  const loadTemplates = useCallback(async () => {
    try {
      const res = await getSubTemplates();

      if (res.code === 0) setTemplates(res.data ?? []);
    } catch {}
  }, []);
  const beginLoad = useLatestRequest(PAGE);
  const load = useCallback(async () => {
    const isLatest = beginLoad();
    const [inRes, srcRes, groupRes, memberRes, policyRes, subRes, kernelRes] =
      await Promise.all([
        getInboundList(),
        getRemoteSources(),
        getNodeGroups(),
        getMembers(),
        membersOnly ? getRoutePolicies() : undefined,
        getSubscriptions(),
        getKernelList(),
      ]);

    // Asked again after an edit: this may be from before it.
    if (!isLatest()) return;
    setLoading(false);
    setKernels(kernelRes.code === 0 ? kernelRes.data : null);
    const error = [subRes, inRes, memberRes, groupRes, srcRes, policyRes].find(
      (res) => res && res.code !== 0,
    );

    if (error) {
      setFailed(error.msg || "无法读取订阅与账号信息");

      return;
    }
    setFailed("");
    setSubs(subRes.data.items);
    setRegions(subRes.data.regions);
    setRuleGroups(subRes.data.ruleGroups);
    setAccounts(memberRes.data);
    if (policyRes) setPolicies(toPolicies(policyRes.data));
    setSources(srcRes.data);
    setGroups(groupRes.data.items);
    setInbounds(inRes.data);
    markPageCached(PAGE);
  }, [
    setSubs,
    setRegions,
    setRuleGroups,
    setSources,
    setGroups,
    setInbounds,
    membersOnly,
    beginLoad,
  ]);

  useEffect(() => {
    load();
    void loadTemplates();
  }, [load, loadTemplates]);

  useEffect(() => {
    if (loading || failed || (!focus?.subscription && !focus?.edit)) return;
    const item = subs.find((s) => s.id === (focus.edit ?? focus.subscription));

    if (item && focus.edit) {
      setEdit({ mode: "edit", original: item });
      setDraft(draftFrom(item, sources));
    }
    if (item && !focus.edit) setDetail(item);
    navigate(location.pathname + location.search, { replace: true });
  }, [
    loading,
    failed,
    focus,
    subs,
    sources,
    groups,
    navigate,
    location.pathname,
    location.search,
  ]);

  /** Shows a saved row at once; what depends on it comes with the reload. */
  const showRow = (row: SubscriptionItem | null) => {
    if (row)
      setSubs((prev) =>
        prev.some((s) => s.id === row.id)
          ? prev.map((s) => (s.id === row.id ? row : s))
          : [...prev, row],
      );
    void load();
  };

  const url = (s: SubscriptionItem, format = "") =>
    `${subOrigin()}${s.path}${format ? `?format=${format}` : ""}`;

  const showResult = (
    msg: string,
    ok: string,
    items: SubscriptionItem[] = [],
    entries = inbounds,
  ) => {
    const partial = msg && msg !== "操作成功";

    if (partial || items.some((s) => s.sharedIds.length)) {
      setNotice({
        text: partial
          ? `${ok}。${msg}${items.length ? "。同步前，旧独立凭据仍可能建立新连接。" : ""}`
          : ok,
        items,
        entries,
      });

      return;
    }
    setNotice(undefined);
    toast.success(ok);
  };

  const save = async () => {
    if (!draft || saving) return;
    const payload = toPayload(draft);

    if (
      !Number.isSafeInteger(payload.trafficLimit) ||
      payload.trafficLimit < 0 ||
      !/^\s*(?:\d+(?:\.\d*)?|\.\d+)?\s*$/.test(draft.limitGB)
    ) {
      toast.error("请输入有效的流量上限");

      return;
    }
    const { trafficLimit, expireTime, resetDay } = payload;

    setSaving(true);
    try {
      const res =
        edit.original && (edit.mode === "terms" || edit.mode === "assign")
          ? await changeSubscription(edit.original, {
              terms: { trafficLimit, expireTime, resetDay },
              assignTo: edit.mode === "assign" ? edit.owner : undefined,
              reset: edit.reset,
            })
          : await saveSubscription(payload);

      if (res.code !== 0) {
        toast.error(res.msg || "保存失败");

        return;
      }
      showResult(
        res.msg,
        edit.mode === "assign"
          ? "已分配，原链接已失效"
          : draft.id
            ? "已保存"
            : "已创建订阅",
        edit.mode === "assign" && edit.original ? [edit.original] : [],
      );
      setDraft(null);
      showRow(res.data);
    } finally {
      setSaving(false);
    }
  };

  const act = (action: SubAction, s: SubscriptionItem) => {
    if (action === "settings")
      return navigate("/subscription", { state: { edit: s.id } });
    if (action === "edit") return openEditor(membersOnly ? "terms" : "edit", s);
    if (action === "copy") return openEditor("copy", s);
    if (action === "assign") {
      setSource(s);
      setPicker("owner");

      return;
    }
    if (action !== "detail" && action !== "qr") {
      setConfirmation({ action, item: s });

      return;
    }
    setQrFor(action === "qr" ? s.id : null);
    setDetail(s);
  };

  /** Swaps two groups by id, so it works on a search-filtered list too. */
  const moveGroup = async (a: number, b: number) => {
    const next = [...groups];
    const i = next.findIndex((g) => g.id === a);
    const j = next.findIndex((g) => g.id === b);

    if (i < 0 || j < 0) return;
    [next[i], next[j]] = [next[j], next[i]];
    setGroups(next);
    const res = await orderNodeGroups(next.map((g) => g.id));

    if (res.code !== 0) {
      toast.error(res.msg || "排序失败");
      await load();
    }
  };

  const runConfirm = async () => {
    if (!target || !confirm || saving) return;
    setSaving(true);
    const actions = {
      reset: () => resetSubscription(target.id, target.updatedTime),
      delete: () => deleteSubscription(target.id, target.updatedTime),
      traffic: () => resetSubscriptionTraffic(target.id, target.updatedTime),
      unbind: () => changeSubscription(target, { assignTo: 0 }),
      toggle: () => changeSubscription(target, { enabled: !target.enabled }),
    };
    const res = await actions[confirm]();

    setSaving(false);
    if (res.code !== 0) {
      toast.error(res.msg || "操作失败");

      return;
    }
    const revoked =
      confirm === "delete" || confirm === "reset" || confirm === "unbind";
    const ok = revoked
      ? "原链接已失效"
      : confirm === "toggle" && target.enabled
        ? "订阅已停用"
        : "已保存";

    showResult(
      res.msg,
      ok,
      revoked || (confirm === "toggle" && target.enabled) ? [target] : [],
    );
    setConfirmation(undefined);
    setDetail(null);
    if (confirm === "delete")
      setSubs((prev) => prev.filter((s) => s.id !== target.id));
    showRow(res.data);
  };

  if (loading) return <PageLoadingState message="正在加载..." />;
  const unsynced = kernels?.filter(
    (k) => k.status === "error" || k.status === "pending" || !k.synced,
  );
  const q = query.trim().toLowerCase();
  const shownSubs = subs.filter((s) => {
    if (membersOnly) return s.userId === selected?.id;
    if (filter === "未分配" && s.userId) return false;
    if (filter !== "全部" && filter !== "未分配" && filter !== subState(s))
      return false;

    return `${s.name} #${s.id} ${s.userName ?? ""} ${s.remark}`
      .toLowerCase()
      .includes(q);
  });
  const shownGroups = q
    ? groups.filter((g) => g.name.toLowerCase().includes(q))
    : groups;
  const choices = picker === "assign" ? subs.filter((s) => !s.userId) : subs;
  const confirmLabels = {
    traffic: "重置本期流量",
    reset: "重置链接与凭据",
    delete: "删除订阅",
    unbind: "解除分配",
    toggle: target?.enabled ? "停用订阅" : "启用订阅",
  };
  const messages = {
    traffic: "本期用量将从零开始，保留历史统计和当前归属。",
    delete:
      "链接、计数和历史将一并删除，统计合计会改变。如需保留历史，请改为停用订阅。",
    reset: "旧链接立即失效。请重新导入新链接。",
    unbind:
      "原链接立即失效，订阅保留启停状态、设置及历史。重新分配时可清零本期用量。",
    toggle: target?.enabled
      ? "停止分发这条订阅，保留归属、用量和历史。"
      : "仍须满足额度和到期条件才能使用。",
  };

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader title={membersOnly ? "用户管理" : "订阅管理"} />
      {notice && (
        <div
          className="mb-4 space-y-2 rounded-xl border border-warning/40 bg-warning/10 p-3 text-sm"
          role="alert"
        >
          <div className="flex items-start justify-between gap-3">
            <span className="whitespace-pre-line break-words">
              {notice.text}
            </span>
            <button
              aria-label="关闭操作结果"
              className="shrink-0 text-default-600"
              type="button"
              onClick={() => setNotice(undefined)}
            >
              <X size={16} />
            </button>
          </div>
          <SharedNotice inbounds={notice.entries} items={notice.items} />
        </div>
      )}
      {(!unsynced || unsynced.length > 0) && (
        <div className="mb-4 space-y-1 rounded-xl bg-warning/10 p-3 text-sm">
          <div className="flex items-center justify-between gap-3">
            <span>
              {unsynced
                ? "服务器配置尚未全部同步"
                : "暂时无法确认服务器同步状态"}
            </span>
            <button
              className="shrink-0 text-primary"
              type="button"
              onClick={() => void load()}
            >
              刷新状态
            </button>
          </div>
          {unsynced?.map((k) => (
            <button
              key={k.id}
              className="block break-all text-left text-xs leading-relaxed text-default-600 hover:underline"
              type="button"
              onClick={() =>
                navigate("/node", { state: { tab: "kernels", kernel: k.id } })
              }
            >
              {k.nodeName} · {k.kernelType} ·{" "}
              {k.status === "error" ? "下发失败" : "待同步"}
              {k.lastError && ` · ${k.lastError}`}
            </button>
          ))}
        </div>
      )}
      <TemplatesModal
        isOpen={templatesOpen}
        subscriptions={subs}
        templates={templates}
        onChanged={loadTemplates}
        onClose={() => setTemplatesOpen(false)}
      />

      {!membersOnly && !failed && (
        <PageTabs<"subs" | "groups" | "templates">
          tabs={[
            { key: "subs", label: "订阅列表", badge: subs.length },
            { key: "groups", label: "节点组", badge: groups.length },
            { key: "templates", label: "客户端模板" },
          ]}
          value={templatesOpen ? "templates" : tab}
          onChange={(key) => {
            if (key === "templates") return setTemplatesOpen(true);
            setTab(key);
            setQuery("");
          }}
        />
      )}
      {failed && (
        <EmptyHint
          action={{ key: "retry", label: "重新加载", onPress: load }}
          text={failed}
        />
      )}
      {membersOnly && accounts && !failed && (
        <Members
          list={accounts}
          policies={policies}
          selected={selected}
          subscriptions={subs}
          onAdd={() => setPicker("add")}
          onChanged={load}
          onCreated={(member) => {
            setAccounts(
              (prev) => prev && { ...prev, items: [...prev.items, member] },
            );
            navigate(`/users?member=${member.id}`);
            void load();
          }}
          onResult={showResult}
          onSelect={(member) =>
            navigate(member ? `/users?member=${member.id}` : "/users")
          }
        />
      )}
      {!membersOnly && !failed && tab === "subs" && (
        <div className="mb-3 flex flex-wrap gap-1">
          {["全部", "未分配", "已过期", "已用完", "已停用"].map((value) => (
            <button
              key={value}
              aria-pressed={filter === value}
              className={`rounded-md px-2.5 py-1.5 text-xs ${filter === value ? "bg-primary/10 font-medium text-primary" : "text-default-500 hover:bg-default-100"}`}
              type="button"
              onClick={() => setFilter(value)}
            >
              {value}
            </button>
          ))}
        </div>
      )}
      {!membersOnly && !failed && (
        <PageToolbar
          placeholder={
            tab === "subs" ? "搜索名称、成员或备注" : "搜索节点组名称"
          }
          primary={
            tab === "subs"
              ? {
                  key: "create",
                  label: "新建订阅",
                  onPress: () => openEditor("new"),
                }
              : {
                  key: "create-group",
                  label: "新建节点组",
                  onPress: () => setGroupDraft(groupDraftFrom()),
                }
          }
          search={query}
          onSearch={setQuery}
        />
      )}

      {!membersOnly && !failed && tab === "groups" && (
        <NodeGroupList
          groups={shownGroups}
          onEdit={(g) => setGroupDraft(groupDraftFrom(g))}
          onMove={(i, d) =>
            void moveGroup(shownGroups[i].id, shownGroups[i + d].id)
          }
        />
      )}
      {((membersOnly && selected && !failed) ||
        (!membersOnly && !failed && tab === "subs")) &&
        (shownSubs.length ? (
          <SubscriptionList
            items={shownSubs}
            personal={membersOnly}
            onAction={act}
          />
        ) : (
          (!membersOnly || selected?.enabled) && (
            <EmptyHint
              text={
                membersOnly
                  ? "还没有订阅，可以直接添加"
                  : q || filter !== "全部"
                    ? "没有匹配的订阅"
                    : "还没有订阅"
              }
            />
          )
        ))}

      <Modal
        classNames={{ base: modalBase }}
        isOpen={!!picker}
        scrollBehavior="inside"
        onOpenChange={(open) => !open && setPicker(null)}
      >
        <ModalContent>
          <ModalHeader className="break-all">
            {picker === "owner"
              ? `分配 ${source?.name} #${source?.id}`
              : picker === "add"
                ? `为 ${selected?.username} 添加订阅`
                : picker === "copy"
                  ? "选择要复制的配置"
                  : "选择未分配的订阅"}
          </ModalHeader>
          <ModalBody className="space-y-2">
            {picker === "add" && selected && (
              <>
                <Button
                  color="primary"
                  variant="flat"
                  onPress={() => openEditor("new", undefined, selected.id)}
                >
                  {groups.length ? "新建订阅" : "先创建节点组"}
                </Button>
                <Button
                  isDisabled={!subs.length}
                  variant="bordered"
                  onPress={() => setPicker("copy")}
                >
                  复制配置
                </Button>
                <Button
                  isDisabled={!subs.some((s) => !s.userId)}
                  variant="bordered"
                  onPress={() => setPicker("assign")}
                >
                  分配已有
                </Button>
              </>
            )}
            {picker === "owner" &&
              accounts?.items
                .filter((m) => m.enabled)
                .map((m) => (
                  <button
                    key={m.id}
                    className="break-all rounded-md border border-divider p-3 text-left text-sm hover:bg-default-50"
                    type="button"
                    onClick={() => openEditor("assign", source, m.id)}
                  >
                    {m.username} · {m.roleId === 0 ? "管理员" : "成员"}
                    {m.id === accounts.selfId ? " · 本人" : ""}
                  </button>
                ))}
            {(picker === "copy" || picker === "assign") &&
              selected &&
              choices.map((s) => (
                <button
                  key={s.id}
                  className="break-all rounded-md border border-divider p-3 text-left text-sm hover:bg-default-50"
                  type="button"
                  onClick={() => openEditor(picker, s, selected.id)}
                >
                  {subscriptionLabel(s)}
                  <span className="mt-1 block text-xs text-default-500">
                    {s.nodeCount} 个节点 · {expiryLabel(s.expireTime)} · 已用{" "}
                    {formatTraffic(s.uploadBytes + s.downloadBytes)}
                  </span>
                </button>
              ))}
          </ModalBody>
          <ModalFooter>
            <Button
              variant="light"
              onPress={() =>
                setPicker(
                  picker === "copy" || picker === "assign" ? "add" : null,
                )
              }
            >
              {picker === "copy" || picker === "assign" ? "返回" : "取消"}
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
      {/* Detail: import into a client, copy links, actions. */}
      <SubscriptionDetail
        act={act}
        confirm={confirm}
        detail={detail}
        detailTab={detailTab}
        membersOnly={membersOnly}
        qrFor={qrFor}
        setConfirmation={setConfirmation}
        setDetail={setDetail}
        setDetailTab={setDetailTab}
        setQrFor={setQrFor}
        url={url}
      />

      <Modal
        classNames={{ base: modalBase }}
        isDismissable={false}
        isOpen={Boolean(draft)}
        placement="center"
        scrollBehavior="inside"
        size="2xl"
        onOpenChange={(open) => !open && !saving && setDraft(null)}
      >
        <ModalContent>
          {(onClose) =>
            draft && (
              <Editor
                draft={draft}
                edit={edit}
                groups={groups}
                inbounds={inbounds}
                owner={
                  accounts?.items.find((m) => m.id === edit.owner)?.username ??
                  (draft.id && edit.original
                    ? ownerText(edit.original)
                    : "未分配")
                }
                ruleGroups={ruleGroups}
                saving={saving}
                setDraft={setDraft}
                setReset={(reset) => setEdit({ ...edit, reset })}
                sources={sources}
                templates={templates}
                onClose={onClose}
                onSave={save}
              />
            )
          }
        </ModalContent>
      </Modal>

      <Modal
        classNames={{ base: modalBase }}
        isDismissable={false}
        isOpen={Boolean(groupDraft)}
        placement="center"
        scrollBehavior="inside"
        size="2xl"
        onOpenChange={(open) => {
          if (!open) {
            setGroupDraft(null);
            setResumeAfterGroup(false);
          }
        }}
      >
        <ModalContent>
          {(onClose) =>
            groupDraft && (
              <NodeGroupEditor
                draft={groupDraft}
                inbounds={inbounds}
                regions={regions}
                setDraft={setGroupDraft}
                sources={sources}
                usedBy={
                  groups.find((g) => g.id === groupDraft.id)?.subscriptions ??
                  []
                }
                onClose={onClose}
                onSaved={() => {
                  setGroupDraft(null);
                  if (resumeAfterGroup) {
                    setResumeAfterGroup(false);
                    void load().then(() => {
                      if (membersOnly) setPicker("add");
                    });

                    return;
                  }
                  void load();
                }}
              />
            )
          }
        </ModalContent>
      </Modal>

      <Modal
        classNames={{ base: modalBase }}
        isOpen={Boolean(confirm)}
        placement="center"
        onOpenChange={(open) => !open && !saving && setConfirmation(undefined)}
      >
        <ModalContent>
          {(onClose) => (
            <>
              <ModalHeader>
                <h2
                  className={`text-lg font-bold ${confirm === "delete" ? "text-danger" : ""}`}
                >
                  {confirm && confirmLabels[confirm]}
                </h2>
              </ModalHeader>
              <ModalBody>
                {confirm && target && (
                  <>
                    <p className="break-all text-sm font-medium">
                      {subscriptionLabel(target)}
                    </p>
                    <p className="text-sm text-default-600">
                      {messages[confirm]}
                    </p>
                    {confirm !== "traffic" &&
                      (confirm !== "toggle" || target.enabled) && (
                        <>
                          <p className="text-sm text-default-500">
                            服务器同步成功后，旧的独立凭据将无法建立新连接。
                          </p>
                          <SharedNotice inbounds={inbounds} items={[target]} />
                        </>
                      )}
                  </>
                )}
              </ModalBody>
              <ModalFooter>
                <Button isDisabled={saving} variant="light" onPress={onClose}>
                  取消
                </Button>
                <Button
                  color={confirm === "delete" ? "danger" : "warning"}
                  isLoading={saving}
                  onPress={runConfirm}
                >
                  {confirm && confirmLabels[confirm]}
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>
    </AnimatedPage>
  );
}
