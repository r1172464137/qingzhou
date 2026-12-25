"""Helpers for the members area on top of Stack: members, node groups, subscriptions, policies and real clients."""

import re, sys, os, json, time, base64, secrets, subprocess, urllib.parse, urllib.request

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))) + "/common")
from stack import Stack as _Stack, F, ROOT, CHROME

HERE = os.path.dirname(os.path.abspath(__file__))


class T(_Stack):
    # ---- servers and nodes
    def kernel(self, nid, kind="xray", version="latest"):
        return self.call("kernel/install", {"nodeId": nid, "kernelType": kind, "version": version}, ok=False, timeout=200)

    def inbound(self, nid, name, protocol="vless", kind="xray", port=0, transport=None, security=None, settings=None, **k):
        b = {
            "nodeId": nid,
            "kernelType": kind,
            "name": name,
            "protocol": protocol,
            "port": port,
            "listen": "::",
            "transport": transport or {"type": "tcp"},
            "security": security or {"type": "none"},
            "settings": settings or {},
            **k,
        }
        r = self.call("inbound/create", b, ok=False)
        if r["code"] != 0:
            raise RuntimeError(f"inbound/create {name}: {r}")
        d = r.get("data")
        i = d.get("id") if isinstance(d, dict) else None
        return i or max(x["id"] for x in self.call("inbound/list"))

    def hosts(self, names, boxes="abc", ip=None):
        ip = ip or self.ip("target")
        for b in boxes:
            self.sh(b, "for n in " + " ".join(names) + f'; do grep -q " $n$" /etc/hosts || echo "{ip} $n" >> /etc/hosts; done')

    # ---- members, groups, subscriptions, policies
    def member(self, name, pw=None, role=2, **k):
        pw = pw or "Pw-" + secrets.token_urlsafe(9)
        r = self.call("member/create", {"username": name, "password": pw, "roleId": role, **k}, ok=False)
        if r["code"] != 0:
            raise RuntimeError(f"member/create {name}: {r}")
        self.remember(name, pw)
        return r["data"]["id"]

    def members(self):
        return {m["username"]: m for m in self.call("member/list")["items"]}

    def group(self, name, inbounds=(), sources=(), all=False, opts=None, **k):
        r = self.call(
            "subscription/group/save",
            {"name": name, "sourceAll": all, "inboundIds": list(inbounds), "sourceIds": list(sources), "options": opts or {}, **k},
            ok=False,
        )
        if r["code"] != 0:
            raise RuntimeError(f"group/save {name}: {r}")
        return r["data"]["id"]

    def subs(self):
        return {x["id"]: x for x in self.call("subscription/list")["items"]}

    def sub(self, name, groups, to=0, **k):
        r = self.call("subscription/save", {"name": name, "groupIds": list(groups), "options": {}, "assignTo": to, **k}, ok=False)
        if r["code"] != 0:
            raise RuntimeError(f"subscription/save {name}: {r}")
        return r["data"]["id"]

    def edit(self, i, **k):
        s = self.subs()[i]
        b = {x: s[x] for x in ("id", "name", "groupIds", "options", "expireTime", "enabled", "trafficLimit", "resetDay", "remark")}
        b["expectedTime"] = s["updatedTime"]
        b.update(k)
        return self.call("subscription/save", b, ok=False)

    def assign(self, i, **k):
        s = self.subs()[i]
        return self.call("subscription/assign", {"id": i, "expectedTime": s["updatedTime"], "userId": s["userId"], **k}, ok=False)

    def policies(self):
        return {p["id"]: p for p in self.call("route-policy/list")}

    def policy(self, name, rules=(), members=(), out=0, ok=True, **k):
        r = self.call("route-policy/save", {"name": name, "outboundId": out, "splitRules": list(rules), "memberIds": list(members), **k}, ok=False)
        if ok and r["code"] != 0:
            raise RuntimeError(f"policy {name}: {r}")
        return r["data"]["id"] if ok else r

    def repolicy(self, i, ok=True, **k):
        p = self.policies()[i]
        b = {x: p[x] for x in ("id", "name", "outboundId", "splitRules", "memberIds", "updatedTime")}
        b.update(k)
        r = self.call("route-policy/save", b, ok=False)
        if ok and r["code"] != 0:
            raise RuntimeError(f"policy {i}: {r}")
        return r

    def token_of(self, i):
        return self.subs()[i]["token"]

    # ---- what a client gets
    def profile(self, token, fmt="", ua="v2rayN/7", path="/s/"):
        return self.fetch(f"{path}{token}" + (f"?format={fmt}" if fmt else ""), ua)

    def links(self, token, ua="v2rayN/7"):
        c, b, h = self.profile(token, ua=ua)
        t = base64.b64decode(b + b"=" * (-len(b) % 4)).decode() if c == 200 else ""
        return [l for l in t.splitlines() if "://" in l]

    def names(self, token):
        return [urllib.parse.unquote(l.split("#")[-1]) for l in self.links(token)]

    # ---- a client that connects: xray with one link, in the client container
    def dial(self, key, link):
        """Starts (or replaces) the client <key>; returns its socks port."""
        if "_ports" not in self.__dict__:
            self.sh("client", "/f/members/cl.sh stopall; pkill -x xray; pkill -x sing-box")
        ports = self.__dict__.setdefault("_ports", {})
        port = ports.setdefault(key, 21000 + len(ports))
        u = urllib.parse.urlsplit(link)
        os.makedirs(f"{self.dir}/c", exist_ok=True)
        json.dump(client(link, port), open(f"{self.dir}/c/{key}.json", "w"))
        out = self.sh("client", f"/f/members/cl.sh start {key}")
        if out:
            raise RuntimeError(f"client {key}: {out}")
        return port

    def curl(self, key, url, extra="", t=6):
        """Who the target saw, or '' when nothing came back."""
        port = self._ports[key]
        r = self.sh("client", f"curl -s -m {t} {extra} -x socks5h://127.0.0.1:{port} {url}")
        return r

    def exit(self, key, host="example.test", path="/", extra="", t=6):
        r = self.curl(key, f"http://{host}{path}", extra, t)
        ip = r.split("exit=")[-1].split(" ")[0] if "exit=" in r else ""
        return {self.ip(b): b for b in "abc"}.get(ip, ip or "nothing")


