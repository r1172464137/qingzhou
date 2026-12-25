// A small driver for a headless Chrome with its own profile (DevTools protocol, no packages).
import { spawn, execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export class Browser {
  static async launch(dir, extra = []) {
    fs.rmSync(dir, { recursive: true, force: true });
    fs.mkdirSync(dir, { recursive: true });
    const b = new Browser();
    b.dir = dir;
    process.on("exit", () => {
      try {
        b.proc.kill("SIGKILL");
      } catch {}
    });
    b.proc = spawn(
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
        "--use-mock-keychain",
        "--password-store=basic",
        "--window-size=1360,900",
        "--no-proxy-server",
        "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1, EXCLUDE localhost",
        "--lang=zh-CN",
        ...extra,
        "about:blank",
      ],
      { stdio: "ignore" },
    );
    const f = path.join(dir, "DevToolsActivePort");
    for (let i = 0; i < 300 && !(fs.existsSync(f) && fs.readFileSync(f, "utf8").includes("\n")); i++) await sleep(100);
    if (!fs.existsSync(f)) {
      b.proc.kill("SIGKILL");
      throw new Error("Chrome does not start");
    }
    const [port, p] = fs.readFileSync(f, "utf8").trim().split("\n");
    b.ws = new WebSocket(`ws://127.0.0.1:${port}${p}`);
    b.id = 0;
    b.wait = new Map();
    b.handlers = [];
    await new Promise((ok, no) => {
      b.ws.onopen = ok;
      b.ws.onerror = no;
    });
    b.ws.onmessage = (m) => {
      const d = JSON.parse(m.data);
      if (d.id) {
        const w = b.wait.get(d.id);
        b.wait.delete(d.id);
        d.error ? w.no(new Error(`${w.method}: ${d.error.message}`)) : w.ok(d.result);
      } else for (const h of [...b.handlers]) h(d);
    };
    return b;
  }
  send(method, params = {}, sessionId) {
    const id = ++this.id;
    return new Promise((ok, no) => {
      const t = setTimeout(() => {
        this.wait.delete(id);
        no(new Error(method + ": no answer in 20 s " + JSON.stringify(params).slice(0, 120)));
      }, 20000);
      this.wait.set(id, {
        ok: (v) => {
          clearTimeout(t);
          ok(v);
        },
        no: (e) => {
          clearTimeout(t);
          no(e);
        },
        method,
      });
      this.ws.send(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }));
    });
  }
  async context() {
    return (await this.send("Target.createBrowserContext")).browserContextId;
  }
  async page(ctx, { width = 1360, height = 900, mobile = false } = {}) {
    const { targetId } = await this.send("Target.createTarget", { url: "about:blank", ...(ctx ? { browserContextId: ctx } : {}) });
    const { sessionId } = await this.send("Target.attachToTarget", { targetId, flatten: true });
    const p = new Page(this, sessionId, targetId);
    p.ctx = ctx;
    await p.send("Page.enable");
    await p.send("Runtime.enable");
    await p.send("Network.enable");
    await p.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile });
    await p.send("Emulation.setFocusEmulationEnabled", { enabled: true });
    return p;
  }
  close() {
    try {
      this.ws.close();
    } catch {}
    this.proc.kill();
    return new Promise((r) => {
      this.proc.on("exit", r);
      setTimeout(() => {
        try {
          this.proc.kill("SIGKILL");
        } catch {}
        r();
      }, 3000);
    }).then(async () => {
      await sleep(200);
      fs.rmSync(this.dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    });
  }
}
export class Page {
  constructor(b, sid, tid) {
    this.b = b;
    this.sid = sid;
    this.tid = tid;
    this.console = [];
    this.requests = [];
    this.dialogs = [];
    this.sockets = [];
    b.handlers.push((d) => {
      if (d.sessionId !== sid) return;
      if (d.method === "Runtime.consoleAPICalled") this.console.push(`${d.params.type}: ` + d.params.args.map((a) => a.value ?? a.description ?? "").join(" "));
      if (d.method === "Runtime.exceptionThrown")
        this.console.push("EXCEPTION: " + (d.params.exceptionDetails.exception?.description || d.params.exceptionDetails.text));
      if (d.method === "Network.requestWillBeSent") this.requests.push({ url: d.params.request.url, method: d.params.request.method, at: Date.now() });
      if (d.method === "Network.webSocketCreated") this.sockets.push({ url: d.params.url, at: Date.now() });
      if (d.method === "Page.javascriptDialogOpening") {
        this.dialogs.push(d.params.message);
        this.send("Page.handleJavaScriptDialog", { accept: this.accept !== false });
      }
      if (d.method === "Fetch.requestPaused") this.onpaused?.(d.params);
    });
  }
  send(m, p) {
    return this.b.send(m, p, this.sid);
  }
  async goto(url, wait = true) {
    await this.send("Page.navigate", { url });
    if (wait) {
      await sleep(150);
      await this.until(`document.readyState === 'complete'`, 15000);
    }
  }
  async eval(expression) {
    const r = await this.send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
    return r.result.value;
  }
  async until(expression, ms = 10000) {
    const end = Date.now() + ms;
    for (;;) {
      try {
        const v = await this.eval(expression);
        if (v) return v;
      } catch {}
      if (Date.now() > end) return false;
      await sleep(100);
    }
  }
  text() {
    return this.eval("document.body.innerText");
  }
  has(t, ms = 8000) {
    return this.until(`document.body.innerText.includes(${JSON.stringify(t)})`, ms);
  }
  gone(t, ms = 8000) {
    return this.until(`!document.body.innerText.includes(${JSON.stringify(t)})`, ms);
  }
  async clickAt(x, y) {
    for (const type of ["mouseMoved", "mousePressed", "mouseReleased"])
      await this.send("Input.dispatchMouseEvent", { type, x, y, button: type === "mouseMoved" ? "none" : "left", clickCount: 1 });
  }
  /** Clicks the innermost visible element for which the JS function (el) => bool holds. */
  async clickIf(fn, sel = "button,a,[role=tab],[role=button],[role=checkbox],[role=switch],[role=menuitem],[role=option],label", nth = 0, ms = 6000) {
    const js = `(() => { const l = [...document.querySelectorAll(${JSON.stringify(sel)})].filter((e) => { const r = e.getBoundingClientRect(); return r.width && r.height && (${fn})(e); }); const e = l[${nth} < 0 ? l.length + ${nth} : ${nth}]; if (!e) return null; e.scrollIntoView({ block: 'center' }); const r = e.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`;
    const end = Date.now() + ms;
    let p = null;
    while (!p && Date.now() < end) {
      p = await this.eval(js);
      if (!p) await sleep(100);
    }
    if (!p) throw new Error("nothing to click: " + fn + " in " + sel);
    await sleep(80);
    p = (await this.eval(js)) || p;
    await this.clickAt(...p);
    await sleep(120);
    return true;
  }
  click(text, sel, nth = 0) {
    return this.clickIf(`(e) => (e.innerText || e.getAttribute('aria-label') || '').trim() === ${JSON.stringify(text)}`, sel, nth);
  }
  clickHas(text, sel, nth = 0) {
    return this.clickIf(`(e) => (e.innerText || '').includes(${JSON.stringify(text)})`, sel, nth);
  }
  /** Types into the input that belongs to a label, placeholder, name or aria-label. */
  async fill(what, value, nth = 0) {
    const js = `(() => { const w = ${JSON.stringify(what)}; const vis = (e) => { const r = e.getBoundingClientRect(); return r.width && r.height; }; const l = [...document.querySelectorAll('input,textarea')].filter((e) => vis(e) && (e.placeholder === w || e.name === w || e.getAttribute('aria-label') === w || [...(e.labels || [])].some((x) => x.innerText.trim() === w))); let e = l[${nth}]; if (!e) { const t = [...document.querySelectorAll('label,p,span,div')].filter((x) => vis(x) && x.innerText?.trim() === w).pop(); let box = t; for (let i = 0; box && i < 6 && !e; i++) { box = box.parentElement; e = [...(box?.querySelectorAll('input:not([type=file]),textarea') || [])].filter(vis)[0]; } } if (!e) return false; e.scrollIntoView({ block: 'center' }); e.focus(); e.select?.(); return true; })()`;
    if (!(await this.until(js, 5000))) throw new Error("no field: " + what);
    if (value === "") {
      await this.key("Backspace", 8);
    } else await this.send("Input.insertText", { text: value });
    await sleep(60);
  }
  async key(key, code) {
    for (const type of ["keyDown", "keyUp"])
      await this.send("Input.dispatchKeyEvent", { type, key, windowsVirtualKeyCode: code, ...(key === "Enter" && type === "keyDown" ? { text: "\r" } : {}) });
  }
  async shot(file) {
    const { data } = await this.send("Page.captureScreenshot", { format: "png" });
    fs.writeFileSync(file, Buffer.from(data, "base64"));
    return file;
  }
  async files(selector, files) {
    const { root } = await this.send("DOM.getDocument", { depth: -1 });
    const { nodeIds } = await this.send("DOM.querySelectorAll", { nodeId: root.nodeId, selector });
    await this.send("DOM.setFileInputFiles", { files, nodeId: nodeIds[nodeIds.length - 1] });
  }
  toasts() {
    return this.eval(`[...document.querySelectorAll('[role=status],[role=alert]')].map((e) => e.innerText.trim()).filter(Boolean)`);
  }
  async toast(ms = 8000) {
    const t = await this.until(
      `(() => { const l = [...document.querySelectorAll('[role=status],[role=alert]')].map((e) => e.innerText.trim()).filter(Boolean); return l.length ? l.join(' | ') : null; })()`,
      ms,
    );
    return t || "";
  }
  async intercept(patterns, fn) {
    this.onpaused = async (p) => {
      try {
        const r = await fn(p.request);
        if (r)
          await this.send("Fetch.fulfillRequest", {
            requestId: p.requestId,
            responseCode: r.status || 200,
            responseHeaders: Object.entries(r.headers || {}).map(([name, value]) => ({ name, value })),
            body: Buffer.from(r.body || "").toString("base64"),
          });
        else await this.send("Fetch.continueRequest", { requestId: p.requestId });
      } catch (e) {
        this.console.push("intercept: " + e.message);
      }
    };
    await this.send("Fetch.enable", { patterns: patterns.map((urlPattern) => ({ urlPattern })) });
  }
  async signin(base, user, pw) {
    await this.goto(base + "/");
    await this.fill("username", user);
    await this.fill("password", pw);
    await this.click("登录", "button");
  }
  close() {
    return this.b.send("Target.closeTarget", { targetId: this.tid });
  }
}
