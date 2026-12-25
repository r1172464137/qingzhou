#!/usr/bin/env python3
"""run.py <n>: tries tunnels, rules, relays, quality, sharing between two panels and nftables servers in a fresh environment <n>.
One PASS/FAIL line per check, groups run side by side; checks with KNOWN in the name fail because of a reported problem. Exit code: number of FAIL lines.
Options: --keep leaves the environment standing, --only=rules,relays runs only these groups."""
import re, sys, os, time, json, secrets, subprocess, threading, traceback

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from env import Env, F, ROOT, CHROME, LOCK

H = os.path.dirname(os.path.abspath(__file__))
N = int(next(a for a in sys.argv[1:] if a.isdigit()))
ONLY = next((a[7:].split(",") for a in sys.argv if a.startswith("--only=")), None)
s = Env(N)
I = {}
T = s.ip("target")
T0 = time.time()
FAILS, PASSES, SKIPS = [], [], []


def check(name, good, info=""):
    """good: a value or a function; a function is tried for up to 5 seconds."""
    try:
        if callable(good):
            good = s.until(good, 5)
    except Exception as e:
        good, info = False, repr(e)
    with LOCK:
        (PASSES if good else FAILS).append(name)
        print(("PASS " if good else "FAIL ") + name + (f"   [{info if not callable(info) else info()}]" if info != "" and not good else ""), flush=True)
    return good


def skip(name, why):
    with LOCK:
        SKIPS.append(name)
        print(f"SKIP {name}   [{why}]", flush=True)


def group(name, *parts):
    """The parts of a group one after the other; a part that breaks off does not stop the next one."""
    if ONLY and name not in ONLY:
        return None

    def go():
        for p in parts:
            try:
                p()
            except Exception as e:
                tb = traceback.extract_tb(e.__traceback__)
                check(
                    f"{name}: {p.__name__} runs to its end",
                    False,
                    f'{e!r:.300} at line {next((x.lineno for x in reversed(tb) if x.filename.endswith("run.py")), 0)}',
                )
        with LOCK:
            print(f"---- {name} done after {time.time() - T0:.0f} s", flush=True)

    t = threading.Thread(target=go)
    t.start()
    return t


def counted(rule, host, port, size=1000000, wait=80):
    """Transfers size bytes once the panel has read the rule's counter for the first time; true when they appear at the rule."""
    i = s.rule(rule)["id"]
    s.get(host, port)
    s.until(lambda: s.sql(f"select count(*) from nft_counter_state where forward_id={i}") not in ("", "0"), wait)
    f0 = s.rule(rule)["outFlow"]
    s.get(host, port, f"/size/{size}", 15)
    return s.until(lambda: size <= s.rule(rule)["outFlow"] - f0 < size * 1.1, wait)


# ------------------------------------------------------------------ tunnels (servers a b c d)
def port_forward():
    A = s.ip("a")
    t = s.mk_tunnel("pf", [I["a"]])
    r = s.mk_rule("pf-web", t, f"{T}:80", 20080)
    check("tunnels: port forward carries TCP, the target sees the entry server", lambda: s.out(A, 20080) == "a")
    u = s.mk_rule("pf-udp", t, f"{T}:9000")
    check("tunnels: automatic port lies in the server's range", 10000 <= u["inPort"] <= 60000, u["inPort"])
    check("tunnels: port forward carries UDP", lambda: s.udp(A, u["inPort"], "hello") == "hello")


def protocols():
    A = s.ip("a")
    for p in ("tls", "wss", "tcp", "mtls", "mwss", "mtcp", "kcp"):
        t = s.mk_tunnel("p-" + p, [I["a"]], [I["b"]], proto=p)
        w = s.mk_rule("pw-" + p, t, f"{T}:80")["inPort"]
        u = s.mk_rule("pu-" + p, t, f"{T}:9000")["inPort"]
        ex = s.outs(A, w, 3, 6)
        ud = s.udp(A, u, "x" * 1100)
        n = s.get(A, w, "/size/5000000", 20, extra="-o /dev/null -w '%{size_download}'")
        check(f"tunnels: {p} carries TCP, UDP and 5 MB, the target sees the exit", ex == ["b"] * 3 and len(ud) == 1100 and n == "5000000", (ex, len(ud), n))


def targets():
    A = s.ip("a")
    t = s.tunnel("pf")
    addr = ",".join(f"{T}:{p}" for p in (8001, 8002, 8003))
    P = {st: s.mk_rule("st-" + st, t, addr, strategy=st)["inPort"] for st in ("fifo", "round", "rand", "hash")}
    g = {st: s.tags(A, p, 9) for st, p in P.items()}
    check("rules: 主备 uses the first target", set(g["fifo"]) == {"one"}, g["fifo"])
    check("rules: 轮询 uses all targets in turn", all(g["round"].count(x) == 3 for x in ("one", "two", "three")), g["round"])
    check("rules: 随机 spreads the connections", len(set(g["rand"])) > 1 and "none" not in g["rand"], g["rand"])
    check("rules: 哈希 keeps a client on one target", len(set(g["hash"])) == 1 and "none" not in g["hash"], g["hash"])
    s.untag("target", "one")
    g = {st: s.tags(A, p, 6) for st, p in P.items()}
    check("rules: a target that is down is left out at once, no request lost", all("none" not in x and "one" not in x for x in g.values()), g)
    s.tag("target", 8001, "one")
    for p, x in ((8011, "aa"), (8012, "bb")):
        s.tag("target", p, x)
    two = s.mk_rule("two-targets", t, f"{T}:8011,{T}:8012")["inPort"]
    one = s.mk_rule("one-target", t, f"{T}:8011")["inPort"]
    s.untag("target", "aa")
    s.untag("target", "bb")
    s.tags(A, two, 3)
    s.tags(A, one, 2)
    for p, x in ((8011, "aa"), (8012, "bb")):
        s.tag("target", p, x)
    check("rules: a rule with one target works again when the target is back", lambda: s.tags(A, one, 1) == ["aa"])
    check(
        "rules: KNOWN a rule with two targets works again when both are back after an outage",
        lambda: s.tags(A, two, 1) != ["none"],
        "no target is tried for 10 minutes",
    )


def exits():
    A, B, C = s.ip("a"), s.ip("b"), s.ip("c")
    P = {st: s.mk_rule("ex-" + st, s.mk_tunnel("ex-" + st, [I["a"]], [I["b"], I["c"]], strategy=st), f"{T}:80")["inPort"] for st in ("fifo", "round", "rand")}
    g = {st: s.outs(A, p, 10) for st, p in P.items()}
    check("tunnels: two exits, 主备 uses the first", set(g["fifo"]) == {"b"}, g["fifo"])
    check("tunnels: two exits, 轮询 uses both in turn", g["round"].count("b") == g["round"].count("c") == 5, g["round"])
    check("tunnels: two exits, 随机 uses both", set(g["rand"]) == {"b", "c"}, g["rand"])
    s.agent_off("b", I["b"])
    g = {st: s.outs(A, p, 12, 6) for st, p in P.items()}
    check("tunnels: the other exit takes over when one is away", all("b" not in x and "a" not in x and x.count("-") <= 1 for x in g.values()), g)
    check("tunnels: KNOWN no connection is lost when an exit is away", "-" not in g["fifo"] + g["round"], g)
    s.agent_on("b", I["b"])
    check("tunnels: the first exit is used again when it is back", lambda: s.until(lambda: s.out(A, P["fifo"]) == "b", 30))
    single = s.mk_rule("ex-single", s.mk_tunnel("ex-single", [I["a"]], [I["b"]]), f"{T}:80")["inPort"]
    s.cut("a", B, C)
    s.outs(A, P["round"], 3)
    during = s.outs(A, P["round"], 3) + s.outs(A, P["fifo"], 5)
    one = s.outs(A, single, 3)
    s.uncut("a")
    after = s.outs(A, P["round"], 4)
    check("tunnels: one exit that cannot be reached: nothing gets through, works again at once", set(one) == {"-"} and s.out(A, single) == "b", one)
    check("tunnels: KNOWN with all exits out of reach nothing leaves straight from the entry", "a" not in during, during)
    check("tunnels: KNOWN after a short cut of the line the traffic leaves from the exits again", "a" not in after and "-" not in after, after)
    for st in P:
        s.drop("ex-" + st)


def chains():
    A = s.ip("a")
    hop = lambda n, p: {"nodeId": n, "chainType": 2, "protocol": p, "strategy": "round"}
    t = s.mk_tunnel("two-hops", [I["a"]], [I["c"]], [[I["b"]], [I["d"]]], proto="wss")
    w = s.mk_rule("two-hops", t, f"{T}:80")["inPort"]
    u = s.mk_rule("two-hops-u", t, f"{T}:9000")["inPort"]
    check("tunnels: chain over two servers in between carries TCP and UDP", lambda: s.out(A, w, 6) == "c" and s.udp(A, u) == "ping")
    g = s.diag("tunnel", t["id"])
    check("tunnels: diagnosis lists the four sections of the chain", len(g) == 4 and all(x[1] for x in g), g)
    t = s.mk_tunnel(
        "mixed", [I["a"]], [{"nodeId": I["c"], "chainType": 3, "protocol": "kcp", "strategy": "round"}], [[hop(I["b"], "tls")], [hop(I["d"], "mwss")]]
    )
    w = s.mk_rule("mixed", t, f"{T}:80")["inPort"]
    check("tunnels: another protocol on every section", lambda: s.out(A, w, 6) == "c")
    t = s.mk_tunnel("par", [I["a"]], [I["c"]], [[I["b"], I["d"]]])
    w = s.mk_rule("par", t, f"{T}:80")["inPort"]
    for x in "bd":
        s.sh(
            x,
            f"nft add table inet cnt; nft 'add chain inet cnt i {{ type filter hook input priority 0; }}'; nft add rule inet cnt i ip saddr {A} tcp flags syn / syn,ack counter",
        )
    n = lambda: [int(re.search(r"packets (\d+)", s.sh(x, "nft list table inet cnt"))[1]) for x in "bd"]
    n0 = n()
    g = s.outs(A, w, 8)
    n1 = n()
    d = [y - x for x, y in zip(n0, n1)]
    check("tunnels: two servers in one hop share the connections", set(g) == {"c"} and min(d) >= 3, (g, d))


