#!/bin/bash
# In the client container. cl.sh start <key>: runs the client whose configuration is /w/c/<key>.json; cl.sh stop <key>; cl.sh stopall
k=$2; P=/tmp/cl-$k.pid
stop() { [ -f "$1" ] && kill $(cat "$1") 2>/dev/null; rm -f "$1"; }
case $1 in
start) stop $P; BIN="/f/.work/kernels/xray/26.7.28/xray run -c /w/c/$k.json"; grep -q '"route"' /w/c/$k.json && BIN="/f/.work/kernels/singbox/latest/sing-box run -c /w/c/$k.json"
  setsid $BIN > /w/c/$k.log 2>&1 < /dev/null & echo $! > $P
  for i in $(seq 100); do grep -q 'started' /w/c/$k.log && exit 0; kill -0 $(cat $P) 2>/dev/null || break; sleep .05; done; echo "not started: $(tail -3 /w/c/$k.log)";;
stop) stop $P;;
stopall) for f in /tmp/cl-*.pid; do stop $f; done;;
esac
