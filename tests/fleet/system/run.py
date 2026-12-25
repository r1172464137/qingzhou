#!/usr/bin/env python3
"""run.py <n> [--keep] [--no-pages] [--only=<word>]
Sets up environment n, tries settings, accounts, notifications, status page, backup, updates, installation and the live connection
again, prints PASS/FAIL lines and exits with the number of failures. Checks of problems that were known or reported when this was
written have KNOWN in their name. The page checks (pages.mjs) run at the same time on a second panel, container qf<n>-pages.
Needs: docker, node 22 and Chrome. --keep leaves the environment standing. About four minutes."""
from syslib import *

n = int(sys.argv[1])
KEEP, PAGES = "--keep" in sys.argv, "--no-pages" not in sys.argv
ONLY = next((a[7:] for a in sys.argv if a.startswith("--only=")), "")
T0 = time.time()
s = T(n)
W = {}
ok = lambda r: r["code"] == 0
NODE = shutil.which("node")
DAY = 86400000
ms = lambda: int(time.time() * 1000)


def part(title, f):
    if not ONLY or ONLY in title:
        s.group_of(title, f)


def accounts():
    r = s.login("admin_user", "admin_user")
    tok = r["data"]["token"]
    s.step("first sign-in with the default account asks for a new password", ok(r) and r["data"]["requirePasswordChange"])
    ch = lambda cur, name, new, again=None, t=None: s.raw(
        "user/updatePassword", {"currentPassword": cur, "newUsername": name, "newPassword": new, "confirmPassword": again or new}, t or tok
    )
    s.step(
        "password form: wrong current, short name, short password, other repetition are refused",
        not any(
            ok(ch(*a))
            for a in (
                ("nope", "admin", "abcdef12"),
                ("admin_user", "ad", "abcdef12"),
                ("admin_user", "admin", "abc"),
                ("admin_user", "admin", "abcdef12", "abcdef13"),
            )
        ),
    )
    r = ch("admin_user", "admin", "admin_user")
    s.step("KNOWN the default password is refused as the new one", not ok(r), r["msg"])
    cur = tok if not ok(r) else s.login("admin", "admin_user")["data"]["token"]
    pw = secrets.token_urlsafe(12)
    r = ch("admin_user", "admin", pw, None, cur)
    json.dump({"admin": pw}, open(s.dir + "/logins.json", "w"))
    s.step(
        "name and password changed: old sign-in and old session are refused",
        ok(r) and not ok(s.login("admin_user", "admin_user")) and s.raw("config/list", {}, cur)["code"] == 401 and ok(s.login("admin", pw)),
    )
    s.member("alice")
    s.step("a name that is taken is refused", "已存在" in ch(pw, "alice", pw, None, s.token())["msg"])
    m = s.login("alice", "Member-pw-1")["data"]["token"]
    s.step(
        "a member reaches none of the system functions",
        all(
            s.raw(p, {}, m)["code"] == 403
            for p in ("config/list", "config/update", "backup/export", "realtime/ticket", "notify/test", "status-theme/list", "node/upgrade", "system/upgrade")
        ),
    )
    s.step("no session, no answer", all(s.raw(p)["code"] == 401 for p in ("config/list", "backup/export", "api/v1/backup/export", "user/passkey/list")))
    s.save(captcha_enabled="true", cloudflare_site_key="site", cloudflare_secret_key="sec-1")
    s.step(
        "captcha: needed, checked, a wrong one refused",
        not ok(s.login("admin", pw)) and ok(s.login("admin", pw, "good-1")) and not ok(s.login("admin", pw, "bad")),
    )
    t = s.token() if "admin" in s._tok else s.login("admin", pw, "good-2")["data"]["token"]
    s._tok["admin"] = t
    s.save(cloudflare_secret_key="sec-WRONG")
    r = run("docker", "exec", s.box, PANELD, "enable-password-login")
    s.step(
        "KNOWN captcha with a wrong key: the rescue command lets the administrator in",
        ok(s.login("admin", pw, "good-3")) or ok(s.login("admin", pw)),
        r.stdout.strip() + " -> " + s.login("admin", pw, "good-4")["msg"],
    )
    s.save(captcha_enabled="false")
    s.step("paneld --version", "Qingzhou" in run("docker", "exec", s.box, PANELD, "--version").stdout)
    r = run("docker", "exec", "-e", "SERVER_ADDR=:7001", "-e", "DB_PATH=/tmp/x/y.db", s.box, "timeout", "3", PANELD, "--help")
    s.step("KNOWN paneld --help explains itself instead of starting a second panel", "starting Qingzhou" not in r.stdout + r.stderr, r.stderr[-160:])


def settings():
    bad = [
        ("monitor_retention_days", "0"),
        ("monitor_retention_days", "abc"),
        ("monitor_tunnel_quality_interval_sec", "0"),
        ("monitor_tunnel_quality_enabled", "maybe"),
        ("app_logo", "https://example.com/a.png"),
        ("app_logo", "data:image/png;base64,%%%"),
        ("latency_targets", "nonsense"),
        ("gist_token", "x"),
        ("github_token", "x"),
    ]
    s.step("wrong values are refused", not any(ok(s.save(**{k: v})) for k, v in bad))
    odd = [("notify_daily_hour", "30"), ("notify_latency_loss_pct", "500"), ("notify_latency_ms", "-5")]
    r = [k for k, v in odd if ok(s.save(**{k: v}))]
    s.step("KNOWN reminder settings out of range are refused", not r, "accepted: " + ", ".join(r))
    s.save(**{k: "" for k, _ in odd})
    s.save(ip="")
    r = s.call("node/install", {"id": W["a"]}, ok=False)
    s.step("no panel address: the install command says so", not ok(r) and "面板后端地址" in r["msg"], r["msg"])
    out = {}
    for ip in ("ftp://x", "http://bad address", "https://panel.example.test"):
        r = s.save(ip=ip)
        out[ip] = (ok(r), s.call("node/install", {"id": W["a"], "mode": "all"}, ok=False))
        s.save(ip="")
    c = out["https://panel.example.test"][1]
    s.step(
        "KNOWN a panel address that cannot work is refused when it is saved",
        not out["ftp://x"][0] and not out["http://bad address"][0],
        "ftp://x: 操作成功, the install command then: " + out["ftp://x"][1]["msg"],
    )
    s.step(
        "panel address: wrong ones refused, https kept in all install commands",
        not ok(out["ftp://x"][1]) and not ok(out["http://bad address"][1]) and ok(c) and all("https://panel.example.test" in v for v in c["data"].values()),
    )
    s.save(ip=f"{s.addr}:6365")
    tok = s.subs()[0]["token"]
    u = f"http://127.0.0.1:6365/s/{tok}"
    src = lambda name: s.call("subscription/source/save", {"name": name, "url": u}, ok=False)
    s.save(fetch_allow_local="")
    r1 = src("x1")
    s.save(fetch_allow_local="true")
    r2 = src("x2")
    s.step("private download addresses: refused, then allowed by the switch", not ok(r1) and "内网" in r1["msg"] and ok(r2), (r1["msg"], r2["msg"]))
    s.save(fetch_allow_local="")
    for x in s.call("subscription/source/list"):
        s.call("subscription/source/delete", {"id": x["id"]}, ok=False)
    G = lambda b: s.call("config/github-token/save", b, ok=False)
    s.step(
        "GitHub token: a wrong one refused, a good one kept and never shown",
        not ok(G({"token": "ghp_BAD"}))
        and ok(G({"token": "ghp_RELEASE"}))
        and s.call("config/github-token/status")["set"]
        and "ghp_RELEASE" not in json.dumps(s.cfg())
        and ok(G({"clear": True}))
        and not s.call("config/github-token/status")["set"],
    )

    def seen():
        r = urllib.request.urlopen(urllib.request.Request(s.base + "/api/v1/monitor/tunnels/quality", headers={"Authorization": s.token()}))
        return [x["timestamp"] for x in json.loads(r.read())["data"] or []]

    W["probing"] = s.until(lambda: seen(), 8) and (lambda a: s.until(lambda: seen() != a, 14))(seen())
    s.save(monitor_tunnel_quality_enabled="false")
    time.sleep(1.5)
    a = seen()
    time.sleep(3)
    s.step("tunnel quality switched off stops the probes", a == seen())
    s.save(monitor_tunnel_quality_enabled="true", monitor_tunnel_quality_interval_sec="60")


