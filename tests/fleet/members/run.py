#!/usr/bin/env python3
"""run.py <n>   Sets up environment n and tries what the owner and the members do with policies, subscriptions, node groups, templates,
accounts, quotas, statistics and the open addresses. Prints PASS/FAIL, exits with the number of failures. KNOWN in the name: reported before.
KEEP=1 leaves the environment standing."""
import sys, os, subprocess

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import *
import fmtcheck, hashlib, threading

N = int(sys.argv[1])
T0 = time.time()
s = T(N)
ok = s.step
n, g, m, sub = {}, {}, {}, {}
NOW = lambda: int(time.time() * 1000)
r = lambda action="direct", out=0, **k: {"action": action, **({"outboundId": out, "action": "proxy"} if out else {}), **k}
SBUA = "SFA/1.14.0 (sing-box 1.14.11)"
SB = "/f/.work/kernels/singbox/latest/sing-box"


def refused(name, x, text=""):
    ok(name, x["code"] != 0 and text in str(x.get("msg")), "" if x["code"] != 0 and text in str(x.get("msg")) else x)


def fine(name, x):
    return ok(name, x["code"] == 0 and "未同步" not in x.get("msg", "") and "失败" not in x.get("msg", ""), "" if x["code"] == 0 else x.get("msg"))


def used(i):
    x = s.subs()[i]
    return x["uploadBytes"], x["downloadBytes"]


def account(name):
    return s.call("user/subscription/list", {}, who=name)


def servers():
    subprocess.run([ROOT + "/stack.sh", "up", str(N)], check=True, stdout=subprocess.DEVNULL)
    s.setup()
    os.makedirs(s.dir + "/www", exist_ok=True)
    s.sh("target", "/f/members/tgt.sh")
    for b, name in zip("abc", ("香港", "美国", "日本")):
        n[b] = s.add_server(b, name)
    s.sh("c", "mkdir -p /etc/qingzhou-agent/kernels/singbox/bin && cp -r /f/.work/kernels/singbox/latest /etc/qingzhou-agent/kernels/singbox/bin/latest")
    s.hosts(
        "example.test www.example.test api.example.test other.test video.example.org img12.example.com example.com ads.doubleclick.net claude.ai chatgpt.com www.site.test www.gstatic.com".split()
    )
    for b in "abc":
        s.sh(b, "grep -q raw.githubusercontent /etc/hosts || echo '185.199.108.133 raw.githubusercontent.com' >> /etc/hosts")
    for b, k in (("a", "xray"), ("b", "xray"), ("c", "singbox")):
        x = s.kernel(n[b], k)
        ok(
            f"kernel {k} on server {b}",
            x["code"] == 0 or s.until(lambda: any(q["nodeId"] == n[b] and q["status"] == "running" for q in s.call("kernel/list")), 90),
            x.get("msg") if x["code"] else "",
        )
    R = {"type": "reality", "sni": "www.site.test", "realityDest": "www.site.test:443", "fingerprint": "chrome"}
    TLS = {"type": "tls", "certMode": "self"}
    Q = {"type": "quic"}
    for key, b, name, k in (
        ("a1", "a", "香港 01", {}),
        ("a2", "a", "香港 Reality", dict(security=R, settings={"flow": "xtls-rprx-vision"})),
        ("a3", "a", "香港 Trojan", dict(protocol="trojan", security={**TLS, "sni": "tj.site.test"})),
        ("a4", "a", "香港 VMess", dict(protocol="vmess", transport={"type": "ws", "path": "/ws"}, security={**TLS, "sni": "vm.site.test"})),
        ("a5", "a", "香港 SS", dict(protocol="shadowsocks", settings={"method": "2022-blake3-aes-128-gcm"})),
        ("b1", "b", "美国 出口", dict(security=R, settings={"flow": "xtls-rprx-vision"})),
        ("c1", "c", "日本 01", {}),
        ("c2", "c", "日本 Hy2", dict(protocol="hysteria2", transport=Q, security=TLS)),
        ("c3", "c", "日本 AnyTLS", dict(protocol="anytls", security=TLS)),
        ("c4", "c", "日本 出口", dict(protocol="shadowsocks", settings={"method": "2022-blake3-aes-128-gcm"})),
    ):
        n[key] = s.inbound(n[b], name, kind="singbox" if b == "c" else "xray", **k)
    ok(
        "nodes run on all servers",
        s.synced(),
        [(k["nodeName"], k["status"], k["lastError"][:80]) for k in s.call("kernel/list") if k["status"] != "running"] or "",
    )


