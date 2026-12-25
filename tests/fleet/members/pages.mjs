// pages.mjs <n>: a member's and the administrator's pages; prints "ok|bad <tab> name <tab> info"
import { open, sleep } from "./page.mjs";
const n = Number(process.argv[2]);
const say = (good, name, info = "") => console.log(`${good ? "ok" : "bad"}\t${name}\t${good ? "" : String(info).replace(/\s+/g, " ").slice(0, 200)}`);
let p = await open(n, "erin");
try {
  const t = await p.text();
  say(t.includes("erin stat") && t.includes("一键导入客户端"), "a member sees the own subscriptions", t);
  say(!t.includes("alice"), "and nobody else's");
  await p.go("/users");
  say((await p.js("location.pathname")) === "/my-subscriptions", "the administration is closed", await p.js("location.pathname"));
} catch (e) {
  say(false, "member page", e.message);
} finally {
  await p.close();
}
p = await open(n, "admin");
try {
  for (const [path, want] of [
    ["/dashboard", "订阅用量"],
    ["/policies", "策略管理"],
    ["/subscription", "alice 主线"],
    ["/users", "carol"],
    ["/statistics", "erin stat"],
  ]) {
    await p.go(path);
    const t = await p.text();
    say(t.includes(want), path, t.slice(-300));
  }
  await p.go("/policies");
  await p.click("新建策略");
  await sleep(400);
  await p.type("名称", "页面策略");
  await p.click("新建策略", { sel: "[role=dialog] button" });
  await sleep(1500);
  await p.settle();
  say((await p.text()).includes("页面策略"), "create a policy on the page");
  say(p.log.length === 0, "no errors in the pages", p.log.join(" ; "));
} catch (e) {
  say(false, "administrator pages", e.message);
} finally {
  await p.close();
}
