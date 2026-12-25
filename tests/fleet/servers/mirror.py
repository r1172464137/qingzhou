"""Small web server in the target container: mirror.py <port> <folder>...
Stands in for a GitHub mirror (panel setting GitHub 加速) and serves test files. <file>.head next to a file adds response headers. Log: /tmp/requests-<port>.log
"""

import http.server, os, sys

port, roots = int(sys.argv[1]), sys.argv[2:]


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        p = self.path.split("?")[0]
        f = next((r + p for r in roots if os.path.isfile(r + p)), None)
        if p.endswith("/install.sh"):
            f = "/f/.work/install.sh"
        elif "/qingzhou-agent-" in p:
            f = None if os.path.exists("/tmp/no-agent") else "/f/.work/bin/qingzhou-agent"
        open(f"/tmp/requests-{port}.log", "a").write(f"{self.path} | {self.headers.get('User-Agent')} | {'200' if f else '404'}\n")
        if not f:
            self.send_response(404)
            self.end_headers()
            self.wfile.write(b"<html>Not Found</html>")
            return
        body = open(f, "rb").read()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        if os.path.exists(f + ".head"):
            for l in open(f + ".head").read().splitlines():
                self.send_header(*l.split(": ", 1))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


http.server.ThreadingHTTPServer(("", port), H).serve_forever()
