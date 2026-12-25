#!/usr/bin/env python3
"""run.py <n> [--keep] [--slow] [--only=servers,nodes,...]
Sets up environment n from nothing and tries the functions of the area "servers": servers, kernels, nodes, imported nodes, monitoring, with real clients.
Prints PASS/FAIL lines and exits with the number of failures. KNOWN in a name: fails because of a reported problem, and turns to PASS once that is repaired.
--slow adds the test of the daily rule list update (the agent's timer needs ten minutes, so the run then takes about 15). Nothing is downloaded from the internet, except that the panel asks GitHub for its own latest version.
"""
import sys

sys.path.insert(0, __import__("os").path.dirname(__import__("os").path.abspath(__file__)))
from lib import *
import threading, traceback

ARGS = sys.argv[1:]
N = int(ARGS[0])
KEEP = "--keep" in ARGS
SLOW = "--slow" in ARGS
ONLY = next((a[7:].split(",") for a in ARGS if a.startswith("--only=")), None)
T0 = time.time()
LOCK = threading.Lock()
FAILED = []
NEW = "/f/.work/kernels/xray/26.12.22/xray"
s = S(N)
ok = lambda r: "exit=" in r["tcp"]


def step(name, good, info=""):
    with LOCK:
        if not good:
            FAILED.append(name)
            s.failed += 1
        print(f"{'PASS' if good else 'FAIL'} [{time.time() - T0:5.0f}s] {name}" + (f"   {str(info)[-2500:]}" if not good and info != "" else ""), flush=True)
    return good


def sql1(q):
    return s.sql(q)


def newest():
    return max(x["id"] for x in s.call("node/list"))


def form(title, box=None, ip="", **k):
    ip = s.ip(box) if box else ip
    return {
        "name": title,
        "remark": "",
        "notifyEvents": {},
        "expiryTime": 0,
        "renewalCycle": "",
        "serverIp": ip,
        "serverIpV4": ip,
        "serverIpV6": "",
        "port": "10000-60000",
        "tcpListenAddr": "[::]",
        "udpListenAddr": "[::]",
        "interfaceName": "",
        "extraIPs": "",
        "forwardMode": "agent",
        "http": 0,
        "tls": 0,
        "socks": 0,
        "sshConfig": None,
        **k,
    }


def one(i, base, **k):
    """One connection with the first share link of a node."""
    e = s.share(i)
    return s.try_clients([s.xtest(e[0]["uri"], "x", **{"wait": 12, **k})], base)["x"] if e else {"tcp": "no share link"}


def many(links, base, **k):
    return {n: ok(r) for n, r in s.try_clients([s.xtest(u, str(n), **{"wait": 12, **k}) for n, u in links.items()], base).items()}


def sb(names, base, token, **k):
    """The same with sing-box and what its subscription says."""
    obs, d = s.sb_outbounds(token)
    by = {o["tag"]: o for o in obs}
    eps = {e["tag"]: e for e in d.get("endpoints") or []}
    T = []
    for n in names:
        if n in eps:
            T.append({"name": n, "engine": "singbox", "tag": n, "udp": True, "wait": 12, "outbounds": [], "endpoints": [eps[n]], **k})
        elif n in by:
            o = dict(by[n])
            if o["type"] == "naive":
                o["tls"] = {**o["tls"], "certificate_path": "/w/cert.pem"}
            T.append(
                {"name": n, "engine": "singbox", "tag": n, "udp": True, "wait": 12, "outbounds": [o] + ([by[o["detour"]]] if o.get("detour") else []), **k}
            )
    return s.try_clients(T, base) if T else {}


# ---------------------------------------------------------------- servers
def servers_basics():
    r = s.call(
        "node/create",
        form(
            "full",
            ip="198.51.100.9",
            remark="first\nsecond",
            notifyEvents={"node_offline": False},
            expiryTime=int(time.time() * 1000) + 2 * 86400000,
            renewalCycle="month",
            serverIpV6="2001:db8::9",
            extraIPs="10.9.0.1, 10.9.0.2",
            port="10000-20000,443",
        ),
        ok=False,
    )
    full = newest()
    x = s.node(full)
    step(
        "server: created with every field",
        r["code"] == 0
        and (x["remark"], x["renewalCycle"], x["serverIpV6"], x["extraIPs"], x["port"], x["notifyEvents"])
        == ("first\nsecond", "month", "2001:db8::9", "10.9.0.1, 10.9.0.2", "10000-20000,443", {"node_offline": False}),
        x,
    )
    step(
        "server: empty name, empty address, address with http:// are refused",
        all(
            s.say("node/create", form("x", ip="1.2.3.4", **k))[0] != 0
            for k in ({"name": " "}, {"serverIp": "", "serverIpV4": ""}, {"serverIp": "http://1.2.3.4"})
        ),
    )
    r = s.server_edit(
        full,
        name="new name",
        remark="r2",
        port="2000-3000",
        interfaceName="eth0",
        tcpListenAddr="0.0.0.0",
        extraIPs="10.9.0.3",
        renewalCycle="year",
        notifyEvents={"kernel_error": True},
    )
    x = s.node(full)
    step(
        "server: every field can be edited",
        r[0] == 0
        and (x["name"], x["remark"], x["port"], x["interfaceName"], x["tcpListenAddr"], x["extraIPs"], x["renewalCycle"], x["notifyEvents"])
        == ("new name", "r2", "2000-3000", "eth0", "0.0.0.0", "10.9.0.3", "year", {"kernel_error": True}),
        x,
    )
    step(
        "server: KNOWN an edit with an empty name or address is refused",
        s.server_edit(full, name="")[0] != 0 and s.server_edit(full, serverIp="", serverIpV4="")[0] != 0,
    )
    s.server_edit(full, name="full", serverIp="198.51.100.9", serverIpV4="198.51.100.9")
    ids = [x["id"] for x in s.call("node/list")]
    s.call("node/update-order", {"nodes": [{"id": i, "inx": k} for k, i in enumerate(reversed(ids))]})
    step("server: order", [x["id"] for x in s.call("node/list")] == ids[::-1])
    step("server: check status", {x["id"]: x["status"] for x in s.call("node/check-status")} == {x["id"]: x["status"] for x in s.call("node/list")})
    r = s.say("node/install", {"id": full, "mode": "all"})
    step("install command: without the panel address there is a hint", r[0] != 0 and "面板后端地址" in r[1], r)
    return full


def reminders(full):
    """Renewal reminders through a webhook; the check runs when the panel starts, so this restarts it."""
    T = s.ip("target")
    subprocess.run(["docker", "exec", "-d", f"qf{N}-target", "python3", "/f/servers/hook.py", "8090", "/tmp/hook.log"])
    day = 86400000
    now = int(time.time() * 1000)
    for k, v in {"notify_enabled": "true", "notify_webhook_url": f"http://{T}:8090/", "notify_events": "node_expiry,route_change,inbound_down"}.items():
        s.call("config/update-single", {"name": k, "value": v})
    s.server_edit(full, name="due-soon", expiryTime=now + 2 * day, renewalCycle="month", notifyEvents={})
    s.call("node/create", form("paid-monthly", ip="198.51.100.10", expiryTime=int(time.mktime((2026, 3, 1, 8, 0, 0, 0, 0, 0)) * 1000), renewalCycle="month"))
    base = newest()
    s.call("node/create", form("dismissed", ip="198.51.100.11", expiryTime=now + 2 * day, renewalCycle="month"))
    dis = newest()
    s.call("node/dismiss-expiry-reminder", {"id": dis})
    subprocess.run([f"{ROOT}/stack.sh", "panel", str(N)], stdout=subprocess.DEVNULL)
    s._tok = {}
    hook = lambda: s.sh("target", "cat /tmp/hook.log 2>/dev/null")
    s.until(lambda: "due-soon" in hook(), 10)
    time.sleep(0.5)
    h = hook()
    step("renewal: reminder two days before", "due-soon" in h and "即将到期" in h, h)
    step("renewal: a dismissed reminder stays quiet", "dismissed" not in h)
    step("renewal: KNOWN a base date in the past (as the form asks) is not reported as expired", "paid-monthly" not in h, h)
    step(
        "servers are back online after a restart of the panel",
        s.until(
            lambda: all(
                x["status"] == 1 and s.say("node/tune", {"id": x["id"], "action": "status"})[0] == 0
                for x in s.call("node/list")
                if x["name"].startswith("server-")
            ),
            40,
        ),
    )
    s.call("node/batch-delete", {"ids": [full, base, dis], "uninstall": False})
    step("server: batch delete", not [x for x in s.call("node/list") if x["id"] in (full, base, dis)])
    r = s.say("node/batch-delete", {"ids": [9999], "uninstall": False})
    step("server: batch delete names what it could not do", r[2]["failed"] == 1)


