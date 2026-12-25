// The page part of run.py: pages.mjs <n> <server name> <name of a server that is off>. Prints PASS/FAIL lines.
// It works on the second panel (container qf<n>-pages, port 18300+n), which is empty at first.
import { Browser, sleep } from "./cdp.mjs";
import fs from "node:fs";
import net from "node:net";
import path from "node:path";
import { execFileSync } from "node:child_process";
const n = +process.argv[2],
  D = path.dirname(new URL(import.meta.url).pathname),
  W = path.resolve(D, "../.work/env", String(n)),
  port = 18300 + n,
  base = `http://localhost:${port}`;
const t0 = Date.now(),
  only = process.argv[3];
let pw = process.env.PAGES_PW || "Pages-pw-1",
  user = process.env.PAGES_USER || "boss",
  failed = 0;
const check = (name, ok, info = "") => {
  if (!ok) failed++;
  console.log(
    (ok ? "PASS " : "FAIL ") +
      "page: " +
      name +
      (!ok && info !== "" ? "   " + (typeof info === "string" ? info : JSON.stringify(info)).replaceAll("\n", " / ").slice(0, 400) : ""),
  );
  return ok;
};
const part = async (title, f) => {
  if (only && !title.includes(only)) return;
  const t = Date.now();
  try {
    await f();
  } catch (e) {
    check(`${title}: ran to its end`, false, e.message);
  }
  console.log(`     page ${title}: ${((Date.now() - t) / 1000).toFixed(0)} s`);
};
const py = (code) =>
  execFileSync("python3", ["-c", `import sys; sys.path.insert(0, ${JSON.stringify(D)}); from syslib import *; s = T(${n}, 'pages'); ${code}`])
    .toString()
    .trim();
const docker = (...a) => execFileSync("docker", a).toString().trim();
const api = (p, path_, body = {}) =>
  p.eval(
    `fetch('/api/v1/${path_}', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: localStorage.getItem('token') || '' }, body: ${JSON.stringify(JSON.stringify(body))} }).then((r) => r.json())`,
  );
const said = (p, re, ms = 10000) =>
  p.until(
    `(() => { const l = [...document.querySelectorAll('[role=status],[role=alert]')].map((e) => e.innerText.trim()).filter((x) => !x.startsWith('可升级') && ${re}.test(x)); return l.length ? l[0] : null; })()`,
    ms,
  );
const quiet = async (p) => {
  await p.until(`![...document.querySelectorAll('[role=status]')].some((e) => e.innerText.trim() && !e.innerText.includes('可升级'))`, 9000);
};
const at = (p, where, ms = 15000) => p.until(`location.pathname === ${JSON.stringify(where)}`, ms);
const dialog = (p) => p.eval(`(document.querySelector('[role=dialog]')?.innerText || '').replaceAll('\\n', ' | ')`);
const tab = async (p, name) => {
  if ((await p.eval("location.pathname")) !== "/config") await p.goto(base + "/config");
  await p.has("系统与升级", 20000);
  await p.click(name, "button,[role=tab]");
  await sleep(350);
};
const save = async (p) => {
  await quiet(p);
  await p.click("保存", "button", -1);
  return said(p, "/保存|失败|必须|不能/");
};
const signin = async (p, name = user, word = pw, to = "/dashboard") => {
  await p.signin(base, name, word);
  if (!(await at(p, to, 20000))) throw new Error("sign-in failed: " + (await p.toasts()));
};
const gh = (p) =>
  p.intercept(["https://github.com/*", "https://challenges.cloudflare.com/*"], (r) => {
    const u = new URL(r.url);
    if (u.host === "github.com")
      return {
        status: 302,
        headers: { Location: `${u.searchParams.get("redirect_uri")}?code=${globalThis.code || "good-1"}&state=${u.searchParams.get("state")}` },
      };
    return {
      headers: { "Content-Type": "text/javascript", "Access-Control-Allow-Origin": "*" },
      body: `(() => { const cb = new URL(document.currentScript.src).searchParams.get('onload'); window.turnstile = { render(el, p) { const d = document.createElement('div'); d.innerText = 'captcha'; (typeof el === 'string' ? document.querySelector(el) : el).appendChild(d); setTimeout(() => p.callback('good-' + Date.now()), 300); return 'w1'; }, remove() {}, reset() {}, ready(f) { f(); }, getResponse() {}, isExpired() { return false; }, execute() {} }; window[cb]?.(); })()`,
    };
  });
