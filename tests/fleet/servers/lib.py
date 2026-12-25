"""Helpers of the "servers" tests on top of Stack."""

import base64, itertools, json, os, re, subprocess, sys, time, urllib.error, urllib.parse, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE) + "/common")
from stack import CHROME, F, REPO, ROOT, Stack

PORTS = itertools.count(11000)  # below the range the servers use for outgoing connections
SB_UA = "SFA/1.14.0 (Build 1; sing-box 1.14.0; language zh_CN)"


def b64(s):
    return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4)).decode()


def outbound(uri):
    """A share link as the Xray outbound a client such as v2rayN makes of it."""
    if uri.startswith("vmess://"):
        v = json.loads(b64(uri[8:].replace("+", "-").replace("/", "_")))
        net = v["net"]
        st = {"network": net, "security": v.get("tls") or "none"}
        if net == "ws":
            st["wsSettings"] = {"path": v.get("path", "/"), **({"host": v["host"]} if v.get("host") else {})}
        if net == "grpc":
            st["grpcSettings"] = {"serviceName": v.get("path", "")}
        if v.get("tls") == "tls":
            st["tlsSettings"] = {
                "serverName": v.get("sni", ""),
                "fingerprint": v.get("fp") or "chrome",
                **({"alpn": v["alpn"].split(",")} if v.get("alpn") else {}),
            }
            st["_insecure"] = v.get("allowInsecure") == "1"
            st["_pin"] = v.get("pcs", "")
        return {
            "protocol": "vmess",
            "settings": {"vnext": [{"address": v["add"], "port": int(v["port"]), "users": [{"id": v["id"], "security": v.get("scy", "auto")}]}]},
            "streamSettings": st,
        }, v["ps"]
    u = urllib.parse.urlsplit(uri)
    q = {k: v[0] for k, v in urllib.parse.parse_qs(u.query).items()}
    name = urllib.parse.unquote(u.fragment)
    un = urllib.parse.unquote
    if u.scheme == "ss":
        user = u.netloc.rsplit("@", 1)[0]
        user = un(user) if ":" in user else b64(user)
        method, pw = user.split(":", 1)
        return {"protocol": "shadowsocks", "settings": {"servers": [{"address": u.hostname, "port": u.port, "method": method, "password": pw}]}}, name
    if u.scheme in ("socks", "socks5"):
        user, pw = (un(u.username), un(u.password)) if u.password else b64(u.username).split(":", 1)
        return {"protocol": "socks", "settings": {"servers": [{"address": u.hostname, "port": u.port, "users": [{"user": user, "pass": pw}]}]}}, name
    if u.scheme == "wireguard":
        return {
            "protocol": "wireguard",
            "settings": {
                "secretKey": un(u.username),
                "address": [a.split("/")[0] + "/32" for a in q["address"].split(",")],
                "mtu": int(q.get("mtu", 1420)),
                "peers": [{"publicKey": q["publickey"], "endpoint": f"{u.hostname}:{u.port}"}],
            },
        }, name
    assert u.scheme in ("vless", "trojan"), u.scheme
    st = {"network": q.get("type", "tcp"), "security": q.get("security", "none")}
    if st["network"] == "ws":
        st["wsSettings"] = {"path": q.get("path", "/"), **({"host": q["host"]} if q.get("host") else {})}
    if st["network"] == "grpc":
        st["grpcSettings"] = {"serviceName": q.get("serviceName", "")}
    if st["network"] == "xhttp":
        st["xhttpSettings"] = {"path": q.get("path", "/"), "mode": q.get("mode", "auto"), **({"host": q["host"]} if q.get("host") else {})}
    if st["security"] == "reality":
        st["realitySettings"] = {
            "serverName": q["sni"],
            "fingerprint": q.get("fp", "chrome"),
            "publicKey": q["pbk"],
            "shortId": q.get("sid", ""),
            "spiderX": q.get("spx", ""),
        }
    if st["security"] == "tls":
        st["tlsSettings"] = {"serverName": q.get("sni", ""), "fingerprint": q.get("fp", "chrome"), **({"alpn": q["alpn"].split(",")} if q.get("alpn") else {})}
        st["_insecure"] = q.get("allowInsecure") == "1" or q.get("insecure") == "1"
        st["_pin"] = q.get("pcs", "")
    if u.scheme == "trojan":
        return {
            "protocol": "trojan",
            "settings": {"servers": [{"address": u.hostname, "port": u.port, "password": un(u.username)}]},
            "streamSettings": st,
        }, name
    user = {"id": un(u.username), "encryption": q.get("encryption", "none"), **({"flow": q["flow"]} if q.get("flow") else {})}
    return {"protocol": "vless", "settings": {"vnext": [{"address": u.hostname, "port": u.port, "users": [user]}]}, "streamSettings": st}, name


