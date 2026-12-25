"""udplog.py <port> <file> - logs every datagram as hex and echoes it"""

import socket, sys

u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
u.setsockopt(41, 26, 0)
u.bind(("::", int(sys.argv[1])))
f = open(sys.argv[2], "w")
while True:
    d, a = u.recvfrom(4000)
    f.write(repr(d) + "\n")
    f.flush()
    u.sendto(d, a)
