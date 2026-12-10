# Generated application feature workflow

This example adds one shared report service to generated SQLite API, HTML and
React projects. Run a mode from the repository root:

```sh
sh scripts/test_feature_workflow.sh
sh scripts/test_feature_workflow.sh html
sh scripts/test_feature_workflow.sh react
```

The default mode is `api`. The script uses the real CLI to create the app and
its class Entities:

```sh
kranbelk new reports --module example.com/feature-workflow --database sqlite
cd reports
kranbelk make entity Report --table workflow_reports --fields 'owner_id:string:required,title:string:required,recipient:string:required'
kranbelk make entity ReportAudit --table workflow_report_audits --fields 'report_id:uint64:required,title:string:unique'
kranbelk make request CreateReport --fields 'title:string'
```

It copies [workflow.km.in](workflow.km.in) to `app/workflow.km`,
[report_submissions.km.in](report_submissions.km.in) to `app/report_submissions.km`, and
[feature_test.km.in](feature_test.km.in) to `tests/workflow.km`, resolves local
dependencies, checks the sources, builds and runs the test. A private temporary
SQLite database supplies the schema and is removed after pool shutdown. The
script rejects private fixture values and SQL traces in process output. API/HTML
modes open no listener. React also installs frontend dependencies, builds the real
TypeScript/Vite assets and starts loopback servers for its persistence test.
No mode requires an external mail server or queue.

## Request, persistence and delivery

`configureProviders` keeps the generated database lifecycle, HTTP policies,
logging and health route. `configureWorkflow` registers scoped Entity repositories,
`ReportService` and `POST /api/reports`. Its verifier, queue, event dispatcher and
clock are explicit arguments; only the test entrypoint installs fake authentication.

The request body is `{"title":"Monthly report"}`. Authentication and permission
checks run first. Strict JSON rejects unknown fields and trailing values. The
generated request adapter constructs checked text; the application rules trim
the title and require 1–80 Unicode code points and at most 256 bytes. A route body limit permits at most 4096 bytes.
The service derives the owner and recipient from the trusted principal. Clients
cannot choose another owner or mail recipient through JSON.

The service saves two class Entities inside `database.transaction`. Injected
repositories automatically share the transaction, without native SQL or a
transaction argument in business code. The audit's unique title is a deliberately
global example invariant. A duplicate fails the audit insert **after** a new
report and commit hook have been staged. Tests verify that rollback leaves
neither a new row nor an event/job.

After commit, the hook dispatches `ReportCreated` and enqueues a notification.
An event listener on a separate SQL connection verifies that the row is already
visible. Success returns `201` with the ID and `delivery: "queued"`. Mail is
delivered later by a worker with its own context. Tests check separate Alice/Bob
recipients, bounded retry after one transport failure and no terminal failed job.

An enqueue failure after commit returns `202`, the saved ID and
`delivery: "pending"`. Persistence succeeded; delivery needs reconciliation.
This does not promise eventual delivery: the queue is in memory, an event may
already have been delivered, and this example has no durable retry record or
automatic POST idempotency for a bearer API request without a key.
Keyed API requests and HTML/React submissions use durable receipts, as described below. Do not retry creation to repair delivery. Use the
[transactional Outbox](../../OUTBOX.md) and idempotent consumers when delivery
must survive process loss.

The scheduler uses `FakeClock.now`. Advancing one hour and calling `runDue`
enqueues a reminder, delivered in a separate worker step. This clock controls
scheduler due times; the worker's short retry delay uses real time.

## Bearer API submission keys

The bearer example preserves its existing keyless `POST /api/reports` behavior.
To enable durable deduplication, send exactly one valid `Idempotency-Key` header.
An explicitly empty, repeated or malformed value returns 400; it never silently
falls back to keyless creation. Apply the base receipt schema and
[retention migration](report_submissions_retention.sql) through versioned migrations
when adopting the keyed path. [Migration guide](../../MIGRATIONS.md)
All three test modes now install this schema.

