# Portable SQL job outbox example

`SQLJobOutbox` persists business changes and jobs in one transaction, then claims,
delivers and acknowledges outside the producer transaction. See the
[API and ownership contract](../../OUTBOX.md#portable-sql-job-outbox).

```sh
KRANBELK_RACE=1 sh scripts/test_sql_outbox.sh
```

The default uses a private temporary SQLite database. Server backends require an
explicitly disposable `kranbelk_test` database via `KRANBELK_SQL_DSN`:

```sh
KRANBELK_RACE=1 sh scripts/test_sql_outbox.sh postgres
KRANBELK_RACE=1 sh scripts/test_sql_outbox.sh mysql
KRANBELK_RACE=1 sh scripts/test_sql_outbox.sh mariadb
```

The fixture creates/drops only its named outbox tables and a business test table.
Use a dedicated test database with no concurrent fixture using those names. It
also temporarily changes its job table's storage engine on MySQL/MariaDB to
verify InnoDB refusal. Never run it against production. The script does not
create or destroy the server database itself. Pass `check` as the second argument
for isolated source checking without connecting.

Scenarios cover business/job rollback, exact binary payload and source snapshots,
configuration conflicts, shared capacity, owner-token fencing, exact expiry,
renewal without shortening, durable retries, exhausted/crashed attempts,
metadata-only failures, generation-bound replay and disposal, cancellation,
polling and nanosecond time boundaries. SQLite triggers suppress mutations to
check rollback and acknowledgment failure. A blocked producer samples time after
obtaining the guard. MySQL/MariaDB also stage from an old REPEATABLE READ snapshot
after another producer has filled capacity.

Sixteen independent producer processes compete for capacity five (five inserts,
eleven full errors). A fresh process checks committed rows and the capacity
counter. Sixteen independent worker processes deliver the five distinct IDs and
acknowledge them, then another process checks the table/counter are empty.
No destination network service is needed. Real application consumers must make
side effects idempotent by stable job ID and honor their execution context.

For a configured application, [portable CLI generation](../../OUTBOX.md#portable-outbox-cli)
adds `app/outbox.km` with the existing worker/schema/administration commands and
generation-checked `outbox:discard`. CLI integration is exercised separately by
`sh scripts/test_outbox_cli.sh`, including the original SQLite and account-notice
entrypoints. The SQL adapter fixture above remains independent of those commands.

The same fixture now exercises [opt-in automatic renewal](../../OUTBOX.md#automatic-sql-lease-renewal):
delivery longer than its original lease, competing claims, unchanged attempt/token,
handler retry, maximum duration, caller cancellation before/during delivery,
foreign ownership and a guard lock that blocks renewal past expiry. SQLite also
injects a real SQL failure into renewal. The application executable itself is
race-instrumented when KRANBELK_RACE=1. Existing sixteen-process capacity/delivery
checks remain in the suite; those processes use the ordinary fixed-lease API.

New portable entrypoints accept `outbox:work --heartbeat auto --job-timeout 15m`
(or an explicit interval). See [CLI heartbeat configuration](../../OUTBOX.md#heartbeat-options-for-the-cli).
The CLI fixture tests long delivery with a one-second lease, explicit/default
options, timeout/recovery, inherited environment isolation, stale capability
rejection before build and cooperative signal shutdown.

[Optional drain](../../OUTBOX.md#draining-an-active-sql-delivery-on-shutdown)
uses `runDraining` / `deliverOneDraining`, or the generated
CLI's `--heartbeat auto --drain`. Native tests cover canceling before acceptance,
completion past the original lease, stopping before the next job, preserved
context values, independent failures, timeout, ownership loss and parent
deadlines. CLI tests cover continuous/once completion and forced-stop recovery.
