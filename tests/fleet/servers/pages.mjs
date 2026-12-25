// The tour through the pages for run.py. Environment: QF_DIR (folder of the environment), QF_NET (its network).
import fs from "node:fs";
export default async (p) => {
  const W = process.env.QF_DIR + "/",
    NET = process.env.QF_NET,
    pw = JSON.parse(fs.readFileSync(W + "logins.json")).admin,
    D = "[role=dialog]",
    L = fs.existsSync(W + "links.json") ? JSON.parse(fs.readFileSync(W + "links.json")) : {};
  const step = (n, good, info = "") => console.log(`${good ? "PASS" : "FAIL"} ${n}${good ? "" : "   " + JSON.stringify(info)}`);
  const val = (l) =>
    p.js((l) => {
      const lab = [...document.querySelectorAll("[role=dialog] label")].find((e) => e.textContent.trim() === l);
      const i = lab && (document.getElementById(lab.htmlFor) || lab.parentElement.querySelector("input,textarea"));
      return i ? i.value : null;
    }, l);
  const pick = (label, text) =>
    p.js(
      (l, t) => {
        const lab = [...document.querySelectorAll("[role=dialog] label,[role=dialog] span,[role=dialog] div")]
          .filter((e) => e.textContent.trim() === l)
          .sort((a, b) => a.querySelectorAll("*").length - b.querySelectorAll("*").length)[0];
        let s,
          q = lab;
        while (q && !(s = q.querySelector("select"))) q = q.parentElement;
        const o = [...s.options].find((x) => x.text.startsWith(t));
        if (!o) return false;
        Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value").set.call(s, o.value);
        s.dispatchEvent(new Event("change", { bubbles: true }));
        return true;
      },
      label,
      text,
    );
  const btn = (re) =>
      p.js((r) => {
        const b = [...document.querySelectorAll("[role=dialog] button")].filter((x) => new RegExp(r).test(x.textContent.trim())).pop();
        b && b.click();
        return !!b;
      }, re),
    flush = () => p.toasts(),
    toast = async (t = 12000) => {
      await p.until(() => window.__toasts.length, t);
      return p.toasts();
    };
  const row = (name, b) =>
      p.js(
        (n, b) => {
          const e = [...document.querySelectorAll("main *")]
            .filter((x) => x.innerText && x.innerText.trim().startsWith(n) && x.innerText.includes("更多"))
            .sort((x, y) => x.querySelectorAll("*").length - y.querySelectorAll("*").length)[0];
          const q = e && [...e.querySelectorAll("button")].find((x) => x.textContent.trim() === b);
          if (!q) return null;
          q.scrollIntoView({ block: "center" });
          const r = q.getBoundingClientRect();
          return [r.x + r.width / 2, r.y + r.height / 2];
        },
        name,
        b,
      ),
    press = async (name, b) => {
      const q = (await p.until((x) => 1, 1)) && (await row(name, b));
      if (!q) throw new Error(`no ${b} for ${name}`);
      await p.mouse(...q);
      await p.sleep(500);
    };
  const close = async () => {
    for (let i = 0; i < 5 && (await p.js(() => !!document.querySelector("[role=dialog]"))); i++) {
      (await btn("^(取消|关闭)$")) || (await p.key("Escape"));
      await p.sleep(350);
      if (await p.js(() => !!document.querySelector("[role=dialog]"))) {
        await p.key("Escape");
        await p.sleep(350);
      }
    }
  };
  await p.login("admin", pw);
  step("page: sign in", (await p.js(() => location.pathname)) === "/dashboard");
  await p.go("/node");
  await p.until(() => document.querySelector("main").innerText.includes("server-"), 10000);
  await p.sleep(1200);
  // servers
  await p.click("新建服务器");
  await p.sleep(400);
  await btn("^创建$");
  await p.sleep(300);
  step("page: an empty server form is held back", /请输入服务器名称/.test(await p.dialog()));
  await p.field("服务器名称", "page-1", D);
  await p.field("域名/主机名", "jp1.example.test", D);
  await p.field("IPv4 地址", "198.51.100.7", D);
  await btn("^创建$");
  const t0 = await toast();
  await p.sleep(900);
  let dom = null;
  if (/成功/.test(t0[0])) {
    await press("page-1", "编辑");
    dom = await val("域名/主机名");
  }
  step("page: KNOWN a domain typed next to an address is kept or refused", dom === "jp1.example.test" || !/成功/.test(t0[0]), { toast: t0, dom });
  if (!/成功/.test(t0[0])) {
    await p.field("域名/主机名", "", D);
    await btn("^创建$");
    const again = await toast();
    await p.sleep(900);
    step("page: without the domain the server is created", /成功/.test(again[0]), again);
    await press("page-1", "编辑");
    await p.sleep(400);
  }
  await p.click("高级配置", D);
  await p.sleep(400);
  await p.field("额外IP地址", "10.8.0.7", D);
  await btn("^保存$");
  const t1 = await toast();
  await p.sleep(900);
  await press("page-1", "编辑");
  await p.click("高级配置", D);
  await p.sleep(400);
  const extra = await val("额外IP地址");
  await p.field("备注", "note", D);
  await btn("^保存$");
  await toast();
  await p.sleep(600);
  await p.reload();
  await p.until(() => document.querySelector("main")?.innerText.includes("page-1"), 10000);
  await p.sleep(800);
  await press("page-1", "编辑");
  await p.click("高级配置", D);
  await p.sleep(400);
  const after = await val("额外IP地址");
  step("page: KNOWN an extra IP survives the next edit of the server", after === "10.8.0.7", { t1, extra, after });
  await close();
  await p.click("page-1", "main");
  await p.sleep(400);
  await p.click("删除", D);
  await p.sleep(500);
  step(
    "page: deleting offers to uninstall the agent, ticked",
    await p.js(() => {
      const c = document.querySelector("[role=dialog] [role=checkbox],[role=dialog] input[type=checkbox]");
      return c && String(c.getAttribute("aria-checked") ?? c.checked) === "true";
    }),
  );
  await btn("删除");
  const t2 = await toast();
  await p.sleep(400);
  step("page: server deleted", /已删除/.test(t2[0]) && !(await p.text("main")).includes("page-1"), t2);
  // monitoring: the only monitor left by run.py points to a closed port
  const mon = await p.js(() => [...document.querySelectorAll("main *")].some((x) => x.innerText?.startsWith("server-a")));
  if (mon) {
    await press("server-a", "监控");
    await p.until(() => document.querySelector("main path.recharts-curve"), 8000);
    step("page: charts of a server", await p.js(() => !!document.querySelector("main path.recharts-curve")));
    await p.sleep(2500);
    const m = await p.js(() => {
      const e = [...document.querySelectorAll("main span.text-success,main .text-success")].filter((x) => /^\d+ms$/.test(x.textContent.trim()));
      return e.map((x) => x.textContent);
    });
    step("page: KNOWN a service that is down is not shown with a green time", (await p.text("main")).includes(":81") && !m.length, m);
    await p.click("返回服务器");
    await p.sleep(500);
  }
  await p.click("内核", "main");
  await p.until(() => /个入站/.test(document.querySelector("main").innerText), 8000);
  step("page: kernels with short versions", /Xray\s+26\.\d+\.\d+/.test(await p.text("main")) && !/NOTIFY/.test(await p.text("main")));
  // nodes
  await p.go("/inbound");
  await p.until(() => /个入站/.test(document.querySelector("main")?.innerText), 10000);
  await p.sleep(800);
  const search = async (v) => {
    await p.js((v) => {
      const i = document.querySelector("main input");
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(i, v);
      i.dispatchEvent(new Event("input", { bubbles: true }));
    }, v);
    await p.sleep(500);
  };
  const qr = () =>
      p.js(async () => {
        const i = [...document.querySelectorAll("[role=dialog] img")].find((x) => x.alt === "二维码");
        if (!i || !("BarcodeDetector" in window)) return null;
        const r = await new BarcodeDetector({ formats: ["qr_code"] }).detect(i);
        return r.map((x) => x.rawValue)[0] ?? "?";
      }),
    bad = [];
  for (const n of ["xray-vless-tcp-reality-vision", "xray-vmess-ws-tls", "singbox-hysteria2-quic-tls"].filter((n) => L[n])) {
    await search(n);
    await press(n, "分享");
    await p.sleep(400);
    await p.click("二维码", D);
    await p.sleep(500);
    const q = await qr();
    await p.click("复制链接", D);
    await p.sleep(200);
    const c = (await p.copied()).pop();
    if ((q !== null && q !== L[n].uri) || c !== L[n].uri) bad.push([n, q, c]);
    await close();
  }
  if (L["xray-wireguard-udp-none"]) {
    await search("xray-wireguard-udp-none");
    await press("xray-wireguard-udp-none", "分享");
    await p.sleep(300);
    await p.click("二维码", D);
    await p.sleep(500);
    const q = await qr();
    if (q !== null && q !== L["xray-wireguard-udp-none"].conf) bad.push(["wireguard", q]);
    await close();
    step("page: QR codes and copied links are the node's links", !bad.length, bad);
    await search("xray-http-tcp-none");
    await press("xray-http-tcp-none", "分享");
    await p.sleep(400);
    step("page: KNOWN the share dialog of an HTTP node does not talk about Snell", !/Snell/.test(await p.dialog()));
    await close();
  }
  await search("");
  await p.click("新建入站", "main");
  await p.sleep(600);
  await pick("服务器", "server-b");
  await p.sleep(200);
  await btn("高级设置");
  await p.sleep(400);
  await p.field(
    "伪装域名",
    NET.replace(/.*\.(\d+)$/, (_, n) => `qf${n - 30}-target`),
    D,
  );
  await p.field("名称", "page-node", D);
  await flush();
  await btn("^创建并下发$");
  const t3 = await toast(20000);
  step("page: node from the recommended template", t3[0] === "已创建并下发", t3);
  await p.sleep(800);
  await search("page-node");
  await press("page-node", "更多");
  await p.sleep(300);
  await p.click("删除");
  await p.sleep(500);
  await flush();
  await btn("删除");
  const t4 = await toast();
  await p.sleep(500);
  step("page: node deleted", /删除|成功/.test(t4[0] ?? "") && !(await p.text("main")).includes("page-node"), t4);
};
