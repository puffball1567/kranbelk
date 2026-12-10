# SQL connection and transaction boundary

M5 begins with an optional `database/sql` adapter. It connects a driver selected
by the application to Kranbelk's DI and provider lifecycle. There is no default
SQL driver. GORM is the selected default ORM, with generated SQL/GORM configuration and
class Entity repositories (see [ORM policy](ORM.md#default-orm-policy-planned)); the small CRUD statement builder and optional
[versioned SQL migration CLI](MIGRATIONS.md) are separate from the pool.
API projects without a database need no new dependency or configuration.
Application-owned seed callbacks can use [SQL seeds](SEEDING.md) on this pool.

<a id="transaction-management-policy-planned"></a>
## Transaction management for generated applications

Use [`database.runSQLBatch`](QUEUE.md#using-generated-repositories) on SQLite,
PostgreSQL, MySQL, or MariaDB to commit Repository changes with a checkpoint
and resume after interruption. Use `database.batchProgress(runKey)` from a
separate scope to [read the committed checkpoint](QUEUE.md#read-committed-batch-progress).
Use `database.batchStatuses(runKeys)` to load a selected set of checkpoints
in one query. [Batch progress API](QUEUE.md#read-committed-batch-progress)

Database-enabled presets generate `app/database_scope.km` with native
`Database` and `Transaction` classes. The configured ORM and SQL pool stay
singletons; `databaseSessionKey`, the execution state, and injected Entity
repositories use `Scope.REQUEST`. Each HTTP request owns its own scope. For a
job or other non-HTTP unit of work, create `kernel.services().scopeFor(context)`,
resolve its services, and close that resolver when the work finishes.

```kinmokusei
const services = context.services()?;
const database = services.get(databaseSessionKey)?;
const users = services.get(UserRepositoryKey)?;

database.transaction((): Result<void> => {
  const user = new User();
  user.name = "Alice";
  const created = users.save(user)?;
  database.afterCommit((): Result<void> => { return sendWelcome(created); })?;
  return ok();
})?;
```

Import `databaseSessionKey` and the native classes/helpers from
`app/database_scope.km`; import the Entity and its repository key from their
generated files. The already injected repository resolves the current
transaction and request/job context at each operation. CRUD/query calls require
no Context argument. There is no transaction argument, repository
lookup inside the callback, or explicit commit on the managed path.

Successful callback completion commits. A `Result` failure, escaping native
exception, runtime panic, or observed cancellation rolls back. The original
panic/exception propagates unchanged; ordinary failure paths preserve both the
original error and any rollback error. `database.cleanupError()` exposes a
rollback failure observed during panic cleanup. A caught domain exception may
be handled inside the callback. SQL/GORM database failures mark the transaction
rollback-only even if the callback discards the error; semantic not-found
results do not poison the transaction.

### Manual completion

```kinmokusei
database.manualTransaction((transaction: Transaction): Result<void> => {
  const created = users.save(user)?;
  if (shouldCancel) {
    transaction.rollback()?;
    return ok();
  }
  transaction.commit()?;
  return ok();
})?;
```

This explicitly begins a manually completed unit of work while retaining an
owning callback for cleanup. Commit is immediate. A successful callback that
forgets both commit and rollback rolls back and reports an unfinished error.
Ignoring a commit or rollback failure cannot turn it into success. Database
operations inside the callback after completion are rejected, as are further
completion calls on a retained `Transaction`. Once the callback returns, the
Database can perform a new unit of work. A later failure cannot undo a
successful manual commit; `databaseCommitted(error)` identifies that outcome.
A failed commit is reported as a failure and may have an uncertain database
outcome; writes are not automatically retried.

### After commit, SQL access, and scope boundaries

`database.afterCommit(callback)` stages work only inside an active transaction.
Callbacks run in registration order after actual commit success, stop at the
first failure, and are discarded on rollback. Both `databaseCommitted(error)`
and `databaseDeliveryFailed(error)` identify a delivery failure after commit.
The transaction is already complete during delivery; use external delivery
adapters or a separate scope for further database work. This is in-process
execution, not durable queue delivery. The lower-level `SQLAfterCommitEvents`
API retains its own `afterCommitDeliveryFailed` helper.

A custom SQL repository can retain `database.connection()` and use its
`ExecContext`, `QueryContext`, or `QueryRowContext` methods with bound parameters.
This executor selects the same active SQL transaction as GORM on every call.
It exposes no commit/rollback methods. Consume/close result rows before leaving
the callback. Native `SQLDatabase.native()`, an arbitrary `*gorm.DB`, and the
older `SQLDatabase.withTransaction` API are explicit interoperability APIs;
they do not implicitly participate in this execution scope.

The contracts for concurrency and lifetime are:

- Independent request/job scopes have separate transaction state. A repository
  cannot bind to a Database using a different SQL pool.
- Nested and overlapping transaction starts in one scope fail; this version
  has no nested savepoints. Queries in an active scope share its transaction.
  Await all child work before returning from the owning callback. Work started
  after it returns belongs to the next unit of work; there is no implicit join
  of fire-and-forget work.
- Scoped services must not be captured by singleton services. Resolve an Entity
  repository through a request/job resolver; root resolution is rejected.
- Closing a service scope cancels its `lifetimeContext()` and prevents retained
  repositories from escaping to the pool. The original `context()` identity is
  preserved. Active SQL transactions and ongoing ORM/SQL operations observe
  scope cancellation, including when given a background query context.
- Retained transaction-bound ORM sessions reject queries after completion;
  rollback does not revert values already assigned to an in-memory Entity.

Existing generated applications need the updated `app/database_scope.km` and
the scoped Execution/Database registrations shown by a current `new --database`
preset. Regenerate repositories after preserving custom edits, or add their
`useDatabase` binding in a request-scoped factory. Direct construction with
`new UserRepository(orm)` retains explicit ORM ownership; it does not opt into
an execution scope automatically. The lower-level Go-model generator retains
its original explicit transaction behavior.

## Provider and ownership

```kinmokusei
const databaseKey = ServiceKey<SQLDatabase> { name: "database" };
let poolOptions = defaultSQLPoolOptions();
poolOptions.maxOpenConns = 20;
poolOptions.maxIdleConns = 10;
installSQLDatabaseWithOptions(kernel, "database", databaseKey, driverName, dataSource, poolOptions)?;
```

The application must register/import a compatible Go `database/sql` driver.
`driverName` is that driver's registered name; `dataSource` is passed through
without inspection or logging. The provider registers a singleton, opens and
`PingContext`s the pool during its `prepare(startupContext)` phase, and closes
it in `shutdown`. Failed ping closes the partially opened pool. A failed startup
after preparation runs provider cleanup. `Kernel` drains active HTTP requests
before shutdown hooks when serving through its managed lifecycle.

The startup sequence is now **all register → all prepare → singleton warmup →
all boot**. `Kernel.addPrepared(provider, callback)` registers an optional
preparation callback without changing the existing `ServiceProvider` shape.
It can acquire resources using the real startup context. On any
startup failure, shutdown runs in reverse order for every provider whose
registration was entered; hooks must tolerate resources that were never opened.
Singleton factories still use `context.Background()` and must not capture a
request context. See [SERVICES.md](SERVICES.md).

For manual ownership, `openSQLDatabaseWithOptions(startupContext, driverName,
dataSource, poolOptions)` opens and pings a configured pool. The options set
maximum open and idle connections, maximum connection lifetime, and maximum
idle time before startup ping. Invalid limits fail before opening a connection;
zero lifetime or idle time means no age limit. `defaultSQLPoolOptions()` supplies
a bounded starting point of 10 open, 5 idle, 30-minute lifetime, and 5-minute
idle time. Size these for the database's own connection budget and the number of
application instances. Its caller must call `close()` when the pool's users have
finished. The original `openSQLDatabase` and `installSQLDatabase` remain
available with Go's `database/sql` defaults. `SQLDatabase.native()` returns the
underlying `*sql.DB` for advanced driver configuration and context-aware queries;
both `native()` and `withTransaction()` fail after wrapper closure. Do not close
the native pointer separately when the wrapper/provider owns it.

## Requests, repositories, and transactions

Database-enabled applications can use the scoped [table-query API](ORM.md#table-joins)
for INNER and LEFT JOINs with typed result rows. These queries use the same
request/job transaction as the generated Entity repositories.

Use `Context.requestContext()` for every database operation. For example:

```kinmokusei
const services = context.services()?;
const database = services.get(databaseKey)?;
const pool = database.native()?;
const row = pool.QueryRowContext(context.requestContext(),
  "SELECT title FROM notes WHERE id = ?", id);
let title = "";
const scanError = row.Scan(&title);
if (scanError != nil) { return fail(scanError); }
```

An application-owned repository should keep SQL, row scanning, and mapping of
driver-specific failures outside controllers. Use `sql.ErrNoRows` for a missing
record, a checked update count/version for a conflict, and an operational error
for an outage. HTTP handlers can then map these outcomes to 404, 409, and 5xx
without disclosing database details. There is no implicit ambient transaction;
pass the native `*sql.Tx` explicitly to repository methods that participate in
one transaction. Outside a transaction use the shared pool. Close `*sql.Rows`
and check `Rows.Err()` for streaming queries.

```kinmokusei
import go sql from "database/sql";

database.withTransaction(context.requestContext(), nil,
  (transaction: *sql.Tx): Result<void> => {
    const [_, insertError] = transaction.ExecContext(context.requestContext(),
      "INSERT INTO notes (id, title) VALUES (?, ?)", id, title);
    if (insertError != nil) { return fail(insertError); }
    return ok();
  })?;
context.status(201);
```

`withTransaction` uses `BeginTx` with the supplied context and optional native
`*sql.TxOptions`. A successful callback commits. A failed callback or observed
cancellation rolls back, and a panic also triggers deferred rollback before
propagating. If rollback fails while handling a callback error, the result
retains both failures. A commit failure is returned unchanged: the commit
outcome can be uncertain, so callers should not blindly retry a write. The
callback must not call `Commit` or `Rollback` itself. Write the HTTP success
response **after** `withTransaction` returns successfully. These semantics
follow Go's [database/sql transaction API](https://pkg.go.dev/database/sql#DB.BeginTx).

The direct work APIs accept `SQLTransactionCallback | null`, and the event
variant accepts `SQLTransactionEventsCallback | null`. Missing callbacks return
Result errors before accessing the pool or beginning a transaction. On
`withTransaction` and `withRollbackTransaction`, a missing context is checked
before the callback; `withTransactionEvents` retains callback-first validation.
An invoked callback still receives a required transaction and, for the event
variant, a required scope. Passing `null` does not disable transaction management.
The SQL installation helpers likewise reject a missing Kernel before registering
services or opening a connection; invalid pool options retain validation priority.

To deliver typed events after the commit, use
`withTransactionEvents(context, options, callback)` and queue them through the
callback's `SQLAfterCommitEvents` argument. The underlying transaction has the
same rollback and commit behavior as `withTransaction`; queued events are
discarded unless commit succeeds. See [Events](EVENTS.md) for delivery failures
and durability limits.

The context is cooperative: query/driver implementations must honor it.
`database/sql` also rolls back a transaction if its BeginTx context is canceled,
and the wrapper checks cancellation before beginning, immediately after begin,
and before commit. A request handler must still return its Result error and
avoid writing a response before database work succeeds.

## Rollback-only work for tests

`SQLDatabase.withRollbackTransaction(context, options, callback)` runs work in
a native `*sql.Tx` and rolls it back even when the callback succeeds. It is
useful for test fixtures or a dry run when the caller wants to inspect a result
without committing database changes:

```kinmokusei
database.withRollbackTransaction(testContext, nil,
  (transaction: *sql.Tx): Result<void> => {
    const [_, insertError] = transaction.ExecContext(testContext,
      "INSERT INTO notes (title) VALUES (?)", "temporary");
    if (insertError != nil) { return fail(insertError); }
    return ok();
  })?;
```

As with `withTransaction`, pass the supplied transaction to every operation
that must be isolated; queries through `native()` use the pool separately. A
failed callback, canceled context, or failed rollback returns an error; when
both the callback and rollback fail, both errors remain available. A callback
panic triggers rollback and is rethrown. The callback must not commit or roll
back the transaction itself. A completed transaction is reported as an error
when no cancellation explains it. This helper does not create a database,
generate fixtures, or reset data written outside its transaction.

## Typed test fixtures

`SQLFactory<T>` holds a deterministic `make(index)` callback and an
application-owned `persist(context, transaction, value)` callback.
`insertSQLFactory` creates 0–10000 typed rows inside a transaction supplied by
the caller and returns the generated values. It never commits or rolls back
that transaction. `withSQLTestFactory` wraps the same generation and an
inspection callback in `withRollbackTransaction`, so successful tests leave no
fixture rows behind:

```kinmokusei
const notes = SQLFactory<Note> {
  make: (index: int): Result<Note> => {
    return ok(Note { id: index + 1, title: "test note" });
  },
  persist: (request: contextpkg.Context, tx: *sql.Tx, note: Note): Result<void> => {
    const [_, err] = tx.ExecContext(request,
      "INSERT INTO notes (id, title) VALUES (?, ?)", note.id, note.title);
    if (err != nil) { return fail(err); }
    return ok();
  },
};
withSQLTestFactory<Note>(database, testContext, nil, 2, notes,
  (request: contextpkg.Context, tx: *sql.Tx, created: Note[]): Result<void> => {
    // Query through tx and assert against created while the rows are visible.
    return ok();
  })?;
```

Factory configuration uses `SQLFactoryMake<T> | null` and
`SQLFactoryPersist<T> | null`; `withSQLTestFactory` accepts
`SQLDatabase | null` and `SQLFactoryInspect<T> | null`. Missing values return
Result errors before generating rows, accessing the pool or beginning a test
transaction. Both make/persist callbacks are required even for zero rows.
When invoking a callback directly, check its nullable field first. The helper
validates callback values into an internal typed configuration and invokes them
with required transaction/value arguments, retaining the native contract of T.
The inspection callback receives the same typed values and transaction; its
absence never turns the test helper into committing work.

The factory index starts at zero. Invalid configuration, nil generated values,
and canceled contexts fail; a make, persist, or inspection error rolls back the
whole test transaction. Use the supplied `*sql.Tx` for every fixture write and
assertion. Pass a dialect-appropriate SQL statement in `persist` (the example
uses `?` placeholders); a query through the pool is outside the transaction.
For SQLite tests, `createSQLiteTestDatabase(context, registeredDriverName,
migrations)` creates a private temporary `test.db`, opens and pings it, and
applies ordered `SQLTestMigration` callbacks in one transaction before returning
an `SQLTestDatabase`. A callback receives the same context and a `*sql.Tx`, so
it can execute the schema SQL used by the application. Migration names must be
unique and use letters, digits, `_`, or `-`. Setup errors and migration callback
panics close the pool and remove the temporary directory. Call `close()` after
the test to close the pool and remove its database file; repeated closes are
harmless. `database()` fails
after closure. The application must register a SQLite `database/sql` driver:

```kinmokusei
const fixture = createSQLiteTestDatabase(testContext, "sqlite", [
  SQLTestMigration {
    name: "create_notes",
    up: (request: contextpkg.Context, tx: *sql.Tx): Result<void> => {
      const [_, err] = tx.ExecContext(request,
        "CREATE TABLE notes (id INTEGER PRIMARY KEY, title TEXT NOT NULL)");
      if (err != nil) { return fail(err); }
      return ok();
    },
  },
])?;
const database = fixture.database()?;
// Run assertions or withSQLTestFactory(database, ...) here.
fixture.close()?;
```

The complete migration list is validated before creating the temporary
directory or opening a connection. A missing callback in any entry, including a
later entry after valid migrations, rejects the whole setup without running any
migration. Name, callback and duplicate checks retain their existing order.

The SQLite helper is deliberately file-backed and accepts only an application-selected
driver and schema callbacks. It does not read golang-migrate files or create
server databases. A
rollback-only factory does not reset rows written outside its transaction, and
MySQL/MariaDB DDL can commit implicitly.

For PostgreSQL, MariaDB, and MySQL, `createSQLServerTestDatabase(context,
SQLServerTestOptions)` creates a new database named `kranbelk_test_<random>`
through a borrowed administrator pool. The application provides its normal SQL
driver, a DSN builder and a migration URL builder for that generated name, the
project directory, and the Kranbelk CLI binary. The helper checks that the
opened SQL connection selected the generated database, then runs the existing
`kranbelk migrate` command in the project directory. This compiles `.km`
blueprints and applies the project's numbered SQL migration files. It exposes
the migrated `SQLDatabase` through `database()` for fixtures and assertions.

`SQLServerTestOptions.administrator` has type `SQLDatabase | null` so a missing
administrator can return a configuration Result error. Missing administrator or
DSN/migration-URL callbacks are rejected before reading project paths, invoking
either builder, opening a target pool or issuing CREATE/DROP statements. Context/
cancellation and backend checks retain their earlier validation priority. The
borrowed administrator is neither mutated nor closed on configuration rejection;
valid construction and cleanup use the checked administrator reference.

Call `close()` while the administrator pool is still open. It closes the target
pool and drops only the generated database. A failed drop is returned and a
later `close()` retries it. Failed connection setup or migration execution also
attempts to drop the generated database. The administrator must have
`CREATE DATABASE` and `DROP DATABASE` privileges; use a dedicated test server
and do not pass a production administrator connection. The ordinary SQL driver
and golang-migrate binary remain optional dependencies, not core requirements.
See [the server integration example](examples/sql-backends/README.md) for all
three backends.

## Current verification and next work

The default suite uses a registered in-process `database/sql/driver` probe, with
no external database dependency. It checks startup ping/cleanup, provider phase
ordering and failure cleanup, typed DI and HTTP context propagation, commit,
rollback, cancellation at several boundaries, callback panic, driver/commit
failures, rollback-only work, and non-success HTTP responses after failures.

The optional [SQLite notes example](examples/notes/README.md) exercises the
same boundary with an actual file-backed database. It includes a scoped
repository, strict JSON input, title validation, CRUD routes, version conflict
responses, rollback-only isolation, failed-work rollback, cancellation, restart
persistence, and a generic HTTP error on database failure. Its example-local
versioned SQL migrations apply atomically and reject changed history; tests also
cover repeat startup, earlier unversioned notes files, and failed DDL. Run it
with `sh scripts/test_notes.sh`, or set `KRANBELK_SQLITE=1` when running
`scripts/test.sh`. Its SQLite dependency and migration format are local to the
example; the optional [SQL migration CLI](MIGRATIONS.md) has its own history
and does not reuse this example's schema format.

## PostgreSQL, MariaDB, and MySQL

The optional [SQL backends example](examples/sql-backends/README.md) registers
drivers and exercises the same `SQLDatabase` API against each server. For
PostgreSQL it uses [`pgx/v5/stdlib`](https://pkg.go.dev/github.com/jackc/pgx/v5/stdlib)
with `$1`, `$2`, ... parameters; for MariaDB and MySQL it uses
[`go-sql-driver/mysql`](https://github.com/go-sql-driver/mysql) with `?`
parameters. The driver is registered before `openSQLDatabase` or
`installSQLDatabase` is used. Connection strings remain application settings;
the framework passes them directly to `database/sql` and does not log them.

The example configures a bounded pool with `SQLPoolOptions`, creates a
unique table in a disposable database, checks Unicode CRUD, optimistic version
updates, normal and rollback-only transactions, callback-error rollback, and
cancellation. It keeps DDL outside the transaction helpers: ordinary
`CREATE TABLE` and `DROP TABLE` cause implicit commits in
[MariaDB](https://mariadb.com/docs/server/reference/sql-statements/transactions/sql-statements-that-cause-an-implicit-commit)
and [MySQL](https://dev.mysql.com/doc/refman/8.4/en/implicit-commit.html).
PostgreSQL's `$n` and MariaDB/MySQL's `?` parameters also mean an application's
repository must select SQL for its chosen backend. The core's small statement
builder handles simple equality CRUD, but does not rewrite arbitrary SQL,
map vendor errors, or claim that the SQLite
migrations run unchanged on these servers.
The example's plain local connection strings and fixed credentials belong only
to the disposable Compose services. For a deployed database, set the driver
connection string through your environment/configuration provider, enable the
server's TLS mode, and size connection/open-idle limits and lifetime for that
deployment with `SQLPoolOptions`. Do not send a DSN to an
access logger or an HTTP error response.

`sqlDialect("postgres")` (or `"mariadb"`, `"mysql"`, `"sqlite"`) provides a small
backend-specific SQL syntax helper. `placeholder(position)` yields PostgreSQL
`$n` or the other drivers' `?`, and `quoteIdentifier(name)` quotes one simple
ASCII identifier segment with the backend's delimiter. It rejects empty,
qualified, or punctuation-containing names and positions below one. Build a
qualified name by quoting each segment separately; pass all data values as
driver parameters, never through `quoteIdentifier`.

The same dialect exposes `insertStatement`, `selectStatement`,
`updateStatement`, and `deleteStatement` for one table, explicit columns, and
`AND`-combined equality conditions. They return SQL text, not bound values:
pass values to `ExecContext` / `QueryContext` in column order, with UPDATE's
new values before its condition values. SELECT may omit conditions; UPDATE and
DELETE require at least one condition to avoid an accidental whole-table write.
Empty or duplicate columns and unsafe identifiers fail before execution.
`countStatement` uses the same equality conditions. `selectPageStatement` takes
explicit `SQLOrder` entries and an `SQLPage` limit/offset; it rejects missing
order, duplicate or unsafe order columns, a nonpositive limit, and a negative
offset. Include a unique tie-breaker in the order for stable pages. It emits
`LIMIT` and `OFFSET` as checked integer literals, while equality values remain
driver parameters. For joins, expressions, cursor pagination, vendor-specific
operations, and complex predicates, write explicit SQL in an application repository or use a
separately selected query builder/ORM.

`sh scripts/test_sql_backends.sh postgres|mariadb|mysql` runs one integration
check against the disposable database named by `KRANBELK_SQL_DSN`. The
[SQL backends workflow](.github/workflows/sql-backends.yml) configures all three
service containers. The default suite remains database-free; this optional
check adds driver dependencies only to its own module.
Local integration checks succeeded with PostgreSQL 14, MariaDB 10.6 and 11.4, and
MySQL Community 8.4; this is not a claim about every version or deployment
configuration of those servers.

An optional [GORM adapter](ORM.md) now attaches to this same pool and provides
model mapping, relations, and pagination through GORM. It does not change the
core's SQL API. GORM is the selected default for the planned high-level API;
generated wiring, class Entity mapping, and scoped SQL/GORM transactions are
implemented for database-enabled applications. The optional [versioned SQL
migration CLI](MIGRATIONS.md) delegates to golang-migrate. See
[ROADMAP.md](ROADMAP.md).
