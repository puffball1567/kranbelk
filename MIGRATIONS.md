# SQL migrations

Kranbelk uses [golang-migrate](https://github.com/golang-migrate/migrate) as its
optional, versioned SQL migration tool. It manages numbered `up.sql` / `down.sql`
files and the applied version. GORM remains optional for model queries; its
`AutoMigrate` does not replace versioned migration history or a down operation.
Projects without SQL storage do not need the `migrate` executable.
For repeatable application data after schema changes, see [SQL seeds](SEEDING.md).
For integration tests, [the server SQL test helper](DATABASE.md#typed-test-fixtures)
creates a generated PostgreSQL, MariaDB, or MySQL database, applies these same
migration files with the Kranbelk CLI, and drops that database at teardown.

Install a `migrate` binary with the PostgreSQL and MySQL drivers enabled (the
MySQL driver also serves MariaDB), for example:

```sh
go install -tags 'postgres mysql' github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1
```

Set `KRANBELK_MIGRATE_BINARY` if the executable is not named `migrate` on PATH.
Set `KRANBELK_MIGRATION_DATABASE_URL` to a golang-migrate database URL. It is
separate from Kranbelk's ordinary `database/sql` driver name and DSN; for
example, PostgreSQL uses `postgres://user:password@host:5432/dbname`, while
MariaDB and MySQL use `mysql://user:password@tcp(host:3306)/dbname`.
Connection options, TLS, and credentials must match the deployment.

For SQLite, install the Pure Go driver variant and use a `sqlite://` URL:

```sh
CGO_ENABLED=0 go install -tags sqlite github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1
export KRANBELK_MIGRATION_DATABASE_URL='sqlite://./app.db?_pragma=foreign_keys(1)'
kranbelk make migration create_teams --backend sqlite --table teams --fields 'name:string:required'
kranbelk make migration create_users --backend sqlite --table users \
  --fields 'name:string:required,email:string:unique,active:bool:default_boolean=true' \
  --belongs-to 'Team:teams'
kranbelk migrate --precompiled
```

SQLite generation currently supports SQL pairs for new tables, including
`make model --orm gorm --migration --backend sqlite`. SQLite `--blueprint`,
`migrate:compile --backend sqlite`, and alter generation are not supported.
Existing SQL pairs work with ordinary `migrate` and `migrate:rollback` when
the migration directory contains no blueprints; `--precompiled` always runs
only SQL. Enable foreign-key enforcement on every application connection as
well as on the migration connection. Use the `sqlite` driver tag and URL above
for the Pure Go migration driver; `sqlite3` is a separate upstream driver.

SQLite IDs use `INTEGER PRIMARY KEY AUTOINCREMENT`, with foreign-key IDs stored
as `INTEGER`. Strings use `TEXT`, bytes use `BLOB`, floats use `REAL`, and
timestamps use `DATETIME`. Integer storage is signed 64-bit, including fields
declared as `uint64` in a model; keep values within that range. SQLite type
affinity does not enforce Go field types or a string length limit. Generated
timestamps are required and must be supplied by the caller or GORM. The
upstream SQLite migration driver wraps each migration in a transaction by
default, so generated SQL contains no explicit transaction statements.

| Kranbelk command | Effect |
| --- | --- |
| `kranbelk make migration create_users` | Create the next numbered `database/migrations/*.up.sql` and `*.down.sql` pair |
| `kranbelk make migration create_users --backend postgres --table users --blueprint` | Create an editable `*.km` blueprint and its numbered SQL pair |
| `kranbelk make migration add_status --backend postgres --table users --blueprint --alter` | Create an editable blueprint for an existing table |
| `kranbelk migrate:compile --backend postgres` | Compile all `database/migrations/*.km` blueprints into their SQL pairs without connecting to a database |
| `kranbelk migrate:compile --backend postgres --verify` | Check that SQL pairs are complete, nonempty, and match their blueprints without changing the SQL files |
| `kranbelk migrate` | Apply all pending `up.sql` files |
| `kranbelk migrate --precompiled` | Apply the existing SQL files without running blueprints or changing migration files |
| `kranbelk migrate:rollback` | Apply exactly one `down.sql` file |
| `kranbelk migrate:rollback --precompiled` | Roll back one version using the existing SQL files without running blueprints |
| `kranbelk migrate:status` | Print the current migration version |

For a new table, `--blueprint` creates a Kinmokusei migration file. Edit its
`up` and `down` functions using methods rather than CLI field options:

```sh
kranbelk make migration create_users --backend postgres --table users --blueprint
```

```kinmokusei
function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.createTable("users")?;
  table.id();
  table.string("name").required();
  table.string("email").unique();
  table.boolean("active").defaultBoolean(true);
  table.belongsTo("Team", "teams");
  table.indexColumns("ix_users_team_active", ["team_id", "active"]);
  table.timestamps();
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  schema.dropTable("users")?;
  return ok();
}
```

`writeMigrationBlueprint(path, up, down)` accepts
`MigrationBlueprintCallback | null` for both callbacks. A missing callback or
empty destination returns a Result error before either callback runs or output
is written. Rejected configuration leaves an existing specification file
unchanged and creates no new file. Invoked callbacks receive a required
`MigrationBlueprint`; callback/specification failures keep the existing behavior.

The generated file also contains the imports and `main` function required to
compile this example. The template calls `id()` and `timestamps()` for an ordinary
model table; either can be omitted in an edited blueprint. Without `id()`, use
`compositePrimaryKey([column1, column2, ...])` with at least two distinct
declared columns or `belongsTo` foreign keys. For example, a join table can
declare two `belongsTo` columns as its primary key without an `id` or timestamp
columns:

```kinmokusei
const table = schema.createTable("memberships")?;
table.belongsTo("Team", "teams");
table.belongsTo("User", "users");
table.compositePrimaryKey(["team_id", "user_id"]);
```

Column methods are `string`, `boolean`, `integer`, `bigInteger`,
`unsignedBigInteger`, `float`, `dateTime`, and `binary`; chain `required`,
`unique`, or `index` where supported. New columns can also use
`defaultString(value)`, `defaultInteger(value)`, `defaultBoolean(value)`, or
`defaultCurrentTimestamp()` for a `dateTime` column. `defaultString` uses a
portable `VARCHAR(191)` column; its value is limited to 191 bytes and cannot
contain a backslash or control character. The generator validates that each
default matches its column type. `belongsTo("Team", "teams")` creates
`team_id` with an index and foreign key to `teams.id`; create the parent table
in an earlier migration. A `hasMany` relationship belongs in the ORM model:
it does not create an additional column in the migration.
New tables also support `indexColumns(name, [column1, column2, ...])` and
`uniqueColumns(name, [column1, column2, ...])`. These append named composite
indexes after `CREATE TABLE`; the matching rollback drops the table. Their
column names must refer to `id`, timestamp columns, declared fields, or
`belongsTo` foreign keys. On MySQL and MariaDB, a string field used in a
composite index must have `.index()`, `.unique()`, or `.defaultString(...)` so
the column uses `VARCHAR(191)` rather than `TEXT`.

For an existing table, start with `--alter`, then replace the generated
`new_column` example with the intended operations. Both directions use the
same method API:

```kinmokusei
function up(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("users")?;
  table.string("nickname").required().defaultString("guest").index();
  table.renameColumn("name", "display_name");
  table.defaultString("display_name", "anonymous");
  table.belongsTo("Team", "teams");
  table.indexColumns("ix_users_team_created", ["team_id", "created_at"]);
  return ok();
}

function down(schema: MigrationBlueprint): Result<void> {
  const table = schema.alterTable("users")?;
  table.dropNamedIndex("ix_users_team_created");
  table.dropBelongsTo("Team");
  table.dropDefault("display_name");
  table.renameColumn("display_name", "name");
  table.dropIndex("nickname").dropColumn("nickname");
  return ok();
}
```

`alterTable` accepts the same column type methods as `createTable`. It also
provides `dropColumn`, `renameColumn`, `index`, `unique`, `dropIndex`,
`dropUnique`, `belongsTo`, `dropBelongsTo`, and `renameTo` for a table rename.
Use `indexColumns(name, [column1, column2, ...])` or
`uniqueColumns(name, [column1, column2, ...])` for a composite index on an
existing table, and `dropNamedIndex(name)` in the inverse migration. Names must be valid SQL
identifiers of at most 63 bytes, and at least two distinct columns are
required. On MySQL and MariaDB, string columns must have an indexable type
(for example, an indexed `VARCHAR(191)` column); a plain `TEXT` column cannot
be indexed by these methods without a prefix length.
Existing columns can use `defaultString(column, value)`,
`defaultInteger(column, value)`, `defaultBoolean(column, value)`,
`defaultCurrentTimestamp(column)`, and `dropDefault(column)`. These change
defaults for future writes; they do not rewrite existing values. String
defaults use the same validation as new columns. The generated `ALTER COLUMN`
forms follow the [PostgreSQL](https://www.postgresql.org/docs/current/sql-altertable.html),
[MySQL 8.4](https://dev.mysql.com/doc/refman/8.4/en/alter-table.html), and
[MariaDB](https://mariadb.com/docs/server/reference/sql-statements/data-definition/alter/alter-table)
syntax.
For MySQL 8.4, `dateTime` maps to `DATETIME(6)`, so a current-timestamp
default is emitted with matching `(6)` precision; changing an existing default
uses the parenthesized expression form.
An alter migration can touch multiple tables by calling `alterTable` more than
once; operations run in the order written. Write the inverse operations in
`down` in the needed order. For example, drop a foreign key or index before
dropping its column. `belongsTo` adds a non-null foreign key, so adding it to a
table with existing rows requires a separate data backfill strategy.

Run `migrate:compile --backend postgres` after editing to review the generated
SQL. By default, `migrate` and `migrate:rollback` compile blueprints before invoking
golang-migrate, inferring PostgreSQL or MySQL from the migration URL. MariaDB
uses the MySQL driver and currently emits the same SQL as MySQL; the explicit
compile command also accepts `--backend mariadb`. Commit the `.km` source and
generated SQL pair together. Do not change a migration version after applying
it to a database; create a new version for subsequent schema changes. A create
blueprint currently supports one new table and a matching `dropTable` per
version, while alter blueprints support the methods listed above. Data changes,
changing existing column types, and advanced constraints still need ordinary SQL
`up.sql` / `down.sql` files. Rollback cannot restore data removed by
`dropColumn` or `dropTable`.

For a new table, the generator can fill that pair from the same field syntax as
`make model --orm gorm`:

```sh
kranbelk make migration create_teams --backend postgres --table teams --fields 'name:string:required'
kranbelk make migration create_users --backend postgres --table users \
  --fields 'name:string:required,email:string:unique,active:bool' \
  --belongs-to 'Team:teams'
```

To create the GORM model, repository, and SQL migration from one field list,
use `make model --migration`:

```sh
kranbelk make model Team --orm gorm --table teams --migration --backend postgres \
  --fields 'name:string:required' --has-many 'Users:User:TeamID'
kranbelk make model User --orm gorm --table users --migration --backend postgres \
  --fields 'name:string:required,email:string:unique,active:bool' \
  --belongs-to Team --references 'Team:teams'
```

`--table` also generates the model's explicit `TableName()` so the model and
SQL use the same table. Every `--belongs-to` parent needs one `--references`
mapping when `--migration` is used. The command validates the SQL specification
and migration executable before writing model files. Use this workflow for a
new model; changing an existing table still requires a separate migration.

`--belongs-to Team:teams` creates a non-null `team_id`, an index, and a foreign
key to `teams.id`. The parent table migration must run first. `hasMany` is the
inverse model relationship and adds no separate column or constraint. The
SQL-pair generator supports PostgreSQL, MariaDB, MySQL, and SQLite; choose the target backend
explicitly because identity columns, types, and quoting differ. MySQL and
MariaDB use the `mysql` migration driver, with `multiStatements=true` in the
database URL for generated migrations containing indexes. The `--fields`
generator only scaffolds a **new table**; it does not diff a live database or
alter an existing table. Review the generated SQL and match names/types to the GORM model before
applying it. Existing blank `make migration` remains available for schema
changes that need hand-written SQL.

Write the forward SQL in `up.sql` and its inverse in `down.sql`. For example,
`CREATE TABLE users (...)` pairs with a deliberate `DROP TABLE users` only when
discarding that table's data is acceptable. Review destructive down scripts
before running rollback. The CLI does not auto-run migrations during server
startup; apply them as a deployment step. It does not expose golang-migrate's
`drop` or `force` commands because those operations need direct operator review.

This uses the upstream tool for version tracking and database locking. Do not
mix its `schema_migrations` table with the SQLite notes example's separate
migration history. If a migration fails and golang-migrate marks the database
dirty, inspect its actual schema before using the upstream `force` command.
MySQL and MariaDB DDL can commit implicitly, so a failed `up.sql` cannot be
assumed to roll back as one database transaction; the explicit down file and
recovery plan matter. [CLI reference](https://github.com/golang-migrate/migrate/blob/master/cmd/migrate/README.md),
[migration file format](https://github.com/golang-migrate/migrate/blob/master/MIGRATIONS.md).

## Deployment and recovery

Compile blueprints for the target dialect during the build, review both SQL
directions, and check the release artifact before deployment:

```sh
kranbelk migrate:compile --backend postgres
kranbelk migrate:compile --backend postgres --verify
```

Use `mysql` for MySQL or `mariadb` for MariaDB. Verification checks that every
`*.up.sql` has a nonempty `*.down.sql` and vice versa; for each `.km` blueprint,
it also compares both SQL files byte-for-byte with the generated output. It
does not connect to a database or prove the SQL is safe for existing data.
Keep the reviewed `.km` and SQL pair in the same immutable release artifact.

Before applying it to production, take a restorable database backup and verify
the deployment is using the intended database URL. Run migrations from one
deployment job, before starting application instances that need the new schema:

```sh
kranbelk migrate:status
kranbelk migrate --precompiled
kranbelk migrate:status
```

`--precompiled` checks for complete, nonempty SQL pairs and calls the migration
binary directly. It never evaluates `.km` files or writes migration files, so
the migration directory can be read-only in the deployed artifact. It trusts
that the artifact passed `migrate:compile --verify` during the build; it cannot
establish blueprint equivalence by itself. Ordinary `migrate` retains automatic
compilation for local development.

If deployment fails, stop the rollout and inspect the migration error, current
version, and actual schema before deciding whether to restore the backup, apply
a corrective migration, or roll back one reviewed version with
`migrate:rollback --precompiled`. A down file may discard data and is not a
backup. MySQL and MariaDB [DDL may commit implicitly](https://dev.mysql.com/doc/refman/8.4/en/implicit-commit.html),
so a failed migration can leave some schema changes applied; [MariaDB documents
the same behavior](https://mariadb.com/docs/server/reference/sql-statements/transactions/sql-statements-that-cause-an-implicit-commit).
If the database is marked dirty, repair or restore its schema first. The
upstream [`force` command](https://github.com/golang-migrate/migrate/blob/master/cmd/migrate/README.md)
only sets the recorded version and clears the dirty state; it runs no migration
SQL. Use it directly only after determining which version matches the repaired
schema, then recheck status before resuming. Kranbelk intentionally does not
expose `force` or `drop` as application commands.

## Independent CLI validation

With Kinmokusei and a SQLite-enabled `migrate` binary installed, run:

```sh
sh scripts/test_cli_tools.sh
```

This type-checks/builds the CLI and generator without importing the framework,
then runs the generator suite and disposable SQLite migration tests with race
detection. The tests execute generated SQL through the real migration tool,
check field/default round trips and constraints, roll back and reapply SQL
pairs without a compiler, and verify transactional DDL rollback and the
upstream dirty-state marker after a failed migration. A separate CI job runs
these checks even when the full framework build is blocked.