def server_c():
    """Installation with the generated command, kernels, deletion with the agent."""
    s.systemd("c")
    s.call("config/update-single", {"name": "ip", "value": f"http://{s.ip('panel')}:6365"})
    s.call("node/create", form("server-c", "c"))
    c = newest()
    r = s.say("node/install", {"id": c, "mode": "all", "channel": "stable"})
    sec = sql1(f"select secret from node where id={c}")
    if r[0] != 0:
        print("SKIP the install command: the panel could not ask GitHub for its latest version:", r[1], flush=True)
        subprocess.run([f"{ROOT}/stack.sh", "join", str(N), "c", sec, "noseed"], check=True)
    else:
        q = r[2]
        step(
            "install command: script, Docker and Compose carry address, key and mirror",
            all(sec in v and f"http://{s.ip('panel')}:6365" in v for v in q.values())
            and ":8088/https://github.com/" in q["script"]
            and "--privileged" in q["dockerPrivileged"]
            and "--privileged" not in q["docker"]
            and "privileged: true" in q["dockerComposePrivileged"],
        )
        out = s.sh("c", "cd /root && " + q["script"], timeout=60)
        step("install command: run on the server, the server comes online", s.until(lambda: s.node(c)["status"] == 1, 30), out[-300:])
        s.sh("target", "touch /tmp/no-agent")
        out = s.sh("c", "cd /root && " + q["script"], timeout=60)
        size = int(s.sh("c", "stat -c %s /etc/qingzhou-agent/qingzhou-agent") or 0)
        s.sh("target", "rm /tmp/no-agent")
        if not step("install command: KNOWN a failed download does not replace the working agent", size > 1e6, f"agent is now {size} bytes; {out[-200:]}"):
            s.sh("c", "cd /root && " + q["script"], timeout=60)
        s.until(lambda: s.node(c)["status"] == 1, 30)
    # kernels
    inst = lambda t, v, **k: s.call("kernel/install", {"nodeId": c, "kernelType": t, "version": v}, ok=False, timeout=120)
    r = inst("xray", "latest")
    k = s.kern(c)
    step(
        "kernel: Xray installed from the mirror, checked and running",
        r["code"] == 0 and k["status"] == "running" and "26.12.22" in k["installedVersion"],
        (r["msg"], k),
    )
    K = k["id"]
    i = s.mk(c, "c-node", port=32100)
    L = s.link(i)
    works = lambda: ok(s.try_clients([s.xtest(L, "x", wait=6)], 24000)["x"])
    v = lambda: s.kern(c)["installedVersion"][:14]
    r = inst("xray", "26.7.28")
    step("kernel: to an older version", r["code"] == 0 and "26.7.28" in v() and works(), r["msg"])
    r = inst("xray", "26.12.22")
    step("kernel: to a newer version", r["code"] == 0 and "26.12.22" in v() and works(), r["msg"])
    s.sh("c", "cd /etc/qingzhou-agent/kernels/xray/bin && rm -rf latest && cp -r 26.7.28 latest")
    r = inst("xray", "latest")
    step('kernel: KNOWN "latest" updates a kernel that was installed as latest earlier', "26.12.22" in v(), (r["msg"], v()))
    inst("xray", "26.7.28")
    r = inst("xray", "9.9.9")
    step("kernel: a version that does not exist is reported, the node goes on", r["code"] != 0 and works(), r["msg"])
    r1 = s.call("inbound/toggle", {"id": i, "enabled": False}, ok=False)
    time.sleep(0.5)
    step("kernel: KNOWN after a failed version change later changes still arrive (node switched off)", not works(), r1.get("msg"))
    inst("xray", "26.7.28")
    s.call("inbound/toggle", {"id": i, "enabled": True})
    step("kernel: version with a path in it is refused", inst("xray", "../../x")["code"] != 0)
    pid = lambda: s.sh("c", "pgrep -x xray")
    ctl = lambda a, **k: s.say("kernel/control", {"id": K, "action": a, **k}, timeout=60)
    r = ctl("stop")
    step("kernel: stop", r[0] == 0 and not pid() and s.kern(c)["status"] == "stopped" and not works(), r)
    r = ctl("start")
    step("kernel: start", r[0] == 0 and works(), r)
    p = pid()
    r = ctl("restart")
    step("kernel: restart", r[0] == 0 and pid() not in ("", p) and works(), r)
    l = s.call("kernel/logs", {"id": K})
    step("kernel: logs", l["running"] and any("started" in x for x in l["logs"]))
    p = pid()
    s.sh("c", "pkill -9 -x xray")
    step("kernel: killed, comes back by itself", s.until(lambda: pid() not in ("", p), 15) and s.until(works, 5))
    p = pid()
    s.sh("c", "pkill -9 -x qingzhou-agent")
    step("agent killed: comes back with a kernel that serves", s.until(lambda: s.node(c)["status"] == 1 and works(), 30))
    off = lambda: (s.sh("c", "touch /run/agent-off; pkill -x qingzhou-agent"), s.until(lambda: s.node(c)["status"] == 0, 20))
    on = lambda: (s.sh("c", "rm -f /run/agent-off"), s.until(lambda: s.node(c)["status"] == 1, 20), time.sleep(3))
    t0 = time.time()
    w = off()
    t1 = time.time() - t0
    good = lambda: s.kern(c)["status"] == "offline" and s.inb(i)["kernelStatus"] == "offline"
    first = good()
    later = first or s.until(good, 40)
    step(
        "offline server: kernel and node show it",
        first,
        (
            f"node offline after {t1:.1f} s: {w[1]}",
            "later: " + str(later) + f" after {time.time() - t0:.0f} s",
            s.node(c)["status"],
            s.kern(c)["status"],
            s.inb(i)["kernelStatus"],
            s.sh("c", "pgrep -af qingzhou-agent; ls /run/agent-off"),
        ),
    )
    r = ctl("stop")
    r2 = s.mk(c, "c-offline", ok=False)
    s.edit(i, ok=False, port=32101)
    on()
    step("kernel: KNOWN a stop that was reported as failed (offline) is not carried out later", r[0] == 0 or s.kern(c)["enabled"], (r, s.kern(c)["status"]))
    if not s.kern(c)["enabled"]:
        ctl("start")
    step(
        "offline server: node created and edited meanwhile are there afterwards",
        s.until(lambda: all(many({1: s.link(i), 2: s.link(r2["data"]["id"])}, 24010, wait=5).values()), 15),
        r2["msg"],
    )
    s.seed("c", "snell-5.0.1", "snell-6.0.0", "singbox")
    r = inst("snell", "latest")
    j = s.mk(c, "c-snell", "snell", kernel="snell")
    step(
        "kernel: Snell version that does not fit the nodes is refused",
        r["code"] == 0 and inst("snell", "6.0.0")["code"] != 0 and inst("snell", "7.0")["code"] != 0,
    )
    s.call("inbound/delete", {"id": j})
    r = inst("snell", "6.0.0")
    step("kernel: Snell 6.0.0", r["code"] == 0 and s.mk(c, "c5", "snell", kernel="snell", settings={"snellVersion": 5}, ok=False)["code"] != 0, r["msg"])
    inst("singbox", "latest")
    j = s.mk(c, "c-sbsnell", "snell", kernel="singbox")
    r = inst("singbox", "1.13.0")
    step("kernel: sing-box below 1.14 is refused while a node needs 1.14", r["code"] != 0 and "1.14" in r["msg"], r["msg"])
    r = s.say("kernel/control", {"id": s.kern(c, "singbox")["id"], "action": "remove"})
    step(
        "kernel: uninstall takes its nodes along",
        r[0] == 0 and not s.inb(j) and not s.sh("c", "pgrep -x sing-box; ls /etc/qingzhou-agent/kernels | grep singbox"),
        r,
    )
    off()
    r = s.say("kernel/control", {"id": s.kern(c, "snell")["id"], "action": "remove"})
    r2 = s.say("kernel/control", {"id": s.kern(c, "snell")["id"], "action": "remove", "force": True})
    on()
    step(
        'kernel: uninstall on an offline server needs "force" and is caught up',
        r[0] != 0 and r2[0] == 0 and s.until(lambda: "snell" not in s.sh("c", "ls /etc/qingzhou-agent/kernels"), 15),
        (r, r2),
    )
    # ports: one that is in use, and the ones the panel picks
    hold = lambda: s.sh("c", "(python3 -m http.server 32300 >/dev/null 2>&1 &)")
    hold()
    time.sleep(0.5)
    r = s.mk(c, "held", port=32300, ok=False)
    r2 = s.mk(c, "behind", port=32301, ok=False)
    s.sh("c", 'pkill -f "[h]ttp.server 32300"')
    step("ports: a used one is reported, the other nodes go on", "32300" in r["msg"] and ok(one(i, 24030)), r["msg"])
    step("ports: the refused node is not kept, the one after it works", not s.inb_named("held") and r2["code"] == 0, (r, r2))
    s.call("inbound/batch-delete", {"ids": [r2["data"]["id"]]})
    lo, hi = map(int, s.sh("c", "cat /proc/sys/net/ipv4/ip_local_port_range").split())
    P = [s.inb(s.mk(c, f"auto{x}", port="auto"))["port"] for x in range(8)]
    step(
        "ports: KNOWN the ones picked by the panel lie outside the range the server uses for outgoing connections",
        not any(lo <= x <= hi for x in P),
        (P, (lo, hi)),
    )
    j = s.mk(c, "born-off", enabled=False)
    step("node: KNOWN created as switched off, it is off", not s.inb(j)["enabled"])
    # deletion: with uninstall while offline, then again installed and deleted online
    off()
    r = s.say("node/delete", {"id": c, "uninstall": True})
    s.sh("c", "rm -f /run/agent-off")
    step(
        "delete an offline server: the agent is removed when it comes back",
        r[2].get("uninstall") == "pending" and s.until(lambda: "No such" in s.sh("c", "ls /etc/qingzhou-agent 2>&1"), 25),
        r,
    )
    s.sh("c", "rm -f /run/agent-off")
    c = s.add_server("c", "server-c2")
    s.call("kernel/install", {"nodeId": c, "kernelType": "xray", "version": "26.7.28"}, timeout=100)
    s.mk(c, "c-last", relayWhitelist=True)
    r = s.say("node/batch-delete", {"ids": [c], "uninstall": True})
    step(
        "delete an online server with its agent: nothing stays",
        r[2]["uninstalled"] == 1
        and s.until(
            lambda: "No such" in s.sh("c", "ls /etc/qingzhou-agent 2>&1") and not s.sh("c", "pgrep -x xray; nft list tables 2>/dev/null | grep qingzhou"), 15
        ),
        r,
    )
    step("delete: its nodes are gone", not [x for x in s.call("inbound/list") if x["name"] == "c-last"])


