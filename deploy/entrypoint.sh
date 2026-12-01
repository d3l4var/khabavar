#!/bin/sh
# entrypoint.sh starts the unit the container was given. The api unit also runs nginx, because
# it is the unit that serves the four built apps (the Go binary has no static handler).
#
# The container must die when EITHER process dies: a live nginx with a dead API is a panel that
# loads and then fails every request, which looks like a frontend bug.
set -eu

# KH_AUTO_MIGRATE=1 makes the unit bring the schema up to date before it serves. That is safe for
# all three units at once because ApplyAll takes a session advisory lock and records what it
# applied in schema_migrations — the second and third caller wait, then do nothing.
#
# Why here and not a compose `depends_on: condition: service_completed_successfully`: that
# condition is Docker Compose v2 only. podman-compose 1.0.6 turns depends_on into
# `podman run --requires=<container>`, and a one-shot container does not exist yet, so the whole
# stack refuses to start. Migrating from the unit works on both, and `docker compose run --rm
# migrate` is still there for a pipeline that wants the step explicit.
if [ "${KH_AUTO_MIGRATE:-0}" = "1" ]; then
  echo "entrypoint: applying migrations for role ${KH_ROLE:-api}"
  /usr/local/bin/khabavar migrate
fi

# A service that names a subcommand (`command: ["migrate"]`) runs that subcommand and nothing
# else. Without this the entrypoint discarded the argument and started the unit, so
# `docker compose run --rm migrate` silently launched an API that died on a missing secret.
if [ "$#" -gt 0 ]; then
  exec /usr/local/bin/khabavar "$@"
fi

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
