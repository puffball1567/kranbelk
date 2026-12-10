# Feature testing with fakes

Use the normal queue, mail, and notification adapters with isolated fakes in a
feature test. The framework does not replace global services: inject each fake's
`adapter()` into the application components being tested. No external mail or
queue service is needed.

## Typed idempotent operations

The [native fixture](tests/fixtures/idempotency.km) checks and runs
`runIdempotent<T>` with class and struct results. It verifies matching replay,
an independent class snapshot, input conflict and a zero-valued struct field:

```sh
keika check tests/fixtures/idempotency.km
keika run tests/fixtures/idempotency.km
```

Both commands are included in the standard suite. `sh scripts/test_core.sh`
also covers coordinator validation, scalar zero results, nil references,
store/work failures and transaction failure contracts. Use
`KRANBELK_RACE=1 sh scripts/test_core.sh` for race verification. The report
workflow exercises the actual SQL store and managed transaction together,
including two-process replay and restart. See the [API contract](IDEMPOTENCY.md)
and [server database commands](examples/feature-workflow/README.md#running-the-persistence-test-with-a-server-database).

## Authenticated requests

Install `createTestAuthenticator<T>(key)` as the verifier in a test application,
then select a typed principal on each `TestClient`:

```kinmokusei
class User { constructor(public name: bstring) {} }

const userKey = PrincipalKey<User> { name: "user" };
const app = createApplication();
const api = app.group("/api");
const testVerify = createTestAuthenticator<User>(userKey)?;
const verify = createAuthenticationCallback<User>(testVerify);
api.authenticate<User>(userKey, AuthenticationOptions { challenge: "Test" }, verify)?;
api.getResult("/profile", (context: Context): Result<void> => {
  const user = context.principal<User>(userKey)?;
  context.json(200, { name: user.name });
  return ok();
});

const alice = app.testClient().actingAs<User>(userKey, new User("Alice"))?;
const allowed = alice.get("/api/profile")?; // 200
const guest = app.testClient().get("/api/profile")?; // 401
const cleared = alice.asGuest().get("/api/profile")?; // 401
```

`User` is an application-owned type declared outside the test. Import `PrincipalKey`, `Context`,
`AuthenticationOptions`, `createApplication`, `createAuthenticationCallback`, and
`createTestAuthenticator` from
`kranbelk`, and wrap the calls in a Result-returning test function.
`createTestAuthenticator` returns a callback accepting `Context | null`, so direct
missing-context calls can return an error. `createAuthenticationCallback` adapts
that callback to the required request context of authentication middleware.

Use the ordinary `authorize` / `authorizeAbility` middleware to assert a 403 for
an authenticated principal lacking permission. Request-scoped services continue
to resolve the normal authenticated principal through `principalFromContext`.

`actingAs` validates the key and rejects nil principals before changing selection;
zero scalar principals are accepted. A client selects one name/type/principal at
a time, and the name and type must match the installed verifier. Mismatches are
configuration errors, not guest authentication. Both helpers return the same
client. `asGuest` clears only this synthetic identity; it preserves cookies, host,
and IP settings, and does not log out a real cookie session or remove credentials.

Each request captures the selected identity independently. Changing selection
does not alter an already started request or another client. Concurrent requests
and identity selection are supported; configure host/IP before concurrent use.
Principal objects remain caller-owned and are not deep-copied: use separate or
immutable fixtures when sharing them across requests.

Only `TestClient` adds the private, short-lived in-process request reference.
It is released after the response, including errors and recovered panics. The
test verifier reads no Authorization, Cookie, query, or test headers; real HTTP
requests remain guests even if the callback is installed. `actingAs` neither
replaces a real verifier nor publishes a principal without authentication
middleware. Authentication, authorization, body/host/CSRF middleware and service
scopes retain their normal behavior. No environment option or generated
production configuration enables this helper automatically.

This tests application behavior with a selected identity. Use the real adapters
to test password verification, login, session issuance/revocation, CSRF and MFA
flows; selecting a test principal does not establish those properties.

## Checking recorded work

| Fake | Exact matching count | No recorded work |
| --- | --- | --- |
| `FakeJobQueue` | `assertEnqueued((job: Job): boolean => { ... }, expected)` | `assertNothingEnqueued()` |
| `FakeMailTransport` | `assertSent((message: MailMessage): boolean => { ... }, expected)` | `assertNothingSent()` |
| `FakeNotificationChannel` | `assertSent((notification: Notification): boolean => { ... }, expected)` | `assertNothingSent()` |

All assertions return `Result<void>`, so a test can propagate a mismatch with `?`:

```kinmokusei
jobs.assertEnqueued((job: Job): boolean => {
  return job.name == "reports.generate" && job.payload == "42";
}, 1)?;
mail.assertSent((message: MailMessage): boolean => {
  return len(message.to) == 1 && message.to[0] == "alice@example.test"
    && message.subject == "Report ready";
}, 1)?;
audit.assertNothingSent()?;
```

`expected` is an exact count of matching history entries, including zero.
Nonmatching entries do not make an assertion fail. Use an always-true matcher
to check the total number, or the no-work method for a total of zero. A mail
message with multiple recipients counts as one message; the matcher decides
which recipient/body/attachment conditions matter. A nil matcher or negative
count returns an error without evaluating history. Mismatches report only the
kind of work and expected/actual counts, without dumping recorded recipients,
message bodies, attachments, job payloads, or matcher source.

Queue history records accepted enqueues, including jobs already taken by a
worker. Mail/notification history records successful fake sends. Invalid input,
injected failures, and rejected enqueue attempts are absent. An assertion does
not consume a pending `failNext` error, dequeue work, execute a worker, or send
anything itself. A successful assertion describes the fake's history; it does
not prove delivery through a production transport.

Each assertion takes one independent snapshot before calling its matcher.
Matchers run synchronously outside the fake's lock. Changing an entry cannot
change stored history; accessing the same fake from a matcher does not deadlock.
New work appended while matching is excluded from that snapshot. Matcher panics
propagate to the caller. Prefer side-effect-free matchers and use the existing
`enqueued()`, `messages()`, or `notifications()` snapshots for custom diagnostics.
Application-owned matcher errors/logs remain the application's responsibility.

Concurrent writers and assertions are supported, but assertions neither wait nor
retry. Join work before asserting its final count. Fakes are isolated per
instance. Their existing `close()` methods clear history, so assert before
cleanup; no-work assertions after close observe an empty history.

## HTTP, worker, and time in one test

The [generated SQLite API tutorial](examples/feature-workflow/README.md) combines
the standard providers, strict typed input, scoped Entity repositories, two-row
transaction rollback, after-commit events/queue, mail retry and fake-clock tasks.
It checks both rollback with discarded hooks and committed-but-pending delivery,
using a private database, separate inspection pool and no external services.
Run `sh scripts/test_feature_workflow.sh`; it also runs in the standard suite.
The bearer mode now checks optional `Idempotency-Key` replay and owner-scoped
result lookup alongside its unchanged keyless creation flow. Invalid keys do
not fall back, conflicts return 409, and failed transactions leave no receipt.
The [HTML mode](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
uses `sh scripts/test_feature_workflow.sh html` to exercise cookie sessions,
form CSRF/flash, pending-key URLs, checked hidden keys, the shared service,
replay-safe redirects, owner-protected recovery and fixed 409 conflict pages.
It also tests same-session tab feedback isolation, complete receipt/Entity row
counts, rollback/key reuse and post-commit queue/flash failures. Session issuance
is confined to that test entrypoint; the production modules accept an
application-owned verifier. Both modes use in-process HTTP.

The [React mode](examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json)
uses `sh scripts/test_feature_workflow.sh react` to build the actual frontend,
test its API client and run cookie-authenticated JSON/CSRF scenarios through
the same service. An always-run persistence test uses two independent processes
with one private SQLite database, verifies concurrent deduplication, owner/key
scope, input conflict, rollback/key reuse and replay after process restart.
`KRANBELK_FRONTEND=1` includes it in the standard suite.
`KRANBELK_BROWSER=1 sh scripts/test_feature_workflow.sh react` additionally runs
an isolated Chrome session against a loopback server. It covers escaped titles,
double submits, validation, owned receipts, queue failure, worker delivery and
a dropped response after commit, including transport replays for the same key.
Durable submission receipts prevent duplicate writes/hooks. Unknown outcomes
block another application POST and can be recovered by an owner-scoped GET or
pending-key URL reload. Notification delivery remains memory-backed. See the tutorial for
runtime requirements, screenshots and test-only session controls.

The [runnable example](examples/testing/main.km) checks guest/forbidden requests,
selects an authorized principal, resolves it through a request-scoped service,
and performs an in-process POST. It checks one queued notification job, confirms
that no mail was sent during the request, runs the worker using a separate
context, and checks mail and audit
delivery. It then advances a `FakeClock`, runs the scheduler's due tasks, and
verifies a second queued delivery:

```sh
keika run examples/testing/main.km
```

Install `clock.now` with `scheduler.useClock(clock.now)` before task registration.
`clock.advance(time.Hour)` followed by `scheduler.runDue(context)` tests elapsed
intervals without sleeping. Advancing the clock does not run callbacks or wake
the continuous scheduling loop's real timers. This example opens no listener
and performs no external delivery.

For transaction-aware tests, pass `jobs.adapter()` to
[`SQLAfterCommitEvents.enqueueJob`](QUEUE.md), then assert after commit or
rollback. The [SQL test helpers](DATABASE.md#typed-test-fixtures) cover database isolation;
the [queue](QUEUE.md), [notification](NOTIFICATIONS.md), and
[scheduler](SCHEDULER.md) documents describe adapter and lifecycle contracts.
