# Events

`EventDispatcher` delivers typed events synchronously to listeners in
registration order. Create a dispatcher as an application-owned singleton,
register listeners during startup, and close it during provider shutdown.

```km
const events = createEventDispatcher();
const created = EventKey<NoteCreated> { name: "notes.created" };
events.on<NoteCreated>(created,
  (context: contextpkg.Context, note: NoteCreated): Result<void> => {
    return sendAuditRecord(context, note.id);
  })?;
events.dispatch<NoteCreated>(requestContext, created, NoteCreated { id: 42 })?;
```

The event name starts with an ASCII letter and may contain letters, digits,
`_`, `.`, and `-` (maximum 128 characters). The first registration fixes the
payload type for that name; using the same name with another type is an error.
Payloads and contexts must not be nil. Dispatching an event with no listeners
succeeds.

Listener registration accepts `EventListenerCallback<T> | null`. A missing
listener returns a Result error before its name or payload type is registered.
A corrected listener can therefore use the same name, including a different
payload type from the rejected attempt. Missing later listeners do not change
existing registrations or delivery order. Invoked listeners still receive a
required context/payload and preserve native T contracts. Name validation keeps
priority over missing-listener validation; closure/type-mismatch handling is
unchanged after a valid listener is supplied.

Dispatch copies the current listener list, then invokes each listener without
holding the registration lock. A listener registered during dispatch runs on
the next dispatch. The first listener error stops delivery and propagates to
the caller; completed listeners are not rolled back. Cancellation is checked
before and after delivery and between listeners. Registration and dispatch are
safe to use concurrently. Closing prevents new registrations and dispatches;
already started dispatches use their captured listener list.

For SQL writes, `SQLDatabase.withTransactionEvents` gives the callback a
`SQLAfterCommitEvents` scope. Queue events with `afterCommit.dispatch` while
using the supplied transaction. Listeners run in queue order only after the
commit succeeds:

```km
database.withTransactionEvents(requestContext, nil,
  (transaction: *sql.Tx, afterCommit: SQLAfterCommitEvents): Result<void> => {
    const [_, insertError] = transaction.ExecContext(requestContext,
      "INSERT INTO notes (id) VALUES (?)", note.id);
    if (insertError != nil) { return fail(insertError); }
    afterCommit.dispatch<NoteCreated>(events, created, note)?;
    return ok();
  })?;
```

A callback error, cancellation before commit, panic, or failed commit discards
all queued events. An invalid event name, nil payload, or nil dispatcher is
rejected when queued. The scope closes when the transaction ends; retaining it
for later dispatch is an error. `EventDispatcher.dispatch` still delivers
immediately, including inside a transaction, so use the deferred scope for
events that describe committed data.

`SQLAfterCommitEvents.dispatch` explicitly accepts `EventDispatcher | null`
for validation and rejects a missing dispatcher before reserving an event.
`executeTransaction` likewise accepts a missing database or
`SQLTransactionEventsCallback` for Result-based rejection before marking the
scope used. These configuration errors preserve already queued events/jobs and
leave the scope available for a corrected execution; they do not deliver anything
or begin a transaction. Once a valid execution starts, the scope is single-use:
successful commit delivers once, while callback/commit failure, cancellation or
panic discards pending effects. A rejected configuration call on a completed
scope does not reopen it.

If a listener fails after commit, the method returns an error for which
`afterCommitDeliveryFailed(err)` is true. The older
`afterCommitEventDeliveryFailed(err)` remains an alias. The original listener error is
also preserved for `errors.Is`. At that point the database change is already
committed; do not retry the write blindly. Delivery uses the supplied context,
so a cancellation after commit can also prevent delivery. Queued payloads are
captured as Go values; copy mutable referenced data before queuing if needed.

The same scope can stage `enqueueJob(queue, job)` after a SQL commit. The
[queue guide](QUEUE.md) describes a save-and-notify example and its failure
contract. Events and memory queues remain in process; use a transactional
outbox when delivery must survive a process crash. The optional
[SQLite job outbox](OUTBOX.md) stages a job inside the original SQL transaction
and supplies leased delivery, with explicit at-least-once retry semantics.

For isolated listener tests, `createFakeEventDispatcher()` supplies a normal
`EventDispatcher` through `dispatcher()`. Call `watch<T>(key)` before dispatch,
then `received<T>(key)` to inspect a copy of the recorded payload list.
`failNext<T>(key, error)` makes that watched listener return the error once;
the event is still recorded. Each fake owns its dispatcher and records, and
`close()` rejects further use. Pass `fake.dispatcher()` to application code or
to `SQLAfterCommitEvents.dispatch` to check that rollback emits nothing and a
successful commit emits the expected event. This fake records only keys that
were explicitly watched.

Run `keika run examples/events/main.km` for a small executable example.
