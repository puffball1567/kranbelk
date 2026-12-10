#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
cli=${KRANBELK_CLI_BINARY:-"$test_dir/kranbelk"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then (cd "$project_dir" && "$keika_command" build -o "$cli" cmd/kranbelk/main.km); fi
mkdir -p "$test_dir/library" "$test_dir/adapter" "$test_dir/checks" "$test_dir/templates"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/adapters/cron/index.km" "$project_dir/adapters/cron/go.mod" "$project_dir/LICENSE" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/cron/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"
"$cli" new "$test_dir/app" --module example.com/cron-cli
cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
"$keika_command" deps add --offline --replace ../adapter github.com/puffball1567/kranbelk/adapters/cron@v0.1.0
cp app/scheduler.km "$test_dir/templates/interval.km"
"$cli" make scheduler --backend cron --timezone Asia/Tokyo --force
cp app/scheduler.km "$test_dir/templates/cron.km"
"$keika_command" deps lock
"$keika_command" check app/scheduler.km
"$cli" make task Reports/Generate
cp "$project_dir/tests/cron_cli/"*_test.go "$test_dir/checks/"
. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache
cd "$test_dir/checks"
go mod init example.com/cron-cli-checks >/dev/null
go mod edit -go=1.25
export KRANBELK_CLI_BINARY="$cli" KRANBELK_CRON_APP="$test_dir/app" KRANBELK_CRON_TEMPLATES="$test_dir/templates"
go test -v -timeout 5m ./...
if [ "${KRANBELK_RACE:-0}" = 1 ]; then go test -race -timeout 5m ./...; fi