def addresses():
    A, B = s.ip("a"), s.ip("b")
    X = f"{s.net}.112"
    s.sh("b", f"ip addr add {X}/24 dev eth0")
    s.edit_server(I["b"], extraIPs=X)
    ex = lambda ip: [{"nodeId": I["b"], "chainType": 3, "protocol": "tls", "strategy": "round", "connectIp": ip}]
    t = s.mk_tunnel("cip", [I["a"]], ex(X))
    r = s.mk_rule("cip", t, f"{T}:80")["inPort"]
    v = next(x for x in s.services("b") if x.startswith(f"tunnel_{t['id']} "))
    check("tunnels: 连接IP is where the exit listens and the entry connects", v.split()[1].startswith(X + ":") and s.out(A, r) == "b", v)
    check("tunnels: 连接IP the server does not have is refused", s.try_tunnel("cip2", [I["a"]], ex("9.9.9.9"))[0] != 0 and not s.tunnel("cip2"))
    check(
        "tunnels: 连接IP with several exits is refused",
        s.try_tunnel("cip3", [I["a"]], [{**ex(B)[0]}, {"nodeId": I["c"], "chainType": 3, "connectIp": B}])[0] != 0,
    )
    six = f"qf{N}-v6"
    subprocess.run(
        ["docker", "network", "create", "--ipv6", "--subnet", f"25.25.{130 + N}.0/24", "--subnet", f"fd00:{30 + N}::/64", six], check=True, capture_output=True
    )
    V = {}
    for b, k in (("a", 11), ("d", 14)):
        V[b] = f"fd00:{30 + N}::{k}"
        subprocess.run(["docker", "network", "connect", "--ip", f"25.25.{130 + N}.{k}", "--ip6", V[b], six, f"qf{N}-{b}"], check=True, capture_output=True)
        s.edit_server(I[b], serverIpV6=V[b])
    s.until(lambda: s.sh("a", f"python3 -c \"import socket;s=socket.socket(10);s.settimeout(1);print(s.connect_ex(('{V['d']}',1)))\"") in ("111", "0"), 8)
    for pref, want in (("v4", s.ip("d")), ("v6", V["d"])):
        t = s.mk_tunnel("ip" + pref, [I["a"]], [I["d"]], ipPreference=pref)
        q = s.mk_rule("ip" + pref, t, f"{T}:80")["inPort"]
        port = next(x for x in s.services("d") if x.startswith(f"tunnel_{t['id']} ")).rsplit(":", 1)[1]
        s.download(f"http://{A}:{q}/drip/3", 6, "none.txt")
        check(f"tunnels: 优先IP{pref} connects over IP{pref}", lambda: want in s.peers("a", port).replace("[", "").replace("]", ""), lambda: s.peers("a", port))
    s.tag("d", 8101, "six")
    r = s.mk_rule("six", s.tunnel("pf"), f"[{V['d']}]:8101")["inPort"]
    check("rules: an IPv6 target works for TCP and UDP", lambda: s.tags(A, r, 1) == ["six"] and "tag=six" in s.udp(A, r))


def edits():
    A, B = s.ip("a"), s.ip("b")
    X = lambda n, p="tls": [{"nodeId": n, "chainType": 3, "protocol": p, "strategy": "round"}]
    t = s.mk_tunnel("ed", [I["a"]], [I["b"]])
    P = 24000
    s.mk_rule("ed", t, f"{T}:80", P)
    svc = lambda b: [x for x in s.services(b) if x.startswith(f"tunnel_{t['id']} ")]
    s.edit_tunnel("ed", outNodeId=X(I["c"]))
    check("tunnels: edit to another exit", lambda: s.out(A, P) == "c" and not svc("b"))
    s.edit_tunnel("ed", outNodeId=X(I["c"], "wss"))
    check("tunnels: edit to another protocol", lambda: s.out(A, P) == "c")
    s.edit_tunnel("ed", inNodeId=[{"nodeId": I["b"], "chainType": 1}])
    check("tunnels: edit to another entry, the rule moves with its port", lambda: s.out(B, P) == "c" and s.out(A, P, 1) == "-")
    s.edit_tunnel("ed", chainNodes=[[{"nodeId": I["a"], "chainType": 2, "protocol": "tls", "strategy": "round"}]])
    ok = s.until(lambda: s.out(B, P) == "c" and svc("a"), 5)
    s.edit_tunnel("ed", chainNodes=[])
    check("tunnels: a hop is added and removed again", ok and s.until(lambda: s.out(B, P) == "c" and not svc("a"), 5))
    s.edit_tunnel("ed", inNodeId=[{"nodeId": I[x], "chainType": 1} for x in "ba"])
    check("tunnels: two entries, the rule listens on both", lambda: s.out(B, P) == "c" and s.out(A, P) == "c")
    s.edit_tunnel("ed", name="ed2")
    check("tunnels: rename", s.rule("ed")["tunnelName"] == "ed2")
    r = s.edit_tunnel("ed2", name="pf")
    same = [x["id"] for x in s.call("tunnel/list") if x["name"] == "pf"]
    check("tunnels: KNOWN a name that is taken is refused when editing, as it is when creating", len(same) == 1, r[:2])
    if len(same) > 1:
        s.r("tunnel/update", {**next(x for x in s.call("tunnel/list") if x["id"] == max(same)), "forwardMode": "agent", "name": "ed2"})
    s.edit_tunnel("pf", inIp="relay.example.com")
    check("tunnels: KNOWN 入口IP set in the form is kept", s.tunnel("pf")["inIp"] == "relay.example.com", s.tunnel("pf")["inIp"])
    bad = {
        "no name": s.try_tunnel("", [I["a"]]),
        "taken name": s.try_tunnel("pf", [I["a"]]),
        "no entry": s.try_tunnel("x1", []),
        "same entry and exit": s.try_tunnel("x2", [I["a"]], [I["a"]]),
        "type 2 without exit": s.r("tunnel/create", {**s.tunnel_body("x3", [I["a"]]), "type": 2}),
        "unknown server": s.try_tunnel("x4", [999]),
        "realm for type 2": s.try_tunnel("x5", [I["a"]], [I["b"]], engine="realm"),
        "probe target with http://": s.try_tunnel("x6", [I["a"]], probeTargetHost="http://x"),
    }
    check(
        "tunnels: wrong input is refused with a reason",
        all(v[0] != 0 and v[1] for v in bad.values()) and not any((s.tunnel(f"x{i}") for i in range(1, 7))),
        {k: v[1] for k, v in bad.items() if v[0] == 0},
    )


def diagnosis():
    A = s.ip("a")
    t = s.mk_tunnel("dg", [I["a"], I["b"]], [I["c"]])
    r = s.mk_rule("dg", t, f"{T}:80,{T}:81", strategy="round")
    g = s.diag("tunnel", t["id"])
    check("diagnosis: tunnel with two entries", len(g) == 3 and all(x[1] for x in g), g)
    g = s.diag("forward", r["id"])
    check("diagnosis: rule finds the closed target port", [x[1] for x in g] == [True, True, True, False], g)
    import urllib.request

    q = urllib.request.Request(
        f"{s.base}/api/v1/tunnel/diagnose/stream",
        data=json.dumps({"tunnelId": t["id"]}).encode(),
        headers={"Content-Type": "application/json", "Authorization": s.token()},
    )
    L = [json.loads(x) for x in urllib.request.urlopen(q, timeout=60).read().decode().splitlines() if x.strip()]
    k = [x["type"] for x in L]
    check("diagnosis: stream sends start, every section and the end", k[0] == "start" and k.count("item") == 3 and k[-1] == "done", k)
    q = urllib.request.Request(
        f"{s.base}/api/v1/forward/diagnose/stream",
        data=json.dumps({"forwardId": r["id"]}).encode(),
        headers={"Content-Type": "application/json", "Authorization": s.token()},
    )
    k = [json.loads(x)["type"] for x in urllib.request.urlopen(q, timeout=60).read().decode().splitlines() if x.strip()]
    check("diagnosis: stream of a rule", k.count("item") == 4, k)
    t = s.mk_tunnel("dk", [I["a"]], [I["c"]], proto="kcp")
    w = s.mk_rule("dk", t, f"{T}:80")["inPort"]
    ok = s.out(A, w, 6) == "c"
    s.sh(
        "c",
        "nft add table inet fw; nft 'add chain inet fw i { type filter hook input priority 0; }'; nft add rule inet fw i ip saddr "
        + A
        + " udp dport 1024-65535 drop",
    )
    dead = s.until(lambda: s.out(A, w, 3) == "-", 25)
    g = s.diag("tunnel", t["id"])
    s.sh("c", "nft delete table inet fw")
    check("diagnosis: KNOWN a KCP tunnel whose UDP is blocked is reported", ok and dead and not g[0][1], (ok, dead, g))
    s.drop("dk")