def server_d():
    """Latency, return routes and tuning on a server of its own; /proc/sys is a private copy, so that the Mac's Linux kernel is not touched."""
    d_ip = f"{s.net}.14"
    box = f"qf{N}-d"
    subprocess.run(
        [
            "docker",
            "run",
            "-d",
            "--init",
            "--name",
            box,
            "--hostname",
            "server-d",
            "--cap-add",
            "NET_ADMIN",
            "--cap-add",
            "SYS_ADMIN",
            "--security-opt",
            "apparmor=unconfined",
            "--network",
            f"qf{N}",
            "--ip",
            d_ip,
            "-v",
            f"{ROOT}:/f:ro",
            "-v",
            f"{s.dir}:/w",
            "qingzhou-fleet",
            "bash",
            "/f/box/loop.sh",
        ],
        capture_output=True,
    )
    fake = 'mkdir -p /tmp/fake && cd /proc/sys && (find net fs kernel vm -type f 2>/dev/null | while read f; do mkdir -p /tmp/fake/$(dirname $f); cat $f > /tmp/fake/$f 2>/dev/null; done); echo "reno cubic bbr" > /tmp/fake/net/ipv4/tcp_available_congestion_control'
    s.sh("d", fake)
    s.call("node/create", form("server-d", ip=d_ip))
    d = newest()
    subprocess.run([f"{ROOT}/stack.sh", "join", str(N), "d", sql1(f"select secret from node where id={d}")], check=True)
    s.until(lambda: s.node(d)["status"] == 1, 30)
    T, B = s.ip("target"), s.ip("b")
    setp = lambda p: s.say("config/update-single", {"name": "latency_targets", "value": json.dumps(p)})
    P = lambda n, h=T, port=80, **k: {"name": n, "host": h, "port": port, "enabled": True, **k}
    step(
        "test points: wrong ones are refused",
        all(
            setp(p)[0] != 0
            for p in (
                [P("a"), P("a")],
                [P("")],
                [P("x", "a b")],
                [P("x", port=0)],
                [P(f"p{i}", pinned=True) for i in range(4)],
                [P(f"p{i}") for i in range(31)],
            )
        ),
    )
    r = setp([P("good"), P("closed", port=81), P("noname", "nothing.invalid"), {**P("own", B, 22), "enabled": False}, P("CT", "59.43.246.30")])
    s.sh("b", "ip addr add 59.43.246.30/32 dev eth0")
    s.sh("d", f"ip route replace 59.43.246.30/32 via {B}")
    step("test points: saved", r[0] == 0, r)
    p = {x["name"]: x for x in s.call("node/latency/probe", {"ids": [d]})[str(d)]["points"]}
    step(
        "latency: reachable, closed and unknown name are told apart",
        p["good"]["ok"] and p["closed"].get("error") == "测试点连接失败" and p["noname"].get("error") == "域名解析失败" and "own" not in p,
        p,
    )
    s.sh("d", "tc qdisc replace dev eth0 root netem delay 120ms")
    x = s.call("node/latency/probe", {"ids": [d]})[str(d)]["points"][0]
    step("latency: 120 ms more are measured", 115 <= x["latencyMs"] <= 220, x)
    setp([P(f"l{i}") for i in range(8)])
    s.sh("d", "tc qdisc replace dev eth0 root netem delay 10ms loss 35%")
    l = [x for _ in range(3) for x in s.call("node/latency/probe", {"ids": [d]})[str(d)]["points"]]
    avg = sum(x.get("lossPct", 0) if x["ok"] else 100 for x in l) / len(l)
    s.sh("d", "tc qdisc del dev eth0 root")
    step(
        "latency: KNOWN a line that loses 35 % of the packets shows at least 23 % loss",
        avg >= 23,
        f'shown on average {avg:.0f} %, latency {[x.get("latencyMs") for x in l]}',
    )
    setp([P("good"), {**P("own", T, 443), "enabled": False}, P("CT", "59.43.246.30")])
    s.call("node/latency/targets", {"ids": [d], "custom": True, "points": ["own"], "pinned": []})
    x = s.node(d)
    step("test points of one server", [y["name"] for y in x["latency"]["points"]] == ["own"], x.get("latency"))
    setp([P("good"), {**P("renamed", T, 443), "enabled": False}, P("CT", "59.43.246.30")])
    step("test points: a new name is carried over", s.node(d)["latencyTargets"]["points"] == ["renamed"])
    s.call("node/latency/targets", {"ids": [d], "custom": True, "points": [], "pinned": []})
    step("test points: none for this server", not s.node(d).get("latency"))
    s.call("node/latency/targets", {"ids": [d], "custom": False})
    step("latency: history", any(x["name"] == "good" and x["samples"] for x in s.call("node/latency/history", {"id": d, "hours": 24})["points"]))
    r = {x["name"]: x.get("route") for x in s.call("node/route/probe", {"id": d})["points"]}
    step("return route: CN2 GIA recognised", r["CT"] == "电信 CN2 GIA" and r["good"] == "未识别", r)
    s.sh("b", f"ip addr add 202.97.1.1/32 dev eth0; true")
    s.sh("a", f"ip addr add 202.97.1.1/32 dev eth0; ip route replace 59.43.246.30/32 via {B}; ip route replace {d_ip}/32 dev eth0 src 202.97.1.1")
    s.sh("b", "ip addr del 202.97.1.1/32 dev eth0")
    s.sh("d", f"ip route replace 59.43.246.30/32 via {s.ip('a')}")
    r = {x["name"]: x.get("route") for x in s.call("node/route/probe", {"id": d})["points"]}
    s.sh("a", f"ip route del {d_ip}/32")
    t0 = time.time()
    hit = lambda: "回程线路变化" in s.sh("target", "cat /tmp/hook.log")
    got = s.until(hit, 80)
    step(
        "return route: over 202.97 it is CN2 GT, and the change is announced",
        r["CT"] == "电信 CN2 GT" and got,
        (r, s.sh("target", "tail -c 600 /tmp/hook.log"), s.cfg().get("notify_enabled") if hasattr(s, "cfg") else ""),
    )
    print(f"     announced after {time.time() - t0:.0f} s", flush=True)
    s.call("config/update", {"latency_targets": ""})
    # tuning against an iperf3 server on b instead of the public ones, 100 Mbit/s
    hosts = " ".join(re.findall(r'"([a-z0-9.]+\.(?:leaseweb\.net|ovh\.net|clouvider\.net))"', open(REPO + "/agent/x/socket/tuning_auto.go").read()))
    s.sh("b", "pgrep iperf3 || for p in 5200 5201 5202 5203; do iperf3 -s -D -p $p >/dev/null 2>&1; done")
    s.sh("d", f"echo '{B} {hosts}' >> /etc/hosts; tc qdisc add dev eth0 root tbf rate 100mbit burst 128kb latency 50ms")
    tune = lambda a, **k: s.say("node/tune", {"id": d, "action": a, **k}, timeout=40)

    def wait(t=75):
        s.until(lambda: tune("status")[2]["job"]["state"] != "running", t)
        return tune("status")[2]

    snap = lambda: s.sh(
        "d",
        'cd /tmp/fake && for f in net/ipv4/tcp_congestion_control net/core/somaxconn net/ipv4/ip_local_port_range net/ipv4/tcp_fastopen net/ipv4/tcp_wmem; do cat $f | tr -s "\\t " " "; done',
    )
    step("tuning: deep scan first needs a measurement", tune("deep", maxTrafficGB=5)[0] != 0)
    s.sh("d", "chmod -R a-w /tmp/fake; true")
    # first with parameters that cannot be written (LXC, Docker without --privileged)
    tune("auto")
    st = wait()
    step(
        "tuning: KNOWN nothing could be set, so the task does not say it succeeded",
        st["job"]["state"] != "succeeded" or not (st["detection"].get("warnings") or []) or len(st["detection"]["warnings"]) < 20,
        (st["job"]["message"], len(st["detection"].get("warnings") or [])),
    )
    tune("restoreAuto")
    st = wait(20)
    step("tuning: KNOWN undo works when nothing had been changed", st["job"]["state"] == "succeeded", st["job"]["message"][:160])
    s.sh("d", "mount --bind /tmp/fake /proc/sys; chmod -R u+w /tmp/fake")
    before = snap()
    tune("restoreAuto")
    wait(20)
    tune("auto")
    time.sleep(1)
    step("tuning: a second start is refused while one runs", tune("auto")[0] != 0)
    st = wait()
    after = snap()
    step(
        "tuning: values applied and kept for the next boot",
        st["job"]["state"] == "succeeded"
        and after != before
        and "bbr" in after
        and "tcp_congestion_control = bbr" in s.sh("d", "cat /etc/sysctl.d/99-qingzhou-tuning.conf")
        and 60 <= st["detection"]["bandwidthMbps"] <= 110,
        (st["job"], after),
    )
    r = tune("deep", maxTrafficGB=3)
    st = wait(25)
    step("tuning: deep scan stops at a foreign traffic shaper", st["job"]["state"] == "failed" and "外部" in st["job"]["message"], st["job"]["message"])
    s.sh("d", "tc qdisc del dev eth0 root")
    s.call("kernel/install", {"nodeId": d, "kernelType": "xray", "version": "26.7.28"}, timeout=60)
    s.systemd("d")
    r = s.say("node/delete", {"id": d, "uninstall": True})
    step(
        "delete with uninstall: agent, tuning file and values are back as before",
        r[2].get("uninstall") == "done"
        and s.until(lambda: "No such" in s.sh("d", "ls /etc/qingzhou-agent 2>&1") and "99-qing" not in s.sh("d", "ls /etc/sysctl.d") and snap() == before, 20),
        (r, before, snap(), s.sh("d", "ls /etc/qingzhou-agent /etc/sysctl.d 2>&1; tail -4 /var/log/agent.log")),
    )


