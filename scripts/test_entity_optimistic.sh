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
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then "$keika_command" build -o "$cli" cmd/kranbelk/main.km; fi
mkdir -p "$test_dir/library"
cp LICENSE kranbelk.km go.mod kinmokusei.toml kinmokusei.lock "$test_dir/library/"
"$cli" new "$test_dir/app" --module example.com/entity-optimistic --database "$backend"
mkdir -p "$test_dir/app/adapter" "$test_dir/app/orm-models"
cp LICENSE adapters/gorm/adapter.go adapters/gorm/execution.go adapters/gorm/connection.go adapters/gorm/go.mod adapters/gorm/go.sum "$test_dir/app/adapter/"
cp LICENSE "$test_dir/app/orm-models/"
cat >> "$test_dir/app/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
cd "$test_dir/app"
"$cli" make entity Folder --table kranbelk_lock_folders --fields 'name:string:required' --has-many 'Documents:Document:FolderID'
"$cli" make entity Document --table kranbelk_lock_documents --fields 'title:string:required,body:string:nullable,active:bool' --belongs-to 'Folder?' --optimistic-lock
"$cli" make entity Admin/Note --table kranbelk_lock_notes --fields 'text:string' --optimistic-lock
cp "$project_dir/tests/fixtures/generated_entity_optimistic.km.in" tests/optimistic.km
"$keika_command" deps lock
"$keika_command" check tests/optimistic.km
"$keika_command" build -o "$test_dir/optimistic-check" tests/optimistic.km
if [ "$backend" = sqlite ]; then
  KRANBELK_DB_DSN=:memory: GIN_MODE=release "$test_dir/optimistic-check"
else
  : "${KRANBELK_SQL_DSN:?set a disposable database DSN}"
  KRANBELK_DB_DSN="$KRANBELK_SQL_DSN" GIN_MODE=release "$test_dir/optimistic-check"
fi