With a key, `ReportService.createOnce` returns 201/queued or 202/pending for a
new save and 200/unknown for a matching committed replay. A different normalized
title for the same principal/key returns fixed 409. Failed transactions leave
no claim, and a replay does not dispatch another event or enqueue another job.
`GET /api/report-submissions/:key` returns the saved ID and unknown delivery
status. Its authentication and create permission checks still run; missing and
other-owner keys return 404. Registered bearer routes use `Cache-Control: no-store` on success and failure.

This bearer example keeps its original numeric JSON ID representation; the React
cookie API uses decimal string IDs. The new bearer lookup returns `{id, delivery}`
without echoing the title or recipient. The legacy keyless path has no receipt
and cannot be recovered or deduplicated by inventing a key afterward. Do not
change an intent's key to repair an ambiguous save or notification failure.
Cookie-authenticated JSON requires CSRF too; use the React module's policy when
adapting this example to cookies.

## Adapting the example

Supply a production verifier and delivery adapters through application providers,
and manage schema changes with [versioned migrations](../../MIGRATIONS.md).
Keep the test verifier and `actingAs` in test entrypoints. Cookie authentication
also needs an application [CSRF policy](../../CSRF.md). Account management,
durable delivery and authorization rules remain explicit application choices.

The HTML and React variants below share the same service and repositories.
Broader application examples remain roadmap work. See
[testing](../../TESTING.md) and [scoped transactions](../../ORM.md) for the
individual contracts.

## HTML forms and owned receipts

The HTML mode generates the same SQLite Entities and shared service, using the
HTML preset and a URL-encoded request:

```sh
kranbelk new reports --module example.com/feature-workflow --preset html --database sqlite
cd reports
# Generate the same Report, ReportAudit and CreateReport request shown above.
kranbelk make request CreateReportForm --source form --fields 'title:string,submissionKey:string'
```

The runner installs [report_forms.km.in](report_forms.km.in) as
`app/report_forms.km`, [report_form.html](report_form.html) and
[report_receipt.html](report_receipt.html) and [report_conflict.html](report_conflict.html)
under `resources/views/pages`, and
[html_test.km.in](html_test.km.in) as its test entrypoint. The existing layout,
security policies, logging and JSON health come from the generated HTML app.
The test configures it before kernel startup:

```km
configureProviders(kernel)?;
configureReportServices(kernel, jobs.adapter(), events.dispatcher(), clock.now)?;
configureReportForms(kernel, verify, sessions, flash)?;
```

`configureReportServices` registers the scoped repositories and `ReportService`.
`configureWorkflow` connects them to the bearer-style JSON example;
`configureReportForms` connects them to cookie-authenticated form routes. The
HTML test installs the services and form routes, with every write passing form
CSRF. Mixed cookie-authenticated JSON APIs need an explicit CSRF policy too.

The form verifier supplies one trusted `WorkflowUser`. Authorization checks its
create permission and matches its subject against the current session. The
session provides CSRF/flash state and is not a second authentication principal.
The module uses the same receipt schema and retention migration as the React
variant, applied after the report schema through versioned migrations.

`GET /reports/new` generates a random operation key and redirects with 303 to
`/reports/new?submission=KEY`, so the browser has a recovery URL **before** the
POST. That URL renders the form with a hidden `submissionKey` and CSRF token;
its named action contains the same key. The generated form adapter reads the
key from the body only. Exactly one URL key must match exactly one body field;
missing, malformed, duplicated, mismatched or query-only keys are rejected with
400. The operation key does not replace CSRF, and a committed replay still
requires the current session's valid CSRF token.

The form normalizes/validates the title with the shared functions, constructs
`CreateReportRequest` and calls `ReportService.createOnce`. Invalid title feedback
is bounded, escaped and consumed once. It is keyed by both session and operation
key, so validation feedback in one tab does not consume another tab's input.
The 303 validation redirect preserves the pending key; no receipt is saved yet.
The flash adapter's capacity/error contract continues to apply.

