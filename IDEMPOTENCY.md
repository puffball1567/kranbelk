# Typed idempotent operations

`runIdempotent<T>` coordinates a typed operation with a receipt store and a
transaction. It returns the created value on the first successful execution and
the persisted value on a matching replay. Applications supply the canonical
input, the storage implementation and the transaction boundary.

The [report workflow](examples/feature-workflow/workflow.km.in) uses this API
with its scoped Entity repositories and SQL receipt store. Its HTTP entrypoints
cover bearer API, HTML and React. The persistence tests exercise SQLite,
PostgreSQL, MariaDB and MySQL.

## Calling an operation

In a service using the generated `Database`, build a transaction adapter from
`database.transaction` and `databaseCommitted`. Supply the store for that
operation and a callback returning the typed result.

```km
const request = IdempotencyRequest {
  operation: "reports.create",
  subject: user.subject,
  key: key,
  input: bstring(input.title),
};
const transaction = IdempotencyTransaction {
  run: this.database.transaction,
  committed: databaseCommitted,
};
const result = runIdempotent<uint64>(request,
  this.submissions.adapter(this.clock), transaction,
  (): Result<uint64> => {
    const report = this.persist(user, input)?;
    return ok(report.id);
  })?;
```

This snippet is the call used by `ReportService.createOnce`. The report store
returns a `uint64` ID. Other stores can return a class, struct or scalar as `T`.
Native class and struct calls are exercised by
[the runnable typed fixture](tests/fixtures/idempotency.km).

| Outcome field | Meaning |
| --- | --- |
| `value` | Created result or the stored result loaded for a replay |
| `replayed` | True when the existing receipt supplied the result |
| `afterCommitError` | An error reported after the transaction committed, or nil |

The report service maps an after-commit notification failure to its saved ID
with pending delivery. Other applications choose how to present or reconcile
that error. Repeating a matching request loads the receipt and skips `work` and
`complete`.

## Identity and input

`IdempotencyRequest` carries an operation name, a subject, a key and canonical
input bytes. Operation names follow the same letter/digit/underscore/dot/hyphen
rules as named routes, with a maximum length of 128. The request's operation must
match `IdempotencyStore.operation` before a transaction can start.

`validIdempotencyKey` accepts 16–64 ASCII letters, digits, underscores or hyphens.
Use it at an HTTP boundary when choosing the response for an invalid key.
`runIdempotent` also validates it before entering the transaction.

Authentication and authorization happen at the application's entrypoint. Derive
the subject from the trusted principal and canonicalize validated domain input.
The subject and canonical input are passed through byte-for-byte. A store scopes
receipts by `(operation, subject, key)`. A table dedicated to one fixed operation
can use `(subject, key)` as its physical primary key, as the report store does.

`claim` compares canonical input for an existing identity and returns
`fail(idempotencyConflict())` when it differs. HTTP handlers can recognize the
sentinel with `errors.Is` and choose their conflict response. Framework validation
errors omit the subject, key and input.

## Store adapter

```km
const store = IdempotencyStore<SavedOrder> {
  operation: "orders.create",
  claim: (subject: bstring, key: bstring, input: bstring): Result<boolean> => {
    return receipts.claim(subject, key, input);
  },
  load: (subject: bstring, key: bstring): Result<SavedOrder> => {
    return receipts.loadOrder(subject, key);
  },
  complete: (subject: bstring, key: bstring, value: SavedOrder): Result<void> => {
    return receipts.completeOrder(subject, key, value);
  },
};
```

Here `receipts` is an application repository and `SavedOrder` is its result
class. The callbacks have these contracts.

| Callback | Contract |
| --- | --- |
| `claim(subject, key, input)` | Atomically reserve a fresh identity and return true, or verify matching persisted input and return false |
| `load(subject, key)` | Reconstruct the typed persisted result for a matching receipt |
| `complete(subject, key, value)` | Persist the result of a fresh operation in the same transaction as the domain writes |

Store configuration fields explicitly allow missing callbacks:
`IdempotencyClaimCallback | null`, `IdempotencyLoadCallback<T> | null` and
`IdempotencyCompleteCallback<T> | null`. Business work uses
`IdempotencyWorkCallback<T> | null`. Missing store, transaction or work callbacks
return a Result error before transaction entry, claim, lookup, completion or
business work. Operation/key validation retains priority. A configured callback
receives required arguments and retains the native contract of T; when calling
a nullable store field directly, check it first.

The store owns serialization and receipt snapshots. A SQL implementation can
load a fresh class instance from persisted fields. Value structs and zero scalar
values are supported. Reference results must be non-nil. A nil result from
`work` or `load` fails the transaction.

`claim`, `load`, `complete` and the business writes share the transaction and
its scope. The claim's atomic reservation provides coordination across concurrent
callers. The report adapter uses the configured SQL dialect, its scoped
connection and the database's uniqueness/locking behavior.
[Report store](examples/feature-workflow/report_submissions.km.in)

## Transaction adapter and failures

`IdempotencyTransaction.run` invokes its callback synchronously once. It commits
after callback success, and propagates callback failures with rollback and
cleanup. It also owns context cancellation and panic/exception cleanup.
`committed(error)` recognizes errors that occurred after durable commit. The
generated SQL `Database.transaction` and `databaseCommitted` supply these
contracts.

The coordinator preserves claim, load, work and completion failures, including
transaction cleanup errors. It rejects a transaction adapter that skips or
repeats its callback or swallows a callback failure. An ordinary begin/commit
failure is returned as a failed Result. A committed result with a later failure
is returned with `afterCommitError`, allowing the caller to keep the saved result.

The supplied transaction callback is valid only during `run`. It accepts one
invocation, rejects concurrent/reentrant repeats, and closes when the adapter
returns or a panic escapes. A retained callback invoked afterward fails before
claim or business work, even if the original operation never ran or failed.
If the adapter returns while its callback is still running, the coordinator
rejects the result and preserves the adapter error instead of classifying it as
committed success. Completion is skipped if work resumes after the callback has
already closed. Protocol errors preserve transaction failures for `errors.Is`.

Adapters must still run and await the callback synchronously and own rollback.
This guard cannot cancel arbitrary business work already running or undo writes
that an invalid adapter already committed. Cross-request coordination still
belongs to the atomic receipt store; the callback guard protects a single
coordinator invocation.

The adapter's request/job scope owns resources and context. Await the work inside
the callback before returning. The report example shows post-commit events and
notification jobs with this transaction boundary.

## Retention and verification

A retained receipt defines the replay window. The report repository provides
its explicit timestamp migration and bounded pruning API. Removing a receipt
allows its identity to be used for a new intent.
[Receipt retention](examples/feature-workflow/README.md#receipt-retention)

Run the native typed fixture with `keika run tests/fixtures/idempotency.km`.
`scripts/test_core.sh` exercises validation, typed replay, conflicts, failure
propagation, nil results, missing configuration, concurrent/reentrant repeats,
retained callbacks after normal/error/panic exits, premature adapter return and
transaction callback contracts. The standard suite
also runs the native fixture. The generated report tests exercise the real
transaction, receipt, event and queue integration on each SQL backend.
[Workflow test commands](examples/feature-workflow/README.md#running-the-persistence-test-with-a-server-database)
