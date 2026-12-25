"""In the client: sbload.py <profile.json> <base port> <bytes>: downloads the same amount through every node; prints node, bytes, who the target saw."""

import json, subprocess, sys, time

B = "/f/.work/kernels/singbox/latest/sing-box"
d = json.load(open(sys.argv[1]))
base, size = int(sys.argv[2]), int(sys.argv[3])
nodes = [o for o in d["outbounds"] if o["type"] not in ("selector", "urltest", "direct", "block", "dns")]
for o in nodes:
    if o["type"] == "vmess":
        o["security"] = "aes-128-gcm"
c = {
    "log": {"level": "error"},
    "inbounds": [{"type": "mixed", "tag": f"i{n}", "listen": "127.0.0.1", "listen_port": base + n} for n in range(len(nodes))],
    "outbounds": nodes,
    "route": {"rules": [{"inbound": [f"i{n}"], "action": "route", "outbound": o["tag"]} for n, o in enumerate(nodes)]},
}
json.dump(c, open("/tmp/load.json", "w"))
p = subprocess.Popen([B, "run", "-c", "/tmp/load.json"], stdout=open("/tmp/load.log", "w"), stderr=subprocess.STDOUT)
time.sleep(1.2)
out = {}
for n, o in enumerate(nodes):
    q = lambda path, *a: subprocess.run(
        ["curl", "-s", "-m", "15", *a, "-x", f"socks5h://127.0.0.1:{base + n}", "http://example.test" + path], capture_output=True, text=True
    ).stdout
    who = q("/")
    got = q(f"/size/{size}", "-o", "/dev/null", "-w", "%{size_download}")
    out[o["tag"]] = [who.split("exit=")[-1].split(" ")[0] if "exit=" in who else "", int(got or 0)]
p.terminate()
p.wait()
print(json.dumps(out, ensure_ascii=False))
print(open("/tmp/load.log").read()[-300:], file=sys.stderr)