def deletion():
    A = s.ip("a")
    t = s.mk_tunnel("del1", [I["a"]], [I["b"]])
    s.mk_rule("del1", t, f"{T}:80", 23001)
    s.mk_rule("del1b", t, f"{T}:80", 23002)
    v = s.call("tunnel/delete-preview", {"id": t["id"]})
    check("tunnels: preview before deletion names the rules", v["forwardCount"] == 2 and {x["inPort"] for x in v["sampleForwards"]} == {23001, 23002}, v)
    n = s.mk_tunnel("del2", [I["a"]], [I["c"]])
    x = s.drop("del1", action="replace")
    check("tunnels: deletion with 迁移 needs a target", x[0] != 0 and s.tunnel("del1") is not None, x)
    x = s.drop("del1", action="replace", targetTunnelId=n["id"])
    check(
        "tunnels: deletion moves the rules to the other tunnel",
        lambda: x[0] == 0 and s.out(A, 23001) == "c" and s.out(A, 23002) == "c" and s.rule("del1")["tunnelName"] == "del2",
        x,
    )
    s.drop("del2")
    left = s.out(A, 23001, 2)
    check("tunnels: KNOWN a tunnel deleted with its rules forwards nothing any more", left == "-", f"still forwards, now straight from server {left}")
    m = s.mk_tunnel("del3", [I["a"]], [I["b"]])
    x = s.try_rule("del3", m, f"{T}:80", 23002)
    check("tunnels: KNOWN the port of a deleted tunnel's rule can be used again at once", x[0] == 0, x[1])
    s.outs(A, 23002, 2)
    check("tunnels: the left-over is gone after some seconds of traffic", lambda: s.until(lambda: (s.out(A, 23001, 1), time.sleep(1))[0] == "-", 25))
    ids = [s.tunnel("del3")["id"], s.mk_tunnel("del4", [I["b"]])["id"]]
    v = s.call("tunnel/batch-delete-preview", {"ids": ids})
    x = s.r("tunnel/batch-delete-with-forwards", {"ids": ids, "action": "delete_forwards"})
    check(
        "tunnels: batch preview and batch deletion",
        v["tunnelCount"] == 2 and x[2]["successCount"] == 2 and not s.tunnel("del3") and not s.tunnel("del4"),
        (v, x),
    )


def tunnel_rest():
    A = s.ip("a")
    t = s.call("tunnel/list")
    o = [{"id": x["id"], "inx": i} for i, x in enumerate(sorted(t, key=lambda x: x["name"]))]
    s.r("tunnel/update-order", {"tunnels": o})
    check("tunnels: order is stored", [x["id"] for x in sorted(s.call("tunnel/list"), key=lambda x: x["inx"])] == [x["id"] for x in o])
    i = s.tunnel("pf")["id"]
    check(
        "tunnels: single tunnel and list for the rule form",
        s.call("tunnel/get", {"id": i})["name"] == "pf" and any(x["id"] == i for x in s.call("tunnel/user/tunnel")),
    )
    x = s.r("tunnel/batch-redeploy", {"ids": [s.tunnel("p-tls")["id"], i]})
    check(
        "tunnels: 重新下发, everything still works",
        lambda: x[2]["successCount"] == 2 and s.out(A, s.rule("pw-tls")["inPort"]) == "b" and s.out(A, 20080) == "a",
        x,
    )
    s.agent_off("a", I["a"])
    x = s.r("tunnel/batch-redeploy", {"ids": [i]})
    check("tunnels: KNOWN 重新下发 to a server that is offline does not count as done", x[2]["failCount"] == 1 or "warnings" in x[2], x[2])
    g = s.diag("tunnel", i)
    check("diagnosis: names the server that is offline", g and not g[0][1], g)
    s.agent_on("a", I["a"])


# ------------------------------------------------------------------ rules (entry u1, exit c)
def rule_input():
    U = s.ip("u1")
    t = s.mk_tunnel("u-pf", [I["u1"]])
    s.mk_tunnel("u-tun", [I["u1"]], [I["c"]])
    s.mk_rule("r1", t, f"{T}:80", 25000)
    x = s.mk_tunnel("u-exit", [I["c"]], [I["u1"]])
    px = int(next(v for v in s.services("u1") if v.startswith(f"tunnel_{x['id']} ")).rsplit(":", 1)[1])
    bad = {
        "same port": s.try_rule("b1", t, f"{T}:80", 25000),
        "port below the range": s.try_rule("b2", t, f"{T}:80", 9999),
        "port above the range": s.try_rule("b3", t, f"{T}:80", 65000),
        "port of a tunnel exit": s.try_rule("b4", t, f"{T}:80", px),
        "no name": s.try_rule("", t, f"{T}:80"),
        "no target": s.try_rule("b5", t, ""),
        "unknown tunnel": s.try_rule("b6", 999, f"{T}:80"),
    }
    check(
        "rules: wrong input is refused with a reason",
        all(v[0] != 0 and v[1] for v in bad.values()) and not any(s.rule(f"b{i}") for i in range(1, 7)),
        {k: v[1] for k, v in bad.items() if v[0] == 0},
    )


def rule_edit():
    U = s.ip("u1")
    C = s.ip("c")
    s.edit_rule("r1", inPort=25001)
    check("rules: another port, the old one is closed", lambda: s.out(U, 25001) == "u1" and s.out(U, 25000, 1) == "-")
    s.edit_rule("r1", remoteAddr=f"{T}:8002")
    ok = s.until(lambda: s.tags(U, 25001, 1) == ["two"], 5)
    s.edit_rule("r1", remoteAddr=f"{T}:80")
    check("rules: another target", ok and s.out(U, 25001) == "u1")
    s.edit_rule("r1", tunnelId=s.tunnel("u-tun")["id"])
    check("rules: move to an encrypted tunnel", lambda: s.out(U, 25001) == "c")
    t2 = s.mk_tunnel("u-c", [I["c"]])
    s.edit_rule("r1", tunnelId=t2["id"])
    check("rules: move to a tunnel with another entry, the old listener is gone", lambda: s.out(C, 25001) == "c" and s.out(U, 25001, 1) == "-")
    s.mk_rule("block", s.tunnel("u-pf"), f"{T}:80", 25001)
    x = s.edit_rule("r1", tunnelId=s.tunnel("u-pf")["id"])
    check("rules: move to a tunnel where the port is taken is refused, the rule stays as it was", x[0] != 0 and s.out(C, 25001) == "c", x)
    x = s.edit_rule("r1", tunnelId=s.tunnel("u-pf")["id"], inPort=None)
    check("rules: KNOWN move with an empty port field takes a free port", x[0] == 0, x[1])
    if x[0]:
        s.edit_rule("r1", tunnelId=s.tunnel("u-pf")["id"], inPort=25003)


def rule_control():
    U = s.ip("u1")
    t = s.tunnel("u-pf")
    L = [s.mk_rule(f"c{i}", t, f"{T}:80") for i in range(3)]
    ids = [x["id"] for x in L]
    ps = [x["inPort"] for x in L]
    u = s.mk_rule("cu", t, f"{T}:9000")
    W = lambda h=U: [s.out(h, p, 1) for p in ps]
    s.r("forward/pause", {"id": ids[0]})
    s.r("forward/pause", {"id": u["id"]})
    check("rules: pause stops TCP and UDP of this rule only", W() == ["-", "u1", "u1"] and s.udp(U, u["inPort"], tries=1, t=1) == "-", W)
    s.edit_rule("c0", name="c0")
    s.r("forward/batch-redeploy", {"ids": ids})
    s.r("tunnel/batch-redeploy", {"ids": [t["id"]]})
    check("rules: a paused rule stays paused after an edit and 重新下发", W() == ["-", "u1", "u1"], W)
    s.download(f"http://{U}:{ps[1]}/drip/6", 9, "pause.txt")
    time.sleep(1)
    s.r("forward/pause", {"id": ids[1]})
    time.sleep(7.5)
    n = int(open(f"{s.dir}/pause.txt").read() or 0)
    check("rules: KNOWN pausing a rule ends the connections that are open", n < 3000000, f"{n} of 3000000 bytes still came")
    s.r("forward/batch-resume", {"ids": ids})
    s.r("forward/resume", {"id": u["id"]})
    check("rules: resume and batch resume", lambda: W() == ["u1"] * 3 and s.udp(U, u["inPort"]) == "ping")
    x = s.r("forward/batch-pause", {"ids": ids + [99999]})
    check(
        "rules: batch pause, the unknown one is named",
        x[2]["successCount"] == 3 and x[2]["failCount"] == 1 and x[2]["failures"][0]["id"] == 99999 and W() == ["-"] * 3,
        x,
    )
    s.r("forward/batch-resume", {"ids": ids})
    x = s.r("forward/batch-change-tunnel", {"forwardIds": ids, "targetTunnelId": s.tunnel("u-tun")["id"]})
    check("rules: batch change of the tunnel", lambda: x[2]["successCount"] == 3 and W() == ["c"] * 3, x)
    s.r("forward/update-order", {"forwards": [{"id": ids[2], "inx": 1}, {"id": ids[0], "inx": 2}, {"id": ids[1], "inx": 3}]})
    check("rules: order is stored", [s.rule(f"c{i}")["inx"] for i in range(3)] == [2, 3, 1])
    s.get(U, ps[0], "/size/2000000")
    f = lambda: s.rule("c0")
    check("rules: traffic is counted as it was transferred", s.until(lambda: 2000000 <= f()["outFlow"] < 2100000, 25), lambda: f()["outFlow"])
    s.r("forward/reset-flow", {"id": ids[0]})
    check("rules: 流量清零", f()["outFlow"] == 0 and f()["inFlow"] == 0)
    x = s.r("forward/batch-delete", {"ids": ids[:2]})
    check("rules: batch deletion closes the ports", x[2]["successCount"] == 2 and W()[:2] == ["-", "-"], x)
    s.r("forward/delete", {"id": ids[2]})
    check("rules: deletion closes the port", W()[2] == "-" and not s.rule("c2"))
    x = s.mk_rule("fd", t, f"{T}:80")
    s.r("forward/force-delete", {"id": x["id"]})
    check(
        "rules: 强制删除 removes it from the list, the server follows",
        not s.rule("fd") and s.until(lambda: (s.out(U, x["inPort"], 1), time.sleep(1))[0] == "-", 25),
    )
    half = s.sh(
        "client",
        f"python3 - <<'X'\nimport socket\ns=socket.create_connection(('{U}',{s.mk_rule('sink', t, f'{T}:9100')['inPort']}),5);s.settimeout(5);s.sendall(b'x'*300000);s.shutdown(1)\ntry: print(s.recv(100).decode())\nexcept Exception as e: print(e)\nX",
    )
    check("rules: KNOWN the answer still arrives when the client has finished sending", half == "300000", half or "connection closed without an answer")


