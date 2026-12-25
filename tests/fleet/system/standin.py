"""Stand-ins for everything the panel asks on the internet; runs in the client container.
HTTP :8080  /hook*            webhook receiver (every request is appended to /w/rec.jsonl)
            /bot<tok>/...     Telegram Bot API
            /gistapi/...      GitHub's Gist API (gists in memory, revisions kept)
HTTPS :443  github.com, api.github.com, api.telegram.org, challenges.cloudflare.com (certificate of the test CA)
Behaviour comes from /w/ctl.json, read on every request:
  hook_status, hook_delay, refuse [events the webhook answers with 500], gist_fail (status), gh_user {id,login}, releases [..], down [hosts]"""

import http.server, json, os, ssl, threading, time, hashlib, urllib.parse

LOCK = threading.Lock()
GISTS = {}
REL = "/w/releases"


def ctl():
    try:
        return json.load(open("/w/ctl.json"))
    except Exception:
        return {}


def rec(kind, **k):
    with LOCK, open("/w/rec.jsonl", "a") as f:
        f.write(json.dumps({"kind": kind, "at": time.time(), **k}, ensure_ascii=False) + "\n")


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def out(self, status, body=b"", ctype="application/json", headers=()):
        if not isinstance(body, bytes):
            body = json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        for k, v in headers:
            self.send_header(k, v)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        return self.rfile.read(n) if n else b""

    def handle_any(self):
        c = ctl()
        host = (self.headers.get("Host") or "").split(":")[0]
        path, _, query = self.path.partition("?")
        data = self.body()
        auth = self.headers.get("Authorization") or ""
        if host in c.get("down", []) + c.get("down_for", {}).get(self.client_address[0], []):
            self.close_connection = True
            self.connection.close()
            return
        if path.startswith("/ghproxy/"):  # a public accelerator: <address>/https://github.com/...
            u = urllib.parse.urlsplit(path[9:].replace("https:/", "https://", 1) if "://" not in path[9:20] else path[9:])
            rec("proxy", path=self.path)
            host, path = u.hostname, u.path
        if path.startswith("/hook"):
            rec("hook", path=self.path, method=self.command, headers=dict(self.headers), body=data.decode(errors="replace"))
            m = (
                500
                if any(f'"event":"{e}"' in data.decode(errors="replace") for e in c.get("refuse", []))
                else {"/hook-500": 500, "/hook-302": 302, "/hook-204": 204}.get(path)
            )
            time.sleep(11 if path == "/hook-slow" else c.get("hook_delay", 0))
            return self.out(m or c.get("hook_status", 200), b"" if m == 204 else {"ok": True})
        if path.startswith("/bot") and path.endswith("/sendMessage"):
            tok = path[4:-12]
            d = json.loads(data or b"{}")
            rec("telegram", host=host, token=tok, body=d)
            if tok != "123456:GOOD":
                return self.out(401, {"ok": False, "error_code": 401, "description": "Unauthorized"})
            if str(d.get("chat_id")) != "777":
                return self.out(400, {"ok": False, "error_code": 400, "description": "Bad Request: chat not found"})
            return self.out(200, {"ok": True, "result": {"message_id": 1}})
        if path.startswith("/gistapi") or host == "api.github.com" and path.startswith("/gists"):
            return self.gist(c, path.replace("/gistapi", "", 1), query, data, auth)
        if host == "challenges.cloudflare.com":
            q = urllib.parse.parse_qs(data.decode())
            rec("turnstile", form={k: v[0] for k, v in q.items()})
            return self.out(200, {"success": q.get("response", [""])[0].startswith("good-") and q.get("secret", [""])[0] == "sec-1"})
        if host == "github.com":
            return self.github(c, path, query, data)
        if host == "api.github.com":
            return self.ghapi(c, path, query, auth)
        rec("other", host=host, path=self.path)
        self.out(404, {"message": "Not Found"})

    def gist(self, c, path, query, data, auth):
        rec("gist", method=self.command, path=path, auth=auth, size=len(data))
        if c.get("gist_fail"):
            return self.out(c["gist_fail"], {"message": "stand-in failure"})
        if auth == "Bearer ghp_FAILTOKEN1234567890" and (self.command != "GET" or "per_page" not in query):
            return self.out(500, {"message": "stand-in failure"})
        if auth not in ("Bearer ghp_GOODTOKEN1234567890", "Bearer ghp_FAILTOKEN1234567890"):
            return self.out(401, {"message": "Bad credentials"})
        p = [x for x in path.split("/") if x]

        def doc(g, rev=None):
            revs = g["revs"]
            r = revs[-1] if rev is None else next((x for x in revs if x["version"] == rev), None)
            if r is None:
                return None
            content = r["content"]
            big = len(content) > c.get("gist_truncate", 1000000)
            files = {
                "qingzhou-backup.json": {
                    "filename": "qingzhou-backup.json",
                    "size": len(content),
                    "truncated": big,
                    "content": content[:1000] if big else content,
                    "raw_url": f"http://{self.headers.get('Host')}/gistapi/raw/{g['id']}/{r['version']}",
                }
            }
            return {
                "id": g["id"],
                "html_url": "https://gist.github.com/" + g["id"],
                "public": g["public"],
                "description": g["description"],
                "files": files,
                "history": [{"version": x["version"], "committed_at": x["at"]} for x in reversed(revs)],
            }

        def add(g, d):
            f = d["files"]["qingzhou-backup.json"]["content"]
            n = len(g["revs"]) + 1
            g["revs"].append(
                {"version": hashlib.sha1(f'{g["id"]}{n}'.encode()).hexdigest(), "at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "content": f}
            )

        if p[:1] == ["raw"]:
            g = GISTS.get(p[1])
            r = next((x for x in g["revs"] if x["version"] == p[2]), None) if g else None
            return self.out(200, r["content"].encode(), "text/plain") if r else self.out(404, {"message": "Not Found"})
        if p == ["gists"] and self.command == "GET":
            return self.out(200, [])
        if p == ["gists"] and self.command == "POST":
            d = json.loads(data)
            g = {"id": "g%04d" % (len(GISTS) + 1), "public": d.get("public"), "description": d.get("description"), "revs": []}
            GISTS[g["id"]] = g
            add(g, d)
            return self.out(201, doc(g))
        g = GISTS.get(p[1]) if len(p) > 1 else None
        if not g or g["id"] in c.get("gist_deleted", []):
            return self.out(404, {"message": "Not Found"})
        if self.command == "PATCH":
            add(g, json.loads(data))
            return self.out(200, doc(g))
        d = doc(g, p[2] if len(p) > 2 else None)
        return self.out(200, d) if d else self.out(404, {"message": "Not Found"})

    def github(self, c, path, query, data):
        rec("github", method=self.command, path=path, query=query, body=data.decode(errors="replace"))
        if path == "/login/oauth/access_token":
            q = {k: v[0] for k, v in urllib.parse.parse_qs(data.decode()).items()}
            if q.get("code", "").startswith("good") and q.get("client_secret") == "gh-secret":
                return self.out(200, {"access_token": "gho_" + q["code"], "token_type": "bearer", "scope": ""})
            return self.out(200, {"error": "bad_verification_code", "error_description": "The code passed is incorrect or expired."})
        p = [x for x in path.split("/") if x]
        repo = "/".join(p[:2])
        if p[2:] == ["releases", "latest"]:
            t = c.get("latest", {}).get(repo) or c.get("latest", {}).get("*")
            return self.out(302, b"", headers=[("Location", f"https://github.com/{repo}/releases/tag/{t}")]) if t else self.out(404)
        if p[2:4] == ["releases", "tag"]:
            return self.out(200, b"tag page", "text/html")
        if p[2:4] == ["releases", "download"] and len(p) == 6:
            f = f"{REL}/{p[4]}/{p[5]}"
            if not os.path.isfile(f):
                return self.out(404, b"Not Found", "text/plain")
            size = os.path.getsize(f)
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(size))
            self.end_headers()
            if self.command == "HEAD":
                return
            slow = c.get("slow", 0)
            with open(f, "rb") as s:
                while b := s.read(1 << 20):
                    self.wfile.write(b)
                    time.sleep(slow)
            return
        self.out(404, b"Not Found", "text/plain")

    def ghapi(self, c, path, query, auth):
        rec("ghapi", method=self.command, path=path, query=query, auth=auth)
        if c.get("api_fail"):
            return self.out(c["api_fail"], {"message": "API rate limit exceeded for 1.2.3.4."})
        if path == "/user":
            return self.out(200, c.get("gh_user", {"id": 4242, "login": "octo-owner"}))
        p = [x for x in path.split("/") if x]
        repo = "/".join(p[1:3])
        if p[0] == "repos" and len(p) == 3:
            return (
                self.out(200, {"full_name": repo})
                if auth == "Bearer ghp_RELEASE"
                else self.out(401, {"message": "Bad credentials"}) if auth == "Bearer ghp_BAD" else self.out(404, {"message": "Not Found"})
            )
        rel = [r for r in c.get("releases", []) if r.get("repo", "*") in ("*", repo)]
        if p[3:] == ["releases"]:
            return self.out(200, rel)
        if p[3:] == ["releases", "latest"]:
            r = c.get("theme_release", {}).get(repo)
            return self.out(200, r) if r else self.out(404, {"message": "Not Found"})
        if p[3:5] == ["releases", "tags"]:
            r = next((r for r in rel if r["tag_name"] == p[5]), None)
            return self.out(200, r) if r else self.out(404, {"message": "Not Found"})
        self.out(404, {"message": "Not Found"})

    do_GET = do_POST = do_PATCH = do_HEAD = do_DELETE = handle_any

    def log_message(self, *a):
        pass


class S(http.server.ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True


s = S(("", 443), H)
x = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
x.load_cert_chain("/f/.work/ca/srv.pem", "/f/.work/ca/srv.key")
s.socket = x.wrap_socket(s.socket, server_side=True)
threading.Thread(target=s.serve_forever, daemon=True).start()
S(("", 8080), H).serve_forever()
