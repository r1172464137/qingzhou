"""In the client: sbone.py <profile.json> <node> <relay> <port> [host]: one landing node through one relay, nothing else. Prints who the target saw."""

import json, subprocess, sys, time

B = "/f/.work/kernels/singbox/latest/sing-box"
f, node, relay, port = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])
host = sys.argv[5] if len(sys.argv) > 5 else "example.test"
d = json.load(open(f))
o = {x["tag"]: x for x in d["outbounds"]}
a = o[node]
obs = [a]
if relay != "-":
    a["detour"] = relay
    b = o[relay]
    b.pop("detour", None)
    obs.append(b)
else:
    a.pop("detour", None)
json.dump(
    {
        "log": {"level": "debug", "timestamp": True},
        "inbounds": [{"type": "mixed", "listen": "127.0.0.1", "listen_port": port}],
        "outbounds": obs,
        "route": {"final": node},
    },
    open("/tmp/one.json", "w"),
)
p = subprocess.Popen([B, "run", "-c", "/tmp/one.json"], stdout=open("/tmp/one.log", "w"), stderr=subprocess.STDOUT)
time.sleep(1.2)
r = subprocess.run(["curl", "-s", "-m", "6", "-x", f"socks5h://127.0.0.1:{port}", f"http://{host}/"], capture_output=True, text=True).stdout
print(r.strip() or "nothing")
p.terminate()
p.wait()
