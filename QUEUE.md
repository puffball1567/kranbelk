# Jobs and queues

For durable staging and crash recovery, [SQLiteJobOutbox](OUTBOX.md) stores jobs
with the business write and supplies leased `deliverOne` processing. It persists
attempt counts, retries and failed rows, fences stale acknowledgments, and passes
a stable destination idempotency ID. The regular in-process `JobQueue`/`JobWorker`
API below continues to serve its existing queue contract.

`JobQueue` is the adapter boundary for application jobs. A job has a validated
name and an application-owned string payload; encode structured payloads as JSON
before enqueueing. `enqueueJob` checks the adapter callback, job, and context.
Register handlers on a `JobWorker`, then call `runOne` for one job or `run` for a
continuous worker. Pass a worker-owned context to execution; do not reuse an HTTP
request context after the response.

`JobQueue.take` returns `Result<Job | null>`. Custom source adapters must declare
that result; `ok(null)` (Go `nil, nil`) is an invalid queue record, distinct from
waiting for work. The worker returns `job must not be nil` before handler lookup,
retry or failure recording. Concrete memory/fake queue `take` methods still
return a required Job. Queue factories and helpers reject missing required
callbacks with their existing Result errors before invoking them.

The memory/fake `enqueue` methods, `enqueueJob` and after-commit staging accept
`Job | null` for validation and reject missing jobs before insertion or capture.
The raw `JobQueue.enqueue` callback still receives a required, validated Job.
Invalid names and oversized payloads keep their existing validation errors.

```km
const queue = createMemoryJobQueue(128)?;
defer queue.close();
const worker = createJobWorker(queue.adapter())?;
worker.handle("notes.created", (context: contextpkg.Context, payload: bstring): Result<void> => {
  return processNote(context, payload);
})?;
enqueueJob(queue.adapter(), contextpkg.Background(), new Job("notes.created", "42"))?;
worker.runOne(contextpkg.Background())?;
```

`MemoryJobQueue` has a fixed pending capacity and FIFO delivery. Enqueueing a
full queue fails immediately. The queue snapshots the job's name and payload
when it is enqueued. `take` blocks until a job arrives, its context is
canceled, or the queue closes. Closing discards pending jobs, releases waiting
workers, and rejects further calls. A handler error stops `run` and propagates
to its caller. Registration is safe before workers start; duplicate names are
rejected. Names follow the named-route format and payloads are limited to
64 KiB. Run `keika run examples/queue/main.km` for an executable example.

For transient handler errors, create a worker with a `JobRetryOptions` policy
and an optional `FailedJobSink`. `maxAttempts` includes the first execution and
must be 1–10. With more than one attempt, `initialDelay` must be positive,
`maxDelay` must be at least that delay and at most one hour. The delay doubles
after each retry up to `maxDelay`. `MemoryFailedJobStore` supplies a bounded
sink and an `all()` snapshot for local inspection and tests:

```km
const failed = createMemoryFailedJobStore(100)?;
defer failed.close();
const worker = createJobWorkerWithRetry(queue.adapter(), JobRetryOptions {
  maxAttempts: 3, initialDelay: time.Second, maxDelay: 4 * time.Second,
}, failed.sink())?;
```

The worker retries the same job before taking another. A successful retry
returns normally. After the final handler failure, it records the job if a
sink is configured, then returns the original handler error. A sink failure is
joined with that error. Missing handlers and invalid jobs are returned without
retry or failure recording. Worker-context cancellation and handler-returned
`context.Canceled` / `context.DeadlineExceeded` stop retry immediately without
recording; backoff waiting is cancellation-aware. The in-memory failed store
does not survive restart, rejects records when full, and returns independent
snapshots. Register handlers and set the retry policy during startup; a
configuration change affects the next job, not a job already running.

