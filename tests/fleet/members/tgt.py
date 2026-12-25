"""More services for the target container: HTTP on several ports, HTTPS on 443 / 8443, UDP that answers who asked (9001, 443, 53)."""

import http.server, socket, ssl, subprocess, os, threading


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_GET(self):
        b = f'exit={self.client_address[0]} port={self.server.server_port} host={self.headers.get("Host")}\n'.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        left = n
        while left:
            left -= len(self.rfile.read(min(left, 65536)))
        b = f"exit={self.client_address[0]} got={n}\n".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    do_PUT = do_POST

    def log_message(self, *a):
        pass


def http_on(port, tls=None):
    s = http.server.ThreadingHTTPServer(("", port), H)
    if tls:
        s.socket = tls.wrap_socket(s.socket, server_side=True, do_handshake_on_connect=False)
    threading.Thread(target=s.serve_forever, daemon=True).start()


def udp_on(port):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("", port))

    def run():
        while True:
            d, a = s.recvfrom(2000)
            s.sendto(f"exit={a[0]} port={port} ".encode() + d[:20], a)

    threading.Thread(target=run, daemon=True).start()


def tcp_on(port):
    s = socket.create_server(("", port), reuse_port=True)

    def one(c, a):
        try:
            d = c.recv(2000)
            c.sendall(f"exit={a[0]} len={len(d)} ".encode())
            c.recv(10)
        except OSError:
            pass
        c.close()

    def run():
        while True:
            threading.Thread(target=one, args=s.accept(), daemon=True).start()

    threading.Thread(target=run, daemon=True).start()


if not os.path.exists("/tmp/t.pem"):
    subprocess.run(
        "openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout /tmp/t.key -out /tmp/t.pem -days 90 -subj /CN=www.site.test -addext subjectAltName=DNS:www.site.test,DNS:site.test",
        shell=True,
        check=True,
        capture_output=True,
    )
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
c.load_cert_chain("/tmp/t.pem", "/tmp/t.key")
c.set_alpn_protocols(["h2", "http/1.1"][1:])


class Files(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with open("/w/www.log", "a") as l:
            l.write(f'{self.path} | {self.headers.get("User-Agent")}\n')
        f = "/w/www" + self.path.split("?")[0]
        if not os.path.isfile(f):
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        b = open(f, "rb").read()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        if "/sub" in self.path:
            self.send_header("Subscription-Userinfo", "upload=1000000; download=2000000; total=10000000000; expire=1830000000")
        self.end_headers()
        self.wfile.write(b)

    def do_POST(self):
        b = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        with open("/w/hook.log", "ab") as l:
            l.write(b + b"\n")
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *a):
        pass


threading.Thread(target=http.server.ThreadingHTTPServer(("", 8088), Files).serve_forever, daemon=True).start()
for p in (81, 8080, 25, 465, 8000):
    http_on(p)
for p in (443, 8443):
    http_on(p, c)
for p in (9001, 9002, 443, 53):
    udp_on(p)
tcp_on(9200)
threading.Event().wait()
