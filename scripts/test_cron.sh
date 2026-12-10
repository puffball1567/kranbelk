#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in ''|check) ;; *) printf 'usage: sh scripts/test_cron.sh [check]\n' >&2; exit 2 ;; esac
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT HUP INT TERM
mkdir -p "$work_dir/library" "$work_dir/adapter" "$work_dir/app"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$work_dir/library/"
cp "$project_dir/adapters/cron/index.km" "$project_dir/adapters/cron/go.mod" "$project_dir/LICENSE" "$work_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/cron/kinmokusei.toml" > "$work_dir/adapter/kinmokusei.toml"
cp "$project_dir/examples/cron/main.km.in" "$work_dir/app/main.km"
cp "$project_dir/examples/cron/go.mod" "$project_dir/LICENSE" "$work_dir/app/"
sed -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/cron"@= "../adapter"@' "$project_dir/examples/cron/kinmokusei.toml" > "$work_dir/app/kinmokusei.toml"
cd "$work_dir/app"
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
"$keika_command" deps lock
"$keika_command" check main.km
if [ "${1:-}" = check ]; then exit 0; fi
"$keika_command" build -o "$work_dir/cron" main.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -buildvcs=false -race -o "$work_dir/cron" .); fi
"$work_dir/cron"
cp "$project_dir/tests/cron/"*_test.go .kinmokusei/gen/
cd .kinmokusei/gen
go test -timeout 2m ./...
if [ "${KRANBELK_RACE:-0}" = 1 ]; then CGO_ENABLED=1 go test -race -timeout 2m ./...; fi