def install():
    """Fresh servers with the commands the panel gives: a through the panel's mirror (it cannot reach GitHub), c directly."""
    s.save(ip=f"{s.addr}:6365")
    W["c"] = s.server("🇨🇳 上海 C", s.ip("c"))
    W["a"] = s.server("🇯🇵 东京 A", s.ip("a"))
    s.prepare("c")
    s.prepare("a", github=False)
    t = time.time()
    c = s.call("node/install", {"id": W["c"]})
    o = s.sh("c", "cd /root && " + c, timeout=110)
    s.step("install command: server online", s.online(W["c"]) and s.node(W["c"])["version"].startswith(W["new"]), o[-300:])
    s.step(
        "install script leaves the service enabled and the key unreadable for others",
        "600" in s.sh("c", "stat -c %a /etc/qingzhou-agent/config.json; ls /etc/systemd/system/qingzhou-agent.service"),
    )
    s.save(github_proxy_enabled="true", github_proxy_url=f"http://{s.addr}:6365/api/v1/open_api/gh")
    c = s.call("node/install", {"id": W["a"]})
    o = s.sh("a", "cd /root && " + c, timeout=110)
    s.step(
        "install through the panel as a mirror, without GitHub on the server",
        s.online(W["a"]) and any("qingzhou-agent-arm64" in r["path"] for r in s.rec("github", t)),
        o[-300:],
    )
    f = lambda p: s.fetch("/api/v1/open_api/gh/https://github.com/" + p)[0]
    s.step("the mirror serves only the repositories of the panel", f("torvalds/linux/releases/latest") == 404 and f("XTLS/Xray-core/archive/main.zip") == 404)
    s.save(github_proxy_enabled="false")
    for b in "ac":
        s.sh(b, "mkdir -p /etc/qingzhou-agent/kernels/xray/bin; cp -r /f/.work/kernels/xray/26.7.28 /etc/qingzhou-agent/kernels/xray/bin/latest")
        s.kernel(W[b])


def world():
    W["na"], W["nc"] = s.inbound(W["a"], "东京节点"), s.inbound(W["c"], "上海节点")
    W["t"] = s.tunnel("上海-东京", [W["c"]], [W["a"]])
    r = s.call("inbound/relay/create", {"inboundId": W["na"], "tunnelId": W["t"], "inPort": 0, "name": "经上海", "shareHost": ""}, ok=False, timeout=200)
    assert ok(r), r
    W["rule"] = s.rule("网站转发", W["t"], f"{s.ip('target')}:80")
    g = s.group("全部")
    alice = next(x["id"] for x in s.call("member/list")["items"] if x["username"] == "alice")
    W["sub"] = s.sub("alice 的订阅", [g], alice)
    W["bobs"] = s.sub("bob 的订阅", [s.group("东京", [W["na"]])], s.member("bob"))
    W["ruleurl"] = f"http://{s.ip('c')}:{W['rule']['inPort']}/"
    want = {"东京节点": s.ip("a"), "经上海": s.ip("a"), "上海节点": s.ip("c")}
    s.until(lambda: s.use(W["sub"]["token"]) == want, 25)
    r = s.use(W["sub"]["token"])
    s.step("traffic through every node of the subscription", r == want, r)
    s.save(notify_enabled="true", notify_webhook_url=f"http://{s.ip('client')}:8080/hook", notify_events="")
    for k in "def":
        W[k] = s.server(f"server-{k}", f"10.9.0.{ord(k)}")
        s.bare(k, W[k])
    assert s.online(W["d"], W["e"], W["f"]), "bare servers do not connect"
    s.edit(W["e"], notifyEvents={"node_offline": False})
    W["off_at"] = time.time()
    [s.bare_off(k) for k in "def"]
    threading.Timer(20, s.bare_on, ["f"]).start()


def testmessage():
    c = s.ip("client")
    test = lambda **k: s.call("notify/test", k, ok=False)
    t = time.time()
    r = test(webhookUrl=f"http://{c}:8080/hook-x")
    s.step(
        "test message by webhook", ok(r) and s.until(lambda: any("测试通知" in h["text"] and h["event"] == "test" for h in s.hooks("/hook-x", t)), 5), r["msg"]
    )
    r = test(telegramToken="123456:GOOD", telegramChatId="777", telegramApiBase=f"http://{c}:8080/", webhookUrl=f"http://{c}:8080/hook-x")
    s.step("test message by Telegram, own address", ok(r) and s.until(lambda: s.rec("telegram", t), 5), r["msg"])
    r = [
        test(telegramToken="1:BAD", telegramChatId="777", webhookUrl=f"http://{c}:8080/hook-x")["msg"],
        test(telegramToken="123456:GOOD", telegramChatId="1", webhookUrl=f"http://{c}:8080/hook-x")["msg"],
        test(webhookUrl=f"http://{c}:8080/hook-500")["msg"],
        test(webhookUrl=f"http://{c}:9999/")["msg"],
    ]
    s.step("failures are named", "Unauthorized" in r[0] and "chat not found" in r[1] and "HTTP 500" in r[2] and "无法连接" in r[3], r)


