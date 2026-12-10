#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cd "$project_dir"
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk}
backend=${KRANBELK_SQL_BACKEND:-sqlite}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library"
cp LICENSE kranbelk.km go.mod kinmokusei.toml kinmokusei.lock "$test_dir/library/"
mkdir -p "$test_dir/sql-outbox"
cp LICENSE adapters/sql-outbox/index.km adapters/sql-outbox/go.mod "$test_dir/sql-outbox/"
sed 's@= "../.."@= "../library"@' adapters/sql-outbox/kinmokusei.toml > "$test_dir/sql-outbox/kinmokusei.toml"
"$cli" new "$test_dir/app" --module example.com/entity-check --database "$backend"
mkdir -p "$test_dir/app/adapter" "$test_dir/app/orm-models"
cp LICENSE adapters/gorm/adapter.go adapters/gorm/execution.go adapters/gorm/connection.go adapters/gorm/go.mod adapters/gorm/go.sum "$test_dir/app/adapter/"
cp LICENSE "$test_dir/app/orm-models/"
awk '/^\[dependencies\]$/ { print; print "\"github.com/puffball1567/kranbelk/adapters/sql-outbox\" = \"v0.1.0\""; next } { print }' \
  "$test_dir/app/kinmokusei.toml" > "$test_dir/kinmokusei.toml"
mv "$test_dir/kinmokusei.toml" "$test_dir/app/kinmokusei.toml"
cat >> "$test_dir/app/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../library"
"github.com/puffball1567/kranbelk/adapters/sql-outbox" = "../sql-outbox"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
cd "$test_dir/app"
"$cli" make entity Account --table kranbelk_entity_accounts --fields 'name:string:unique,active:bool,count:int,score:float64,total:uint64,balance:int64,joined_at:time.Time,data:bytes'
"$cli" make entity Admin/Profile --table kranbelk_entity_profiles --fields 'title:string:required'
"$cli" make entity Empty --table kranbelk_entity_empty
cp "$project_dir/tests/fixtures/generated_entity.km.in" tests/entity.km
"$keika_command" deps lock
"$keika_command" check tests/entity.km
"$keika_command" build -o "$test_dir/entity-check" tests/entity.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -race -buildvcs=false -o "$test_dir/entity-check" .); fi
if [ "$backend" = sqlite ]; then
  KRANBELK_DB_DSN=:memory: GIN_MODE=release "$test_dir/entity-check"
else
  : "${KRANBELK_SQL_DSN:?set a disposable database DSN}"
  KRANBELK_DB_DSN="$KRANBELK_SQL_DSN" GIN_MODE=release "$test_dir/entity-check"
fi
