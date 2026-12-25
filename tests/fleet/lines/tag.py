"""tag.py <port> <tag>  - a target that says who it is, who called and what PROXY header it got (TCP and UDP on the same port; IPv4 and IPv6)."""

import socket, sys, threading, struct, time

port, tag = int(sys.argv[1]), sys.argv[2]


def pp(d):
    if d.startswith(b"PROXY "):
        line, rest = d.split(b"\r\n", 1)
        return "v1:" + line.decode(), rest
    if d.startswith(b"\r\n\r\n\x00\r\nQUIT\n"):
        n = struct.unpack(">H", d[14:16])[0]
        body = d[16 : 16 + n]
        fam = d[13] >> 4
        if d[12] & 15 == 0:
            src = "LOCAL"
        elif fam == 1:
            src = f'{socket.inet_ntoa(body[:4])}:{struct.unpack(">H", body[8:10])[0]} dst={socket.inet_ntoa(body[4:8])}:{struct.unpack(">H", body[10:12])[0]}'
        elif fam == 2:
            src = f'[{socket.inet_ntop(10, body[:16])}]:{struct.unpack(">H", body[32:34])[0]} dst=[{socket.inet_ntop(10, body[16:32])}]:{struct.unpack(">H", body[34:36])[0]}'
        else:
            src = f"fam{fam}"
        return "v2:" + src, d[16 + n :]
    return "-", d


def serve(c, a):
    try:
        c.settimeout(5)
        d = b""
        while b"\r\n\r\n" not in pp(d)[1] and b"QUIT" not in d[16:]:
            x = c.recv(65536)
            if not x:
                break
            d += x
        h, rest = pp(d)
        path = rest.split(b" ")[1].decode() if rest.count(b" ") > 1 else ""
        if path.startswith("/hold/"):
            c.sendall(b"HTTP/1.1 200 OK\r\n\r\n")
            for _ in range(int(path[6:]) * 5):
                c.sendall(b"." * 20)
                time.sleep(0.2)
        else:
            body = f"tag={tag} from={a[0]} pp={h}\n".encode()
            c.sendall(b"HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: %d\r\n\r\n" % len(body) + body)
    except Exception as e:
        pass
    finally:
        c.close()


def udp():
    u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
    u.setsockopt(41, 26, 0)
    u.bind(("::", port))
    while True:
        d, a = u.recvfrom(4000)
        h, rest = pp(d)
        u.sendto(f"tag={tag} from={a[0]} pp={h} data=".encode() + rest, a)


threading.Thread(target=udp, daemon=True).start()
s = socket.socket(socket.AF_INET6)
s.setsockopt(1, 2, 1)
s.setsockopt(41, 26, 0)
s.bind(("::", port))
s.listen(50)
while True:
    c, a = s.accept()
    threading.Thread(target=serve, args=(c, a), daemon=True).start()