def kernelerror():
    """Xray stops working on a, and on c while a member gets a subscription there; a minute later a member is switched off on a as well.
    A change that could not be sent is tried again every minute, at the moment of the minute check, and calls the kernel 待同步 again: the
    check then says nothing about the server it asks first (c) and the same thing every minute about the others."""
    g = s.group("上海", [W["nc"]])
    bob = next(x["id"] for x in s.call("member/list")["items"] if x["username"] == "bob")
    B = W["bobs"]
    t = time.time()
    said = lambda name: [
        time.strftime("%T", time.localtime(h["time"] / 1000))
        for h in s.hooks("/hook", t)
        if h["event"] == "kernel_error" and h["title"] == "内核运行出错" and name in h["message"]
    ]
    state = lambda: [(k["nodeId"], k["status"], k["lastError"][:60]) for k in s.call("kernel/list")]
    [
        s.sh(
            x,
            'cd /etc/qingzhou-agent/kernels/xray/bin; for d in */; do cp $d/xray /tmp/good; printf "#!/bin/sh\\necho broken; exit 3\\n" > $d/x; chmod +x $d/x; mv $d/x $d/xray; done; pkill -f kernels/xray/bin',
        )
        for x in "ac"
    ]
    X = s.sub("bob 的第二条订阅", [g], bob)
    s.step("alert: kernel error", s.until(lambda: said("东京 A"), 85), state())
    first = time.time()
    s.step(
        "KNOWN alert: kernel error of the server that is asked first, while a member change waits",
        s.until(lambda: said("上海 C"), 8),
        f"Xray of the server is down, no message: {state()}",
    )
    s.sub("bob 的订阅", B["groupIds"], id=B["id"], enabled=False)
    time.sleep(max(0, first + 66 - time.time()))
    s.step("KNOWN alert: the same kernel error is not reported again every minute while a member change waits", len(said("东京 A")) == 1, said("东京 A"))
    [s.sh(x, "cd /etc/qingzhou-agent/kernels/xray/bin; for d in */; do cp /tmp/good $d/x; chmod +x $d/x; mv $d/x $d/xray; done") for x in "ac"]
    [s.call("kernel/control", {"id": k["id"], "action": "restart"}, ok=False, timeout=60) for k in s.call("kernel/list")]
    s.call("subscription/delete", {"id": X["id"]}, ok=False)
    s.call("subscription/group/delete", {"id": g}, ok=False)
    s.sub("bob 的订阅", B["groupIds"], id=B["id"])
    s.step(
        "repaired kernels run again",
        s.until(lambda: all(k["status"] == "running" for k in s.call("kernel/list")), 75) and s.use(W["sub"]["token"]).get("东京节点") == s.ip("a"),
        state(),
    )


def reach():
    s.save(latency_targets=json.dumps([{"name": "测试站", "host": s.ip("target"), "port": 80, "enabled": True}]))
    p = next(i["port"] for i in s.call("inbound/list") if i["id"] == W["na"])
    time.sleep(1)
    t = time.time()
    s.sh(
        "a",
        f"nft add table inet t; nft add chain inet t i '{{ type filter hook input priority -5; }}'; nft add chain inet t o '{{ type filter hook output priority -5; }}'; nft add rule inet t i ip saddr {s.addr} tcp dport {p} reject with tcp reset; nft add rule inet t o ip daddr {s.ip('target')} tcp dport 80 reject with tcp reset",
    )
    for _ in range(3):
        s.call("inbound/probe", {"ids": []}, ok=False, timeout=90)
    s.step("alert: node unreachable", s.heard("inbound_down", "节点连不上", "东京节点", t, 5))
    s.step("alert: latency", s.heard("latency_bad", "异常", "测试站", t, 5))
    s.sh("a", "nft delete table inet t")
    s.call("inbound/probe", {"ids": []}, ok=False, timeout=90)
    s.step("both recoveries", s.heard("inbound_down", "恢复", "东京节点", t, 5) and s.heard("latency_bad", "恢复", "东京 A", t, 5))
    s.step(
        "each once",
        len([h for h in s.hooks("/hook", t) if h["event"] == "inbound_down" and "东京节点" in h["message"]]) == 2,
        [h["text"] for h in s.hooks("/hook", t)],
    )
    # the way back to a far address goes through c, whose address is one of a backbone
    V = "100.100.100.100"
    s.save(latency_targets=json.dumps([{"name": "远处", "host": V, "port": 80, "enabled": True}]))
    s.sh("b", f"ip addr add {V}/32 dev lo")
    s.sh("a", f"ip route replace {V} via {s.ip('c')}")
    s.sh("c", f"ip route replace {V} via {s.ip('b')}")
    got = []
    t = time.time()

    def hop(h):
        s.sh("c", f"ip addr replace {h}/32 dev lo; ip route replace {s.ip('a')}/32 dev eth0 src {h}")
        got.append(s.call("node/route/probe", {"id": W["a"]}, timeout=90)["points"][0].get("route"))

    hop("59.43.246.1")
    hop("202.97.12.1")
    s.step("alert: other return route", s.heard("route_change", "回程线路变化", "远处", t, 5), got)
    s.ctl(refuse=["route_change"])
    t = time.time()
    hop("219.158.3.3")
    tried = s.heard("route_change", "回程线路变化", "远处", t, 5)
    s.ctl(refuse=[])
    W["refused"] = time.time() if tried else None  # answered with 500; is it sent again?
    s.sh("c", f"ip route del {s.ip('a')}/32 dev eth0; for h in 59.43.246.1 202.97.12.1 219.158.3.3; do ip addr del $h/32 dev lo; done; ip route del {V}")
    s.sh("a", f"ip route del {V}")
    s.sh("b", f"ip addr del {V}/32 dev lo")
    s.save(latency_targets="")


