"""Adds a domain to a list of geosite.dat: geo.py <in> <out> <LIST> <domain>"""

import sys


def varint(b, i):
    n = s = 0
    while True:
        c = b[i]
        i += 1
        n |= (c & 127) << s
        s += 7
    # not reached


def rv(b, i):
    n = s = 0
    while True:
        c = b[i]
        i += 1
        n |= (c & 127) << s
        s += 7
        if not c & 128:
            return n, i


def wv(n):
    o = b""
    while True:
        c = n & 127
        n >>= 7
        if n:
            o += bytes([c | 128])
        else:
            return o + bytes([c])


b = open(sys.argv[1], "rb").read()
code = sys.argv[3].encode()
dom = sys.argv[4].encode()
out = []
i = 0
hit = 0
while i < len(b):
    assert b[i] == 10
    n, j = rv(b, i + 1)
    e = b[j : j + n]
    i = j + n
    m, k = rv(e, 1)
    if e[k : k + m] == code:
        d = b"\x08\x02\x12" + wv(len(dom)) + dom
        e += b"\x12" + wv(len(d)) + d
        hit += 1
    out.append(b"\x0a" + wv(len(e)) + e)
open(sys.argv[2], "wb").write(b"".join(out))
print("lists", len(out), "changed", hit)