def rule_proxy_protocol():
    U = s.ip("u1")
    t, t2 = s.tunnel("u-pf"), s.tunnel("u-tun")
    C = s.ip("client")
    one = f"{T}:8001"
    send = lambda p, v: s.sh("client", f"python3 /f/lines/ppsend.py {U} {p} {v}")
    for v in (1, 2):
        a = s.mk_rule(f"pp{v}", t, one, proxyProtocolSend=v, proxyProtocol=v)["inPort"]
        b = s.mk_rule(f"ppt{v}", t2, one, proxyProtocolSend=v, proxyProtocol=v)["inPort"]
        check(
            f"rules: Proxy Protocol 发送 v{v} shows the client's address, also over a tunnel",
            lambda: all(f"pp=v{v}:" in x and C in x for x in (s.get(U, a), s.get(U, b))),
            lambda: (s.get(U, a), s.get(U, b)),
        )
    r = s.mk_rule("ppr", t, one, proxyProtocolReceive=2, proxyProtocolSend=2, proxyProtocol=2)["inPort"]
    check(
        "rules: Proxy Protocol 接收 passes the original address on",
        lambda: all("203.0.113.7" in send(r, v) for v in ("v1", "v2")) and C in send(r, "none"),
        lambda: [send(r, v) for v in ("v1", "v2", "none")],
    )
    subprocess.run(["docker", "exec", "-d", f"qf{N}-target", "python3", "/f/lines/udplog.py", "9055", "/w/udp.txt"])
    s.until(lambda: s.sh("target", "ss -lunH 'sport = :9055'"), 5)
    u = s.mk_rule("ppu", t, f"{T}:9055", proxyProtocolSend=1, proxyProtocol=1)["inPort"]
    g = s.udp(U, u, "first")
    check("rules: KNOWN Proxy Protocol v1 adds no datagram of its own to UDP", g == "first", repr(g))


def rule_listen():
    U = s.ip("u1")
    X = f"{s.net}.121"
    t = s.tunnel("u-pf")
    s.sh("u1", f"ip addr add {X}/24 dev eth0")
    s.edit_server(I["u1"], extraIPs=X)
    r = s.mk_rule("li", t, f"{T}:80", 27000, inIp=X)
    check("rules: 监听IP, only this address answers", lambda: s.out(X, 27000) == "u1" and s.out(U, 27000, 1) == "-")
    x = s.edit_rule("li", inIp="")
    check("rules: 监听IP back to the default", lambda: x[0] == 0 and s.out(U, 27000) == "u1")
    x = s.edit_rule("li", inIp="9.9.9.9")
    check("rules: KNOWN an edit to an address the server does not have is reported", x[0] != 0 or (x[2] or {}).get("warnings"), x[:2])
    x = s.try_rule("li2", t, f"{T}:80", 27001, inIp="9.9.9.9")
    check("rules: KNOWN creating a rule with such an address is reported", x[0] != 0 or (x[2] or {}).get("warnings"), x)
    px = int(next(v for v in s.services("u1") if v.startswith("tunnel_")).rsplit(":", 1)[1])
    s.mk_rule("ep", t, f"{T}:80", 25500)
    x = s.edit_rule("ep", inPort=px)
    check(
        "rules: KNOWN an edit to a port the server cannot open is refused",
        x[0] != 0 or s.out(U, px, 1) == "u1",
        lambda: (
            x[1],
            "panel shows",
            s.rule("ep")["inPort"],
            "server listens on",
            [v.split(":")[-1] for v in s.services("u1") if v.startswith(f"{s.rule('ep')['id']}_")][:1],
        ),
    )
    [s.r("forward/delete", {"id": s.rule(n)["id"]}) for n in ("ep", "li") if s.rule(n)]
    two = s.mk_tunnel("u-two", [I["u1"], I["c"]])
    check("rules: 监听IP with two entries is refused", s.try_rule("li3", two, f"{T}:80", inIp=X)[0] != 0)


def rule_offline():
    U = s.ip("u1")
    t = s.tunnel("u-pf")
    a = s.mk_rule("of1", t, f"{T}:80")["inPort"]
    b = s.mk_rule("of2", t, f"{T}:80")
    s.agent_off("u1", I["u1"])
    x = s.r("forward/pause", {"id": b["id"]})
    check("rules: pausing while the server is offline is refused", x[0] != 0 and s.rule("of2")["status"] == 1, x)
    y = s.try_rule("of3", t, f"{T}:80")
    d = s.r("forward/delete", {"id": s.rule("of1")["id"]})
    check("rules: KNOWN a new rule for a server that is offline says that it does not work yet", y[0] != 0 or (y[2] or {}).get("warnings"), y)
    check("tunnels: a new tunnel with an offline server is refused", s.try_tunnel("of", [I["u1"]])[0] != 0)
    s.agent_on("u1", I["u1"])
    check("rules: made while offline, works when the server is back", s.until(lambda: s.out(U, s.rule("of3")["inPort"], 1) == "u1", 100))
    check("rules: deleted while offline, gone when the server is back", s.until(lambda: s.out(U, a, 1) == "-", 60), d)


# ------------------------------------------------------------------ relay lines and realm (r1 front, r2 IX, r3 landing server)
R = {}


def relay_lines():
    check("relays: Xray is installed on the landing server", s.kernel(I["r3"])[0])
    n = R["n"] = s.mk_node("land", I["r3"])["id"]
    R["tok"] = s.mk_sub("relay-user", [n])
    s.mk_tunnel("f-pf", [I["r1"]])
    s.mk_tunnel("f-tun", [I["r1"]], [I["r3"]])
    s.mk_tunnel("f-ix", [I["r1"]], [I["r2"]], proto="tcp")
    for t in ("f-pf", "f-tun", "f-ix"):
        x = s.mk_relay(n, t, "L-" + t)
        assert x[0] == 0, x
    u = s.use(R["tok"])
    check(
        "relays: client uses the node directly and over port forward, tunnel to the node and 前置 → IX → 落地",
        len(u) == 4 and all(v[2] == "r3" for v in u.values()) and [u[f"L-{x}"][0] for x in ("f-pf", "f-tun", "f-ix")] == ["r1"] * 3 and u["land"][0] == "r3",
        u,
    )
    check(
        "relays: target is 127.0.0.1 when the tunnel ends on the node's server",
        s.relay("L-f-tun")["remoteAddr"].startswith("127.0.0.1:") and s.relay("L-f-ix")["remoteAddr"].startswith(s.ip("r3")),
    )


def relay_edit():
    n, tok = R["n"], R["tok"]
    i = s.relay("L-f-pf")["id"]
    s.r("inbound/relay/update", {"id": i, "name": "国内前置", "shareHost": "server-r1"})
    u = s.use(tok, "国内前置")
    check("relays: name and 订阅地址 reach the client", u.get("国内前置", ("",))[2] == "r3" and u["国内前置"][0] == "server-r1", u)
    check("relays: the landing server as 订阅地址 is refused", s.r("inbound/relay/update", {"id": i, "name": "国内前置", "shareHost": s.ip("r3")})[0] != 0)
    s.r("inbound/relay/update", {"id": i, "name": "L-f-pf", "shareHost": ""})
    x = s.r("inbound/relay/create", {"inboundId": n, "tunnelId": s.tunnel("f-pf")["id"], "inPort": 40404, "name": "fixed"})
    y = s.r("inbound/relay/create", {"inboundId": n, "tunnelId": s.tunnel("f-pf")["id"], "inPort": 40404, "name": "fixed2"})
    check("relays: fixed entry port, taken port refused", x[0] == 0 and s.relay("fixed")["entries"][0]["Port"] == 40404 and y[0] != 0, (x, y))
    s.r("inbound/relay/delete", {"id": s.relay("fixed")["id"]})
    check("relays: deletion removes the line, the rule and the port", lambda: not s.relay("fixed") and not s.rule("fixed") and not s.open(s.ip("r1"), 40404, 1))
    s.mk_tunnel("f-two", [I["r1"], I["r2"]])
    s.mk_relay(n, "f-two", "two")
    u = s.use(tok, "two")
    check("relays: two entries give two lines", {k: v[0] for k, v in u.items()} == {"two 1": "r1", "two 2": "r2"} and all(v[2] == "r3" for v in u.values()), u)
    s.r("inbound/relay/delete", {"id": s.relay("two")["id"]})


def relay_latency():
    s.r("config/update", {"latency_targets": json.dumps([{"name": "point", "host": T, "port": 80, "enabled": True}])})
    s.until(lambda: any(p["name"] == "point" for v in s.r("inbound/relay/probe", {"ids": []})[2].values() for p in v["points"]), 20)
    g = s.r("inbound/relay/probe", {"ids": []})[2]
    ix = g[str(s.relay("L-f-ix")["id"])]
    check(
        "relays: latency per line with every section and the test point",
        all(v["ok"] for v in g.values())
        and [(h["from"], h["to"]) for h in ix["hops"]] == [("server-r1", "server-r2"), ("server-r2", "land")]
        and ix["points"][0]["name"] == "point",
        ix,
    )
    s.cut("r2", s.ip("r3"))
    s.r("inbound/relay/probe", {"ids": []})
    x = s.relay("L-f-ix")
    s.uncut("r2")
    check("relays: a broken section is shown with its place", x["state"] == "unreachable" and "land" in x.get("stateDetail", ""), x.get("state"))
    s.r("inbound/relay/probe", {"ids": []})
    check("relays: and as fine again afterwards", s.relay("L-f-ix")["state"] == "ok")