def upgrades():
    v = lambda x="a": s.node(W[x])["version"].split()[0]
    up = lambda ver, x="a": s.call("node/upgrade", {"id": W[x], "version": ver}, ok=False, timeout=320)
    back = lambda x="a": (time.sleep(3), s.online(W[x]))[1]
    s.save(github_proxy_enabled="true", github_proxy_url=f"http://{s.addr}:6365/api/v1/open_api/gh")
    r = s.call("system/check-updates", {"channel": "stable"})
    s.step(
        "version check: newest release first, no draft or beta",
        r["latestVersion"] == "0.9.1" and r["hasUpdate"] and [x["version"] for x in r["releases"]] == ["0.9.1", "0.9.0"],
        r,
    )
    s.step("rollback without a backup says so", "没有可用的备份" in s.call("node/rollback", {"id": W["a"]}, ok=False)["msg"])
    prev = lambda x="a": (s.node(W[x]).get("previousVersion") or "").split(" ")[0]
    s.step("rollback: before any upgrade the panel does not claim to know the version", prev() == "", prev())
    s.join("a", W["a"])
    back()
    s.step("server runs the older program again", v() == W["old"], v())
    watch = s.watch(W["sub"]["token"], 14, W["ruleurl"])
    time.sleep(3)
    r = up("")
    on = back()
    R = watch.result()
    s.step("agent upgrade to the newest version", ok(r) and r["data"]["version"] == "0.9.1" and on and v() == W["new"], (r, v()))
    s.step("rollback: the panel knows what the upgrade replaced", prev() == W["old"], prev())
    g = max([(b or 99) - a for x in R.values() if isinstance(x, dict) for a, b in x.get("gaps", [])] or [0])
    s.step("new connections fail for less than 6 s meanwhile", "ERROR" not in R and g < 6, R)
    s.step("rollback", ok(s.call("node/rollback", {"id": W["a"]}, ok=False)) and back() and v() == W["old"], v())
    s.step("rollback: afterwards it is the version that runs", prev() == v(), (prev(), v()))
    r = up("0.8.0")
    s.step("wrong checksum: refused, server stays", not ok(r) and "校验失败" in r["msg"] and back(), r["msg"])
    r = up("9.9.9")
    s.step("version that does not exist: refused", not ok(r) and "下载升级包失败" in r["msg"] and s.node(W["a"])["status"] == 1, r["msg"])
    s.step("rollback: a refused upgrade changes nothing", prev() == W["old"], prev())
    r = s.call("node/batch-upgrade", {"ids": [W["a"], W["c"], W["d"]], "version": "0.9.1"}, ok=False, timeout=320)
    res = {x["id"]: x["success"] for x in r["data"]["results"]}
    s.step(
        "batch upgrade, one server is off",
        res == {W["a"]: True, W["c"]: True, W["d"]: False} and back() and back("c") and v() == v("c") == W["new"],
        (res, v(), v("c")),
    )
    r = up("0.8.1")
    time.sleep(5)
    s.step("KNOWN a release without checksum whose file is no program does not cost the server", s.online(W["a"], t=12), r["msg"] + " -> server stays offline")
    s.join("a", W["a"])
    back()
    up("0.9.1")
    back()
    up("0.9.1")
    back()
    s.call("node/rollback", {"id": W["a"]}, ok=False)
    back()
    s.step("KNOWN upgrading twice keeps the way back to the version before", v() == W["old"], "after the rollback: " + v())
    s.save(github_proxy_enabled="false")
    sc = 'cd /root && cp /w/releases/0.9.1/install.sh . && chmod +x install.sh && printf "2\\n" | PROXY_ENABLED=false VERSION=9.9.9 timeout 60 ./install.sh'
    o = s.sh("c", sc, timeout=90)
    time.sleep(2)
    s.step(
        "KNOWN install.sh: an update that cannot be downloaded leaves the agent running",
        s.online(W["c"], t=10),
        ("the script says 更新完成; " if "更新完成" in o else "") + o[-160:],
    )
    s.join("c", W["c"])
    s.online(W["c"])
    o = s.sh(
        "c",
        f"cd /root && cp /w/releases/0.9.1/install.sh . && chmod +x install.sh && PROXY_ENABLED=false VERSION=9.9.9 timeout 60 ./install.sh -a '{s.addr}:6365' -s '{s.secret(W['c'])}' < /dev/null; echo \"[exit $?]\"",
        timeout=90,
    )
    time.sleep(2)
    s.step("KNOWN install.sh: an installation over a working one that cannot be downloaded leaves the agent running", s.online(W["c"], t=8), o[-160:])
    s.join("c", W["c"])
    s.online(W["c"])


def offline():
    time.sleep(max(0, W["off_at"] + 96 - time.time()))
    h = lambda x: [y["title"] for y in s.hooks("/hook", W["off_at"]) if y["event"] == "node_offline" and f"server-{x}" in y["message"]]
    s.step("alert: server offline for more than 90 s", s.until(lambda: h("d") == ["服务器掉线"], 8), h("d"))
    s.step("no alert: switched off for this server, or back after 20 s", not h("e") and not h("f"), (h("e"), h("f")))
    s.bare_on("d")
    s.bare_on("e")
    s.step(
        "alert: server is back, only where it was reported",
        s.until(lambda: h("d") == ["服务器掉线", "服务器恢复在线"], 15) and s.online(W["e"]) and not h("e"),
        (h("d"), h("e")),
    )