def accounts():
    c = lambda **k: s.call("member/create", k, ok=False)
    u = lambda **k: s.call("member/update", k, ok=False)
    refused("account: name too short", c(username="ab", password="longenough1"))
    refused("account: password too short", c(username="xavier", password="123"))
    refused("account: unknown role", c(username="xavier", password="longenough1", roleId=7))
    for x in ("alice", "bob", "carol", "dave", "erin"):
        m[x] = s.member(x)
    refused("account: name taken", c(username="alice", password="longenough1"))
    x = c(username="ALICE", password="longenough1")
    ok("KNOWN account: name that differs only in case is refused", x["code"] != 0)
    m["boss"] = s.member("boss", role=0)
    ok("second administrator may see the members", s.call("member/list", who="boss")["items"] != [])
    ok(
        "a member may not call the administration",
        all(
            s.raw(p[len("/api/v1/") :], {}, s.token("alice"))["code"] == 403
            for p in json.load(open(ROOT + "/common/endpoints.json"))["members"]
            if not p.startswith(("/s/", "/api/v1/open_api", "/api/v1/user/"))
        ),
    )
    old = s.token("dave")
    fine("switch an account off", u(id=m["dave"], enabled=False, subscriptionIds=[]))
    ok("its session ends", s.raw("user/subscription/list", {}, old)["code"] == 401)
    refused(
        "it cannot sign in", s.raw("user/login", {"username": "dave", "password": json.load(open(s.dir + "/logins.json"))["dave"], "captchaId": ""}), "停用"
    )
    refused("it gets no subscription", s.call("subscription/save", {"name": "x", "groupIds": [1], "options": {}, "assignTo": m["dave"]}, ok=False))
    fine("switch it on again", u(id=m["dave"], enabled=True, subscriptionIds=[]))
    s._tok.pop("dave", None)
    old = s.token("dave")
    fine("administrator sets a password", u(id=m["dave"], enabled=True, subscriptionIds=[], password="Dave-new-1"))
    ok("the old session ends", s.raw("user/subscription/list", {}, old)["code"] == 401)
    s.remember("dave", "Dave-new-1")
    ok("the new password works", s.token("dave") != "")
    refused("own account cannot be switched off", u(id=1, enabled=False, subscriptionIds=[]))
    ch = lambda new, cur, p1, p2: s.raw(
        "user/updatePassword", {"newUsername": new, "currentPassword": cur, "newPassword": p1, "confirmPassword": p2}, s.token("dave")
    )
    refused("member: wrong current password", ch("dave", "nope", "Dave-new-2", "Dave-new-2"))
    refused("member: name of somebody else", ch("alice", "Dave-new-1", "Dave-new-2", "Dave-new-2"))
    x = ch("ADMIN", "Dave-new-1", "Dave-new-1", "Dave-new-1")
    ok("KNOWN member cannot call himself ADMIN", x["code"] != 0)
    x["code"] == 0 and s.raw(
        "user/updatePassword",
        {"newUsername": "dave", "currentPassword": "Dave-new-1", "newPassword": "Dave-new-1", "confirmPassword": "Dave-new-1"},
        s.raw("user/login", {"username": "ADMIN", "password": "Dave-new-1", "captchaId": ""})["data"]["token"],
    )
    s._tok.pop("dave", None)
    x = ch("dave", "Dave-new-1", "Dave-new-2", "Dave-new-2")
    s.remember("dave", "Dave-new-2")
    ok("member changes the own password", x["code"] == 0 and s.token("dave") != "")


def groups():
    G = lambda **k: s.call("subscription/group/save", k, ok=False)
    refused("group without nodes", G(name="x"))
    refused("group without a name", G(name="", sourceAll=True))
    entry = [n[k] for k in ("a1", "a2", "a3", "a4", "a5", "c1", "c2", "c3")]
    g["all"] = s.group("入口", entry)
    g["a"] = s.group("香港组", [n["a1"]])
    g["c"] = s.group("日本组", [n["c1"]])
    ss = lambda name, h, p: "ss://" + base64.b64encode(f"aes-128-gcm:pw{p}".encode()).decode().rstrip("=") + f"@{h}:{p}#" + urllib.parse.quote(name)
    names = [
        ("花云|香港🇭🇰|1.0x|10", "198.51.100.1", 10),
        ("花云|香港🇭🇰|1.0x|02", "198.51.100.1", 2),
        ("花云|日本|2.0x|01", "198.51.100.2", 1),
        ("US-LA 01", "198.51.100.3", 1),
        ("剩余流量 100G", "198.51.100.9", 1),
        ("重复 香港", "198.51.100.1", 10),
        ("nowhere", "198.51.100.8", 1),
    ]
    s.put("www/sub1.txt", base64.b64encode("\n".join(ss(*x) for x in names).encode()))
    x = s.call("subscription/source/save", {"name": "机场", "url": f'http://{s.ip("target")}:8088/sub1.txt', "enabled": True}, ok=False)
    src = (x.get("data") or {}).get("source", {}).get("id")
    ok("source with 7 nodes", x["code"] == 0 and x["data"]["result"]["added"] == 7, x["msg"])

    def P(name, want, **o):
        x = s.call("subscription/group/preview", {"name": "x", "sourceIds": [src], "inboundIds": [], "options": o}, ok=False)
        got = [q["name"] for q in (x.get("data") or {}).get("items", [])]
        ok("group: " + name, got == want, "" if got == want else (got, x["msg"]))

    hk, hk2, jp, us, left, dup, no = [x[0] for x in names]
    P("text filter", [hk, hk2, dup], include="香港")
    P("regular expression", [hk2, jp], include=r"/^花云.*0[12]$/")
    P("exclude", [hk, hk2, jp, us, dup, no], exclude="剩余|过期")
    P("region", [jp], regions=["🇯🇵 日本"])
    P("region unknown", [left, no], regions=["其他"])
    P("protocol", [], protocols=["vless"])
    P("duplicates", [hk, hk2, jp, us, left, no], dedupe=True)
    P("prefix", ["机-" + us], include="US-LA", prefix="机-")
    P("flag", ["🇺🇸 " + us], include="US-LA", addFlag=True)
    P("sort 02 before 10", [jp, hk2, hk], include="花云", sort="name")
    P("rename (documentation)", ["香港🇭🇰-10", "香港🇭🇰-02", "日本-01"], include="花云", rename="/花云\\|/ => \n/\\|[0-9.]+x/ =>\n/\\|/ => -")
    P("script", ["专 " + us], script='function operator(ns){return ns.filter(n=>n.region==="🇺🇸 美国").map(n=>{n.name="专 "+n.name;return n})}')
    x = s.call("subscription/group/preview", {"name": "x", "sourceIds": [src], "options": {"script": "function operator(n){ while(true){} }"}})
    ok("group: endless script is stopped and named", "超过" in x["scriptError"] and len(x["items"]) == 7)
    refused(
        "group: broken expression", s.call("subscription/group/preview", {"name": "x", "sourceIds": [src], "options": {"include": "/(/"}}, ok=False), "正则"
    )
    x = s.call("tunnel/create", {"name": "前置", "type": 1, "inNodeId": [{"nodeId": n["b"]}], "outNodeId": [], "chainNodes": []}, ok=False)
    tid = max([q["id"] for q in s.call("tunnel/list")] or [0])
    y = s.call("inbound/relay/create", {"inboundId": n["a1"], "tunnelId": tid, "name": "香港 01 经美国"}, ok=False)
    L = lambda lines: [
        q["name"] for q in s.call("subscription/group/preview", {"name": "x", "inboundIds": [n["a1"], n["a2"]], "options": {"lines": lines}})["items"]
    ]
    ok(
        "group: relay lines come along, filter by line",
        (L(""), L("relay"), L("direct"), L("prefer_relay"))
        == (["香港 01", "香港 01 经美国", "香港 Reality"], ["香港 01 经美国"], ["香港 01", "香港 Reality"], ["香港 01 经美国", "香港 Reality"]),
        (x["msg"], y["msg"], L(""), L("relay"), L("direct"), L("prefer_relay")),
    )
    [
        s.call("inbound/relay/delete", {"id": q["id"], "force": True}, ok=False)
        for q in s.call("inbound/relay/list", {"inboundId": n["a1"]}, ok=False).get("data") or []
    ]
    ids = [x["id"] for x in s.call("subscription/group/list")["items"]]
    s.call("subscription/group/order", {"ids": ids[::-1]})
    ok("group order", [x["id"] for x in s.call("subscription/group/list")["items"]] == ids[::-1])
    s.call("subscription/group/order", {"ids": ids})