`worker.runJobs(context, maxJobs)` returns after `maxJobs` successful jobs.
The limit must be between 1 and 1,000,000. Retries of one job count as one job;
a terminal handler or queue failure stops the run with the existing error and failed-job behavior. Invalid
limits are rejected before taking a job. An empty queue waits for work and honors
cancellation. The method checks
cancellation after the final successful handler too. It does not close the queue
or take the next job, so another call can continue with the remaining FIFO items.

`JobWorker.handle` requires a `JobHandlerCallback`; passing `null` (Go `nil`)
returns the existing configuration error without reserving the name. Retry
configuration does not dequeue work. `MemoryFailedJobStore.record` rejects a
missing failure record before recording it, preserving context-check precedence.

`FakeJobQueue` supplies an isolated queue for tests. `enqueued()` returns a
snapshot of accepted jobs, including jobs already taken by a worker.
`failNext(error)` makes the next valid `enqueue` or `take` fail once. Invalid
input does not consume that failure; a full queue does not add to the recorded
history. The fake owns its backend and `close()` releases waiting workers.

Matchers use `JobMatcher`. Passing `null` (Go `nil`) or a negative expected count
returns the existing assertion error before reading history or invoking a matcher.

`assertEnqueued(matcher, expected)` checks an exact matching count in that
accepted history; `assertNothingEnqueued()` checks that it is empty. Both return
`Result<void>` and do not execute/dequeue jobs or consume an injected failure.
See [feature testing](TESTING.md) for snapshot, concurrency, and cleanup rules
and an HTTP-to-worker example.

To queue a notification only after saving a note, use the existing SQL
transaction scope:

```km
database.withTransactionEvents(requestContext, nil,
  (transaction: *sql.Tx, afterCommit: SQLAfterCommitEvents): Result<void> => {
    const [_, insertError] = transaction.ExecContext(requestContext,
      "INSERT INTO notes (id, title) VALUES (?, ?)", noteID, title);
    if (insertError != nil) { return fail(insertError); }
    afterCommit.enqueueJob(queue, new Job("notes.notify", strconv.Itoa(noteID)))?;
    return ok();
  })?;
```

The job is staged during the transaction, then enqueued after commit. A
callback error, rollback, canceled transaction, or failed commit discards it.
If enqueueing fails after commit, `afterCommitDeliveryFailed(error)` is true
and the queue error is preserved with `errors.Is`. The database write has
already committed; do not retry it blindly. This mechanism still has a crash
gap between commit and enqueue. Use a transactional outbox with a durable queue
when delivery must survive process failure. Tests can pass `fake.adapter()` to
the scope and inspect `fake.enqueued()` after commit and rollback.

For notifications, `notificationDeliveryJob(names, notification)` serializes a
snapshot into the reserved `kranbelk.notification.send` job. Register its
handler once during startup with `registerNotificationJobHandler(worker,
dispatcher)`. The worker selects the named channels using its own context:

```km
const worker = createJobWorker(queue.adapter())?;
registerNotificationJobHandler(worker, dispatcher)?;
const notification = template.render("alice@example.test", values)?;
const job = notificationDeliveryJob(["mail"], notification)?;
database.withTransactionEvents(requestContext, nil,
  (transaction: *sql.Tx, afterCommit: SQLAfterCommitEvents): Result<void> => {
    const [_, insertError] = transaction.ExecContext(requestContext,
      "INSERT INTO notes (id, title) VALUES (?, ?)", noteID, title);
    if (insertError != nil) { return fail(insertError); }
    return afterCommit.enqueueJob(queue.adapter(), job);
  })?;
```