def scripts():
    """panel_install.sh with a stand-in for docker, and the panel's own upgrade."""
    s.sh(
        "b",
        'cp /f/system/fakedocker.sh /usr/local/bin/docker; chmod +x /usr/local/bin/docker; rm -rf /opt/qingzhou-panel /run/fakedocker; mkdir -p /root/x /run/systemd/system /etc/docker; printf "{\\n}\\n" > /etc/docker/daemon.json; > /var/log/systemctl.log',
    )
    V = lambda: s.sh("b", "grep ^QINGZHOU_VERSION /opt/qingzhou-panel/.env")
    sc = lambda inp, env="", t=60: s.sh(
        "b",
        f"cd /root/x && cp /w/releases/0.9.1/panel_install.sh . && printf '{inp}' | {env} timeout {t} bash ./panel_install.sh 2>&1 | tail -25; echo \"[exit ${{PIPESTATUS[1]}}]\"",
        timeout=t + 20,
    )
    s.step("both scripts: syntax", s.sh("b", "bash -n /w/releases/0.9.1/panel_install.sh && bash -n /w/releases/0.9.1/install.sh && echo ok") == "ok")
    o = sc("1\\nn\\n\\n\\n\\n")
    s.step(
        "KNOWN panel_install.sh does not restart Docker (and with it all other containers) without asking",
        "restart docker" not in s.sh("b", "cat /var/log/systemctl.log"),
        "systemctl restart docker",
    )
    s.step("panel_install.sh: install", "部署完成" in o and V().endswith("=0.9.1") and "JWT_SECRET=" in s.sh("b", "cat /opt/qingzhou-panel/.env"), o[-300:])
    o = sc("2\\nn\\n", "VERSION=0.9.0")
    s.step(
        "panel_install.sh: update with a backup",
        "更新完成" in o and V().endswith("=0.9.0") and "qingzhou.db" in s.sh("b", "ls -R /opt/qingzhou-panel/backups"),
        o[-300:],
    )
    s.sh("b", "touch /run/fakedocker/up-fails")
    o = sc("2\\nn\\n", "VERSION=0.9.1")
    s.step("panel_install.sh: a version that does not start is taken back", "已恢复更新前版本" in o and V().endswith("=0.9.0"), o[-300:])
    o = sc("2\\nn\\n", "VERSION=9.9.9")
    s.step("panel_install.sh: unknown version changes nothing", "exit 1" in o and V().endswith("=0.9.0"), o[-200:])
    s.sh("b", "sed -i 's/^FRONTEND_PORT=.*/FRONTEND_PORT=127.0.0.1:6366/' /opt/qingzhou-panel/.env")
    o = sc("2\\nn\\n", "VERSION=0.9.1")
    s.step("KNOWN panel_install.sh: update with FRONTEND_PORT=127.0.0.1:6366 as the guide recommends", "更新完成" in o, o[-200:])
    s.sh("b", "sed -i 's/^FRONTEND_PORT=.*/FRONTEND_PORT=6366/' /opt/qingzhou-panel/.env")
    o = sc("3\\ny\\n")
    s.step("panel_install.sh: uninstall", "卸载完成" in o and ".env" not in s.sh("b", "ls -a /opt/qingzhou-panel"), o[-200:])
    o = s.sh("b", "cd /root && cp /w/releases/0.9.1/install.sh . && timeout 3 bash ./install.sh < /dev/null > /dev/null 2>&1; echo $?")
    s.step("KNOWN install.sh without a terminal ends instead of repeating its menu", o.strip() != "124", "still running after 3 s")
    s.sh(
        "panel",
        """cp /f/system/fakedocker.sh /usr/local/bin/docker; chmod +x /usr/local/bin/docker; touch /var/run/docker.sock; mkdir -p /opt/qingzhou-panel /run/fakedocker; cd /opt/qingzhou-panel; cp /w/releases/0.9.1/docker-compose-v4.yml docker-compose.yml; echo '# mine' >> docker-compose.yml; printf 'JWT_SECRET=x\\nFRONTEND_PORT=6366\\nBACKEND_PORT=6365\\nQINGZHOU_VERSION=0.3.0\\n' > .env; echo qingzhou-panel-backend > /run/fakedocker/name; echo /opt/qingzhou-panel > /run/fakedocker/dir; touch /run/fakedocker/pull-fails""",
    )
    state = lambda: s.sh("panel", 'cd /opt/qingzhou-panel; grep ^QINGZHOU_VERSION .env; grep -c "# mine" docker-compose.yml')
    s.step("panel upgrade is offered", s.call("system/version")["capability"]["capable"], s.call("system/version")["capability"])
    s.step(
        "panel upgrade: unknown version changes nothing",
        not ok(s.call("system/upgrade", {"version": "9.9.9"}, ok=False)) and state() == "QINGZHOU_VERSION=0.3.0\n1",
        state(),
    )
    s.call("system/upgrade", {}, ok=False)
    s.until(lambda: "helper exit" in s.sh("panel", "cat /var/log/helper.log"), 10)
    time.sleep(1)
    s.step("KNOWN panel upgrade: images that cannot be pulled leave the configuration as it was", state() == "QINGZHOU_VERSION=0.3.0\n1", state())
    s.sh("panel", "rm -f /run/fakedocker/pull-fails /var/log/helper.log")
    r = s.call("system/upgrade", {}, ok=False)
    s.step(
        "panel upgrade: new images and version",
        ok(r) and s.until(lambda: "helper exit 0" in s.sh("panel", "cat /var/log/helper.log"), 15) and state().startswith("QINGZHOU_VERSION=0.9.1"),
        state(),
    )


def status():
    pub = lambda: json.loads(s.fetch("/api/v1/public/status")[1])
    s.save(status_page_enabled="")
    off = s.fetch("/status/")
    told = "未开启" in off[1].decode(errors="replace")
    s.step("status page off: neither page nor data", (off[0] == 404 or told) and pub()["code"] == 404)
    s.step("KNOWN a visitor is told that the status page is switched off, as the documentation says", told, off[1][:60])
    s.save(status_page_enabled="true", status_page_title="公司线路", app_name="青舟")
    r = pub()
    d = r["data"]
    t = json.dumps(r)
    s.step(
        "on: servers, title, zone",
        d["title"] == "公司线路" and len(d["nodes"]) == 5 and d["timezone"] == "Asia/Shanghai" and len(d["days"]) == 30,
        (d["title"], len(d["nodes"])),
    )
    s.step("nothing private in it", not [x for x in (s.net, "10.9.0.", "alice", "vless", s.secret(W["a"]), W["old"]) if x in t])
    a = next(x for x in d["nodes"] if "东京 A" in x["name"])
    s.step("live figures and traffic", a["online"] and a.get("cpu") is not None and a.get("speedUp") is not None and a.get("monthUp") is not None, a)
    n = W["a"]
    L = time.localtime()
    mid = int(time.mktime((L.tm_year, L.tm_mon, L.tm_mday, 0, 0, 0, 0, 0, -1)))
    for back, down in ((1, 0), (2, 3), (3, 45)):
        for i in range(6):
            x = min(10, down)
            down -= x
            s.sql(f"insert or replace into node_uptime(node_id,bucket,samples,up) values({n},{(mid - back * 86400) // 600 + i},10,{10 - x})")
    s.edit(W["a"], expiryTime=ms() + 20 * DAY)
    s.save(status_page_hidden_nodes=str(W["c"]), status_page_show_traffic="false", status_page_show_host="true", status_page_show_expiry="true")
    d = pub()["data"]
    a = next(x for x in d["nodes"] if "东京 A" in x["name"])
    s.step(
        "one server hidden, no traffic, system and expiry shown",
        len(d["nodes"]) == 4
        and not any("上海 C" in x["name"] for x in d["nodes"])
        and "speedUp" not in a
        and "monthUp" not in a
        and "Debian" in a.get("os", "")
        and a.get("expiry") == time.strftime("%F", time.localtime(time.time() + 20 * 86400)),
        a,
    )
    s.step("outages of earlier days", a["availability"]["down"][-4:-1] == [45, 3, 0], a["availability"]["down"][-4:])
    s.save(status_page_hidden_nodes="", status_page_show_traffic="true", status_page_show_host="false", status_page_show_expiry="false")


def history():
    flow = lambda: (lambda x: x["inFlow"] + x["outFlow"])(next(x for x in s.call("forward/list") if x["id"] == W["rule"]["id"]))
    s.sh("client", f"curl -s -m 5 {W['ruleurl']}")
    s.step("traffic of a forwarding rule is reported by the agent", s.until(lambda: flow() > 0, 15), flow())
    h = lambda q: json.loads(s.fetch("/api/v1/public/status/history?" + q)[1])
    d = json.loads(s.fetch("/api/v1/public/status")[1])["data"]
    k = next(x["id"] for x in d["nodes"] if "东京 A" in x["name"])
    r = h(f"node={k}")
    s.step("history of a server", r["code"] == 0 and len(r["data"]["points"]) > 3 and {"cpu", "mem", "netIn"} <= set(r["data"]["points"][0]), str(r)[:300])
    s.step(
        "history: unknown server and wrong questions refused",
        h("node=9")["code"] == 404 and h(f"node={k}&range=2h")["code"] == 400 and h("node=x")["code"] == 400,
    )


