# Durable SQL account change notifications

The optional SQL account adapter can reserve delivery of a successful account
change in the same transaction as the account mutation and its audit event.
SQLite, PostgreSQL, MySQL and MariaDB use the same API. Delivery happens in a
separate worker after commit. The payload is an immutable `SecurityEvent` snapshot
with keyed references; it contains no raw account identity, destination, password,
hash, token, TOTP secret/code, recovery code or exception.

## Installation and producer

Apply `sqlAccountNotificationSchema(backend)` through explicit numbered migrations
after the base account and [audit schema](SECURITY_AUDIT.md#shared-sql-account-mutations).
It creates a guard table, its singleton row, the notification table and a ready
index. Factories do not create/reset schema. MySQL-family tables must use InnoDB.
Keep these tables in the account database on the same primary; audit retention
can remove audit rows independently because the pending notification owns a copy.

```kinmokusei
import { defaultOutboxOptions } from "github.com/puffball1567/kranbelk";
import { SQLAccountAuditContext } from "github.com/puffball1567/kranbelk/adapters/sql-account";

const audited = accounts.withAudit(config.auditKey, SQLAccountAuditContext {
  actor: authenticatedSubject, source: trustedPeerIP, correlation: serverRequestID,
})?;
const notifying = audited.withNotifications(defaultOutboxOptions())?;
// Give notifying's ordinary adapters to the existing account services.
// Use notifying directly for TOTP enable/replace/disable and backup issuance.
```

`withNotifications` returns a request/job-bound copy and requires an audited
store. It binds the outbox to that account store's own database and clock.
`withAudit` preserves an existing notification binding when replacing request
metadata. Root stores remain unchanged; service wiring must consistently select
notifying stores when delivery is required. No transaction object is needed in
normal account-service calls, and no network work occurs during mutation.

Every actual changed event covered by the [mutation log](SECURITY_AUDIT.md#shared-sql-account-mutations)
gets one reservation with the same event ID. Duplicate registrations, stale CAS,
rejected operations, idempotent factor configuration, proof consumption and reads
do not reserve jobs. Missing schema/guard, audit or staging failure, cancellation,
nontransactional storage and capacity refusal fail the mutation and roll back
account/factor/proof/pending state, audit and reservation together. Earlier
independently consumed TOTP proofs remain spent. An ambiguous commit error still
requires reconciliation; do not assume it proves that nothing committed.

## Worker and delivery policy

```kinmokusei
import { createSQLAccountEventOutbox }
  from "github.com/puffball1567/kranbelk/adapters/sql-account";
import { SecurityEvent } from "github.com/puffball1567/kranbelk";
import go contextpkg from "context";

const outbox = createSQLAccountEventOutbox(database, backend, defaultOutboxOptions())?;
const delivered = outbox.deliverOne(workerContext,
  (deliveryContext: contextpkg.Context, event: SecurityEvent): Result<void> => {
    return securityNotifications.deliver(deliveryContext, event);
  })?;
```

The illustrative `securityNotifications` is an application-owned service. It may
select named `NotificationDispatcher` channels, filter actions, or send to a
protected operator destination. The callback runs outside the SQL transaction,
with a deadline limited to the remaining lease. Return success only when the
chosen delivery policy completed; the worker acknowledges afterward. `false`
means no eligible work. Use `createSQLAccountEventOutboxWithClock` for trusted
clock injection in tests. Factory database/clock inputs accept `null` for Result
rejection before pool access or clock sampling. `deliverOne` and `run` accept
`SQLAccountNoticeDelivery | null` and reject an absent callback before claiming.
`renew`, `acknowledge` and `retry` similarly reject a missing lease before entering
a transaction. Invoked callbacks receive a required `SecurityEvent`. Calls need
a nonnil cancellation context.

Events expose the auditor's ID, timestamp, action/outcome, actor/subject/source/
correlation references and key ID. A keyed subject reference is not an email
address or an authentication identity. Recipient resolution, private reference
mapping, channel configuration, notification text and admission policy belong to
the application. This feature does not snapshot confirmed/previous addresses or
install automatic end-user mail, public endpoints or an account-management UI.
Do not route an old event to a recreated account using only its current name or
recipient: bind any end-user destination to the original authorized recipient/
account incarnation, or use an independently configured operator channel.
The notes example keeps its separate existing address/reset-notice repository.

Delivery is **at least once**. A crash, cancellation or failed acknowledgment after
an external send can cause the same event to be delivered again. Use `event.id()`
for destination-side idempotency; an ordinary SMTP send does not make delivery
exactly once. The ID stays unchanged across attempts and audit-retention cleanup.
Delivery errors preserve their identity in the Result and are not saved in SQL.
Parent cancellation leaves the current lease for expiry instead of refunding the
attempt. Callbacks must cooperate with cancellation; they are not forcibly stopped.

For explicit worker control, `claim(context)` returns `SQLAccountEventRead` with
`found` and `lease: SQLAccountEventLease | null`. No eligible work returns
`found: false, lease: null`. Capture `next.lease` in a local and check it against
`null` before using it. A successful claim contains the required lease. Its
`event()`, `id()`, `leaseToken()`,
`attempt()` and `expires()` describe that attempt. `acknowledge` and `retry` accept
only the current unexpired owner; stale/repeated operations return
`outboxLeaseLost()`. Ownership/capacity decisions serialize through the singleton
guard row, with time sampled after acquiring its lock. Different processes share
these decisions. Do not expose leases or worker methods as public client APIs.
The low-level `stage(context, transaction, event)` escape hatch requires a trusted
validated event and a transaction from the same database; normal producers use
`withNotifications` to bind that ownership internally.

## Bounds and retention

`OutboxOptions` defaults to capacity10,000, lease30s, five attempts and retry1s.
Capacity is 1–1,000,000; lease is 1s–1h; attempts are 1–10; retry delay is 0–1h.
Lease/retry durations must have millisecond precision. Workers use the configured
lease, while each reservation retains its own maximum attempts and retry delay.
Keep producer/worker policy consistent during deployment; there is no automatic
configuration migration. Trusted clock values must fit 1970–9998 with one hour
of headroom. A backward/system clock change is not a monotonic-time guarantee.

Capacity includes pending, leased and failed rows. Acknowledgment deletes the
reservation and releases space, while leaving audit records intact. A retry
becomes available after its saved delay; exhausted retries and expired final
leases become retained `failed` rows. Failed events are not automatically purged
or redelivered. The [administration API](#failed-event-administration) supplies
bounded metadata inspection and generation-checked requeue/discard. The application
owns authorization, repair/retention policy and failed-row/capacity monitoring. A full outbox returns `outboxFull()`
and refuses the associated account change. The optional [application CLI](#application-cli) exposes work/schema/failure
controls. There is no automatic lease heartbeat; explicit renewal and polling
are described below. The shared
guard favors simple atomic capacity/ownership behavior over a throughput claim.

See the [SQL fixture](examples/sql-account/README.md) for rollback, private fake
channel delivery, expiry/cancellation, lost-ack duplicates and independent-process
checks. No external mail is sent by that fixture.

## Explicit lease renewal

A custom worker using `claim` can call `renew(context, lease)` before expiry:

```kinmokusei
const renewed = outbox.renew(workerContext, lease)?;
// Use renewed.expires() when managing the remaining delivery budget.
```

Renewal holds the shared guard and samples time after locking. It requires the
current unexpired ID/token and returns the authoritative stored event, attempt
and deadline. Receipt-supplied payload, attempt or expiry cannot rewrite that
state. It preserves the token and attempt budget and sets the deadline to the
later of the existing deadline and renewal time plus this worker's lease duration.
It never adds a duration to the previous deadline or shortens a longer lease.
Concurrent calls at the same time converge on one deadline; a no-op is successful
also with MySQL-family affected-row settings. The returned object does not mutate
the caller's original receipt.

Expired, reassigned, deleted, pending or failed ownership returns
`outboxLeaseLost()`; renewal never resurrects it. Cancellation, corrupt stored
metadata and database errors do not count as successful extension. Original ID/
token receipts can still acknowledge/retry while the stored renewed lease is live.
Keep lease tokens private and authorize worker access independently of metadata.
No new migration, including the optional failure-administration migration, is
required. Clock changes remain subject to the trusted-clock boundary above.

Renewing a database lease does not extend an already-created delivery context.
`deliverOne` and `run` retain their fixed callback deadline and do not heartbeat.
Long-running delivery uses a custom claim/renew/ack worker with its own cooperative
execution budget; it must stop when renewal or ownership fails.

## Polling worker

```kinmokusei
import go time from "time";

outbox.run(workerContext, 200 * time.Millisecond,
  (deliveryContext: contextpkg.Context, event: SecurityEvent): Result<void> => {
    return securityNotifications.deliver(deliveryContext, event);
  })?;
```

`run(context, pollInterval, deliver)` accepts 1ms–1m and a nonnil context/callback.
It repeatedly uses `deliverOne`, waiting on a cancellable timer only when no work
is eligible. No SQL transaction stays open during idle waits or delivery. Work
committed by another connection becomes visible on later polls; canceled idle
waits return promptly without spinning or accumulating timers.

Callback, claim, retry and acknowledgment errors stop the loop and preserve their
identity; the owner/supervisor decides whether to restart. Delivery failure retains
`deliverOne`'s saved retry delay/attempt behavior. A parent cancellation is returned
as a cancellation error; application shutdown may classify that as expected.
Callbacks must honor their context, and any send before a failed ack can still be
duplicated. There is no implicit daemon, background worker or resource
ownership transfer: the application runs this method in its worker lifecycle and
owns the database, channel configuration and shutdown context.

## Failed-event administration

Fresh `sqlAccountNotificationSchema(backend)` output includes `failure_version`.
For an existing installation, apply `sqlAccountNotificationFailureSchema(backend)`
as a new numbered migration before using the administration methods. It adds an
empty-default generation column, preserving queued events and every existing
failed row. Keep historical migration SQL unchanged; do not regenerate an old
migration from the current helper. Ordinary producer/claim/retry/ack methods do
not require this extra migration and remain usable with the original schema.
Factories and inspection never install schema implicitly.

```kinmokusei
const failures = outbox.failed(operatorContext, 20)?;
// selected is one entry chosen from this snapshot by an authorized operator.
outbox.retryFailed(operatorContext, selected.id(), selected.version())?;
// Alternatively: outbox.discardFailed(operatorContext, selected.id(), selected.version())?;
```

The application validates the selection and authorizes each operator and action.
The generation is a comparison receipt, not an authorization credential. Do not expose these
methods to ordinary account clients. No HTTP endpoint is installed. An explicit CLI entrypoint can be generated as
described below.

`failed(context, limit)` accepts 1–100 and returns immutable
`SQLAccountEventFailure` metadata: `id()`, `action()`, `attempts()`, `maxAttempts()`,
`at()` and `version()`. `at()` is the original event timestamp, not a failure
occurrence time. Records are ordered by event timestamp/ID and contain no event
body, actor/subject/source references, exception or active lease token.

Inspection holds the shared guard, settles expired final attempts to failed,
and assigns a random generation to selected failures that do not have one.
This small metadata write makes pre-migration and older-worker failures safe to
administer. Repeated inspection keeps the same generation until a successful
repair/discard; concurrent inspectors share that decision. Missing schema,
malformed metadata, cancellation or nontransactional storage fails inspection
rather than returning partial or fabricated records.

`retryFailed(context, id, version)` changes only the matching failed generation
to pending, clears its receipt, resets attempts to zero and makes it available
at the post-lock server time. It preserves the event ID/snapshot, saved maximum
attempts and retry delay. The stable event ID still applies to destination-side
idempotency; requeue does not force a previously completed external side effect
to run again. A subsequent failure receives a different generation when inspected,
even if the clock/attempt counts repeat. Older receipts cannot operate on it,
including before its next inspection.

`discardFailed(context, id, version)` explicitly deletes only the matching failed
generation, releasing capacity while retaining account state and existing audit
rows. It cannot remove pending/leased work. Repeated/stale requests or concurrent
losers return `outboxFailureChanged()` for both operations; no-match is not silent
success. These operations serialize through the same guard as producers/workers.
Application policies should separately audit operator repair/discard decisions;
they are not account mutations and do not create another account notification.

## Application CLI

For an application using the SQL account adapter, declare its Kinmokusei dependency
and keep the application's `configureDatabase` / `databaseKey` setup in
`app/database.km`. Generated SQL projects already provide that database module.
Then generate the optional worker/control entrypoint with the matching dialect:

```sh
kranbelk make account-notices --backend sqlite
kranbelk account-notices:schema
kranbelk account-notices:schema --upgrade-failures
```

Supported dialects are sqlite, postgres, mysql and mariadb. Generation creates
only `app/account_notices.km`: it does not alter the manifest, providers, routes,
accounts or database. Existing files are refused unless `--force` is explicitly
selected. Add the adapter dependency using the version/local replacement matching
your application before building. Match `--backend` to the configured database.

Both schema commands print SQL without starting the database or applying changes.
The default prints the current fresh notification schema; `--upgrade-failures`
prints only the existing-installation administration upgrade. Copy the appropriate
SQL into a new application-owned migration and preserve historical migration SQL.
These commands do not install base account/audit tables or seed privileged users.

Implement `deliverAccountNotice(context, event)` in the generated file to connect
trusted destinations/channels and use `event.id()` for idempotency. The stock
handler returns a fixed configuration error, rather than silently acknowledging
an unhandled event. An empty `--once` succeeds; unconfigured nonempty delivery
uses the saved retry policy and exits with failure. Share customized producer
OutboxOptions in the entrypoint if the application changes defaults.

```sh
kranbelk account-notices:work --once
kranbelk account-notices:work --poll 200ms --shutdown-grace 10s
kranbelk account-notices:failed --limit 20
kranbelk account-notices:retry --id EVENT_ID --receipt FAILURE_GENERATION
kranbelk account-notices:discard --id EVENT_ID --receipt FAILURE_GENERATION
```

Work builds the entrypoint, then starts its binary directly; signals are forwarded
to its shutdown context. Graceful cooperative cancellation closes the database
and exits normally. A delivery error combined with cancellation remains an error;
shutdown failures and forced termination remain nonzero exits. A stopped worker's
unacknowledged lease is eligible again after expiry. The owner/supervisor controls
restart policy, external delivery idempotency and operator permissions.

`--poll` accepts 1ms–1m, `--shutdown-grace` a positive duration, and `--limit` 1–100.
IDs are canonical 26-character base32 and failure receipts 52-character base32.
The CLI validates these before invoking the compiler/entrypoint. Failure listing
prints a JSON array containing only `id`, `action`, `attempts`, `maxAttempts`,
`eventAt` and `receipt`; the receipt is `SQLAccountEventFailure.version()`, not an
active lease token. Repeated/stale retry or discard exits with failure. Administration
does not claim jobs, call the delivery handler or delete audit rows.

All commands require `export const accountNoticeControlVersion = 1;` in a regular
entrypoint source file. This is an application compatibility promise for the full
control dispatcher, not an authorization mechanism. Review/implement the protocol
before marking a handwritten or older entrypoint; a missing marker is refused
before build to keep an admin command from accidentally becoming normal work.
The CLI explicitly sets the action/once/poll/limit/ID/receipt environment for each
operation, so inherited `KRANBELK_ACCOUNT_NOTICE_*` values cannot switch its mode.
The file uses the application's database settings and the normal DB DSN environment;
no database password or worker lease token is accepted as a CLI flag or printed
by the generated control formatter. Database/operator access and safe diagnostic
logging remain deployment responsibilities. No public administrative route or
recipient policy is enabled by generating this file.
