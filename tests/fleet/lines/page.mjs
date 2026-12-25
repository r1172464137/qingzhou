// Drives a headless Chrome over its debugging port. Reads one JSON command per line, answers one JSON line. Started by web.py.
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { writeFileSync, rmSync } from "node:fs";
const [, , profile, port] = process.argv;
const chrome = spawn(
  process.env.CHROME,
  [
    "--headless=new",
    `--user-data-dir=${profile}`,
    `--remote-debugging-port=${port}`,
    "--no-first-run",
    "--no-default-browser-check",
    "--disable-gpu",
    "--disable-extensions",
    "--disable-background-networking",
    "--disable-sync",
    "--disable-component-update",
    "--lang=zh-CN",
    "--window-size=1400,1100",
    "about:blank",
  ],
  { stdio: "ignore" },
);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let t;
for (let i = 0; i < 80 && !t; i++) {
  await sleep(100);
  try {
    t = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find((x) => x.type === "page");
  } catch {}
}
const ws = new WebSocket(t.webSocketDebuggerUrl);
await new Promise((r) => (ws.onopen = r));
let id = 0;
const wait = new Map(),
  log = [];
ws.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.id) {
    wait.get(d.id)?.(d);
    wait.delete(d.id);
  } else if (d.method === "Page.javascriptDialogOpening") {
    log.push("dialog: " + d.params.message);
    send("Page.handleJavaScriptDialog", { accept: true });
  } else if (d.method === "Runtime.exceptionThrown")
    log.push("error: " + (d.params.exceptionDetails.exception?.description || d.params.exceptionDetails.text).slice(0, 200));
};
const send = (method, params = {}) =>
  new Promise((r) => {
    const i = ++id;
    wait.set(i, r);
    ws.send(JSON.stringify({ id: i, method, params }));
  });
await send("Page.enable");
await send("Runtime.enable");
const js = async (e) => {
  const r = await send("Runtime.evaluate", { expression: `(async()=>{${e}})()`, awaitPromise: true, returnByValue: true });
  if (r.result?.exceptionDetails) return { error: r.result.exceptionDetails.exception?.description?.slice(0, 400) || "error" };
  return { value: r.result?.result?.value };
};
const mouse = async (x, y) => {
  for (const type of ["mouseMoved", "mousePressed", "mouseReleased"])
    await send("Input.dispatchMouseEvent", { type, x, y, button: type === "mouseMoved" ? "none" : "left", clickCount: type === "mouseMoved" ? 0 : 1 });
};
const ops = {
  goto: async (c) => {
    await send("Page.navigate", { url: c.url });
    await sleep(c.wait ?? 1500);
    return {};
  },
  js: (c) => js(c.js),
  click: async (c) => {
    const r = await js(
      `const F=${JSON.stringify(c)}; const root=F.in?[...document.querySelectorAll(F.in)].pop():document; const all=[...(root||document).querySelectorAll(F.sel||'button,a,[role=button],[role=option],[role=tab],[role=menuitem],[role=combobox],label,li,summary')].filter(e=>{const b=e.getBoundingClientRect();return b.width>0&&b.height>0}); const n=(s)=>(s||'').replace(/\\s+/g,' ').trim(); let m=all.filter(e=>F.text===undefined||n(e.innerText)===F.text||n(e.getAttribute('aria-label'))===F.text); if(!m.length&&F.text!==undefined) m=all.filter(e=>n(e.innerText).includes(F.text)||n(e.getAttribute('aria-label')).includes(F.text)); m.sort((a,b)=>n(a.innerText).length-n(b.innerText).length); const e=F.nth===undefined?m[0]:m[F.nth]; if(!e) return null; e.scrollIntoView({block:'center'}); await new Promise(r=>setTimeout(r,80)); const b=e.getBoundingClientRect(); return [b.x+b.width/2,b.y+b.height/2,n(e.innerText).slice(0,60)];`,
    );
    if (!r.value) return { error: "not found: " + (c.text ?? c.sel) };
    await mouse(r.value[0], r.value[1]);
    await sleep(c.wait ?? 350);
    return { value: r.value[2] };
  },
  fill: async (c) => {
    const r = await js(
      `const F=${JSON.stringify(c)}; const f=[...document.querySelectorAll('input,textarea')].filter(e=>e.getBoundingClientRect().width>0); const lab=(e)=>[e.placeholder,e.getAttribute('aria-label'),e.id&&document.querySelector('label[for="'+CSS.escape(e.id)+'"]')?.innerText,e.closest('label')?.innerText].filter(Boolean).join('|'); const m=f.filter(e=>lab(e).includes(F.label)); const e=m[F.nth||0]; if(!e) return null; e.scrollIntoView({block:'center'}); e.focus(); e.select&&e.select(); return lab(e);`,
    );
    if (!r.value) return { error: "no field: " + c.label };
    await send("Input.insertText", { text: c.text });
    await sleep(c.wait ?? 120);
    return { value: r.value };
  },
  key: async (c) => {
    for (const type of ["keyDown", "keyUp"])
      await send("Input.dispatchKeyEvent", { type, key: c.key, code: c.key, windowsVirtualKeyCode: { Escape: 27, Enter: 13, Tab: 9 }[c.key] || 0 });
    await sleep(200);
    return {};
  },
  shot: async (c) => {
    const r = await send("Page.captureScreenshot", { format: "png" });
    writeFileSync(c.file, Buffer.from(r.result.data, "base64"));
    return { value: c.file };
  },
  log: async () => ({ value: log.splice(0) }),
};
console.log(JSON.stringify({ ready: true }));
for await (const line of createInterface({ input: process.stdin })) {
  let c, r;
  try {
    c = JSON.parse(line);
    if (c.op === "quit") break;
    r = await ops[c.op](c);
  } catch (e) {
    r = { error: String(e).slice(0, 300) };
  }
  console.log(JSON.stringify(r ?? {}));
}
chrome.kill();
await sleep(400);
try {
  rmSync(profile, { recursive: true, force: true });
} catch {}
process.exit(0);