class S(Stack):
    def __init__(self, n, folder=HERE):
        super().__init__(n)
        self.known = 0

    def up(self):
        subprocess.run([f"{ROOT}/stack.sh", "up", str(self.n)], check=True, stdout=subprocess.DEVNULL)
        self.setup()

    def down(self):
        subprocess.run([f"{ROOT}/stack.sh", "down", str(self.n)])

    def get(self, path, ok=True, who="admin"):
        req = urllib.request.Request(f"{self.base}/api/v1/{path}", headers={"Authorization": self.token(who)})
        try:
            r = json.loads(urllib.request.urlopen(req, timeout=30).read())
        except urllib.error.HTTPError as e:
            r = {"code": e.code, "msg": e.read()[:300].decode(errors="replace")}
        if not ok:
            return r
        if r["code"] != 0:
            raise RuntimeError(f"{path}: {r}")
        return r.get("data")

    def say(self, path, body=None, **k):
        r = self.call(path, body, ok=False, **k)
        return r["code"], r.get("msg"), r.get("data")

    def node(self, nid):
        return next((x for x in self.call("node/list") if x["id"] == nid), None)

    def server_edit(self, i, **k):
        """Saves a server the way the form does, everything unchanged except k; returns (code, msg)."""
        n = self.node(i)
        d = {
            "id": i,
            **{
                f: n[f]
                for f in (
                    "name",
                    "remark",
                    "notifyEvents",
                    "expiryTime",
                    "renewalCycle",
                    "serverIpV4",
                    "serverIpV6",
                    "port",
                    "tcpListenAddr",
                    "udpListenAddr",
                    "interfaceName",
                    "extraIPs",
                    "forwardMode",
                    "http",
                    "tls",
                    "socks",
                    "serverIp",
                )
            },
            "sshConfig": None,
        }
        d = {a: ("" if v is None and a != "expiryTime" else v) for a, v in d.items()}
        d["expiryTime"] = d["expiryTime"] or 0
        d.update(k)
        return self.say("node/update", d)[:2]

    def inb_named(self, name):
        return next((x for x in self.call("inbound/list") if x["name"] == name), None)

    def inb(self, i):
        return next((x for x in self.call("inbound/list") if x["id"] == i), None)

    def kern(self, nid, t="xray"):
        return next((x for x in self.call("kernel/list") if x["nodeId"] == nid and x["kernelType"] == t), None)

    def mk(self, nid, name, protocol="vless", transport="tcp", security="none", kernel="xray", port=0, settings=None, ok=True, sec=None, tr=None, **kw):
        """Creates a node the way the form does; returns its id (ok=False: the whole answer). port=0: a fixed free one of ours; port='auto': the panel picks."""
        port = 0 if port == "auto" else port or next(PORTS)
        body = {
            "nodeId": nid,
            "kernelType": kernel,
            "name": name,
            "protocol": protocol,
            "port": port,
            "listen": "::",
            "transport": {"type": transport, **(tr or {})},
            "security": {"type": security, **(sec or {})},
            "settings": settings or {},
            "extra": "",
            "shareAddressMode": "auto",
            "enabled": True,
            **kw,
        }
        r = self.call("inbound/create", body, ok=False)
        if not ok:
            return r
        if r["code"] != 0 or r.get("msg") != "操作成功":
            raise RuntimeError(f"inbound/create {name}: {r['code']} {r.get('msg')}")
        return r["data"]["id"]

    def edit(self, i, ok=True, **ch):
        """Saves a node with changes, sending back everything else as the form does."""
        x = self.inb(i)
        body = {
            "id": i,
            "expectedTime": x["updatedTime"],
            "nodeId": x["nodeId"],
            "kernelType": x["kernelType"],
            **{
                k: x[k]
                for k in (
                    "name",
                    "protocol",
                    "listen",
                    "port",
                    "settings",
                    "transport",
                    "security",
                    "extra",
                    "shareAddressMode",
                    "shareHost",
                    "remark",
                    "relayOnly",
                    "acceptProxyProtocol",
                    "relayWhitelist",
                    "whitelistExtra",
                    "outboundId",
                    "splitRules",
                    "outboundIpStrategy",
                    "enabled",
                )
            },
        }
        for k, v in ch.items():
            body[k] = {**body[k], **v} if isinstance(v, dict) and isinstance(body.get(k), dict) else v
        r = self.call("inbound/update", body, ok=False)
        if ok and (r["code"] != 0 or r.get("msg") != "操作成功"):
            raise RuntimeError(f"inbound/update: {r['code']} {r.get('msg')}")
        return r

    def share(self, i):
        return self.call("inbound/share", {"id": i})

    def link(self, i):
        return self.share(i)[0]["uri"]

    def groups(self):
        r = self.call("subscription/group/list")
        return r["items"] if isinstance(r, dict) else r or []

    def sub(self, name="all", gid=None, **k):
        """A subscription with all nodes; returns its token."""
        gid = gid or next((g["id"] for g in self.groups() if g.get("sourceAll")), None)
        r = self.call("subscription/save", {"name": name, "groupIds": [gid], "options": {}, "enabled": True, **k})
        return r["token"]

    def sb_outbounds(self, token, ua=SB_UA):
        code, body, _ = self.fetch(f"/s/{token}?format=singbox", ua)
        assert code == 200, (code, body[:200])
        d = json.loads(body)
        return [o for o in d["outbounds"] if o["type"] not in ("selector", "urltest", "direct", "block", "dns")], d

    def try_clients(self, tests, base=21000):
        """Runs client.py in the client container with these tests; {name: result}."""
        f = f"{self.dir}/tests-{base}.json"
        json.dump([{"target": self.ip("target"), **t} for t in tests], open(f, "w"))
        out = self.sh("client", f"python3 /f/servers/client.py /w/tests-{base}.json {base}", timeout=300)
        try:
            return {r["name"]: r for r in json.loads(out.splitlines()[-1])}
        except Exception:
            raise RuntimeError("client.py: " + out[-1500:])

    def pin(self, nid_box, ob):
        """What a client has to do for a self-signed certificate: Xray has no allowInsecure any more, so pin the certificate the server shows."""
        return ob

    def xtest(self, uri, name=None, udp=False, **k):
        ob, nm = outbound(uri)
        st = ob.get("streamSettings", {})
        ins, pin = st.pop("_insecure", False), st.pop("_pin", "")
        if ins or pin:
            st["tlsSettings"]["pinnedPeerCertSha256"] = pin or self.cert_sha(ob)
        return {"name": name or nm, "engine": "xray", "outbounds": [ob], "udp": udp, **k}

    def cert_sha(self, ob):
        s = ob["settings"].get("vnext", ob["settings"].get("servers"))[0]
        return self.sh(
            "client",
            f"openssl s_client -connect {s['address']}:{s['port']} -servername {ob['streamSettings']['tlsSettings']['serverName']} </dev/null 2>/dev/null | openssl x509 -outform der | sha256sum | cut -d' ' -f1",
        )


