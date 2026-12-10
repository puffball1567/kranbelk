# PostgreSQL, MariaDB, and MySQL integration

This optional Kinmokusei example uses Kranbelk's `SQLDatabase` with
[`pgx`'s `database/sql` adapter](https://pkg.go.dev/github.com/jackc/pgx/v5/stdlib)
for PostgreSQL and [`go-sql-driver/mysql`](https://github.com/go-sql-driver/mysql)
for MariaDB and MySQL. The drivers belong only to this example; Kranbelk's core
does not require a database. The example selects `postgres`, `mariadb`, or
`mysql` through `KRANBELK_SQL_BACKEND` and reads the connection string from
`KRANBELK_SQL_DSN`. It does not print the connection string.
It passes a bounded `SQLPoolOptions` value when opening the pool (4 open, 2 idle,
5-minute lifetime, 1-minute idle time); deployed applications should size these
limits for their database and number of instances.

The checker creates a uniquely named table in the selected database, performs
Unicode CRUD and optimistic version checks, verifies commit, callback-failure
rollback, rollback-only test work, and a canceled transaction, then drops the
table. Run it only against a disposable database where the user may create and
drop tables. The table is cleaned up after an ordinary test failure, but an
abrupt process kill may leave it behind with the `kranbelk_probe_` prefix.

The optional [disposable database test](../../scripts/test_sql_server_test_database.sh)
creates a uniquely named database using an administrator connection, runs the
project's versioned migrations through `kranbelk migrate`, then checks the
migrated table and environment-tagged SQL seeds. It verifies that production
excludes test-only data, repeat seeding is idempotent, and a failed batch rolls
back. A second database verifies isolation before both are dropped. Set
`KRANBELK_SQL_TEST_ADMIN_DSN` to a connection with database creation and deletion
privileges, and use DSN and migration URL templates ending in `/kranbelk_test`
(before optional query parameters). For the local MySQL Compose service:

```sh
KRANBELK_SQL_TEST_ADMIN_DSN='root:local-root-only@tcp(127.0.0.1:53306)/' \
KRANBELK_SQL_DSN='root:local-root-only@tcp(127.0.0.1:53306)/kranbelk_test?parseTime=true&charset=utf8mb4' \
KRANBELK_MIGRATION_DATABASE_URL='mysql://root:local-root-only@tcp(127.0.0.1:53306)/kranbelk_test?multiStatements=true' \
  sh scripts/test_sql_server_test_database.sh mysql
```

Install the optional `migrate` binary as described in [Migrations](../../MIGRATIONS.md)
or set `KRANBELK_MIGRATE_BINARY`. The Compose application account is scoped to
`kranbelk_test`, so the disposable DB test uses the local root account for its
generated databases. The CI matrix exercises PostgreSQL, MariaDB, and MySQL.

To run all three locally with Docker Compose:

```sh
docker compose -f examples/sql-backends/compose.yaml up -d

KRANBELK_SQL_DSN='postgres://kranbelk:local-test-only@127.0.0.1:55432/kranbelk_test?sslmode=disable' \
  sh scripts/test_sql_backends.sh postgres
KRANBELK_SQL_DSN='kranbelk:local-test-only@tcp(127.0.0.1:53307)/kranbelk_test?parseTime=true&timeout=5s&charset=utf8mb4' \
  sh scripts/test_sql_backends.sh mariadb
KRANBELK_SQL_DSN='kranbelk:local-test-only@tcp(127.0.0.1:53306)/kranbelk_test?parseTime=true&timeout=5s&charset=utf8mb4' \
  sh scripts/test_sql_backends.sh mysql

docker compose -f examples/sql-backends/compose.yaml down -v
```

The Compose file binds each database only to `127.0.0.1` and creates a separate
`kranbelk_test` database in each container. Its credentials are for local tests
only. The MySQL image is the [Docker Official Image packaging for MySQL Community Server](https://github.com/docker-library/mysql),
not Enterprise Edition. [MySQL Community Edition](https://www.mysql.com/products/community/index.html)
is freely downloadable under the GPL, so a local check needs no paid edition.
The [SQL backends workflow](../../.github/workflows/sql-backends.yml) runs this
same checker against all three services for relevant changes and can be started
manually.

The checker generates its basic CRUD statements through `SQLDialect`; it uses
`$1`, `$2`, ... with PostgreSQL and `?` with MariaDB/MySQL, while keeping values
as driver parameters. It also checks a filtered count and the second page of
an ordered result set. It quotes its generated table identifier through the same
API. It creates and drops the table outside Kranbelk's transaction
helpers because [MariaDB](https://mariadb.com/docs/server/reference/sql-statements/transactions/sql-statements-that-cause-an-implicit-commit)
and [MySQL](https://dev.mysql.com/doc/refman/8.4/en/implicit-commit.html) commit
around ordinary DDL. The helpers here are exercised only with InnoDB row writes.
The SQLite example's migration SQL and rollback assumptions are not reused as
a cross-database migration system.