def themes():
    TH = f"{F}/{n}/themes"
    C = lambda p, b=None: s.call("status-theme/" + p, b or {}, ok=False)
    L = lambda: {t["short"]: (t["version"], t["selected"]) for t in C("list")["data"]["themes"]}
    title = lambda: s.fetch("/status/")[1].decode().split("<title>")[1].split("</title>")[0]
    s.save(status_page_enabled="true")
    r = {f: s.upload_theme(f"{TH}/{f}") for f in sorted(os.listdir(TH)) if f.startswith("x-")}
    s.step(
        f"{len(r)} broken packages refused, nothing left behind",
        not any(ok(x) for x in r.values())
        and list(L()) == ["default"]
        and not s.sh("panel", 'ls -A /data/themes 2>/dev/null | grep -v "^$"; find / -name "evil*" -not -path "/proc/*" 2>/dev/null'),
        [f for f, x in r.items() if ok(x)],
    )
    s.step(
        "good package installed and used", ok(s.upload_theme(f"{TH}/good.tar.gz")) and ok(C("select", {"short": "lumina"})) and title() == "Lumina 1.0.0", L()
    )
    C("config/save", {"short": "lumina", "values": {"opacity": 40}})
    s.step(
        "its settings reach the visitor", json.loads(s.fetch("/api/v1/public/status/theme-config")[1])["data"] == {"theme": "lumina", "values": {"opacity": 40}}
    )
    s.step("built-in theme stays, unknown one refused", not ok(C("delete", {"short": "default"})) and not ok(C("select", {"short": "nope"})))
    rel = lambda v, **k: {
        "tag_name": v,
        "assets": [
            {"name": "theme.tar.gz", "size": 1000, "browser_download_url": f"https://github.com/example/qz-lumina/releases/download/{v}/theme.tar.gz", **k}
        ],
    }
    D = f"{F}/{n}/releases"
    [(os.makedirs(f"{D}/{v}", exist_ok=True), shutil.copy(f"{TH}/{f}.tar.gz", f"{D}/{v}/theme.tar.gz")) for v, f in (("v1.0.0", "good"), ("v2.0.0", "v2"))]
    C("delete", {"short": "lumina"})
    s.step(
        "deleting the theme in use brings the built-in one back, settings gone",
        L() == {"default": (L()["default"][0], True)} and s.sql("select count(*) from vite_config where name like 'status_theme_config%'") == "0",
    )
    s.ctl(theme_release={"example/qz-lumina": rel("v1.0.0"), "example/evil": rel("v1.0.0", browser_download_url="https://evil.example/theme.tar.gz")})
    i = lambda u: C("install", {"url": u})
    s.step("from GitHub", ok(i("https://github.com/example/qz-lumina")) and L()["lumina"][0] == "1.0.0", L())
    s.step(
        "from GitHub: other host, no release, file elsewhere refused",
        not any(ok(i(u)) for u in ("https://gitlab.com/a/b", "https://github.com/example/none", "example/evil")),
    )
    s.ctl(theme_release={"example/qz-lumina": rel("v2.0.0")})
    r = C("update", {"short": "lumina"})
    s.step(
        "update of a theme",
        ok(r) and r["data"]["updated"] and L()["lumina"][0] == "2.0.0" and not C("update", {"short": "lumina"})["data"]["updated"],
        r["msg"],
    )
    C("delete", {"short": "lumina"})


def gist():
    G = lambda p, b=None: s.call("backup/gist/" + p, b or {}, ok=False)
    t = time.time()
    s.step(
        "Gist: no or a wrong token refused",
        not ok(G("upload")) and not ok(G("save", {"token": "ghp_WRONG", "intervalHours": 0})) and not ok(G("save", {"token": "", "intervalHours": 5})),
    )
    r = G("save", {"token": "ghp_GOODTOKEN1234567890", "intervalHours": 24})
    s.step(
        "Gist: token kept, only its ends shown",
        ok(r) and r["data"]["tokenHint"].startswith("ghp_") and "GOODTOKEN" not in json.dumps(r) and "gist_token" not in s.cfg(),
    )
    r = G("upload")
    s.step("Gist: first upload makes a secret gist", ok(r) and r["data"]["result"]["uploaded"], r["msg"])
    s.save(app_name="Gist-1")
    G("save", {"password": "geheim", "intervalHours": 24})
    r = G("upload")
    v = G("versions")["data"]
    s.step(
        "Gist: second version, encrypted",
        ok(r) and len(v) == 2 and not ok(G("restore", {"version": v[0]["version"]})) and not ok(G("restore", {"version": v[0]["version"], "password": "nein"})),
        (r["msg"], len(v)),
    )
    s.save(app_name="Gist-2")
    r = G("restore", {"version": v[0]["version"], "password": "geheim"})
    s._tok = {}
    s.step("Gist: restore with the password", ok(r) and s.cfg()["app_name"] == "Gist-1", r["msg"])
    s.ctl(gist_deleted=["g0001"])
    s.save(app_name="青舟")
    r = G("upload")
    s.step("Gist: deleted on GitHub, the next upload makes a new one", ok(r) and r["data"]["status"]["gistUrl"].endswith("g0002"), r["msg"])
    G("save", {"token": "ghp_FAILTOKEN1234567890", "intervalHours": 24})
    s.save(app_name="青舟 ")
    r = G("upload")
    s.step("Gist: a failure is shown", not ok(r) and G("status")["data"]["lastError"] != "", r["msg"])
    G("save", {"clearToken": True, "clearPassword": True, "intervalHours": 0})


