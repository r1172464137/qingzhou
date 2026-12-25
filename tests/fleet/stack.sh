#!/bin/bash
# stack.sh up|down <n>              an empty panel, three servers without agent (a b c), a client and a target; network 25.25.(30+n).0/24
# stack.sh join <n> <a|b|c> <key>   what the install command does: puts the agent on a server. "noseed" as 4th word: without Xray, so that it is downloaded
# stack.sh panel <n>                restarts the panel, its data stay
F=$(cd "$(dirname "$0")" && pwd); n=$2; P=qf$n; N=25.25.$((30+n)); W=$F/.work/env/$n; mkdir -p "$W"
M="-v $F:/f:ro -v $W:/w"
panel() { docker rm -f $P-panel >/dev/null 2>&1; docker run -d --init --name $P-panel --network $P --ip $N.2 -p 127.0.0.1:$((18200+n)):6365 $M -v $P-data:/data -w /data -e DB_TYPE=sqlite -e DB_PATH=/data/qingzhou.db -e LOG_DIR=/data/logs -e SERVER_ADDR=:6365 -e TZ=Asia/Shanghai -e JWT_SECRET=functest-$n -e QINGZHOU_PLAIN_API=1 -e QINGZHOU_WEB_DIR=/f/.work/html qingzhou-fleet /f/.work/bin/paneld >/dev/null; for _ in $(seq 60); do curl -s -o /dev/null -m 1 http://127.0.0.1:$((18200+n))/flow/test && break; sleep .2; done; }
case $1 in
up)
  /bin/bash $0 down $n; docker network create --subnet $N.0/24 $P >/dev/null; panel
  for s in a:11 b:12 c:13; do docker run -d --init --name $P-${s%:*} --hostname server-${s%:*} --cap-add NET_ADMIN --sysctl net.ipv6.conf.all.disable_ipv6=0 --network $P --ip $N.${s#*:} $M qingzhou-fleet bash /f/box/loop.sh >/dev/null; done
  docker run -d --init --name $P-target --network $P --ip $N.30 $M qingzhou-fleet bash -c 'python3 /f/box/echo.py & python3 /f/box/sink.py & exec python3 /f/box/target.py' >/dev/null
  docker run -d --init --name $P-client --network $P --ip $N.20 $M qingzhou-fleet sleep infinity >/dev/null
  docker ps --filter name=$P- --format '{{.Names}} {{.Status}}';;
join) docker exec $P-$3 bash -c "mkdir -p /etc/qingzhou-agent/kernels/xray/bin && cd /etc/qingzhou-agent && echo '{}' > gost.json && printf '{\"addr\":\"$N.2:6365\",\"secret\":\"$4\"}' > config.json && if [ '$5' != noseed ]; then cp -r /f/.work/kernels/xray/26.7.28 kernels/xray/bin/latest; cp -r /f/.work/kernels/xray/26.7.28 kernels/xray/bin/; fi; cp /f/.work/bin/qingzhou-agent qingzhou-agent.new && mv qingzhou-agent.new qingzhou-agent";;
panel) panel;;
down) docker rm -f $(docker ps -aq --filter name=^$P-) >/dev/null 2>&1; docker volume rm $P-data >/dev/null 2>&1; docker network rm $P >/dev/null 2>&1;;
esac
