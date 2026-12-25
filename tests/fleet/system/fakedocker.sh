#!/bin/bash
# Stands in for docker in the dry runs of panel_install.sh: logs every call, knows the three panel containers.
echo "[$(pwd)] docker $*" >> /var/log/docker.log
S=/run/fakedocker; mkdir -p $S
case "$1" in
  --version) echo "Docker version 27.0.0";;
  compose)
    shift; file=docker-compose.yml; [ "$1" = -f ] && { file=$2; shift 2; }
    case "$1" in
      version) echo "Docker Compose version v2.30.0";;
      config) [ -f "$file" ] && [ -f .env ];;
      pull) [ ! -e $S/pull-fails ];;
      up) [ -e $S/up-fails ] && { rm $S/up-fails; exit 1; }; . ./.env; echo "$(pwd)" > $S/dir; echo "${QINGZHOU_VERSION}" > $S/version; [ -n "$PANEL_BACKEND_CONTAINER" ] && echo "$PANEL_BACKEND_CONTAINER" > $S/name;;
      down) rm -f $S/dir $S/name;;
    esac;;
  ps) cat $S/name 2>/dev/null; echo qingzhou-panel-postgres;;
  inspect)
    [ -f $S/name ] || exit 1
    case "$3" in *Health*) echo healthy;; *Running*) echo true;; *working_dir*) cat $S/dir;; *project*) echo qingzhou-panel;; *Image*) echo sha256:abc;; esac;;
  cp) mkdir -p "$3"; echo data > "$3/qingzhou.db";;
esac
rc=$?
# the panel's own upgrade: "docker run ... --entrypoint /bin/sh <image> -c <script>" starts the helper
if [ "$1" = run ]; then
  script="${@: -1}"; for a in "$@"; do case "$prev" in -e) export "${a?}";; esac; prev=$a; done
  (sleep 1; sh -c "$script" >/var/log/helper.log 2>&1; echo "helper exit $?" >> /var/log/helper.log) >/dev/null 2>&1 &
  echo 0123456789abcdef
fi
exit $rc