def subscriptions():
    S = lambda **k: s.call("subscription/save", {"options": {}, **k}, ok=False)
    refused("subscription without a name", S(name="", groupIds=[g["a"]]))
    refused("subscription without a group", S(name="x", groupIds=[]))
    refused("reset day 31", S(name="x", groupIds=[g["a"]], resetDay=31))
    for x in ("alice", "bob", "carol"):
        sub[x] = s.sub(x + " 主线", [g["all"]], to=m[x])
    sub["two"] = s.sub("两个组", [g["c"], g["a"]], to=m["dave"])
    ok(
        "credentials reach the servers",
        s.synced() and f'u{sub["alice"]}@' in json.dumps(s.config("a")) and f'"u{sub["alice"]}' in json.dumps(s.config("c", "singbox")),
    )
    ok("groups in their order", s.names(s.token_of(sub["two"])) == ["日本 01", "香港 01"], s.names(s.token_of(sub["two"])))
    refused("delete a group in use", s.call("subscription/group/delete", {"id": g["a"]}, ok=False), "正在使用")
    tok = s.token_of(sub["alice"])
    L = s.links(tok)
    ok("both addresses of a link", s.fetch("/s/" + tok)[1] == s.fetch("/api/v1/open_api/sub/" + tok)[1] and s.fetch("/s/" + "a" * 32)[0] == 404)
    kinds = {
        "clash-verge/v2": "clash",
        "mihomo/1.19": "clash",
        "Stash/2.5": "clash",
        SBUA: "singbox",
        "Shadowrocket/2070": "shadowrocket",
        "Loon/800": "loon",
        "Quantumult%20X/1.0": "qx",
        "Surge iOS/3000": "surge",
        "v2rayN/7": "base64",
        "curl/8": "base64",
    }
    bad = [u for u, f in kinds.items() if s.profile(tok, "", u)[1] != s.profile(tok, f, u)[1]]
    ok("format by user agent", bad == [], bad or "")
    ok("unknown format is refused", s.profile(tok, "nonsense")[0] == 400)
    for i, l in enumerate(L):
        name = urllib.parse.unquote(l.split("#")[-1]) if not l.startswith("vmess") else "香港 VMess"
        if l.split(":")[0] not in ("vless", "ss", "trojan", "vmess"):
            continue
        k = f"al{i}"
        s.dial(k, l)
        got = s.exit(k)
        ok(
            ("KNOWN " if name in ("香港 Trojan", "香港 VMess") else "") + f"general link, Xray client: {name}",
            got == ("a" if name.startswith("香港") else "c"),
            got,
        )
    s.hosts(["else.test"], ip=s.ip("b"))
    for i, own, kern in ((0, "a", "KNOWN Xray"), (5, "c", "sing-box")):
        k = f"al{i}"
        got = s.via(s.sh("client", f"curl -s -m 5 -x socks5://127.0.0.1:{s._ports[k]} --resolve else.test:80:{s.ip('target')} http://else.test/"))
        ok(f"{kern}: a request goes to the address the client asked for, whatever its host name", got == own, got)
    s.put("sb.json", s.profile(tok, "singbox", SBUA)[1])
    out = s.sh("client", "python3 /f/members/sbrun.py /w/sb.json 24000")
    res = dict(re.findall(r"NODE (.+?)\t(\S+)", out))
    ok("sing-box check", "CHECK ok" in out, out[:200] if "CHECK ok" not in out else "")
    for name in ("香港 01", "香港 Reality", "香港 Trojan", "香港 VMess", "香港 SS", "日本 01", "日本 Hy2", "日本 AnyTLS", "(own rules)"):
        ok(
            ("KNOWN " if name == "香港 VMess" else "") + f"sing-box client: {name}",
            res.get(name) == s.ip("c" if name.startswith("日本") else "a"),
            res.get(name),
        )


