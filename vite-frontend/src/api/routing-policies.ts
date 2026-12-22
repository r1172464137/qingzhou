import type { SplitRule, SplitProtocol } from "./types";

import Network from "./network";

export interface RoutePolicy {
  updatedTime?: number;
  id: number;
  name: string;
  outboundId: number;
  splitRules: SplitRule[];
  memberIds: number[];
}

export const getRoutePolicies = () =>
  Network.post<RoutePolicy[]>("/route-policy/list");
export const saveRoutePolicy = (data: RoutePolicy, confirmRemoval = false) =>
  Network.post<{ id: number; updatedTime: number }>(
    "/route-policy/save",
    { ...data, confirmRemoval },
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
  Network.post<PolicyEntry[]>("/route-policy/entries");
export const parseTargets = (text: string, keyword = false) =>
  Network.post<TargetPreview>("/route-policy/targets", { text, keyword });
export const inspectRules = (
  rules: SplitRule[],
  source: { id?: number; inboundId?: number },
  trial?: SplitTrial,
) =>
  Network.post<{ rules: SplitRule[]; issues: SplitIssue[]; hits?: SplitHit[] }>(
    "/route-policy/inspect",
    { rules, ...source, trial },
  );