A committed save redirects with 303 to `/reports/:id`. A matching POST replay
redirects to the same saved ID without new rows, hooks or delivery notices.
Changing a valid title while reusing a committed key returns a fixed 409 page,
with named links to the saved result or a new form. The error page does not echo
the conflicting input. An audit-insert failure under a fresh key still rolls
back the report, claim and staged hook; the rolled-back key can then be reused.

Reloading `/reports/new?submission=KEY` performs an owner-scoped lookup. If a
receipt exists it redirects to the saved report without creating or accessing
form flash. If no receipt is visible it renders that pending form with the same
key. Another owner's key has the same behavior as an absent key and never
reveals that owner's saved ID/title. This is different from the JSON lookup's
404 contract. A missing receipt is not proof that an in-flight save cannot still
commit; keep the same key/details for that intent. `/reports/:id` still returns
404 for missing and other-owner reports and generic 500 for database errors.

The receipt escapes its saved title and consumes an optional one-shot initial
queued/pending notice. Reloading it is a GET. Replay does not recreate a notice
or imply that delivery succeeded; an earlier unconsumed initial notice may still
be present. After commit, optional flash errors fall back to the saved receipt
and an unavailable-status message. Recovery GETs and committed replays also
survive a flash outage. Before saving, validation-flash failures still abort.

Durable receipts prevent repeated report creation while retained. The queue and
flash are in memory; they cannot guarantee eventual or exactly-once mail. Use
the [Outbox](../../OUTBOX.md), durable delivery status and an application receipt
retention policy where required. Do not create a new intent to repair delivery.

The HTML test covers guest/reader/mismatched-session denial, cross-session CSRF
even on replay, key transport ambiguity, input/body limits, same-session tab and
cross-session feedback isolation, escaped receipts, replay/GET recovery, fixed
409 conflicts, rollback/key reuse, queue/flash errors, database outage and logout.
It checks complete receipt/report/audit counts and event/job totals, plus
worker-owned delivery to Alice/Bob recipients and omission of private values/SQL.

Session issuance routes under `/_test` exist only in the test entrypoint. They
replace a real login flow for this test and must not be copied into an application.
The test alone selects insecure cookies for its in-process HTTP client; real
applications retain Secure defaults and supply their own account verifier,
session/flash stores and delivery adapters. The example modules do not alter the
generated production entrypoint automatically. This verifies generated-app
HTTP behavior in process, without a listener, real mail or browser automation.

## React reports and cookie-authenticated JSON

React mode generates a SQLite app with `--preset react`, the same two Entities
and `CreateReport` request. The runner copies [react_api.km.in](react_api.km.in)
to `app/react_reports.km`, the files in [react](react/) over `frontend/src`, and
[react_test.km.in](react_test.km.in) to `tests/workflow.km`. The original frontend
entrypoint and Vite configuration remain in use. It runs `npm install`, the
production TypeScript/Vite build, isolated client tests, generated HTTP
scenarios and a separate multi-process persistence test. Asset delivery is enabled with `KRANBELK_FRONTEND_DIR=frontend/dist`.

The generated production entrypoint is not rewritten. To adopt the modules,
install the browser CSP **before registering any frontend routes**, then supply
application-owned account verification, session storage and delivery adapters:

```km
configureReportBrowserPolicy(app)?;
configureProviders(kernel)?;
configureReportServices(kernel, jobs, events, clock)?;
configureReactReports(kernel, verify, sessions)?;
```

Here `jobs` is a `JobQueue`, `events` an `EventDispatcher`, `clock` a callback
returning the current time, `verify` resolves one trusted `WorkflowUser`, and
`sessions` is a `SessionManager`. Start the configured kernel using the generated
application lifecycle. Use `configureReactReports` instead of the bearer-style
`configureWorkflow`: they register the same creation path. The React module
matches the principal's subject to the session and checks create permission;
the session is not a second authentication principal. The root document/assets
share a CSP that permits same-origin connections and forms. JSON routes use
`Cache-Control: no-store` and the 4096-byte body limit.

