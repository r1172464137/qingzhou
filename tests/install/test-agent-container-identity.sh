#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")"/../.. && pwd)
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture/current/kernels"
cat > "$fixture/agent" <<'EOF'
#!/bin/sh
echo image-binary
pwd
EOF
chmod +x "$fixture/agent"

run_agent() {
  docker run --rm \
    -v "$ROOT_DIR/agent/docker/entrypoint.sh:/entrypoint.sh:ro" \
    -v "$fixture/agent:/usr/local/bin/qingzhou-agent:ro" \
    -e QINGZHOU_AGENT_IMAGE_VERSION="${image_version:-next}" \
    "$@" alpine:3.22 sh /entrypoint.sh
}

out=$(run_agent -v "$fixture/current:/etc/qingzhou-agent")
[[ "$out" == $'image-binary\n/etc/qingzhou-agent' ]]
[[ -x "$fixture/current/qingzhou-agent" ]]

# A restart preserves credentials, usage and the outbound queue.
printf '{"secret":"keep"}\n' > "$fixture/current/config.json"
printf '{"epoch":"keep"}\n' > "$fixture/current/kernels/nft.json"
printf '{"pending":"keep"}\n' > "$fixture/current/traffic-queue.json"
out=$(run_agent -v "$fixture/current:/etc/qingzhou-agent")
[[ "$out" == $'image-binary\n/etc/qingzhou-agent' ]]
[[ -x "$fixture/current/qingzhou-agent" ]]
[[ $(cat "$fixture/current/config.json") == '{"secret":"keep"}' ]]
[[ $(cat "$fixture/current/kernels/nft.json") == '{"epoch":"keep"}' ]]
[[ $(cat "$fixture/current/traffic-queue.json") == '{"pending":"keep"}' ]]

# An in-panel upgrade survives a restart of the same image.
# The binary belongs to container root; simulate the upgrade in the container
# so the host test runner can remain unprivileged.
docker run --rm -v "$fixture/current:/etc/qingzhou-agent" alpine:3.22 \
  sh -c 'printf "#!/bin/sh\necho self-updated\n" > /etc/qingzhou-agent/qingzhou-agent'
out=$(run_agent -v "$fixture/current:/etc/qingzhou-agent")
[[ "$out" == self-updated ]]
# Changing/rolling back the image version restores that image's binary.
image_version=previous
out=$(run_agent -v "$fixture/current:/etc/qingzhou-agent")
[[ "$out" == $'image-binary\n/etc/qingzhou-agent' ]]

echo 'Agent container identity, persistent state, restart and image rollback tests passed'
