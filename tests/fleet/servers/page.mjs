// Minimal driver for a headless Chrome: node page.mjs <base url> <script.mjs>; the script gets {go, click, type, text, shot, js, wait, ...}.
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";
const [base, script, port = "9333"] = process.argv.slice(2),
  here = path.dirname(new URL(import.meta.url).pathname),
  prof = path.resolve(here, "../.work/env/chrome-profile-" + port);
fs.rmSync(prof, { recursive: true, force: true });
const chrome = spawn(
  process.env.CHROME,
  [
    "--headless=new",
    "--remote-debugging-port=" + port,
    "--user-data-dir=" + prof,
    "--no-first-run",
    "--no-default-browser-check",
    "--disable-background-networking",
    "--disable-component-update",
    "--disable-sync",
    "--use-mock-keychain",
    "--window-size=1400,1000",
    "about:blank",
  ],
  { stdio: "ignore" },
);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let tabs;
for (let i = 0; i < 60; i++) {
  try {
    tabs = await (await fetch(`http://127.0.0.1:${port}/json`)).json();
    if (tabs.find((t) => t.type === "page")) break;
  } catch {}
  await sleep(200);
}
const ws = new WebSocket(tabs.find((t) => t.type === "page").webSocketDebuggerUrl);
await new Promise((r) => (ws.onopen = r));
let id = 0;
const pend = new Map(),
  logs = [];
ws.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.id) {
    const p = pend.get(d.id);
    pend.delete(d.id);
    d.error ? p[1](new Error(JSON.stringify(d.error))) : p[0](d.result);
  } else if (d.method === "Runtime.exceptionThrown") logs.push("EXC " + (d.params.exceptionDetails.exception?.description ?? "").slice(0, 300));
  else if (d.method === "Runtime.consoleAPICalled" && d.params.type === "error")
    logs.push(
      "ERR " +
        d.params.args
          .map((a) => a.value ?? a.description)
          .join(" ")
          .slice(0, 300),
    );
};
const cdp = (method, params = {}) =>
  new Promise((a, b) => {
    pend.set(++id, [a, b]);
    ws.send(JSON.stringify({ id, method, params }));
  });