# ---------------------------------------------------------------- nodes: every protocol with real clients (server a)
def matrix(a, token):
    s.seed("a", "singbox", "snell-5.0.1", "shadowtls")
    s.seed("b", "snell-6.0.0", "shadowtls")
    site = f"qf{N}-target"
    for n, t in ((a, "singbox"), (a, "snell")):
        s.call("kernel/install", {"nodeId": n, "kernelType": t, "version": "latest"}, timeout=100)
    ids = make_all(s, a, "xray", XRAY_NODES, site)
    for t, nodes in (("singbox", SB_NODES), ("snell", [("snell", "tcp", x, {"snellVersion": v}) for v in (4, 5) for x in ("none", "shadowtls")])):
        k = s.kern(a, t)["id"]
        s.call("kernel/control", {"id": k, "action": "stop"})
        ids.update(make_all(s, a, t, nodes, site))
        s.call("kernel/control", {"id": k, "action": "start"}, timeout=60)  # stopped meanwhile: every change restarts these kernels
    k = [(x["kernelType"], x["status"], x["synced"], x["lastError"][-150:]) for x in s.call("kernel/list") if x["nodeId"] == a]
    step(
        f"nodes: all {len(ids)} combinations of protocol, transport and security are accepted and run",
        None not in ids.values() and all(x[1] == "running" and x[2] for x in k),
        k,
    )
    links = {n: s.share(i)[0] for n, i in ids.items()}
    json.dump(links, open(s.dir + "/links.json", "w"), ensure_ascii=False)
    T = []
    for n, e in links.items():
        try:
            T.append(s.xtest(e["uri"], n, udp=True, wait=12)) if e["uri"] and "shadowtls" not in n else None
        except AssertionError:
            pass
    r = s.try_clients(T, 21000)
    for kern in ("xray", "singbox"):
        bad = {n: (x["tcp"][:40], x.get("udp")) for n, x in r.items() if n.startswith(kern) and not (ok(x) and x.get("udp") == "ok")}
        step(f"nodes on {kern}: {len([n for n in r if n.startswith(kern)])} share links with an Xray client, TCP and UDP", not bad, bad)
    s.kern(a)
    r = sb(list(ids), 22000, token)
    notcp = {n: x["tcp"][:40] for n, x in r.items() if not ok(x)}
    vm = [n for n in notcp if n.startswith("xray-vmess") and n.endswith("tls")]
    noudp = [n for n, x in r.items() if ok(x) and x.get("udp") != "ok" and not re.search("http-|naive|shadowsocks-tcp-shadowtls", n)]
    step(f"nodes: {len(r)} nodes of the subscription with a sing-box client, TCP and UDP", not (set(notcp) - set(vm)) and not noudp, (notcp, noudp))
    step("nodes: KNOWN VMess with TLS on Xray works with a sing-box client", not vm, vm)
    step(
        "subscription for sing-box leaves out XHTTP and Encryption only",
        {n for n in ids if n not in r} == {n for n in ids if "xhttp" in n or n.endswith("enc")},
        [n for n in ids if n not in r],
    )
    ob, _ = outbound(links["xray-vless-tcp-tls"]["uri"])
    st = ob["streamSettings"]
    st.pop("_insecure", 0)
    pin = st.pop("_pin", "")
    st["tlsSettings"].update({"pinnedPeerCertSha256": pin} if pin else {"allowInsecure": True})
    r = s.try_clients([{"name": "x", "engine": "xray", "outbounds": [ob], "wait": 6}], 21900)["x"]
    step(
        "nodes: KNOWN the share link of a self-signed node works in a current Xray client as it is",
        ok(r),
        (links["xray-vless-tcp-tls"]["uri"], r.get("log", "")[-200:]),
    )
    T = []
    for n in (
        "xray-vless-tcp-reality-vision",
        "xray-vless-tcp-none-vision-enc",
        "xray-vmess-ws-tls",
        "xray-trojan-tcp-tls",
        "xray-shadowsocks-tcp-none-2022-blake3-aes-128-gcm",
        "xray-vless-xhttp-reality",
        "xray-socks-tcp-none",
    ):
        t = s.xtest(links[n]["uri"], n, wait=12)
        t["outbounds"] = [flat(o) for o in t["outbounds"]]
        T.append({**t, "bin": NEW})
    r = s.try_clients(T, 21950)
    step("nodes: usual kinds with the newest Xray client (26.12.22)", all(ok(x) for x in r.values()), {n: x["tcp"] for n, x in r.items()})
    r = s.call("kernel/install", {"nodeId": a, "kernelType": "xray", "version": "26.12.22"}, ok=False, timeout=60)
    U = {n: links[n]["uri"] for n in links if n.startswith("xray") and links[n]["uri"]}
    x = many(U, 21000)
    x.update(many({n: U[n] for n in x if not x[n]}, 21000) if not all(x.values()) else {})
    step("nodes: all of them on the newest Xray (26.12.22)", r["code"] == 0 and all(x.values()), {n for n in x if not x[n]})
    w = s.call("inbound/probe", {"ids": [ids["xray-wireguard-udp-none"], ids["singbox-hysteria2-quic-tls"], ids["xray-vless-ws-none"]]})
    step(
        "reachability: TCP node checked, Hysteria2 left out",
        w[str(ids["xray-vless-ws-none"])]["ok"]
        and (w[str(ids["singbox-hysteria2-quic-tls"])].get("skipped") or w[str(ids["singbox-hysteria2-quic-tls"])]["ok"]),
        w,
    )
    step(
        "reachability: KNOWN a working WireGuard node (UDP) is not reported as unreachable",
        w[str(ids["xray-wireguard-udp-none"])]["ok"] or w[str(ids["xray-wireguard-udp-none"])].get("skipped"),
        w[str(ids["xray-wireguard-udp-none"])],
    )
    c = links["xray-wireguard-udp-none"]["conf"]
    step("share: WireGuard file", "[Interface]" in c and f"Endpoint = {s.ip('a')}:" in c)
    step("share: Snell as a Surge line", links["snell-snell-tcp-shadowtls-5"]["surge"].count("shadow-tls-") == 3)
    two = [
        s.mk(a, n, "snell", security=x, kernel="snell", settings={"snellVersion": 5}, sec={"sni": site} if x == "shadowtls" else {})
        for n, x in (("sn5", "none"), ("sn5-stls", "shadowtls"))
    ]
    q = sb(["sn5", "sn5-stls"], 22900, token, url="http://only6.test:8088/", wait=6, udp=False)
    step("Snell 5 kernel: IPv6 destinations", ok(q["sn5"]), q["sn5"]["tcp"])
    step("Snell 5 kernel: KNOWN IPv6 destinations through Snell + ShadowTLS", ok(q["sn5-stls"]), q["sn5-stls"].get("log", "")[-160:])
    s.call("inbound/batch-delete", {"ids": two})
    return ids, links


def imports(a, b, token, ids, links):
    site = f"qf{N}-target"
    ext = lambda: {x["name"]: x for x in s.call("inbound/list") if x["external"]}
    wipe = lambda: ext() and s.call("inbound/batch-delete", {"ids": [x["id"] for x in ext().values()]})
    ren = {}
    for n, e in links.items():
        if not e["uri"]:
            continue
        if e["uri"].startswith("vmess://"):
            v = json.loads(b64(e["uri"][8:].replace("+", "-").replace("/", "_")))
            v["ps"] = "i-" + n
            ren[n] = "vmess://" + base64.b64encode(json.dumps(v).encode()).decode()
        else:
            ren[n] = e["uri"].replace("#", "#i-")
    r = s.call("inbound/import", {"links": "\n".join(ren.values()), "tags": ["t1"]}, ok=False)
    E = ext()
    T = {n: s.link(x["id"]) for n, x in E.items() if x["protocol"] in ("vless", "vmess", "trojan", "shadowsocks", "socks") and "shadowtls" not in n}
    x = many(T, 23000)
    step(
        f"import: {len(r['data']['created'])} links of all kinds; what the panel gives back works",
        len(r["data"]["created"]) == len(ren) - 3 and all(x.values()) and all(e["tags"] == ["t1"] for e in E.values()),
        (r["data"]["errors"], [n for n in x if not x[n]]),
    )
    y = sb([n for n in E if re.search("hysteria2|tuic|anytls|shadowsocks-tcp-shadowtls", n)], 23100, token)
    step("import: Hysteria2, TUIC, AnyTLS and ShadowTLS too", len(y) == 4 and all(ok(v) for v in y.values()), {n: v["tcp"] for n, v in y.items()})
    t = s.fetch(f"/s/{token}?format=surge", "x")[1].decode()
    step("import: KNOWN an imported Trojan + Reality node is left out for Surge, as the manual says", "i-xray-trojan-tcp-reality = trojan" not in t)
    bodies = {f: s.fetch(f"/s/{token}?format={f}", SB_UA if f == "singbox" else "x")[1].decode() for f in ("clash", "singbox", "surge", "base64")}
    # an exit of each kind for an Xray and a sing-box node on b
    X, Y = s.mk(b, "exit-x"), s.mk(b, "exit-y", kernel="singbox")
    lx, ly = s.link(X), s.link(Y)
    bad = {}
    for n in (
        "xray-vless-tcp-reality-vision",
        "xray-shadowsocks-tcp-none-2022-blake3-aes-128-gcm",
        "xray-trojan-tcp-reality",
        "xray-vmess-ws-none",
        "singbox-hysteria2-quic-tls",
        "singbox-tuic-quic-tls",
        "singbox-anytls-tcp-tls",
        "xray-socks-tcp-none",
    ):
        i = E["i-" + n]["id"]
        r1 = s.say("inbound/split", {"id": X, "outboundId": i, "splitRules": []})
        r2 = s.say("inbound/split", {"id": Y, "outboundId": i, "splitRules": []})
        q = s.try_clients([s.xtest(lx, "x", wait=12), s.xtest(ly, "y", wait=12)], 23200)
        quic = re.search("hysteria2|tuic|anytls", n)
        if s.ip("a") not in q["y"]["tcp"] or (r1[0] == 0 if quic else s.ip("a") not in q["x"]["tcp"]):
            bad[n] = (r1[:2], r2[:2], q["x"]["tcp"], q["y"]["tcp"])
    step("import: imported nodes as exits of an Xray and a sing-box node (QUIC kinds refused for Xray)", not bad, bad)
    i = E["i-xray-shadowsocks-tcp-none-aes-128-gcm"]["id"]
    s.call("inbound/split", {"id": X, "outboundId": i, "splitRules": []})
    step(
        "import: an exit in use cannot be deleted or switched off",
        s.say("inbound/delete", {"id": i})[0] != 0 and s.say("inbound/toggle", {"id": i, "enabled": False})[0] != 0,
    )
    z = s.mk(b, "ss-b", "shadowsocks", settings={"method": "aes-128-gcm"})
    r = s.say("inbound/external/update", {"id": i, "name": "moved", "host": s.ip("b"), "port": s.inb(z)["port"], "link": s.link(z), "relayOnly": False})
    step("import: edited node, its exit follows", s.ip("b") in one(X, 23220)["tcp"], r)
    step(
        "import: wrong edits are refused",
        all(
            s.say("inbound/external/update", {"id": i, "name": "moved", "host": s.ip("b"), "port": 1, "relayOnly": False, **k})[0] != 0
            for k in ({"name": ""}, {"host": "http://x"}, {"port": 70000}, {"link": "garbage"})
        ),
    )
    s.call("inbound/split", {"id": X, "outboundId": 0, "splitRules": []})
    s.call("inbound/split", {"id": Y, "outboundId": 0, "splitRules": []})
    wipe()
    for f, least in (("clash", 55), ("singbox", 50), ("surge", 25), ("base64", 55)):
        r = s.call("inbound/import", {"links": bodies[f]}, ok=False)
        step(
            f"import: a whole {f} subscription",
            len((r.get("data") or {}).get("created", [])) >= least,
            (r["msg"], len((r.get("data") or {}).get("created", []))),
        )
        wipe()
    lo = {
        'vm = vmess,198.51.100.1,6002,auto,"52396e06-041a-4cc2-be5c-8525eb457809",transport=ws,path=/ws,over-tls=true,tls-name=a.b',
        'tj = trojan,198.51.100.1,6003,"pw123",tls-name=a.b',
        'hy = Hysteria2,198.51.100.1,6005,"pw123",tls-name=a.b',
    }
    r = s.call("inbound/import", {"links": "\n".join(lo)}, ok=False)
    step("import: KNOWN Loon node lines (promised in the dialog)", len((r.get("data") or {}).get("created", [])) == 3, r["msg"])
    wipe()
    u = links["xray-vless-tcp-tls"]["uri"]
    pin = s.cert_sha(outbound(u)[0])
    r = s.call("inbound/import", {"links": re.sub("allowInsecure=1&|&pcs=[0-9a-f]*", "", u).replace("#", f"&pcs={pin}#")}, ok=False)
    k = s.link(r["data"]["created"][0])
    step("import: KNOWN a pinned certificate (pcs) survives", pin in k, k)
    wipe()
    # subscription address and sources
    A, B = links["xray-vless-ws-none"]["uri"], links["xray-shadowsocks-tcp-none-aes-128-gcm"]["uri"]
    nm = lambda x, n: re.sub("#.*", "#" + urllib.parse.quote(n), x)
    sub = lambda *l, **k: s.put("sub.txt", base64.b64encode("\n".join(l).encode()).decode(), **k)
    url = f"http://{s.ip('target')}:8088/sub.txt"
    own = f"http://127.0.0.1:6365/s/{token}?format=base64"
    r = s.say("inbound/import", {"links": own})
    step("source: a private address is refused with a hint", r[0] != 0 and "内网" in r[1], r[1])
    s.call("config/update-single", {"name": "fetch_allow_local", "value": "true"})
    r = s.call("inbound/import", {"links": own}, ok=False)
    step("source: with the setting it is fetched", len(ext()) > 50, r["msg"])
    wipe()
    s.call("config/update-single", {"name": "fetch_allow_local", "value": "false"})
    sub(nm(A, "HK 1"), nm(B, "JP 1"), head="Subscription-Userinfo: upload=1; download=2; total=5000; expire=1830000000")
    r = s.call("subscription/source/save", {"name": "src", "url": url, "kind": "url", "intervalHours": 6}, ok=False)
    i = r["data"]["source"]["id"]
    e = ext()
    step(
        "source: fetched at once, with the provider's figures",
        set(e) == {"HK 1", "JP 1"} and "total=5000" in s.call("subscription/source/list")[0]["userinfo"],
        r["msg"],
    )
    s.call("inbound/external/update", {"id": e["HK 1"]["id"], "name": "mine", "host": e["HK 1"]["listen"], "port": e["HK 1"]["port"], "relayOnly": False})
    sub(nm(A, "HK 01"), re.sub("@[^#]*", f"@{s.ip('b')}:4444", nm(B, "JP 1")), nm(links["xray-socks-tcp-none"]["uri"], "TW 1"))
    s.call("subscription/source/refresh", {"id": i})
    f = ext()
    step(
        "source: refresh keeps own names and ids, follows a moved node, adds new ones",
        set(f) == {"mine", "JP 1", "TW 1"} and f["JP 1"]["port"] == 4444 and f["JP 1"]["id"] == e["JP 1"]["id"],
        list(f),
    )
    sub(nm(A, "HK 01"))
    s.call("subscription/source/refresh", {"id": i})
    step("source: refresh removes what is gone", set(ext()) == {"mine"})
    s.sh("target", "rm /tmp/www/sub.txt")
    r = s.say("subscription/source/refresh", {"id": i})
    step(
        "source: an error keeps the nodes and is shown", r[0] != 0 and set(ext()) == {"mine"} and "404" in s.call("subscription/source/list")[0]["lastError"], r
    )
    r = s.call("subscription/source/save", {"name": "file", "kind": "file", "content": nm(B, "F 1")}, ok=False)
    j = r["data"]["source"]["id"]
    step("source: a file", "F 1" in ext())
    s.call("subscription/source/delete", {"id": j, "keepNodes": True})
    step("source: deleted, nodes kept", "F 1" in ext())
    s.call("subscription/source/delete", {"id": i})
    step("source: deleted with its nodes", "mine" not in ext())
    wipe()
    s.call("inbound/batch-delete", {"ids": [X, Y, z]})


