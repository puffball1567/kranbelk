#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
mkdir -p "$test_dir/library" "$test_dir/app"
cp "$project_dir/LICENSE" "$test_dir/app/"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/examples/outbox/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/outbox/go.mod" "$test_dir/app/go.mod"
sed 's@= "../.."@= "../library"@' "$project_dir/examples/outbox/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
KRANBELK_OUTBOX_DB="$test_dir/outbox.db" "$keika_command" run main.km
