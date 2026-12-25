#!/bin/bash
# run.sh [suite...]: runs the suites side by side, each in its own environment, and lists what failed.
# Checks with KNOWN in their name fail because of a limit that is known; they are not counted.
# Prepares .work first, unless SKIP_PREPARE is set.
cd "$(dirname "$0")" || exit 1
[ -n "${SKIP_PREPARE:-}" ] || ./prepare.sh || exit 1
[ $# -gt 0 ] || set -- servers lines members system
mkdir -p .work/log
for suite in "$@"; do
  case $suite in servers) n=5 ;; lines) n=6 ;; members) n=7 ;; system) n=12 ;; *) echo "no such suite: $suite"; exit 2 ;; esac
  python3 "$suite/run.py" $n > ".work/log/$suite.txt" 2>&1 &
done
wait; failed=0
for suite in "$@"; do
  log=.work/log/$suite.txt; new=$(grep '^FAIL' "$log" | grep -vc KNOWN)
  echo "$suite: $(grep -c '^PASS' "$log") passed, $new failed, $(grep '^FAIL' "$log" | grep -c KNOWN) known"
  grep '^FAIL' "$log" | grep -v KNOWN | cut -c1-300; grep -q '^PASS' "$log" || tail -5 "$log"
  [ "$new" = 0 ] && grep -q '^PASS' "$log" || failed=1
done
exit $failed
