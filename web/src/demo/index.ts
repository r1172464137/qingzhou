import type {
  AxiosAdapter,
  AxiosResponse,
  InternalAxiosRequestConfig,
} from "axios";
import type { SubscriptionItem, SubTrafficRange } from "@/api";

import axios from "axios";
import toast from "react-hot-toast";

/**
 * The online demo (VITE_DEMO=true builds, published with the docs): the
 * panel runs without a backend. Every API call is answered in the browser
 * from responses recorded on a panel seeded with sample data
 * (fixtures.json); changes report success but are not kept.
 */
export const IS_DEMO = import.meta.env.VITE_DEMO === "true";

type Entry = {
  key: string;
  res: { code: number; msg: string; data?: unknown };
};
type Fixtures = {
  recordedAt: number;
  admin: Record<string, Entry[]>;
};

// The panel reads the role and expiry from the JWT payload; the demo's
// tokens carry them unsigned (nothing checks a signature here).
const demoToken = (sub: number, roleId: number, user: string) =>
  `demo.${btoa(JSON.stringify({ sub: String(sub), role_id: roleId, user, exp: 4102444800, iat: 1760000000 }))}.demo`;

const SESSIONS: Record<"admin", Record<string, string>> = {
  admin: {
    token: demoToken(1, 0, "admin_user"),
    role_id: "0",
    name: "admin_user",
    admin: "true",
  },
};

/**
 * Writes report success without a stored result; the first word of the
 * last path segment tells them apart ("latest-results" is a read).
 */
const WRITE_WORDS = new Set(
  "create save update delete remove assign reset toggle import install control regenerate pause resume redeploy batch force run refresh split rollback test dismiss restore export reconcile clear login register finish begin verify".split(
    " ",
  ),
);
const isWrite = (segment: string) =>
  WRITE_WORDS.has(segment.split("-")[0]) || segment === "check-status";

/** Measurements: answered from the recorded lists, by id. */
const PROBES: Record<string, [list: string, field: string]> = {
  "inbound/probe": ["inbound/list", "probe"],
  "node/latency/probe": ["node/list", "latency"],
  "inbound/relay/probe": ["inbound/relay/list", "latency"],
};
const ALIASES: Record<string, string> = { "node/route/probe": "node/route" };

const canon = (body: unknown) => {
  if (body === undefined || body === null || body === "") return "";
  try {
    const value = typeof body === "string" ? JSON.parse(body) : body;

    return JSON.stringify(sortKeys(value));
  } catch {
    return String(body);
  }
};

function sortKeys(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(sortKeys);
  if (v && typeof v === "object") {
    return Object.fromEntries(
      Object.keys(v as object)
        .sort()
        .map((k) => [k, sortKeys((v as Record<string, unknown>)[k])]),
    );
  }

  return v;
}

/**
 * Moves recorded times (last seen, expiry, chart windows) forward by the
 * time since the recording, so the demo always looks current.
 */
function shiftTimes(v: unknown, recordedAt: number, delta: number): unknown {
  if (typeof v === "number") {
    return v > 1.6e12 && Math.abs(v - recordedAt) < 400 * 86400000
      ? v + delta
      : v;
  }
  if (Array.isArray(v)) return v.map((x) => shiftTimes(x, recordedAt, delta));
  if (v && typeof v === "object") {
    return Object.fromEntries(
      Object.entries(v as object).map(([k, x]) => [
        k,
        shiftTimes(x, recordedAt, delta),
      ]),
    );
  }

  return v;
}

let fixtures: Fixtures | null = null;

// The check is inline so other builds drop the recording entirely.
const loadFixtures = async (): Promise<Fixtures> =>
  import.meta.env.VITE_DEMO === "true"
    ? ((await import("./fixtures.json")).default as Fixtures)
    : { recordedAt: 0, admin: {} };

/**
 * The latest release as the recording saw it. The demo's update hint reads
 * this instead of asking GitHub, so it matches the settings page (which
 * also answers from the recording).
 */
export async function demoLatestVersion(): Promise<string | null> {
  fixtures ??= await loadFixtures();
  const data = fixtures.admin["system/version"]?.[0]?.res.data as
    | { latestVersion?: string }
    | undefined;

  return data?.latestVersion || null;
}

let lastNotice = 0;

