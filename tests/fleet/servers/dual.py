"""Web server on IPv4 and IPv6: dual.py <port>; answers exit=<address the request came from>"""

import http.server, socket, sys


class S(http.server.ThreadingHTTPServer):
    address_family = socket.AF_INET6

    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
        super().server_bind()


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        b = f'exit={self.client_address[0].replace("::ffff:", "")} via={"v4" if "." in self.client_address[0] else "v6"}'.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def log_message(self, *a):
        pass


S(("::", int(sys.argv[1])), H).serve_forever()
