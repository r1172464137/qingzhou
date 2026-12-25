# The project's own agent image packages, plus curl and python3 for the checks.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata nftables dsniff tini bash iperf3 iproute2 coreutils procps gawk curl python3 && rm -rf /var/lib/apt/lists/*