async function answer(config: InternalAxiosRequestConfig) {
  fixtures ??= await loadFixtures();
  const raw = (config.url ?? "").replace(/^https?:\/\/[^/]+/, "");
  const path = raw.replace(/^\/?(api\/v1\/)?/, "");
  let bare = path.split("?")[0];

  bare = ALIASES[bare] ?? bare;
  const key = canon(config.data);
  const book = fixtures.admin;
  const entries =
    book[path] ??
    book[bare] ??
    Object.entries(book).find(([p]) => p.split("?")[0] === bare)?.[1];
  const last = bare.split("/").pop() ?? "";
  const write = isWrite(last);
  const delta = Math.max(0, Date.now() - fixtures.recordedAt);

  if (bare === "public/bootstrap") {
    const methods = { password: true, github: false, passkey: false };

    return { code: 0, data: { brand: {}, methods } };
  }
  if (bare === "dashboard") {
    const inbounds = book["inbound/list"][0].res.data as {
      probe?: { ok: boolean; skipped?: boolean };
    }[];
    const relays = book["inbound/relay/list"].find(
      (entry) => JSON.parse(entry.key).inboundId === 0,
    )!.res.data as { forwardExists: boolean; forwardStatus: number }[];
    const subs = book["subscription/list"][0].res.data as {
      items: SubscriptionItem[];
    };

    return {
      code: 0,
      data: shiftTimes(
        {
          nodes: book["node/list"][0].res.data,
          kernels: book["kernel/list"][0].res.data,
          inbounds: inbounds.map((item) => ({
            ...item,
            probeDown: item.probe && !item.probe.skipped && !item.probe.ok,
          })),
          relays: relays.length,
          activeRelays: relays.filter(
            (r) => r.forwardExists && r.forwardStatus === 1,
          ).length,
          subscriptions: subs.items,
        },
        fixtures.recordedAt,
        delta,
      ),
    };
  }
  if (
    bare === "subscription/traffic" ||
    bare === "subscription/traffic/summary"
  ) {
    const { range, id }: { range: SubTrafficRange; id: number } =
      JSON.parse(key);
    const list = book["subscription/list"][0].res.data as {
      items: SubscriptionItem[];
    };
    const count = { hour: 24, day: 30, month: 12 }[range];
    const scale = { hour: 1 / 20, day: 1, month: 3 }[range];
    const items = list.items.map((item) => {
      const hasData = item.sharedIds.length < item.nodeCount;

      return {
        id: item.id,
        name: item.name,
        userName: item.userName ?? "",
        up: Math.round(item.uploadBytes * scale),
        down: Math.round(item.downloadBytes * scale),
        estimated: false,
        hasData,
        coverage: !hasData
          ? "当前入口未提供计量"
          : item.sharedIds.length
            ? "仅部分入口可计量"
            : "",
      };
    });

    if (bare.endsWith("/summary")) {
      const up = items.reduce((total, row) => total + row.up, 0);
      const down = items.reduce((total, row) => total + row.down, 0);

      return { code: 0, data: { items, up, down } };
    }
    const row = items.find((item) => item.id === id);
    const source = list.items.find((item) => item.id === id);

    if (!row || !source) return { code: -1, msg: "订阅不存在" };
    const points = Array.from({ length: count }, (_, index) => {
      const d = new Date();
      const offset = index + 1 - count;

      d.setMinutes(0, 0, 0);
      if (range !== "hour") d.setHours(0);
      if (range === "hour") d.setHours(d.getHours() + offset);
      if (range === "day") d.setDate(d.getDate() + offset);
      if (range === "month") d.setMonth(d.getMonth() + offset, 1);
      const share = (n: number) =>
        Math.round(n * ((index + 1) / count) ** 2) -
        Math.round(n * (index / count) ** 2);

      return { time: d.getTime(), up: share(row.up), down: share(row.down) };
    });

    return {
      code: 0,
      data: { ...row, range, points, since: source.trafficSince + delta },
    };
  }
  if (bare === "route-policy/inspect" || bare === "route-policy/targets") {
    return { code: -1, msg: "静态演示不提供规则校验与试算" };
  }
  if (PROBES[bare]) {
    const [list, field] = PROBES[bare];
    const ids: number[] = JSON.parse(String(config.data || "{}")).ids ?? [];
    const items = (book[list]?.[0]?.res.data ?? []) as Array<
      Record<string, unknown>
    >;
    const data = Object.fromEntries(
      items
        .filter((i) => ids.length === 0 || ids.includes(Number(i.id)))
        .filter((i) => i[field])
        .map((i) => [String(i.id), i[field]]),
    );

    await new Promise((r) => setTimeout(r, 600));

    return shiftTimes(
      { code: 0, msg: "操作成功", data },
      fixtures.recordedAt,
      delta,
    );
  }
  if (entries?.length && !write) {
    const hit = entries.find((e) => e.key === key) ?? entries[0];

    return shiftTimes(structuredClone(hit.res), fixtures.recordedAt, delta);
  }
  if (write) {
    if (Date.now() - lastNotice > 4000) {
      lastNotice = Date.now();
      toast("演示站不会保存修改，刷新后还原", { icon: "ℹ️", id: "demo-write" });
    }
    let echo: unknown = null;

    if (/^(save|create|update)$/.test(last)) {
      try {
        const body =
          typeof config.data === "string"
            ? JSON.parse(config.data)
            : config.data;

        echo = { id: Date.now() % 100000, ...body };
      } catch {
        echo = null;
      }
    }

    return { code: 0, msg: "操作成功", data: echo, ts: Date.now() };
  }

  // Not recorded: an empty answer most pages render as "nothing yet". The
  // CI check (scripts/demo/check.mjs) fails on this warning, so new pages
  // get recorded (scripts/demo/README.md).
  // eslint-disable-next-line no-console
  console.warn(`[demo] not recorded: ${bare}`);

  return { code: 0, msg: "操作成功", data: [], ts: Date.now() };
}

