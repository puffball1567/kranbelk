# Server-side sessions

`SessionManager` is an explicit cookie adapter over `SessionStore`. The standard
`MemorySessionStore` holds opaque IDs, a verified subject, independent CSRF tokens,
and idle/absolute deadlines. Sessions are optional; API projects do not acquire
cookie authentication or a store automatically.

The executable [session example](examples/sessions/main.km) establishes an
anonymous session, protects login with CSRF, rotates to a verified subject, uses
request-scoped DI, renews the ID/token, and revokes the session on logout. Its fixed
demonstration password is only an example verifier. Applications own credential
verification and account/permission lookup. The example also redirects after a
POST and displays a flash notice once.

```sh
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release keika run examples/sessions/main.km
```

The example explicitly selects an insecure, unprefixed cookie for local HTTP.
The standard options require HTTPS. `TestClient` uses HTTP and honors `Secure`,
so its jar will not replay the standard secure cookie; use explicit cookie
headers for secure-cookie transport tests or the example's local options.

## Persistent SQL store

The optional [SQL session adapter](adapters/sql-session/index.km) stores IDs,
subjects, CSRF tokens, and idle/absolute deadlines in `kranbelk_sessions`. It
uses an existing `SQLDatabase` pool and works with the `SessionManager` interface:

```kinmokusei
import { createSQLSessionStore } from "github.com/puffball1567/kranbelk/adapters/sql-session";

const store = createSQLSessionStore(database, "postgres")?;
const manager = createSessionManager(defaultSessionOptions(), store.adapter())?;
const flash = store.flashAdapter();
const attributes = store.attributeAdapter();
```

Use `"sqlite"`, `"postgres"`, `"mariadb"`, or `"mysql"` to match the SQL
driver. Register the adapter as a Kinmokusei dependency with a local
`[replace]` while developing from this repository; the working
[manifest](examples/sql-session/kinmokusei.toml) shows the module setup. Copy
the [up](examples/sql-session/migrations/000001_create_kranbelk_sessions.up.sql)
and [down](examples/sql-session/migrations/000001_create_kranbelk_sessions.down.sql)
migrations into the application's `database/migrations` and apply them before
serving requests. Keep the pool open through request draining. Multiple app
instances can share the same database. Call `store.pruneBatch(context, limit)`
from an application-owned maintenance task to delete at most 1–1000 expired
rows per call. The existing `store.prune(context)` still deletes all expired
rows in one statement. Do not run the down migration while sessions must remain valid.

### Bounded expired-row cleanup

```kinmokusei
const deleted = store.pruneBatch(context, 100)?;
```

Each call executes one parameterized DELETE using a single sampled time. Either
idle or absolute expiry qualifies a row; live sessions remain. Candidate selection
uses `expires_ns,id` order. MySQL/MariaDB use single-table `DELETE ... ORDER BY ...
LIMIT`; SQLite/PostgreSQL use bounded candidate IDs with an outer expiry recheck.
Cleanup does not decode flash/attributes, so malformed optional payloads do not
prevent removing an expired row. It requires the existing session table and
does not install schema, adjust connection pragmas or start a background worker.

The limit bounds deleted rows, not rows scanned, lock waits or statement duration.
Use a cancellable context and an application-owned schedule/batch budget. Database
errors propagate; callers can retry a failed pass. Independent workers can select
overlapping candidates, so a zero count during concurrent cleanup is not proof
that no expired rows remain. Schedule later passes rather than assuming exclusive
ownership. This adds no total stored-session capacity policy.

