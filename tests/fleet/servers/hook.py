"""Webhook receiver: hook.py <port> <logfile>; also answers GET with the log."""

import http.server, sys

port, log = int(sys.argv[1]), sys.argv[2]


class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        b = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        open(log, "ab").write(b + b"\n")
        self.send_response(200)
        self.end_headers()

    def log_message(self, *a):
        pass


http.server.ThreadingHTTPServer(("", port), H).serve_forever()
