#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cd "$project_dir"
executable_suffix=$(go env GOEXE)
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk$executable_suffix}
server="$test_dir/server$executable_suffix"
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library" "$test_dir/checks"
cp LICENSE kranbelk.km go.mod kinmokusei.lock kinmokusei.toml "$test_dir/library/"
cp tests/html_preset/*_test.go "$test_dir/checks/"
"$cli" new "$test_dir/app" --module example.com/html-preset --preset html
cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
cp "$project_dir/tests/fixtures/generated_html.km" tests/generated-html.km
"$keika_command" check app/views.km
"$keika_command" check app/main.km
"$keika_command" build -o "$test_dir/html-fixture" tests/generated-html.km
GIN_MODE=release "$test_dir/html-fixture"
"$cli" test
"$cli" build --output "$server"
. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache

cd "$test_dir/checks"
go mod init example.com/html-preset-checks >/dev/null
go mod edit -go=1.25
KRANBELK_CLI_BINARY="$cli" KRANBELK_HTML_APP="$test_dir/app" KRANBELK_HTML_SERVER="$server" go test -v -timeout 3m ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_CLI_BINARY="$cli" KRANBELK_HTML_APP="$test_dir/app" KRANBELK_HTML_SERVER="$server" go test -race -timeout 3m ./...
fi
