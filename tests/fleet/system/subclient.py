"""In the client: takes a subscription like an app (User-Agent v2rayN), connects through each VLESS node with Xray.
subclient.py <subscription url> [url to open] [seconds of a long download] -> JSON {node name: what came back}"""

import base64, json, subprocess, sys, tempfile, time, urllib.parse, urllib.request, urllib.error

url, target, drip = sys.argv[1], (sys.argv[2:3] or ["http://25.25.0.0/"])[0], int((sys.argv[3:4] or ["0"])[0])
try:
    body = urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "v2rayN/7"}), timeout=15).read().decode()
except urllib.error.HTTPError as e:
    print(json.dumps({"ERROR": f"HTTP {e.code}"}))
    sys.exit()
except Exception as e:
    print(json.dumps({"ERROR": repr(e)}))
    sys.exit()
try:
    body = base64.b64decode(body + "=" * (-len(body) % 4), validate=True).decode()
except Exception:
    pass
uris, obs, ins, rules, names = [l for l in body.splitlines() if l.startswith("vless://")], [], [], [], []
for i, uri in enumerate(uris):
    u = urllib.parse.urlsplit(uri)
    q = {k: v[0] for k, v in urllib.parse.parse_qs(u.query).items()}
    names.append(urllib.parse.unquote(u.fragment))
    st = {"network": q.get("type", "tcp"), "security": q.get("security", "none")}
    if st["security"] == "reality":
        st["realitySettings"] = {
            "serverName": q["sni"],
            "fingerprint": q.get("fp", "chrome"),
            "publicKey": q["pbk"],
            "shortId": q.get("sid", ""),
            "spiderX": q.get("spx", ""),
        }
    user = {"id": urllib.parse.unquote(u.username), "encryption": q.get("encryption", "none")}
    if q.get("flow"):
        user["flow"] = q["flow"]
    obs.append({"tag": f"o{i}", "protocol": "vless", "settings": {"vnext": [{"address": u.hostname, "port": u.port, "users": [user]}]}, "streamSettings": st})
    ins.append({"tag": f"i{i}", "listen": "127.0.0.1", "port": 0, "protocol": "socks", "settings": {"udp": True}})
    rules.append({"inboundTag": [f"i{i}"], "outboundTag": f"o{i}"})
if not uris:
    print("{}")
    sys.exit()
import socket

for i in ins:
    with socket.socket() as k:
        k.bind(("127.0.0.1", 0))
        i["port"] = k.getsockname()[1]
d = tempfile.mkdtemp()
json.dump({"log": {"loglevel": "warning"}, "inbounds": ins, "outbounds": obs, "routing": {"rules": rules}}, open(d + "/c.json", "w"))
p = subprocess.Popen(["/f/.work/kernels/xray/26.7.28/xray", "run", "-c", d + "/c.json"], stdout=open(d + "/log", "w"), stderr=subprocess.STDOUT)
for _ in range(150):
    if b"started" in open(d + "/log", "rb").read():
        break
    time.sleep(0.1)
out = {}
try:
    for n, i in zip(names, ins):
        if drip:
            t = time.time()
            r = subprocess.run(
                [
                    "curl",
                    "-s",
                    "-m",
                    str(drip + 15),
                    "-o",
                    "/dev/null",
                    "-w",
                    "%{size_download} %{exitcode} %{time_total}",
                    "-x",
                    f"socks5h://127.0.0.1:{i['port']}",
                    f"{target}drip/{drip}",
                ],
                capture_output=True,
                text=True,
            ).stdout.split()
            out[n] = {"bytes": int(r[0]), "curl": int(r[1]), "seconds": float(r[2])}
        else:
            r = subprocess.run(["curl", "-s", "-m", "8", "-x", f"socks5h://127.0.0.1:{i['port']}", target], capture_output=True, text=True)
            out[n] = r.stdout.split("exit=")[-1].split(" ")[0] if "exit=" in r.stdout else f"failed ({r.returncode})"
finally:
    p.terminate()
print(json.dumps(out, ensure_ascii=False))