def relay_protect():
    n, tok = R["n"], R["tok"]
    C = s.ip("r3")
    p = s.node(n)["port"]
    s.edit_node(n, relayOnly=True, relayWhitelist=True)
    u = s.use(tok)
    check(
        "relays: 仅中转 and allow list: only the lines are in the subscription and work",
        set(u) == {"L-f-pf", "L-f-tun", "L-f-ix"} and all(v[2] == "r3" for v in u.values()),
        u,
    )
    check("relays: allow list lets only the relay servers in", not s.open(C, p, 1) and s.open(C, p, 1, "r1") and s.open(C, p, 1, "r2"))
    s.edit_node(n, whitelistExtra=s.ip("client"))
    ok = s.open(C, p, 1)
    x = s.edit_node(n, whitelistExtra="hello")
    s.edit_node(n, whitelistExtra="")
    check("relays: extra address in the allow list, nonsense refused", ok and x[0] != 0 and not s.open(C, p, 1), (ok, x[:2]))
    s.r("inbound/relay/delete", {"id": s.relay("L-f-ix")["id"]})
    check("relays: the allow list follows a deleted and a new line", lambda: not s.open(C, p, 1, "r2"))
    s.mk_relay(n, "f-ix", "L-f-ix")
    check("relays: ... new line is let in", lambda: s.open(C, p, 1, "r2"))
    s.edit_node(n, relayWhitelist=False, relayOnly=False)
    s.edit_node(n, acceptProxyProtocol=True)
    u = s.use(tok)
    k = next(x["id"] for x in s.call("kernel/list") if x["nodeId"] == I["r3"] and x["kernelType"] == "xray")
    log = " ".join(s.call("kernel/logs", {"id": k})["logs"][-6:])
    check(
        "relays: 获取真实客户端 IP: lines work, the node's log shows the client",
        s.node(n)["relayOnly"] and len(u) == 3 and all(v[2] == "r3" for v in u.values()) and f"from {s.ip('client')}" in log,
        (u, log[-200:]),
    )
    s.edit_node(n, acceptProxyProtocol=False, relayOnly=False)
    pre = s.mk_sub("prefer", [n], lines="prefer_relay")
    a = s.use(pre)
    L = [x["forwardId"] for x in s.call("inbound/relay/list", {"inboundId": n})]
    s.r("forward/batch-pause", {"ids": L})
    st = {x["state"] for x in s.call("inbound/relay/list", {"inboundId": n})}
    b = s.use(pre)
    s.r("forward/batch-resume", {"ids": L})
    check(
        "relays: 有中转优先显示中转, direct again when all lines are paused",
        "land" not in a and len(a) == 3 and set(b) == {"land"} and st == {"paused"},
        (a, b, st),
    )
    s.edit_node(n, listen="127.0.0.1")
    x, y = s.mk_relay(n, "f-pf", "lo1"), s.mk_relay(n, "f-tun", "lo2")
    u = s.use(tok)
    check(
        "relays: a node on 127.0.0.1 is reached only over a tunnel that ends there",
        x[0] != 0 and y[0] == 0 and "land" not in u and u.get("lo2", ("", "", ""))[2] == "r3",
        (x[:2], y[:2], u),
    )
    s.edit_node(n, listen="::")
    s.r("inbound/relay/delete", {"id": s.relay("lo2")["id"]})


def relay_moves():
    n, tok = R["n"], R["tok"]
    s.edit_node(n, port=33333)
    u = s.use(tok)
    check("relays: the lines follow a new port of the node", all(v[2] == "r3" for v in u.values()) and u["land"][1] == 33333, u)
    s.agent_off("r1", I["r1"])
    st = s.relay("L-f-pf")["state"]
    s.edit_node(n, port=33444)
    u = s.use(tok)
    s.agent_on("r1", I["r1"])
    check("relays: entry server away: lines are shown as offline", st == "offline" and u["L-f-pf"][2].startswith("failed") and u["land"][2] == "r3", (st, u))
    check(
        "relays: entry server back: lines work and know the node's new port",
        s.until(lambda: all(v[2] == "r3" for v in s.use(tok).values()), 100),
        lambda: s.use(tok),
    )
    link = next(x["uri"] for x in s.call("inbound/share", {"id": n}) if x["kind"] == "direct").split("#")[0] + "#imported"
    s.r("inbound/import", {"links": link, "relayOnly": False, "tags": []})
    m = next(x for x in s.call("inbound/list") if x["name"] == "imported")
    s.mk_relay(m["id"], "f-pf", "to-imported")
    u = s.use(s.mk_sub("imp", [m["id"]]))
    check("relays: a line in front of an imported node", u.get("to-imported", ("", "", ""))[2] == "r3", u)
    p = s.relay("to-imported")["entries"][0]["Port"]
    s.r("inbound/delete", {"id": m["id"]})
    check(
        "relays: deleting the node removes its line, rule and port",
        lambda: not s.relay("to-imported") and not s.rule("to-imported") and not s.open(s.ip("r1"), p, 1),
    )
    s.drop("f-ix")
    check("relays: KNOWN deleting the tunnel removes its lines", not s.relay("L-f-ix"), (s.relay("L-f-ix") or {}).get("state"))


def singbox():
    ok, x = s.kernel(I["r3"], "singbox")
    if not ok:
        return skip("relays: sing-box nodes", f"sing-box could not be installed (download): {x[1]}")
    s.sh("r3", "cp $(find /etc/qingzhou-agent/kernels/singbox -name sing-box -type f | head -1) /w/sing-box")
    tls = {"type": "tls", "sni": "node.example.test", "certMode": "self"}
    ids = [
        s.mk_node(a, I["r3"], kernelType="singbox", protocol=b, transport={"type": c}, security=d)["id"]
        for a, b, c, d in (
            ("hy2", "hysteria2", "quic", tls),
            ("tuic", "tuic", "quic", tls),
            ("anytls", "anytls", "tcp", tls),
            ("ss", "shadowsocks", "tcp", {"type": "none"}),
        )
    ]
    for i, a in zip(ids, ("hy2", "tuic", "anytls", "ss")):
        s.mk_relay(i, "f-pf", a + " pf")
        s.mk_relay(i, "f-tun", a + " tun")
    u = s.use(s.mk_sub("sb", ids), client="sbclient.py")
    check("relays: Hysteria2, TUIC, AnyTLS and Shadowsocks of sing-box, direct and over lines", len(u) == 12 and all(v[2] == "r3" for v in u.values()), u)


def realm():
    B = s.ip("r2")
    t = s.mk_tunnel("rl", [I["r2"]], engine="realm")
    x = s.try_rule("rl1", t, f"{T}:80", 28000)
    if x[0]:
        return skip("realm", f"realm could not be installed (download): {x[1]}")
    check("realm: installed by the panel, carries TCP", s.until(lambda: s.out(B, 28000, 2) == "r2", 30))
    s.mk_rule("rlu", t, f"{T}:9000", 28001)
    check("realm: carries UDP", lambda: s.udp(B, 28001) == "ping")
    addr = ",".join(f"{T}:{p}" for p in (8001, 8002, 8003))
    P = {st: s.mk_rule("rl-" + st, t, addr, 28010 + i, strategy=st)["inPort"] for i, st in enumerate(("round", "hash"))}
    g = {st: s.tags(B, p, 9) for st, p in P.items()}
    check("realm: 轮询 and 哈希", set(g["round"]) == {"one", "two", "three"} and len(set(g["hash"])) == 1 and "none" not in g["hash"], g)
    down = s.mk_rule("rl-down", t, f"{T}:8001,{T}:8999", 28015, strategy="round")["inPort"]
    check("realm: a target that is down is left out after a while", s.until(lambda: "none" not in s.tags(B, down, 6), 45), lambda: s.tags(B, down, 6))
    q = s.mk_rule("rlp", t, f"{T}:8001", 28020, proxyProtocolSend=2, proxyProtocol=2)["inPort"]
    check("realm: Proxy Protocol shows the client's address", lambda: s.ip("client") in s.get(B, q), lambda: s.get(B, q))
    i = s.rule("rl1")["id"]
    s.r("forward/pause", {"id": i})
    ok = s.out(B, 28000, 1) == "-"
    s.r("forward/resume", {"id": i})
    check("realm: pause and resume", ok and s.until(lambda: s.out(B, 28000, 1) == "r2", 8))
    s.sh("r2", "nohup python3 -c \"import socket,time;s=socket.socket(10);s.bind(('::',28050));s.listen();time.sleep(300)\" >/dev/null 2>&1 &")
    s.until(lambda: s.sh("r2", "ss -lntH 'sport = :28050'"), 5)
    x = s.try_rule("rl-taken", t, f"{T}:80", 28050)
    check("realm: KNOWN a port another program uses is reported", x[0] != 0 or (x[2] or {}).get("warnings"), x[:2])
    check("realm: traffic is counted", counted("rl1", B, 28000), lambda: s.rule("rl1")["outFlow"])
    s.edit_tunnel("rl", engine="")
    a = s.until(lambda: s.out(B, 28000, 1) == "r2", 8) and any(":28000" in x for x in s.services("r2"))
    s.edit_tunnel("rl", engine="realm")
    check(
        "realm: change to 面板转发 and back, the rules go on working",
        a and s.until(lambda: s.out(B, 28000, 1) == "r2" and not any(":28000" in x for x in s.services("r2")), 10),
    )
    s.until(lambda: "n" in R, 60 if not ONLY or "relays" in ONLY else 1)
    if "n" not in R:
        return
    s.mk_relay(R["n"], "rl", "over-realm")
    u = s.use(R["tok"], "over-realm")
    check("realm: relay line over realm", u.get("over-realm", ("", "", ""))[2] == "r3", u)
    s.drop("rl")
    check("realm: deletion of the tunnel stops it", lambda: s.out(B, 28000, 1) == "-")