def formats():
    S = sub["carol"]
    tok = s.token_of(S)
    ALL = [x["key"] for x in s.call("subscription/list")["ruleGroups"]]

    def check(label, known=(), **k):
        o = s.subs()[S]["options"]
        o.update({"rules": False, "infoNodes": False, "regionGroups": False, "ruleGroups": [], "chainLandingNames": [], "chainRelayNames": [], "templates": {}})
        o.update(k)
        x = s.edit(S, options=o)
        for f, chk in fmtcheck.CHECK.items():
            c, b, h = s.profile(tok, f)
            p = chk(b.decode()) if c == 200 else [str(c)]
            ok(("KNOWN " if f in known else "") + f"{label}: {f} profile is complete", p == [], " ; ".join(p)[:160])
        s.put("p.json", s.profile(tok, "singbox", SBUA)[1])
        x = s.sh("client", SB + " check -c /w/p.json")
        ok(f"{label}: sing-box check", x == "", x[-200:])

    check("plain")
    check("client rules", ["surge"], rules=True, ruleGroups=ALL)
    check("info entries", infoNodes=True, regionGroups=True)
    s.put("www/sub2.txt", "ss://" + base64.b64encode(b"aes-128-gcm:x").decode() + "@198.51.100.7:1#" + urllib.parse.quote("# 特价 01"))
    x = s.call("subscription/source/save", {"name": "井号", "url": f'http://{s.ip("target")}:8088/sub2.txt', "enabled": True}, ok=False)
    i = s.sub("井号", [s.group("井号组", [], [x["data"]["source"]["id"]])])
    p = fmtcheck.surge(s.profile(s.token_of(i), "surge")[1].decode())
    ok("KNOWN Surge: node name that begins with #", p == [], " ; ".join(p)[:120])
    s.call("subscription/delete", {"id": i})
    o = s.subs()[S]["options"]
    o.update(regionGroups=False)
    s.edit(S, options=o, trafficLimit=5 * 1024**3, expireTime=NOW() + 86400000 * 9)
    t = s.profile(tok, "surge")[1].decode()
    first = re.search(r"^节点选择 = select, ([^,\n]+)", t, re.M)[1]
    ok("info entries show expiry and rest", "剩余 5.00GB" in s.names(tok)[1] and "到期" in s.names(tok)[0])
    ok("KNOWN Surge does not start on an info entry", not first.startswith(("⏳", "📊")), first)
    check("chained proxies", chainLandingNames=["日本 01", "日本 Hy2"], chainRelayNames=["香港 01", "香港 SS"])
    GX = s.group("链式", [n[k] for k in ("a1", "c1", "b1")])
    o = s.subs()[S]["options"]
    o.update(infoNodes=False, chainLandingNames=["美国 出口"], chainRelayNames=["香港 01", "日本 01"])
    s.edit(S, options=o, groupIds=[GX], trafficLimit=0, expireTime=0)
    s.synced()
    s.put("ch.json", s.profile(tok, "singbox", SBUA)[1])
    ok("landing node through a sing-box relay", s.via(s.sh("client", 'python3 /f/members/sbone.py /w/ch.json "美国 出口" "日本 01" 24501')) == "b")
    got = s.via(s.sh("client", 'python3 /f/members/sbone.py /w/ch.json "美国 出口" "香港 01" 24502'))
    ok("KNOWN landing node (Reality) through an Xray relay", got == "b", got)
    s.edit(S, options={**o, "chainLandingNames": [], "chainRelayNames": []}, groupIds=[g["all"]])


