#!/bin/sh
set -eu

test_root=$(mktemp -d)
server_pid=
cleanup() {
  if [ -n "$server_pid" ]; then
    mariadb-admin --no-defaults --socket="$test_root/mysql.sock" -uroot shutdown >/dev/null 2>&1 || kill -TERM "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$test_root"
}
trap cleanup EXIT HUP INT TERM

mariadb-install-db --no-defaults --datadir="$test_root/data" --auth-root-authentication-method=normal --skip-test-db >"$test_root/init.log" 2>&1
mariadbd --no-defaults --datadir="$test_root/data" --socket="$test_root/mysql.sock" --pid-file="$test_root/mysql.pid" --skip-networking --log-error="$test_root/mysql.log" &
server_pid=$!

ready=0
for attempt in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  if mariadb-admin --no-defaults --socket="$test_root/mysql.sock" -uroot ping >/dev/null 2>&1; then
    ready=1
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then break; fi
  sleep 1
done
if [ "$ready" -ne 1 ]; then
  cat "$test_root/init.log" "$test_root/mysql.log" >&2
  exit 1
fi

mariadb --no-defaults --socket="$test_root/mysql.sock" -uroot -e 'CREATE DATABASE kranbelk_test CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'
KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_gorm_backends.sh" mariadb
if [ "${KRANBELK_TEST_GENERATED_MODEL:-0}" = 1 ]; then
  KRANBELK_SQL_BACKEND=mariadb KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_gorm_model_generator.sh"
fi
if [ "${KRANBELK_TEST_ENTITY:-0}" = 1 ]; then
  KRANBELK_SQL_BACKEND=mariadb KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_entity_repository.sh"
  KRANBELK_SQL_BACKEND=mariadb KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_entity_relations.sh"
  KRANBELK_SQL_BACKEND=mariadb KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_entity_optimistic.sh"
fi
if [ "${KRANBELK_TEST_SESSION:-0}" = 1 ]; then
  KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" sh "$(dirname "$0")/test_sql_session.sh" mariadb
fi
if [ "${KRANBELK_TEST_MIGRATIONS:-0}" = 1 ]; then
  KRANBELK_MIGRATION_DATABASE_URL="mysql://root@unix($test_root/mysql.sock)/kranbelk_test?multiStatements=true" sh "$(dirname "$0")/test_migration_cli.sh"
fi
if [ "${KRANBELK_TEST_DISPOSABLE_DB:-0}" = 1 ]; then
  KRANBELK_SQL_TEST_ADMIN_DSN="root@unix($test_root/mysql.sock)/" \
  KRANBELK_SQL_DSN="root@unix($test_root/mysql.sock)/kranbelk_test?parseTime=true&charset=utf8mb4" \
  KRANBELK_MIGRATION_DATABASE_URL="mysql://root@unix($test_root/mysql.sock)/kranbelk_test?multiStatements=true" \
  sh "$(dirname "$0")/test_sql_server_test_database.sh" mariadb
fi