const demoAdapter: AxiosAdapter = async (config) => {
  const data = await answer(config);

  return {
    data,
    status: 200,
    statusText: "OK",
    headers: {},
    config,
    request: {},
  } as AxiosResponse;
};

/** Answers the API in the browser and signs in as the demo admin. */
export function installDemo() {
  axios.defaults.adapter = demoAdapter;
  if (!localStorage.getItem("token")?.startsWith("demo")) {
    for (const [k, v] of Object.entries(SESSIONS.admin)) {
      localStorage.setItem(k, v);
    }
  }
}

/**
 * The node page and monitoring get live metrics over a WebSocket; the demo
 * plays plausible ones for the demo nodes instead.
 */
export function startDemoRealtime(
  onMessage: (m: Record<string, unknown>) => void,
) {
  let stopped = false;
  let timer = 0;
  const totals: Record<number, [number, number]> = {};

  void (async () => {
    fixtures ??= await loadFixtures();
    const nodes = (fixtures.admin["node/list"]?.[0]?.res.data ?? []) as Array<{
      id: number;
    }>;
    const tick = () => {
      if (stopped) return;
      const t = Date.now() / 1000;

      for (const n of nodes) {
        const wave = 0.5 + 0.5 * Math.sin(t / 40 + n.id);
        const inSpeed = Math.round(
          (8 + 40 * wave + 6 * Math.random()) * 131072,
        );
        const outSpeed = Math.round(inSpeed * (0.9 + 0.2 * Math.random()));
        const [inTotal, outTotal] = totals[n.id] ?? [
          n.id * 7.3e11,
          n.id * 6.9e11,
        ];

        totals[n.id] = [inTotal + inSpeed * 3, outTotal + outSpeed * 3];
        onMessage({ id: n.id, type: "status", data: 1 });
        onMessage({
          id: n.id,
          type: "metric",
          data: {
            cpuUsage: Math.round((6 + 30 * wave + 5 * Math.random()) * 10) / 10,
            memoryUsage: Math.round((32 + 12 * wave) * 10) / 10,
            diskUsage: 23.5,
            netInBytes: totals[n.id][0],
            netOutBytes: totals[n.id][1],
            netInSpeed: inSpeed,
            netOutSpeed: outSpeed,
            load1: Math.round((0.2 + 1.2 * wave) * 100) / 100,
            load5: Math.round((0.3 + wave) * 100) / 100,
            load15: Math.round((0.4 + 0.8 * wave) * 100) / 100,
            tcpConns: Math.round(120 + 500 * wave),
            udpConns: Math.round(12 + 50 * wave),
            uptime: 86400 * 21 + Math.round(t % 86400),
          },
        });
      }
      timer = window.setTimeout(tick, 3000);
    };

    tick();
  })();

  return () => {
    stopped = true;
    window.clearTimeout(timer);
  };
}
