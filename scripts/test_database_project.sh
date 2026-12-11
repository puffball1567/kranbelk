#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cd "$project_dir"
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk$(go env GOEXE)}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library"
cp LICENSE kranbelk.km go.mod kinmokusei.toml kinmokusei.lock "$test_dir/library/"
"$cli" new "$test_dir/app" --module example.com/database-check --database sqlite
mkdir -p "$test_dir/app/adapter"
cp LICENSE adapters/gorm/adapter.go adapters/gorm/execution.go adapters/gorm/connection.go adapters/gorm/go.mod adapters/gorm/go.sum "$test_dir/app/adapter/"
cp tests/fixtures/generated_database.km "$test_dir/app/tests/database.km"
cat >> "$test_dir/app/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check app/main.km
"$keika_command" build -o "$test_dir/database-check" tests/database.km
GIN_MODE=release "$test_dir/database-check"
mkdir -p "$test_dir/checks"
cp "$project_dir/tests/database_project/"*_test.go "$test_dir/checks/"
. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache
cd "$test_dir/checks"
go mod init example.com/database-project-test >/dev/null
go mod edit -go=1.25 -require=modernc.org/sqlite@v1.41.0
go mod tidy
KRANBELK_CLI_BINARY="$cli" KRANBELK_DATABASE_APP="$test_dir/app" go test -timeout 4m ./...
cd "$test_dir/app"
# Compile every server dialect with the same application dependencies, then
# prove an unset DSN fails before attempting a network connection.
for backend in postgres mariadb mysql; do
  "$cli" new "$test_dir/$backend" --module example.com/database-check --database "$backend"
  cp "$test_dir/$backend/app/database.km" app/database.km
  "$keika_command" check app/batch.km
  "$keika_command" check app/main.km
  "$keika_command" build -o "$test_dir/server-$backend" app/main.km
  if KRANBELK_DB_DSN='' "$test_dir/server-$backend" > "$test_dir/error" 2>&1; then
    printf '%s unexpectedly started without a DSN\n' "$backend" >&2
    exit 1
  fi
  if ! grep -q 'KRANBELK_DB_DSN must not be empty' "$test_dir/error"; then
    cat "$test_dir/error" >&2
    exit 1
  fi
  KRANBELK_DB_DSN='' KRANBELK_ROUTES=1 "$test_dir/server-$backend" > "$test_dir/routes"
  test -s "$test_dir/routes"
done
