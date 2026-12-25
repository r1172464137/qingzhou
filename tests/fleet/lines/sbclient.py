"""In the client container: sbclient.py <panel url> <token> <url> [filter] - connects through every node of a sing-box subscription; prints {tag: [type, server, port, answer]}. Needs /w/sing-box."""

import json, subprocess, sys, time, urllib.request

panel, token, url = sys.argv[1:4]
only = sys.argv[4] if len(sys.argv) > 4 else ""
d = json.load(urllib.request.urlopen(urllib.request.Request(f"{panel}/s/{token}?format=singbox", headers={"User-Agent": "sing-box 1.14.0"}), timeout=10))
obs = [o for o in d["outbounds"] + d.get("endpoints", []) if o["type"] not in ("selector", "urltest", "direct", "block", "dns") and only in o["tag"]]
deps = [o for o in d["outbounds"] if o["type"] == "shadowtls" and o not in obs]
cfg = {
    "log": {"level": "error"},
    "inbounds": [{"type": "mixed", "tag": f"i{n}", "listen": "127.0.0.1", "listen_port": 32000 + n} for n in range(len(obs))],
    "outbounds": [o for o in obs + deps if o["type"] != "wireguard"] + [{"type": "direct", "tag": "direct"}],
    "route": {"rules": [{"inbound": [f"i{n}"], "action": "route", "outbound": o["tag"]} for n, o in enumerate(obs)], "default_domain_resolver": "local"},
    "dns": {"servers": [{"type": "local", "tag": "local"}]},
}
json.dump(cfg, open("/tmp/sb.json", "w"))
p = subprocess.Popen(["/w/sing-box", "run", "-c", "/tmp/sb.json"], stdout=open("/tmp/sb.log", "w"), stderr=subprocess.STDOUT)
time.sleep(1.5)
out = {}
try:
    for n, o in enumerate(obs):
        r = subprocess.run(["curl", "-s", "-m", "8", "-x", f"socks5h://127.0.0.1:{32000 + n}", url], capture_output=True, text=True)
        out[o["tag"]] = [o["type"], o.get("server"), o.get("server_port"), r.stdout.strip().split(" host=")[0][:60] or f"failed({r.returncode})"]
finally:
    p.terminate()
    p.wait()
print(open("/tmp/sb.log").read()[-500:])
print(json.dumps(out, ensure_ascii=False))