# ---------------------------------------------------------------- nodes: editing (server b)
def edits(a, b, token):
    site = f"qf{N}-target"
    O = lambda i, **k: one(i, 25000, **k)
    old = lambda l, **k: ok(s.try_clients([s.xtest(l, "o", **{"wait": 3, **k})], 25010)["o"])
    subnames = lambda: urllib.parse.unquote(base64.b64decode(s.fetch(f"/s/{token}?format=base64", "v2rayN/7")[1]).decode())
    i = s.mk(b, "edit", port=30001)
    l = s.link(i)
    step("node: chosen port", ok(O(i)) and ":30001?" in l)
    step(
        "node: used port, port 70000, empty name are refused",
        s.mk(b, "x", port=30001, ok=False)["code"] != 0 and s.mk(b, "x", port=70000, ok=False)["code"] != 0 and s.mk(b, "", ok=False)["code"] != 0,
    )
    s.sh("b", "(python3 -m http.server 32002 >/dev/null 2>&1 &)")
    time.sleep(0.4)
    r = s.mk(b, "x", port=32002, ok=False)
    step("node: port of another program is reported, other nodes go on", "32002" in r["msg"] and r["msg"] != "操作成功" and ok(O(i)), r["msg"])
    r.get("data") and s.call("inbound/delete", {"id": r["data"]["id"]})
    s.sh("b", 'pkill -f "[h]ttp.server 32002"')
    s.edit(i, port=30002, name="名 #1")
    step("node: new port and name, the old port is closed", ok(O(i)) and not old(l) and urllib.parse.unquote(s.link(i).split("#", 1)[1]) == "名 #1")
    s.edit(i, name="edit")
    s.edit(i, listen="127.0.0.1")
    step("node: listening on 127.0.0.1 only", s.share(i) == [] and s.sh("client", f"curl -s -m 2 http://{s.ip('b')}:30002/ >/dev/null; echo $?") == "7")
    s.edit(i, listen=s.ip("b"))
    step("node: listening on one address", ok(O(i)))
    r = s.edit(i, ok=False, listen="25.25.99.99")
    step("node: an address the server does not have is reported", r["msg"] != "操作成功")
    s.edit(i, listen="::")
    step("node: back to all addresses", ok(O(i)))
    x = s.inb(i)
    r = s.call(
        "inbound/update",
        {**{k: x[k] for k in ("id", "name", "protocol", "listen", "port", "settings", "transport", "security")}, "expectedTime": x["updatedTime"] - 5},
        ok=False,
    )
    step("node: an outdated form is refused", r["code"] == 409)
    # Reality, TLS, encryption, transport
    r = s.mk(b, "rea", "vless", "tcp", "reality", sec={"sni": site}, settings={"flow": "xtls-rprx-vision"})
    l = s.link(r)
    step("Reality: works", ok(O(r)))
    s.edit(r, security={"realityShortIds": ["ab12"]})
    step("Reality: new short id shuts the old link out", ok(O(r)) and not old(l))
    s.edit(r, security={"realityMinClientVer": "99.0.0"})
    step("Reality: minimum client version", not ok(O(r, wait=4)))
    s.edit(r, security={"realityMinClientVer": "1.0.0"})
    k = s.inb(r)["security"]["realityPrivateKey"]
    s.edit(r, security={"realityPrivateKey": ""})
    step("Reality: new key pair", s.inb(r)["security"]["realityPrivateKey"] != k and ok(O(r)))
    step(
        "Reality: wrong values are refused",
        all(
            s.edit(r, ok=False, security=v)["code"] != 0
            for v in ({"realityShortIds": ["xyz"]}, {"realityDest": "nohost"}, {"realityPrivateKey": "short"}, {"realityMinClientVer": "1.0"}, {"sni": "a b"})
        ),
    )
    s.edit(r, settings={"flow": ""})
    step("flow: off", ok(O(r)) and "flow" not in s.link(r))
    s.edit(r, security={"type": "tls", "sni": "node.test", "certMode": "self"})
    step("Reality -> TLS, self-signed", ok(O(r)))
    s.edit(r, security={"type": "none"}, settings={"decryption": "auto"})
    e = re.search("encryption=[^&]*", s.link(r)).group(0)
    s.edit(r, name="rea2")
    step("Encryption: on, keys survive another edit", ok(O(r)) and "mlkem" in e and e in s.link(r))
    s.edit(r, settings={"decryption": ""}, transport={"type": "ws", "path": "chat", "host": "cdn.test"})
    step("transport: WebSocket with path and host", ok(O(r)) and "path=%2Fchat" in s.link(r))
    s.edit(r, transport={"type": "xhttp", "mode": "stream-one"})
    step("transport: XHTTP", ok(O(r)))
    s.edit(r, transport={"type": "grpc", "serviceName": "svc"})
    step("transport: gRPC", ok(O(r)))
    c = s.mk(b, "cert", "trojan", "tcp", "tls", sec={"sni": "node.test"})
    fp = lambda: s.cert_sha(outbound(s.link(c))[0])
    f0 = fp()
    s.edit(c, name="cert2")
    step("certificate: stays with another name of the node", fp() == f0 and ok(O(c)))
    s.edit(c, security={"sni": "other.test"})
    step("certificate: new one for another domain", fp() != f0)
    want = s.sh("b", 'openssl x509 -in /w/cert.pem -outform der | sha256sum | cut -d" " -f1')
    s.edit(c, security={"sni": "node.test", "certMode": "file", "certFile": "/w/cert.pem", "keyFile": "/w/key.pem"})
    step("certificate: files of the server", fp() == want and "nsecure" not in s.link(c))
    q = s.edit(c, ok=False, security={"certFile": "/w/nope.pem"})
    step("certificate: a missing file is reported, the node goes on", q["msg"] != "操作成功" and fp() == want)
    s.edit(c, security={"certFile": "/w/cert.pem"})
    step(
        "certificate: ACME on Xray and relative paths are refused",
        s.edit(c, ok=False, security={"certMode": "acme"})["code"] != 0 and s.edit(c, ok=False, security={"certFile": "a.pem"})["code"] != 0,
    )
    # PROXY protocol, allow list
    l = s.link(i)
    s.edit(i, acceptProxyProtocol=True)
    step("PROXY protocol: direct connections are refused, relay only", s.inb(i)["relayOnly"] and s.share(i) == [] and not old(l))
    subprocess.run(["docker", "exec", "-d", f"qf{N}-client", "python3", "/f/servers/proxyrelay.py", "31999", s.ip("b"), "30002", "203.0.113.77"])
    time.sleep(0.5)
    ob, _ = outbound(l)
    [ob["streamSettings"].pop(k, 0) for k in ("_insecure", "_pin")]
    ob["settings"]["vnext"][0].update(address="127.0.0.1", port=31999)
    r2 = s.try_clients([{"name": "v", "engine": "xray", "outbounds": [ob], "wait": 6}], 25020)["v"]
    step(
        "PROXY protocol: works through a relay, the log shows the real address",
        ok(r2) and any("203.0.113.77" in x for x in s.call("kernel/logs", {"id": s.kern(b)["id"]})["logs"]),
    )
    s.edit(i, acceptProxyProtocol=False)
    step("PROXY protocol: KNOWN switched off, the node is reachable directly again", s.share(i) != [])
    s.edit(i, relayOnly=False)
    step("PROXY protocol on sing-box is refused", s.mk(b, "x", kernel="singbox", acceptProxyProtocol=True, ok=False)["code"] != 0)
    C = s.ip("client")
    h = s.mk(b, "hy", "hysteria2", "quic", "tls", kernel="singbox", port=5443, sec={"sni": "node.test"})
    H = lambda **k: sb(["hy"], 25100, token, **{"wait": 6, **k})["hy"]
    for n, j, t in (("TCP on Xray", i, lambda: ok(O(i, wait=4))), ("UDP on sing-box", h, lambda: ok(H(wait=4)))):
        s.edit(j, relayWhitelist=True, whitelistExtra="198.51.100.7")
        no = t()
        s.edit(j, whitelistExtra="198.51.100.0/24, " + C)
        yes = t()
        s.edit(j, whitelistExtra=s.net + ".16/28")
        net = t()
        bad = s.edit(j, ok=False, whitelistExtra="1.2.3.4, foo")["code"] != 0
        s.edit(j, relayWhitelist=False)
        step(
            f"allow list ({n}): foreign address shut out, own address and network let in, wrong entry refused",
            not no and yes and net and bad,
            (no, yes, net, bad),
        )
    # port hopping
    step(
        "port hopping: wrong ranges are refused",
        all(s.edit(h, ok=False, settings={"portHopping": v})["code"] != 0 for v in ("5000-6000", "x", "30000-20000", "10000-11000")),
    )
    s.edit(h, settings={"portHopping": "61000-61100"})
    obs, _ = s.sb_outbounds(token)
    o = next(o for o in obs if o["tag"] == "hy")
    single = {**{k: v for k, v in o.items() if k not in ("server_ports", "hop_interval")}, "server_port": 61050}
    P = lambda: s.try_clients([{"name": "p", "engine": "singbox", "tag": "hy", "outbounds": [single], "wait": 5, "udp": True}], 25110)["p"]
    step(
        "port hopping: client with the range, and one port out of it",
        ok(H()) and o.get("server_ports") == ["61000:61100"] and ok(P()) and "mport=61000-61100" in s.link(h),
    )
    step("port hopping: a node inside the range is refused", s.mk(b, "x", port=61050, ok=False)["code"] != 0)
    s.edit(h, settings={"portHopping": ""})
    step("port hopping: off, the range is closed", not ok(P()))
    # a category of the rule lists that come with Xray, then the IP strategy with a target on IPv4 and IPv6 (second network)
    j = s.mk(b, "lists")
    s.call("inbound/split", {"id": j, "outboundId": 0, "splitRules": [{"categories": ["netflix"], "action": "block"}]})
    L = s.link(j)
    q = s.try_clients([s.xtest(L, x, url=f"http://{x}/", wait=6) for x in ("www.netflix.com", "plain.test")], 25250)
    step("rule lists: a category is blocked, other sites go on", not ok(q["www.netflix.com"]) and ok(q["plain.test"]), {n: x["tcp"] for n, x in q.items()})
    s.call("inbound/delete", {"id": j})
    hosts = ("dual.test", "only4.test", "only6.test", "dead6.test", "dead4.test")
    W = {"ipv4_only": "44-4-", "ipv6_only": "6-6-6", "prefer_ipv4": "44646", "prefer_ipv6": "64646"}
    for kern in ("xray", "singbox"):
        j = s.mk(b, "ip-" + kern, kernel=kern)
        got = {}
        for st in W:
            s.edit(j, outboundIpStrategy=st)
            L = s.link(j)
            q = s.try_clients([s.xtest(L, x, url=f"http://{x}:8088/", wait=2.5 if kern == "xray" and "prefer" in st else 5) for x in hosts], 25200)
            got[st] = "".join((re.search("via=v(.)", q[x]["tcp"]) or [0, "-"])[1] for x in hosts)
        if kern == "xray":
            step("IP strategy on Xray: IPv4 only, IPv6 only", all(got[x] == W[x] for x in ("ipv4_only", "ipv6_only")), got)
            step(
                "IP strategy on Xray 26.7.28: KNOWN prefer IPv4 / IPv6 take that family and change to the other one within two seconds",
                all(got[x] == W[x] for x in ("prefer_ipv4", "prefer_ipv6")),
                got,
            )
        else:
            step("IP strategy on sing-box: all four", got == W, got)
        s.call("inbound/delete", {"id": j})
    step("IP strategy on the Snell kernel is refused", s.mk(a, "x", "snell", kernel="snell", outboundIpStrategy="ipv4_only", ok=False)["code"] != 0)
    # Snell behind ShadowTLS and IPv6
    s.until(lambda: s.kern(b, "snell"), 60)
    j = s.mk(b, "sn6", "snell", security="shadowtls", kernel="snell", settings={"snellVersion": 6}, sec={"sni": site}, ok=False)
    q = sb(["sn6"], 25300, token, url="http://only6.test:8088/", wait=6, udp=False).get("sn6", {"tcp": "not made: " + str(j.get("msg"))})
    step("Snell 6 kernel: IPv6 destinations through Snell + ShadowTLS", ok(q), q["tcp"])
    # share address, relay only, extra JSON
    v6 = s.server_edit(b, serverIpV6=f"2600:{30 + N}::12")
    s.edit(i, shareAddressMode="ipv6")
    step("share address: IPv6 of the server", f"@[2600:{30 + N}::12]:" in s.link(i))
    s.edit(i, shareAddressMode="custom", shareHost=f"qf{N}-b")
    step("share address: own name", f"@qf{N}-b:" in s.link(i) and ok(O(i)))
    step(
        "share address: KNOWN https://…, name:443 and names with blanks are refused",
        all([s.edit(i, ok=False, shareAddressMode="custom", shareHost=v)["code"] != 0 for v in ("https://x.y/", "x.y:443", "a b")]),
        s.link(i)[45:100],
    )
    s.edit(i, shareAddressMode="auto", shareHost="")
    s.edit(i, relayOnly=True)
    step("relay only: no direct link, not in the subscription", s.share(i) == [] and "#edit\n" not in subnames() + "\n")
    s.edit(i, relayOnly=False)
    s.edit(i, extra='{"sniffing":{"enabled":false}}')
    q = next(x for x in s.config("b")["inbounds"] if x["tag"] == f"in-{i}")
    step("extra JSON: merged, the rest stays", q["sniffing"]["enabled"] is False and q["settings"]["clients"] and ok(O(i)))
    q = s.edit(i, ok=False, extra='{"streamSettings":{"network":"nonsense"}}')
    step("extra JSON: what the kernel refuses is reported, the node goes on", q["msg"] != "操作成功" and ok(O(i)))
    step("extra JSON: no JSON is refused", s.edit(i, ok=False, extra="nonsense")["code"] != 0)
    s.edit(i, extra="")
    # switches, batch, keys, tags, traffic, reachability
    Z = s.mk(b, "count")
    s.try_clients([s.xtest(s.link(Z), "a", size=3000000)], 25600)
    A, B, D = s.mk(b, "t1"), s.mk(b, "t2", "vmess", "ws"), s.mk(b, "t3", "trojan", "tcp", "tls", kernel="singbox", sec={"sni": "node.test"})
    L = {x: s.link(x) for x in (A, B, D)}
    s.call("inbound/toggle", {"id": A, "enabled": False})
    g = many(L, 25400, wait=4)
    step("switch off one node: the others go on, it leaves the subscription", g == {str(A): False, str(B): True, str(D): True} and "#t1" not in subnames(), g)
    r3 = s.call("inbound/batch-toggle", {"ids": [A, B, D, 9999], "enabled": False})
    g = many(L, 25400, wait=4)
    step("batch off", not any(g.values()) and r3["successCount"] == 3 and r3["failCount"] == 1)
    s.call("inbound/batch-toggle", {"ids": [A, B, D], "enabled": True})
    step("batch on", all(many(L, 25400).values()))
    kinds = {
        "k-reality": ("vless", "tcp", "reality", "xray", {"flow": "xtls-rprx-vision"}),
        "k-enc": ("vless", "tcp", "none", "xray", {"decryption": "auto"}),
        "k-vmess": ("vmess", "ws", "none", "xray", {}),
        "k-ss": ("shadowsocks", "tcp", "none", "xray", {}),
        "k-wg": ("wireguard", "udp", "none", "xray", {}),
        "k-sbtrojan": ("trojan", "tcp", "tls", "singbox", {}),
    }
    ids = {
        n: s.mk(b, n, p, t, x, kernel=k, settings=st, sec={"sni": site} if x == "reality" else {"sni": "node.test"} if x == "tls" else {})
        for n, (p, t, x, k, st) in kinds.items()
    }
    mine = lambda: {
        urllib.parse.unquote(outbound(x)[1]): x
        for x in base64.b64decode(s.fetch(f"/s/{token}?format=base64", "v2rayN/7")[1]).decode().splitlines()
        if x.startswith(("vless", "vmess", "trojan", "ss:", "wireguard"))
    }
    own = {n: s.link(x) for n, x in ids.items()}
    mem = {n: x for n, x in mine().items() if n in ids}
    T = [s.xtest(x, n, wait=4) for n, x in own.items()]
    TM = [s.xtest(x, n, wait=4) for n, x in mem.items() if kinds[n][2] != "tls"]
    many(own, 25500)
    [s.call("inbound/regenerate", {"id": x}) for x in ids.values()]
    o1 = {n: ok(x) for n, x in s.try_clients(T, 25500).items()}
    n1 = many({n: s.link(x) for n, x in ids.items()}, 25500)
    step("new keys: every old link of the node is dead, every new one works", not any(o1.values()) and all(n1.values()), (o1, n1))
    o2 = [n for n, x in s.try_clients(TM, 25500).items() if ok(x)]
    step("new keys: KNOWN members have to import again, as the dialog says (old configuration of a member is dead)", not o2, "still work: " + ", ".join(o2))
    s.call("inbound/batch-delete", {"ids": [*ids.values(), B, D]})
    step("batch delete: ports are closed", not any(many({n: x for n, x in L.items() if n != A}, 25500, wait=4).values()))
    s.call("inbound/tags", {"ids": [A, i], "tags": ["x", " y ", "x"]})
    s.edit(A, remark="r")
    step(
        "tags: set for two, cleaned, survive an edit; wrong ones refused",
        s.inb(A)["tags"] == ["x", "y"] == s.inb(i)["tags"]
        and all(s.say("inbound/tags", {"ids": [A], "tags": t})[0] != 0 for t in (["a,b"], ["x" * 21], [str(z) for z in range(11)])),
    )
    step("traffic: counted within about a minute", s.until(lambda: 3e6 < s.inb(Z)["downloadBytes"] < 3.4e6, 75), s.inb(Z)["downloadBytes"])
    s.call("inbound/reset-traffic", {"id": Z})
    step("traffic: reset", s.inb(Z)["downloadBytes"] == 0)
    s.call("inbound/delete", {"id": Z})
    s.sh(
        "b",
        f'nft add table inet fw; nft add chain inet fw in "{{ type filter hook input priority -300; }}"; nft add rule inet fw in ip saddr {s.ip("panel")} tcp dport {s.inb(A)["port"]} drop',
    )
    p = s.call("inbound/probe", {"ids": [A]})[str(A)]
    s.sh("b", "nft delete table inet fw")
    step(
        "reachability: a firewall in front shows as a timeout, afterwards as reachable",
        p.get("error") == "连接超时" and s.call("inbound/probe", {"ids": [A]})[str(A)]["ok"],
        p,
    )
    q = s.edit(A, ok=False, protocol="trojan", transport={"type": "tcp"}, security={"type": "tls", "sni": "node.test", "certMode": "self"}, settings={})
    step("node: another protocol by editing", q["code"] == 0 and ok(O(A)) and s.link(A).startswith("trojan"))
    s.call("inbound/delete", {"id": A})
    step("node: deleted", not s.inb(A))


