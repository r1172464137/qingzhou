"""The environment of run.py: what stack.sh gives, plus more servers and a second panel in the same network (all containers are named qf<n>-*)."""

import json, os, secrets, subprocess, sys, threading, time, urllib.request

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))) + "/common")
from stack import Stack, F, ROOT, CHROME

IPS = {
    "panel": 2,
    "panel2": 3,
    "a": 11,
    "b": 12,
    "c": 13,
    "d": 14,
    "r1": 15,
    "r2": 16,
    "r3": 17,
    "s1": 18,
    "e": 19,
    "client": 20,
    "u1": 21,
    "n1": 22,
    "q1": 23,
    "target": 30,
}
LOCK = threading.Lock()


class Env(Stack):
    """Panel 1 with its servers. second=True: the other panel (container qf<n>-panel2)."""

    def __init__(self, n, second=False):
        super().__init__(n)
        self.box_ = "panel2" if second else "panel"
        self.dir1 = self.dir
        self.fails = []
        self.passed = 0
        if second:
            self.base = f"http://127.0.0.1:{18300 + n}"
            self.dir = f"{self.dir}/second"
            os.makedirs(self.dir, exist_ok=True)

    def ip(self, box):
        return f"{self.net}.{IPS[box]}"

    def name(self, ip):
        return next((b for b, k in IPS.items() if ip in (f"{self.net}.{k}", f"fd00:{30 + self.n}::{k}")), ip or "-")

    def sql(self, q):
        return subprocess.run(
            ["docker", "exec", "-i", f"qf{self.n}-{self.box_}", "python3", "-", q],
            input="import sqlite3,sys\nc=sqlite3.connect('/data/qingzhou.db',timeout=10)\nprint('\\n'.join('|'.join('' if v is None else str(v) for v in r) for r in c.execute(sys.argv[1]).fetchall()))\nc.commit()",
            capture_output=True,
            text=True,
        ).stdout.strip()

    # --- more containers
    def box(self, b):
        subprocess.run(
            [
                "docker",
                "run",
                "-d",
                "--init",
                "--name",
                f"qf{self.n}-{b}",
                "--hostname",
                f"server-{b}",
                "--cap-add",
                "NET_ADMIN",
                "--sysctl",
                "net.ipv6.conf.all.disable_ipv6=0",
                "--network",
                f"qf{self.n}",
                "--ip",
                self.ip(b),
                "-v",
                f"{ROOT}:/f:ro",
                "-v",
                f"{self.dir1}:/w",
                "qingzhou-fleet",
                "bash",
                "/f/box/loop.sh",
            ],
            check=True,
            capture_output=True,
        )

    def second_panel(self):
        """The same program and settings as the first panel, without a volume."""
        i = json.loads(subprocess.run(["docker", "inspect", f"qf{self.n}-panel"], capture_output=True, text=True, check=True).stdout)[0]["Config"]
        env = [x for x in i["Env"] if not x.startswith(("JWT_SECRET=", "PATH="))] + [f"JWT_SECRET=functest-second-{self.n}"]
        subprocess.run(
            [
                "docker",
                "run",
                "-d",
                "--init",
                "--name",
                f"qf{self.n}-panel2",
                "--network",
                f"qf{self.n}",
                "--ip",
                self.ip("panel2"),
                "-p",
                f"127.0.0.1:{18300 + self.n}:6365",
                "-v",
                f"{ROOT}:/f:ro",
                "--tmpfs",
                "/data",
                "-w",
                "/data",
                *sum((["-e", x] for x in env), []),
                i["Image"],
                *i["Cmd"],
            ],
            check=True,
            capture_output=True,
        )
        s = Env(self.n, True)
        assert s.until(lambda: s.raw("user/login", {"username": "x", "password": "x", "captchaId": ""}), 15), "the second panel does not start"
        s.setup()
        return s

    def server(self, b):
        """Creates the server in this panel and installs the agent."""
        if self.box_ == "panel":
            return self.add_server(b)
        self.sh(b, "touch /run/agent-off")
        r = self.call(
            "node/create",
            {
                "name": f"server-{b}",
                "serverIp": self.ip(b),
                "serverIpV4": self.ip(b),
                "serverIpV6": "",
                "port": "10000-60000",
                "forwardMode": "agent",
                "tcpListenAddr": "[::]",
                "udpListenAddr": "[::]",
            },
            ok=False,
        )
        assert r["code"] == 0, r
        nid = max(x["id"] for x in self.call("node/list"))
        subprocess.run([f"{ROOT}/stack.sh", "join", str(self.n), b, self.sql(f"select secret from node where id={nid}")], check=True)
        self.sh(b, f"sed -i 's/{self.net}.2:/{self.net}.3:/' /etc/qingzhou-agent/config.json; rm /run/agent-off")
        assert self.until(lambda: self.status(nid) == 1, 30), "agent does not connect"
        return nid

    def server_row(self, i):
        return next(x for x in self.call("node/list") if x["id"] == i)

    def status(self, i):
        return self.server_row(i)["status"]

    def edit_server(self, i, **k):
        return self.call("node/update", {**{x: v for x, v in self.server_row(i).items() if v is not None}, **k}, ok=False)

    def agent_off(self, b, i):
        self.sh(b, 'touch /run/agent-off; pkill -f "^./qingzhou-agent"')
        self.until(lambda: self.status(i) == 0, 15)

    def agent_on(self, b, i):
        self.sh(b, "rm -f /run/agent-off")
        return self.until(lambda: self.status(i) == 1, 30)

    # --- traffic, always from inside a container
    def get(self, host, port, path="/", t=4, box="client", extra=""):
        h = f"[{host}]" if ":" in host else host
        return self.sh(box, f"curl -s -m {t} {extra} 'http://{h}:{port}{path}'", timeout=t + 20)

    def out(self, host, port, t=4, box="client"):
        """The server the request came out of, '-' when nothing came back."""
        r = self.get(host, port, "/", t, box)
        return self.name(r.split("exit=")[1].split()[0]) if "exit=" in r else "-"

    def outs(self, host, port, k, t=3):
        r = self.sh("client", f"for i in $(seq {k}); do curl -s -m {t} http://{host}:{port}/ | grep -o 'exit=[0-9.]*' || echo exit=; done", timeout=k * t + 20)
        return [self.name(x[5:]) for x in r.split()]

    def tags(self, host, port, k=8, box="client", t=3):
        return [
            x[4:]
            for x in self.sh(
                box, f"for i in $(seq {k}); do curl -s -m {t} http://{host}:{port}/ | grep -o 'tag=[a-z0-9]*' || echo tag=none; done", timeout=k * t + 20
            ).split()
        ]

    def udp(self, host, port, text="ping", t=1.5, box="client", tries=2):
        return self.sh(
            box,
            f"python3 - <<'X'\nimport socket\ns=socket.socket(socket.AF_INET6 if ':' in '{host}' else socket.AF_INET,socket.SOCK_DGRAM);s.settimeout({t})\nr='-'\nfor i in range({tries}):\n  s.sendto({text!r}.encode(),('{host}',{port}))\n  try:\n    r=s.recvfrom(4000)[0].decode(errors='replace');break\n  except Exception: pass\nprint(r)\nX",
            timeout=30,
        )

    def open(self, host, port, t=2, box="client"):
        return self.sh(box, f"python3 -c \"import socket;socket.create_connection(('{host}',{port}),{t});print('open')\" 2>/dev/null", timeout=t + 20) == "open"

    def peers(self, box, port):
        return self.sh(box, f"ss -tnH state established | awk '{{print $4}}' | grep ':{port}$' | sort -u")

    def download(self, url, seconds, file):
        self.sh("client", f"rm -f /w/{file}; nohup sh -c 'curl -s -m {seconds} {url} | wc -c > /w/{file}' >/dev/null 2>&1 &")

    def cut(self, box, *ips):
        self.sh(
            box,
            f"nft add table inet t; nft 'add chain inet t o {{ type filter hook output priority 0; }}'; nft add rule inet t o ip daddr {{ {', '.join(ips)} }} meta l4proto tcp reject with tcp reset",
        )

    def uncut(self, box):
        self.sh(box, "nft delete table inet t")

    def tag(self, box, port, tag):
        subprocess.run(["docker", "exec", "-d", f"qf{self.n}-{box}", "python3", "/f/lines/tag.py", str(port), tag])
        self.until(lambda: self.sh(box, f"ss -lntH 'sport = :{port}'"), 8)

    def untag(self, box, tag):
        self.sh(box, f"pkill -f 'tag.py [0-9]+ {tag}$'")
        time.sleep(0.2)

    # --- the panel
    def r(self, path, body=None, who="admin"):
        x = self.call(path, body, who=who, ok=False, timeout=200)
        return x["code"], x.get("msg", ""), x.get("data")

    def tunnel(self, name):
        return next((x for x in self.call("tunnel/list") if x["name"] == name), None)

    def rule(self, name):
        return next((x for x in self.call("forward/list") if x["name"] == name), None)

    def tunnel_body(self, name, ins, outs=(), hops=(), proto="tls", strategy="round", **k):
        one = lambda o, t: o if isinstance(o, dict) else {"nodeId": o, "chainType": t, "protocol": proto, "strategy": strategy}
        return {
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
            "inNodeId": [{"nodeId": x, "chainType": 1} for x in ins],
            "outNodeId": [one(o, 3) for o in outs],
            "chainNodes": [[one(o, 2) for o in h] for h in hops],
            **k,
        }

    def try_tunnel(self, *a, **k):
        return self.r("tunnel/create", self.tunnel_body(*a, **k))

    def mk_tunnel(self, name, *a, **k):
        x = self.try_tunnel(name, *a, **k)
        assert x[0] == 0, f"tunnel {name}: {x}"
        return self.tunnel(name)

    def edit_tunnel(self, which, **k):
        return self.r("tunnel/update", {**self.tunnel(which), "forwardMode": "agent", **k})

    def try_rule(self, name, tunnel, addr, port=None, **k):
        return self.r(
            "forward/create",
            {
                "name": name,
                "tunnelId": tunnel["id"] if isinstance(tunnel, dict) else tunnel,
                "inPort": port,
                "remoteAddr": addr,
                "strategy": "fifo",
                "proxyProtocol": 0,
                "proxyProtocolReceive": 0,
                "proxyProtocolSend": 0,
                **k,
            },
        )

    def mk_rule(self, name, *a, **k):
        x = self.try_rule(name, *a, **k)
        assert x[0] == 0, f"rule {name}: {x}"
        return self.rule(name)

    def edit_rule(self, which, **k):
        f = self.rule(which)
        return self.r(
            "forward/update",
            {
                **{
                    x: f[x]
                    for x in ("id", "name", "tunnelId", "inPort", "remoteAddr", "strategy", "proxyProtocol", "proxyProtocolReceive", "proxyProtocolSend")
                },
                **k,
            },
        )

    def drop(self, name, **k):
        return self.r("tunnel/delete-with-forwards", {"id": self.tunnel(name)["id"], "action": "delete_forwards", **k})

    def services(self, box):
        return [x["name"] + " " + x.get("addr", "") for x in (json.loads(self.sh(box, "cat /etc/qingzhou-agent/gost.json") or "{}").get("services") or [])]

    def diag(self, kind, i):
        return [
            (x["description"], x["success"])
            for x in (self.r(f"{kind}/diagnose", {("tunnelId" if kind == "tunnel" else "forwardId"): i})[2] or {}).get("results", [])
        ]

    def monitor(self, path, who="admin"):
        return json.loads(
            urllib.request.urlopen(urllib.request.Request(f"{self.base}/api/v1/monitor/{path}", headers={"Authorization": self.token(who)}), timeout=20).read()
        )

    # nodes, relays, subscriptions
    def mk_node(self, name, nid, **k):
        x = self.r(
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
        )
        assert x[0] == 0, f"node {name}: {x}"
        return self.node(x[2]["id"])

    def node(self, i):
        return next(x for x in self.call("inbound/list") if x["id"] == i)

    def edit_node(self, i, **k):
        v = self.node(i)
        b = {
            x: v.get(x)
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
                "outboundId",
                "splitRules",
                "outboundIpStrategy",
            )
        }
        b["security"] = {a: c for a, c in v["security"].items() if a != "acmeDnsSet"}
        return self.r("inbound/update", {**b, "expectedTime": v["updatedTime"], **k})

    def kernel(self, nid, kind="xray"):
        x = self.r("kernel/install", {"nodeId": nid, "kernelType": kind, "version": "latest"})
        return (
            x[0] == 0
            and self.until(lambda: any(k["nodeId"] == nid and k["kernelType"] == kind and k["status"] == "running" for k in self.call("kernel/list")), 60),
            x,
        )

    def mk_sub(self, name, inbounds, **group):
        g = self.call("subscription/group/save", {"name": name, "sourceAll": False, "inboundIds": inbounds, "sourceIds": [], "options": group})
        return self.call(
            "subscription/save",
            {
                "name": name,
                "groupIds": [g if isinstance(g, int) else g["id"]],
                "options": {},
                "expireTime": 0,
                "enabled": True,
                "trafficLimit": 0,
                "resetDay": 0,
                "remark": "",
            },
        )["token"]

    def use(self, token, only="", client="subclient.py"):
        """{name: (entry server, port, server the traffic came out of)} for every line of the subscription, with a real Xray or sing-box."""
        r = self.sh("client", f"python3 /f/lines/{client} http://{self.ip(self.box_)}:6365 {token} http://{self.ip('target')}/ '{only}'", timeout=100)
        try:
            d = json.loads(r.split("\n")[-1])
        except ValueError:
            return {"error": r[-300:]}
        return {k: (self.name(v[-3]), v[-2], self.name(v[-1].replace("exit=", "")) if "exit=" in v[-1] else v[-1]) for k, v in d.items()}

    def relay(self, name):
        return next((x for x in self.call("inbound/relay/list", {"inboundId": 0}) if x["name"] == name), None)

    def mk_relay(self, node, tunnel, name, **k):
        return self.r("inbound/relay/create", {"inboundId": node, "tunnelId": self.tunnel(tunnel)["id"], "name": name, **k})
