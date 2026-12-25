"""A TLS 1.3 web site on the target (port 443), borrowed by Reality and ShadowTLS nodes, so that no outside site is needed. tls.py <second name in the certificate>"""

import os, socket, ssl, subprocess, sys, threading

NAME = sys.argv[1] if len(sys.argv) > 1 else "site.test"
if not os.path.exists("/tmp/site.crt"):
    subprocess.run(
        "openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout /tmp/site.key -out /tmp/site.crt -days 30 -subj /CN=site.test -addext subjectAltName=DNS:site.test,DNS:"
        + NAME,
        shell=True,
        check=True,
        capture_output=True,
    )
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
c.load_cert_chain("/tmp/site.crt", "/tmp/site.key")
c.set_alpn_protocols(["h2", "http/1.1"])


def serve(raw):
    try:
        raw.settimeout(20)
        t = c.wrap_socket(raw, server_side=True)  # in its own thread: a silent client must not hold up the others
        while True:
            if not t.recv(4096):
                break
            t.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 14\r\n\r\nborrowed site\n")
    except (OSError, ssl.SSLError):
        pass
    finally:
        raw.close()


s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("", 443))
s.listen(200)
while True:
    threading.Thread(target=serve, args=(s.accept()[0],), daemon=True).start()
