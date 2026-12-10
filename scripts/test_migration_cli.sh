#!/bin/sh
set -eu

: "${KRANBELK_MIGRATION_DATABASE_URL:?set a disposable migration database URL}"
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

cd "$project_dir"
"$keika_command" build -o "$test_dir/kranbelk" cmd/kranbelk/main.km
"$test_dir/kranbelk" new "$test_dir/app" --module example.com/kranbelk-migration-probe --preset api
mkdir -p "$test_dir/library"
cp "$project_dir/LICENSE" "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$test_dir/library/"
cat >> "$test_dir/app/kinmokusei.toml" <<'EOF'

[replace]
"github.com/puffball1567/kranbelk" = "../library"
EOF
cd "$test_dir/app"
"$test_dir/kranbelk" make migration create_probe
set -- database/migrations/*_create_probe.up.sql
test -f "$1"
up_file=$1
down_file=${up_file%.up.sql}.down.sql
test -f "$down_file"
printf 'CREATE TABLE kranbelk_migration_probe (id BIGINT PRIMARY KEY);\n' > "$up_file"
printf 'DROP TABLE kranbelk_migration_probe;\n' > "$down_file"

case "$KRANBELK_MIGRATION_DATABASE_URL" in
  postgres:*) migration_backend=postgres ;;
  mysql:*) migration_backend=mysql ;;
  *) printf 'unsupported migration test URL\n' >&2; exit 2 ;;
esac
if "$test_dir/kranbelk" make model Orphan --orm gorm --table kranbelk_orphans --migration --backend "$migration_backend" --belongs-to Team; then
  printf 'model migration accepted a missing parent table mapping\n' >&2
  exit 1
fi
test ! -f orm-models/orphan.go
"$test_dir/kranbelk" make model Team --orm gorm --backend "$migration_backend" --table kranbelk_generated_teams --migration --fields 'name:string:required' --has-many 'Users:User:TeamID'
"$test_dir/kranbelk" make model User --orm gorm --backend "$migration_backend" --table kranbelk_generated_users --migration --fields 'name:string:required,email:string:unique,active:bool' --belongs-to Team --references 'Team:kranbelk_generated_teams'
set -- database/migrations/*_create_kranbelk_generated_users.up.sql
rg 'FOREIGN KEY' "$1" >/dev/null
rg 'CREATE UNIQUE INDEX' "$1" >/dev/null
rg 'TableName\(\)' orm-models/user.go >/dev/null
"$test_dir/kranbelk" make migration create_events --backend "$migration_backend" --table kranbelk_events --blueprint
set -- database/migrations/*_create_events.km
test -f "$1"
cat > "$1" <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.createTable("kranbelk_events")?;
  table.id();
  table.string("message").required().index();
  table.boolean("processed");
  table.belongsTo("Team", "kranbelk_generated_teams");
  table.timestamps();
  table.indexColumns("ix_kranbelk_events_processed_created", ["processed", "created_at"]);
  table.uniqueColumns("uq_kranbelk_events_message_team", ["message", "team_id"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  schema.dropTable("kranbelk_events")?;
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
"$test_dir/kranbelk" migrate:compile --backend "$migration_backend"
up_file=${1%.km}.up.sql
rg 'message' "$up_file" >/dev/null
rg 'FOREIGN KEY' "$up_file" >/dev/null
rg 'CREATE INDEX .*ix_kranbelk_events_processed_created' "$up_file" >/dev/null
rg 'CREATE UNIQUE INDEX .*uq_kranbelk_events_message_team' "$up_file" >/dev/null

"$test_dir/kranbelk" make migration change_events --backend "$migration_backend" --table kranbelk_events --blueprint --alter
set -- database/migrations/*_change_events.km
cat > "$1" <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("kranbelk_events")?;
  table.string("category").required().index().defaultString("general");
  table.integer("priority").required().defaultInteger(0);
  table.dateTime("reviewed_at").defaultCurrentTimestamp();
  table.string("external_key").unique();
  table.renameColumn("message", "body");
  table.index("processed");
  table.defaultString("category", "updated");
  table.defaultInteger("priority", 1);
  table.defaultBoolean("processed", true);
  table.defaultCurrentTimestamp("reviewed_at");
  table.belongsTo("User", "kranbelk_generated_users");
  table.indexColumns("ix_kranbelk_events_processed_priority", ["processed", "priority"]);
  table.uniqueColumns("uq_kranbelk_events_external_priority", ["external_key", "priority"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("kranbelk_events")?;
  table.dropNamedIndex("uq_kranbelk_events_external_priority");
  table.dropNamedIndex("ix_kranbelk_events_processed_priority");
  table.dropBelongsTo("User");
  table.dropDefault("processed");
  table.dropDefault("reviewed_at").dropDefault("priority").dropDefault("category");
  table.dropIndex("processed");
  table.renameColumn("body", "message");
  table.dropUnique("external_key").dropColumn("external_key");
  table.dropColumn("reviewed_at").dropColumn("priority");
  table.dropIndex("category").dropColumn("category");
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
"$test_dir/kranbelk" migrate:compile --backend "$migration_backend"
up_file=${1%.km}.up.sql
rg 'ADD COLUMN' "$up_file" >/dev/null
rg "DEFAULT 'general'" "$up_file" >/dev/null
rg "SET DEFAULT 'updated'|SET DEFAULT \('updated'\)" "$up_file" >/dev/null
rg 'DEFAULT CURRENT_TIMESTAMP' "$up_file" >/dev/null
rg 'RENAME COLUMN' "$up_file" >/dev/null
rg 'FOREIGN KEY' "$up_file" >/dev/null
rg 'CREATE INDEX .*ix_kranbelk_events_processed_priority' "$up_file" >/dev/null
rg 'CREATE UNIQUE INDEX .*uq_kranbelk_events_external_priority' "$up_file" >/dev/null
if [ "$migration_backend" = mysql ]; then
  rg 'DATETIME\(6\) DEFAULT CURRENT_TIMESTAMP\(6\)' "$up_file" >/dev/null
  rg 'SET DEFAULT \(CURRENT_TIMESTAMP\(6\)\)' "$up_file" >/dev/null
fi

"$test_dir/kranbelk" make migration rename_events --backend "$migration_backend" --table kranbelk_events --blueprint --alter
set -- database/migrations/*_rename_events.km
cat > "$1" <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("kranbelk_events")?;
  table.renameTo("kranbelk_records");
  table.boolean("published");
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("kranbelk_records")?;
  table.dropColumn("published");
  table.renameTo("kranbelk_events");
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
"$test_dir/kranbelk" migrate:compile --backend "$migration_backend"

"$test_dir/kranbelk" make migration create_memberships --backend "$migration_backend" --table kranbelk_memberships --blueprint
set -- database/migrations/*_create_memberships.km
cat > "$1" <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.createTable("kranbelk_memberships")?;
  table.belongsTo("Team", "kranbelk_generated_teams");
  table.belongsTo("User", "kranbelk_generated_users");
  table.compositePrimaryKey(["team_id", "user_id"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  schema.dropTable("kranbelk_memberships")?;
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
"$test_dir/kranbelk" migrate:compile --backend "$migration_backend"
up_file=${1%.km}.up.sql
rg 'PRIMARY KEY' "$up_file" >/dev/null
rg 'FOREIGN KEY' "$up_file" >/dev/null
"$test_dir/kranbelk" migrate:compile --backend "$migration_backend" --verify

"$test_dir/kranbelk" migrate
version=$("$test_dir/kranbelk" migrate:status 2>&1)
if [ "$version" != 7 ]; then
  printf 'expected migration version 7, got %s\n' "$version" >&2
  exit 1
fi
for version in 7 6 5 4 3 2 1; do "$test_dir/kranbelk" migrate:rollback; done
"$test_dir/kranbelk" migrate --precompiled
for version in 7 6 5 4 3 2 1; do "$test_dir/kranbelk" migrate:rollback --precompiled; done
printf 'kranbelk SQL migration CLI integration ok\n'
