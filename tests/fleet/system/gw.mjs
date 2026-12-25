// The API over /gw with the page's own client: gw.mjs <n>. Prints PASS/FAIL lines.
const store = new Map();
globalThis.localStorage = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, String(v)), removeItem: (k) => store.delete(k) };
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
const D = path.dirname(new URL(import.meta.url).pathname),
  n = +process.argv[2],
  W = path.resolve(D, "../.work/env", String(n)),
  bundle = path.resolve(D, "../.work/gateway.mjs");
const { apiFetch, RealtimeSocket } = await import(bundle),
  base = `http://127.0.0.1:${18200 + n}`,
  pw = JSON.parse(fs.readFileSync(`${W}/logins.json`)).admin;
globalThis.window = { location: { href: base + "/" } };
const check = (name, ok, info = "") => console.log((ok ? "PASS " : "FAIL ") + "gateway: " + name + (ok ? "" : "   " + JSON.stringify(info).slice(0, 300))),
  sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let token = "";
const call = async (p, body = {}, init = {}) => {
  const r = await apiFetch(`${base}/api/v1/${p}`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...(token ? { Authorization: token } : {}) },
      body: JSON.stringify(body),
      ...init,
    }),
    t = await r.text();
  try {
    return { http: r.status, ...JSON.parse(t) };
  } catch {
    return { http: r.status, text: t.slice(0, 80) };
  }
};
check("without a session", (await call("node/list")).code === 401);
const l = await call("user/login", { username: "admin", password: pw, captchaId: "" });
token = l.data?.token;
check("sign-in", l.code === 0, l);
const a = await call("node/list");
check("list of servers", a.data?.length === 5, a);
check("unknown address", (await call("no/such/thing")).http === 404);
const big = "z".repeat(3e6);
await call("config/update", { note_test: big });
check("3 MB there and back", (await call("config/get", { name: "note_test" })).data?.value === big);
await call("config/update", { note_test: "" });
const fd = new FormData();
fd.append("file", new Blob([fs.readFileSync(`${W}/themes/good.tar.gz`)]), "theme.tar.gz");
const up = await (await apiFetch(`${base}/api/v1/status-theme/upload`, { method: "POST", headers: { Authorization: token }, body: fd })).json(),
  pic = await apiFetch(`${base}/api/v1/status-theme/preview?short=lumina`, { headers: { Authorization: token } });
check("upload and picture", up.code === 0 && pic.headers.get("Content-Type") === "image/png" && (await pic.arrayBuffer()).byteLength > 500, up);
await call("status-theme/delete", { short: "lumina" });
check(
  "30 requests at once",
  (await Promise.all(Array.from({ length: 30 }, () => call("node/list")))).every((r) => r.code === 0),
);
const wire = [],
  f = globalThis.fetch;
globalThis.fetch = async (i, o) => {
  const body = o?.body ?? (i instanceof Request ? new Uint8Array(await i.clone().arrayBuffer()) : null);
  wire.push([typeof i === "string" ? i : i.url, body ? Buffer.from(body).toString("latin1") : ""]);
  return f(i, o);
};
await call("member/list");
globalThis.fetch = f;
check(
  "an onlooker sees neither address nor session",
  wire.length === 1 && wire[0][0].endsWith("/gw") && !/member|eyJ/.test(wire[0][1]),
  wire.map((w) => w[0]),
);
const socket = async () => new RealtimeSocket(`${base}/api/v1/`, (await call("realtime/ticket")).data.ticket),
  opened = (s, ms = 6000) =>
    new Promise((r) => {
      s.onopen = () => r(true);
      setTimeout(() => r(false), ms);
    });
const s = await socket(),
  got = [];
let closed = false;
s.onmessage = (d) => got.push(JSON.parse(d));
s.onclose = () => {
  closed = true;
};
check("live connection opens", await opened(s));
for (let i = 0; i < 100 && got.length < 4; i++) await sleep(100);
check("live figures arrive", got.length >= 4, got.length);
execFileSync("docker", ["restart", "-t", "3", `qf${n}-panel`]);
for (let i = 0; i < 160; i++) {
  try {
    if ((await f(`${base}/flow/test`)).ok) break;
  } catch {}
  await sleep(250);
}
check("a panel restart closes the live connection", closed);
const again = await call("node/list");
check("the first call after the restart works with the new key", again.code === 0, again);
const s2 = await socket();
let n2 = 0;
s2.onmessage = () => n2++;
await opened(s2);
for (let i = 0; i < 200 && n2 < 2; i++) await sleep(100);
check("a new live connection", n2 >= 2, n2);
process.exit(0);
