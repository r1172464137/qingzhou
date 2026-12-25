"""One test environment: a panel, three servers, a target and a client in containers (see stack.sh)."""

import base64, json, os, secrets, subprocess, time, urllib.error, urllib.parse, urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REPO = os.path.dirname(os.path.dirname(ROOT))
F = ROOT + "/.work/env"  # each environment has a folder of its own here, /w in its containers
CHROME = os.environ.setdefault(
    "CHROME",
    next((p for p in ("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium") if os.path.exists(p)), ""),
)


class Stack:
    def __init__(self, n):
        self.n, self.net, self.base, self.dir, self._tok = n, f"25.25.{30 + n}", f"http://127.0.0.1:{18200 + n}", f"{F}/{n}", {}
        self.failed = 0

    # --- the panel
    def raw(self, path, body=None, token="", headers=None, timeout=90):
        req = urllib.request.Request(
            f"{self.base}/api/v1/{path}",
            data=json.dumps(body or {}).encode(),
            headers={"Content-Type": "application/json", **({"Authorization": token} if token else {}), **(headers or {})},
        )
        try:
            data = urllib.request.urlopen(req, timeout=timeout).read()
        except urllib.error.HTTPError as e:
            return {"code": e.code, "msg": e.read()[:300].decode(errors="replace")}
        try:
            return json.loads(data)
        except ValueError:
            return {"code": 0, "raw": data}

    def setup(self):
        """First sign-in of an empty panel: the default account has to choose a new name and password."""
        r = self.raw("user/login", {"username": "admin_user", "password": "admin_user", "captchaId": ""})
        assert r["code"] == 0, r
        pw = secrets.token_urlsafe(12)
        u = self.raw(
            "user/updatePassword", {"currentPassword": "admin_user", "newUsername": "admin", "newPassword": pw, "confirmPassword": pw}, r["data"]["token"]
        )
        assert u["code"] == 0, u
        json.dump({"admin": pw}, open(self.dir + "/logins.json", "w"))

    def token(self, who="admin"):
        if who not in self._tok:
            pw = json.load(open(self.dir + "/logins.json"))[who]
            r = self.raw("user/login", {"username": who, "password": pw, "captchaId": ""})
            assert r["code"] == 0, r
            self._tok[who] = r["data"]["token"]
        return self._tok[who]

    def remember(self, who, pw):
        d = json.load(open(self.dir + "/logins.json"))
        d[who] = pw
        json.dump(d, open(self.dir + "/logins.json", "w"))
        self._tok.pop(who, None)

    def call(self, path, body=None, who="admin", ok=True, timeout=90):
        """ok=True: returns data and stops on an error. ok=False: returns the whole answer."""
        r = self.raw(path, body, self.token(who), timeout=timeout)
        if ok and r["code"] != 0:
            raise RuntimeError(f'{path}: {r["code"]} {r.get("msg")}')
        return r.get("data", r.get("raw")) if ok else r

    # --- the servers
    def sh(self, box, cmd, timeout=90):
        r = subprocess.run(["docker", "exec", f"qf{self.n}-{box}", "bash", "-c", cmd], capture_output=True, text=True, timeout=timeout)
        return (r.stdout + r.stderr).strip()

    def ip(self, box):
        return f"{self.net}.{ {'panel': 2, 'a': 11, 'b': 12, 'c': 13, 'client': 20, 'target': 30}[box]}"

    def add_server(self, box, name=None, seed=True, **k):
        """Creates the server in the panel and installs the agent; returns its id."""
        r = self.call(
            "node/create",
            {
                "name": name or f"server-{box}",
                "serverIp": self.ip(box),
                "serverIpV4": self.ip(box),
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
        nid = max(x["id"] for x in self.call("node/list"))
        secret = self.sql(f"select secret from node where id={nid}")
        subprocess.run([f"{ROOT}/stack.sh", "join", str(self.n), box, secret, "" if seed else "noseed"], check=True)
        assert self.until(lambda: next(x for x in self.call("node/list") if x["id"] == nid)["status"] == 1, 30), "agent does not connect"
        return nid

    def sql(self, q):
        return subprocess.run(
            ["docker", "exec", "-i", f"qf{self.n}-panel", "python3", "-", q],
            input="import sqlite3,sys\nc=sqlite3.connect('/data/qingzhou.db',timeout=10)\nprint('\\n'.join('|'.join('' if v is None else str(v) for v in r) for r in c.execute(sys.argv[1]).fetchall()))\nc.commit()",
            capture_output=True,
            text=True,
        ).stdout.strip()

    def config(self, box, kernel="xray", file="config.json"):
        return json.loads(self.sh(box, f"cat /etc/qingzhou-agent/kernels/{kernel}/run/{file}") or "{}")

    # --- small helpers
    def until(self, f, t=15):
        end = time.time() + t
        while time.time() < end:
            try:
                if f():
                    return True
            except Exception:
                pass
            time.sleep(0.3)
        return False

    def step(self, name, good, info=""):
        self.failed += not good
        print(("PASS " if good else "FAIL ") + name + (f"   {info}" if info != "" else ""), flush=True)
        return good

    def fetch(self, url, ua="v2rayN/7"):
        try:
            r = urllib.request.urlopen(urllib.request.Request(url if url.startswith("http") else self.base + url, headers={"User-Agent": ua}), timeout=30)
            return r.status, r.read(), dict(r.headers)
        except urllib.error.HTTPError as e:
            return e.code, e.read(), dict(e.headers)
