#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")"/../.. && pwd)

load_script() {
  source <(sed '/^# 执行主函数$/,$d' "$ROOT_DIR/$1")
}

test_agent_installation_identity() (
  load_script deploy/agent/install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  AGENT_ETC_ROOT="$root"
  SERVER_ADDR="panel.example.com:6365"
  resolve_agent_installation
  [[ "$INSTALL_DIR" == "$root/qingzhou-agent" && "$AGENT_NAME" == qingzhou-agent ]]
  [[ "$AGENT_SYSTEMD_SERVICE_FILE" == "$root/systemd/system/qingzhou-agent.service" ]]
  [[ "$AGENT_OPENRC_SERVICE_FILE" == "$root/init.d/qingzhou-agent" ]]
)

test_version_precedence() (
  for script in deploy/agent/install.sh deploy/panel/panel_install.sh; do
    load_script "$script"
    VERSION= QINGZHOU_VERSION=0.1.0 PINNED_VERSION=0.0.1
    [[ $(resolve_version) == 0.1.0 ]]
    unset QINGZHOU_VERSION
    [[ $(resolve_version) == 0.0.1 ]]
  done
)

test_panel_new_install_defaults() (
  load_script deploy/panel/panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  cd "$root"
  printf 'JWT_SECRET=keep\n' > .env
  write_new_panel_identity
  [[ $(get_env_var PANEL_BACKEND_CONTAINER) == qingzhou-panel-backend ]]
  [[ $(get_env_var QINGZHOU_SQLITE_VOLUME) == qingzhou-sqlite-data ]]
  [[ $(get_env_var QINGZHOU_POSTGRES_VOLUME) == qingzhou-postgres-data ]]
  [[ $(get_env_var QINGZHOU_NETWORK) == qingzhou-network ]]
  [[ $(get_env_var JWT_SECRET) == keep ]]
)

test_panel_detection() (
  load_script deploy/panel/panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  cd "$root"
  unset PANEL_BACKEND_CONTAINER PANEL_DEPLOY_DIR
  [[ $(detect_panel_backend) == qingzhou-panel-backend ]]
  printf 'PANEL_BACKEND_CONTAINER=custom-backend\n' > .env
  [[ $(detect_panel_backend) == custom-backend ]]
  # Another panel's deployment files are never taken for ours.
  printf 'services:\n  backend:\n    image: ghcr.io/example/another-backend:2.0\n' > docker-compose.yml
  ! is_qingzhou_deploy_dir .
)

test_panel_install_dir_and_ports() (
  load_script deploy/panel/panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  # A new install never writes into another panel's directory.
  mkdir -p "$root/other"
  printf 'JWT_SECRET=theirs\n' > "$root/other/.env"
  printf 'services:\n  backend:\n    image: ghcr.io/example/another-backend:2.0\n' > "$root/other/docker-compose.yml"
  if PANEL_DEPLOY_DIR="$root/other" prepare_panel_install_dir >/dev/null 2>&1; then exit 1; fi
  [[ $(cat "$root/other/.env") == JWT_SECRET=theirs ]]
  PANEL_DEPLOY_DIR="$root/new" prepare_panel_install_dir >/dev/null
  [[ "$(pwd -P)" == "$(cd "$root/new" && pwd -P)" ]]
  # Ports taken by another panel are skipped.
  port_in_use() { [[ "$1" == 6366 || "$1" == 6365 ]]; }
  [[ $(next_free_port 6366) == 6368 ]]
  [[ $(next_free_port 6365 6367) == 6369 ]]
  [[ $(read_panel_port 前端端口 6368 <<<$'6366\n' 2>/dev/null) == 6368 ]]
)

test_agent_installation_identity
test_version_precedence
test_panel_new_install_defaults
test_panel_detection
test_panel_install_dir_and_ports
# Compose config renders locally; it does not contact Docker or start containers.
if command -v docker >/dev/null && docker compose version >/dev/null 2>&1; then
  python3 - "$ROOT_DIR/deploy/panel" <<'PYCOMPOSE'
import json, os, pathlib, subprocess, sys, tempfile
root=pathlib.Path(sys.argv[1])
env={k:v for k,v in os.environ.items() if not k.startswith(('QINGZHOU_','PANEL_','POSTGRES_','COMPOSE_'))}
base='JWT_SECRET=test-only\nBACKEND_PORT=6365\nFRONTEND_PORT=6366\nQINGZHOU_VERSION=0.1.0\nQINGZHOU_WEBAUTHN_ORIGIN=https://panel.example.com\n'
with tempfile.TemporaryDirectory(prefix='qingzhou-compose-') as tmp:
 tmp=pathlib.Path(tmp)
 def render(path, values):
  e=tmp/'fixture.env';e.write_text(values)
  return json.loads(subprocess.check_output(['docker','compose','--env-file',str(e),'-f',str(path),'config','--format','json'],env=env,text=True))
 for name in ['docker-compose-v4.yml','docker-compose-v6.yml']:
  after=render(root/name,base)
  for service in ['backend','frontend','postgres']:
   assert after['services'][service]['container_name']=='qingzhou-panel-'+service
  assert after['volumes']['sqlite_data']['name']=='qingzhou-sqlite-data'
  assert after['volumes']['postgres_data']['name']=='qingzhou-postgres-data'
  assert list(after['networks'])==['qingzhou-network']
  assert after['services']['backend']['environment']['QINGZHOU_WEBAUTHN_ORIGIN']=='https://panel.example.com'
  assert after['services']['backend']['image']=='ghcr.io/r1172464137/qingzhou-panel-backend:0.1.0'
  settings=after['services']['backend']['environment']
  assert settings['QINGZHOU_LEGACY_AGENT_QUERY']=='1'
  assert settings['QINGZHOU_LEGACY_USAGE_GET']=='0'
  assert settings['QINGZHOU_PLAIN_API']=='0'
  assert settings['QINGZHOU_TRUSTED_PROXIES']==''
  custom=render(root/name,base+'QINGZHOU_SQLITE_VOLUME=custom-volume\nPANEL_BACKEND_CONTAINER=personal\n'
                'QINGZHOU_LEGACY_AGENT_QUERY=0\nQINGZHOU_LEGACY_USAGE_GET=1\nQINGZHOU_PLAIN_API=1\n'
                'QINGZHOU_TRUSTED_PROXIES=192.168.1.2,172.17.0.0/16\n')
  settings=custom['services']['backend']['environment']
  assert settings['QINGZHOU_LEGACY_AGENT_QUERY']=='0'
  assert settings['QINGZHOU_LEGACY_USAGE_GET']=='1'
  assert settings['QINGZHOU_PLAIN_API']=='1'
  assert settings['QINGZHOU_TRUSTED_PROXIES']=='192.168.1.2,172.17.0.0/16'
  assert custom['services']['backend']['container_name']=='personal'
  assert custom['volumes']['sqlite_data']['name']=='custom-volume'
print('IPv4/IPv6 Compose defaults and user overrides passed')
PYCOMPOSE
fi
echo 'Qingzhou installation tests passed'
