#!/bin/bash
# In the target container: (re)starts tgt.py
[ -f /tmp/tgt.pid ] && kill $(cat /tmp/tgt.pid) 2>/dev/null; sleep .3
setsid python3 /f/members/tgt.py > /w/tgt.log 2>&1 < /dev/null & echo $! > /tmp/tgt.pid; sleep 1; cat /w/tgt.log; ss -lnt | grep -c LISTEN