# ---------------------------------------------------------------- monitoring
def monitoring(a):
    T = s.ip("target")
    now = lambda: int(time.time() * 1000)
    s.until(lambda: s.get("monitor/nodes/%d/metrics/latest" % a), 75)
    m = s.get("monitor/nodes/%d/metrics/latest" % a)
    step("monitoring: live figures of a server", m and now() - m["timestamp"] < 60000 and 0 < m["memoryUsage"] < 100 and m["uptime"] > 0, m)
    c = {h: s.get(f"monitor/nodes/{a}/metrics?start={now() - h * 3600000}&end={now()}", ok=False) for h in (1, 6, 24, 25)}
    step(
        "monitoring: chart ranges up to 24 hours",
        all(c[h]["code"] == 0 and c[h]["data"] for h in (1, 6, 24)) and c[25]["code"] != 0,
        {h: (x["code"], len(x.get("data") or [])) for h, x in c.items()},
    )
    mk = lambda n, **k: s.say("monitor/services/create", {"name": n, "intervalSec": 60, **k})
    run = lambda i: s.say("monitor/services/run", {"id": i})[2]
    ids = {
        n: mk(n, **k)[2]["id"]
        for n, k in {
            "open": dict(type="tcp", target=T + ":80"),
            "closed": dict(type="tcp", target=T + ":81"),
            "node": dict(type="tcp", target=T + ":80", nodeId=a),
            "ping": dict(type="icmp", target=T, nodeId=a),
            "noping": dict(type="icmp", target=s.net + ".99", nodeId=a, timeoutSec=1),
        }.items()
    }
    r = {n: run(i) for n, i in ids.items()}
    step(
        "service monitors: TCP and ping, from the panel and from a server",
        {n: x["success"] for n, x in r.items()} == {"open": 1, "closed": 0, "node": 1, "ping": 1, "noping": 0},
        r,
    )
    step(
        "service monitors: wrong input is refused",
        all(
            mk(**k)[0] != 0
            for k in (
                dict(n="", type="tcp", target="a:1"),
                dict(n="x", type="http", target="a:1"),
                dict(n="x", type="tcp", target=""),
                dict(n="x", type="icmp", target="a"),
                dict(n="x", type="tcp", target="a:1", nodeId=9999),
            )
        ),
    )
    step("service monitors: KNOWN a TCP target without a port is refused", mk("noport", type="tcp", target="1.2.3.4")[0] != 0)
    l = s.get("monitor/services/limits")
    r = mk("sleeper", type="tcp", target=T + ":80", enabled=0)
    step(
        "service monitors: KNOWN created with the switch 启用 off, it is off",
        next(x for x in s.get("monitor/services") if x["name"] == "sleeper")["enabled"] == 0,
    )
    s.say("monitor/services/delete", {"id": r[2]["id"]})
    r = mk("limits", type="tcp", target=T + ":80", intervalSec=1, timeoutSec=999)[2]
    step("service monitors: limits are kept", r["timeoutSec"] == l["maxTimeoutSec"] and r["intervalSec"] >= l["minIntervalSec"], r)
    s.say("monitor/services/delete", {"id": r["id"]})
    last = lambda i: next((x for x in s.get("monitor/services/latest-results") if x["monitorId"] == i), {})
    s.sh(
        "client",
        'cat > /tmp/l.py <<X\nimport socket\ns=socket.socket(); s.setsockopt(1,2,1); s.bind(("",7777)); s.listen(50)\nwhile True: s.accept()[0].close()\nX',
    )
    up = lambda: subprocess.run(["docker", "exec", "-d", f"qf{N}-client", "python3", "/tmp/l.py"])
    up()
    time.sleep(0.4)
    i = mk("blip", type="tcp", target=s.ip("client") + ":7777", intervalSec=1)[2]["id"]
    step("service monitor: runs by itself", s.until(lambda: last(i).get("success") == 1, 10))
    time.sleep(3)
    s.sh("client", 'pkill -f "[l].py"')
    step("service monitor: an outage is seen within seconds", s.until(lambda: last(i).get("success") == 0, 8))
    time.sleep(12)
    up()
    step("service monitor: and its end", s.until(lambda: last(i).get("success") == 1, 8))
    time.sleep(20)
    step("service monitor: KNOWN an outage of 12 seconds is in the history", any(x["success"] == 0 for x in s.get(f"monitor/services/{i}/results")))
    s.say("monitor/services/update", {"id": i, "target": T + ":81", "name": "other"})
    step("service monitor: edited", s.until(lambda: last(i).get("success") == 0, 8))
    s.say("monitor/services/update", {"id": i, "enabled": 0})
    time.sleep(1.5)
    t = last(i).get("timestamp")
    time.sleep(3)
    step("service monitor: switched off", last(i).get("timestamp") == t)
    s.say("monitor/services/delete", {"id": i})
    step("service monitor: deleted with its results", i not in [x["id"] for x in s.get("monitor/services")] and s.get(f"monitor/services/{i}/results") == [])
    keep = ids["closed"]
    [s.say("monitor/services/delete", {"id": x["id"]}) for x in s.get("monitor/services") if x["id"] != keep]
    s.say("monitor/services/update", {"id": keep, "intervalSec": 1})
    tr = s.call("node/traffic/month")
    step("traffic of the month per server", tr[str(a)][0] + tr[str(a)][1] > 1e6, tr)


