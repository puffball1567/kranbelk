# Durable job outboxes

`SQLiteJobOutbox` persists a job in the same database transaction as its business
write. Workers claim a time-limited lease, deliver outside the transaction, and
acknowledge only afterward. A stopped worker's unfinished claim becomes eligible
again after expiry. This closes the process-crash gap between committing data and
enqueueing into an in-process queue.

The implementation requires SQLite 3.35 or newer (`UPDATE … RETURNING`). The core
library adds no SQLite driver dependency: applications select their own driver.
Core tests use pinned `modernc.org/sqlite v1.41.0` as a test-only dependency.
The optional [portable SQL outbox](#portable-sql-job-outbox) supports
PostgreSQL/MySQL/MariaDB through a separate schema. External brokers and
distributed filesystems are not implemented by the SQLite adapter. The independent [SQL account event Outbox](ACCOUNT_NOTIFICATIONS.md)
supports four SQL backends for account mutation events; it is not a general job store. Use a local SQLite database with SQLite's supported
locking/durability configuration. See [SQLite RETURNING](https://www.sqlite.org/lang_returning.html).

## Producer transaction

Install `sqliteOutboxSchema()` once through the application's numbered migrations.
It returns a table and two indexes. Creating an outbox does not install or reset
schema. The application owns migrations and the `SQLDatabase` lifetime.

```kinmokusei
const outbox = createSQLiteJobOutbox(database, defaultOutboxOptions())?;
database.withTransaction(requestContext, nil, (transaction: *sql.Tx): Result<void> => {
  noteRepository.insertIn(transaction, input)?;
  const id = outbox.stage(requestContext, transaction, job)?;
  return ok();
})?;
```

The native transaction must belong to the same database the worker will read.
Repository/service callbacks capture it; ordinary application service calls need
not manage it. The API does not attempt to infer a transaction's database owner.
`stage` returns a fresh stable ID after inserting, before the caller commits.
Only committed rows are deliverable. Callback errors, cancellation and ordinary
rollback discard both writes. An ambiguous commit error is not proof that neither
write committed; the outbox provides atomicity, not an HTTP idempotency protocol.

Jobs use the existing `Job` type, with an ASCII registered-style name of at most
128 bytes and a string payload of at most 64 KiB. Values are bound as SQL
parameters and snapshotted by insertion; later mutation of the original Job does
not change the saved row. This is application-owned durable data: do not put
passwords, cookies, TOTP/backup secrets or sensitive request dumps into payloads.
Protect database access, backups and any contact/message data stored for delivery.

`stage` accepts `Job | null` for validation. A missing job returns the existing
job error after the context check and before clock sampling or SQL insertion.
Claimed and renewed rows are validated into required Job values before a lease
is returned; the existing name and payload limits still apply.

## Configuration and capacity

`OutboxOptions` is snapshotted at construction:

| Option | Default | Allowed |
| --- | --- | --- |
| `capacity` | 10,000 | 1–1,000,000 rows |
| `lease` | 30 seconds | 1 second–1 hour |
| `maxAttempts` | 5 | 1–10 claims per job |
| `retryDelay` | 1 second | 0–1 hour, fixed delay |

Capacity includes pending, leased and failed rows. An atomic insertion predicate
returns `outboxFull()` when full; propagate this error to roll back the producer's
business transaction. Acknowledgment deletes a completed row and frees capacity.
Failed rows remain for operator inspection and count against the bound. There is
no automatic deletion, replay, or retention policy. Explicit failed-job replay is
available through the administration API below. Use consistent
capacity settings across producers sharing the table. Claims use the retry limit
and delay saved on each job, so a later worker configuration does not reset its
attempt budget. A claim, including one followed by a crash, consumes an attempt.

## Delivery and leases

```kinmokusei
const delivered = outbox.deliverOne(workerContext,
  (execution: contextpkg.Context, id: bstring, job: Job): Result<void> => {
    return destination.deliver(execution, id, job);
  })?;
```

`deliverOne` returns false when no eligible job exists and true after successful
delivery and acknowledgment. The callback receives a context bounded by the
remaining lease, a stable ID for destination-side idempotency, and a fresh Job
snapshot. An error schedules a durable retry or marks the final attempt failed.
Raw handler errors are returned to the caller, not saved into the outbox row.
Choose safe operational logging; callback/driver errors can contain application
data. Poll with an application-owned delay/scheduler and backoff on storage or
destination failures; an empty queue does not block or sleep inside `deliverOne`.

`claim`, `acknowledge` and `retry` are also available for custom workers.
`OutboxRead` has `found` and `lease: OutboxLease | null`; an empty result has no
lease. Check the nullable lease before using it. An immutable
`OutboxLease` exposes `id()`, `job()`, `attempt()`, `expires()` and `leaseToken()`.
`job()` returns `Job | null`: claims and renewals contain a validated job,
while an explicitly constructed owner-only receipt may omit it. Bind the result
and check `null` before reading or processing its fields. The constructor copies
supplied job data and the accessor returns a separate copy, so later mutation of
either value cannot change the lease snapshot.
Keep lease tokens inside workers, not responses or logs. Both completion methods
compare the persisted ID/token, leased state and unexpired deadline. A stale or
expired owner receives `outboxLeaseLost()` and cannot alter a newer lease.
Expiry at the exact deadline belongs to the next owner. The final expired claim
is marked failed during the next claim sweep, rather than running indefinitely.

Claim, renewal and completion transactions acquire SQLite's writer lock before
reading ownership time. Waiting for another writer cannot use a pre-wait timestamp
to renew, acknowledge or retry an already expired claim. A newly acquired claim
receives its configured interval starting after that wait. Lock/storage/cancellation
failures remain errors and leave the transaction rolled back.
See [SQLite transaction semantics](https://www.sqlite.org/lang_transaction.html)
for the deferred-transaction writer-lock behavior.

SQLite claim transactions serialize writers and select by available time, then
ID. This is not strict FIFO for ties or a guarantee of fairness across clocks.
All workers sharing the table must dispatch the same job-name set; filtered
named queues and priority routing are not provided by this adapter.
Use a suitable per-connection busy timeout for multiple processes/connections;
the factory does not change database pragmas. Storage contention/errors propagate
without pretending a job was delivered. The tests configure
`_pragma=busy_timeout(5000)` on every modernc connection. See the
[driver documentation](https://pkg.go.dev/modernc.org/sqlite@v1.41.0).

The default clock is the server clock. The advanced
`createSQLiteJobOutboxWithClock` accepts a trusted test/integration clock. Keep
process clocks synchronized. A backward clock adjustment never extends the
execution context beyond the configured lease, but persisted lease expiry still
uses wall-clock time. The supported epoch-nanosecond range ends two hours
before the signed 64-bit limit so lease/retry arithmetic remains bounded.
The SQLite-only adapter has no automatic heartbeat; the optional SQL adapter
provides [automatic renewal](#automatic-sql-lease-renewal). Standard fixed-lease
`deliverOne`/`run` callbacks must
honor cancellation and fit the configured lease; an ignored cancellation can
leave external side effects running after ownership expires. Custom workers can
use explicit renewal at checkpoints as described below.

Missing inputs are explicit validation boundaries. `acknowledge`, `retry` and
`renew` accept `OutboxLease | null` and reject a missing or malformed ID/token
before accessing storage or sampling the clock; context cancellation is checked
first. `deliverOne` and `run` accept `OutboxDeliveryCallback | null` and reject
missing callbacks before claiming any job. Invalid polling configuration also
leaves ownership and attempts unchanged. An invoked callback receives a required,
validated Job snapshot. The factory functions accept a missing database/clock for
Result-based configuration rejection. They do not open storage or sample the
clock during construction.

## Explicit lease renewal

`outbox.renew(workerContext, lease)` extends a current, unexpired custom-worker
claim and returns a fresh immutable `OutboxLease` snapshot:

```kinmokusei
const read = outbox.claim(workerContext)?;
let lease = read.lease;
if (read.found && lease != null) {
  const job = lease.job();
  if (job == null) { return fail(errors.New("outbox lease has no job")); }
  processChunk(workerContext, lease.id(), job)?;
  lease = outbox.renew(workerContext, lease)?;
  const renewedJob = lease.job();
  if (renewedJob == null) { return fail(errors.New("outbox renewal has no job")); }
  processRemaining(workerContext, lease.id(), renewedJob)?;
  outbox.acknowledge(workerContext, lease)?;
}
```

Renew well before the current deadline and bound each chunk's duration. The
operation verifies the persisted ID/token, leased state and strict unexpired
deadline under one writer transaction. At the exact deadline, or after retry,
failure, acknowledgment or another owner's claim, it returns `outboxLeaseLost()`.
Do not continue work or claim successful completion after losing ownership.
Custom workers retain responsibility for failure retry, panic handling, context
cancellation and shutdown; this API starts no heartbeat goroutine.

The new deadline is the greater of the persisted deadline and `now + lease`,
using this outbox instance's configured interval and time sampled after lock
acquisition. Renewal never adds an interval to the old deadline, shortens an
existing deadline, changes the owner token or consumes/resets an attempt.
Repeated renewal at the same time is idempotent. Even the final allowed attempt
can renew while still valid; expiration/failure still follows its saved attempt
budget. Use synchronized clocks across workers and leave time for contention.

The returned job/attempt/deadline come from the database. Earlier snapshots from
the same claim retain their token and can still acknowledge/retry/renew while
that owner is valid; `expires()` on each snapshot remains its original value.
Keep the latest snapshot for scheduling. Tokens stay private to trusted workers.
Corrupt rows, invalid context/time, failed SQL and suppressed updates return
errors without committing an extension. Renewal requires no schema migration.

Renewal changes the stored lease only. It does not extend an existing Go context
deadline, including the bounded context supplied by `deliverOne`. This API
imposes no overall duration limit across repeated renewals; use an
application-owned deadline for the whole custom job. The generated
`outbox:work` entrypoint and standard `run` continue using the fixed-lease delivery
contract. Use `claim` and explicit renewal for a custom chunked worker. Keep
delivery/renewal outside business-write transactions on the same SQLite file.
External effects remain at least once and need destination-side idempotency;
renewal cannot stop a canceled remote operation or undo an already delivered effect.
The [executable example](examples/outbox/main.km.in) uses a fake clock to verify
extension beyond the old deadline without sleeping.

## Polling worker and CLI

`outbox.run(context, pollInterval, deliver)` drains ready jobs serially and waits
when the outbox is empty. The interval must be 1 ms–1 minute. Waiting is canceled
promptly by the worker context. The first delivery/storage error is returned;
this loop does not swallow failures or retry them in a busy loop. A supervisor
can restart the process and let the persisted retry time/budget decide when a
job becomes eligible again. `deliverOne` remains the single-claim entrypoint.

New projects created with `--database sqlite` include `app/outbox.km`. It starts
only the database provider, uses the existing `.env`/process `KRANBELK_DB_DSN`
configuration and closes the kernel/database on exit. Other database presets do
not receive this SQLite-specific entrypoint or new SQLite dependencies.

```sh
kranbelk new example --module example.com/example --database sqlite
cd example
kranbelk outbox:schema
```

`outbox:schema` prints the core's current CREATE TABLE/index statements for the
application's migration files. The generated entrypoint handles this mode before
opening its database connection, so no DSN or database initialization is needed
to print SQL. The command builds/runs application-owned `app/outbox.km`; keep that
entrypoint's schema branch when customizing it. Add the SQL to your own numbered
migration and define its rollback/data-retention policy. The worker does not
apply schema on startup; a missing table fails rather than silently initializing
or resetting the queue.

Configure `deliverOutboxJob(context, id, job)` in `app/outbox.km` to dispatch all
supported names. Its initial implementation fails unknown names; it does not
acknowledge or discard an unimplemented job. Use trusted notification destinations
and pass `id` to transports that support idempotency. Use the same SQLite file and
appropriate per-connection busy timeout as the HTTP producer. Existing SQLite
applications can add this entrypoint pattern using their database provider.

```sh
kranbelk outbox:work --once
kranbelk outbox:work --shutdown-grace 10s
```

`--once` attempts at most one eligible job and exits successfully if empty. The
continuous command waits for work and overrides inherited one-shot/schema mode
variables. The CLI compiles and starts the entrypoint directly, then forwards
SIGINT/SIGTERM to it. The generated worker cancels its current execution instead
of claiming more work. An unfinished claim remains leased until expiry/reclaim;
there is no immediate refund of the consumed attempt or acknowledgment on stop.
Pure cancellation returns a successful CLI shutdown, while an independent
handler/storage/cleanup failure remains nonzero even if shutdown was requested.
Cooperative handlers should return `context.Err()` when canceled; wrapped or
joined application errors are not blanket-suppressed. If cancellation is already
visible after a claim commits but before the callback starts, delivery is skipped
and that unfinished lease is left for recovery.

`--shutdown-grace` is a positive duration (default 10 seconds) bounding the CLI's
wait after forwarding the signal. A second signal or grace expiry kills the
child and fails the command; persisted work remains available after lease expiry.
This is cooperative cancellation, not a drain-to-completion window for the active
job. The generated kernel gets a separate bounded cleanup context after execution
stops. Handlers that ignore cancellation may outlive their context until process
termination. Choose the lease, handler timeout and supervisor budget accordingly.
No heartbeat/lease extension or automatic dead-letter replay is added.

The flags are passed through `KRANBELK_OUTBOX_ONCE` / `KRANBELK_OUTBOX_SCHEMA`
and the explicit `KRANBELK_OUTBOX_ACTION` mode for
the generated entrypoint; use the CLI options instead of relying on inherited
mode variables. The existing `queue:work` command runs `app/worker.km` with its
own in-process queue contract. SQLite outbox workers run `app/outbox.km`.

## Failed-job inspection and manual replay

```sh
kranbelk outbox:failed --limit 20
kranbelk outbox:failed --limit 20 --after JOB_ID
kranbelk outbox:retry --id JOB_ID --receipt FAILURE_RECEIPT
```

`outbox:failed` prints a JSON array with `id`, `name`, `attempts`, `maxAttempts`,
`createdAt` (UTC RFC3339Nano) and `receipt`. An empty list prints `[]`.
The default limit is 20; accepted limits are 1–100. Use the last returned ID as
an exclusive `--after` cursor. Results are ordered by random ID, not creation
time, and pages do not form a snapshot while workers/operators change rows.
Inspection selects metadata only: it does not load payloads, return handler
errors or active lease tokens, claim work, or change attempts. An exhausted,
expired lease becomes failed on the next worker claim sweep, not during listing.

The core equivalents are `outbox.failed(context, after, limit)` and
`outbox.requeueFailed(context, id, receipt)`. The former returns immutable
`OutboxFailure` values exposing `id()`, `name()`, `attempts()`, `maxAttempts()`,
`created()` and `receipt()`. A receipt identifies one failure generation. Both
terminal handler retries and final crashed-lease sweeps write a fresh receipt,
independent of the worker's lease token. Keep receipts in operator tooling; they
are concurrency controls, not authentication credentials.

Replay atomically matches ID, failed state and receipt. It resets attempts to
zero, makes the same row immediately eligible, and clears the old lease/receipt.
It preserves the stable job ID, payload, creation time and saved maximum-attempt
and retry-delay policy. The operator explicitly starts another attempt budget.
Pending, active, missing and changed-generation jobs all return
`outboxFailureChanged()`. Concurrent replay of the same generation succeeds once;
an old receipt cannot replay a later failure, even when the clock has not moved.
Old worker leases cannot acknowledge or retry the replayed row.

The table and indexes are unchanged. While a row is failed, its `lease_token`
column now stores the independent failure receipt; it holds a worker token only
while leased. Failed rows written by earlier versions with an empty token list
with receipt `legacy`. That receipt permits one transition back to pending;
subsequent failures write a fresh receipt. **Upgrade all workers sharing the
outbox before enabling manual replay.** Older workers do not write generation
receipts, so mixed versions cannot maintain this fence across repeated failures.
No existing row is replayed automatically by installation, listing or upgrade.

New generated `app/outbox.km` files implement administration protocol version 1
and declare `export const outboxControlVersion = 1;`. The CLI refuses admin
commands before executing an entrypoint without that declaration. Update older
entrypoints with both the declaration and the administration branches; adding
only the declaration would incorrectly advertise support. Keep the marker and
branches together when customizing the file. Existing worker/schema commands
remain usable without the marker. This compatibility check is not a sandbox for
application-owned code.

These commands are privileged local database operations, with the same access
as the application's worker. No HTTP admin endpoint is installed. The CLI
validates options before building/opening the database, overrides inherited
work/schema/action modes and forces release logging mode for clean JSON.
Application-owned startup code can still write its own output; keep custom
stdout logging out of machine-readable listing mode. Raw application/driver
failures may contain sensitive data and require suitable operator logging.

Replaying a job can repeat an external effect that previously succeeded without
an acknowledgment. Its unchanged ID allows the destination's existing
idempotency policy to continue working. There is no automatic replay, deletion,
retention, or destination deduplication policy.

## At-least-once effects

Retry/claim attempts are bounded; failed rows need operator handling, so there is
no promise that every staged job will eventually reach a destination. The
destination may accept a message and then return an error, or the process may
stop before acknowledgment. Acknowledgment itself can fail after successful
delivery. In those cases the same job ID can be delivered again. The outbox does
not roll back external effects, deduplicate the destination automatically, or
promise exactly-once execution. Use the supplied ID as an idempotency key at the
destination when that protocol supports it. A destination's success response
defines what the callback considers delivered; it is not proof a user read mail.

Caller cancellation or a panic leaves the lease for expiry/reclaim. If execution
times out, a later nil callback result is not acknowledged as success. Retry or
acknowledgment failures retain their identity; exhausted/corrupt rows and storage
growth need operator policy. A corrupt selected record fails closed instead of
executing an invalid job or silently deleting it.

## Notifications and runnable example

`deliverNotificationJob(context, dispatcher, payload)` uses the same bounded,
versioned decoder and named-channel dispatch as `registerNotificationJobHandler`.
An outbox callback can validate the job name and pass its payload to this entry
point. The normal notification channels do not automatically deduplicate by the
outbox ID; supply an appropriate destination adapter when needed.

Register [`htmlMailNotificationChannel`](NOTIFICATIONS.md#html-notification-channel)
on the worker's dispatcher to render `title`, `body` and `recipient` with a
trusted HTML template and text alternative. The existing version-1 payload
contains no HTML or template; a restarted worker uses its configured layout,
including for retries. Rendering/transport failures retain retry state, and
only successful dispatch acknowledges the job. Mail delivery can still repeat.

The [example](examples/outbox/main.km.in) stages a notification with a note write,
checks rollback, closes/reopens the database, dispatches to fake notification and
HTML mail channels, checks escaped HTML and acknowledges the persisted job. It
makes no external delivery:

```sh
sh scripts/test_outbox.sh
```

For security alerts, a repository can bind both its audit append and `stage` to
the same transaction, then deliver with a worker-owned context. Use trusted
recipient configuration/verified contacts, not a submitted username as an email
address. The notes application has not yet wired automatic alert production or
delivery. The dedicated `outbox:work` command runs the generated SQLite
entrypoint described above. Existing in-process queues and after-commit callbacks
are separate delivery mechanisms. See [QUEUE.md](QUEUE.md) and [SECURITY_AUDIT.md](SECURITY_AUDIT.md).

## Portable SQL job outbox

The optional `adapters/sql-outbox` package provides `SQLJobOutbox` for SQLite,
PostgreSQL, MySQL and MariaDB. It uses the existing `Job`, `OutboxOptions`,
`OutboxLease`, `OutboxRead`, `OutboxFailure` and delivery callback contracts.
The SQLite-only implementation and its schema remain independent.

```kinmokusei
import { createSQLJobOutbox, sqlOutboxSchema } from "github.com/puffball1567/kranbelk/adapters/sql-outbox";

// Apply sqlOutboxSchema("postgres") through application migrations first.
const jobs = createSQLJobOutbox(database, "postgres", defaultOutboxOptions())?;
jobs.configure(startupContext)?;

database.withTransaction(requestContext, nil, (transaction: *sql.Tx): Result<void> => {
  repository.insertIn(transaction, input)?;
  const id = jobs.stage(requestContext, transaction, job)?;
  return ok();
})?;

// The worker runs with a context independent of the producer request.
const delivered = jobs.deliverOne(workerContext,
  (execution: contextpkg.Context, id: bstring, job: Job): Result<void> => {
    return destination.deliver(execution, id, job);
  })?;
```

`sqlOutboxSchema(backend)` returns explicit application-owned DDL: a settings row,
a job table and ready/lease indexes. It never installs schema itself. MySQL and
MariaDB DDL may commit independently; use the application's migration tool and
recovery procedure. This schema uses separate `kranbelk_sql_outbox_settings` and
`kranbelk_sql_job_outbox` names; existing SQLite outbox rows are not migrated.
The adapter borrows the `SQLDatabase`; its owner closes the pool after stopping
workers. There is no additional external client dependency in the adapter.

`configure` initializes or checks the shared capacity without consuming work.
All producers/workers must use the same capacity. Configuration checks the
persisted occupancy against actual rows. Missing schema/settings, changed
capacity and nontransactional MySQL-family tables return errors. Tables must be
InnoDB. Options have the same bounds as SQLite: capacity 1–1000000, lease 1s–1h,
attempts 1–10, retry delay 0–1h. Durations retain nanosecond precision. Each job
stores its attempt limit and delay; new worker options do not reset them.

Every mutation locks the settings row before reading time, capacity or ownership.
A transactional occupancy counter includes pending, leased and failed jobs;
staging increments it and acknowledgment or explicit failed-job disposal
releases it in the same transaction. Capacity checking does not count rows in a
producer's potentially old repeatable-read snapshot. MySQL-family staging uses a
current locking read, including when the caller established an earlier snapshot.
Worker/configuration transactions use READ COMMITTED on server backends. Other
isolation levels can report serialization failures; propagate them rather than
assuming work succeeded. Do not edit the jobs or capacity counter directly.

The supplied staging transaction must belong to the same database. Propagate
**every** staging error out of the producer callback, so business writes,
inserted jobs and counter updates roll back together. Ignoring an error and
committing a partially completed staging operation violates this contract.
Do not perform network delivery while holding the transaction. The shared guard
serializes mutations until commit: keep producer transactions short and use a
consistent lock order with business tables. This is a bounded durable outbox,
not a high-throughput broker or strict FIFO/priority queue.

Names follow the ordinary ASCII job-name contract, starting with a letter and
using letters/digits/dots/underscores/hyphens, at most 128 bytes. Payloads are
0–65536 raw bytes stored as BLOB/BYTEA/MEDIUMBLOB; NUL and non-UTF-8 values remain
unchanged. IDs and owner/failure tokens use exact comparison. SQL parameters bind
all supplied values. Payloads are durable plaintext application data: authorize
producers, protect backups and avoid storing credentials or request dumps.

`claim`, `renew`, `acknowledge`, `retry`, `deliverOne` and cancellable `run` retain
the SQLite ownership rules. Claim increments the stored attempt, and expiry at
the exact deadline loses ownership. Renewal keeps token/attempts, extends from
the post-lock current time and never shortens an already longer lease. The next
claim sweep retains an exhausted expired job as failed. Failed records consume
capacity. Delivery runs outside the transaction with a context bounded by the
remaining lease and a stable ID for destination-side idempotency. Raw delivery
errors are returned, not persisted. Acknowledge failure after delivery can cause
redelivery; this is at-least-once, not exactly-once delivery. Cancellation or a
crash leaves its current lease recoverable after expiry. Polling stops on errors;
the caller owns backoff/restart policy.

`failed(context, afterID, limit)` lists at most 100 metadata records in ID order.
It includes name, creation time, attempts and a failure generation receipt;
payloads and active lease tokens are not returned. `requeueFailed(context, id,
receipt)` resets attempts for that exact failed generation while retaining its
stable ID. `discardFailed(context, id, receipt)` atomically removes the same
failed generation and releases capacity. A stale receipt, active lease, missing
job or second use returns `outboxFailureChanged()`. A later failure gets a new
receipt. These administration APIs require application-owned authorization and
retention policy; no public endpoints are installed.

Process clocks must be synchronized. Advanced tests can use
`createSQLJobOutboxWithClock`; timestamp arithmetic rejects pre-epoch values and
leaves two hours of int64 headroom for leases/retries. Optional [automatic
renewal](#automatic-sql-lease-renewal) supports longer jobs. Filtered queues,
broker routing and distributed storage failover are outside this adapter. [Portable CLI generation](#portable-outbox-cli) is an explicit
opt-in; the default SQLite project retains its original implementation. See the [runnable SQL example](examples/sql-outbox/README.md)
for backend integration and independent-process verification.

## Portable outbox CLI

For an application with `app/database.km` already configured for the selected
backend, install the optional Kinmokusei package and generate its entrypoint:

```sh
keika deps add github.com/puffball1567/kranbelk/adapters/sql-outbox@v0.1.0
kranbelk make outbox --backend postgres
kranbelk outbox:schema
```

Supported backends are `sqlite`, `postgres`, `mysql` and `mariadb`. Generation is
an explicit opt-in and writes `app/outbox.km`; database configuration, package
installation and migration application remain application-owned. The generator
does not change the manifest or install tables. Schema output compiles the
entrypoint and prints backend-specific DDL before kernel/database startup, so
it does not need a reachable database. Apply that SQL using ordinary application
migrations before starting a producer or worker.

The generated `deliverOutboxJob(context, id, job)` deliberately returns an error
until the application registers its dispatch logic. Use the stable ID for
idempotent external effects. The startup path creates the SQL adapter and calls
`configure` to pin/check shared capacity and row occupancy. Keep customized
options consistent with producers. Workers run independently of HTTP request
contexts and close their borrowed database through the kernel shutdown hook.

```sh
kranbelk outbox:work --once
kranbelk outbox:work --shutdown-grace 10s
kranbelk outbox:failed --limit 20
kranbelk outbox:failed --limit 20 --after JOB_ID
kranbelk outbox:retry --id JOB_ID --receipt FAILURE_RECEIPT
kranbelk outbox:discard --id JOB_ID --receipt FAILURE_RECEIPT
```

An empty `--once` exits successfully. Continuous work polls at one second and
stops on delivery/storage errors so the owner can apply restart/backoff policy.
Shutdown uses the existing signal forwarding and bounded grace. Failed-job
listing emits metadata-only JSON (`id`, `name`, `attempts`, `maxAttempts`,
`createdAt`, `receipt`). Replay/disposal require the exact failed generation;
disposal deletes it and releases capacity. No application endpoint or implicit
retention policy is installed. Authorize these operator commands separately.

The CLI validates arguments before compilation and resets inherited mode and
administration variables for the selected operation. Generated SQL entrypoints
also reject invalid action/mode, cursor, limit and generation inputs before
kernel startup. The schema path always takes precedence over DB work. An explicit
caller-provided database DSN remains the application's normal configuration.

Portable generated entrypoints advertise `outboxControlVersion = 2`. Failure
listing and replay accept the existing version 1 SQLite entrypoint as well;
disposal requires version 2 and rejects an older entrypoint before compilation.
This protocol is a compatibility check on trusted application source, not an
authorization boundary.

`new --database sqlite` continues to generate the original SQLite implementation.
`make outbox` refuses an existing file unless `--force` is supplied. Replacing a
SQLite entrypoint chooses the independent portable SQL schema; it does not move
or drain old jobs. Preserve the old worker while draining/migrating its existing
store before replacing an application's entrypoint. Existing SQLite `outbox:*`
commands retain their previous behavior.

## Automatic SQL lease renewal

`SQLJobOutbox` provides opt-in automatic renewal for jobs that can outlast one
lease. The existing `deliverOne` and `run` methods retain their fixed-lease
behavior. No schema migration is needed.

```kinmokusei
import { defaultSQLJobHeartbeatOptions } from "github.com/puffball1567/kranbelk/adapters/sql-outbox";

let heartbeat = defaultSQLJobHeartbeatOptions();
// Optional: choose a per-job maximum execution time.
heartbeat.timeout = 15 * time.Minute;
const delivered = jobs.deliverOneWithHeartbeat(workerContext, heartbeat, deliverJob)?;
// Or continuously poll:
jobs.runWithHeartbeat(workerContext, time.Second, heartbeat, deliverJob)?;
```

`SQLJobHeartbeatOptions.interval` defaults to zero, selecting one third of the
outbox's configured lease. An explicit interval must be at least 1ms and at most
lease/3. `timeout` defaults to 15 minutes per job and accepts 1ms–24h. The caller's
earlier deadline/cancellation remains effective. Invalid options, missing
callbacks and an already canceled context are rejected before claiming. If
cancellation is observed after claim but before callback invocation, the callback
is skipped and its lease remains recoverable after expiry. Empty polls return
false without starting a renewal worker.

One renewal worker updates only the current owner, preserving the stable job ID,
lease token and attempt count. It uses the existing post-lock `renew` contract:
extend from current time, preserve a longer deadline, reject exact expiry or a
changed owner. Renewal operations are bounded by the previously known lease,
caller context and maximum execution time. A separate deadline guard cancels
execution if renewal is blocked past the known lease; delivery does not depend
on the SQL call returning before cancellation can be observed.

The delivery callback runs in the caller's flow with a cancelable context. On
return, the method stops and joins renewal before acknowledging or retrying. An
in-flight renewal finishes under its existing deadline rather than being
canceled just because a healthy callback finished. Successful work acknowledges
only the current unexpired owner. A handler error with healthy renewal follows
the saved durable retry policy. Renewal/storage errors, ownership loss, caller
cancellation and maximum-duration expiry cancel execution and return errors;
they do not acknowledge or immediately retry the job. The current lease is left
for expiry/recovery. Independent errors retain their original causes. When only caller-owned
cancellation remains, the original caller cancellation sentinel is returned.
Acknowledgment and ordinary retry also use the bounded execution context.

Callbacks must honor cancellation and must not launch untracked side effects.
The method waits for the callback and renewal worker to exit; it cannot forcibly
stop a callback or driver that ignores context. Cancellation does not undo an
already performed external effect. Another process can reclaim an expired
lease while an uncooperative callback still runs, and acknowledgment can still
fail after delivery. Keep destinations idempotent by stable job ID; automatic
renewal by itself does not provide exactly-once execution or drain-to-completion
semantics; the explicit drain API below can finish accepted work during shutdown.
The CLI's existing shutdown grace and force-stop behavior still apply.

This mode renews only while execution is active. After cancellation it does not
keep a permit alive indefinitely to wait for a stopped process. `runWithHeartbeat`
uses the same bounded poll interval as `run` and stops on delivery/storage errors.
Choose restart/backoff policy in the process owner. The generated worker keeps fixed-lease behavior by default. New portable
entrypoints can explicitly enable [CLI heartbeat options](#heartbeat-options-for-the-cli),
or applications can select these APIs inside their delivery/polling branches.

Use synchronized process clocks and context-aware database drivers. A custom
`TimeSource` must be safe for concurrent use because renewal samples it from its
worker. Shared guard locking still serializes database mutations; tune lease,
interval, capacity and database pool sizes for the deployment. Tests cover the
four supported backends with native race instrumentation, including a competing
claim during a long delivery and cancellation while renewal is waiting on a
separate connection's guard lock.

## Heartbeat options for the CLI

A newly generated portable SQL entrypoint can enable automatic renewal through
explicit `outbox:work` options:

```sh
kranbelk outbox:work --heartbeat auto --job-timeout 20m
kranbelk outbox:work --once --heartbeat 5s --job-timeout 2m
```

`--heartbeat auto` selects lease/3. A duration selects an explicit interval;
the CLI accepts 1ms–20m, and the generated entrypoint also checks it is at most
its configured lease/3 **before database startup**. With the default 30-second
lease, explicit intervals can be at most 10 seconds. `--job-timeout` accepts
1ms–24h and defaults to 15m when heartbeat is selected. Supplying it without
`--heartbeat`, malformed durations and unsupported entrypoints fail before
compilation. `--once` may be combined with heartbeat and still succeeds when
there is no eligible job.

The portable template exports a pure `outboxOptions()` function. Set the same
capacity/lease/retry options used by producers there; its result is captured
once for preflight validation and store construction. The generated code selects
`deliverOneWithHeartbeat` or `runWithHeartbeat` only when enabled. Omitting the
flag selects fixed-lease delivery. Inherited heartbeat/timeout variables cannot
enable renewal: work, schema and administration commands explicitly reset them
for their operation.

Heartbeat-capable source advertises `outboxHeartbeatVersion = 1` independently
of its administration version. Requested heartbeat against older SQL or core
SQLite entrypoints is refused before building, rather than silently running a
fixed-lease worker. Generate or merge the current `make outbox --backend ...`
entrypoint while preserving application dispatch and producer options. An
explicit `--force` overwrites existing application code; the normal generator
refuses to overwrite it. Schema installation remains application-owned.

Job timeout cancels cooperative work and exits with an error while retaining its
lease for later recovery. A plain caller cancellation, including the caller's
signal-specific cause, returns the original caller cancellation sentinel so a
normal shutdown is successful. An independent handler or renewal failure
remains an error even when cancellation happens at the same time. The existing
shutdown grace/forced stop and destination-idempotency requirements apply.
The optional drain mode below can finish an accepted delivery during shutdown.

## Draining an active SQL delivery on shutdown

Automatic renewal cancels active work on caller cancellation by default. To stop
accepting jobs while letting the active delivery finish, explicitly opt in:

```sh
kranbelk outbox:work --heartbeat auto --drain --job-timeout 2m --shutdown-grace 3m
```

`--drain` requires `--heartbeat` and a newly generated portable entrypoint
advertising `outboxDrainVersion = 1`. Unsupported entrypoints and incompatible
flags are rejected before compilation. Work/schema/admin commands explicitly
reset the drain environment flag; an inherited variable cannot enable it.
Direct generated-worker configuration accepts only an empty value, `0` or `1`
for `KRANBELK_OUTBOX_DRAIN`, and requires heartbeat when it is `1`.

For custom workers, use the drain API with existing heartbeat options:

```kinmokusei
let heartbeat = defaultSQLJobHeartbeatOptions();
heartbeat.timeout = 2 * time.Minute;
jobs.runDraining(workerContext, time.Second, heartbeat, deliverJob)?;
```

`runDraining` and `deliverOneDraining` opt into drain with automatic heartbeat.
The existing `runWithHeartbeat`, `deliverOneWithHeartbeat` and two-field
`SQLJobHeartbeatOptions` keep their original signatures and cancel-on-stop
behavior. Claiming uses the caller's cancelable context. After claim, a cancellation check defines whether a delivery may be
accepted; cancellation already observed there leaves the lease for recovery and
does not invoke the handler. A stop racing with that check may still allow that
one delivery to finish. The polling loop never starts another claim after
observing cancellation. `--once` can drain its accepted delivery too.
An accepted `deliverOneDraining` returns `true` after acknowledgment even if the
caller stopped meanwhile. `runDraining` completes that delivery, then returns
the caller cancellation error; the generated entrypoint treats that as normal
shutdown.

Accepted work preserves context values but runs independently of the caller's
cancellation **and deadline**. Its own per-job timeout, rolling lease guard and
ownership checks remain active through renewal, acknowledgment and retry.
Successful work is acknowledged before stopping; an ordinary handler failure
persists its normal retry and remains an error. Timeout, lost ownership or a
renewal failure still cancel delivery and retain the lease for recovery. A
stop request cannot turn those failures into success. This provides bounded
completion of one accepted delivery, not an emptying of the queue.

The CLI's existing shutdown grace is an independent hard bound. Its default is
10 seconds, which may be shorter than the job timeout (15 minutes by default).
Choose a grace long enough for the intended completion window. Exceeding grace,
or sending a second stop signal, still forces the child to exit with an error;
the unacknowledged lease becomes recoverable on expiry. Cooperative handlers and
drivers remain required. A custom worker host must provide its own process stop
bound; the library cannot forcibly interrupt arbitrary application code.
Destination idempotency remains necessary after a crash or lost acknowledgment.

## Bounded batches with the CLI

New SQLite and portable SQL entrypoints support explicit batch controls:

```sh
kranbelk outbox:work --max-jobs 100
kranbelk outbox:work --max-jobs 100 --stop-when-empty
kranbelk outbox:work --stop-when-empty
```

`--max-jobs` accepts a canonical decimal integer from 1 to 1000000. It exits
successfully after that many **acknowledged deliveries** in this worker process.
It counts neither polling attempts nor failed handler/acknowledgment attempts.
Any delivery or acknowledgment error still stops work with an error and preserves
its existing retry/lease recovery contract. Without `--stop-when-empty`, the
worker polls once per second when nothing is eligible and waits for more jobs
until it reaches its limit or receives a stop request.

`--stop-when-empty` exits successfully on the first poll that finds no eligible
job. This can happen while jobs are delayed until a future retry, leased by
another worker or retained as failed. Those jobs remain stored. This is an
observation at one poll; producers can enqueue after it. Combining the flags
processes up to the limit and can finish below it when the next poll is empty.
The commands process jobs serially. `--once` cannot be combined with either
batch control.

Portable SQL entrypoints can also combine these controls with `--heartbeat`
and `--drain`. Each accepted delivery uses the configured renewal/timeout
behavior. A stop during drain finishes only that accepted delivery and prevents
the batch loop from claiming another job, even when the limit is not yet met.
Existing shutdown grace and second-signal forced termination still apply.

Requested batch controls require `export const outboxWorkerVersion = 1;` in
`app/outbox.km`. Unsupported entrypoints and malformed/incompatible CLI flags
are refused before compilation. Existing work/once operation does not require
this new marker. Merge the current generated entrypoint while preserving
application dispatch and configuration; adding a marker alone does not implement
the batch branch. As usual, `make outbox --backend ... --force` overwrites application code
only when explicitly requested. For a SQLite-only application, compare the
entrypoint from a separate new SQLite scaffold and retain its existing store.
`make outbox --backend sqlite` selects the optional SQL adapter and its different
schema; it is not an in-place upgrade of an existing SQLite-only job store.

The CLI explicitly sets both `KRANBELK_OUTBOX_MAX_JOBS` and
`KRANBELK_OUTBOX_STOP_WHEN_EMPTY` for work, schema and administration, so inherited
variables cannot silently limit a worker or enable empty-poll exit. When running
a generated worker directly, an absent max-jobs value or canonical `0` means
unlimited; positive values have the same 1000000 cap. Stop-when-empty accepts
only an absent value, `0` or `1`. Work validates those values and their `--once`
interaction before database startup. The batch controls do not install schema
or start a separate worker process on behalf of an HTTP application.