`GET /api/session` returns the current session's CSRF token after authentication
and authorization. The client keeps it in memory and sends it as `X-CSRF-Token`
on `POST /api/reports`, with same-origin credentials and an `Idempotency-Key`
header. The JSON body contains only `title`;
owner and recipient still come from the trusted principal. The generated JSON
adapter and shared application rules reject malformed or invalid input before
calling the same transaction-owning service used by API and HTML.

Successful creation returns `{id, title, delivery}` with status 201/`queued` or
202/`pending`. **React API IDs are decimal strings**, so a uint64 ID never passes
through JavaScript's floating-point number representation. The client validates
response shapes and ID ranges, preserves strings and renders titles as escaped
JSX text. It displays fixed errors rather than backend exception details.

### Durable submission keys

`ReportService.createOnce` uses the shared `runIdempotent<uint64>` coordinator.
`ReportSubmissions.adapter(clock)` supplies claim, typed result loading and
completion. The generated `Database` supplies the transaction boundary.
[Typed idempotent operations](../../IDEMPOTENCY.md)

Apply the receipt schema through a versioned migration after creating the report
table. Use the schema that matches the generated app's database option.
[Migrations](../../MIGRATIONS.md)

| Database | Receipt schema | Report ID referenced by the schema |
| --- | --- | --- |
| SQLite | [report_submissions.sql](report_submissions.sql) | `INTEGER` |
| PostgreSQL | [report_submissions.postgres.sql](report_submissions.postgres.sql) | `BIGINT` |
| MariaDB / MySQL | [report_submissions.mysql.sql](report_submissions.mysql.sql) | `BIGINT UNSIGNED` |

After the base receipt schema, apply [report_submissions_retention.sql](report_submissions_retention.sql)
as a separate versioned migration. It adds a nullable millisecond completion
time and its index. Existing rows retain a NULL time and remain available for
replay and lookup. New saves record completion time from the service's clock
inside the Entity transaction. MySQL-family migration URLs use
`multiStatements=true` for this two-statement migration.

The service resolves the dialect from the configured GORM connection. The test
runner copies the corresponding schema to `resources/sql`. Keyed bearer API
requests and all HTML/React submissions use `createOnce`. Keyless bearer
requests use `ReportService.create`.

JSON submissions use one `Idempotency-Key` header containing 16–64 ASCII letters, digits,
underscores or hyphens. The React page generates a fresh random UUID for each intended
submission. The HTML form instead receives a server-generated random key and
sends it in its checked body field and pending URL. Keep that key for transport retries of the same intent. It is scoped
to the trusted principal's subject and this report-creation operation; it is not
an authentication or CSRF credential. Authentication, authorization and CSRF still
run before a replay can return data.

`workflow_report_submissions` has a composite primary key `(owner_id, operation_key)`.
Its saved title is the canonical payload: normalized, validated `title` is the
only client input. Consequently `"  Report  "` and `"Report"` are the same input;
a different normalized title with the same owner/key returns a fixed 409 response.
The owner and original recipient continue to come from the trusted principal.

