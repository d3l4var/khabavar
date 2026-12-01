#!/bin/sh
# entrypoint.sh starts the unit the container was given. The api unit also runs nginx, because
# it is the unit that serves the four built apps (the Go binary has no static handler).
#
# The container must die when EITHER process dies: a live nginx with a dead API is a panel that
# loads and then fails every request, which looks like a frontend bug.
set -eu

pids=""

if [ "${KH_ROLE:-api}" = "api" ]; then
  nginx -g 'daemon off;' &
  pids="$pids $!"
fi

/usr/local/bin/khabavar &
pids="$pids $!"

term() {
  # shellcheck disable=SC2086
  kill $pids 2>/dev/null || true
  wait 2>/dev/null || true
  exit 143
}
trap term TERM INT

# Wait for the first child to exit, then take the rest down with it.
wait -n || true
term