STUB = r"""mkdir -p /run/systemd/system
cat > /usr/bin/systemctl <<'X'
#!/bin/sh
echo "$@" >> /tmp/systemctl.log
case "$1" in
stop) touch /run/agent-off; pkill -x qingzhou-agent; sleep .3;;
start|restart) rm -f /run/agent-off; sleep .5;;
is-active) sleep .5; [ -x /etc/qingzhou-agent/qingzhou-agent ] && pgrep -x qingzhou-agent >/dev/null || exit 3;;
esac
X
printf '#!/bin/sh\nshift\nsetsid "$@" </dev/null >/dev/null 2>&1 &\n' > /usr/bin/systemd-run
printf '#!/bin/sh\n' > /usr/bin/tcpkill; chmod +x /usr/bin/systemctl /usr/bin/systemd-run /usr/bin/tcpkill"""


def systemd(s, *boxes):
    """The containers have no systemd: small stand-ins, so that install and uninstall run their normal way."""
    for b in boxes:
        s.sh(b, STUB)


S.systemd = lambda self, *boxes: systemd(self, *boxes)


def mirror(s, port=8088):
    """Starts the stand-in for a GitHub mirror on the target and switches the panel's setting to it: Xray 26.12.22 as the latest and 26.7.28, install.sh and the agent."""
    s.serve(port, "/tmp/www /f/.work/www")
    s.call("config/update-single", {"name": "github_proxy_url", "value": f"http://{s.ip('target')}:{port}"})
    s.call("config/update-single", {"name": "github_proxy_enabled", "value": "true"})


