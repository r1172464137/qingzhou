"""In the client: asks the target through every node of a subscription, 4 times a second for N seconds; prints per node how many came back and the gaps.
watch.py <subscription url> <url> <seconds> [direct url ...]   Direct urls (forwarding rules) are asked as well."""

import base64, json, socket, subprocess, sys, tempfile, threading, time, urllib.parse, urllib.request

url, target, secs = sys.argv[1], sys.argv[2], float(sys.argv[3])
body = urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "v2rayN/7"}), timeout=15).read().decode()
body = base64.b64decode(body + "=" * (-len(body) % 4)).decode()
obs, ins, rules, jobs = [], [], [], [("rule " + str(i + 1), None, u) for i, u in enumerate(sys.argv[4:])]
for i, uri in enumerate(l for l in body.splitlines() if l.startswith("vless://")):
    u = urllib.parse.urlsplit(uri)
    with socket.socket() as k:
        k.bind(("127.0.0.1", 0))
        port = k.getsockname()[1]
    obs.append(
        {
            "tag": f"o{i}",
            "protocol": "vless",
            "settings": {"vnext": [{"address": u.hostname, "port": u.port, "users": [{"id": u.username, "encryption": "none"}]}]},
            "streamSettings": {"network": "tcp"},
        }
    )
    ins.append({"tag": f"i{i}", "listen": "127.0.0.1", "port": port, "protocol": "socks"})
    rules.append({"inboundTag": [f"i{i}"], "outboundTag": f"o{i}"})
    jobs.append((urllib.parse.unquote(u.fragment), port, target))
d = tempfile.mkdtemp()
json.dump({"log": {"loglevel": "warning"}, "inbounds": ins, "outbounds": obs, "routing": {"rules": rules}}, open(d + "/c.json", "w"))
p = subprocess.Popen(["/f/.work/kernels/xray/26.7.28/xray", "run", "-c", d + "/c.json"], stdout=open(d + "/log", "w"), stderr=subprocess.STDOUT)
while b"started" not in open(d + "/log", "rb").read():
    time.sleep(0.1)
out, t0 = {}, time.time()


def one(name, port, u):
    res = []
    while time.time() - t0 < secs:
        t = time.time() - t0
        r = subprocess.run(["curl", "-s", "-m", "2", *(["-x", f"socks5h://127.0.0.1:{port}"] if port else []), u], capture_output=True, text=True)
        res.append((round(t, 1), "exit=" in r.stdout))
        time.sleep(0.25)
    gaps, start = [], None
    for t, ok in res:
        if not ok and start is None:
            start = t
        if ok and start is not None:
            gaps.append([start, t])
            start = None
    if start is not None:
        gaps.append([start, None])
    out[name] = {"asked": len(res), "failed": sum(not ok for _, ok in res), "gaps": gaps}


T = [threading.Thread(target=one, args=j) for j in jobs]
[t.start() for t in T]
[t.join() for t in T]
p.terminate()
print(json.dumps(out, ensure_ascii=False))
