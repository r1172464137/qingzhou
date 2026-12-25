import socket, threading

s = socket.socket()
s.setsockopt(1, 2, 1)
s.bind(("", 9100))
s.listen(20)


def serve(c):
    n = 0
    while True:
        d = c.recv(65536)
        if not d:
            break
        n += len(d)
    c.sendall(str(n).encode())
    c.close()


while True:
    threading.Thread(target=serve, args=(s.accept()[0],)).start()