def templates():
    tp = lambda what, **k: s.call("subscription/template/" + what, k, ok=False)
    S = sub["carol"]
    tok = s.token_of(S)
    cat = s.call("subscription/template/catalog")
    refused("template: broken YAML", tp("check", kind="clash", content="a: [b"), "YAML")
    refused("template: broken JSON", tp("check", kind="singbox", content='{"a":'), "JSON")
    refused("template: address inside the network", tp("save", name="x", kind="clash", sourceUrl="http://127.0.0.1:6365/"), "内网")
    MI = '# mine\nproxies: []\nproxy-groups:\n  - name: 选择\n    type: select\n    proxies: [港, DIRECT]\n  - name: 港\n    type: url-test\n    include-all: true\n    filter: "(?i)港|HK"\nrules:\n  - MATCH,选择\n'
    SG = json.dumps(
        {
            "outbounds": [
                {"type": "selector", "tag": "选择", "outbounds": ["港", "{all}"]},
                {"type": "urltest", "tag": "港", "outbounds": ["{all}"], "filter": [{"action": "include", "keywords": ["港|HK"]}]},
                {"type": "direct", "tag": "direct"},
            ],
            "inbounds": [{"type": "mixed", "listen": "127.0.0.1", "listen_port": 2080}],
            "route": {"final": "选择"},
        }
    )
    SU = "[General]\nloglevel = notify\n\n[Proxy Group]\n选择 = select, DIRECT, include-all-proxies=1\n\n[Rule]\nFINAL,选择\n"
    x = tp("check", kind="clash", content=MI, subscriptionId=S)
    ok(
        "template check shows who joins a group",
        x["code"] == 0
        and [q["nodes"] for q in x["data"]["summary"]["groups"] if q["name"] == "港"][0] == ["香港 01", "香港 Reality", "香港 Trojan", "香港 VMess", "香港 SS"],
        x["msg"],
    )
    t = {k: tp("save", name="我的 " + k, kind=k, content=v)["data"]["id"] for k, v in (("clash", MI), ("singbox", SG), ("surge", SU))}

    def use(label, ids):
        o = s.subs()[S]["options"]
        o["templates"] = {"clash": ids["clash"], "stash": ids["clash"], "shadowrocket": ids["clash"], "singbox": ids["singbox"], "surge": ids["surge"]}
        fine(label + ": used in a subscription", s.edit(S, options=o))
        for f in ("clash", "stash", "shadowrocket", "surge"):
            p = fmtcheck.CHECK[f](s.profile(tok, f)[1].decode())
            ok(f"{label}: {f} profile is complete", p == [], " ; ".join(p)[:160])
        b = s.profile(tok, "singbox", SBUA)[1]
        s.put("p.json", b)
        x = s.sh("client", SB + " check -c /w/p.json")
        ok(f"{label}: sing-box check", x == "", x[-200:])
        return json.loads(b)

    use("own template", t)
    ok("own text is kept", s.profile(tok, "clash")[1].startswith(b"# mine"))
    refused("delete a template in use", tp("delete", id=t["clash"]), "订阅在用")

    def recipe(p):
        return {
            "version": 1,
            "preset": p,
            "groups": [{"name": "自动选择", "type": "url-test", "filter": ""}, {"name": "🇭🇰 香港", "type": "url-test", "filter": "港|HK"}],
            "rules": [{"type": "domain_suffix", "value": "example.com", "target": "DIRECT"}]
            + [{"type": "category", "value": c["key"], "target": c["target"]} for c in cat if p in c["presets"]],
            "final": "节点选择",
        }

    b = {k: tp("save", name="编辑器 " + k, kind=k, builder=recipe("balanced")).get("data", {}).get("id") for k in ("clash", "singbox", "surge")}
    d = use("rule editor", b)
    ok("KNOWN rule editor: sing-box profile has a TUN for phones", any(i["type"] == "tun" for i in d["inbounds"]), [i["type"] for i in d["inbounds"]])
    refused(
        "rule editor: address instead of a name",
        tp("check", kind="clash", builder={**recipe("minimal"), "rules": [{"type": "domain", "value": "https://x.com", "target": "DIRECT"}]}),
    )
    s.put("www/t.yaml", MI)
    U = f'http://{s.ip("target")}:8088/'
    x = tp("save", name="网址", kind="clash", sourceUrl=U + "t.yaml")
    ok("template from an address", x["code"] == 0, x["msg"])
    i = x["data"]["id"]
    s.put("www/t.yaml", MI.replace("mine", "yours"))
    s.sh("target", "cat /w/www/t.yaml >/dev/null")
    s.until(lambda: "yours" in s.sh("target", "cat /w/www/t.yaml"), 5)
    x = tp("refresh", id=i)
    ok("refresh brings the new text", "yours" in (x.get("data") or {}).get("content", ""), x["msg"])
    s.put("www/t.yaml", "a: [")
    s.until(lambda: "yours" not in s.sh("target", "cat /w/www/t.yaml"), 5)
    refused("refresh with broken text", tp("refresh", id=i))
    ok("the last good text stays", "yours" in [q for q in s.call("subscription/template/list") if q["id"] == i][0]["content"])
    s.put("www/icons.json", json.dumps({"name": "图标", "icons": [{"name": "A", "url": "https://example.com/a.png"}]}))
    ic = lambda what, **k: s.call("subscription/icon-library/" + what, k, ok=False)
    fine("add an icon library", ic("save", url=U + "icons.json"))
    refused("add it twice", ic("save", url=U + "icons.json"), "已经")
    ok("its icons", ic("icons", url=U + "icons.json")["data"]["icons"][0]["name"] == "A")
    fine("delete it", ic("delete", url=U + "icons.json"))
    o = s.subs()[S]["options"]
    o["templates"] = {}
    s.edit(S, options=o)