# ------------------------------------------------------------------ quality, best exit, who may do what
def quality():
    snap = lambda n: next((x for x in s.monitor("tunnels/quality")["data"] if x["tunnelId"] == s.tunnel(n)["id"]), None)
    Rr = s.ip("r3")
    t = s.mk_tunnel("best", [I["r3"]], [I["q1"], I["c"]], strategy="best")
    p = s.mk_rule("best", t, f"{T}:80")["inPort"]
    s.sh("q1", "tc qdisc add dev eth0 root netem delay 60ms")
    check("quality: measured for the tunnel", s.until(lambda: snap("best") and snap("best")["success"], 25), lambda: snap("best"))
    seen = set()
    end = time.time() + 9
    while time.time() < end:
        seen.add(snap("best")["timestamp"])
        time.sleep(0.3)
    check("quality: follows the interval of 2 seconds", 3 <= len(seen) <= 6, len(seen))
    check(
        "quality: impossible intervals are refused",
        all(s.r("config/update", {"monitor_tunnel_quality_interval_sec": v})[0] != 0 for v in ("0", "-1", "abc", "99999"))
        and s.call("config/list")["monitor_tunnel_quality_interval_sec"] == "2",
    )
    check("quality: 最优 changes to the faster exit", s.until(lambda: s.out(Rr, p) == "c", 75), lambda: s.tunnel("best").get("bestExitState"))
    i = t["id"]
    now = int(time.time() * 1000)
    h = s.monitor(f"tunnels/{i}/quality?start={now - 3600000}&end={now + 60000}")["data"]
    check("quality: history for the chart", h and h[-1]["success"] == 1, h[-1:])
    s.get(Rr, p, "/size/1000000")
    check(
        "quality: traffic history of the tunnel",
        s.until(lambda: sum(x["bytesOut"] for x in s.monitor(f"tunnels/{i}/metrics?start={now - 3600000}&end={now + 600000}")["data"] or []) >= 1000000, 90),
    )
    check("quality: list of the tunnels", any(x["name"] == "best" for x in s.monitor("tunnels")["data"]))
    s.sh("q1", "tc qdisc del dev eth0 root")


def access():
    E = json.load(open(ROOT + "/common/endpoints.json"))["lines"]
    pw = secrets.token_urlsafe(10) + "a1"
    s.r("member/create", {"username": "mia", "password": pw, "roleId": 2, "subscriptionIds": []})
    s.remember("mia", pw)
    bad = []
    import urllib.request, urllib.error

    def code(p, tok):
        if not p.startswith("monitor/"):
            return s.raw(p, {}, tok)["code"]
        try:
            return json.loads(
                urllib.request.urlopen(
                    urllib.request.Request(f"{s.base}/api/v1/{p}" + ("1/quality" if p.endswith("/") else ""), headers={"Authorization": tok} if tok else {})
                ).read()
            )["code"]
        except urllib.error.HTTPError as e:
            return e.code

    todo = [e.replace("/api/v1/", "") for e in E]
    todo = [p for p in todo if not p.startswith("federation/") or "share/" in p or "node/import" in p]
    for p in todo:
        a, b = code(p, s.token("mia")), code(p, "")
        if a != 403 or b != 401:
            bad.append((p, a, b))
    check(f"access: a member and a stranger are refused at all {len(todo)} functions of this area", not bad, bad[:5])


def quality_off():
    snap = lambda: max(x["timestamp"] for x in s.monitor("tunnels/quality")["data"])
    s.r("config/update", {"monitor_tunnel_quality_enabled": "false"})
    time.sleep(2.5)
    a = snap()
    time.sleep(5)
    ok = snap() == a
    s.r("config/update", {"monitor_tunnel_quality_enabled": "true"})
    check("quality: switched off nothing is measured, switched on it goes on", ok and s.until(lambda: snap() > a, 10), ok)


# ------------------------------------------------------------------ sharing (panel 1 shares s1 and c, panel 2 has server e)
S = {}


def share_import():
    q = S["q"] = s.second_panel()
    q.r("config/update", {"monitor_tunnel_quality_enabled": "false"})
    S["e"] = q.server("e")
    base = {
        "name": "sh",
        "nodeId": I["s1"],
        "maxBandwidth": 0,
        "expiryTime": 0,
        "portRangeStart": 20000,
        "portRangeEnd": 20009,
        "allowedDomains": "",
        "allowedIps": "",
    }
    url = f"http://{s.ip('panel')}:6365"
    bad = [
        s.r("federation/share/create", {**base, **k})
        for k in ({"name": ""}, {"nodeId": 999}, {"portRangeStart": 30000}, {"allowedIps": "hello"}, {"maxBandwidth": -1})
    ]
    check("sharing: wrong input is refused", all(x[0] != 0 for x in bad), bad)
    s.r("federation/share/create", base)
    s.r("federation/share/create", {**base, "name": "sh2", "nodeId": I["c"], "portRangeStart": 21000, "portRangeEnd": 21009})
    L = {x["name"]: x for x in s.call("federation/share/list")}
    check(
        "sharing: wrong token and internal address are refused",
        q.r("federation/node/import", {"remoteUrl": url, "token": "x" * 64})[0] != 0
        and q.r("federation/node/import", {"remoteUrl": "http://127.0.0.1:6365", "token": L["sh"]["token"]})[0] != 0,
    )
    for n in ("sh", "sh2"):
        x = q.r("federation/node/import", {"remoteUrl": url, "token": L[n]["token"]})
        assert x[0] == 0, x
    rem = [x for x in q.call("node/list") if x.get("isRemote")]
    S.update({"s1": next(x["id"] for x in rem if x["serverIp"] == s.ip("s1")), "c": next(x["id"] for x in rem if x["serverIp"] == s.ip("c"))})
    check(
        "sharing: imported servers are listed as online with their ports",
        all(x["status"] == 1 for x in rem) and {x["port"] for x in rem} == {"20000-20009", "21000-21009"},
        rem,
    )
    q.r("federation/node/import", {"remoteUrl": url, "token": L["sh"]["token"]})
    two = [x["id"] for x in q.call("node/list") if x.get("isRemote") and x["serverIp"] == s.ip("s1")]
    check("sharing: KNOWN the same share is not imported twice", len(two) == 1, two)
    for i in two:
        if i != S["s1"]:
            q.r("node/delete", {"id": i})
    check(
        "sharing: a shared server gets no nodes",
        q.r(
            "inbound/create",
            {
                "nodeId": S["s1"],
                "name": "x",
                "kernelType": "xray",
                "protocol": "vless",
                "port": 0,
                "listen": "::",
                "transport": {"type": "tcp"},
                "security": {"type": "none"},
                "settings": {},
            },
        )[0]
        != 0,
    )


share = lambda n="sh": next(x for x in s.call("federation/share/list") if x["name"] == n)


def share_edit(**k):
    v = share()
    return s.r(
        "federation/share/update",
        {**{x: v[x] for x in ("id", "name", "maxBandwidth", "expiryTime", "portRangeStart", "portRangeEnd", "allowedDomains", "allowedIps")}, **k},
    )


def lines():
    q = S["q"]
    return {n: q.out(s.ip(h), S["ports"][n], 3) for n, h in (("exit", "e"), ("entry", "s1"), ("entry2", "s1"), ("hop", "e"))}


GOOD = {"exit": "s1", "entry": "s1", "entry2": "e", "hop": "c"}


def share_use():
    q = S["q"]
    e = S["e"]
    q.mk_tunnel("exit", [e], [S["s1"]])
    q.mk_tunnel("entry", [S["s1"]])
    q.mk_tunnel("entry2", [S["s1"]], [e])
    q.mk_tunnel("hop", [e], [S["c"]], [[S["s1"]]])
    S["ports"] = {n: q.mk_rule(n, q.tunnel(n), f"{T}:80")["inPort"] for n in GOOD}
    g = lines()
    check("sharing: shared server as exit, as entry and as hop, two shares in one chain", g == GOOD, g)
    u = q.mk_rule("exit-u", q.tunnel("exit"), f"{T}:9000")["inPort"]
    check("sharing: UDP over the shared exit", lambda: q.udp(s.ip("e"), u) == "ping")
    check(
        "sharing: diagnosis reaches over both panels",
        all(x[1] for x in q.diag("tunnel", q.tunnel("hop")["id"])),
        lambda: q.diag("tunnel", q.tunnel("hop")["id"]),
    )
    check("sharing: a port outside the shared range is refused", q.try_rule("x", q.tunnel("entry"), f"{T}:80", 30000)[0] != 0)
    a = set(share()["usedPorts"])
    b = set(next(x for x in q.call("federation/share/remote-usage/list") if x["nodeId"] == S["s1"])["usedPorts"])
    check("sharing: both sides list the same used ports", a == b and len(a) == 4, (a, b))
    i = q.rule("entry")["id"]
    q.r("forward/pause", {"id": i})
    ok = q.out(s.ip("s1"), S["ports"]["entry"], 1) == "-"
    q.r("forward/resume", {"id": i})
    check("sharing: pause and resume on the shared server", ok and q.until(lambda: q.out(s.ip("s1"), S["ports"]["entry"], 1) == "s1", 5))


