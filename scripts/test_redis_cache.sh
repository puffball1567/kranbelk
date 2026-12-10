#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in ""|check|refuse) ;; *) printf 'usage: sh scripts/test_redis_cache.sh [check|refuse]\n' >&2; exit 2 ;; esac
test_dir=$(mktemp -d)
pids=
cleanup() { for pid in $pids; do kill "$pid" 2>/dev/null || :; done; for pid in $pids; do wait "$pid" 2>/dev/null || :; done; rm -rf "$test_dir"; }
trap cleanup EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
mkdir -p "$test_dir/library" "$test_dir/adapter" "$test_dir/app"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/adapters/redis-cache/index.km" "$project_dir/adapters/redis-cache/go.mod" "$project_dir/LICENSE" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/redis-cache/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"
cp "$project_dir/examples/redis-cache/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/redis-cache/go.mod" "$project_dir/LICENSE" "$test_dir/app/"
sed -e 's@= "../../adapters/redis-client"@= "../redis-client"@' -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/redis-cache"@= "../adapter"@' "$project_dir/examples/redis-cache/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
mkdir -p "$test_dir/redis-client"
cp "$project_dir/adapters/redis-client/"* "$project_dir/LICENSE" "$test_dir/redis-client/"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "${1:-}" = check ]; then exit 0; fi
: "${KRANBELK_REDIS_URL:?set KRANBELK_REDIS_URL to an isolated disposable Redis server}"
KRANBELK_CACHE_PREFIX="kranbelk-test-${test_dir##*/}"
export KRANBELK_CACHE_PREFIX
"$keika_command" build -o "$test_dir/cache" main.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -buildvcs=false -race -o "$test_dir/cache" .); fi
if [ "${1:-}" = refuse ]; then "$test_dir/cache" refuse; exit 0; fi
"$test_dir/cache" exercise
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/cache" put "slot-$index" >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"; index=$((index+1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
"$test_dir/cache" verify
