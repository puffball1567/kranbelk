#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

cd "$project_dir"
cli_binary=${KRANBELK_CLI_BINARY:-"$test_dir/kranbelk$(go env GOEXE)"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli_binary" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library" "$test_dir/checks" "$test_dir/templates"
cp LICENSE kranbelk.km go.mod kinmokusei.lock kinmokusei.toml "$test_dir/library/"
cp tests/background_cli/*_test.go "$test_dir/checks/"
"$cli_binary" new "$test_dir/app" --module example.com/background-cli
cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
"$cli_binary" make job Reports/Send
"$cli_binary" make task Reports/Generate
"$keika_command" check app/jobs/reports/send_job.km
"$keika_command" check app/tasks/reports/generate_task.km
"$keika_command" check app/worker.km
"$keika_command" check app/scheduler.km
cp "$project_dir/tests/fixtures/generated_task_contract.km.in" tests/task-contract.km
"$keika_command" run tests/task-contract.km
cp app/worker.km app/scheduler.km "$test_dir/templates/"

. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache

cd "$test_dir/checks"
go mod init example.com/background-cli-checks >/dev/null
go mod edit -go=1.25
KRANBELK_CLI_BINARY="$cli_binary" KRANBELK_BACKGROUND_APP="$test_dir/app" KRANBELK_BACKGROUND_TEMPLATES="$test_dir/templates" go test -v -timeout 5m ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_CLI_BINARY="$cli_binary" KRANBELK_BACKGROUND_APP="$test_dir/app" KRANBELK_BACKGROUND_TEMPLATES="$test_dir/templates" go test -race -timeout 5m ./...
fi