await cdp("Page.enable");
await cdp("Runtime.enable");
await cdp("Emulation.setDeviceMetricsOverride", { width: 1400, height: 1000, deviceScaleFactor: 1, mobile: false });
await cdp("Page.addScriptToEvaluateOnNewDocument", {
  source: `window.__toasts=[];new MutationObserver(ms=>{for(const m of ms)for(const n of m.addedNodes)if(n.nodeType===1){for(const e of [n,...n.querySelectorAll('[role=status]')])if(e.getAttribute&&e.getAttribute('role')==='status'&&e.textContent)window.__toasts.push(e.textContent)}}).observe(document,{childList:true,subtree:true});window.__copied=[];if(navigator.clipboard)navigator.clipboard.writeText=async t=>{window.__copied.push(t)};`,
});
const js = async (f, ...a) => {
  const r = await cdp("Runtime.evaluate", {
    expression: `(${typeof f === "function" ? f : "()=>(" + f + ")"})(${a.map((x) => JSON.stringify(x)).join(",")})`,
    awaitPromise: true,
    returnByValue: true,
  });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
  return r.result.value;
};
const until = async (f, t = 8000, ...a) => {
  const e = Date.now() + t;
  while (Date.now() < e) {
    try {
      const v = await js(f, ...a);
      if (v) return v;
    } catch {}
    await sleep(100);
  }
  return null;
};
const find = `(t,scope,n)=>{const root=scope?[...document.querySelectorAll(scope)].filter(e=>e.offsetParent!==null||e.getClientRects().length).pop():document;if(!root)return null;const vis=e=>{const r=e.getBoundingClientRect();return r.width>0&&r.height>0&&getComputedStyle(e).visibility!=='hidden'};const c=[...root.querySelectorAll('button,a,[role=button],[role=menuitem],[role=option],[role=tab],[role=switch],[role=checkbox],label,summary,input,textarea,li,span,p,div,h1,h2,h3')].filter(e=>vis(e)&&((e.getAttribute('aria-label')||'').trim()===t||e.textContent.trim()===t));const s=c.sort((a,b)=>a.querySelectorAll('*').length-b.querySelectorAll('*').length)[n||0];if(!s)return null;s.scrollIntoView({block:'center'});const r=s.getBoundingClientRect();return[r.x+r.width/2,r.y+r.height/2]}`;
const mouse = async (x, y) => {
  await cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x, y });
  await cdp("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "left", clickCount: 1 });
  await cdp("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "left", clickCount: 1 });
  await sleep(250);
};
const click = async (t, scope, n = 0, wait = 5000) => {
  const e = Date.now() + wait;
  while (Date.now() < e) {
    const p = await js(`(${find})(${JSON.stringify(t)},${JSON.stringify(scope ?? null)},${n})`);
    if (p) {
      await sleep(120);
      const q = await js(`(${find})(${JSON.stringify(t)},${JSON.stringify(scope ?? null)},${n})`);
      await mouse(...(q ?? p));
      return true;
    }
    await sleep(150);
  }
  throw new Error("not found: " + t);
};
const sel = async (css, n = 0) => {
  const p = await until(
    (c, i) => {
      const e = [...document.querySelectorAll(c)].filter((x) => x.getClientRects().length)[i];
      if (!e) return null;
      e.scrollIntoView({ block: "center" });
      const r = e.getBoundingClientRect();
      return [r.x + r.width / 2, r.y + r.height / 2];
    },
    5000,
    css,
    n,
  );
  if (!p) throw new Error("no element " + css);
  return p;
};
const field = async (labelText, value, scope = "body") => {
  const ok = await until(
    (l, v, sc) => {
      const root = [...document.querySelectorAll(sc)].pop() ?? document;
      const lab = [...root.querySelectorAll("label,span,div")]
        .filter((e) => e.textContent.trim().replace(/\*$/, "").trim() === l && e.getClientRects().length)
        .sort((a, b) => a.querySelectorAll("*").length - b.querySelectorAll("*").length)[0];
      let i = lab && (lab.htmlFor ? document.getElementById(lab.htmlFor) : null);
      for (let p = lab; !i && p; p = p.parentElement) i = p.querySelector("input:not([type=checkbox]),textarea");
      if (!i) return false;
      const set = Object.getOwnPropertyDescriptor(i.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype, "value").set;
      i.focus();
      set.call(i, v);
      i.dispatchEvent(new Event("input", { bubbles: true }));
      i.dispatchEvent(new Event("change", { bubbles: true }));
      return true;
    },
    4000,
    labelText,
    value,
    scope,
  );
  if (!ok) throw new Error("no field " + labelText);
  await sleep(80);
};
const api = {
  cdp,
  js,
  until,
  sleep,
  mouse,
  click,
  sel,
  field,
  logs,
  go: async (p) => {
    await cdp("Page.navigate", { url: base + p });
    await sleep(900);
  },
  reload: async () => {
    await cdp("Page.reload");
    await sleep(1200);
  },
  clickSel: async (c, n) => mouse(...(await sel(c, n))),
  text: (c = "body") =>
    js(
      (c) =>
        [...document.querySelectorAll(c)]
          .filter((e) => e.getClientRects().length)
          .map((e) => e.innerText)
          .join("\n---\n"),
      c,
    ),
  dialog: () =>
    js(() =>
      [...document.querySelectorAll("[role=dialog]")]
        .filter((e) => e.getClientRects().length)
        .map((e) => e.innerText)
        .join("\n=====\n"),
    ),
  toasts: () =>
    js(() => {
      const t = window.__toasts;
      window.__toasts = [];
      return t;
    }),
  copied: () => js(() => window.__copied),
  key: async (k) => {
    const m = { Escape: 27, Enter: 13, Tab: 9 };
    await cdp("Input.dispatchKeyEvent", { type: "keyDown", key: k, code: k, windowsVirtualKeyCode: m[k] });
    await cdp("Input.dispatchKeyEvent", { type: "keyUp", key: k, code: k, windowsVirtualKeyCode: m[k] });
    await sleep(250);
  },
  shot: async (n, full) => {
    const r = await cdp("Page.captureScreenshot", { format: "png", captureBeyondViewport: !!full });
    fs.writeFileSync(`${here}/../.work/env/shots/${n}.png`, Buffer.from(r.data, "base64"));
  },
  login: async (user, pass) => {
    await api.go("/");
    await until(() => document.querySelectorAll("input").length >= 2, 15000);
    await js(
      (u, p) => {
        const [a, b] = document.querySelectorAll("input");
        for (const [i, v] of [
          [a, u],
          [b, p],
        ]) {
          Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(i, v);
          i.dispatchEvent(new Event("input", { bubbles: true }));
        }
      },
      user,
      pass,
    );
    await sleep(150);
    await js(() => {
      const b = [...document.querySelectorAll("button")].find((x) => /登录|登 录/.test(x.textContent) && !/GitHub|Passkey|通行/.test(x.textContent));
      b.click();
    });
    await until(() => !document.querySelector("input[type=password]"), 10000);
    await sleep(800);
  },
};
fs.mkdirSync(path.resolve(here, "../.work/env/shots"), { recursive: true });
let code = 0;
try {
  await (await import(pathToFileURL(path.resolve(script)))).default(api);
} catch (e) {
  console.log("SCRIPT ERROR", e.message);
  try {
    await api.shot("error");
  } catch {}
  code = 1;
}
if (logs.length) console.log("console:", [...new Set(logs)].slice(0, 12).join("\n   "));
chrome.kill();
await sleep(300);
fs.rmSync(prof, { recursive: true, force: true });
process.exit(code);
