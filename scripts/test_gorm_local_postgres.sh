#!/bin/sh
set -eu

postgres_bin=/usr/lib/postgresql/14/bin
test_root=$(mktemp -d)
started=0
cleanup() {
  if [ "$started" -eq 1 ]; then
    "$postgres_bin/pg_ctl" -D "$test_root/data" -m fast -w stop >/dev/null 2>&1 || true
  fi
  rm -rf "$test_root"
}
trap cleanup EXIT HUP INT TERM

"$postgres_bin/initdb" --no-instructions --auth-local=trust --auth-host=trust -D "$test_root/data" >"$test_root/init.log" 2>&1
started=1
"$postgres_bin/pg_ctl" -D "$test_root/data" -o "-k $test_root -h 127.0.0.1 -p 55433" -l "$test_root/postgres.log" -w start
"$postgres_bin/createdb" -h "$test_root" -p 55433 -U "$(id -un)" kranbelk_test
KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_gorm_backends.sh" postgres
if [ "${KRANBELK_TEST_GENERATED_MODEL:-0}" = 1 ]; then
  KRANBELK_SQL_BACKEND=postgres KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_gorm_model_generator.sh"
fi
if [ "${KRANBELK_TEST_ENTITY:-0}" = 1 ]; then
  KRANBELK_SQL_BACKEND=postgres KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_entity_repository.sh"
  KRANBELK_SQL_BACKEND=postgres KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_entity_relations.sh"
  KRANBELK_SQL_BACKEND=postgres KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_entity_optimistic.sh"
fi
if [ "${KRANBELK_TEST_SESSION:-0}" = 1 ]; then
  KRANBELK_SQL_DSN="host=$test_root port=55433 user=$(id -un) dbname=kranbelk_test sslmode=disable" sh "$(dirname "$0")/test_sql_session.sh" postgres
fi
if [ "${KRANBELK_TEST_MIGRATIONS:-0}" = 1 ]; then
  KRANBELK_MIGRATION_DATABASE_URL="postgres://$(id -un)@127.0.0.1:55433/kranbelk_test?sslmode=disable" sh "$(dirname "$0")/test_migration_cli.sh"
fi
if [ "${KRANBELK_TEST_DISPOSABLE_DB:-0}" = 1 ]; then
  KRANBELK_SQL_TEST_ADMIN_DSN="postgres://$(id -un)@127.0.0.1:55433/postgres?sslmode=disable" \
  KRANBELK_SQL_DSN="postgres://$(id -un)@127.0.0.1:55433/kranbelk_test?sslmode=disable" \
  KRANBELK_MIGRATION_DATABASE_URL="postgres://$(id -un)@127.0.0.1:55433/kranbelk_test?sslmode=disable" \
  sh "$(dirname "$0")/test_sql_server_test_database.sh" postgres
fi
