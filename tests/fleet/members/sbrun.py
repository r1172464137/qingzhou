"""In the client: sbrun.py <profile.json> <base port> [host]. Checks a sing-box profile as it is, then connects through every node of it, each on its own port, and through the profile's own selection."""

import json, subprocess, sys, time

B = "/f/.work/kernels/singbox/latest/sing-box"
f, base = sys.argv[1], int(sys.argv[2])
host = sys.argv[3] if len(sys.argv) > 3 else "example.test"
r = subprocess.run([B, "check", "-c", f], capture_output=True, text=True)
print("CHECK", "ok" if r.returncode == 0 else "failed: " + r.stderr.strip()[-300:])
d = json.load(open(f))
nodes = [o["tag"] for o in d["outbounds"] + d.get("endpoints", []) if o["type"] not in ("selector", "urltest", "direct", "block", "dns")]
c = json.loads(json.dumps(d))
c["inbounds"] = [{"type": "mixed", "tag": f"i{n}", "listen": "127.0.0.1", "listen_port": base + n} for n in range(len(nodes))] + [
    {"type": "mixed", "tag": "own", "listen": "127.0.0.1", "listen_port": base + len(nodes)}
]
rt = c.setdefault("route", {})
rt.pop("auto_detect_interface", None)
rt["rules"] = [{"inbound": [f"i{n}"], "action": "route", "outbound": t} for n, t in enumerate(nodes)] + rt.get("rules", [])
json.dump(c, open("/tmp/sb.json", "w"))
p = subprocess.Popen([B, "run", "-c", "/tmp/sb.json"], stdout=open("/tmp/sb.log", "w"), stderr=subprocess.STDOUT)
time.sleep(1.2)
if p.poll() is not None:
    print("RUN failed:", open("/tmp/sb.log").read()[-400:])
    sys.exit()
for n, t in enumerate(nodes + ["(own rules)"]):
    r = subprocess.run(["curl", "-s", "-m", "6", "-x", f"socks5h://127.0.0.1:{base + n}", f"http://{host}/"], capture_output=True, text=True).stdout
    print(f'NODE {t}\t{r.split("exit=")[-1].split(" ")[0] if "exit=" in r else "nothing " + r[:40]}')
p.terminate()
p.wait()
log = open("/tmp/sb.log").read()
print("LOG", log[-600:])