// a network between browser and panel that can lose its connections without closing them; new ones work
const conns = new Set(),
  px = net.createServer((c) => {
    const u = net.connect(port, "127.0.0.1"),
      k = { dead: false };
    conns.add(k);
    c.on("data", (d) => k.dead || u.write(d));
    u.on("data", (d) => k.dead || c.write(d));
    c.on("close", () => k.dead || u.destroy());
    u.on("close", () => k.dead || c.destroy());
    c.on("error", () => {});
    u.on("error", () => {});
  });
await new Promise((r) => px.listen(0, "127.0.0.1", r));
const figures = `(document.querySelector('main')?.innerText.match(/[↑↓]\\s?[\\d.]+\\s?[KMG]?B?\\/s/g) || []).join(' ')`;

const b = await Browser.launch(`${D}/../.work/env/chrome-${n}-${process.pid}`, []);
let A, ctx, lost, lostAt;
try {
  await part("first sign-in", async () => {
    ctx = await b.context();
    A = await b.page(ctx);
    await gh(A);
    await A.signin(base, "admin_user", "admin_user");
    check("the default account is sent to the form for a new name and password", await at(A, "/change-password"));
    const P = await b.page(ctx);
    await P.goto(base + "/dashboard");
    await sleep(1200);
    check(
      "KNOWN the panel cannot be used before the default password is changed",
      (await P.eval("location.pathname")) !== "/dashboard" || (await api(P, "config/list")).code !== 0,
      "/dashboard opens and the settings can be read with admin_user / admin_user",
    );
    await P.close();
    await A.click("立即修改账号密码", "button");
    await sleep(200);
    check("empty form is refused", await A.has("请输入新用户名", 2000));
    await A.fill("新用户名", user);
    await A.fill("当前密码", "wrong-pw");
    await A.fill("新密码", pw);
    await A.fill("确认新密码", pw);
    await A.click("立即修改账号密码", "button");
    check("wrong current password is refused", await said(A, "/当前密码错误/"));
    await A.fill("当前密码", "admin_user");
    await A.click("立即修改账号密码", "button");
    check("after the change the sign-in page comes back", await at(A, "/"));
    await signin(A);
    check("sign-in with the new name", true);
    fs.writeFileSync(`${W}/pages/logins.json`, JSON.stringify({ admin: pw }));
    py(`u = s.raw('user/login', {'username': '${user}', 'password': '${pw}', 'captchaId': ''}); assert u['code'] == 0`);
  });
  await part("second browser", async () => {
    const B = await b.page(await b.context());
    await signin(B);
    await B.goto(base + "/node");
    await sleep(1500);
    await A.goto(base + "/profile");
    await A.clickHas("用户名与密码", "button");
    await sleep(300);
    await A.fill("新用户名", "admin");
    await A.fill("当前密码", pw);
    pw = "Pages-pw-2";
    user = "admin";
    await A.fill("新密码", pw);
    await A.fill("确认密码", pw);
    await A.click("修改密码", "button", -1);
    check("name and password changed in 账号与登录", await at(A, "/"));
    fs.writeFileSync(`${W}/pages/logins.json`, JSON.stringify({ admin: pw }));
    check("the other browser is signed out by itself", await at(B, "/", 25000));
    await B.close();
    await signin(A);
  });
  // servers for this panel: b, and one that goes off again; an early loss of the connection for the check at the end
  await part("servers", async () => {
    py(
      `b = s.server('🇯🇵 东京 B', s.ip('b'), expiryTime=int(time.time() * 1000) + 2 * 86400000); s.prepare('b'); s.join('b', b); g = s.server('🇭🇰 香港 G', '10.9.0.7'); s.bare('g', g); assert s.online(b, g), 'servers do not connect'; s.bare_off('g'); assert s.offline(g)`,
    );
    lost = await b.page(await b.context());
    await lost.goto(`http://127.0.0.1:${px.address().port}/`);
    await lost.fill("username", user);
    await lost.fill("password", pw);
    await lost.click("登录", "button");
    await at(lost, "/dashboard");
    await lost.goto(`http://127.0.0.1:${px.address().port}/node`);
    check("server list shows live figures", await lost.until(figures, 15000));
    for (const k of conns) k.dead = true;
    lostAt = Date.now();
  });
  await part("settings", async () => {
    await tab(A, "服务器与监控");
    console.log(
      "DATA quality_switch",
      await A.eval(
        `(() => { const x = [...document.querySelectorAll('[role=switch]')].find((e) => e.getAttribute('aria-label') === '实时隧道质量检测'); return (x.getAttribute('aria-checked') || x.dataset.state) === 'true' || x.dataset.state === 'checked'; })()`,
      ),
    );
    await A.fill("监控数据保留天数", "0");
    check("retention of 0 days is refused", /1 到 3650/.test((await save(A)) || ""), await A.toasts());
    await A.fill("监控数据保留天数", "9");
    check("retention is saved", /成功/.test((await save(A)) || "") && (await api(A, "config/list")).data.monitor_retention_days === "9");
    await tab(A, "基本");
    await A.fill("应用名称", "云桥网络");
    await A.files('input[type=file][accept*="svg"]', [D + "/img/red.png"]);
    await said(A, "/图标上传成功/");
    await A.eval(`document.querySelectorAll('input[type=file][accept*="svg"]')[0].setAttribute('data-t', 'logo')`);
    await A.files("input[data-t=logo]", [D + "/img/logo.svg"]);
    await said(A, "/导航栏图标上传成功/");
    check("name, logo and tab icon saved", /成功/.test((await save(A)) || ""));
    check("name in title and menu", await A.eval(`document.title === '云桥网络' && document.querySelector('aside').innerText.includes('云桥网络')`));
    const V = await b.page(await b.context());
    await V.goto(base);
    await V.has("登录");
    check(
      "visitor sees name, logo and icon on the sign-in page",
      await V.until(
        `document.title === '云桥网络' && [...document.images].some((i) => i.src.startsWith('data:image/png') && i.naturalWidth === 96) && document.querySelector('link[rel=icon]').href.startsWith('data:image/png')`,
        6000,
      ),
    );
    await A.files('input[type=file][accept*="svg"]', [D + "/img/broken.png"]);
    check("a broken picture is refused", await said(A, "/解析失败|处理失败/"));
    await A.fill("应用名称", "");
    await A.click("清除", "button", 0);
    await save(A);
    check("an empty name gives the default one back", await A.until(`document.title === '青舟'`, 4000));
    await V.close();
    await tab(A, "外观");
    const bg = () => A.eval(`[...document.documentElement.classList].join(' ')`);
    await A.click("内置壁纸", "button");
    await save(A);
    check("built-in wallpaper", (await bg()).includes("has-wallpaper-bg"));
    await A.click("暗色", "button");
    await A.click("白色纯色", "button");
    await save(A);
    await A.goto(base + "/node");
    await A.has("东京 B");
    const lum = await A.eval(
      `(() => { const c = document.createElement('canvas').getContext('2d'); const l = (x) => { c.clearRect(0, 0, 1, 1); c.fillStyle = x; c.fillRect(0, 0, 1, 1); const d = c.getImageData(0, 0, 1, 1).data; return [0.2126, 0.7152, 0.0722].reduce((s, k, i) => { const v = d[i] / 255; return s + k * (v <= .03928 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4); }, 0); }; const h = l(getComputedStyle(document.querySelector('main h1')).color), g = getComputedStyle(document.documentElement).getPropertyValue('--custom-bg-color') === '#ffffff' && document.documentElement.classList.contains('has-custom-bg') ? 1 : l(getComputedStyle(document.body).backgroundColor); return (Math.max(h, g) + .05) / (Math.min(h, g) + .05); })()`,
    );
    check("KNOWN headings stay readable with 白色纯色 in dark mode", lum >= 3, `contrast ${lum.toFixed(2)}`);
    await tab(A, "外观");
    await A.files('input[type=file][accept="image/*"]', [D + "/img/blue.png"]);
    await said(A, "/壁纸上传成功/");
    await save(A);
    check(
      "own picture for the dark mode",
      (await A.eval(`document.documentElement.style.getPropertyValue('--custom-bg-image')`)).startsWith("url(data:image/webp"),
    );
    for (let i = 0; i < 3 && (await A.eval(`[...document.querySelectorAll('button')].some((x) => ['清除', '恢复默认纯色'].includes(x.innerText.trim()))`)); i++)
      await A.clickIf(`(e) => ['清除', '恢复默认纯色'].includes(e.innerText.trim())`, "button");
    await save(A);
    check("backgrounds removed", !/has-(wallpaper|custom)-bg/.test(await bg()));
    const c1 = await A.eval(`getComputedStyle(document.documentElement).getPropertyValue('--primary')`);
    await A.clickIf(`(e) => / · v\\d/.test(e.innerText) && !e.innerText.includes('当前')`, "button");
    await sleep(500);
    await A.goto(base + "/config");
    await sleep(500);
    const c2 = await A.eval(`getComputedStyle(document.documentElement).getPropertyValue('--primary')`);
    check("another theme, kept after a reload", c1 !== c2, c2);
    await tab(A, "外观");
    await A.clickHas("恢复默认主题", "button");
    await sleep(300);
    check("default theme again", (await A.eval(`getComputedStyle(document.documentElement).getPropertyValue('--primary')`)) === c1);
  });
  await part("notifications", async () => {
    const url = `http://${docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", `qf${n}-client`)}:8080/hook-page`;
    await tab(A, "通知");
    await A.fill("https://example.com/hook", url);
    await quiet(A);
    await A.click("发送测试", "button");
    check(
      "test message with an address that is not saved yet",
      (await said(A, "/已发送/")) && fs.readFileSync(`${W}/rec.jsonl`, "utf8").includes("/hook-page") && !(await api(A, "config/list")).data.notify_webhook_url,
      await A.toasts(),
    );
    await quiet(A);
    await A.fill("https://example.com/hook", url.replace("/hook-page", "/hook-500"));
    await A.click("发送测试", "button");
    check("a receiver that fails is named", await said(A, "/HTTP 500/"));
    await A.clickHas("每日汇总", "label,[role=checkbox]");
    await save(A);
    const ev = (await api(A, "config/list")).data.notify_events;
    check("one event taken off", ev.includes("node_offline") && !ev.includes("daily_report"), ev);
  });
  await part("captcha", async () => {
    await tab(A, "安全与登录");
    await A.click("启用验证码", "[role=switch]");
    await A.fill("Turnstile 站点密钥（Site Key）", "site-1");
    await A.fill("Turnstile 私钥（Secret Key）", "sec-1");
    await save(A);
    const V = await b.page(await b.context());
    await gh(V);
    await V.goto(base);
    await V.fill("username", user);
    await V.fill("password", "wrong-pw");
    await V.click("登录", "button");
    check("the captcha is asked for", await V.has("请完成安全验证"));
    check("wrong password behind the captcha is refused", await said(V, "/账号或密码错误/"));
    await sleep(1500);
    check(
      "KNOWN after a wrong password the form is free again",
      !(await V.eval(`document.body.innerText.includes('请完成安全验证')`)),
      "the finished captcha still covers the form",
    );
    await V.goto(base);
    await V.fill("username", user);
    await V.fill("password", pw);
    await V.click("登录", "button");
    check("sign-in with the captcha", await at(V, "/dashboard"));
    await V.close();
    await tab(A, "安全与登录");
    await A.click("启用验证码", "[role=switch]");
    await save(A);
    check("captcha off again", (await api(A, "captcha/check")).data === 0);
  });
  await part("GitHub sign-in", async () => {
    await tab(A, "安全与登录");
    await A.click("启用 GitHub 登录", "[role=switch]");
    await A.fill("GitHub OAuth App Client ID", "cid-1");
    await A.fill("GitHub OAuth App Client Secret", "gh-secret");
    await save(A);
    await A.click("禁止管理员使用密码登录", "[role=switch]");
    check("no password sign-in for admins needs a bound account", /还没有绑定/.test((await save(A)) || ""), await A.toasts());
    const V = await b.page(await b.context());
    await gh(V);
    await V.goto(base);
    await V.click("GitHub 登录", "button");
    check("a GitHub account nobody bound is refused", await said(V, "/未绑定/"));
    await A.goto(base + "/profile");
    await A.clickHas("GitHub 登录", "button");
    await sleep(300);
    await A.fill("当前密码", pw);
    await A.click("去 GitHub 授权", "button");
    check("bind", await said(A, "/已绑定 GitHub 账号/"));
    await V.goto(base);
    await V.click("GitHub 登录", "button");
    check("sign-in with GitHub", await at(V, "/dashboard"));
    await tab(A, "安全与登录");
    await A.click("禁止管理员使用密码登录", "[role=switch]");
    check("password off", /成功/.test((await save(A)) || ""));
    const C = await b.page(await b.context());
    await C.goto(base);
    await C.has("GitHub 登录");
    check("sign-in page without a password form", !(await C.eval(`!!document.querySelector('input[name=password]')`)));
    check(
      "the rescue command brings the password back",
      docker("exec", `qf${n}-pages`, "/f/.work/bin/paneld", "enable-password-login").includes("重新开启") &&
        (await api(C, "user/login", { username: user, password: pw, captchaId: "" })).code === 0,
    );
    await A.goto(base + "/profile");
    await A.clickHas("GitHub 登录", "button");
    await sleep(300);
    await A.fill("当前密码", pw);
    await A.click("解绑", "button");
    check("unbind", await said(A, "/已解绑/"));
    await V.close();
    await C.close();
  });
  await part("passkeys", async () => {
    const own = await Browser.launch(`${D}/../.work/env/chrome-${n}-${process.pid}-k`),
      P = await own.page(await own.context());
    /* passkeys need a window with the focus */ await P.send("WebAuthn.enable");
    const id = (
      await P.send("WebAuthn.addVirtualAuthenticator", {
        options: {
          protocol: "ctap2",
          transport: "internal",
          hasResidentKey: true,
          hasUserVerification: true,
          isUserVerified: true,
          automaticPresenceSimulation: true,
        },
      })
    ).authenticatorId;
    await signin(P);
    const bind = async (name, word = pw) => {
      await P.goto(base + "/profile");
      await P.send("Page.bringToFront");
      await P.clickHas("通行证密钥", "button");
      await sleep(300);
      await P.fill("当前密码", word);
      await P.fill("新密钥名称（可选）", name);
      await P.click("绑定新密钥", "button");
      const r = await said(P, "/已绑定|失败|错误|已经/");
      if (process.env.PAGES_DEBUG) console.log(name, r, await P.toasts(), P.console);
      return r;
    };
    check("a wrong password does not bind a passkey", /错误/.test((await bind("x", "wrong-pw")) || ""));
    check("bind a passkey", /已绑定/.test((await bind("办公室")) || ""));
    await bind("办公室 2");
    await sleep(500);
    const inPanel = ((await api(P, "user/passkey/list")).data || []).length,
      inKey = (await P.send("WebAuthn.getCredentials", { authenticatorId: id })).credentials.length;
    check("KNOWN binding the same device twice leaves no dead entry", inPanel === inKey, `${inPanel} in the panel, ${inKey} on the device`);
    await P.goto(base + "/profile");
    await P.click("退出登录", "button", -1);
    await at(P, "/");
    await P.send("Page.bringToFront");
    await P.click("Passkey 登录", "button");
    check("sign-in with the passkey, without a name", await at(P, "/dashboard"));
    for (const k of (await api(P, "user/passkey/list")).data || []) await api(P, "user/passkey/delete", { id: k.id, password: pw });
    await P.goto(base + "/profile");
    await P.click("退出登录", "button", -1);
    await at(P, "/");
    await P.click("Passkey 登录", "button");
    check("a deleted passkey is refused", await said(P, "/失败/"));
    await own.close();
  });
  await part("upgrade dialog", async () => {
    const row = `(e) => e.innerText.trim() === '更多' && (() => { let p = e; for (let i = 0; i < 6; i++) { p = p.parentElement; if (p?.innerText.includes('东京 B')) return !p.innerText.includes('新建服务器') && p.innerText.length < 400; } return false; })()`;
    await A.goto(base + "/node");
    await A.has("东京 B");
    await sleep(600);
    await A.clickIf(row, "button");
    await sleep(400);
    await A.clickHas("升级 Agent", "[role=menuitem]");
    await A.has("默认升级到最新正式版");
    await sleep(500);
    const list = (await dialog(A)).match(/0\.9\.\d(?!-)/g) || [];
    check("KNOWN versions are listed newest first", list[0] === "0.9.1", list);
    await A.click("升级", "button", -1);
    check("upgrade from the page", await said(A, "/已发送升级命令/", 30000));
    check("the new version shows up", await A.until(`document.querySelector('main').innerText.includes('newer')`, 30000));
    await A.click("更多", "button", 0);
    await sleep(300);
    await A.clickIf(`(e) => /批量/.test(e.innerText)`, "[role=menuitem]");
    await sleep(400);
    await A.click("全选", "button");
    await quiet(A);
    await A.click("升级 Agent", "button");
    await sleep(800);
    await A.click("升级", "button", -1);
    const said_ = await said(A, "/已向|失败|离线|不在线/", 40000),
      all = (await A.toasts()).join(" ");
    check("KNOWN a batch upgrade says which server failed", /失败|离线|不在线|香港 G|1 台/.test(all.replace("可升级", "")), said_);
  });
  await part("status page", async () => {
    await tab(A, "状态页");
    await A.click("开启状态页", "[role=switch]");
    await sleep(200);
    await A.fill("标题", "公司线路");
    await A.click("显示到期日", "[role=switch]");
    await save(A);
    const V = await b.page(await b.context());
    await V.goto(base + "/");
    check("link on the sign-in page", await V.has("查看服务器状态"));
    await V.goto(base + "/status/");
    check("page with its title", (await V.has("公司线路")) && (await V.has("东京 B")));
    const t = await V.text();
    check("KNOWN a server that ends the day after tomorrow has 2 days left", t.includes("2 天后到期"), t.match(/\d+ 天后到期/)?.[0]);
    check("no address of a server on the page", !/25\.25\.|10\.9\.0/.test(t));
    const k = (await V.eval(`fetch('/api/v1/public/status').then((r) => r.json())`)).data.nodes.find((x) => x.name.includes("东京 B")).id;
    await V.goto(base + "/status/node/" + k);
    check("detail page with history", await V.has("资源使用率", 20000), (await V.text()).slice(0, 200));
    await V.goto(base + "/status/");
    const F = 'input[type=file][accept*=".tar.gz"]';
    await A.files(F, [`${W}/themes/x-nested.tar.gz`]);
    check("a broken theme is refused", await said(A, "/没有 theme.json/"));
    await quiet(A);
    await A.files(F, [`${W}/themes/good.tar.gz`]);
    check("theme uploaded", await said(A, "/已安装/"));
    await sleep(500);
    await A.click("使用", "button");
    await said(A, "/已切换到/");
    await A.click("设置", "main button");
    await A.has("Lumina 设置");
    await sleep(500);
    await A.fill("卡片透明度", "500");
    await A.click("保存", "[role=dialog] button");
    check("a value out of range is refused", await said(A, "/0–100/"));
    await A.fill("卡片透明度", "40");
    await A.click("保存", "[role=dialog] button");
    await said(A, "/主题设置已保存/");
    await V.goto(base + "/status/");
    check("visitor gets the theme with its settings", await V.until(`(document.getElementById('o')?.textContent || '').includes('"opacity":40')`, 9000));
    await A.click("删除", "main button");
    await said(A, "/已删除/");
    await V.goto(base + "/status/");
    check("after deleting it the built-in theme is back", await V.has("东京 B"));
    await tab(A, "状态页");
    await A.click("开启状态页", "[role=switch]");
    await save(A);
    check("an open page says that it was switched off", await V.has("未开启", 20000));
    await V.close();
  });
  await part("backup", async () => {
    fs.rmSync(`${W}/pages/dl`, { recursive: true, force: true });
    fs.mkdirSync(`${W}/pages/dl`, { recursive: true });
    await b.send("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: `${W}/pages/dl`, browserContextId: ctx });
    await tab(A, "备份与恢复");
    await A.click("选择并导出", "button");
    await sleep(300);
    await A.click("全选", "[role=dialog] button");
    await A.click("导出完整备份", "[role=dialog] button");
    await said(A, "/备份已生成/");
    let f;
    for (let i = 0; i < 50 && !(f = fs.readdirSync(`${W}/pages/dl`).find((x) => x.endsWith(".json"))); i++) await sleep(100);
    check("full backup downloaded", f && JSON.parse(fs.readFileSync(`${W}/pages/dl/${f}`)).nodes.length === 2);
    const now = new Date(),
      hours = [0, 60000].map((x) => {
        const d = new Date(now - x),
          z = (v) => String(v).padStart(2, "0");
        return `${d.getFullYear()}${z(d.getMonth() + 1)}${z(d.getDate())}T${z(d.getHours())}`;
      });
    check(
      "KNOWN the name of the backup file carries the local time",
      hours.some((h) => f?.includes(h)),
      `${f}, but it is ${now.toString().slice(0, 21)}`,
    );
    fs.writeFileSync(`${W}/pages/broken.json`, '{"version": "1.0", "nod');
    await quiet(A);
    await A.click("选择并导入", "button");
    await sleep(300);
    await A.click("全选", "[role=dialog] button");
    const words = await dialog(A);
    await A.files('input[type=file][accept=".json"]', [`${W}/pages/broken.json`]);
    check("a broken file is refused", await said(A, "/检查文件格式/"));
    if (!(await dialog(A))) {
      await A.click("选择并导入", "button");
      await sleep(300);
    }
    await A.files('input[type=file][accept=".json"]', [`${W}/pages/dl/${f}`]);
    const done = await said(A, "/已恢复/", 20000);
    check("restore from the file", done);
    const all = words + " " + (await A.toasts()).join(" ");
    check("KNOWN the restore says that sign-in is as in the backup from now on", /登录|密码/.test(all), all);
    await signin(A);
    check("sign-in after the restore", true);
    await tab(A, "备份与恢复");
    fs.writeFileSync(`${W}/pages/settings-only.json`, JSON.stringify({ version: "1.0", exportedAt: 1, configs: { app_name: "青舟" } }));
    await A.click("选择并导入", "button");
    await sleep(300);
    await A.clickIf(`(e) => e.innerText.trim() === '服务器'`, "[role=dialog] label,[role=dialog] [role=checkbox]");
    await sleep(150);
    await A.files('input[type=file][accept=".json"]', [`${W}/pages/settings-only.json`]);
    const none = await said(A, "/恢复|导入|没有|不包含/");
    check("KNOWN a restore that finds nothing of what was chosen says so", none && !/^(恢复完成|已恢复)/.test(none), none);
  });
  await part("live data", async () => {
    await A.goto(base + "/node");
    await A.until(figures, 15000);
    docker("stop", "-t", "3", `qf${n}-pages`);
    check("the page says that the connection is lost", await said(A, "/断开|重连/", 15000));
    docker("start", `qf${n}-pages`);
    const before = A.sockets.length;
    check(
      "it reconnects by itself after a panel restart",
      await (async () => {
        for (let i = 0; i < 400 && A.sockets.length === before; i++) await sleep(100);
        return A.sockets.length > before && A.until(figures, 15000);
      })(),
    );
    const wait = lostAt + 80000 - Date.now();
    if (wait > 0) await sleep(wait);
    const old = await lost.eval(figures),
      notice = await lost.eval(`[...document.querySelectorAll('[role=status],main')].some((e) => /断开|重连|未刷新|连接中/.test(e.innerText))`);
    check("KNOWN a connection lost without a word is noticed within 80 s", lost.sockets.length > 1 || notice || !old, `still shows ${old}`);
    await A.goto(base + "/profile");
    const O = await b.page(ctx);
    await O.goto(base + "/node");
    await sleep(800);
    const old_ = await A.eval(`localStorage.getItem('token')`);
    await A.click("退出登录", "button", -1);
    check("sign-out also signs the other tabs out", await at(O, "/", 6000));
    const after = await A.eval(
      `fetch('/api/v1/config/list', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: ${JSON.stringify(old_)} }, body: '{}' }).then((r) => r.json()).then((r) => r.code)`,
    );
    check("KNOWN signing out ends the session on the panel as well", after !== 0, "the old token still reads the settings");
  });
} finally {
  await b.close();
  px.close();
  console.log(`DATA pages ${failed} failures in ${((Date.now() - t0) / 1000).toFixed(0)} s`);
  process.exit(Math.min(failed, 250));
}
