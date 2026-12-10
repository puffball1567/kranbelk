#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
backend=${1:-sqlite}
mode=${2:-test}
case "$backend" in sqlite|postgres|mysql|mariadb) ;; *) printf 'unsupported SQL cache backend\n' >&2; exit 2 ;; esac
case "$mode" in test|check) ;; *) printf 'usage: sh scripts/test_sql_cache.sh [sqlite|postgres|mysql|mariadb] [test|check]\n' >&2; exit 2 ;; esac
if [ "$mode" = test ] && [ "$backend" != sqlite ]; then
  : "${KRANBELK_SQL_DSN:?set KRANBELK_SQL_DSN to a disposable kranbelk_test database}"
fi
test_dir=$(mktemp -d)
pids=
initialized=0
cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || :; done
  for pid in $pids; do wait "$pid" 2>/dev/null || :; done
  if [ "$initialized" = 1 ]; then "$test_dir/cache" cleanup || :; fi
  rm -rf "$test_dir"
}
trap cleanup EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
mkdir -p "$test_dir/library" "$test_dir/adapter" "$test_dir/app"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/LICENSE" "$project_dir/adapters/sql-cache/index.km" "$project_dir/adapters/sql-cache/go.mod" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/sql-cache/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"
cp "$project_dir/examples/sql-cache/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/sql-cache/go.mod" "$project_dir/LICENSE" "$test_dir/app/"
sed -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/sql-cache"@= "../adapter"@' "$project_dir/examples/sql-cache/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "$mode" = check ]; then exit 0; fi
"$keika_command" build -o "$test_dir/cache" main.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then
  (cd .kinmokusei/gen && CGO_ENABLED=1 go build -buildvcs=false -race -o "$test_dir/cache" .)
fi
KRANBELK_SQL_BACKEND=$backend
KRANBELK_CACHE_DB="$test_dir/cache.db"
GIN_MODE=release
export KRANBELK_SQL_BACKEND KRANBELK_CACHE_DB GIN_MODE
"$test_dir/cache" exercise
"$test_dir/cache" init
initialized=1
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/cache" put "slot-$index" >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^stored$/ {stored++} /^full$/ {full++} END {exit !(stored == 5 && full == 11 && NR == 16)}' "$test_dir"/result-*
"$test_dir/cache" put extra >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = full
"$test_dir/cache" verify
"$test_dir/cache" remove
"$test_dir/cache" put replacement >"$test_dir/replacement"
test "$(cat "$test_dir/replacement")" = stored
"$test_dir/cache" verify
"$test_dir/cache" cleanup
initialized=0