The job accepts 1–16 distinct channel names and must fit the 64 KiB queue
payload limit after JSON encoding. Unsupported payload versions and malformed
jobs fail at the worker. A canceled request context after commit does not
cancel a later worker run; the worker must receive a separate context. The
SQLite example `sh scripts/test_notification_jobs.sh` verifies commit,
rollback, and delivery to HTML mail and audit fakes. Configure
[`htmlMailNotificationChannel`](NOTIFICATIONS.md#html-notification-channel) in
the worker to render `title`, `body` and `recipient`; the version-1 job payload
does not carry a template or HTML. The configured layout also applies to pending
jobs and retries. This still uses the
at-most-once in-process queue, so a crash after commit or after dequeue can
lose a notification.

This in-process adapter removes a job before invoking its handler. Delivery is
at most once: a handler failure or process exit can lose it. It is suitable for
local development and tests, but it does not share jobs across processes or
survive restart. Worker-level retry does not make delivery reliable across a
process failure. Queue-level delayed delivery, durable adapters, persistent
failed-job storage are tracked in [ROADMAP.md](ROADMAP.md). A future durable
adapter must define acknowledgement and lease behavior; simply swapping a
backend into this at-most-once contract would not provide reliable delivery.

## Parallel batches

Use `runBatch<T>` from a command or job to process a data source in chunks.
For example, a repository reader can return the next page of account IDs and
the service can process those IDs with its existing business rules.

```kinmokusei
runBatch<uint64>(context, BatchOptions { chunkSize: 100, parallelism: 8 },
  readAccountIDs, updateAccounts)?;
```

- The read callback receives the batch context and the maximum chunk size. It
  returns `Result<T[]>`. Reads are serialized, so the callback can advance one
  cursor. An empty chunk ends the input. A short nonempty chunk is processed.
  The callback transfers the slice and its mutable values to the worker and
  should allocate fresh storage for the next chunk.
- The process callback receives the batch context and one typed chunk. Set
  `chunkSize` between 1 and 10,000 and `parallelism` between 1 and 64. A worker
  pulls a new chunk only after finishing its previous work, so reads slow down
  when all workers are busy. Chunk completion order can differ from read order.
- The first error cancels the shared context and stops further admission once
  cancellation is observed. `runBatch` waits for active callbacks to return.
  Parent cancellation and Kinmokusei exceptions also follow this path. The
  callbacks must observe context cancellation. Convert Go panics to errors in
  Go adapters that recover from them.

Use `runBatchWithProgress<T>` with an additional callback when the caller
needs completion counts. The callback receives a `BatchProgress` value after
each successful chunk and runs serially in completion order. A callback error
stops the batch through the same cancellation path as a processing error.
Earlier successful chunks, including the chunk whose report failed, may already
have committed. Call `feed.publish` in the callback to show this progress in
[multiple browser sessions](README.md#sharing-batch-progress).

For generated repositories, use `scopeFor(execution)` inside each callback and
close the scope on return. Give each write chunk its own `database.transaction()`.
Each successful chunk commits independently, so a later failure can leave
earlier chunks committed. The [generated Entity integration fixture](tests/fixtures/generated_entity.km.in)
pages by ID, runs concurrent chunk callbacks, and checks a failing chunk's rollback.
The runner keeps progress in process. For work that needs durable delivery,
enqueue the individual units of work through the [SQL outbox](OUTBOX.md).

### Resumable SQLite batches

Install `sqliteBatchSchema()` through the application's migrations. Use
`runSQLiteBatch` with the SQLite `SQLDatabase` that also holds the business
tables. Choose one stable `runKey` for each logical run.

```kinmokusei
const progress = runSQLiteBatch(jobContext, database,
  SQLiteBatchOptions { runKey: "invoice-rebuild-42", chunkSize: 500, maxChunks: 100 },
  (execution: contextpkg.Context, transaction: *sql.Tx, afterID: int64, limit: int): Result<SQLiteBatchChunk> => {
    return updateInvoices(execution, transaction, afterID, limit);
  })?;
```

The processor reads rows with positive integer IDs greater than `afterID` in
ascending order and updates them through the supplied transaction. Return the
greatest processed ID and the number of rows updated. An empty read returns
`SQLiteBatchChunk { lastID: 0, processed: 0 }` and marks the run complete. Keep
the selection criteria and ID order stable when resuming a run. Capture a
fixed upper ID in the job parameters when the batch should cover a fixed set.

Each step takes SQLite's writer reservation before reading the checkpoint.
The processor's DB writes and the checkpoint update then commit together.
The runner owns commit and rollback. The callback performs all its writes
through the supplied transaction. Keep external effects in a separate delivery
step, for example by staging a job with the [SQL outbox](OUTBOX.md) in this
transaction.

The result contains `lastID`, `completedItems`, and `done`. When the invocation
reaches `maxChunks`, rerun with the same key to continue. The empty completion
check uses one step. A completed run returns its saved progress on subsequent
invocations. If the process stops during a transaction, the next invocation
reads the last committed checkpoint. A fresh run needs a fresh key. Keep each
chunk short because SQLite serializes writes to the database.

#### Using generated repositories

Call `database.runSQLBatch` on SQLite, PostgreSQL, MySQL, or MariaDB with a
repository resolved from the same request or job scope. The generated `Database`
owns each step's transaction, selects the database backend, and gives the
processor the saved ID and chunk limit.

```kinmokusei
const progress = database.runSQLBatch(
  SQLBatchOptions { runKey: "account-rebuild-42", chunkSize: 100, maxChunks: 50 },
  (afterID: int64, limit: int): Result<SQLBatchChunk> => {
    return rebuildAccounts(accounts, afterID, limit);
  })?;
```

The processor can read with `accounts.query().whereCompare("id", ">", uint64(afterID))`
and update through the same repository. Use the repository page size supported
by your generated query. The stored key and the checkpoints are shared with
the SQL API. Start the batch outside an existing transaction. If an after-commit
callback fails, `databaseCommitted(error)` identifies that the chunk and its
checkpoint have already committed. Existing applications can merge the updated
`app/database_scope.km` template to adopt the method.

### Resumable PostgreSQL batches

Apply the statements returned by `sqlBatchSchema("postgres")` as a migration.
For direct SQL, use `runSQLBatch(context, database, "postgres", options, process)`.
`SQLBatchOptions`, `SQLBatchChunk`, and `SQLBatchProgress` also work with SQLite.
The existing SQLite methods continue to use the same SQLite checkpoint table.

PostgreSQL acquires a row lock on the checkpoint with `SELECT ... FOR UPDATE`.
Each step uses Read Committed so a worker waiting for the same run key reads the
updated checkpoint after the previous worker commits. Different run keys use
different checkpoint rows. Application data can still contend if the callbacks
touch the same rows. [PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED)

### Resumable MySQL and MariaDB batches

Apply `sqlBatchSchema("mysql")` or `sqlBatchSchema("mariadb")` as a migration.
Use the same backend name when calling the direct SQL runner. The migration
creates an InnoDB table with case-sensitive run keys. Business tables written
by the batch must also use InnoDB so their writes roll back with the checkpoint.

Each step uses Read Committed. An insert or duplicate-key update reserves the
checkpoint, and a locking read retrieves the latest saved cursor. The runner
advances the checkpoint only after the callback succeeds. Distinct run keys
reserve distinct rows. [MySQL InnoDB locks](https://dev.mysql.com/doc/refman/8.4/en/innodb-locks-set.html) [MariaDB locking reads](https://mariadb.com/docs/server/reference/sql-statements/data-manipulation/selecting-data/for-update)

### Continue a batch through the SQL outbox

Use `database.runSQLBatchJobStep` from a worker to process one chunk per job.
Give the first job a stable run key and an `expectedLastID` of zero. The next
job's payload carries the same key, the returned cursor, and any selection
parameters that need to stay fixed. Resolve the database and repository from
the scope of the current delivery.

```kinmokusei
const progress = database.runSQLBatchJobStep(
  SQLBatchJobOptions { runKey: runKey, chunkSize: 100, expectedLastID: jobCursor },
  (afterID: int64, limit: int): Result<SQLBatchChunk> => {
    return rebuildAccounts(accounts, afterID, limit);
  },
  (nextID: int64): Result<Job> => { return accountRebuildJob(runKey, nextID); },
  outbox.stage)?;
```

The callback that creates the next job runs only after a nonempty chunk. The
next job, business writes, and checkpoint share one transaction. If staging
fails, the outbox can retry the same delivery from the same cursor. A delivery
whose cursor is older than the saved position returns current progress without
running callbacks or adding another job. A cursor ahead of the checkpoint
returns an error. An empty chunk marks the run complete.

Install the batch and outbox migrations in the same database. Pass the
transactional `stage` method of `SQLJobOutbox` or `SQLiteJobOutbox`. Size the
outbox to hold both a leased job and its successor until acknowledgment. Use
the raw `runSQLBatchJobStep` when performing the chunk through direct SQL.
Reserve the run key for this job chain until completion. Each queued cursor
identifies the checkpoint saved by the preceding step. [SQL outbox](OUTBOX.md) · [Transactional outbox pattern](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html)

### Read committed batch progress

Use `database.batchProgress(runKey)` from a separate request or job scope.
It returns a `SQLBatchRead` with `found` and the saved `progress`. When `found`
is true, read `progress.lastID`, `progress.completedItems`, and `progress.done`.
A missing run returns `found: false`. An empty run that has completed returns
`found: true` and `done: true` with zero processed items. Missing schema and
database failures return errors.

```kinmokusei
const status = database.batchProgress("account-rebuild-42")?;
```

The read-only transaction takes no checkpoint row lock and creates no rows.
PostgreSQL, MySQL, and MariaDB use Read Committed. SQLite uses a deferred read
and requires `read_uncommitted` to be disabled. The generated SQLite pool has
one connection by default. For an observer that reads while that connection is
busy, open a separate read-only pool on the same database file and call
`readSQLBatchProgress(context, sqlDatabase, "sqlite", runKey)`. The raw function also
accepts the other SQL backend names. [SQLite isolation](https://www.sqlite.org/isolation.html) · [MySQL consistent reads](https://dev.mysql.com/doc/refman/8.4/en/innodb-consistent-read.html)

Use `database.batchStatuses(runKeys)` to load the progress of runs selected by
the application. Supply 1–100 unique, case-sensitive run keys. The method reads
their checkpoints in one `SELECT` with the same read-only transaction settings
as `batchProgress`. It returns one `SQLBatchStatus` per key in the requested
order, including `found: false` for a run with no checkpoint. Authorize the
selected runs before using this method in an HTTP handler.

```kinmokusei
const statuses = database.batchStatuses(["account-rebuild-42", "invoice-rebuild-18"])?;
```

Existing projects can use `readSQLBatchStatuses(context, sqlDatabase, backend,
runKeys)` directly or merge the updated `app/database_scope.km` template.

Use `database.batchPage` to browse runs. Choose `all`, `unfinished`,
or `completed` and a limit between 1 and 100. The direct SQL API is
`listSQLBatchProgress(context, sqlDatabase, backend, options)`.

```kinmokusei
const page = database.batchPage(SQLBatchPageOptions { limit: 20, after: "", state: "unfinished" })?;
```

Run keys are ordered in case-sensitive byte order. Start with an empty `after`
and use the returned `nextAfter` with the same filter for the next page. An
empty `nextAfter` ends the listing. Each page reads committed state at the time
of its query, so a run that changes state between pages can move out of the filter.

#### Batch administration commands

From a database-enabled project, print the checkpoint DDL for a migration or
inspect a named run using the project's database configuration.

```sh
kranbelk batch:schema --backend sqlite
kranbelk batch:status account-rebuild-42
kranbelk batch:statuses account-rebuild-42 invoice-rebuild-18
kranbelk batch:list --state unfinished --limit 20
```

`batch:schema` accepts `sqlite`, `postgres`, `mysql`, and `mariadb`. It prints
the SQL without connecting to a database. Copy the output into a migration.
`batch:status` prints one JSON object with `found` and `progress`. An unknown
key returns `found: false` with exit status zero. Missing migrations or
database errors produce a nonzero exit status. For SQLite monitoring on a
database file, `KRANBELK_DB_DSN=file:database/app.db?mode=ro` opens the file in
read-only mode.

`batch:statuses` accepts 1–100 unique run keys and prints a JSON array in the
order supplied. Each item has `runKey`, `found`, and `progress`, including an
item with `found: false` for a key without a checkpoint. It uses the same
read-only lookup as `database.batchStatuses`.

`batch:list` returns `items` and `nextAfter` as JSON. Pass `--after` with the
returned cursor to fetch the next page. The default state is `all` and the
default page limit is `20`.

New database-enabled projects include `app/batch.km`. In an existing project,
update the CLI and framework before merging the updated template for
`batch:statuses`. Run `kranbelk make batch` to add a missing entrypoint or
`kranbelk make batch --force` to regenerate an unmodified one. With the
current CLI, version 1 entrypoints support `batch:status` and `batch:schema`.
Version 2 also supports `batch:list`, and version 3 adds `batch:statuses`.
The entrypoint loads the database provider for status checks and listings.
Workers, scheduled tasks, and HTTP routes are outside the entrypoint.

### Stream committed batch progress

Use `SQLBatchProgressFeed` when a browser needs live progress for a durable run.
Create one feed for the run in the web process and give it the shared SQL
database. Register the route inside the application's authorized report routes.
The worker writes its checkpoints as usual.

Install the managed feed after registering the database provider. The installer
uses the project's `databaseKey` or another singleton SQL pool you supply.

```kinmokusei
const accountProgress = ServiceKey<SQLBatchProgressFeed> { name: "reports.accounts.progress" };
installSQLBatchProgressFeed(kernel, accountProgress, databaseKey, "postgres",
  defaultSQLBatchProgressFeedOptions("account-rebuild-42"), null)?;
```

In the route provider's `boot` callback, register the endpoint inside its
authorized `reports` group so the route has access to request services.

```kinmokusei
reports.getResult("/accounts/runs/account-rebuild-42/events", (response: Context): Result<void> => {
  const services = response.services()?;
  const feed = services.get(accountProgress)?;
  return feed.stream(response, defaultEventStreamOptions());
});
```

The provider reads the checkpoint during startup and runs the relay for the
kernel's lifetime. A missing migration fails startup. A runtime read failure
closes the feed, calls the supplied failure handler if present, and is reported
when the provider shuts down. Managed server shutdown signals progress streams
to close before draining ordinary HTTP requests. The provider waits for the
relay within the shared shutdown deadline before database cleanup. [Kernel shutdown order](SERVICES.md#serving-and-shutdown-budget)

Each `progress` event contains the same `SQLBatchRead` object as the status API.
A run with no checkpoint produces `found: false`. The relay polls once per
feed and sends changes to all viewers. The terminal `progress` event has
`progress.done: true` and `id: complete`. The feed ends the stream after sending
that event and retains the final checkpoint for viewers who connect later,
including after a server restart. A reconnect with `Last-Event-ID: complete`
receives HTTP 204, which stops browser reconnection. Use a distinct event URL
per batch run so the ID applies to the run the browser is watching.
[EventSource reconnection](https://html.spec.whatwg.org/multipage/server-sent-events.html#the-last-event-id-header)

The defaults are one read per second and 32 simultaneous viewers. Supported
intervals are 100ms–1m and subscriber limits are 1–256. Use a separate read-only
pool for a SQLite web process that needs to read while the worker is writing.
For an independently owned feed, use `createSQLBatchProgressFeed`, run
`feed.relay(serverContext)` and call `feed.close()` during shutdown. A read
failure returns to the owner, which can retry that relay. [SSE behavior](README.md#server-sent-events)

### Stream progress for selected batches

Use `SQLBatchStatusesFeed` for a dashboard that monitors several batch runs.
One relay reads all selected checkpoints in a single `SELECT` each poll and
shares the latest snapshot across viewers. Select 1–100 unique run keys when
configuring the feed. Authorize access to the entire selection before streaming.

```kinmokusei
const dashboardProgress = ServiceKey<SQLBatchStatusesFeed> { name: "reports.dashboard.progress" };
installSQLBatchStatusesFeed(kernel, dashboardProgress, databaseKey, "postgres",
  defaultSQLBatchStatusesFeedOptions(["account-rebuild-42", "invoice-rebuild-18"]), null)?;
```

In the route provider's `boot` callback, resolve the feed from the authorized
dashboard route's request services.

```kinmokusei
reports.getResult("/dashboard/events", (response: Context): Result<void> => {
  const services = response.services()?;
  const feed = services.get(dashboardProgress)?;
  return feed.stream(response, defaultEventStreamOptions());
});
```

The `progress` event sends a `SQLBatchStatusesSnapshot` with `items` in the
configured order and a `done` flag for the entire selection. An absent run
appears with `found: false` and keeps the feed open. Once every selected run
is complete, the feed sends a final snapshot and ends the connection. Late
viewers receive that snapshot. A reconnect with its `Last-Event-ID` receives
HTTP 204. The final ID is stable for the same ordered selection across restarts.

The defaults are one poll per second and 32 viewers per feed. The managed feed
shares the startup, error, and shutdown behavior described for the single-run
feed. For an independently owned feed use `createSQLBatchStatusesFeed`, run
`feed.relay(serverContext)` and close it during shutdown.

#### Pause progress polling while idle

Set `pauseWhenIdle` on either SQL batch feed to poll only while at least one
SSE viewer is connected. The setting works for both kernel-managed and
independently owned feeds. The default is `false`, so the relay can observe
completion and report database failures without an open stream.

```kinmokusei
let options = defaultSQLBatchStatusesFeedOptions(["account-rebuild-42", "invoice-rebuild-18"]);
options.pauseWhenIdle = true;
installSQLBatchStatusesFeed(kernel, dashboardProgress, databaseKey, "postgres", options, null)?;
```

With the setting enabled, the feed still checks the database on startup and
retains an already completed snapshot. During normal operation the last
viewer leaving cancels the current poll and discards the intermediate frame.
The next viewer triggers an immediate read and receives a fresh committed
snapshot. A saved terminal frame can still be replayed without a database read.
Failures that occur while the feed is idle are detected when polling resumes.

## Worker command

New API and React projects include an editable `app/worker.km`. Generate a
handler with `kranbelk make job Reports/Send`, implement its `handle(context,
payload)` method, import it in that entrypoint, and register it explicitly:

```km
import { SendJob } from "./jobs/reports/send_job";
// After creating the worker:
const send = new SendJob();
worker.handle("reports.send", send.handle)?;
```

The generated method returns an error until implemented and checks its context
before starting. `make job` supports namespaces and refuses to overwrite an
existing file unless `--force` is specified. Existing projects can add the
entrypoint themselves; the command refuses a missing or nonregular file.

```sh
kranbelk queue:work
kranbelk queue:work --once --shutdown-grace 10s
kranbelk queue:work --max-jobs 100 --shutdown-grace 10s
```

The command builds the entrypoint into a private temporary directory and runs
the executable with the application's working directory, environment, and
standard streams. Build and application errors make the command fail. It sets
`KRANBELK_WORKER_ONCE=1` with `--once`, otherwise `0`, overriding inherited
values. The generated entrypoint runs exactly one job in one-shot mode and
waits for a job when the queue is empty. Custom entrypoints must honor this
variable themselves. A handler error stops the worker using the existing retry
policy; the CLI does not silently restart it.

`--max-jobs N` selects the bounded `runJobs` mode and accepts a canonical decimal
integer from 1 to 1,000,000. It cannot be combined with `--once`; invalid values
fail before the compiler or application starts. The CLI sets
`KRANBELK_WORKER_MAX_JOBS=N`, or `0` when the flag is absent, overriding inherited
settings. `schedule:work` and `outbox:work` reject this flag.

Using the limit requires `export const workerControlVersion = 1;` in
`app/worker.km`. The CLI rejects an older entrypoint before building it.
Upgrade its control flow and marker while preserving your job registrations:

```kinmokusei
// After parsing and validating KRANBELK_WORKER_MAX_JOBS at startup:
if (os.Getenv("KRANBELK_WORKER_ONCE") == "1") { return worker.runOne(context); }
if (maxJobs > 0) { return worker.runJobs(context, maxJobs); }
return worker.run(context);
```

Current generated entrypoints validate the environment value before creating
the queue, reject conflicting one-shot/bounded modes and accept `0` as unlimited.
Direct execution without the variable remains unlimited. Merely adding the
version marker to an old entrypoint does not implement the protocol.

While the executable is running, the CLI forwards Ctrl+C or SIGTERM and waits
up to `--shutdown-grace` (a positive duration, default `10s`). The generated
entrypoint cancels the worker context, waits for cooperative handlers to return,
and closes its queue before exiting successfully for cancellation. Other
failures still fail the command. A second signal or an expired grace period
forces termination and returns failure. The temporary executable is removed
after the child exits. On platforms that cannot forward these signals through
`os.Process.Signal`, including Windows, forwarding fails and the child is
terminated with a command error. Process descendants created by application
handlers remain the application's responsibility.

The generated memory queue cannot receive jobs from a separate HTTP or
scheduler process. Supply jobs within the worker process or explicitly wire a
shared adapter. Durable SQLite delivery uses the separate Outbox API and CLI,
not the generated memory queue. This CLI
does not add acknowledgement, leases, process-wide deduplication, or persistent
delivery. Keep handlers idempotent when an external adapter can redeliver jobs.
The generated entrypoint closes its memory queue on exit, discarding any remaining
in-process jobs. A job limit does not make those pending jobs survive a restart.

For a committed notification that must survive a producer-process restart, stage
`notificationDeliveryJob(...)` through the [outbox transaction](OUTBOX.md) and
call `deliverNotificationJob(context, dispatcher, job.payload)` from its delivery
callback. Destination acknowledgment and retries can repeat effects; the outbox
ID must be used by an appropriate destination adapter for deduplication. The
[runnable example](examples/outbox/main.km.in) uses fake notification and HTML mail
channels with no network delivery.

## Durable outbox worker command

SQLite project presets generate `app/outbox.km` for `outbox:work`. Configure its
job dispatch and install SQL printed by `outbox:schema` through application
migrations. `--once` exits successfully when empty; continuous delivery uses
`SQLiteJobOutbox.run` with cancelable idle polling. Errors stop the command with
durable retry/lease state retained. The CLI forwards shutdown signals and enforces
`--shutdown-grace`, preserving unfinished claims for recovery. This command is
separate from the memory worker. See the [worker lifecycle](OUTBOX.md#polling-worker-and-cli)
for cancellation, forced-stop and error-preservation details.

Failed SQLite jobs can be inspected with `outbox:failed` (bounded metadata-only
JSON) and explicitly requeued with `outbox:retry --id ID --receipt RECEIPT`.
The failure-generation receipt prevents stale/repeated operations from resetting
active work or a later failure. Upgrade all workers and the generated entrypoint
before enabling replay. See [administration contracts](OUTBOX.md#failed-job-inspection-and-manual-replay).

The optional [portable SQL outbox](OUTBOX.md#portable-sql-job-outbox) supplies the
same durable staging and lease lifecycle for SQLite/PostgreSQL/MySQL/MariaDB.
It uses explicit claim/acknowledge callbacks; the destructive `JobQueue.take`
contract does not provide durable acknowledgment.