# ---------------------------------------------------------------- pages (headless Chrome)
def pages():
    if not CHROME:
        print("SKIP pages: no Chrome", flush=True)
        return
    r = subprocess.run(
        ["node", HERE + "/page.mjs", s.base, HERE + "/pages.mjs", str(9340 + N)],
        capture_output=True,
        text=True,
        timeout=120,
        env={**os.environ, "QF_DIR": s.dir, "QF_NET": s.net},
    )
    n = 0
    for l in r.stdout.splitlines():
        if l.startswith(("PASS ", "FAIL ")):
            step(l[5:].split("   ")[0], l.startswith("PASS"), l.split("   ", 1)[1] if "   " in l else "")
            n += 1
        else:
            print("  ", l[:300], flush=True)
    step("pages: the whole tour went through", r.returncode == 0 and n > 8, r.stderr[-300:])


def held_port(a):
    """A node whose port another program holds, on a server where nothing else changes. (Shortly after an agent has connected the panel sends everything once more; server a has been online for minutes here.)"""
    v, w = s.mk(a, "victim", port=12701), s.mk(a, "other", port=12702)
    l = s.link(v)
    on = lambda k: ok(s.try_clients([s.xtest(k, "x", wait=4)], 26200)["x"])
    s.sh("a", "(python3 -m http.server 12700 >/dev/null 2>&1 &)")
    time.sleep(0.5)
    r = s.mk(a, "held", port=12700, ok=False)
    step("ports: a node on a taken port is refused with the reason and not kept", r["code"] != 0 and "12700" in r["msg"] and not s.inb_named("held"), r["msg"])
    q = s.say("inbound/toggle", {"id": v, "enabled": False})
    step("ports: KNOWN a node can be switched off although the port of another node is taken", not on(l), q[1])
    s.sh("a", 'pkill -f "[h]ttp.server 12700"')
    s.edit(w, name="other2")
    step("ports: the next change arrives", on(s.link(w)) and not on(l))
    s.call("inbound/batch-delete", {"ids": [v, w]})


