import type { SubscriptionItem } from "@/api";
import type { Member, MemberList } from "@/api/members";
import type { RoutePolicy } from "@/api/routing-policies";
import type { InboundApiItem } from "@/api/types";

import { useEffect, useState } from "react";
import { ArrowLeft, ChevronRight, Settings2 } from "lucide-react";
import toast from "react-hot-toast";

import {
  SharedNotice,
  subscriptionLabel,
} from "@/pages/subscriptions/subscription-list";
import { getInboundList, getSubscriptions } from "@/api";
import {
  createMember,
  deleteMember,
  getMembers,
  updateMember,
} from "@/api/members";
import { assignRoutePolicy } from "@/api/routing-policies";
import { EmptyHint, PageToolbar } from "@/components/page-kit";
import { rulesForMembers } from "@/pages/policies/policy-data";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Dropdown,
  DropdownTrigger,
  DropdownMenu,
  DropdownItem,
} from "@/shadcn-bridge/heroui/dropdown";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

interface MemberDraft {
  member?: Member;
  roleId: Member["roleId"];
  username: string;
  password: string;
  action: "create" | "rename" | "password" | "status" | "delete";
}

export function Members({
  list,
  selected,
  subscriptions,
  onResult,
  policies,
  onChanged,
  onCreated,
  onSelect,
  onAdd,
}: {
  list: MemberList;
  selected?: Member;
  subscriptions: SubscriptionItem[];
  onResult: (
    msg: string,
    ok: string,
    items?: SubscriptionItem[],
    entries?: InboundApiItem[],
  ) => void;
  /** Undefined until they are loaded. */
  policies?: RoutePolicy[];
  onChanged: () => Promise<void>;
  onCreated: (member: Member) => void;
  onSelect: (member?: Member) => void;
  onAdd: () => void;
}) {
  const [query, setQuery] = useState("");
  const [draft, setDraft] = useState<MemberDraft | null>(null);
  const [saving, setSaving] = useState(false);
  const [check, setCheck] = useState<{
    member: Member;
    items: SubscriptionItem[];
    entries: InboundApiItem[];
  }>();
  const [checkError, setCheckError] = useState("");
  const [retry, setRetry] = useState(0);
  /** A change of policy, to be confirmed first when it changes rules. */
  const [move, setMove] = useState<{
    member: number;
    to: number;
    changes: string[];
  }>();
  const [moving, setMoving] = useState(false);
  const disabling = draft?.action === "status" && draft.member?.enabled;
  const target = disabling ? draft.member : undefined;

  useEffect(() => {
    if (!target) return;
    let active = true;

    void Promise.all([getMembers(), getSubscriptions(), getInboundList()]).then(
      ([accounts, subs, inbounds]) => {
        if (!active) return;
        if (accounts.code !== 0 || subs.code !== 0 || inbounds.code !== 0) {
          setCheckError("无法核对将解除的订阅和入口。请重新加载。");

          return;
        }
        const member = accounts.data.items.find((m) => m.id === target.id);
        const items = subs.data.items.filter((s) => s.userId === target.id);

        if (
          !member?.enabled ||
          member.username !== target.username ||
          items.length !== member.subscriptionIds.length ||
          items.some((s) => !member.subscriptionIds.includes(s.id))
        ) {
          setCheckError("账号或订阅归属已变更，请重新核对。");

          return;
        }
        setCheck({ member, items, entries: inbounds.data });
      },
    );

    return () => {
      active = false;
    };
  }, [target, retry]);

  const open = (action: MemberDraft["action"], member?: Member) => {
    setCheck(undefined);
    setCheckError("");
    setDraft({
      action,
      member,
      roleId: member?.roleId ?? 2,
      username: member?.username ?? "",
      password: "",
    });
  };
  const save = async (input: MemberDraft) => {
    if (saving || (disabling && !check)) return;
    const member = check?.member ?? input.member;
    const enabled =
      input.action === "status" ? !member?.enabled : !!member?.enabled;

    setSaving(true);
    if (!member) {
      const created = {
        username: input.username.trim(),
        roleId: input.roleId,
        subscriptionIds: [],
      };
      const res = await createMember({ ...created, password: input.password });

      setSaving(false);
      if (res.code !== 0) {
        toast.error(res.msg || "创建失败");

        return;
      }
      toast.success("已创建账号");
      setDraft(null);
      onCreated({ ...created, id: res.data.id, enabled: true });

      return;
    }
    const res = await updateMember({
      id: member.id,
      username: input.action === "rename" ? input.username.trim() : undefined,
      enabled,
      password: input.password || undefined,
      subscriptionIds: enabled ? member.subscriptionIds : [],
      original: {
        enabled: member.enabled,
        subscriptionIds: member.subscriptionIds,
      },
    });

    setSaving(false);
    if (res.code === 409 && disabling) {
      setCheck(undefined);
      setCheckError("");
      setRetry((n) => n + 1);
      toast.error("账号已被其他管理员修改，请重新确认受影响的订阅");

      return;
    }
    if (res.code !== 0) {
      toast.error(res.msg || "保存失败");
      if (res.code === 409) {
        // Somebody else has changed the account; start again from that.
        setDraft(null);
        await onChanged();
      }

      return;
    }
    onResult(
      res.msg,
      disabling
        ? check?.items.length
          ? "账号已停用，原订阅链接已失效"
          : "账号已停用"
        : "已保存",
      check?.items,
      check?.entries,
    );
    setDraft(null);
    await onChanged();
  };
  const remove = async (member: Member) => {
    setSaving(true);
    const res = await deleteMember(member.id);

    setSaving(false);
    if (res.code !== 0) {
      toast.error(res.msg || "删除失败", { duration: 8000 });

      return;
    }
    toast.success("已删除账号");
    setDraft(null);
    if (selected) onSelect();
    await onChanged();
  };
  const settings = (m: Member) =>
    m.id === list.selfId ? null : (
      <Dropdown placement="bottom-end">
        <DropdownTrigger>
          <Button
            isIconOnly
            aria-label={`${m.username} 的账号设置`}
            size="sm"
            variant="light"
          >
            <Settings2 size={16} />
          </Button>
        </DropdownTrigger>
        <DropdownMenu aria-label="账号操作">
          <DropdownItem closeOnSelect onPress={() => open("rename", m)}>
            修改用户名
          </DropdownItem>
          <DropdownItem closeOnSelect onPress={() => open("password", m)}>
            重置登录密码
          </DropdownItem>
          <DropdownItem
            closeOnSelect
            color={m.enabled ? "danger" : "default"}
            onPress={() => open("status", m)}
          >
            {m.enabled ? "停用账号" : "恢复账号"}
          </DropdownItem>
          {/* The first account can only be switched off. */}
          {m.id !== 1 && (
            <DropdownItem
              closeOnSelect
              color="danger"
              onPress={() => open("delete", m)}
            >
              删除账号
            </DropdownItem>
          )}
        </DropdownMenu>
      </Dropdown>
    );
  const policy = policies?.find(
    (p) => selected && p.memberIds.includes(selected.id),
  );
  const applyMove = async (to: number) => {
    if (!selected) return;
    setMoving(true);
    const res = await assignRoutePolicy(selected.id, to, true);

    if (res.code !== 0)
      toast.error(res.msg || "更换策略失败", { duration: 8000 });
    else onResult(res.msg, to ? "已更换策略" : "已改为按节点规则");
    await onChanged();
    setMove(undefined);
    setMoving(false);
  };
  const changePolicy = (to: number) => {
    const { changes } = rulesForMembers(
      policy?.splitRules ?? [],
      policy?.memberIds.filter((id) => id !== selected?.id) ?? [],
      list.items,
    );

    setMove({ member: selected!.id, to, changes });
    if (!changes.length) void applyMove(to);
  };
  const visible = list.items.filter((m) =>
    m.username.toLowerCase().includes(query.trim().toLowerCase()),
  );
  const titles = {
    create: "新建账号",
    rename: "修改用户名",
    password: "重置登录密码",
    status: disabling ? "停用账号" : "恢复账号",
    delete: "删除账号",
  };

  return (
    <>
      {selected ? (
        <div className="mb-5 space-y-3">
          <button
            className="flex items-center gap-1 text-sm text-default-500 hover:text-primary"
            type="button"
            onClick={() => onSelect()}
          >
            <ArrowLeft size={15} />
            全部账号
          </button>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1">
                <h2 className="break-all text-lg font-semibold">
                  {selected.username} 的订阅
                </h2>
                {settings(selected)}
              </div>
              <p className="break-all text-xs text-default-500">
                {selected.roleId === 0 ? "管理员" : "成员"} ·{" "}
                {selected.enabled ? "已启用" : "已停用"}
              </p>
              {policies && (
                <label className="mt-2 flex max-w-xs items-center gap-2 text-sm">
                  <span className="shrink-0 text-default-500">策略</span>
                  <select
                    className="h-9 min-w-0 flex-1 rounded-md border border-input bg-background px-2 disabled:opacity-60"
                    disabled={!selected.enabled || moving}
                    value={
                      move?.member === selected.id ? move.to : (policy?.id ?? 0)
                    }
                    onChange={(e) => changePolicy(Number(e.target.value))}
                  >
                    <option value={0}>不用策略，按节点规则</option>
                    {policies.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </div>
            {selected.enabled && (
              <Button color="primary" size="sm" onPress={onAdd}>
                添加订阅
              </Button>
            )}
          </div>
          {!selected.enabled && <EmptyHint text="恢复账号后可添加订阅" />}
        </div>
      ) : (
        <>
          <PageToolbar
            placeholder="搜索账号"
            primary={{
              key: "create-member",
              label: "新建账号",
              onPress: () => open("create"),
            }}
            search={query}
            onSearch={setQuery}
          />
          <ul className="qz-card divide-y divide-divider overflow-hidden">
            {visible.map((m) => {
              const subs = subscriptions.filter((s) => s.userId === m.id);
              const active = subs.filter((s) => s.active).length;

              return (
                <li
                  key={m.id}
                  className="flex items-center gap-2 px-4 py-1.5 transition-colors hover:bg-default-50/90"
                >
                  <button
                    className="flex min-w-0 flex-1 items-center gap-3 py-2 text-left sm:gap-4"
                    type="button"
                    onClick={() => onSelect(m)}
                  >
                    <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px] bg-primary/12 text-sm font-bold uppercase text-primary">
                      {Array.from(m.username)[0]}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex flex-wrap items-center gap-1.5 break-all text-sm font-semibold text-foreground">
                        {m.username}
                        <span
                          className={`rounded-md border px-1.5 py-0.5 text-[11px] font-medium ${
                            m.roleId === 0
                              ? "border-primary/25 bg-primary/10 text-primary"
                              : "border-divider bg-default-50 text-default-500"
                          }`}
                        >
                          {m.roleId === 0 ? "管理员" : "成员"}
                        </span>
                      </span>
                      {m.id === list.selfId && (
                        <span className="block text-xs text-default-400">
                          当前登录账号
                        </span>
                      )}
                    </span>
                    <span
                      className={`rounded-md border px-2 py-0.5 text-xs font-medium ${
                        m.enabled
                          ? "border-success/25 bg-success/10 text-success-700 dark:text-success-400"
                          : "border-danger/25 bg-danger/10 text-danger"
                      }`}
                    >
                      {m.enabled ? "已启用" : "已停用"}
                    </span>
                    <span className="flex min-w-[4.6rem] flex-col text-right text-xs text-default-400 sm:w-36 sm:flex-row sm:items-center sm:justify-end sm:gap-2">
                      {subs.length ? "有效订阅" : "未分配订阅"}
                      <span className="font-mono text-sm font-semibold tabular-nums text-foreground">
                        {subs.length ? `${active} / ${subs.length}` : "—"}
                      </span>
                    </span>
                    <ChevronRight className="text-default-400" size={16} />
                  </button>
                  <div className="w-8">{settings(m)}</div>
                </li>
              );
            })}
          </ul>
          {!visible.length && <EmptyHint text="没有匹配的账号" />}
        </>
      )}
      <Modal
        classNames={{ base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full" }}
        isOpen={!!move?.changes.length}
        onOpenChange={(open) => !open && !moving && setMove(undefined)}
      >
        <ModalContent>
          <ModalHeader>更换策略</ModalHeader>
          <ModalBody className="break-all text-sm">
            <p>
              「{policy?.name}」有专为 {selected?.username}{" "}
              设置的规则，离开后会改动：
            </p>
            <ul className="space-y-1 rounded-lg bg-warning/10 p-3">
              {move?.changes.map((line) => <li key={line}>{line}</li>)}
            </ul>
          </ModalBody>
          <ModalFooter>
            <Button
              isDisabled={moving}
              variant="light"
              onPress={() => setMove(undefined)}
            >
              取消
            </Button>
            <Button
              color="primary"
              isLoading={moving}
              onPress={() => move && void applyMove(move.to)}
            >
              确认更换
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
      <Modal
        classNames={{ base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full" }}
        isDismissable={false}
        isOpen={!!draft}
        scrollBehavior="inside"
        onOpenChange={(open) => !open && !saving && setDraft(null)}
      >
        <ModalContent>
          {draft && (
            <>
              <ModalHeader className="break-all">
                {titles[draft.action]} {draft.member?.username}
              </ModalHeader>
              <form
                className="flex min-h-0 flex-col"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (saving) return;
                  if (draft.member && draft.action === "delete")
                    void remove(draft.member);
                  else void save(draft);
                }}
              >
                <ModalBody>
                  {(draft.action === "create" || draft.action === "rename") && (
                    <Input
                      isRequired
                      autoComplete="off"
                      description={
                        draft.member
                          ? "3–20 个字符。现有会话将失效，之后用新用户名登录。订阅保持不变。"
                          : "3–20 个字符"
                      }
                      isDisabled={saving}
                      label="用户名"
                      value={draft.username}
                      variant="bordered"
                      onChange={(event) =>
                        setDraft({ ...draft, username: event.target.value })
                      }
                    />
                  )}
                  {draft.action === "create" && (
                    <div className="space-y-1">
                      <label
                        className="text-sm font-medium"
                        htmlFor="member-role"
                      >
                        角色
                      </label>
                      <select
                        className="block h-9 w-full rounded-md border border-input bg-background px-2 text-sm"
                        disabled={saving}
                        id="member-role"
                        value={draft.roleId}
                        onChange={(event) =>
                          setDraft({
                            ...draft,
                            roleId: event.target.value === "0" ? 0 : 2,
                          })
                        }
                      >
                        <option value={2}>成员</option>
                        <option disabled={list.adminPasswordDisabled} value={0}>
                          管理员
                        </option>
                      </select>
                      {list.adminPasswordDisabled && (
                        <p className="text-xs text-default-500">
                          管理员密码登录已关闭，无法新建管理员。
                        </p>
                      )}
                    </div>
                  )}
                  {(draft.action === "create" ||
                    draft.action === "password") && (
                    <Input
                      isRequired
                      autoComplete="new-password"
                      description={
                        draft.member
                          ? "重置后，现有会话将失效。订阅保持不变。"
                          : "6–20 个字符"
                      }
                      isDisabled={saving}
                      label={draft.member ? "新密码" : "密码"}
                      type="password"
                      value={draft.password}
                      variant="bordered"
                      onChange={(event) =>
                        setDraft({ ...draft, password: event.target.value })
                      }
                    />
                  )}
                  {draft.action === "delete" && (
                    <p className="text-sm">
                      账号删除后不能恢复，通行证密钥和 GitHub
                      绑定一并清除。名下还有订阅、策略或转发规则时不能删除，暂时不用的账号可以改为停用。
                    </p>
                  )}
                  {disabling &&
                    !check &&
                    (checkError ? (
                      <EmptyHint
                        action={{
                          key: "retry",
                          label: "重新加载",
                          onPress: () => {
                            setCheckError("");
                            setRetry((n) => n + 1);
                          },
                        }}
                        text={checkError}
                      />
                    ) : (
                      <p role="status">正在核对将解除的订阅和入口…</p>
                    ))}
                  {disabling && check && (
                    <>
                      <p className="text-sm">
                        该账号将退出登录，原策略保留。
                        {check.items.length
                          ? "以下订阅会解除分配并换发链接和凭据。恢复账号后需重新分配。"
                          : "没有需要解除的订阅。"}
                      </p>
                      <ul className="divide-y divide-divider text-sm">
                        {check.items.map((s) => (
                          <li key={s.id} className="break-all py-1.5">
                            {subscriptionLabel(s)}
                          </li>
                        ))}
                      </ul>
                      {check.items.length > 0 && (
                        <p className="text-sm text-default-500">
                          原链接立即失效。服务器同步后，旧独立凭据无法再建立新连接。订阅保留原启停状态。
                        </p>
                      )}
                      <SharedNotice
                        inbounds={check.entries}
                        items={check.items}
                      />
                      {draft.roleId === 0 && (
                        <p className="text-sm text-warning">
                          已保存的全局配置不会被撤回。
                        </p>
                      )}
                    </>
                  )}
                  {draft.action === "status" && !disabling && (
                    <p className="text-sm">
                      恢复后可以重新登录。之前的订阅不会自动分配回来。
                    </p>
                  )}
                </ModalBody>
                <ModalFooter>
                  <Button
                    isDisabled={saving}
                    variant="light"
                    onPress={() => setDraft(null)}
                  >
                    取消
                  </Button>
                  <Button
                    color={
                      disabling || draft.action === "delete"
                        ? "danger"
                        : "primary"
                    }
                    isDisabled={Boolean(disabling && !check)}
                    isLoading={saving}
                    type="submit"
                  >
                    {draft.action === "create" ? "创建" : titles[draft.action]}
                  </Button>
                </ModalFooter>
              </form>
            </>
          )}
        </ModalContent>
      </Modal>
    </>
  );
}
