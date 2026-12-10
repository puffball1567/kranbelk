#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
backend=${1:-sqlite}
case "$backend" in
  sqlite) ;;
  postgres|mariadb|mysql) : "${KRANBELK_SQL_DSN:?set KRANBELK_SQL_DSN to a disposable test database}" ;;
  *) printf 'usage: sh scripts/test_sql_session.sh [sqlite|postgres|mariadb|mysql]\n' >&2; exit 2 ;;
esac
mkdir -p "$test_dir/library" "$test_dir/adapter" "$test_dir/app"
cp "$project_dir/LICENSE" "$test_dir/app/"
mkdir -p "$test_dir/app/migrations"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/LICENSE" "$project_dir/adapters/sql-session/index.km" "$project_dir/adapters/sql-session/go.mod" "$project_dir/adapters/sql-session/kinmokusei.toml" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/sql-session/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"
cp "$project_dir/examples/sql-session/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/sql-session/migrations/"*.sql "$test_dir/app/migrations/"
cp "$project_dir/examples/sql-session/go.mod" "$test_dir/app/go.mod"
sed -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/sql-session"@= "../adapter"@' "$project_dir/examples/sql-session/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
KRANBELK_SQL_BACKEND="$backend" KRANBELK_SESSION_DB="$test_dir/sessions.db" KRANBELK_SESSION_MIGRATIONS="$test_dir/app/migrations" "$keika_command" run main.km