def policies():
    B, C = n["b1"], n["c4"]
    A, BO = m["alice"], m["bob"]
    P = lambda *a, **k: s.policy(*a, ok=False, **k)
    refused("policy without a name", P(""))
    refused("policy: everything without a limit", P("x", [r("block", allTargets=True)]))
    refused("policy: rule without a target", P("x", [r()]))
    refused("policy: unknown exit", P("x", [], out=999))
    refused("policy: port 99999", P("x", [r(allTargets=True, ports="99999")]))
    refused("policy: covered rule", P("x", [r(domains=["x.test"]), r("block", fullDomains=["a.x.test"])]), "冲突")
    rules = [
        r(out=C, fullDomains=["api.example.test"]),
        r(out=B, domains=["example.test"]),
        r(out=C, keywords=["video"]),
        r(out=B, regexps=[r"^img[0-9]{1,3}\.example\.com$"]),
        r("block", allTargets=True, ports="25,465", network="tcp"),
        r(out=C, allTargets=True, ports="8080"),
        r(out=B, ips=[s.net + ".0/24"], ports="81"),
        r("block", categories=["bt"]),
        r(out=C, allTargets=True, network="udp", ports="9002"),
        r("block", allTargets=True, network="udp", ports="443"),
        r(out=B, allTargets=True, protocols=["tls"]),
        r("block", allTargets=True, sources=[s.ip("client") + "/32"], ports="8000"),
        r(out=B, allTargets=True, ports="8443", inboundScope="selected", inboundIds=[n["a1"]], network="tcp", protocols=["http"]),
        r("block", domains=["www.site.test"], ports="80", memberScope="selected", memberIds=[BO]),
    ]
    x = P("日常", rules, [A, BO])
    PID = x["data"]["id"] if x["code"] == 0 else 0
    ok("policy with 14 rules", x["code"] == 0, x["msg"][:160])
    ok("it reaches the servers", s.synced())
    t = lambda e, target, port, proto, who="alice": s.call(
        "route-policy/inspect",
        {
            "id": PID,
            "rules": s.policies()[PID]["splitRules"],
            "trial": {"memberId": m[who], "inboundId": n[e], "target": target, "network": "tcp", "port": port, "protocol": proto, "source": s.ip("client")},
        },
    )["hits"][-1]["position"]
    al, bo, ca = (s.links(s.token_of(sub[x])) for x in ("alice", "bob", "carol"))
    for e, i, own, kern in (("a1", 0, "a", "Xray"), ("c1", 5, "c", "sing-box")):
        for w, l in (("al", al), ("bo", bo), ("ca", ca)):
            s.dial(w + e, l[i])
        for host, port, want, pos in (
            ("api.example.test", 80, "c", 1),
            ("www.example.test", 80, "b", 2),
            ("video.example.org", 80, "c", 3),
            ("img12.example.com", 80, "b", 4),
            ("other.test", 25, "nothing", 5),
            ("other.test", 8080, "c", 6),
            (s.ip("target"), 81, "b", 7),
            ("other.test", 8000, "nothing", 12),
            ("other.test", 80, own, 0),
            ("www.site.test", 80, own, 0),
        ):
            got = s.exit("al" + e, f"{host}:{port}", t=4 if want == "nothing" else 8)
            hit = t(e, host, port, "http")
            ok(
                f'{kern}: {host if host[0] not in "0123456789" else "address"}:{port} -> {want if want != own else "default"}, trial agrees',
                got == want and hit == pos,
                "" if got == want and hit == pos else f"leaves through {got}, trial says rule {hit}",
            )
        k = "al" + e
        ok(f"{kern}: HTTPS recognised -> b", s.via(s.curl(k, "https://www.site.test/", "-k")) == "b")
        ok(
            f"{kern}: BitTorrent blocked, other TCP not",
            s.via(s.sock(k, "bt", "other.test", 9200)) == "nothing" and s.via(s.sock(k, "tcp", "other.test", 9200, "hello")) == own,
        )
        ok(f"{kern}: UDP 9002 -> c, 443 blocked, 9001 default", [s.via(s.sock(k, "udp", "other.test", p)) for p in (9002, 443, 9001)] == ["c", "nothing", own])
        ok(f"{kern}: rule for bob only", s.exit("bo" + e, "www.site.test", t=4) == "nothing" and t(e, "www.site.test", 80, "http", "bob") == 14)
        ok(f"{kern}: a member without policy is not touched", s.exit("ca" + e, "www.example.test") == own)
    refused("second policy for a member", P("zwei", [], [A]), "请先解除")
    refused("delete a policy with members", s.call("route-policy/delete", {"id": PID}, ok=False), "取消成员")
    refused("delete an exit in use", s.call("inbound/delete", {"id": B}, ok=False), "正在使用")
    refused("rule for a shared entry", P("x", [r(out=C, allTargets=True, inboundScope="selected", inboundIds=[n["a5"]])]), "不支持按人")
    refused("unassign bob needs a yes", s.repolicy(PID, ok=False, memberIds=[A]), "请确认")
    fine("unassign bob, his rule goes", s.repolicy(PID, ok=False, memberIds=[A], splitRules=s.policies()[PID]["splitRules"][:13], confirmRemoval=True))
    ok("13 rules left", len(s.policies()[PID]["splitRules"]) == 13)
    old = s.policies()[PID]["updatedTime"]
    q = s.policies()[PID]["splitRules"]
    q[1]["disabled"] = True
    fine("default exit c, rule 2 off", s.repolicy(PID, ok=False, splitRules=q, outboundId=C))
    s.synced()
    ok("switched off rule is skipped, default exit counts", s.exit("ala1", "www.example.test") == "c" and s.exit("ala1", "api.example.test") == "c")
    ok("stale edit is refused", s.repolicy(PID, ok=False, updatedTime=old)["code"] == 409)
    s.put("al.json", s.profile(s.token_of(sub["alice"]), "singbox", SBUA)[1])
    fine("policy with one exit for everything", s.repolicy(PID, ok=False, splitRules=[], outboundId=B))
    s.synced()
    out = json.loads(s.sh("client", "python3 /f/members/sbload.py /w/al.json 24100 100000 2>/dev/null") or "{}")
    bad = {k: v[0] for k, v in out.items() if v[0] != s.ip("a" if k == "香港 SS" else "b")}
    ok("every protocol with own credentials follows the policy", len(out) == 8 and bad == {}, bad or len(out))
    up = next(x for x in s.call("inbound/list") if x["id"] == n["a1"])
    b = {
        x: up[x]
        for x in (
            "id",
            "nodeId",
            "kernelType",
            "name",
            "protocol",
            "listen",
            "port",
            "transport",
            "settings",
            "extra",
            "shareAddressMode",
            "shareHost",
            "remark",
            "relayOnly",
            "acceptProxyProtocol",
            "relayWhitelist",
            "whitelistExtra",
            "enabled",
            "splitRules",
            "outboundIpStrategy",
        )
    }
    b.update(security={k: v for k, v in up["security"].items() if k != "acmeDnsSet"}, expectedTime=up["updatedTime"], outboundId=C)
    fine("node with an exit of its own", s.call("inbound/update", b, ok=False))
    s.synced()
    ok(
        "policy wins, the page says so",
        s.exit("ala1") == "b" and s.exit("caa1") == "c" and [o["exitId"] for o in s.policies()[PID].get("overridden") or []] == [C],
    )
    fine("unassign alice", s.repolicy(PID, ok=False, memberIds=[]))
    s.synced()
    ok("she follows the node again", s.exit("ala1") == "c")
    fine("delete the policy", s.call("route-policy/delete", {"id": PID}, ok=False))
    up = next(x for x in s.call("inbound/list") if x["id"] == n["a1"])
    b.update(expectedTime=up["updatedTime"], outboundId=0)
    s.call("inbound/update", b)
    s.synced()
    da = s.links(s.token_of(sub["two"]))
    s.dial("dc", da[0])
    x = P("VMess 出口", [], [m["dave"]], out=n["a4"])
    s.synced()
    got = s.exit("dc")
    ok("KNOWN sing-box entry with a VMess + TLS exit on Xray", got == "a", got)
    x["code"] == 0 and (s.repolicy(x["data"]["id"], ok=False, memberIds=[]), s.call("route-policy/delete", {"id": x["data"]["id"]}))
    cats = [r("block", categories=["ads"]), r(out=B, categories=["anthropic"]), r(out=C, categories=["openai"])]
    net = s.sh("c", 'curl -s -o /dev/null -m 8 -w "%{http_code}" https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-openai.srs') == "200"
    for q in cats:
        if not net:
            q.update(inboundScope="selected", inboundIds=[n["a1"], n["a2"], n["a3"], n["a4"]])
    x = P("分类", cats, [A])
    fine("policy by category", x)
    s.synced()
    look = lambda w: (s.exit(w, "ads.doubleclick.net", t=4), s.exit(w, "claude.ai"), s.exit(w, "chatgpt.com"))
    [
        ok(f"category on {k}: ads blocked, Claude -> b, ChatGPT -> c", s.until(lambda: look(w) == ("nothing", "b", "c"), 25) or look(w))
        for w, k in (("ala1", "Xray"), ("alc1", "sing-box"))[: 2 if net else 1]
    ]
    print("SKIP category on sing-box: rule sets cannot be downloaded") if not net else None
    if x["code"] == 0:
        refused(
            "unknown category is named",
            s.repolicy(x["data"]["id"], ok=False, splitRules=[r("block", geosite=["does-not-exist"], inboundScope="selected", inboundIds=[n["a1"]])]),
            "does-not-exist",
        )
        s.repolicy(x["data"]["id"], memberIds=[], splitRules=[])
    d = s.call("route-policy/targets", {"text": "https://www.a.com:8443/x\n*.b.com, 192.0.2.7/24 full:c.com\nregexp:^x{1,3}$\nnot_ok!", "keyword": False})
    ok(
        "batch targets",
        d["lines"] == ["domain:www.a.com", "domain:b.com", "full:c.com", "regexp:^x{1,3}$", "192.0.2.0/24"] and len(d["errors"]) == 1,
        d["lines"],
    )
    x = s.inbound(n["b"], "美国 明文")
    y = P("明文出口", [], [A], out=x)
    s.synced(t=4)
    good = y["code"] != 0 or "失败" not in y["msg"]
    ok("KNOWN exit without encryption: refused at saving or working", good, y["msg"][:60])
    y["code"] == 0 and (s.repolicy(y["data"]["id"], ok=False, memberIds=[]), s.call("route-policy/delete", {"id": y["data"]["id"]}))
    s.call("inbound/delete", {"id": x})
    ok("servers are in step again", s.synced())


