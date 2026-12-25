import type {
  NodeGroupItem,
  RemoteSourceItem,
  SubPipeline,
  SubscriptionDraft,
  SubscriptionItem,
} from "@/api";

import { toDateInput } from "@/pages/subscriptions/parts";

const EMPTY_PIPELINE: SubPipeline = {
  lines: "",
  regions: [],
  protocols: [],
  include: "",
  exclude: "",
  rename: "",
  addFlag: false,
  prefix: "",
  dedupe: false,
  sort: "",
  regionGroups: false,
  chainLanding: "",
  chainRelay: "",
  rules: false,
  ruleGroups: [],
  chainLandingNames: [],
  chainRelayNames: [],
  chainLandingSources: [],
  chainRelaySources: [],
  chainLandingOwn: false,
  chainNoneNames: [],
  chainHideRelays: false,
  chainSourceFilters: {},
  chainDropUnused: false,
  script: "",
  templates: {},
  infoNodes: false,
};

export interface Draft extends SubscriptionDraft {
  expire: string;
  /** Traffic limit typed in GB ("" = unlimited). */
  limitGB: string;
}

const GB = 1024 ** 3;

function gbText(bytes: number): string {
  if (!bytes) return "";
  const v = bytes / GB;

  return String(Number.isInteger(v) ? v : Number(v.toFixed(2)));
}

/**
 * The node group a new subscription starts with: the one most members have.
 * A group of all nodes also holds those that only serve as exits, which a
 * policy then refuses, so it is just the start for the very first.
 */
export function startGroup(groups: NodeGroupItem[], subs: SubscriptionItem[]) {
  const users = (g: NodeGroupItem) =>
    subs.filter((s) => s.userId && s.groupIds?.includes(g.id)).length;

  return groups.reduce(
    (best, g) => (users(g) > users(best) ? g : best),
    groups.find((g) => g.sourceAll) ?? groups[0],
  );
}

export function draftFrom(
  s?: SubscriptionItem,
  sources: RemoteSourceItem[] = [],
  start?: NodeGroupItem,
): Draft {
  if (!s) {
    const ids = (role: string) =>
      sources.filter((x) => x.role === role).map((x) => x.id);
    const relays = ids("relay");

    return {
      name: "",
      // New subscriptions get their own credentials, so any of them can
      // expire, be capped or cut off; older own-credential ones keep working.
      kind: "share",
      groupIds: start ? [start.id] : [],
      // Sources marked as relays (an airport in front of the own nodes)
      // set up the chain: they relay, the own nodes and landing sources
      // are the exits.
      options: {
        ...EMPTY_PIPELINE,
        chainRelaySources: relays,
        chainLandingSources: ids("landing"),
        chainLandingOwn: relays.length > 0,
        chainHideRelays: true,
      },
      expireTime: 0,
      expire: "",
      enabled: true,
      remark: "",
      trafficLimit: 0,
      limitGB: "",
      resetDay: 0,
    };
  }

  return {
    id: s.id,
    expectedTime: s.updatedTime,
    name: s.name,
    kind: s.kind,
    groupIds: s.groupIds ?? [],
    options: { ...EMPTY_PIPELINE, ...s.options },
    expireTime: s.expireTime,
    expire: toDateInput(s.expireTime),
    enabled: s.enabled,
    remark: s.remark,
    trafficLimit: s.trafficLimit,
    limitGB: gbText(s.trafficLimit),
    resetDay: s.resetDay,
  };
}

/** The end of the chosen local day, so a link stays valid through it. */
function fromDateInput(value: string): number {
  if (!value) return 0;
  const [y, m, d] = value.split("-").map(Number);

  return new Date(y, m - 1, d, 23, 59, 59).getTime();
}

/** The API payload: the backend rejects unknown fields like `expire`. */
export function toPayload(d: Draft): SubscriptionDraft {
  const { expire, limitGB, ...rest } = d;
  const gb = Number(limitGB);

  return {
    ...rest,
    kind: "share",
    expireTime:
      expire === toDateInput(d.expireTime)
        ? d.expireTime
        : fromDateInput(expire),
    trafficLimit:
      limitGB === gbText(d.trafficLimit) ? d.trafficLimit : Math.round(gb * GB),
    resetDay: d.resetDay,
  };
}
