import socket

s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind(("", 9000))
while True:
    d, a = s.recvfrom(2000)
    s.sendto(d, a)
