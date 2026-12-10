#!/bin/sh
set -eu

# CLI and generator checks deliberately do not compile the framework package.
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
migrate_command=${KRANBELK_MIGRATE_BINARY:-migrate}
migrate_binary=$(command -v "$migrate_command")
migrate_binary=$(CDPATH= cd -- "$(dirname -- "$migrate_binary")" && pwd)/$(basename -- "$migrate_binary")

cd "$project_dir"
mkdir -p "$test_dir/bin" "$test_dir/checks"
"$keika_command" deps lock
"$keika_command" check cli/generator.km
"$keika_command" check cmd/kranbelk/main.km
"$keika_command" build -o "$test_dir/bin/kranbelk" cmd/kranbelk/main.km
"$keika_command" emit-go -package kranbelkcli -o "$test_dir/checks/generator.go" cli/generator.km
cp tests/cli/*_test.go tests/sqlite_migrations/*_test.go "$test_dir/checks/"
cd "$test_dir/checks"
go mod init example.com/kranbelk-cli-tools-test >/dev/null
go mod edit -go=1.25 -require=modernc.org/sqlite@v1.41.0
go mod tidy
KRANBELK_CLI_BINARY="$test_dir/bin/kranbelk" KRANBELK_MIGRATE_BINARY="$migrate_binary" go test -race -timeout 3m -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
generator_coverage=$(go tool cover -func=coverage.out | awk '/^total:/ { gsub("%", "", $3); print $3 }')
if ! awk -v coverage="$generator_coverage" 'BEGIN { exit !(coverage >= 85.0) }'; then
  printf 'generator statement coverage is %s%%, want at least 85.0%%\n' "$generator_coverage" >&2
  exit 1
fi