def reality_site(a, b):
    """A borrowed site that is not there: said when the node is saved and in the list, gone once it is corrected; and one site with TLS 1.2 only."""
    good = f"qf{N}-target"
    for nid, kern in ((a, "xray"), (b, "singbox")):
        r = s.mk(nid, f"typo-{kern}", security="reality", kernel=kern, sec={"sni": "www.no-such-site.invalid"}, ok=False)
        x = s.inb_named(f"typo-{kern}")
        p = (x or {}).get("probe") or {}
        step(
            f"borrowed site ({kern}): one that does not exist is said when the node is saved, and in the list",
            r["code"] == 0 and "伪装网站 www.no-such-site.invalid" in r["msg"] and p.get("ok") is False and p.get("error") == "伪装网站不可用",
            (r["msg"], p),
        )
        r = s.edit(x["id"], ok=False, security={"sni": good, "realityDest": good + ":443"})
        x = s.inb(x["id"])
        p = x.get("probe") or {}
        step(
            f"borrowed site ({kern}): corrected, no warning, reachable, a client gets through",
            r["code"] == 0 and "伪装" not in r["msg"] and p.get("ok") is True and ok(s.try_clients([s.xtest(s.link(x["id"]), "x", wait=6)], 26600)["x"]),
            (r["msg"], p),
        )
        s.call("inbound/batch-delete", {"ids": [x["id"]]})


def one_node_fails(a):
    """Changed while the server is offline, a node wants a port that another program holds: it alone is marked, the others work."""
    v, w = s.mk(a, "sound", port=12711), s.mk(a, "moves", port=12712)
    on = lambda k: ok(s.try_clients([s.xtest(s.link(k), "x", wait=4)], 26700)["x"])
    s.sh("a", "(python3 -m http.server 12710 >/dev/null 2>&1 &)")
    s.sh("a", "touch /run/agent-off; pkill -x qingzhou-agent")
    s.until(lambda: s.node(a)["status"] == 0, 20)
    r = s.edit(w, ok=False, port=12710)
    s.sh("a", "rm -f /run/agent-off")
    s.until(lambda: s.node(a)["status"] == 1, 30)
    good = s.until(lambda: s.inb(w)["kernelStatus"] == "failed", 40)
    x, y = s.inb(w), s.inb(v)
    step(
        "one node cannot start: it is marked, with its name and the port",
        good and "节点「moves」的端口 12710" in (x.get("kernelProblem") or ""),
        (r["msg"], x["kernelStatus"], x.get("kernelProblem")),
    )
    step(
        "one node cannot start: the others are shown as running, and work",
        y["kernelStatus"] == "running" and on(v),
        (y["kernelStatus"], y.get("kernelProblem")),
    )
    step("one node cannot start: the kernel tab names it", "moves" in (s.kern(a).get("lastError") or ""), s.kern(a).get("lastError"))
    s.sh("a", 'pkill -f "[h]ttp.server 12710"')
    s.edit(w, ok=False, port=12713)
    step(
        "one node cannot start: another port, all run",
        s.until(lambda: {s.inb(i)["kernelStatus"] for i in (v, w)} == {"running"}, 20) and not s.inb(v).get("kernelProblem") and on(w),
        (s.inb(w)["kernelStatus"], s.inb(v).get("kernelProblem")),
    )
    s.call("inbound/batch-delete", {"ids": [v, w]})


def plain_vless_exit(a, b):
    """Last, because an exit that Xray rejects holds up every other change of that server."""
    v, x = s.mk(a, "plain", transport="ws"), s.mk(b, "plain-entry")
    r = s.say("inbound/split", {"id": x, "outboundId": v, "splitRules": []})
    step(
        "exit: KNOWN a VLESS node without TLS is refused as an exit of Xray, or works, but is not saved and then rejected by the kernel",
        r[0] != 0 or s.ip("a") in one(x, 26100, wait=5)["tcp"],
        r[1][-200:],
    )
    s.call("inbound/split", {"id": x, "outboundId": 0, "splitRules": []})
    s.call("inbound/batch-delete", {"ids": [x, v]})


def slow(a, b):
    """The agent looks for newer rule lists ten minutes after its start, then daily. Server a has Xray 26.12.22 (after matrix), b 26.7.28."""
    d = "/tmp/www/https:/github.com/v2fly"
    T = s.ip("target")
    out = {}
    s.sh(
        "target",
        f"""mkdir -p {d}/domain-list-community/releases/latest/download {d}/geoip/releases/latest/download; cd {d}; python3 /f/servers/geo.py /f/.work/kernels/xray/26.12.22/geosite.dat domain-list-community/releases/latest/download/dlc.dat NETFLIX newlist.test; cp /f/.work/kernels/xray/26.12.22/geoip.dat geoip/releases/latest/download/; for x in domain-list-community/releases/latest/download/dlc.dat geoip/releases/latest/download/geoip.dat; do sha256sum $x > $x.sha256sum; done""",
        timeout=60,
    )
    L = {}
    for box, n in (("a", a), ("b", b)):
        s.sh(box, f'echo "{T} newlist.test" >> /etc/hosts')
        i = s.mk(n, "lists-" + box)
        s.call("inbound/split", {"id": i, "outboundId": 0, "splitRules": [{"categories": ["netflix"], "action": "block"}]})
        L[box] = s.link(i)
        s.sh(box, "pkill -x qingzhou-agent")
    s.until(lambda: all(s.node(n)["status"] == 1 for n in (a, b)), 30)
    time.sleep(3)
    look = lambda base: {k: ok(r) for k, r in s.try_clients([s.xtest(l, k, url="http://newlist.test/", wait=5) for k, l in L.items()], base).items()}
    before = look(26300)
    time.sleep(612)
    after = look(26300)
    for box, n in (("a", a), ("b", b)):
        k = s.kern(n)
        step(
            f"rule lists: KNOWN the daily update reaches the running kernel (Xray {k['installedVersion'].split()[1]})",
            before[box] and not after[box],
            [x for x in s.call("kernel/logs", {"id": k["id"]})["logs"] if "青舟" in x][-2:],
        )


def guard(f, *a):
    try:
        f(*a)
    except Exception as e:
        step(f"{f.__name__}: ran to the end", False, traceback.format_exc()[-6000:])
        return


def main():
    want = lambda x: not ONLY or x in ONLY
    s.up()
    s.site()
    v6 = f"qf{N}-v6"
    subprocess.run(["docker", "network", "rm", v6], capture_output=True)
    subprocess.run(["docker", "network", "create", "--ipv6", "--subnet", f"fd00:{30 + N}::/64", "--subnet", f"25.25.{60 + N}.0/24", v6], capture_output=True)
    for x in ("a", "b"):
        subprocess.run(["docker", "network", "connect", v6, f"qf{N}-{x}"], capture_output=True)
    subprocess.run(["docker", "exec", "-d", f"qf{N}-b", "python3", "/f/servers/dual.py", "8088"])
    G = f"2600:{30 + N}"
    s.sh("a", f"echo '{G}::12 only6.test' >> /etc/hosts; ip -6 addr add {G}::11/64 dev eth1 nodad")
    s.sh(
        "b",
        f"printf '{s.net}.12 dual.test only4.test\\n{G}::12 dual.test only6.test\\n{G}::99 dead6.test\\n{s.net}.12 dead6.test\\n{s.net}.99 dead4.test\\n{G}::12 dead4.test\\n{s.ip('target')} www.netflix.com plain.test\\n' >> /etc/hosts; ip -6 addr add {G}::12/64 dev eth1 nodad",
    )
    s.sh(
        "a",
        "cd /w && cp /f/.work/kernels/singbox/latest/sing-box . && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout key.pem -out cert.pem -days 30 -subj /CN=node.test -addext subjectAltName=DNS:node.test 2>/dev/null; chmod 644 key.pem",
    )
    s.sh("target", "cat /tmp/site.crt /w/cert.pem > /w/ca.pem")
    s.sh("b", "cat /w/ca.pem >> /etc/ssl/certs/ca-certificates.crt")
    s.sh("a", "cat /w/ca.pem >> /etc/ssl/certs/ca-certificates.crt")
    full = servers_basics()
    s.mirror()
    a, b = s.add_server("a"), s.add_server("b")
    reminders(full)
    for n in (a, b):
        s.call("kernel/install", {"nodeId": n, "kernelType": "xray", "version": "26.7.28"}, timeout=60)
    s.seed("b", "singbox", "snell-6.0.0", "shadowtls")
    s.call("kernel/install", {"nodeId": b, "kernelType": "singbox", "version": "latest"}, timeout=60)
    s.call("kernel/install", {"nodeId": b, "kernelType": "snell", "version": "6.0.0"}, timeout=60)
    s.mk(a, "first")
    token = s.sub("all")

    def t1():
        got = {}
        guard(lambda: got.update(r=matrix(a, token)))
        got.get("r") and want("import") and guard(imports, a, b, token, *got["r"])

    T = [
        threading.Thread(target=f, args=x)
        for k, f, x in (
            ("nodes", t1, ()),
            ("edits", guard, (edits, a, b, token)),
            ("kernels", guard, (server_c,)),
            ("servers", guard, (server_d,)),
            ("monitoring", guard, (monitoring, a)),
        )
        if want(k)
    ]
    [t.start() for t in T]
    [t.join() for t in T]
    if want("nodes"):
        guard(plain_vless_exit, a, b)
    if want("sites"):
        s.seed("b", "singbox")
        s.site()
        guard(reality_site, a, b)
        guard(one_node_fails, a)
    T = [threading.Thread(target=guard, args=x) for k, x in (("ports", (held_port, a)), ("pages", (pages,))) if want(k)]
    [t.start() for t in T]
    [t.join() for t in T]
    if SLOW:
        guard(slow, a, b)


E_CODE = 0
try:
    main()
except Exception as e:
    step("the script ran to the end", False, traceback.format_exc()[-6000:])
finally:
    if not KEEP:
        s.down()
        subprocess.run(["docker", "network", "rm", f"qf{N}-v6"], capture_output=True)
known = [x for x in FAILED if "KNOWN" in x]
print(f"{len(FAILED)} failed, {len(known)} of them KNOWN, {time.time() - T0:.0f} seconds")
sys.exit(min(len(FAILED), 250))
