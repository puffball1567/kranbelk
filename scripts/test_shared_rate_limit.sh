#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
pids=
cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || :; done
  rm -rf "$test_dir"
}
trap cleanup EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
mkdir -p "$test_dir/library" "$test_dir/app"
cp "$project_dir/LICENSE" "$test_dir/app/"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/examples/shared-rate-limit/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/shared-rate-limit/go.mod" "$test_dir/app/go.mod"
sed 's@= "../.."@= "../library"@' "$project_dir/examples/shared-rate-limit/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
"$keika_command" build -o "$test_dir/quota" main.km
KRANBELK_SHARED_QUOTA_DB="$test_dir/shared.db"
export KRANBELK_SHARED_QUOTA_DB
"$test_dir/quota" init
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/quota" consume >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do
  if ! wait "$pid"; then status=1; fi
done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^allowed$/ {allowed++} /^denied$/ {denied++} END {exit !(allowed == 3 && denied == 13 && NR == 16)}' "$test_dir"/result-*
GIN_MODE=release "$test_dir/quota" verify
