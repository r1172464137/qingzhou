import type { ExitProblem, SplitRule, SplitProtocol } from "./types";

import Network from "./network";

export interface RoutePolicy {
  updatedTime?: number;
  id: number;
  name: string;
  outboundId: number;
  splitRules: SplitRule[];
  memberIds: number[];
  /** Exits of the policy that cannot carry traffic now. */
  exitProblems?: ExitProblem[];
  /** Entries of its members with an exit of their own, which the policy
   * replaces. */
  overridden?: OverriddenExit[];
}

export interface OverriddenExit {
  id: number;
  name: string;
  exitId: number;
  exitName: string;
  /** Where the policy sends the traffic instead: "直连", "拦截" or a node. */
  goes: string;
  /** Position of the rule that does so; 0 is the policy's default. */
  rule: number;
}

export const getRoutePolicies = () =>
  Network.read<RoutePolicy[]>("/route-policy/list");
export const saveRoutePolicy = (
  { exitProblems: _, overridden: __, ...data }: RoutePolicy,
  confirmRemoval = false,
) =>
  Network.post<{ id: number; updatedTime: number }>(
    "/route-policy/save",
    { ...data, confirmRemoval },
    { timeout: 300_000 },
  );
/**
 * Puts a member into a policy, or into none (0), and out of the one before in
 * the same step. confirmRemoval: rules written for the member may change.
 */
export const assignRoutePolicy = (
  userId: number,
  policyId: number,
  confirmRemoval = false,
) =>
  Network.post(
    "/route-policy/assign",
    { userId, policyId, confirmRemoval },
    { timeout: 300_000 },
  );
export const deleteRoutePolicy = (p: RoutePolicy) =>
  Network.post("/route-policy/delete", {
    id: p.id,
    updatedTime: p.updatedTime,
  });

export interface PolicyEntry {
  id: number;
  eligible: boolean;
  reason: string;
  memberIds: number[];
  activeIds: number[];
}
export interface SplitIssue {
  earlier: number;
  later: number;
  kind: "duplicate" | "shadow" | "partial" | "unknown";
  reason: string;
  blocking: boolean;
}
export interface SplitTrial {
  memberId: number;
  inboundId: number;
  network: "tcp" | "udp";
  target: string;
  port?: number;
  protocol?: SplitProtocol | "";
  source?: string;
  sourcePort?: number;
}
export interface SplitHit {
  position: number;
  possible: boolean;
  reason: string;
}
export interface TargetPreview {
  targets: Pick<
    SplitRule,
    | "categories"
    | "domains"
    | "fullDomains"
    | "keywords"
    | "regexps"
    | "ips"
    | "geosite"
    | "geoip"
  >;
  lines: string[];
  changes: string[];
  errors: string[];
  count: number;
}
export const getPolicyEntries = () =>
  Network.read<PolicyEntry[]>("/route-policy/entries");
export const parseTargets = (text: string, keyword = false) =>
  Network.read<TargetPreview>("/route-policy/targets", { text, keyword });
export const inspectRules = (
  rules: SplitRule[],
  source: { id?: number; inboundId?: number },
  trial?: SplitTrial,
) =>
  Network.read<{ rules: SplitRule[]; issues: SplitIssue[]; hits?: SplitHit[] }>(
    "/route-policy/inspect",
    { rules, ...source, trial },
  );
