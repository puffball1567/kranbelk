#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in ''|check|refuse) ;; *) printf 'usage: sh scripts/test_redis_lease.sh [check|refuse]\n' >&2; exit 2 ;; esac
work_dir=$(mktemp -d)
pids=
cleanup() { for pid in $pids; do kill "$pid" 2>/dev/null || :; done; for pid in $pids; do wait "$pid" 2>/dev/null || :; done; rm -rf "$work_dir"; }
trap cleanup EXIT HUP INT TERM
mkdir -p "$work_dir/library" "$work_dir/adapter" "$work_dir/redis-client" "$work_dir/app"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$work_dir/library/"
cp "$project_dir/adapters/redis-lease/index.km" "$project_dir/adapters/redis-lease/go.mod" "$project_dir/LICENSE" "$work_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/redis-lease/kinmokusei.toml" > "$work_dir/adapter/kinmokusei.toml"
cp "$project_dir/adapters/redis-client/"* "$project_dir/LICENSE" "$work_dir/redis-client/"
cp "$project_dir/examples/redis-lease/main.km.in" "$work_dir/app/main.km"
cp "$project_dir/examples/redis-lease/go.mod" "$project_dir/LICENSE" "$work_dir/app/"
sed -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/redis-client"@= "../redis-client"@' -e 's@= "../../adapters/redis-lease"@= "../adapter"@' "$project_dir/examples/redis-lease/kinmokusei.toml" > "$work_dir/app/kinmokusei.toml"
cd "$work_dir/app"
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
"$keika_command" deps lock
"$keika_command" check main.km
if [ "${1:-}" = check ]; then exit 0; fi
: "${KRANBELK_REDIS_URL:?set KRANBELK_REDIS_URL to a disposable Redis server}"
KRANBELK_CACHE_PREFIX="kranbelk-lease-${work_dir##*/}"
export KRANBELK_CACHE_PREFIX
"$keika_command" build -o "$work_dir/lease" main.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -buildvcs=false -race -o "$work_dir/lease" .); fi
if [ "${1:-}" = refuse ]; then "$work_dir/lease" refuse; exit 0; fi
"$work_dir/lease" exercise
index=0
while [ "$index" -lt 16 ]; do
  "$work_dir/lease" compete >"$work_dir/out-$index" 2>"$work_dir/err-$index" &
  pids="$pids $!"; index=$((index+1))
done
if ! "$work_dir/lease" coordinator; then
  cat "$work_dir"/err-* >&2
  exit 1
fi
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$work_dir"/err-* >&2; exit 1; fi
"$work_dir/lease" verify
"$work_dir/lease" hold >"$work_dir/crash-out" 2>"$work_dir/crash-err" &
crash_pid=$!
pids=$crash_pid
"$work_dir/lease" await-crash
kill -KILL "$crash_pid"
wait "$crash_pid" 2>/dev/null || :
pids=
"$work_dir/lease" recover
cp "$project_dir/tests/redis_lease/"*_test.go .kinmokusei/gen/
cd .kinmokusei/gen
go test -timeout 2m ./...
if [ "${KRANBELK_RACE:-0}" = 1 ]; then CGO_ENABLED=1 go test -race -timeout 2m ./...; fi