def reminders():
    """What the panel says when it looks at dates and quotas (at its start and every ten minutes)."""
    r = W["refused"]
    s.step(
        "KNOWN a message that the receiver refused is sent again later",
        r and s.hooks("/hook", r) and any(h["event"] == "route_change" for h in s.hooks("/hook", r)),
        f"nothing in the {time.time() - r:.0f} s since the receiver works again" if r else "the message was not tried at all",
    )
    s.edit(W["a"], expiryTime=ms() + 2 * DAY + 3600000)
    s.edit(W["c"], expiryTime=ms() + 2 * DAY, notifyEvents={"node_expiry": False})
    s.edit(W["f"], expiryTime=ms() - 10 * DAY, renewalCycle="month")
    B = W["bobs"]
    g = next(x for x in s.subs() if x["id"] == B["id"])["groupIds"]
    s.use(B["token"], 2)
    s.until(lambda: (lambda x: x["uploadBytes"] + x["downloadBytes"] > 900000)(next(x for x in s.subs() if x["id"] == B["id"])), 75)
    x = next(x for x in s.subs() if x["id"] == B["id"])
    used = x["uploadBytes"] + x["downloadBytes"]
    sub = lambda **k: s.sub("bob 的订阅", g, id=B["id"], **k)
    s.step("used traffic is counted", used > 900000, used)
    s.save(notify_daily_hour=time.strftime("%H"))
    s.sql("delete from vite_config where name='notify_daily_last'")
    sub(trafficLimit=int(used / 0.93), expireTime=ms() + 2 * DAY)
    t = time.time()
    s.panel()
    H = lambda e, w, x="": s.heard(e, w, x, t, 8)
    s.step("reminder: server ends in 3 days", H("node_expiry", "即将到期", "东京 A"))
    s.step("no reminder where it is switched off for the server", not any("上海 C" in h["message"] for h in s.hooks("/hook", t)))
    s.step(
        "reminder: subscription ends, 90 % used",
        H("user_quota", "即将到期", "bob") and H("user_quota", "即将用完", "93%"),
        [h["title"] for h in s.hooks("/hook", t)],
    )
    s.step("daily summary at its hour", H("daily_report", "每日汇总", "服务器在线"))
    s.step(
        "KNOWN the last renewal date, entered as the form asks, does not make a server expired",
        not any(h["event"] == "node_expiry" and "server-f" in h["message"] for h in s.hooks("/hook", t)),
        [h["title"] + " " + h["message"] for h in s.hooks("/hook", t) if "server-f" in h["message"]],
    )
    t2 = time.time()
    s.panel()
    time.sleep(4)
    s.step(
        "KNOWN reminders are not sent again after a panel restart",
        not [h for h in s.hooks("/hook", t2) if h["event"] in ("node_expiry", "user_quota")],
        [h["title"] for h in s.hooks("/hook", t2)],
    )
    s.step("daily summary only once", not [h for h in s.hooks("/hook", t2) if h["event"] == "daily_report"])
    sub(trafficLimit=max(1, used // 2))
    s.save(notify_events="user_quota")
    t = time.time()
    s.panel()
    s.step(
        "reminder: quota used up, member cut off",
        H("user_quota", "已用完", "bob") and s.until(lambda: not [v for v in s.use(B["token"]).values() if v == s.ip("a")], 20),
        s.use(B["token"]),
    )
    s.step("only the chosen event is sent", {h["event"] for h in s.hooks("/hook", t)} == {"user_quota"}, [h["event"] for h in s.hooks("/hook", t)])
    sub(trafficLimit=0, expireTime=ms() + 500)
    s.save(notify_enabled="false", notify_events="")
    time.sleep(1)
    t = time.time()
    s.panel()
    time.sleep(3)
    s.step("switched off: nothing is sent", not s.hooks("/hook", t), s.hooks("/hook", t))
    sub()
    # the panel has just started and has no version list yet; GitHub is out of its reach, a public accelerator is not
    s.ctl(down_for={s.addr: ["github.com", "api.github.com"]})
    s.save(ip=f"{s.addr}:6365", github_proxy_enabled="true", github_proxy_url=f"http://{s.ip('client')}:8080/ghproxy")
    r = s.call("node/install", {"id": W["a"]}, ok=False)
    r2 = s.call("node/releases", {"channel": "stable"}, ok=False)
    s.step("KNOWN with GitHub acceleration on, install command and version list do not need GitHub itself", ok(r) and ok(r2), r["msg"])
    r = s.call("system/check-updates", {"channel": "stable"}, ok=False)
    s.step("version check of the panel through the accelerator", ok(r) and r["data"]["latestVersion"] == "0.9.1", r["msg"])
    s.ctl(down_for={})
    s.save(github_proxy_enabled="false")


def backup():
    assert s.online(W["a"], W["c"], t=40)
    s.call(
        "monitor/services/create",
        {"name": "Ziel offen", "type": "tcp", "target": f"{s.ip('target')}:80", "intervalSec": 600, "timeoutSec": 5, "nodeId": W["a"], "enabled": 1},
        ok=False,
    )
    s.call(
        "federation/share/create",
        {
            "name": "Partnerpanel",
            "nodeId": W["a"],
            "maxBandwidth": 0,
            "expiryTime": 0,
            "portRangeStart": 20000,
            "portRangeEnd": 20100,
            "allowedDomains": "",
            "allowedIps": "",
        },
        ok=False,
    )
    s.save(status_page_enabled="true", notify_enabled="true")
    s.sub(
        "alice 的订阅", next(x for x in s.subs() if x["id"] == W["sub"]["id"])["groupIds"], id=W["sub"]["id"], trafficLimit=10**11, resetDay=5, remark="bezahlt"
    )
    full = s.export()
    txt = json.dumps(full, ensure_ascii=False)
    s.step(
        "full backup: accounts, servers, nodes, lines, subscriptions, settings",
        len(full["users"]) == 3
        and len(full["nodes"]) == 5
        and len(full["inbounds"]["inbounds"]) == 2
        and len(full["tunnels"]) == 1
        and len(full["forwards"]) == 2
        and full["configs"].get("status_page_enabled") == "true",
    )
    s.step(
        "backup in parts",
        [set(k for k, v in s.export([t]).items() if v) - {"version", "exportedAt", "flowCursors"} for t in ("users", "configs")] == [{"users"}, {"configs"}],
    )
    s.step("webhook address, tokens and secrets are not in it", not [x for x in ("8080/hook", "ghp_", "sec-1", "gh-secret") if x in txt])
    s.step(
        "KNOWN service monitors and panel shares are in the full backup",
        "Ziel offen" in txt and "Partnerpanel" in txt,
        f'monitor: {"Ziel offen" in txt}, share: {"Partnerpanel" in txt}',
    )
    s.step(
        "wrong files are refused",
        not any(
            ok(s.raw("backup/import", b, s.token()))
            for b in ({"types": ALL}, {"hello": 1, "types": ALL}, {**full, "types": []}, {k: v for k, v in full.items() if k != "version"})
        ),
    )
    r = s.restore(full, ["inbounds", "nodes"])
    s.step(
        "restore into the same panel doubles nothing",
        ok(r) and len(s.subs()) == len(full["inbounds"]["subscriptions"]) and len(s.call("node/list")) == 5,
        r["msg"],
    )
    # an empty panel under the same address: the servers come back by themselves
    old = s.pw()
    before = {x["name"]: (x["token"], x["uploadBytes"] + x["downloadBytes"]) for x in s.subs()}
    run("docker", "rm", "-f", s.box)
    run("docker", "volume", "rm", f"{s.P}-data")
    s.panel(PANEL_DEPLOY_DIR=None, PANEL_BACKEND_CONTAINER=None)
    s.setup()
    s.save(github_login_enabled="true", github_oauth_client_id="cid", github_oauth_secret="gh-secret")
    r = s.restore(full, ["inbounds"])
    s.step("subscriptions without their accounts are refused as a whole", not ok(r) and not s.call("inbound/list"), r["msg"])
    pw = s.pw()
    r = s.restore(
        {**full, "configs": {**full["configs"], "admin_password_login_disabled": "true", "github_login_enabled": "true", "github_oauth_client_id": "cid"}}
    )
    json.dump({"admin": old, "alice": "Member-pw-1", "bob": "Member-pw-1"}, open(s.dir + "/logins.json", "w"))
    l = s.login("admin", old)
    s.step("KNOWN a restore does not take the password sign-in away while no administrator has bound GitHub", ok(r) and ok(l), l["msg"])
    run("docker", "exec", s.box, PANELD, "enable-password-login")
    s.step(
        "restore into an empty panel, sign-in of the old one",
        ok(r) and ok(s.login("admin", old)) and not ok(s.login("admin", pw)) and ok(s.login("alice", "Member-pw-1")),
        r["msg"],
    )
    after = {x["name"]: (x["token"], x["uploadBytes"] + x["downloadBytes"]) for x in s.subs() if x["token"] in [v[0] for v in before.values()]}
    s.step("links and used traffic are the old ones", all(after[k][0] == v[0] and abs(after[k][1] - v[1]) < 200000 for k, v in before.items()), (before, after))
    x = next(x for x in s.subs() if x["token"] == W["sub"]["token"])
    s.step("limit, reset day and note as well", (x["trafficLimit"], x["resetDay"], x["remark"]) == (10**11, 5, "bezahlt"))
    s.step("servers connect to the restored panel", s.online(W["a"], W["c"], t=60))
    want = {"东京节点": s.ip("a"), "经上海": s.ip("a"), "上海节点": s.ip("c")}
    s.until(lambda: s.use(W["sub"]["token"]) == want, 45)
    r = s.use(W["sub"]["token"])
    s.step("traffic with the old link", r == want, r)
    s.call("subscription/reset", {"id": next(x["id"] for x in s.subs() if x["token"] == W["bobs"]["token"])}, ok=False)
    r = s.restore(full)
    s._tok = {}
    s.step("an older backup does not bring a changed link back", not ok(r) and "换发" in r["msg"], r["msg"])


def live():
    s.panel(QINGZHOU_PLAIN_API="0")
    s.step(
        "the API answers only sealed: plain addresses are gone, public ones stay",
        s.fetch("/api/v1/node/list")[0] == 404
        and s.fetch("/api/v1/public/status")[0] == 200
        and s.fetch("/error")[0] == 404
        and s.fetch("/flow/test")[1] == b"test",
    )
    r = run(NODE, f"{HERE}/gw.mjs", str(n), f"{REPO}/web", timeout=100)
    for l in r.stdout.split("\n"):
        if l[:5] in ("PASS ", "FAIL "):
            s.step(l[5:].split("   ")[0], l.startswith("PASS"), l.partition("   ")[2])
    if r.returncode:
        s.step("gateway client: ran to its end", False, r.stderr[-300:])


def uninstall():
    o = s.sh(
        "c", 'cd /root && cp /w/releases/0.9.1/install.sh . && chmod +x install.sh && printf "3\\ny\\n" | timeout 60 ./install.sh 2>&1 | tail -6', timeout=80
    )
    time.sleep(1)
    s.step(
        "install.sh: uninstall removes program, service and kernels",
        "卸载完成" in o and not s.sh("c", "ls -d /etc/qingzhou-agent /etc/systemd/system/qingzhou-agent.service 2>/dev/null; pgrep -x xray"),
        o,
    )
    s.step(
        "KNOWN install.sh: uninstall removes the firewall rules of the agent too", "qingzhou" not in s.sh("c", "nft list tables"), s.sh("c", "nft list tables")
    )


def main():
    r = run(STACK, "up", str(n))
    run("docker", "rm", "-f", f"{s.P}-pages")
    shutil.rmtree(f"{F}/{n}/themes", ignore_errors=True)
    from themes import build

    build(f"{F}/{n}/themes", open(f"{HERE}/img/green.png", "rb").read())
    s.standin()
    W["old"], W["new"] = releases(n)
    s.ctl(releases=RELEASES, latest={"*": "0.9.1"})
    s.panel(PANEL_DEPLOY_DIR="/opt/qingzhou-panel", PANEL_BACKEND_CONTAINER="qingzhou-panel-backend")
    s.prepare("b")
    print(f"     environment {n}: {time.time() - T0:.0f} s", flush=True)
    lines, th = [], None
    if PAGES:
        p = T(n, "pages")
        p.panel(QINGZHOU_WEBAUTHN_ORIGIN=f"http://localhost:{18300 + n}")
        pr = subprocess.Popen([NODE, f"{HERE}/pages.mjs", str(n)], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)

        def read():
            for l in pr.stdout:
                l = l.rstrip()
                lines.append(l)
                if l[:5] in ("PASS ", "FAIL "):
                    s.step(l[5:].split("   ")[0], l.startswith("PASS"), l.partition("   ")[2])
                elif l and not l.startswith("DATA"):
                    print(l if l.startswith("     ") else "     pages: " + l, flush=True)

        th = threading.Thread(target=read)
        th.start()
    part("accounts", accounts)
    part("install", install)
    part("world", world)
    part("reachability", reach)
    bg = [threading.Thread(target=part, args=a) for a in (("kernel error", kernelerror), ("scripts", scripts))]
    [x.start() for x in bg]  # nothing else may change nodes or members meanwhile
    part("test message", testmessage)
    part("status page", status)
    part("themes", themes)
    bg[0].join()
    part("settings", settings)
    part("gist", gist)
    part("upgrades", upgrades)
    part("offline", offline)
    part("history", history)
    bg[1].join()
    part("reminders", reminders)
    part("backup", backup)
    part("live connection", live)
    part("uninstall", uninstall)
    if th:
        th.join()
        q = next((l.split()[-1] == "true" for l in lines if l.startswith("DATA quality_switch")), None)
        if q is not None and "probing" in W:
            s.step(
                "KNOWN the switch 实时隧道质量检测 shows on a new panel whether probes run",
                q == bool(W["probing"]),
                f'the switch shows {"on" if q else "off"}, probes run: {bool(W["probing"])}',
            )
        if not any(l.startswith("DATA pages") for l in lines):
            s.step("page checks: ran to their end", False, lines[-3:])


try:
    main()
finally:
    if not KEEP:
        run("docker", "rm", "-f", f"{s.P}-pages")
        run(STACK, "down", str(n))
        [shutil.rmtree(f"{F}/{n}/{d}", ignore_errors=True) for d in ("releases", "themes", "pages")]
    print(f"{s.failed} failures, {s.known} of them KNOWN; {time.time() - T0:.0f} s", flush=True)
sys.exit(min(s.failed, 250))
