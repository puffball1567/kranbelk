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
"$cli" new "$test_dir/app" --module example.com/entity-relations --database "$backend"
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
"$cli" make entity NullableRecord --table kranbelk_nullable_records --fields 'title:string:nullable,enabled:bool:nullable,quantity:int:nullable,balance:int64:nullable,total:uint64:nullable,ratio:float64:nullable,occurred_at:time.Time:nullable,payload:bytes:nullable' --projection 'Summary:title,enabled,balance,payload;Identity:id,createdAt'
if "$cli" make entity Invalid --many-to-many 'Labels:Label:kranbelk_team_labels:TeamID:TeamId' > "$test_dir/invalid.log" 2>&1; then
  printf 'make entity accepted overlapping many-to-many join keys\n' >&2
  exit 1
fi
test ! -e orm-models/invalid.go
"$cli" make entity Team --table kranbelk_relation_teams --fields 'name:string:required' --has-many 'Members:Member:TeamID' --many-to-many 'Labels:Label:kranbelk_team_labels:TeamID:LabelID'
"$cli" make entity Label --table kranbelk_relation_labels --fields 'name:string:required' --many-to-many 'Teams:Team:kranbelk_team_labels:LabelID:TeamID'
"$cli" make entity Member --table kranbelk_relation_members --fields 'name:string:required,nickname:string:nullable' --belongs-to 'Team?' --projection 'Summary:id,name,teamID;Roster:id,name,teamName=team.name/string,relatedID=Team.id/uint64;TypeCheck:invalid=team.name/int64'
"$cli" make entity Admin/Node --table kranbelk_relation_nodes --fields 'label:string' --belongs-to 'Node?' --has-many 'Children:Node:NodeID'
cat "$project_dir/tests/fixtures/generated_entity_relations.km.in" "$project_dir/tests/fixtures/entity_query_contracts.km.in" "$project_dir/tests/fixtures/entity_query_group_contracts.km.in" "$project_dir/tests/fixtures/entity_query_related_contracts.km.in" "$project_dir/tests/fixtures/entity_query_join_contracts.km.in" "$project_dir/tests/fixtures/entity_query_cursor_contracts.km.in" "$project_dir/tests/fixtures/entity_query_count_contracts.km.in" "$project_dir/tests/fixtures/entity_query_count_group_contracts.km.in" "$project_dir/tests/fixtures/entity_query_integer_contracts.km.in" > tests/relations.km
"$keika_command" deps lock
"$keika_command" check tests/relations.km
"$keika_command" build -o "$test_dir/relations-check" tests/relations.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -race -buildvcs=false -o "$test_dir/relations-check" .); fi
if [ "$backend" = sqlite ]; then
  KRANBELK_DB_DSN=:memory: GIN_MODE=release "$test_dir/relations-check"
else
  : "${KRANBELK_SQL_DSN:?set a disposable database DSN}"
  KRANBELK_DB_DSN="$KRANBELK_SQL_DSN" GIN_MODE=release "$test_dir/relations-check"
fi