def client(link, port):
    u = urllib.parse.urlsplit(link)
    q = {k: v[0] for k, v in urllib.parse.parse_qs(u.query).items()}
    st = {"network": q.get("type", "tcp"), "security": q.get("security", "none") or "none"}
    if st["security"] == "reality":
        st["realitySettings"] = {
            "serverName": q["sni"],
            "fingerprint": q.get("fp", "chrome"),
            "publicKey": q["pbk"],
            "shortId": q.get("sid", ""),
            "spiderX": q.get("spx", ""),
        }
    pin = lambda d: next(
        (d[k].replace(":", "").lower() for k in ("pcs", "pinnedPeerCertSha256", "pinSHA256", "certSha256") if d.get(k)), ""
    )  # how a link may name the certificate it expects
    if st["security"] == "tls":
        st["tlsSettings"] = {"serverName": q.get("sni", ""), **({"pinnedPeerCertSha256": pin(q)} if pin(q) else {})}
    if st["network"] == "ws":
        st["wsSettings"] = {"path": q.get("path", "/"), "host": q.get("host", "")}
    if st["network"] == "grpc":
        st["grpcSettings"] = {"serviceName": q.get("serviceName", "")}
    if u.scheme == "vless":
        user = {"id": urllib.parse.unquote(u.username), "encryption": q.get("encryption", "none"), **({"flow": q["flow"]} if q.get("flow") else {})}
        ob = {"protocol": "vless", "settings": {"vnext": [{"address": u.hostname, "port": u.port, "users": [user]}]}, "streamSettings": st}
    elif u.scheme == "trojan":
        ob = {
            "protocol": "trojan",
            "settings": {"servers": [{"address": u.hostname, "port": u.port, "password": urllib.parse.unquote(u.username)}]},
            "streamSettings": st,
        }
    elif u.scheme == "ss":
        userinfo = u.netloc.rsplit("@", 1)[0]
        try:
            m, p = base64.urlsafe_b64decode(userinfo + "=" * (-len(userinfo) % 4)).decode().split(":", 1)
        except Exception:
            m, p = urllib.parse.unquote(userinfo).split(":", 1)
        ob = {"protocol": "shadowsocks", "settings": {"servers": [{"address": u.hostname, "port": u.port, "method": m, "password": p}]}}
    elif u.scheme == "vmess":
        v = json.loads(base64.b64decode(link[8:].split("#")[0] + "==="))
        st = {"network": v.get("net", "tcp"), "security": v.get("tls") or "none"}
        if st["security"] == "tls":
            st["tlsSettings"] = {"serverName": v.get("sni", ""), **({"pinnedPeerCertSha256": pin(v)} if pin(v) else {})}
        if st["network"] == "ws":
            st["wsSettings"] = {"path": v.get("path", "/"), "host": v.get("host", "")}
        ob = {
            "protocol": "vmess",
            "settings": {"vnext": [{"address": v["add"], "port": int(v["port"]), "users": [{"id": v["id"], "security": v.get("scy") or "auto"}]}]},
            "streamSettings": st,
        }
    else:
        raise ValueError(u.scheme)
    return {
        "log": {"loglevel": "warning"},
        "inbounds": [{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": {"udp": True}}],
        "outbounds": [ob],
    }


def _more():
    def synced(self, t=120, boxes=None):
        """Waits until every kernel runs the configuration the panel wants."""
        return self.until(
            lambda: all(k["status"] == "running" and k["synced"] for k in self.call("kernel/list") if k["nodeOnline"] and k["enabled"] and k["inboundCount"]), t
        )

    def sock(self, key, mode, host, port, data=""):
        return self.sh("client", f"python3 /f/members/sock.py {mode} {self._ports[key]} {host} {port} {data}")

    def via(self, text):
        ip = text.split("exit=")[-1].split(" ")[0] if "exit=" in text else ""
        return {self.ip(b): b for b in "abc"}.get(ip, ip or "nothing")

    T.synced, T.sock, T.via = synced, sock, via


_more()


def _put(self, name, data):
    """Writes a file into the folder the containers see as /w and waits until the client sees it."""
    data = data if isinstance(data, bytes) else data.encode()
    with open(f"{self.dir}/{name}", "wb") as f:
        f.write(data)
    import hashlib

    want = hashlib.md5(data).hexdigest()
    self.until(lambda: self.sh("client", f"md5sum < /w/{name}").startswith(want), 10)
    return f"/w/{name}"


T.put = _put