def share_limits():
    q = S["q"]
    s1 = s.ip("s1")
    q.get(s1, S["ports"]["entry"], "/size/3000000", 15)
    check("sharing: traffic counts for the share", s.until(lambda: 3000000 <= share()["currentFlow"] < 3400000, 25), lambda: share()["currentFlow"])
    check(
        "sharing: the rule on the other panel shows its traffic",
        q.until(lambda: 3000000 <= q.rule("entry")["outFlow"] < 3400000, 45),
        lambda: q.rule("entry")["outFlow"],
    )
    x = share_edit(allowedIps="9.9.9.9")
    v = q.server_row(S["s1"])
    y = q.try_rule("ip", q.tunnel("entry"), f"{T}:80")
    share_edit(allowedIps=f"{s.ip('panel2')}, 10.0.0.0/8")
    z = q.server_row(S["s1"])
    share_edit(allowedIps="")
    check(
        "sharing: address list keeps a foreign panel out and lets the right one in",
        x[0] == 0 and v["status"] == 0 and y[0] != 0 and z["status"] == 1,
        (v["status"], y[:2], z["status"]),
    )
    share_edit(allowedDomains="panel.example.com")
    a = q.server_row(S["s1"])["status"]
    q.r("config/update", {"panel_domain": "panel.example.com"})
    b = q.server_row(S["s1"])["status"]
    share_edit(allowedDomains="")
    check("sharing: domain list", (a, b) == (0, 1), (a, b))
    share_edit(portRangeEnd=20030)
    q.call("federation/share/remote-usage/list")
    more = [q.try_rule(f"more{i}", q.tunnel("entry"), f"{T}:80") for i in range(8)]
    check("sharing: KNOWN a larger port range is used for automatic ports", all(x[0] == 0 for x in more), [x[1] for x in more if x[0]][:1])
    for i in range(8):
        if q.rule(f"more{i}"):
            q.r("forward/delete", {"id": q.rule(f"more{i}")["id"]})
    share_edit(maxBandwidth=share()["currentFlow"] + 500000)
    q.get(s1, S["ports"]["entry"], "/size/1000000", 15)
    check("sharing: all lines stop when the traffic is used up", s.until(lambda: set(lines().values()) == {"-"}, 25), lines)
    check(
        "sharing: the other panel sees why",
        any(w in str(q.server_row(S["s1"]).get("syncError")) for w in ("over quota", "用完")),
        lambda: q.server_row(S["s1"]).get("syncError"),
    )
    s.r("federation/share/reset-flow", {"id": share()["id"]})
    check("sharing: reset sets the traffic to zero", share()["currentFlow"] == 0)
    check("sharing: KNOWN the lines work again after the reset", q.until(lambda: lines() == GOOD, 90), lines)
    q.r("tunnel/batch-redeploy", {"ids": [q.tunnel(n)["id"] for n in GOOD]})
    check("sharing: ... they do after 重新下发 on the other panel", q.until(lambda: lines() == GOOD, 10), lines)
    share_edit(maxBandwidth=0, expiryTime=int(time.time() * 1000) - 1000)
    check("sharing: KNOWN an expired share forwards nothing any more", s.until(lambda: set(lines().values()) == {"-"}, 70), lines)
    check("sharing: expired, new rules are refused", q.try_rule("late", q.tunnel("entry"), f"{T}:80")[0] != 0)
    share_edit(expiryTime=0)
    q.r("tunnel/batch-redeploy", {"ids": [q.tunnel(n)["id"] for n in GOOD]})


def share_end():
    q = S["q"]
    s1 = s.ip("s1")
    r = q.mk_rule("gone", q.tunnel("entry"), f"{T}:80")
    q.r("forward/delete", {"id": r["id"]})
    check("sharing: a deleted rule frees the port of the shared server", lambda: r["inPort"] not in share()["usedPorts"] and q.out(s1, r["inPort"], 1) == "-")
    p = S["ports"]["exit"]
    n = len(share()["usedPorts"])
    q.drop("exit")
    check("sharing: a deleted tunnel frees its exit port", lambda: len(share()["usedPorts"]) == n - 1)
    q.drop("entry")
    k = S["ports"]["entry"]
    check(
        "sharing: KNOWN a tunnel deleted with its rule stops on the shared server",
        q.until(lambda: q.out(s1, k, 1) == "-", 8) and k not in share()["usedPorts"],
        f'still forwards, ports {share()["usedPorts"]}',
    )
    x = s.r("federation/share/delete", {"id": share()["id"]})
    check(
        "sharing: deletion of the share stops all lines and frees the server",
        lambda: x[0] == 0
        and q.out(s1, k, 1) == "-"
        and q.out(s1, S["ports"]["entry2"], 1) == "-"
        and not [v for v in s.services("s1") if "peer-share" in v or "fed_" in v],
        lambda: (x, s.services("s1")),
    )
    v = q.server_row(S["s1"])
    check(
        "sharing: the other panel shows that the share is gone",
        v["status"] == 0 and any(w in str(v.get("syncError")) for w in ("provider_share_deleted", "删除", "不存在")),
        v.get("syncError"),
    )
    check(
        "sharing: the other panel can remove what is left", q.drop("entry2")[0] == 0 and q.drop("hop")[0] == 0 and q.r("node/delete", {"id": S["s1"]})[0] == 0
    )


# ------------------------------------------------------------------ nftables server (n1, no agent, SSH)
def nft():
    C = s.ip("n1")
    pw = secrets.token_urlsafe(9)
    subprocess.run(["docker", "exec", "-d", f"qf{N}-n1", "/f/.work/bin/sshd", "22", pw])
    s.until(lambda: s.sh("n1", "ss -lntH 'sport = :22'"), 5)
    cfg = lambda p: {"host": C, "port": 22, "username": "root", "authType": "password", "password": p, "sudoMode": "none"}
    body = {
        "name": "server-n1",
        "serverIp": C,
        "serverIpV4": C,
        "serverIpV6": "",
        "port": "10000-60000",
        "forwardMode": "nftables",
        "tcpListenAddr": "[::]",
        "udpListenAddr": "[::]",
    }
    ports = lambda: set(re.findall(r"tcp dport (\d+) counter packets \d+ bytes \d+ dnat", s.sh("n1", "nft list table inet qingzhou")))
    s.r("node/create", {**body, "sshConfig": cfg("wrong")})
    i = next(x["id"] for x in s.call("node/list") if x["name"] == "server-n1")
    a = s.r("node/nftables/test", {"nodeId": i})
    b = s.try_tunnel("n-bad", [i])
    check("nftables: wrong password: test fails and no tunnel can be made", a[0] != 0 and b[0] != 0, (a[:2], b[:2]))
    s.edit_server(i, sshConfig=cfg(pw))
    a = s.r("node/nftables/test", {"nodeId": i})
    check("nftables: test over SSH", a[0] == 0, a)
    t = s.mk_tunnel("n", [i])
    w = s.mk_rule("n-web", t, f"{T}:80", 30080)
    u = s.mk_rule("n-udp", t, f"{T}:9000", 30081)
    check("nftables: forwards TCP and UDP without an agent", lambda: s.out(C, 30080) == "n1" and s.udp(C, 30081) == "ping")
    check(
        "nftables: several targets, names as target and realm are refused",
        s.try_rule("nb1", t, f"{T}:80,{T}:81")[0] != 0 and s.try_rule("nb2", t, "example.com:80")[0] != 0 and s.try_tunnel("nb3", [i], engine="realm")[0] != 0,
    )
    s.r("forward/pause", {"id": w["id"]})
    ok = s.out(C, 30080, 1) == "-" and s.udp(C, 30081) == "ping"
    s.r("forward/resume", {"id": w["id"]})
    check("nftables: pause and resume of one rule", ok and s.out(C, 30080) == "n1")
    f = lambda: s.rule("n-web")["outFlow"]
    early = s.mk_rule("n-early", s.mk_tunnel("n-e", [i]), f"{T}:80", 30070)["id"]
    s.get(C, 30070, "/size/1000000", 15)
    check("nftables: traffic is counted", counted("n-web", C, 30080, wait=50), f)
    check(
        "nftables: KNOWN traffic of the first seconds of a rule is counted",
        s.until(lambda: s.rule("n-early")["outFlow"] >= 1000000, 3),
        lambda: f"{s.rule('n-early')['outFlow']} of 1000000 bytes",
    )
    s.r("forward/delete", {"id": early})
    f0 = f()
    s.get(C, 30080, "/size/2000000", 15)
    S["n-x"] = s.try_rule("n-x", t, f"{T}:8001", 30082, proxyProtocolSend=2, proxyProtocol=2)
    s.mk_rule("n-y", t, f"{T}:8001", 30085)
    S["nft-flow"] = (f, f0, time.time())
    check("nftables: KNOWN Proxy Protocol, which it cannot send, is refused or works", S["n-x"][0] != 0 or "pp=v2" in s.get(C, 30082), lambda: s.get(C, 30082))
    X = f"{s.net}.122"
    s.sh("n1", f"ip addr add {X}/24 dev eth0")
    x = s.try_rule("n-li", t, f"{T}:80", 30083, inIp=X)
    check("nftables: KNOWN 监听IP is kept to or refused", x[0] != 0 or s.out(C, 30083, 1) == "-", "answers on every address")
    g = s.diag("forward", s.mk_rule("n-closed", t, f"{T}:81", 30084)["id"])
    check("nftables: KNOWN diagnosis finds the closed target port", g and not g[0][1], g)
    g = s.diag("tunnel", t["id"])
    check("nftables: KNOWN diagnosis of the tunnel does not call a working server offline", g and g[0][1], g)
    x = s.try_tunnel("n-exit", [I["c"]], [i])
    check("nftables: KNOWN such a server, which has no agent, is refused as exit", x[0] != 0, x[:2])
    ag = s.mk_tunnel("n-agent", [I["c"]])
    m = s.mk_rule("n-move", t, f"{T}:80", 30090)
    s.edit_rule("n-move", tunnelId=ag["id"])
    check(
        "nftables: KNOWN a rule that moves to another server leaves the old one",
        lambda: s.out(s.ip("c"), 30090) == "c" and "30090" not in ports() and s.out(C, 30090, 1) == "-",
        "the old server goes on forwarding",
    )
    s.r("forward/delete", {"id": s.rule("n-li")["id"]} if s.rule("n-li") else {"id": s.rule("n-closed")["id"]})
    check("nftables: deletion of a rule closes the port", lambda: s.out(C, 30083, 1) == "-" and "30083" not in ports())
    t2 = s.mk_tunnel("n2", [i])
    s.mk_rule("n2", t2, f"{T}:80", 30096)
    s.drop("n2")
    check("nftables: KNOWN a tunnel deleted with its rules forwards nothing any more", lambda: s.out(C, 30096, 1) == "-", "goes on for good")
    s.r("node/nftables/reconcile", {"nodeId": i})
    check("nftables: 重新下发 of the server puts it right", lambda: ports() <= {"30080", "30081", "30082", "30084", "30085"} and s.out(C, 30080) == "n1", ports)
    ok, x = s.kernel(I["c"])
    n = s.mk_node("n-land", I["c"])["id"]
    s.mk_relay(n, "n", "n-line")
    q = s.use(s.mk_sub("n-user", [n]), "n-line")
    check("nftables: relay line over it", q.get("n-line", ("", "", ""))[2] == "c", q)
    f, f0, _ = S["nft-flow"]
    check(
        "nftables: KNOWN traffic just before a change of the rules is counted", s.until(lambda: f() - f0 >= 2000000, 40), lambda: f"{f() - f0} of 2000000 bytes"
    )
    s.sh("n1", "nft delete table inet qingzhou; nft delete table inet qingzhou_quota")
    check(
        "nftables: KNOWN the rules come back after the server was restarted",
        s.until(lambda: s.out(C, 30080, 1) == "n1", 75),
        "nothing puts them back, the panel shows everything as fine",
    )
    s.r("node/nftables/reconcile", {"nodeId": i})
    s.sh("n1", "pkill -x sshd")
    x = s.try_rule("n-off", t, f"{T}:80", 30099)
    check("nftables: SSH out of reach: a new rule is refused", x[0] != 0 and not s.rule("n-off"), x)
    x = s.r("forward/delete", {"id": w["id"]})
    check("nftables: KNOWN SSH out of reach: a deletion that failed leaves the rule in the list", x[0] == 0 or s.rule("n-web") is not None, x[1])
    subprocess.run(["docker", "exec", "-d", f"qf{N}-n1", "/f/.work/bin/sshd", "22", pw])
    s.until(lambda: s.sh("n1", "ss -lntH 'sport = :22'"), 5)
    x = s.r("node/delete", {"id": i, "uninstall": True})
    check("nftables: a server that tunnels use is not deleted", x[0] != 0 and "使用" in x[1], x)
    [s.drop(n) for n in ("n", "n-e") if s.tunnel(n)]
    check("nftables: its rules go with the tunnels", lambda: not ports() and s.out(C, 30081, 1) == "-", ports)
    x = s.r("node/delete", {"id": i, "uninstall": True})
    check(
        "nftables: then the server is deleted and nothing is left on it",
        lambda: x[0] == 0 and "qingzhou" not in s.sh("n1", "nft list tables"),
        lambda: (x, s.sh("n1", "nft list tables")),
    )