The submission claim is the first database statement in `database.transaction`.
SQLite and PostgreSQL use `INSERT ... ON CONFLICT(owner_id, operation_key) DO NOTHING`.
SQLite acquires its writer lock on the insert. PostgreSQL at its default Read
Committed isolation level reads a committed winning receipt in the next statement.
[SQLite UPSERT](https://www.sqlite.org/lang_upsert.html) · [SQLite transactions](https://www.sqlite.org/lang_transaction.html) · [PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html)

MariaDB and MySQL use InnoDB and `INSERT ... ON DUPLICATE KEY UPDATE` to lock the
matching row. A locking read checks the token written by this attempt. That
identifies a fresh claim even with `clientFoundRows=true`. Completion stores the
report ID and clears the token in one update. The composite key uses binary
columns so case differences in the owner or operation key remain distinct. The
schema allows owner subjects up to 1024 bytes. PostgreSQL uses the `C` collation
for both key columns.
[MariaDB duplicate-key updates](https://mariadb.com/docs/server/reference/sql-statements/data-manipulation/inserting-loading-data/insert-on-duplicate-key-update) · [MySQL duplicate-key updates](https://dev.mysql.com/doc/refman/8.4/en/insert-on-duplicate.html)

The repository uses the connection scoped to the Entity transaction. A lock,
serialization or storage failure follows the transaction error path, leaving the
client free to check the receipt with its existing key.

A new claim saves Report and ReportAudit, records the report ID and commits all
three rows together. Any failure rolls back the claim and Entity writes and
discards hooks. A rolled-back key can be used again. A committed matching claim
returns its ID without another Entity save, event dispatch or enqueue:

| Result | HTTP status | Delivery |
| --- | --- | --- |
| New save, enqueue succeeded | 201 | `queued` |
| New save, post-commit delivery failed | 202 | `pending` |
| Matching committed submission replay | 200 | `unknown` |
| Same owner/key, different canonical input | 409 | No creation |

`GET /api/report-submissions/:key` returns an authenticated, owner-scoped
receipt: React returns `{id, title, delivery: "unknown"}`, while the bearer API
returns `{id, delivery: "unknown"}`. Missing and other-owner keys both
return 404. The receipt is an immutable creation result, not a delivery log or
the current editable report. A replay does not repeat notification delivery.

### Receipt retention

The application chooses the retry window and invokes `pruneReportSubmissionsBefore`
from a maintenance job or command. Pass the SQL database, its dialect, a context,
a cutoff and a batch limit from 1 to 1000. The cutoff comparison is strictly
`completed_at_ms < cutoff.UnixMilli()`. Rows at the cutoff and rows with an unknown
completion time remain eligible for replay.

```km
const removed = pruneReportSubmissionsBefore(database, dialect, context,
  clock.now().Add(-7 * 24 * time.Hour), 100)?;
```

Here `database` is the configured `SQLDatabase`, `dialect` is its `SQLDialect`,
`context` belongs to the job/command and `clock` is the application clock.
The seven-day window is an example. Schedule the call at the cadence appropriate
for the application's retry window and storage budget. Each call returns its
actual deletion count. The batch limit bounds the rows deleted by one statement.

The oldest complete receipts are selected first, with owner and key breaking
ties. MariaDB/MySQL use an ordered, limited DELETE. PostgreSQL/SQLite select a
bounded set and match each receipt's owner, key, report ID and completion time
when deleting. Concurrent batches can overlap and return fewer rows. A later
batch can continue the cleanup.

Pruning removes receipt rows. The original reports and audit records remain
available, and the maintenance operation adds zero events or jobs. After deletion,
a lookup for that key returns 404 and the same owner/key can identify a new
intent. Application validation and business constraints apply to that new save.
The duplicate-prevention guarantee lasts for the receipt's retention period.

Existing receipts with NULL completion times are retained. An application can
backfill a trusted historical time through its own migration before including
those rows in timed cleanup. The migration and pruning paths are exercised with
an old report/audit/receipt written before the new column is added.

### Recovering an unknown save result

The page has loading, ready, saving, checking, saved and blocked states. A
synchronous in-flight guard prevents two submits before React rerenders. Before
the POST, it stores the random key in `?submission=KEY`; neither the title nor
the session/CSRF token goes in that URL. The request sends the same key header
if the browser replays it. The application implements no POST retry loop.

A validation error preserves the title, clears the unused key from the URL and
allows another submission. Other errors block another submit. A lost response,
server error or malformed success response says that the result is unknown.
**Check save result** performs only the owner-scoped GET. Reloading the pending
URL also looks up that key without issuing a POST. A 404 means no committed
receipt is visible yet, not proof that an in-flight request cannot still commit;
check again before creating a new intent.

After a confirmed save or successful lookup, the page changes the URL to
`?report=ID`. Reloading that owner-checked receipt is a GET and creates no row.
Missing and other-owner reports both return 404. Reloads, lookups and POST
replays deliberately report `delivery: "unknown"`: queued/pending is an initial
submission result, not proof that mail arrived.

The real-browser fault test drops every POST response for one key, including
Chrome's transport replays. One report/receipt and one set of hooks remain. The
page blocks resubmission, recovers by GET and can reload the pending URL without
creating again. This does not rely on the separate audit title uniqueness rule.
The memory queue can still lose jobs on process exit, and a crash between commit
and the hook can leave no delivery attempt. Use an [Outbox](../../OUTBOX.md) and
durable delivery status where required. Creation deduplication does not promise
exactly-once mail delivery; do not create another report to repair notifications.

### Running the real-browser test

With Chrome and a Node runtime providing global `fetch` and `WebSocket`:

```sh
KRANBELK_BROWSER=1 sh scripts/test_feature_workflow.sh react
```

`KRANBELK_CHROME` selects the Chrome executable (default `google-chrome`). To
retain desktop and mobile screenshots, set `KRANBELK_BROWSER_ARTIFACTS` to an
output directory. Otherwise screenshots are removed with the temporary fixture.
The browser runner uses its own Chrome profile and a loopback-only server; no
existing browser session or account is used.

The browser test logs into a fixture session, saves an HTML-like title as text,
checks duplicate-submit prevention and 390px layout, reloads a saved receipt,
checks validation and post-commit queue failure, and runs the notification worker.
A loopback proxy then drops responses **after** backend commit, including
transport replays. Separate database/event/queue counts verify one creation;
application fetch and wire POST counts are tracked separately. The test blocks
another submit, checks the result by GET and reloads the pending-key URL without
another POST. It also checks other-owner denial, logout and the HttpOnly cookie.
Client tests cover full-range uint64 strings, key/ID syntax and token validation,
200 replay, 409 conflict and malformed/error responses. Generated HTTP tests
cover CSRF, input limits, key requirements, replay/conflict, rollback, ownership
and worker recipients. Process logs are scanned for private values and SQL.

The React persistence test starts two independent app processes with one database.
Ten concurrent matching requests produce one 201 and nine 200 receipts with the
same ID. Mismatched concurrent payloads produce one 201 and one 409. The test
checks key validation, case-distinct owners and keys, Unicode titles, rollback,
key reuse and post-commit queue failure. After stopping both processes, a fresh
app process returns the original ID on replay and lookup. Its in-memory event
and queue histories stay empty.

### Running the persistence test with a server database

Set the DSN for an empty disposable database and choose the corresponding backend.
Each command creates the three example tables and runs the same HTTP persistence
scenarios used with SQLite. The server-database test uses Node for HTTP requests.

```sh
KRANBELK_SQL_DSN="$POSTGRES_TEST_DSN" sh scripts/test_feature_workflow.sh react postgres
KRANBELK_SQL_DSN="$MARIADB_TEST_DSN" sh scripts/test_feature_workflow.sh react mariadb
KRANBELK_SQL_DSN="$MYSQL_TEST_DSN" sh scripts/test_feature_workflow.sh react mysql
```

Use `parseTime=true` in MySQL-family DSNs. The MariaDB and MySQL tests also ran
with `clientFoundRows=true` to cover replay under that connection setting.

The same test also migrates a pre-existing receipt, checks the exclusive cutoff,
rejects invalid batch limits, and runs two pruning processes alongside a new save.
It verifies bounded deletion, preservation of the legacy and newer receipts,
unchanged report/audit counts, and reuse of a deleted key as a new intent.

All `/_test` login/logout, queue-failure, worker-drain and state routes exist
in the test entrypoint. The persistence runner supplies the disposable database
and the browser runner supplies the proxy response-loss control. Production
applications supply their own login flow, Secure cookie policy and session store.
The test fixtures use fake mail.

The standard suite includes React workflow mode when `KRANBELK_FRONTEND=1`;
the real-browser stage additionally requires `KRANBELK_BROWSER=1`. API and HTML
modes continue to run without Node or Chrome.
