import type { Member, MemberList } from "@/api/members";
import type { PolicyEntry, RoutePolicy } from "@/api/routing-policies";
import type {
  InboundApiItem,
  KernelCapabilitiesApiData,
  SplitCategory,
  SplitRule,
} from "@/api/types";

/** Everything 策略管理 shows. */
export interface PolicyData {
  policies: RoutePolicy[];
  members: Member[];
  targets: InboundApiItem[];
  entries: PolicyEntry[];
  categories: SplitCategory[];
}

export const toPolicies = (list: RoutePolicy[] | null): RoutePolicy[] =>
  (list ?? []).map((p) => ({
    ...p,
    memberIds: p.memberIds ?? [],
    splitRules: p.splitRules ?? [],
  }));

export const toPolicyData = (answers: {
  policies: RoutePolicy[] | null;
  members: MemberList;
  inbounds: InboundApiItem[] | null;
  caps: KernelCapabilitiesApiData;
  entries: PolicyEntry[] | null;
}): PolicyData => ({
  policies: toPolicies(answers.policies),
  members: answers.members.items ?? [],
  targets: answers.inbounds ?? [],
  entries: answers.entries ?? [],
  categories: answers.caps.splitCategories ?? [],
});

/**
 * A policy's rules when only the members with these ids are left in it: a
 * rule for certain members keeps those of them, and goes when nobody is left.
 */
export function rulesForMembers(
  rules: SplitRule[],
  ids: number[],
  members: Member[] = [],
) {
  /** The rules for certain members, and what happens to them. */
  const named: string[] = [];
  const changes: string[] = [];
  const remaining: SplitRule[] = [];

  rules.forEach((rule, i) => {
    if (rule.memberScope !== "selected") {
      remaining.push(rule);

      return;
    }
    const memberIds = (rule.memberIds ?? []).filter((id) => ids.includes(id));
    const title = `第 ${i + 1} 条${rule.remark ? "「" + rule.remark + "」" : ""}${rule.disabled ? "（已停用）" : ""}`;

    named.push(title);
    if (memberIds.length !== rule.memberIds?.length) {
      const rest = members
        .filter((m) => memberIds.includes(m.id))
        .map((m) => m.username);

      changes.push(
        title + (rest.length ? " · 仅保留 " + rest.join("、") : " · 删除规则"),
      );
    }
    if (memberIds.length) remaining.push({ ...rule, memberIds });
  });

  return { named, changes, remaining };
}