The [notes maintenance command](examples/notes/README.md#session-cleanup) supplies
an explicit bounded SQLite cleanup entrypoint without starting its web application.

### Optional flash and attributes

For persistent one-shot flash values, also apply the optional
[flash up migration](examples/sql-session/migrations/000002_add_session_flash.up.sql)
after `000001`; its [down migration](examples/sql-session/migrations/000002_add_session_flash.down.sql)
removes the values. Existing session rows remain valid when the columns are
added. `store.flashAdapter()` exposes the same `SessionFlashStore` contract as
the memory store. Flash writes and takes use a row version check, so a
successful take consumes a value once across application instances. Values
remain attached to the session row during ID rotation and disappear when that
row is revoked or pruned. The operation does not extend the idle deadline.
For SQLite deployments with concurrent writers, configure a connection busy
timeout so brief database locks can be waited out.
Keep the session migration installed while flash values are in use.

For persistent session attributes, apply the optional
[attribute up migration](examples/sql-session/migrations/000003_add_session_attributes.up.sql)
after `000001` (and after `000002` if flash is enabled). Its
[down migration](examples/sql-session/migrations/000003_add_session_attributes.down.sql)
removes all attributes. `store.attributeAdapter()` provides `put`, `get`, and
`remove` callbacks. Attribute writes and removals use a row version check;
reads do not consume values. An ID rotation retains the attributes on the
same row, while revocation and pruning remove them. These operations do not
extend the idle deadline.

SQL session IDs use Go's canonical uppercase base32 format. The adapter rejects
changed-case IDs before querying, so a case-insensitive MariaDB/MySQL collation
cannot treat a modified cookie as the issued credential.

The [integration script](scripts/test_sql_session.sh) checks cross-connection
loads, ID/token rotation, revocation, idle and absolute expiry, and pruning
with SQLite by default. Pass `postgres`, `mariadb`, or `mysql` and set `KRANBELK_SQL_DSN` to a
disposable database to run the same checks there. The script creates and drops
the fixed `kranbelk_sessions` table, and refuses a database where that table
already exists. It also checks cross-connection flash and attributes, one-shot reads,
capacity, rotation, expiry, revocation, cancellation, invalid JSON, and
simultaneous reads and byte-exact account-wide revocation described below.
Bounded cleanup tests cover invalid limits/contexts, corrupt optional payloads,
absolute expiry, concurrent callers, live-row retention, and missing/closed storage.

## Configuration and ownership

The [notes example](examples/notes/README.md#shared-sessions-and-recent-authentication)
can select SQLite sessions with `KRANBELK_NOTES_SESSION_SECRET`. It wires this
adapter, flash and attributes into its existing routes and uses a stable,
separately derived key for recent-authentication grants. A database fingerprint
prevents a missing/changed key from silently selecting memory or losing proof
continuity. The example tests login/CSRF across instances, full restart, one-shot
flash, logout and credential-change revocation, including independent processes.
This is opt-in application wiring; the framework does not change other apps'
session stores. Expired-row pruning/retention and coordinated key/mode rollout
belong to the application.

```kinmokusei
const store = createMemorySessionStore(1000)?;
const manager = createSessionManager(defaultSessionOptions(), store.adapter())?;
const key = PrincipalKey<Session> { name: "session" };
const account = app.group("/account");
account.authenticate<Session>(key, AuthenticationOptions { challenge: "Session" }, manager.authenticate)?;
account.csrf(defaultCSRFOptions(), (context: Context): Result<string> => {
  const session = context.principal<Session>(key)?;
  return ok(session.csrfToken());
})?;
```

Create a shared store/manager before serving requests. A provider can register
them as singletons, expose the published `Session` through a scoped service, and
close its store during shutdown. See the example for the complete provider.
Options and callback fields are captured by value; changing the original
configuration does not change a manager. Prefer the validating factories.

| Option | Default | Contract |
| --- | --- | --- |
| `cookieName` | `__Host-kranbelk_session` | Nonempty HTTP token; one matching incoming cookie required |
| `secure` | `true` | Required for `SameSite=none` and secure cookie name prefixes |
| `sameSite` | `"lax"` | Exactly `lax`, `strict`, or `none` |
| `lifetime.idleTimeout` | 30 minutes | Positive; no greater than absolute timeout |
| `lifetime.absoluteTimeout` | 8 hours | Positive; fixed when created |

Cookies are always host-only, `Path=/`, and `HttpOnly`. Issuance and deletion
use the same name/path/security/SameSite policy. `Expires` is the session's
absolute deadline; `Max-Age` rounds up to seconds and is capped at 2147483647.
The server enforces the earlier idle deadline even while a browser retains its
cookie. These fields use Go's [HTTP cookie API](https://pkg.go.dev/net/http#Cookie).

SameSite affects browser transport, while CSRF validates the current session's
token. Choose the policy for the application's origin arrangement and install
CSRF explicitly for cookie-authenticated modifying routes, including login,
renewal, and logout. Security headers/CORS belong before authentication and CSRF;
credentialed cross-origin requests need explicit origins and the token header in
the CORS allowlist. See [CSRF.md](CSRF.md) and [HTTP_POLICY.md](HTTP_POLICY.md).

## Operations

Every manager operation requires an active, uncommitted `Context`, propagates its
request context to the store, checks cancellation before and after callbacks,
and sets `Cache-Control: no-store`. Missing, duplicate, malformed, expired,
revoked, or unknown IDs return `authenticationRequired()`. A backend failure or
invalid returned record is an operational error, rather than an anonymous
session or a successful logout. Return that error through a Result handler.

| Operation | Behavior |
| --- | --- |
| `start(context, subject)` | Creates an independent session and issues a cookie. Empty subject establishes an anonymous session. Does not consume or revoke an incoming ID. |
| `current(context)` | Loads a valid anonymous or authenticated session and touches its server-side idle deadline. Does not write a cookie. |
| `authenticate(context)` | Calls `current`, then requires a nonempty subject. Suitable as a typed authentication callback. |
| `rotate(context, subject)` | Atomically replaces the incoming valid ID and CSRF token, invalidates the old ID, and issues the new cookie. Preserves creation and absolute deadline. |
| `logout(context)` | Revokes a valid supplied ID before deleting the cookie. Missing/malformed/duplicate cookies are cleared without choosing an ambiguous ID. |

Use `rotate` after verifying login credentials or changing privileges; supplying
the verified subject is an application responsibility. Do not replace an existing
anonymous session with `start` during login: the previous ID would remain valid.
Renewal uses `rotate` with the current subject. It does not reset the absolute
deadline; after that deadline a new login is required. Establish an anonymous
session and expose its token before submitting a CSRF-protected login. The example
uses `current` as the login group's authenticator and `authenticate` for accounts.

`start`, `rotate`, `rotatePrepared` and `logout` reject a missing Context with a
Result error before accessing the store or writing a cookie. Source callers can
pass `null` (Go `nil`) to these operations for validation. `current` also accepts
`Context | null` and rejects a missing context without storage access. Register
it with `createAuthenticationCallback<Session>(manager.current)` when using it
as an authenticator. `authenticate` retains a required `Context` and can be
registered directly.

Only cookie transport is accepted. No bearer/query/header fallback, redirect,
remember-me flow, credentials table, password hashing, permission inference, or
automatic login endpoint is installed. A nonempty subject is an opaque verified
account identifier (at most 512 bytes, without surrounding whitespace).

## Credential changes

Optional [credential-bound sessions](AUTHENTICATION.md#credential-bound-sessions)
check an account's current credential version through `CredentialSessions`.
Optional [recent authentication](AUTHENTICATION.md#recent-authentication) adds a
session-bound, expiring verification grant. Fresh verification rotates ID/CSRF
without extending absolute lifetime; normal renewal does not preserve that grant.
They refuse old sessions after a password/version change, including logins
racing the change, using existing memory/SQL session attributes. Plain
`SessionManager` and `SessionStore` remain independent of account storage.

## Snapshot and concurrency contract

`Session` has read-only getters: `id`, `subject`, `csrfToken`, `created`, `expires`,
and `absoluteExpires`. Loading or rotating returns a new snapshot; earlier
snapshots remain unchanged. Loading sets the effective expiry to the earlier of
`now + idleTimeout` and the original absolute deadline. The exact deadline is
expired. Rotation creates independent random ID/token values and retains the
same creation/absolute times.

Rotation and revocation affect subsequent store operations. A request that
already loaded the previous identity may finish with that snapshot; revocation
does not cancel such a request. Published principals and cached scoped services
remain that request's original identity after rotation. Use the returned record
for the login/renewal response and use the new cookie/token on the next request.

Ordinary reads never reissue `Set-Cookie`, so a delayed read response cannot
restore a rotated ID. Concurrent rotations of one ID have one winner; later
attempts see an invalid credential. Browsers can still receive concurrent
login/logout/bootstrap responses in a different order. Serialize those actions
in the client. A stale cookie is refused by the server even if a browser stores it.

Cancellation or response delivery can fail after a store mutation has committed.
The manager does not roll back an already successful create/rotate/revoke and
does not issue a cookie after it observes cancellation. External stores must
define their transaction outcome under cancellation. Expiry reclaims a created
record whose response never reached the client.

Session secrets should not be returned as account data or included in logs.
Expose the CSRF token only through a noncached response for its current session.
The separation of idle/absolute expiry, identifier renewal, cookie attributes,
and server-side invalidation follows the
[OWASP session guidance](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).

## Store adapters

`SessionStore` requires all four callbacks:

| Callback | Arguments | Result |
| --- | --- | --- |
| `create` | `contextpkg.Context`, subject, `SessionLifetime` | `Result<Session \| null>` |
| `load` | `contextpkg.Context`, ID | `Result<Session \| null>` |
| `rotate` | `contextpkg.Context`, ID, subject | `Result<Session \| null>` |
| `revoke` | `contextpkg.Context`, ID | `Result<void>` |

Custom source adapters must declare these nullable results. A successful
`ok(null)` (Go `nil, nil`) is an invalid adapter result: the manager returns its
existing missing-session error before inspecting fields or writing a cookie.
It checks request cancellation after the callback and before record validation,
so cancellation keeps precedence even when the callback returned no session.
An absent previous session prevents rotation. Missing callback configuration is
rejected before any callback runs; option validation retains precedence.
The concrete memory and SQL store methods still return `Result<Session>` and
their adapters expose matching nullable callbacks.

An adapter must:

- Generate unpredictable independent ID and CSRF secrets on create/rotate. Both
  must use 26–128 ASCII letters, digits, `_`, or `-`; never accept a client-chosen
  ID as a newly issued ID. Do not overwrite another live session on collision.
- Retain the creation lifetime, touch idle expiry atomically on load, enforce
  expiry/revocation before returning, and never extend the absolute deadline.
- Return `authenticationRequired()` for an invalid credential, including a losing
  rotation; propagate infrastructure/capacity/cancellation failures as errors.
- Replace ID, subject, and CSRF token atomically on rotation. Preserve creation
  and absolute times, revoke the old ID, and return an immutable snapshot.
- Make revocation of a well-formed missing/already-revoked ID idempotent, honor the
  supplied context, and support concurrent callbacks.

The manager validates record format, subject, requested ID, deadlines, and
rotation invariants before issuing a cookie. It cannot prove an external store's
atomicity, randomness, persistence, or server-side deletion. Adapter tests must
verify those properties independently.

`MemorySessionStore` uses a mutex, bounded live-session capacity, and lazy expiry
reclamation. Capacity exhaustion is an error; it never evicts a live session to
make room. Rotation works at capacity because it replaces one record. `close`
clears the store and refuses later operations. There are no cleanup goroutines.
It is local to one process; restart loses sessions. Use the SQL adapter above
when sessions must survive a restart or be shared by several instances.
Account-wide revocation is available through the optional contract below. URL-encoded form-body CSRF is available through
[`csrfForm`](CSRF.md#transport-and-method-scope).

## Account-wide session revocation

`MemorySessionStore` and `SQLSessionStore` expose `revocationAdapter()` returning
`SessionRevocationStore`. It is separate from `SessionStore`, so existing custom
stores need no new callback unless account-wide revocation is selected.
Configure the high-level operation once with the same manager/store used by
your credential-bound sessions:

```kinmokusei
const revoker = createSessionRevoker(manager, credentials, store.revocationAdapter())?;
// Inside a handler protected by credential authentication, CSRF and the
// application's chosen recency/authorization policy:
const removed = revoker.logoutAll(context)?;
context.status(204);
```

`SessionRevoker.logoutAll(context)` authenticates the current credential-bound
session and takes its subject; it accepts no client-selected account argument.
The factory rejects a missing manager, credential-session service or revocation
callback without invoking storage. `logoutAll(null)` (Go `nil`) returns an error
before authentication, bulk deletion or Cookie clearing.
It rejects inactive/committed responses, stale credentials and cancellation
before revocation. After successful bulk revocation, the manager performs its
idempotent per-ID revoke and clears the current cookie using the configured
cookie policy. A callback failure, negative count or later boundary/logout error
returns an error without issuing a successful logout cookie. The returned
nonnegative count is the number of stored rows removed by the bulk callback,
including any expired entries still present. Concurrent removal can legitimately return zero.
The manager, credential sessions and revocation adapter must use the same store
and cookie configuration.

The lower-level `revokeSubject(context, subject)` methods operate without HTTP.
Subjects must be nonempty, at most 512 bytes, and have no surrounding whitespace.
They are compared exactly, without trimming, case folding, accent folding or
Unicode normalization. Anonymous sessions and other subjects are retained.
Deletion includes any expired rows still stored for that subject, along with
their flash/attributes. Repeating a completed deletion returns zero. The memory
adapter holds one mutex; SQL uses one parameterized DELETE. SQL compares binary
values even when the column's collation is case/accent insensitive, using
[SQLite BLOB casts](https://sqlite.org/lang_expr.html#cast_expressions),
[PostgreSQL UTF-8 byte conversion](https://www.postgresql.org/docs/current/functions-binarystring.html)
and [MySQL/MariaDB binary casts](https://dev.mysql.com/doc/refman/8.4/en/cast-functions.html).

The standard adapters remove matching records atomically. A request that
already authenticated may still finish; a later successful credential proof can
create another session. Account credentials and permissions stay valid. Backend callbacks own atomic deletion,
confirmed commit, cancellation and consistent error/count results. An ambiguous
error can follow completed revocation; recovery may require a fresh login rather
than retrying an old cookie. The framework does not automatically retry it.
CSRF and recent-proof/administrative policies belong to the application's route.

The [notes endpoint](examples/notes/README.md#log-out-all-sessions) requires an
empty POST body, the current cookie/CSRF token and a recent proof. It is wired
for memory and shared SQL sessions, with independent-process checks. The SQL
adapter fixture tests SQLite (including a NOCASE column), PostgreSQL, MariaDB
and MySQL, including exact Unicode identity and concurrent revocation.

## One-shot flash values

`MemorySessionStore` can hold a short string for the next request without
changing the `SessionStore` authentication adapter:

```kinmokusei
const session = manager.current(context)?;
store.putFlash(context.requestContext(), session.id(), "notice", "Saved")?;
context.redirect(303, "/account");

// In the redirected GET handler:
const current = manager.current(context)?;
const notice = store.takeFlash(context.requestContext(), current.id(), "notice")?;
if (notice.found) { context.text(200, notice.value); }
```

An empty value is distinct from a missing value through `found`. Each take
consumes a key atomically, so concurrent readers cannot both receive it. Writing
the same key replaces its value. A live session holds at most 32 keys; keys are
1–128 bytes without surrounding whitespace, and values are at most 16,384 bytes.
The flash operations require a valid live session but do not themselves extend
its idle deadline; loading through `SessionManager` does. Rotation transfers
unread values to the new ID, while expiry, logout/revocation, and close discard
them. Flash values stay on the server and must be rendered with the normal HTML
escaping rules when displayed in a view.

`MemorySessionStore.flashAdapter()` and the optional
`SQLSessionStore.flashAdapter()` expose these operations as a
`SessionFlashStore` with `put` and `take` callbacks. Applications using another
session store can supply the same contract without changing `SessionManager`.
Each `take` consumes a key atomically and returns a `SessionFlashRead` whose
`found()` distinguishes an empty value from no value. The backend owns expiry,
rotation transfer, and revocation behavior. The SQL adapter requires the
optional columns above; without them, flash calls return a database error
while the existing authentication operations continue to work.
The [typed form feedback helpers](FORMS.md) serialize one record to JSON and
restore it once after redirect.

## Persistent session attributes

Use attributes for small server-side values that must remain available across
requests. They are separate from the authenticated subject and from one-shot
flash values:

```kinmokusei
const session = manager.current(context)?;
store.attributeAdapter().put(context.requestContext(), session.id(), "theme", "dark")?;
const theme = store.attributeAdapter().get(context.requestContext(), session.id(), "theme")?;
if (theme == null) { return fail(errors.New("attribute adapter returned no result")); }
if (theme.found()) { /* use theme.value() */ }
store.attributeAdapter().remove(context.requestContext(), session.id(), "theme")?;
```

Both the memory and optional SQL stores support at most 32 attributes per live
session. Keys are 1–128 bytes without surrounding whitespace; values are at
most 16,384 bytes. An empty value differs from a missing key through `found()`.
Overwriting a key does not use another slot, and removing a missing key is
idempotent. Rotation transfers attributes; expiry and revocation discard them.
Closing the memory store clears its attributes, while closing a SQL connection
leaves persisted sessions in the database. Applications using another session
store can implement the `SessionAttributeStore` contract.

`SessionAttributeStore.get` returns `Result<SessionAttributeRead | null>`.
Memory and SQL implementations return a descriptor even for a missing key;
`found() == false` distinguishes absence from an empty stored value. Custom
adapters must declare the nullable result and callers must reject `null` (Go
`nil, nil`) as an invalid adapter result. Credential-bound sessions and recent
authentication return their existing errors for this case, without granting
authentication. The concrete stores' `getAttribute` methods still return a
required descriptor.

## Verification

The standard suite covers exact idle/absolute boundaries, immutable snapshots,
capacity and expiry reclamation, canceled lock waits and callbacks, generation
collisions, 64 concurrent rotations, bounded parallel creation, invalid adapter
records, cookie flags/deletion, operational errors, HTTP authentication expiry,
atomic flash consumption, bounds, rotation transfer, expiry/revocation, and
delayed-read/rotation ordering. The executable example and generated-project
fixture additionally cover anonymous login CSRF, failed credentials, jar replay,
scoped principals, old-ID/token rejection, renewal, logout, session isolation,
public routes, and CORS preflight.
