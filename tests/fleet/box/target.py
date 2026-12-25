import http.server, time


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path.startswith("/drip/"):
            n = int(float(self.path[6:]) * 10)
            self.send_response(200)
            self.send_header("Content-Length", str(n * 50000))
            self.end_headers()
            for _ in range(n):
                self.wfile.write(b"x" * 50000)
                self.wfile.flush()
                time.sleep(0.1)
            return
        n = int(self.path[6:]) if self.path.startswith("/size/") else 0
        body = b"x" * n if n else (f'exit={self.client_address[0]} host={self.headers.get("Host")}\n').encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


http.server.ThreadingHTTPServer(("", 80), H).serve_forever()