# ------------------------------------------------------------------ the pages, in a headless Chrome with a new profile
def pages():
    if not CHROME or subprocess.run(["which", "node"], capture_output=True).returncode:
        return skip("pages", "no Chrome or node here")
    from web import Web

    D = "[role=dialog]"
    tab = lambda w, x: (w.open("/relay", 2500), w.click(x, sel="button,[role=tab]"), time.sleep(1.2))
    menu = "[role=menuitem],[role=menu] button,button"
    ex = s.mk_tunnel("w-exp", [I["c"]])
    s.mk_tunnel("w-imp", [I["c"]])
    L = [("w-one", f"{T}:80", {}), ("w-two", f"{T}:8002,{T}:8003", {"strategy": "round"}), ("w-six", "[fd00:1::5]:8101", {})]
    for k, (n, a, o) in enumerate(L):
        s.mk_rule(n, ex, a, 31001 + k, **o)
    with Web(s) as w:
        tab(w, "隧道")
        check("pages: tunnels are listed", "w-exp" in w.text())
        w.click("新建隧道")
        time.sleep(0.6)
        w.click("创建", sel=D + " button")
        check("pages: an empty tunnel form says what is missing", "请输入隧道名称" in w.text(D) and "请至少选择一个入口服务器" in w.text(D))
        w.fill("请输入隧道名称", "w-page")
        w.select("隧道转发")
        time.sleep(0.3)
        w.pick("请选择入口服务器", "server-c")
        w.pick("请选择出口服务器", "server-q1")
        w.click("创建", sel=D + " button")
        check("pages: tunnel made with the form", lambda: s.until(lambda: (s.tunnel("w-page") or {}).get("type") == 2, 5), w.toast)
        tab(w, "规则")
        w.click("新建规则")
        time.sleep(0.6)
        w.fill("请输入规则名称", "w-rule")
        w.select("w-page")
        w.fill("请输入落地地址", f"{T}:80")
        w.click("创建规则")
        ok = s.until(lambda: s.rule("w-rule"), 6)
        check("pages: rule made with the form carries traffic", lambda: ok and s.out(s.ip("c"), s.rule("w-rule")["inPort"]) == "q1", w.toast)
        tab(w, "规则")
        w.click("更多")
        time.sleep(0.4)
        w.click("导出", sel=menu)
        time.sleep(0.6)
        w.select("w-exp")
        w.click("生成导出数据")
        time.sleep(0.6)
        text = w.js("return [...document.querySelectorAll('[role=dialog] textarea')].pop()?.value") or ""
        check("pages: export has one line per rule", len(text.split("\n")) == 3 and f"{T}:80|w-one|31001" in text, text)
        s.r("forward/batch-delete", {"ids": [s.rule(n)["id"] for n, _, _ in L]})
        tab(w, "规则")
        w.click("更多")
        time.sleep(0.4)
        w.click("导入", sel=menu)
        time.sleep(0.6)
        w.select("w-imp")
        w.fill("请输入要导入的规则数据", text + "\nnonsense")
        w.click("开始导入")
        s.until(lambda: re.search(r"总计：4", w.text(D)), 12)
        g = {n: s.rule(n) for n, _, _ in L}
        check(
            "pages: import makes the rules again with their ports and reports the bad line",
            g["w-one"] and g["w-one"]["inPort"] == 31001 and g["w-two"] and "格式错误" in w.text(D),
            w.text(D)[-300:],
        )
        check("pages: KNOWN import takes the IPv6 target the export wrote", g["w-six"] is not None, "目标地址格式错误")
        check("pages: KNOWN import keeps the strategy of the rule", g["w-two"] and g["w-two"]["strategy"] == "round", g["w-two"] and g["w-two"]["strategy"])
        tab(w, "线路")
        check("pages: relay lines are listed with their state", lambda: s.until(lambda: "测延迟" in w.text() and ("land" in w.text() or "n" not in R), 8))
        tab(w, "质量")
        check(
            "pages: quality shows the tunnels with their delay",
            lambda: s.until(lambda: re.search(r"w-page\s+入口→出口", w.text()), 15),
            lambda: w.text()[240:700],
        )
        w.open("/panel-sharing", 2500)
        check("pages: 面板共享 opens", "新建分享" in w.text())
        check("pages: no script errors", not [x for x in w.log() or [] if x.startswith("error")], w.log)


# ------------------------------------------------------------------
def clean():
    for f in ("sing-box", "pause.txt", "none.txt", "udp.txt"):
        if os.path.exists(f"{s.dir}/{f}"):
            os.remove(f"{s.dir}/{f}")
    for c in subprocess.run(["docker", "ps", "-aq", "--filter", f"name=^qf{N}-"], capture_output=True, text=True).stdout.split():
        subprocess.run(["docker", "rm", "-f", "-v", c], capture_output=True)
    subprocess.run(["docker", "network", "rm", f"qf{N}-v6"], capture_output=True)
    subprocess.run([f"{ROOT}/stack.sh", "down", str(N)], capture_output=True)


def main():
    global I
    clean()
    subprocess.run([f"{ROOT}/stack.sh", "up", str(N)], check=True, capture_output=True)
    s.setup()
    more = ["d", "u1", "r1", "r2", "r3", "q1", "s1", "e", "n1"]
    ts = [threading.Thread(target=s.box, args=(b,)) for b in more]
    [t.start() for t in ts]
    [t.join() for t in ts]
    s.r("config/update", {"monitor_tunnel_quality_interval_sec": "2"})
    for b in ("a", "b", "c", "d", "u1", "r1", "r2", "r3", "q1", "s1"):
        I[b] = s.server(b)
    for p, x in ((8001, "one"), (8002, "two"), (8003, "three")):
        s.tag("target", p, x)
    print(f"---- environment {N} ready after {time.time() - T0:.0f} s: {len(I)} servers", flush=True)
    g = [
        group("tunnels", port_forward, protocols, targets, exits, chains, addresses, edits, diagnosis, deletion, tunnel_rest),
        group("rules", rule_input, rule_edit, rule_control, rule_proxy_protocol, rule_listen, rule_offline),
        group("relays", relay_lines, relay_edit, relay_latency, relay_protect, relay_moves, singbox),
        group("realm", realm),
        group("quality", quality, access, quality_off),
        group("sharing", share_import, share_use, share_limits, share_end),
        group("nftables", nft),
        group("pages", pages),
    ]
    [t.join() for t in g if t]


try:
    main()
except Exception as e:
    check("the environment comes up", False, repr(e)[:400])
finally:
    if "--keep" not in sys.argv:
        clean()
known = [x for x in FAILS if "KNOWN" in x]
print(f"\n{len(PASSES)} passed, {len(FAILS)} failed ({len(known)} of them KNOWN), {len(SKIPS)} skipped, {time.time() - T0:.0f} seconds")
[print("NEW FAILURE " + x) for x in FAILS if "KNOWN" not in x]
sys.stdout.flush()
os._exit(min(len(FAILS), 250))
