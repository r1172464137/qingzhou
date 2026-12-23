import type { SubscriptionItem } from "@/api";
import type { Member, MemberList } from "@/api/members";
import type { InboundApiItem } from "@/api/types";

import { useEffect, useState } from "react";
import { ArrowLeft, ChevronRight, Settings2 } from "lucide-react";
import toast from "react-hot-toast";

import {
  SharedNotice,
  subscriptionLabel,
} from "@/pages/subscriptions/subscription-list";
import { getInboundList, getSubscriptions } from "@/api";
import { createMember, getMembers, updateMember } from "@/api/members";
import { EmptyHint, PageToolbar } from "@/components/page-kit";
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
  action: "create" | "password" | "status";
}

export function Members({
  list,
  selected,
  subscriptions,
  onResult,
  policyName,
  onChanged,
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
  policyName?: string;
  onChanged: () => Promise<void>;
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
    const res = member
      ? await updateMember({
          id: member.id,
          enabled,
          password: input.password || undefined,
          subscriptionIds: enabled ? member.subscriptionIds : [],
          original: {
            enabled: member.enabled,
            subscriptionIds: member.subscriptionIds,
          },
        })
      : await createMember({
          username: input.username,
          roleId: input.roleId,
          password: input.password,
          subscriptionIds: [],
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

      return;
    }
    onResult(
      res.msg,
      disabling
        ? check?.items.length
          ? "账号已停用，原订阅链接已失效"
          : "账号已停用"
        : member
          ? "已保存"
          : "已创建账号",
      check?.items,
      check?.entries,
    );
    setDraft(null);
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
        </DropdownMenu>
      </Dropdown>
    );
  const visible = list.items.filter((m) =>
    m.username.toLowerCase().includes(query.trim().toLowerCase()),
  );
  const title =
    draft?.action === "status"
      ? disabling
        ? "停用账号"
        : "恢复账号"
      : draft?.member
        ? "重置登录密码"
        : "新建账号";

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
                {selected.enabled ? "已启用" : "已停用"} ·{" "}
                {policyName ? `策略「${policyName}」` : "按节点规则"}
              </p>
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
        isOpen={!!draft}
        scrollBehavior="inside"
        onOpenChange={(open) => !open && !saving && setDraft(null)}
      >
        <ModalContent>
          {draft && (
            <>
              <ModalHeader className="break-all">
                {title} {draft.member?.username}
              </ModalHeader>
              <form
                className="flex min-h-0 flex-col"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (!saving) void save(draft);
                }}
              >
                <ModalBody>
                  {draft.action !== "status" && (
                    <>
                      {!draft.member && (
                        <>
                          <Input
                            isRequired
                            autoComplete="off"
                            description="3–20 个字符"
                            isDisabled={saving}
                            label="用户名"
                            value={draft.username}
                            variant="bordered"
                            onChange={(event) =>
                              setDraft({
                                ...draft,
                                username: event.target.value,
                              })
                            }
                          />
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
                              <option
                                disabled={list.adminPasswordDisabled}
                                value={0}
                              >
                                管理员
                              </option>
                            </select>
                            {list.adminPasswordDisabled && (
                              <p className="text-xs text-default-500">
                                管理员密码登录已关闭，无法新建管理员。
                              </p>
                            )}
                          </div>
                        </>
                      )}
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
                    </>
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
                    color={disabling ? "danger" : "primary"}
                    isDisabled={Boolean(disabling && !check)}
                    isLoading={saving}
                    type="submit"
                  >
                    {draft.action === "create" ? "创建" : title}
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
