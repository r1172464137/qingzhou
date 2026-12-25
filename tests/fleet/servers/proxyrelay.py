"""proxyrelay.py <listen port> <host> <port> <claimed client ip>: forwards TCP and puts a PROXY protocol header in front, like a relay server does."""

import socket, sys, threading

lp, host, port, ip = int(sys.argv[1]), sys.argv[2], int(sys.argv[3]), sys.argv[4]


def pipe(a, b):
    try:
        while True:
            d = a.recv(65536)
            if not d:
                break
            b.sendall(d)
    except OSError:
        pass
    for x in (a, b):
        try:
            x.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass


def serve(c):
    u = socket.create_connection((host, port), 5)
    u.sendall(f"PROXY TCP4 {ip} {host} 45678 {port}\r\n".encode())
    threading.Thread(target=pipe, args=(c, u), daemon=True).start()
    pipe(u, c)


s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("", lp))
s.listen(20)
while True:
    threading.Thread(target=serve, args=(s.accept()[0],), daemon=True).start()
