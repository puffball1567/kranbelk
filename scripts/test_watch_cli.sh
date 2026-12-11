#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
cd "$project_dir"
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cli_binary=${KRANBELK_CLI_BINARY:-"$test_dir/kranbelk$(go env GOEXE)"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli_binary" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/checks" "$test_dir/library"
cp LICENSE kranbelk.km go.mod kinmokusei.lock kinmokusei.toml "$test_dir/library/"
"$keika_command" emit-go -package watchcli -o "$test_dir/checks/watch.go" cmd/kranbelk/watch.km
cp tests/watch_cli/*_test.go "$test_dir/checks/"
cd "$test_dir/checks"
go mod init example.com/watch-cli-checks >/dev/null
go mod edit -go=1.25
KRANBELK_CLI_BINARY="$cli_binary" KRANBELK_WATCH_LIBRARY="$test_dir/library" go test -v -timeout 5m ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_CLI_BINARY="$cli_binary" KRANBELK_WATCH_LIBRARY="$test_dir/library" go test -race -timeout 5m ./...
fi
