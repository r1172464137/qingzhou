"""Runs in the client container: client.py <file.json>. Each test: {name, engine: xray|singbox, outbounds: [...], target, udp: bool, host}.
Starts the real client program with a local SOCKS port, fetches http://target/ (TCP) and sends a datagram to target:9000 (UDP)."""

import concurrent.futures as cf, json, os, socket, struct, subprocess, sys, tempfile, time

XRAY = os.environ.get("XRAY", "/f/.work/kernels/xray/26.7.28/xray")
SB = os.environ.get("SB", "/w/sing-box")


def udp(port, host, dport, n=3, data=b"ping-udp"):
    try:
        c = socket.create_connection(("127.0.0.1", port), 5)
        c.settimeout(8)
        c.sendall(b"\5\1\0")
        if c.recv(2) != b"\5\0":
            return "socks auth refused"
        c.sendall(b"\5\3\0\1\0\0\0\0\0\0")
        r = c.recv(300)
        if len(r) < 10 or r[1]:
            return f"associate refused {r[:4].hex()}"
        rport = struct.unpack(">H", r[-2:])[0]
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.settimeout(2.5)
        try:
            head = b"\0\0\0\1" + socket.inet_aton(host)
        except OSError:
            head = b"\0\0\0\3" + bytes([len(host)]) + host.encode()
        for _ in range(n):
            s.sendto(head + struct.pack(">H", dport) + data, ("127.0.0.1", rport))
            try:
                d = s.recv(3000)
                if d.endswith(data):
                    return "ok"
            except socket.timeout:
                pass
        return "no answer"
    except Exception as e:
        return repr(e)


def run(t, port):
    d = tempfile.mkdtemp()
    f = d + "/c.json"
    log = d + "/log"
    if t["engine"] == "xray":
        cfg = {
            "log": {"loglevel": "info"},
            "inbounds": [{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": {"udp": True}}],
            "outbounds": t["outbounds"],
        }
        cmd = [t.get("bin", XRAY), "run", "-c", f]
    else:
        cfg = {
            "log": {"level": "debug"},
            "inbounds": [{"type": "mixed", "tag": "in", "listen": "127.0.0.1", "listen_port": port}],
            "outbounds": t["outbounds"] + [{"type": "direct", "tag": "direct"}],
            "route": {"final": t.get("tag") or t["outbounds"][0]["tag"], "default_domain_resolver": "local"},
            "dns": {"servers": [{"type": "local", "tag": "local"}]},
        }
        if t.get("endpoints"):
            cfg["endpoints"] = t["endpoints"]
        cmd = [SB, "run", "-c", f]
    json.dump(cfg, open(f, "w"))
    env = {**os.environ, **({"SSL_CERT_FILE": "/w/ca.pem"} if os.path.exists("/w/ca.pem") else {})}
    p = subprocess.Popen(cmd, stdout=open(log, "w"), stderr=subprocess.STDOUT, cwd=d, env=env)
    out = {"name": t["name"]}
    try:
        for _ in range(100):
            try:
                socket.create_connection(("127.0.0.1", port), 1).close()
                break
            except OSError:
                time.sleep(0.1)
            if p.poll() is not None:
                out["tcp"] = "client did not start"
                break
        else:
            out["tcp"] = "client did not start"
        if "tcp" not in out:
            url = t.get("url") or f"http://{t['target']}/"
            r = subprocess.run(["curl", "-s", "-g", "-m", str(t.get("wait", 10)), "-x", f"socks5h://127.0.0.1:{port}", url], capture_output=True, text=True)
            out["tcp"] = r.stdout.strip()[:120] or f"failed({r.returncode})"
            if t.get("udp"):
                out["udp"] = udp(port, t.get("udpHost", t["target"]), 9000)
            if t.get("size"):
                r = subprocess.run(
                    [
                        "curl",
                        "-s",
                        "-m",
                        "30",
                        "-o",
                        "/dev/null",
                        "-w",
                        "%{size_download}",
                        "-x",
                        f"socks5h://127.0.0.1:{port}",
                        f"http://{t['target']}/size/{t['size']}",
                    ],
                    capture_output=True,
                    text=True,
                )
                out["size"] = r.stdout
    finally:
        p.terminate()
        try:
            p.wait(5)
        except subprocess.TimeoutExpired:
            p.kill()
    if t.get("log") or "exit=" not in out["tcp"] or out.get("udp", "ok") != "ok":
        out["log"] = open(log, errors="replace").read()[-1500:]
    return out


if __name__ == "__main__":
    tests = json.load(open(sys.argv[1]))
    base = int(sys.argv[2]) if len(sys.argv) > 2 else 21000
    with cf.ThreadPoolExecutor(6) as ex:
        print(json.dumps(list(ex.map(lambda x: run(x[1], base + x[0]), enumerate(tests)))))
