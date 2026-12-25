"""ppsend.py <host> <port> <v1|v2|none> - sends a PROXY header with source 203.0.113.7:1234 and a request; prints the answer."""

import socket, sys, struct

h, p, v = sys.argv[1], int(sys.argv[2]), sys.argv[3]
s = socket.create_connection((h, p), 3)
s.settimeout(3)
if v == "v1":
    s.sendall(b"PROXY TCP4 203.0.113.7 203.0.113.9 1234 443\r\n")
if v == "v2":
    s.sendall(
        b"\r\n\r\n\x00\r\nQUIT\n"
        + b"\x21\x11"
        + struct.pack(">H", 12)
        + socket.inet_aton("203.0.113.7")
        + socket.inet_aton("203.0.113.9")
        + struct.pack(">HH", 1234, 443)
    )
s.sendall(b"GET / HTTP/1.1\r\nHost: x\r\n\r\n")
d = b""
try:
    while 1:
        x = s.recv(4096)
        if not x:
            break
        d += x
except Exception as e:
    d += repr(e).encode()
print(d.split(b"\r\n\r\n")[-1].decode().strip() or "nothing")
