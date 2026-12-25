"""In the client container: subclient.py <panel url> <token> [url to fetch] [only names containing] - connects through every VLESS node of a subscription, prints one JSON object {name: [host, port, answer]}."""

import base64, json, socket, subprocess, sys, tempfile, time, urllib.parse, urllib.request, concurrent.futures as cf

panel, token = sys.argv[1], sys.argv[2]
url = sys.argv[3] if len(sys.argv) > 3 else "http://target/"
only = sys.argv[4] if len(sys.argv) > 4 else ""
body = urllib.request.urlopen(urllib.request.Request(f"{panel}/s/{token}", headers={"User-Agent": "v2rayN/7"}), timeout=10).read().decode()
try:
    text = base64.b64decode(body + "=" * (-len(body) % 4), validate=True).decode()
except Exception:
    text = body


def outbound(uri):
    u = urllib.parse.urlsplit(uri)
    q = {k: v[0] for k, v in urllib.parse.parse_qs(u.query).items()}
    name = urllib.parse.unquote(u.fragment)
    if u.scheme != "vless":
        return name, u, None
    user = {"id": urllib.parse.unquote(u.username), "encryption": q.get("encryption", "none")}
    if q.get("flow"):
        user["flow"] = q["flow"]
    st = {"network": q.get("type", "tcp"), "security": q.get("security", "none")}
    if st["security"] == "reality":
        st["realitySettings"] = {
            "serverName": q["sni"],
            "fingerprint": q.get("fp", "chrome"),
            "publicKey": q["pbk"],
            "shortId": q.get("sid", ""),
            "spiderX": q.get("spx", ""),
        }
    if st["network"] == "ws":
        st["wsSettings"] = {"path": q.get("path", "/")}
    return name, u, {"protocol": "vless", "settings": {"vnext": [{"address": u.hostname, "port": u.port, "users": [user]}]}, "streamSettings": st}


def free_port():
    """Several of these clients run at the same time."""
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def through(uri):
    name, u, ob = outbound(uri)
    port = free_port()
    if not ob:
        return name, [u.hostname, u.port, "skipped " + u.scheme]
    d = tempfile.mkdtemp()
    f = d + "/c.json"
    json.dump(
        {
            "log": {"loglevel": "warning"},
            "inbounds": [{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": {"udp": True}}],
            "outbounds": [ob],
        },
        open(f, "w"),
    )
    p = subprocess.Popen(["/f/.work/kernels/xray/26.7.28/xray", "run", "-c", f], stdout=open(d + "/log", "w"), stderr=subprocess.STDOUT)
    try:
        for _ in range(60):
            if b"started" in open(d + "/log", "rb").read():
                break
            time.sleep(0.1)
        r = subprocess.run(["curl", "-s", "-m", "8", "-x", f"socks5h://127.0.0.1:{port}", url], capture_output=True, text=True)
        return name, [u.hostname, u.port, r.stdout.strip().split(" host=")[0][:80] or f"failed({r.returncode})"]
    finally:
        p.terminate()
        p.wait()


uris = [l for l in text.splitlines() if "://" in l]
out = {}
with cf.ThreadPoolExecutor(6) as ex:
    jobs = []
    for x in uris:
        if only and only not in urllib.parse.unquote(x):
            continue
        jobs.append(ex.submit(through, x))
    for j in jobs:
        k, v = j.result()
        out[k] = v
print(json.dumps(out, ensure_ascii=False))