def serve(s, port, roots):
    if s.sh("target", f'curl -s -o /dev/null -m 2 -w "%{{http_code}}" http://127.0.0.1:{port}/x') != "404":
        s.sh("target", "mkdir -p /tmp/www")
        subprocess.run(["docker", "exec", "-d", f"qf{s.n}-target", "python3", "/f/servers/mirror.py", str(port), *roots.split()])
        s.until(lambda: s.sh("target", f'curl -s -o /dev/null -m 2 -w "%{{http_code}}" http://127.0.0.1:{port}/x') == "404", 10)


def put(s, name, text, head=""):
    """A file for the web server above, written in the container (files written on the Mac arrive there late)."""
    s.sh(
        "target",
        f"mkdir -p /tmp/www && echo {base64.b64encode(text.encode()).decode()} | base64 -d > /tmp/www/{name}; rm -f /tmp/www/{name}.head"
        + (f"; echo {base64.b64encode(head.encode()).decode()} | base64 -d > /tmp/www/{name}.head" if head else ""),
    )


S.serve, S.put = serve, put
S.mirror = lambda self, **k: mirror(self, **k)


def site(s):
    """The borrowed TLS site for Reality and ShadowTLS: container name of the target, port 443."""
    if s.sh("target", "curl -sk -m 2 https://127.0.0.1/") != "borrowed site":
        subprocess.run(["docker", "exec", "-d", f"qf{s.n}-target", "python3", "/f/servers/tls.py", f"qf{s.n}-target"])
        s.until(lambda: s.sh("target", "curl -sk -m 2 https://127.0.0.1/") == "borrowed site", 10)
    return f"qf{s.n}-target"


S.site = site


def seed(s, box, *what):
    """Puts kernels where the agent looks for them, so that nothing is downloaded: singbox, snell-5.0.1, snell-6.0.0, shadowtls."""
    for w in what:
        d, src = {"singbox": ("singbox/bin/latest", "singbox/latest"), "shadowtls": ("snell/bin/extra-shadow-tls-0.2.25", "snell/extra-shadow-tls-0.2.25")}.get(
            w
        ) or (f"snell/bin/{w[6:]}", f"snell/{w[6:]}")
        s.sh(
            box,
            f"mkdir -p $(dirname /etc/qingzhou-agent/kernels/{d}) && [ -d /etc/qingzhou-agent/kernels/{d} ] || cp -r /f/.work/kernels/{src} /etc/qingzhou-agent/kernels/{d}",
        )