def quota():
    E = m["erin"]
    q = {k: s.sub("erin " + k, [g["a"], g["c"]] if k == "stat" else [g["a"]], to=E) for k in ("limit", "month", "expiry", "stat")}
    s.synced()
    [s.dial(k, s.links(s.token_of(i))[0]) for k, i in q.items()]
    s.dial("statc", s.links(s.token_of(q["stat"]))[1])
    ok("erin connects with all four", [s.exit(k) for k in q] == ["a"] * 4)
    s.edit(q["limit"], trafficLimit=1500000)
    s.sh("client", f"(curl -s -m 100 -x socks5h://127.0.0.1:{s._ports['limit']} http://example.test/drip/85 -o /w/drip.bin >/dev/null 2>&1 &)")
    s.curl("limit", "http://example.test/size/2000000", "-o /dev/null", 20)
    s.sql(
        f"update subscription set download_bytes=9000000, traffic_limit=5000000, reset_day={min(28, time.localtime().tm_mday)}, traffic_reset_time={NOW() - 40 * 86400000} where id={q['month']}"
    )
    s.edit(q["expiry"], expireTime=NOW() + 12000)
    t1 = time.time()
    for k in ("stat", "statc"):
        s.curl(k, "http://example.test/size/5000000", "-o /dev/null", 30)
        s.sh(
            "client",
            f"head -c 1000000 /dev/zero > /tmp/up1; curl -s -m 30 -x socks5h://127.0.0.1:{s._ports[k]} --data-binary @/tmp/up1 http://example.test:8080/",
        )
    ok("limit reached: cut off", s.until(lambda: not s.subs()[q["limit"]]["active"] and s.exit("limit", t=3) == "nothing", 110), f"{time.time() - t1:.0f}s")
    tok = s.token_of(q["limit"])
    a = os.path.getsize(s.dir + "/drip.bin")
    time.sleep(3)
    ok("the running download stops too", os.path.getsize(s.dir + "/drip.bin") - a < 200000)
    ok("the client is told why", "流量已用完" in s.names(tok)[0])
    ok("erin sees it", {x["id"]: x["status"] for x in account("erin")}[q["limit"]] == "over_quota")
    fine("limit raised", s.edit(q["limit"], trafficLimit=900000000))
    s.synced()
    ok("connects again", s.exit("limit") == "a")
    ok("expiry: cut off", s.until(lambda: s.exit("expiry", t=3) == "nothing", 80) and "已过期" in s.names(s.token_of(q["expiry"]))[0])
    fine("extended", s.edit(q["expiry"], expireTime=NOW() + 86400000))
    s.synced()
    ok("connects again after extending", s.exit("expiry") == "a")
    ok("monthly reset by the job", s.until(lambda: used(q["month"])[1] < 100000 and s.subs()[q["month"]]["active"], 80), used(q["month"]))
    s.synced()
    ok("connects after the reset", s.exit("month") == "a")
    ok(
        "statistics: 10 MB down and 2 MB up counted",
        s.until(lambda: 10000000 <= used(q["stat"])[1] <= 10300000 and 2000000 <= used(q["stat"])[0] <= 2100000, 80),
        used(q["stat"]),
    )
    x = s.subs()[q["stat"]]
    fine("reset the period", s.call("subscription/reset-traffic", {"id": q["stat"], "expectedTime": x["updatedTime"]}, ok=False))
    ok(
        "period 0, history stays",
        used(q["stat"])[1] < 100000 and s.call("subscription/traffic", {"id": q["stat"], "range": "day", "tzOffset": 480})["down"] >= 10000000,
    )
    sub["stat"] = q["stat"]
    sub["limit"] = q["limit"]
    x = s.raw("open_api/sub_store", {"user": "erin", "pwd": json.load(open(s.dir + "/logins.json"))["erin"], "tunnel": "-1"}).get("raw", b"").decode()
    ok("KNOWN usage query (sub_store) knows the usage of a member", "download=0" not in x and x != "", x)


