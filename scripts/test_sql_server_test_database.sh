#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
backend=${1:-}
mode=${2:-test}
case "$backend" in
  postgres|mariadb|mysql) ;;
  *) printf 'usage: sh scripts/test_sql_server_test_database.sh postgres|mariadb|mysql [test|check]\n' >&2; exit 2 ;;
esac
case "$mode" in
  test)
    : "${KRANBELK_SQL_TEST_ADMIN_DSN:?set an administrator DSN for a disposable test server}"
    : "${KRANBELK_SQL_DSN:?set a kranbelk_test database DSN}"
    : "${KRANBELK_MIGRATION_DATABASE_URL:?set a kranbelk_test migration URL}"
    ;;
  check) ;;
  *) printf 'mode must be test or check\n' >&2; exit 2 ;;
esac

test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
mkdir -p "$test_dir/library" "$test_dir/app/database/migrations"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/examples/sql-backends/test_database.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/sql-backends/go.mod" "$test_dir/app/go.mod"
sed 's@= "../.."@= "../library"@' "$project_dir/examples/sql-backends/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cat > "$test_dir/app/database/migrations/000001_create_test_accounts.up.sql" <<'EOF'
CREATE TABLE kranbelk_test_accounts (id BIGINT PRIMARY KEY, name VARCHAR(100) NOT NULL);
EOF
cat > "$test_dir/app/database/migrations/000001_create_test_accounts.down.sql" <<'EOF'
DROP TABLE kranbelk_test_accounts;
EOF

cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "$mode" = check ]; then exit 0; fi

cd "$project_dir"
"$keika_command" build -o "$test_dir/kranbelk" cmd/kranbelk/main.km
cd "$test_dir/app"
KRANBELK_SQL_BACKEND="$backend" KRANBELK_SQL_TEST_CLI="$test_dir/kranbelk" KRANBELK_SQL_TEST_PROJECT="$test_dir/app" "$keika_command" run main.km
