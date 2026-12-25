#!/bin/bash
# Stands in for systemd in a server container: keeps the agent running once it is installed.
while :; do if [ -x /etc/qingzhou-agent/qingzhou-agent ] && [ ! -e /run/agent-off ]; then (cd /etc/qingzhou-agent && exec ./qingzhou-agent) >> /var/log/agent.log 2>&1; echo "agent exited $?" >> /var/log/agent.log; sleep 1; else sleep .2; fi; done
