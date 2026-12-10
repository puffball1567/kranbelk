#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
cli_binary=${KRANBELK_CLI_BINARY:-}

cd "$project_dir"
if [ -z "$cli_binary" ]; then
  cli_binary="$test_dir/kranbelk"
  "$keika_command" build -o "$cli_binary" cmd/kranbelk/main.km
fi
"$cli_binary" new "$test_dir/app" --module example.com/kranbelk-blueprint-probe --preset api
mkdir -p "$test_dir/library"
cp "$project_dir/LICENSE" "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$test_dir/library/"
cat >> "$test_dir/app/kinmokusei.toml" <<'EOF'

[replace]
"github.com/puffball1567/kranbelk" = "../library"
EOF
cd "$test_dir/app"
"$keika_command" deps lock
cat > database/migrations/000001_alter_users.km <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("users")?;
  table.string("status").required().defaultString("pending");
  table.defaultString("name", "O'Brien");
  table.defaultInteger("priority", 1);
  table.defaultBoolean("active", true);
  table.defaultCurrentTimestamp("reviewed_at");
  table.indexColumns("ix_users_name_priority", ["name", "priority"]);
  table.uniqueColumns("uq_users_name_active", ["name", "active"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("users")?;
  table.dropNamedIndex("uq_users_name_active").dropNamedIndex("ix_users_name_priority");
  table.dropDefault("reviewed_at").dropDefault("active").dropDefault("priority");
  table.dropDefault("name").dropColumn("status");
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
touch database/migrations/000001_alter_users.up.sql database/migrations/000001_alter_users.down.sql
cat > database/migrations/000002_create_events.km <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.createTable("events")?;
  table.id();
  table.string("message").index();
  table.boolean("processed");
  table.belongsTo("Team", "teams");
  table.indexColumns("ix_events_processed_created", ["processed", "created_at"]);
  table.uniqueColumns("uq_events_message_team", ["message", "team_id"]);
  table.timestamps();
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  schema.dropTable("events")?;
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
touch database/migrations/000002_create_events.up.sql database/migrations/000002_create_events.down.sql
cat > database/migrations/000003_create_memberships.km <<'EOF'
import { MigrationBlueprint, writeMigrationBlueprint } from "kranbelk";
import go fmt from "fmt";
import go os from "os";

function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.createTable("memberships")?;
  table.belongsTo("Team", "teams");
  table.belongsTo("User", "users");
  table.compositePrimaryKey(["team_id", "user_id"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  schema.dropTable("memberships")?;
  return ok();
}

function main(): void {
  const [compileError] = writeMigrationBlueprint(os.Getenv("KRANBELK_MIGRATION_SPEC"), up, down);
  if (compileError != nil) { fmt.Fprintln(os.Stderr, compileError.Error()); os.Exit(1); }
}
EOF
touch database/migrations/000003_create_memberships.up.sql database/migrations/000003_create_memberships.down.sql
"$cli_binary" migrate:compile --backend postgres
rg "SET DEFAULT 'O''Brien'" database/migrations/000001_alter_users.up.sql >/dev/null
rg 'VARCHAR\(191\) NOT NULL DEFAULT' database/migrations/000001_alter_users.up.sql >/dev/null
rg 'DROP DEFAULT' database/migrations/000001_alter_users.down.sql >/dev/null
rg 'CREATE INDEX "ix_users_name_priority" ON "users" \("name", "priority"\)' database/migrations/000001_alter_users.up.sql >/dev/null
rg 'DROP INDEX "ix_users_name_priority"' database/migrations/000001_alter_users.down.sql >/dev/null
rg 'CREATE INDEX "ix_events_processed_created" ON "events" \("processed", "created_at"\)' database/migrations/000002_create_events.up.sql >/dev/null
rg 'CREATE UNIQUE INDEX "uq_events_message_team" ON "events" \("message", "team_id"\)' database/migrations/000002_create_events.up.sql >/dev/null
rg 'PRIMARY KEY \("team_id", "user_id"\)' database/migrations/000003_create_memberships.up.sql >/dev/null
if rg '^  "id" |^  "created_at" |^  "updated_at" ' database/migrations/000003_create_memberships.up.sql >/dev/null; then exit 1; fi
"$cli_binary" migrate:compile --backend postgres --verify
up_file=database/migrations/000001_alter_users.up.sql
printf '%s\n' '-- drift' >> "$up_file"
if verify_output=$("$cli_binary" migrate:compile --backend postgres --verify 2>&1); then
  printf 'migration verification accepted SQL that differs from its blueprint\n' >&2
  exit 1
fi
case "$verify_output" in
  *'differs from its blueprint'*) ;;
  *) printf 'unexpected migration verification error: %s\n' "$verify_output" >&2; exit 1 ;;
esac
rg -- '-- drift' "$up_file" >/dev/null
"$cli_binary" migrate:compile --backend postgres
"$cli_binary" migrate:compile --backend postgres --verify
down_file=database/migrations/000003_create_memberships.down.sql
mv "$down_file" "$down_file.hold"
if "$cli_binary" migrate:compile --backend postgres --verify >/dev/null 2>&1; then
  printf 'migration verification accepted a missing down file\n' >&2
  exit 1
fi
mv "$down_file.hold" "$down_file"
"$cli_binary" migrate:compile --backend mysql
"$cli_binary" migrate:compile --backend mysql --verify
rg "SET DEFAULT \('O''Brien'\)" database/migrations/000001_alter_users.up.sql >/dev/null
rg 'SET DEFAULT \(CURRENT_TIMESTAMP\(6\)\)' database/migrations/000001_alter_users.up.sql >/dev/null
rg 'CREATE UNIQUE INDEX `uq_users_name_active` ON `users` \(`name`, `active`\)' database/migrations/000001_alter_users.up.sql >/dev/null
rg 'DROP INDEX `ix_users_name_priority` ON `users`' database/migrations/000001_alter_users.down.sql >/dev/null
rg 'CREATE INDEX `ix_events_processed_created` ON `events` \(`processed`, `created_at`\)' database/migrations/000002_create_events.up.sql >/dev/null
rg 'CREATE UNIQUE INDEX `uq_events_message_team` ON `events` \(`message`, `team_id`\)' database/migrations/000002_create_events.up.sql >/dev/null
rg 'PRIMARY KEY \(`team_id`, `user_id`\)' database/migrations/000003_create_memberships.up.sql >/dev/null
if rg '^  `id` |^  `created_at` |^  `updated_at` ' database/migrations/000003_create_memberships.up.sql >/dev/null; then exit 1; fi
cp "$project_dir/tests/fixtures/fake_migrate.sh" "$test_dir/migrate"
chmod +x "$test_dir/migrate"
printf '%s\n' 'invalid blueprint source' > database/migrations/000001_alter_users.km
migration_url='mysql://test:secret@tcp(127.0.0.1:3306)/unused'
trace_file="$test_dir/precompiled-trace"
KRANBELK_MIGRATION_DATABASE_URL="$migration_url" KRANBELK_MIGRATE_BINARY="$test_dir/migrate" KRANBELK_MIGRATE_TRACE="$trace_file" "$cli_binary" migrate --precompiled
if [ "$(tr '\n' '|' < "$trace_file")" != "-path|database/migrations|-database|$migration_url|up|" ]; then
  printf 'precompiled migrate passed unexpected arguments\n' >&2
  exit 1
fi
KRANBELK_MIGRATION_DATABASE_URL="$migration_url" KRANBELK_MIGRATE_BINARY="$test_dir/migrate" KRANBELK_MIGRATE_TRACE="$trace_file" "$cli_binary" migrate:rollback --precompiled
if [ "$(tr '\n' '|' < "$trace_file")" != "-path|database/migrations|-database|$migration_url|down|1|" ]; then
  printf 'precompiled rollback passed unexpected arguments\n' >&2
  exit 1
fi
up_file=database/migrations/000003_create_memberships.up.sql
mv "$up_file" "$up_file.hold"
: > "$up_file"
if KRANBELK_MIGRATION_DATABASE_URL="$migration_url" KRANBELK_MIGRATE_BINARY="$test_dir/migrate" KRANBELK_MIGRATE_TRACE="$test_dir/should-not-run" "$cli_binary" migrate --precompiled >/dev/null 2>&1; then
  printf 'precompiled migrate accepted empty SQL\n' >&2
  exit 1
fi
test ! -e "$test_dir/should-not-run"
mv "$up_file.hold" "$up_file"
printf 'kranbelk migration blueprint compile integration ok\n'
