"""Stack plus what the tests of the area "system" need: a panel with extra variables, a second panel for the page tests,
stand-ins for the internet (standin.py in the client container), servers made of a bare agent process, real client traffic."""

import sys, os

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE) + "/common")
from stack import *
import threading, hashlib, shutil

HOSTS = ["github.com", "api.github.com", "api.telegram.org", "challenges.cloudflare.com"]
BIN, STACK, PANELD = ROOT + "/.work/bin", ROOT + "/stack.sh", "/f/.work/bin/paneld"
ALL = ["users", "nodes", "inbounds", "configs", "tunnels", "forwards", "userTunnels", "speedLimits", "tunnelGroups", "userGroups", "permissions"]
OUT = threading.Lock()


def run(*a, **k):
    return subprocess.run(a, capture_output=True, text=True, **k)


class T(Stack):
    def __init__(self, n, role=""):
        super().__init__(n)
        self.P, self.env, self.role, self.known = f"qf{n}", {}, role, 0
        self.box, self.addr, self.port = (f"{self.P}-{role}", f"{self.net}.3", 18300 + n) if role else (f"{self.P}-panel", f"{self.net}.2", 18200 + n)
        if role:
            self.base, self.dir = f"http://127.0.0.1:{self.port}", f"{F}/{n}/{role}"
        os.makedirs(self.dir, exist_ok=True)

    def step(self, name, good, info=""):
        good = bool(good)
        info = str(info).replace("\n", " / ")[:420]
        with OUT:
            self.failed += not good
            self.known += not good and "KNOWN" in name
            print(("PASS " if good else "FAIL ") + name + (f"   {info}" if info and not good else ""), flush=True)
        return good

    def group_of(self, title, f):
        """Runs one group of checks; an exception is one failure and does not stop the rest."""
        t = time.time()
        try:
            f()
        except Exception as e:
            self.step(f"{title}: ran to its end", False, repr(e))
        with OUT:
            print(f"     {title}: {time.time() - t:.0f} s", flush=True)

    # --- the panel
    def ip(self, box):
        return self.addr if box == "panel" else super().ip(box)

    def sql(self, q):
        return subprocess.run(
            ["docker", "exec", "-i", self.box, "python3", "-", q],
            input="import sqlite3,sys\nc=sqlite3.connect('/data/qingzhou.db',timeout=10)\nprint('\\n'.join('|'.join('' if v is None else str(v) for v in r) for r in c.execute(sys.argv[1]).fetchall()))\nc.commit()",
            capture_output=True,
            text=True,
        ).stdout.strip()

    def panel(self, keep=True, **env):
        """(Re)starts the panel like stack.sh, with extra variables; keep=False forgets the ones of earlier calls."""
        self.env = {**(self.env if keep else {}), **env}
        self._tok = {}
        run("docker", "rm", "-f", self.box)
        e = {
            "DB_TYPE": "sqlite",
            "DB_PATH": "/data/qingzhou.db",
            "LOG_DIR": "/data/logs",
            "SERVER_ADDR": ":6365",
            "TZ": "Asia/Shanghai",
            "JWT_SECRET": f"functest-{self.n}",
            "QINGZHOU_PLAIN_API": "1",
            "QINGZHOU_WEB_DIR": f"/f/.work/html",
            "SSL_CERT_FILE": "/f/.work/ca/bundle.pem",
            "QINGZHOU_GIST_API_BASE": f"http://{self.net}.20:8080/gistapi",
            **self.env,
        }
        a = [
            "docker",
            "run",
            "-d",
            "--init",
            "--name",
            self.box,
            "--network",
            self.P,
            "--ip",
            self.addr,
            "-p",
            f"127.0.0.1:{self.port}:6365",
            "-v",
            f"{ROOT}:/f:ro",
            "-v",
            f"{F}/{self.n}:/w",
            *([] if self.role else ["-v", f"{self.P}-data:/data"]),
            "-w",
            "/data",
        ]
        for k, v in e.items():
            a += ["-e", f"{k}={v}"] if v is not None else []
        for h in HOSTS:
            a += ["--add-host", f"{h}:{self.net}.20"]
        r = run(*a, "qingzhou-fleet", PANELD)
        assert r.returncode == 0, r.stderr
        self.wait()

    def wait(self):
        assert self.until(lambda: urllib.request.urlopen(self.base + "/flow/test", timeout=1).read() == b"test", 40), "the panel does not start: " + self.log(5)

    def log(self, n=40):
        r = run("docker", "logs", "--tail", str(n), self.box)
        return r.stdout + r.stderr

    def save(self, **k):
        return self.call("config/update", {a: str(b) for a, b in k.items()}, ok=False)

    def cfg(self):
        return self.call("config/list")

    def login(self, u, p, captcha=""):
        return self.raw("user/login", {"username": u, "password": p, "captchaId": captcha})

    def pw(self, who="admin"):
        return json.load(open(self.dir + "/logins.json"))[who]

    def export(self, types=()):
        r = self.call("backup/export", {"types": list(types)}, ok=False)
        return json.loads(r["raw"]) if "raw" in r else r

    def restore(self, d, types=ALL):
        r = self.raw("backup/import", {**d, "types": types}, self.token())
        self._tok = {} if r["code"] == 0 and "users" in types else self._tok
        return r

    # --- the stand-ins
    def standin(self):
        for f in ("rec.jsonl", "ctl.json"):
            if os.path.exists(f"{F}/{self.n}/{f}"):
                os.remove(f"{F}/{self.n}/{f}")
        run("docker", "exec", "-d", f"{self.P}-client", "python3", "/f/system/standin.py")
        assert self.until(lambda: self.sh("client", "curl -s -o /dev/null -w %{http_code} http://127.0.0.1:8080/ready") == "404", 15), "stand-ins do not start"

    def ctl(self, **k):
        f = f"{F}/{self.n}/ctl.json"
        d = json.load(open(f)) if os.path.exists(f) else {}
        t = json.dumps({**d, **k, "stamp": time.time()})
        open(f + ".n", "w").write(t)
        os.rename(f + ".n", f)
        self.until(lambda: self.sh("client", "cat /w/ctl.json") == t, 8)

    def rec(self, kind=None, since=0):
        try:
            rows = [json.loads(l) for l in open(f"{F}/{self.n}/rec.jsonl") if l.endswith("\n")]
        except FileNotFoundError:
            return []
        return [r for r in rows if kind in (None, r["kind"]) and r["at"] >= since]

    def hooks(self, path="/hook", since=0):
        return [json.loads(r["body"]) for r in self.rec("hook", since) if r["path"] == path and r["body"]]

    def heard(self, event, title, text="", since=0, t=8, path="/hook"):
        """Waits for a message of this event, with this in its title and text."""
        return self.until(lambda: any(h["event"] == event and title in h["title"] and text in h["message"] for h in self.hooks(path, since)), t)

    # --- servers
    def server(self, name, ip, **k):
        r = self.call(
            "node/create",
            {
                "name": name,
                "serverIp": ip,
                "serverIpV4": ip,
                "serverIpV6": "",
                "port": "10000-60000",
                "forwardMode": "agent",
                "tcpListenAddr": "[::]",
                "udpListenAddr": "[::]",
                **k,
            },
            ok=False,
        )
        assert r["code"] == 0, r
        return next(x["id"] for x in self.call("node/list") if x["name"] == name)

    def secret(self, nid):
        return self.sql(f"select secret from node where id={nid}")

    def node(self, nid):
        return next(x for x in self.call("node/list") if x["id"] == nid)

    def online(self, *nids, t=30):
        return self.until(lambda: all(x["status"] == 1 for x in self.call("node/list") if x["id"] in nids), t)

    def offline(self, nid, t=10):
        return self.until(lambda: self.node(nid)["status"] == 0, t)

    def prepare(self, box, github=True):
        """A server with systemctl and systemd-run (on top of loop.sh); GitHub is the stand-in, or out of reach."""
        self.sh(
            box,
            f"""grep -q github.com /etc/hosts || {{ echo '{self.net + '.20' if github else '127.0.0.9'} github.com api.github.com' >> /etc/hosts; cat /f/.work/ca/ca.pem >> /etc/ssl/certs/ca-certificates.crt; }}
mkdir -p /run/systemd/system; printf '#!/bin/sh\\n' > /usr/local/bin/tcpkill
cat > /usr/local/bin/systemctl <<'X'
#!/bin/bash
echo "systemctl $*" >> /var/log/systemctl.log
case "$1" in stop) touch /run/agent-off; pkill -x qingzhou-agent; for _ in $(seq 50); do pgrep -x qingzhou-agent >/dev/null || break; sleep .1; done;; start|restart) rm -f /run/agent-off;; is-active) pgrep -x qingzhou-agent >/dev/null || sleep 1; pgrep -x qingzhou-agent >/dev/null && echo active || exit 3;; esac
exit 0
X
cat > /usr/local/bin/systemd-run <<'X'
#!/bin/bash
[ "$1" = --quiet ] && shift
setsid "$@" </dev/null >/dev/null 2>&1 &
X
chmod +x /usr/local/bin/tcpkill /usr/local/bin/systemctl /usr/local/bin/systemd-run""",
        )

    def join(self, box, nid):
        """Puts the agent (and Xray) on a server, or repairs it."""
        self.sh(
            box,
            f"""mkdir -p /etc/qingzhou-agent/kernels/xray/bin; cd /etc/qingzhou-agent; [ -e gost.json ] || echo '{{}}' > gost.json; printf '{{"addr":"{self.addr}:6365","secret":"{self.secret(nid)}"}}' > config.json; [ -e kernels/xray/bin/latest ] || cp -r /f/.work/kernels/xray/26.7.28 kernels/xray/bin/latest; cp /f/.work/bin/qingzhou-agent new && mv new qingzhou-agent; pkill -x qingzhou-agent; rm -f /run/agent-off""",
        )

    def off(self, box):
        self.sh(box, "touch /run/agent-off; pkill -x qingzhou-agent")

    def on(self, box):
        self.sh(box, "rm -f /run/agent-off")

    def bare(self, name, nid):
        """A server that is only an agent process, in the client container."""
        self.sh(
            "client",
            f"""mkdir -p /srv/{name}; cd /srv/{name}; cp /f/.work/bin/qingzhou-agent qingzhou-agent; echo '{{}}' > gost.json; printf '{{"addr":"{self.addr}:6365","secret":"{self.secret(nid)}"}}' > config.json""",
        )
        self.bare_on(name)

    def bare_on(self, name):
        run("docker", "exec", "-d", "-w", f"/srv/{name}", f"{self.P}-client", "bash", "-c", "echo $$ > pid; exec ./qingzhou-agent > log 2>&1")

    def bare_off(self, name):
        self.sh("client", f"kill -9 $(cat /srv/{name}/pid)")

    def edit(self, nid, **k):
        n = self.node(nid)
        b = {
            x: n.get(x)
            for x in (
                "id",
                "name",
                "serverIp",
                "serverIpV4",
                "serverIpV6",
                "port",
                "interfaceName",
                "extraIPs",
                "remark",
                "expiryTime",
                "renewalCycle",
                "forwardMode",
                "http",
                "tls",
                "socks",
                "tcpListenAddr",
                "udpListenAddr",
            )
        }
        b.update(k)
        r = self.call("node/update", b, ok=False)
        assert r["code"] == 0, r

    # --- nodes, lines, members
    def kernel(self, nid):
        r = self.call("kernel/install", {"nodeId": nid, "kernelType": "xray", "version": "latest"}, ok=False, timeout=200)
        assert r["code"] == 0, r

    def inbound(self, nid, name, **k):
        r = self.call(
            "inbound/create",
            {
                "nodeId": nid,
                "name": name,
                "kernelType": "xray",
                "protocol": "vless",
                "port": 0,
                "listen": "::",
                "transport": {"type": "tcp"},
                "security": {"type": "none"},
                "settings": {},
                **k,
            },
            ok=False,
            timeout=200,
        )
        assert r["code"] == 0, r
        return r["data"]["id"]

    def group(self, name, ids=None):
        g = self.call("subscription/group/save", {"name": name, "sourceAll": ids is None, "inboundIds": ids or [], "sourceIds": [], "options": {}})
        return g if isinstance(g, int) else g["id"]

    def member(self, name, pw="Member-pw-1"):
        i = self.call("member/create", {"username": name, "password": pw})["id"]
        self.remember(name, pw)
        return i

    def subs(self):
        return self.call("subscription/list")["items"]

    def sub(self, name, groups, user=0, **k):
        r = self.call(
            "subscription/save",
            {
                "name": name,
                "groupIds": groups,
                "options": {},
                "expireTime": 0,
                "enabled": True,
                "trafficLimit": 0,
                "resetDay": 0,
                "remark": "",
                **({"assignTo": user} if user else {}),
                **k,
            },
            ok=False,
        )
        assert r["code"] == 0, r
        return next(x for x in self.subs() if x["name"] == name)

    def tunnel(self, name, ins, outs=()):
        r = self.call(
            "tunnel/create",
            {
                "name": name,
                "type": 2 if outs else 1,
                "forwardMode": "agent",
                "flow": 1,
                "trafficRatio": 1,
                "inIp": "",
                "ipPreference": "",
                "probeTargetHost": self.ip("target"),
                "probeTargetPort": 80,
                "engine": "",
                "status": 1,
                "inNodeId": [{"nodeId": n, "chainType": 1} for n in ins],
                "outNodeId": [{"nodeId": n, "chainType": 3, "protocol": "tls", "strategy": "round"} for n in outs],
                "chainNodes": [],
            },
            ok=False,
            timeout=200,
        )
        assert r["code"] == 0, r
        return next(x["id"] for x in self.call("tunnel/list") if x["name"] == name)

    def rule(self, name, tunnel, addr):
        r = self.call(
            "forward/create",
            {
                "name": name,
                "tunnelId": tunnel,
                "inPort": None,
                "remoteAddr": addr,
                "strategy": "fifo",
                "proxyProtocol": 0,
                "proxyProtocolReceive": 0,
                "proxyProtocolSend": 0,
            },
            ok=False,
            timeout=200,
        )
        assert r["code"] == 0, r
        return next(x for x in self.call("forward/list") if x["name"] == name)

    def use(self, token, drip=0):
        """{node name: address the target saw} for every node of a subscription, through a real Xray client."""
        r = self.sh("client", f"python3 /f/system/subclient.py http://{self.addr}:6365/s/{token} http://{self.ip('target')}/ {drip}", timeout=90)
        try:
            return json.loads(r.split("\n")[-1])
        except ValueError:
            return {"ERROR": r[-300:]}

    def watch(self, token, secs, *direct):
        p = subprocess.Popen(
            [
                "docker",
                "exec",
                f"{self.P}-client",
                "python3",
                "/f/system/watch.py",
                f"http://{self.addr}:6365/s/{token}",
                f"http://{self.ip('target')}/",
                str(secs),
                *direct,
            ],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        p.result = lambda: (lambda o: json.loads(o.strip().split("\n")[-1]) if o.strip().endswith("}") else {"ERROR": o[-300:]})(
            p.communicate(timeout=secs + 60)[0]
        )
        return p

    def upload_theme(self, f):
        b = "XX" + secrets.token_hex(8)
        body = (
            f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="theme.tar.gz"\r\nContent-Type: application/gzip\r\n\r\n'.encode()
            + open(f, "rb").read()
            + f"\r\n--{b}--\r\n".encode()
        )
        try:
            return json.loads(
                urllib.request.urlopen(
                    urllib.request.Request(
                        self.base + "/api/v1/status-theme/upload",
                        data=body,
                        headers={"Authorization": self.token(), "Content-Type": "multipart/form-data; boundary=" + b},
                    ),
                    timeout=60,
                ).read()
            )
        except Exception as e:
            return {"code": "EXC", "msg": repr(e)}


def releases(n):
    """Stand-in releases: 0.9.1 good, 0.9.2-beta.1 good, 0.8.0 with a wrong checksum, 0.8.1 a web page without a checksum. Returns the version the good ones report."""
    src = open(f"{BIN}/qingzhou-agent", "rb").read()
    v = run("docker", "exec", f"qf{n}-client", f"/f/.work/bin/qingzhou-agent", "-V").stdout.split()[1]
    new = v[:-5] + ("newer" if not v.endswith("newer") else "local")
    prog = src.replace(v.encode(), new.encode())
    assert prog != src
    D = f"{F}/{n}/releases"
    shutil.rmtree(D, ignore_errors=True)

    def put(tag, data, digest):
        os.makedirs(f"{D}/{tag}")
        open(f"{D}/{tag}/qingzhou-agent-arm64", "wb").write(data)
        if digest:
            open(f"{D}/{tag}/qingzhou-agent-arm64.sha256", "w").write(digest + "  qingzhou-agent-arm64\n")
        for f in ("agent/install.sh", "panel/panel_install.sh", "panel/docker-compose-v4.yml", "panel/docker-compose-v6.yml"):
            shutil.copy(f"{REPO}/deploy/{f}", f"{D}/{tag}/")

    h = hashlib.sha256(prog).hexdigest()
    put("0.9.1", prog, h)
    put("0.9.2-beta.1", prog, h)
    put("0.8.0", prog, "0" * 64)
    put("0.8.1", b"<html>proxy error</html>", None)
    put("0.9.0", prog, h)
    return v, new


R = lambda t, pre=False, at="2026-12-01T00:00:00Z", **k: {"tag_name": t, "name": "v" + t, "published_at": at, "prerelease": pre, "draft": False, **k}
RELEASES = [R("0.9.0", at="2026-12-20T00:00:00Z"), R("0.9.2-beta.1", True), R("0.9.1"), {**R("0.9.9"), "draft": True}]
