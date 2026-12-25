// Drives a headless Chrome with a profile of its own. import { open } from './page.mjs'; const p = await open(7, 'admin'); await p.go('/policies'); ...; await p.close()
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync, rmSync, existsSync } from "node:fs";
const F = new URL("../.work/env", import.meta.url).pathname,
  sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export async function open(n, who = "admin", { width = 1360, height = 900, signIn = true } = {}) {
  const dir = mkdtempSync(F + "/chrome-"),
    base = `http://127.0.0.1:${18200 + n}`;
  const proc = spawn(
    process.env.CHROME,
    [
      "--headless=new",
      "--remote-debugging-port=0",
      `--user-data-dir=${dir}`,
      "--no-first-run",
      "--no-default-browser-check",
      "--disable-background-networking",
      "--disable-component-update",
      "--disable-sync",
      "--disable-extensions",
      "--mute-audio",
      "--hide-scrollbars",
      `--window-size=${width},${height}`,
      "about:blank",
    ],
    { stdio: "ignore" },
  );
  for (let i = 0; i < 100 && !existsSync(dir + "/DevToolsActivePort"); i++) await sleep(100);
  const port = readFileSync(dir + "/DevToolsActivePort", "utf8").split("\n")[0];
  let tabs;
  for (let i = 0; i < 50; i++) {
    try {
      tabs = await (await fetch(`http://127.0.0.1:${port}/json`)).json();
      if (tabs.some((t) => t.type === "page")) break;
    } catch {}
    await sleep(100);
  }
  const ws = new WebSocket(tabs.find((t) => t.type === "page").webSocketDebuggerUrl);
  await new Promise((r) => (ws.onopen = r));
  let id = 0;
  const wait = new Map(),
    log = [];
  ws.onmessage = (m) => {
    const d = JSON.parse(m.data);
    if (d.id) {
      wait.get(d.id)?.(d);
      wait.delete(d.id);
    } else if (d.method === "Runtime.exceptionThrown")
      log.push("EXCEPTION " + (d.params.exceptionDetails.exception?.description || d.params.exceptionDetails.text).slice(0, 200));
    else if (d.method === "Runtime.consoleAPICalled" && d.params.type === "error")
      log.push(
        "console.error " +
          d.params.args
            .map((a) => a.value || a.description || "")
            .join(" ")
            .slice(0, 200),
      );
    else if (d.method === "Page.javascriptDialogOpening") p.send("Page.handleJavaScriptDialog", { accept: true });
  };
  const p = {
    base,
    log,
    send: (method, params = {}) =>
      new Promise((r) => {
        wait.set(++id, r);
        ws.send(JSON.stringify({ id, method, params }));
      }),
    async js(code) {
      const r = await p.send("Runtime.evaluate", {
        expression: `(async()=>{${code.includes("return") ? code : "return " + code}})()`,
        awaitPromise: true,
        returnByValue: true,
      });
      if (r.result?.exceptionDetails)
        throw new Error("page: " + (r.result.exceptionDetails.exception?.description || r.result.exceptionDetails.text).slice(0, 300));
      return r.result?.result?.value;
    },
    async go(path) {
      await p.send("Page.navigate", { url: base + path });
      await sleep(300);
      await p.settle();
    },
    async settle(ms = 700) {
      let last = "",
        same = 0;
      for (let i = 0; i < 60 && same < 3; i++) {
        await sleep(ms / 3);
        const t = await p.js('document.body?.innerText.length + ":" + document.querySelectorAll("*").length').catch(() => "");
        same = t === last ? same + 1 : 0;
        last = t;
      }
    },
    text: () => p.js("document.body.innerText"),
    has: async (t) => (await p.text()).includes(t),
    // clicks the smallest visible element with this text (button, link, tab, option ...)
    async click(
      text,
      {
        sel = "button,a,[role=tab],[role=option],[role=menuitem],[role=button],[role=switch],label,li,summary,[role=checkbox],[role=radio]",
        nth = 0,
        exact = true,
      } = {},
    ) {
      const r = await p.js(
        `const t=${JSON.stringify(text)};const vis=e=>{const b=e.getBoundingClientRect();return b.width>0&&b.height>0&&getComputedStyle(e).visibility!=='hidden'};const l=[...document.querySelectorAll(${JSON.stringify(sel)})].filter(e=>vis(e)&&((e.innerText||'').trim()${exact ? "===" : ".includes("}t${exact ? "" : ")"}||e.getAttribute('aria-label')===t||e.title===t)).sort((a,b)=>a.querySelectorAll('*').length-b.querySelectorAll('*').length);const e=l[${nth}];if(!e)return null;e.scrollIntoView({block:'center'});const b=e.getBoundingClientRect();return {x:b.x+b.width/2,y:b.y+b.height/2,n:l.length}`,
      );
      if (!r) throw new Error("nothing to click: " + text);
      for (const type of ["mousePressed", "mouseReleased"]) await p.send("Input.dispatchMouseEvent", { type, x: r.x, y: r.y, button: "left", clickCount: 1 });
      await sleep(250);
      return r;
    },
    async at(x, y) {
      for (const type of ["mousePressed", "mouseReleased"]) await p.send("Input.dispatchMouseEvent", { type, x, y, button: "left", clickCount: 1 });
      await sleep(250);
    },
    // types into the input found by label, placeholder or selector
    async type(which, value, nth = 0) {
      const ok = await p.js(
        `const w=${JSON.stringify(which)};const vis=e=>{const b=e.getBoundingClientRect();return b.width>0&&b.height>0};let l=[];try{l=[...document.querySelectorAll(w)].filter(vis)}catch{};if(!l.length)l=[...document.querySelectorAll('input,textarea')].filter(e=>vis(e)&&((e.placeholder||'').includes(w)||(e.getAttribute('aria-label')||'').includes(w)||[...(e.labels||[])].some(x=>x.innerText.includes(w))));const e=l[${nth}];if(!e)return false;e.scrollIntoView({block:'center'});e.focus();e.select?.();return true`,
      );
      if (!ok) throw new Error("no field: " + which);
      await p.send("Input.dispatchKeyEvent", { type: "keyDown", key: "a", code: "KeyA", modifiers: 4, commands: ["selectAll"] });
      await p.send("Input.insertText", { text: String(value) });
      await sleep(120);
    },
    async key(key) {
      const codes = { Enter: 13, Escape: 27, Tab: 9 };
      for (const type of ["keyDown", "keyUp"])
        await p.send("Input.dispatchKeyEvent", {
          type,
          key,
          code: key,
          windowsVirtualKeyCode: codes[key],
          ...(key === "Enter" && type === "keyDown" ? { text: "\r" } : {}),
        });
      await sleep(200);
    },
    async shot(name, full = false) {
      const m = full ? await p.send("Page.getLayoutMetrics") : null;
      const r = await p.send("Page.captureScreenshot", {
        format: "png",
        ...(full ? { captureBeyondViewport: true, clip: { x: 0, y: 0, width, height: Math.min(6000, m.result.cssContentSize.height), scale: 1 } } : {}),
      });
      writeFileSync(`${HERE}/out/${name}.png`, Buffer.from(r.result.data, "base64"));
      return `${HERE}/out/${name}.png`;
    },
    async close() {
      try {
        ws.close();
      } catch {}
      proc.kill();
      await sleep(500);
      for (let i = 0; i < 12; i++) {
        try {
          rmSync(dir, { recursive: true, force: true });
        } catch {}
        await sleep(300);
        if (!existsSync(dir)) break;
      }
    },
  };
  await p.send("Page.enable");
  await p.send("Runtime.enable");
  await p.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 600 });
  if (signIn) {
    const pw = JSON.parse(readFileSync(`${F}/${n}/logins.json`, "utf8"))[who];
    await p.go("/");
    for (let i = 0; i < 40 && !(await p.js('!!document.querySelector("input[type=password]")')); i++) await sleep(200);
    await p.type("input:not([type=password])", who);
    await p.type("input[type=password]", pw);
    await p.key("Enter");
    for (let i = 0; i < 40 && (await p.js('!!document.querySelector("input[type=password]")')); i++) await sleep(200);
    await p.settle();
  }
  return p;
}
export { sleep };
