#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
cd "$project_dir"
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
go test ./scripts/coverage
mkdir -p "$test_dir/source" "$test_dir/checks" "$test_dir/source/support"
cp "$project_dir/tests/native_support/"* "$test_dir/source/support/"
cp "$project_dir/LICENSE" "$test_dir/source/LICENSE"
cat "$project_dir/kranbelk.km" "$project_dir/tests/native_bridge.km.in" > "$test_dir/source/core.km"
cat > "$test_dir/source/kinmokusei.toml" <<'EOF'
[project]
name = "kranbelk-core-tests"
version = "0.1.0"
go-module = "example.com/kranbelk-core-tests"
go-version = "1.25"
[package]
entry = "core.km"
min-kinmokusei = "0.4.10"
backend = "go"
license = "Apache-2.0"
[target]
cgo = "disabled"
[go.dependencies]
"github.com/gin-gonic/gin" = "v1.12.0"
"golang.org/x/text" = "v0.44.0"
"golang.org/x/net" = "v0.64.0"
"github.com/quic-go/quic-go" = "v0.59.1"
"github.com/puffball1567/kranbelk/tests/native_support" = "v0.0.0"
[go.replacements]
"github.com/puffball1567/kranbelk/tests/native_support" = "./support"
EOF
cd "$test_dir/source"
"$keika_command" deps lock
"$keika_command" emit-go -package kranbelk -o "$test_dir/checks/kranbelk.go" core.km
cp "$project_dir/tests/"*_test.go "$test_dir/checks/"
cd "$test_dir/checks"
go mod init example.com/kranbelk-test >/dev/null
go mod edit -go=1.25 -require=github.com/gin-gonic/gin@v1.12.0 -require=golang.org/x/text@v0.44.0 -require=golang.org/x/net@v0.64.0 -require=github.com/quic-go/quic-go@v0.59.1 -require=github.com/puffball1567/kranbelk/tests/native_support@v0.0.0 -require=modernc.org/sqlite@v1.41.0
go mod edit -replace=github.com/puffball1567/kranbelk/tests/native_support=../source/support
go mod tidy
go test -timeout 5m -coverprofile=raw-coverage.out ./...
go run "$project_dir/scripts/coverage/main.go" -- kranbelk.go raw-coverage.out coverage.out
go tool cover -func=coverage.out
coverage=$(go tool cover -func=coverage.out | awk '/^total:/ {gsub("%", "", $3); print $3}')
if ! awk -v coverage="$coverage" 'BEGIN {exit !(coverage >= 98.0)}'; then
  printf 'statement coverage is %s%%, want at least 98.0%%\n' "$coverage" >&2
  exit 1
fi
if [ "${KRANBELK_RACE:-0}" = 1 ]; then go test -race -timeout 5m ./...; fi
