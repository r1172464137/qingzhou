"""In the client: sock.py udp|bt|tcp <socks port> <host> <port> [payload]. Sends through SOCKS5 and prints what comes back ('' = nothing)."""

import socket, struct, sys

mode, sp, host, port = sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])
data = (sys.argv[5] if len(sys.argv) > 5 else "hello").encode()
c = socket.create_connection(("127.0.0.1", sp), 5)
c.settimeout(4)
c.sendall(b"\x05\x01\x00")
c.recv(2)
addr = b"\x03" + bytes([len(host)]) + host.encode() + struct.pack(">H", port)
try:
    addr = b"\x01" + socket.inet_aton(host) + struct.pack(">H", port) if host.replace(".", "").isdigit() else addr
except OSError:
    pass
try:
    if mode == "udp":
        c.sendall(b"\x05\x03\x00\x01\0\0\0\0\0\0")
        r = c.recv(100)
        bp = struct.unpack(">H", r[8:10])[0]
        u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        u.settimeout(3)
        u.sendto(b"\0\0\0" + addr + data, ("127.0.0.1", bp))
        d, _ = u.recvfrom(3000)
        i = 4 + {1: 4, 4: 16, 3: d[4] + 1 if d[3] == 3 else 0}[d[3]] + 2
        print(d[i:].decode(errors="replace"))
    else:
        c.sendall(b"\x05\x01\x00" + addr)
        c.recv(100)
        c.sendall((b"\x13BitTorrent protocol" + b"\0" * 48) if mode == "bt" else data)
        print(c.recv(3000).decode(errors="replace"))
except (OSError, struct.error) as e:
    print("")