S.seed = seed
# protocol, transport, security, settings, name for every combination the form offers
XRAY_NODES = (
    [
        ("vless", t, x, {})
        for t, xs in (("tcp", ("reality", "tls", "none")), ("xhttp", ("reality", "tls", "none")), ("grpc", ("reality", "tls", "none")), ("ws", ("tls", "none")))
        for x in xs
    ]
    + [
        ("vless", "tcp", "reality", {"flow": "xtls-rprx-vision"}),
        ("vless", "tcp", "tls", {"flow": "xtls-rprx-vision"}),
        ("vless", "tcp", "none", {"flow": "xtls-rprx-vision", "decryption": "auto"}),
        ("vless", "ws", "tls", {"decryption": "auto"}),
    ]
    + [("vmess", t, x, {}) for t in ("tcp", "ws", "grpc") for x in ("tls", "none")]
    + [
        ("trojan", "tcp", "tls", {}),
        ("trojan", "tcp", "reality", {}),
        ("trojan", "ws", "tls", {}),
        ("trojan", "grpc", "tls", {}),
        ("trojan", "grpc", "reality", {}),
    ]
    + [
        ("shadowsocks", "tcp", "none", {"method": m})
        for m in ("2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305", "aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305")
    ]
    + [("socks", "tcp", "none", {}), ("http", "tcp", "none", {}), ("wireguard", "udp", "none", {})]
)
SB_NODES = (
    [("hysteria2", "quic", "tls", {}), ("tuic", "quic", "tls", {}), ("anytls", "tcp", "tls", {}), ("naive", "tcp", "tls", {})]
    + [("vless", t, x, {}) for t, xs in (("tcp", ("reality", "tls", "none")), ("ws", ("tls", "none")), ("grpc", ("tls", "none"))) for x in xs]
    + [("vless", "tcp", "reality", {"flow": "xtls-rprx-vision"})]
    + [("vmess", t, x, {}) for t in ("tcp", "ws", "grpc") for x in ("tls", "none")]
    + [("trojan", "tcp", "tls", {}), ("trojan", "tcp", "reality", {}), ("trojan", "ws", "tls", {}), ("trojan", "grpc", "tls", {})]
    + [("shadowsocks", "tcp", "none", {"method": m}) for m in ("2022-blake3-aes-128-gcm", "chacha20-ietf-poly1305")]
    + [("shadowsocks", "tcp", "shadowtls", {})]
    + [("snell", "tcp", x, {"snellVersion": v}) for v in (4, 5, 6) for x in ("none", "shadowtls")]
    + [
        ("snell", "tcp", "none", {"snellVersion": 6, "snellMode": "unshaped"}),
        ("socks", "tcp", "none", {}),
        ("http", "tcp", "none", {}),
        ("wireguard", "udp", "none", {}),
    ]
)


def label(p, t, x, st):
    return "-".join(
        [p, t, x]
        + [str(st[k]) for k in ("method", "snellVersion", "snellMode") if st.get(k)]
        + (["vision"] if st.get("flow") else [])
        + (["enc"] if st.get("decryption") else [])
    )


def flat(ob):
    """The same outbound in the notation Xray 26.12 wants (settings without vnext / servers)."""
    ob = json.loads(json.dumps(ob))
    st = ob["settings"]
    if "vnext" in st:
        v = st["vnext"][0]
        ob["settings"] = {"address": v["address"], "port": v["port"], **v["users"][0]}
    elif "servers" in st:
        v = dict(st["servers"][0])
        u = v.pop("users", None)
        ob["settings"] = {**v, **(u[0] if u else {})}
    return ob


def make_all(s, nid, kernel, nodes, site, cert=("/w/cert.pem", "/w/key.pem"), **kw):
    out = {}
    for p, t, x, st in nodes:
        sec = {"sni": site} if x in ("reality", "shadowtls") else {"sni": "node.test", "certMode": "self"} if x == "tls" else {}
        if p == "naive":
            sec.update(certMode="file", certFile=cert[0], keyFile=cert[1])
        r = s.mk(nid, f"{kernel}-" + label(p, t, x, st), p, t, x, kernel=kernel, settings=dict(st), sec=sec, ok=False, **kw)
        out[f"{kernel}-" + label(p, t, x, st)] = r["data"]["id"] if r["code"] == 0 and r.get("data") else None
        if r["code"] != 0 or r.get("msg") != "操作成功":
            print("   create", label(p, t, x, st), r["code"], r.get("msg"))
    return out
