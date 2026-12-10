# SQL seeds

Kranbelk provides `SQLSeed` and `runSQLSeedsForEnvironment` for application-owned
seed data. Each seed lists the environments where it is allowed to run.
Each named callback receives the same `context.Context` and `*sql.Tx`; callbacks
run in the supplied order inside one transaction. A failure or cancellation
rolls back the batch. The application chooses its `database/sql` driver, DSN,
SQL, and which seeds to run. The framework keeps no seed history, so write
repeatable seeds (for example, insert a stable ID only when absent).

```sh
kranbelk make seeder Accounts
kranbelk db:seed --environment development
```

`make seeder` creates `database/seeders/accounts_seeder.km` with a typed
`seedAccounts(context, transaction)` callback. Replace its body with your DML.
`db:seed` requires an explicit `--environment` and passes it to
`database/seeders/main.km` as `KRANBELK_SEED_ENVIRONMENT`. That entrypoint
belongs to the application: register its chosen driver, open the pool with
`openSQLDatabase`, import the seed callbacks, and pass them to
`runSQLSeedsForEnvironment` with a seed such as
`SQLSeed { name: "accounts", run: seedAccounts, environments: ["development", "test"] }`.
The runner checks every seed's name, callback, and environment tags before
opening a transaction. It runs only seeds tagged for the requested environment,
and fails if none match. In particular, development data cannot run in
`production` unless it is explicitly tagged for that environment. Environment
names are case-sensitive. The application must read and pass the forwarded
environment; the CLI cannot enforce selection inside an application-owned
entrypoint. Run migrations before seeds.

Both seed runners explicitly accept `SQLDatabase | null` for Result-based
configuration rejection. A missing database fails before batch validation or
work. Missing callbacks are rejected while validating the complete seed list,
before reading/invoking them. A later invalid seed prevents earlier valid seeds
from starting; an inactive environment tag does not bypass this validation.
No transaction begins and no seed callback runs on configuration rejection.

The [working SQLite example](examples/seeding/main.km.in) shows the complete
entrypoint and an [idempotent seed](examples/seeding/accounts_seeder.km.in);
`sh scripts/test_seeding.sh` generates an app and executes `db:seed` twice
against a disposable database file.

`runSQLSeeds` remains available for callers that intentionally run every seed;
it ignores environment tags. Existing entrypoints must adopt
`runSQLSeedsForEnvironment` to gain environment filtering. A production seed
command must therefore use an updated entrypoint and an explicit environment.

The example creates its own table only to run standalone. In an application,
define the schema in a [versioned migration](MIGRATIONS.md). Use the supplied
transaction for every write in a callback. Calling the pool separately would
put that write outside the batch transaction. Seeds should be DML only: MySQL
and MariaDB can commit around DDL, so DDL in a seed cannot be treated as an
atomic part of the batch.

For test data, `SQLFactory<T>` can generate typed rows inside an existing seed
transaction with `insertSQLFactory`. To assert against temporary rows that are
always rolled back, use `withSQLTestFactory`; see [typed test fixtures](DATABASE.md#typed-test-fixtures).

The [server SQL integration example](examples/sql-backends/test_database.km.in)
tests the same environment selection against disposable PostgreSQL, MariaDB,
and MySQL databases. It checks repeated execution, exclusion of test-only rows
from production, rollback after a failing callback, and database isolation.
The [SQL backend CI matrix](.github/workflows/sql-backends.yml) runs all three
dialects. Seed SQL remains application-owned; use each database's supported
upsert syntax for repeatable writes.
