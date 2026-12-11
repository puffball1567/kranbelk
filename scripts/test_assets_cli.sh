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
mkdir -p "$test_dir/checks"
"$keika_command" emit-go -package assetscli -o "$test_dir/checks/assets.go" cmd/kranbelk/assets.km
cp tests/assets_cli/*_test.go "$test_dir/checks/"
cd "$test_dir/checks"
go mod init example.com/assets-cli-checks >/dev/null
go mod edit -go=1.25
KRANBELK_CLI_BINARY="$cli_binary" go test -v -timeout 3m ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_CLI_BINARY="$cli_binary" go test -race -timeout 3m ./...
fi