def statistics():
    S = sub["stat"]
    now = int(time.time())
    day0 = now - (now + 8 * 3600) % 86400
    s.sql(f"delete from subscription_traffic where subscription_id={S}")
    s.sql(
        f"insert into subscription_traffic(bucket_minutes,subscription_id,hour,upload_bytes,download_bytes) values(15,{S},{(day0 - 900) * 1000},1000,10),(15,{S},{day0 * 1000},2000,20),(60,{S},{(day0 - 86400 * 40) * 1000},4000,40),(60,{S},{(day0 - 86400 * 390) * 1000},8000,80)"
    )
    d = lambda rg, tz: [p["up"] for p in s.call("subscription/traffic", {"id": S, "range": rg, "tzOffset": tz})["points"]]
    ok(
        "days end at the viewer's midnight",
        d("day", 480)[-2:] == [1000, 2000] and d("day", 0)[-2:] in ([0, 3000], [3000, 0]),
        (d("day", 480)[-2:], d("day", 0)[-2:]),
    )
    ok("30 days / 12 months", len(d("day", 480)) == 30 and len(d("month", 480)) == 12 and sum(d("month", 480)) == 7000, sum(d("month", 480)))
    x = s.call("subscription/traffic/summary", {"range": "month", "tzOffset": 480})
    ok("summary = sum of the lines", x["up"] == sum(i["up"] for i in x["items"]) and [i["up"] for i in x["items"] if i["id"] == S] == [7000])
    b = s.call("dashboard")
    ok(
        "dashboard: servers, nodes, subscriptions",
        len(b["nodes"]) == 3 and all(q["status"] == 1 for q in b["nodes"]) and len(b["subscriptions"]) == len(s.subs()) and b["brokenExits"] == [],
        b["brokenExits"],
    )


def handover():
    S = sub["limit"]
    tok = s.token_of(S)
    L = s.links(tok)
    s.dial("h", L[0])
    x = s.call("user/subscription/reset", {"id": S}, who="erin", ok=False)
    s.synced()
    ok("member takes a new link: old link and credentials are dead", x["code"] == 0 and s.profile(tok)[0] == 404 and s.exit("h", t=3) == "nothing")
    refused("nobody takes somebody else's", s.call("user/subscription/reset", {"id": S}, who="alice", ok=False))
    refused("hand over without taking back", s.assign(S, assignTo=m["bob"]))
    t1 = s.token_of(S)
    fine("take back", s.assign(S, assignTo=0))
    fine("give to bob", s.assign(S, assignTo=m["bob"], reset=True))
    s.synced()
    ok(
        "erin loses it, bob has it with a new link",
        S not in [x["id"] for x in account("erin")] and S in [x["id"] for x in account("bob")] and s.profile(t1)[0] == 404 and used(S) == (0, 0),
    )
    t2 = s.token_of(S)
    s.dial("h2", s.links(t2)[0])
    fine("switch it off", s.assign(S, enabled=False))
    s.synced()
    ok("off: refused, link says why", s.exit("h2", t=3) == "nothing" and "已停用" in s.names(t2)[0])
    fine("on", s.assign(S, enabled=True))
    s.synced()
    ok("on: connects", s.exit("h2") == "a")
    fine("switch bob off", s.call("member/update", {"id": m["bob"], "enabled": False, "subscriptionIds": []}, ok=False))
    ok("his links die", s.profile(t2)[0] == 404 and s.subs()[S]["userId"] == 0)
    fine("delete", s.call("subscription/delete", {"id": S}, ok=False))
    ok("credentials leave the server", s.synced() and f"u{S}@" not in json.dumps(s.config("a")))


def pages():
    if not CHROME:
        return print("SKIP pages: no Chrome")
    x = subprocess.run(["node", HERE + "/pages.mjs", str(N)], capture_output=True, text=True, timeout=100, cwd=HERE)
    lines = x.stdout.splitlines()
    ok("pages could be opened", len(lines) > 3, (x.stdout + x.stderr)[-300:] if len(lines) <= 3 else "")
    for l in lines:
        a, name, info = (l.split("\t") + ["", ""])[:3]
        ok("page: " + name, a == "ok", info)


try:
    for part in (servers, accounts, groups, subscriptions, formats, templates, policies, quota, statistics, handover, pages):
        t = time.time()
        print(f"--- {part.__name__}", flush=True)
        try:
            part()
        except Exception as e:
            ok(f"{part.__name__} runs to its end", False, repr(e)[:300])
        print(f"    {time.time() - t:.0f} s", flush=True)
        if part is servers and not n.get("c4"):
            break
finally:
    if not os.environ.get("KEEP"):
        subprocess.run([ROOT + "/stack.sh", "down", str(N)])
print(f"{s.failed} failed, {time.time() - T0:.0f} s")
sys.exit(min(s.failed, 250))
