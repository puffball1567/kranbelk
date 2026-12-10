# Rate limits

Authentication endpoints can use the combined
[AuthenticationLimiter](#authentication-attempts) described below.

`Application.rateLimit` and `RouteGroup.rateLimit` combine an explicit policy,
identity callback, and store adapter. They do not select an IP/account key, enable
limits on public routes, or connect a distributed store implicitly. Register them
before their protected routes and configure them before serving requests.

The executable [rate limit example](examples/rate-limit/main.km) provides an
IP-limited public API and an authenticated account quota. A provider owns the
memory store, and a scoped service consumes the authenticated principal. Run:

```sh
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release keika run examples/rate-limit/main.km
```

## Configure a policy

```ts
const store = createMemoryRateLimitStore(1024)?;
const api = app.group("/api");
api.rateLimit(
  RateLimitOptions { namespace: "api/ip", limit: 60, window: time.Minute },
  (context: Context): Result<string> => { return ok(context.clientIP()); },
  store.adapter(),
)?;
api.get("/items", handler);
```

| Input | Contract |
| --- | --- |
| `namespace` | 1–128 ASCII characters from letters, digits, `.`, `_`, `:`, `/`, `-`; use a stable name for each logical budget |
| `limit` | Positive number of permitted requests |
| `window` | Positive duration; subsecond windows are supported |
| Identity callback | Returns a nonempty key of at most 512 bytes with no surrounding whitespace, or a Result error |
| `RateLimitStore.consume` | Non-nil callback receiving the request context, policy snapshot, and key; returns `Result<RateLimitDecision \| null>` |

Options and the adapter callback are captured at registration, so changing the
original structs does not change installed middleware. Store state is shared
explicitly through the adapter. Use a stable account ID after authentication or
`Context.clientIP()` with the application's explicit trusted-proxy policy.
Forwarding headers do not change the default client identity. An absent client IP
produces an invalid-key error; no fallback anonymous/global budget is selected.
The callback is responsible for key canonicalization and choosing its trust
boundary. Do not use raw credentials as quota keys.

The identity callback has type `RateLimitKey`. Passing `null` (Go `nil`) or an
adapter with no consume callback returns the existing configuration Result error
before installing middleware or invoking callbacks. Option validation retains
precedence over callback checks.

Application middleware runs on matching routes and 404/405 fallback chains.
Group middleware covers matching group routes and nested groups; unknown routes
and wrong-method fallbacks do not enter a group's policy. A namespace/key pair
shares its budget across routes using the same store. Separate namespaces or
stores have separate budgets. Installing multiple limiters on one chain consumes
at every limiter reached; there is no deduplication or rollback.

## Decisions, refusals, and failures

Store callbacks return `new RateLimitDecision(allowed, retryAfter)`. The decision
exposes `allowed()` and `retryAfter()` and has no mutation API.

Custom source adapters declare the nullable callback result. A successful
`ok(null)` (Go `nil, nil`) reaches the existing invalid-decision Result error;
it never permits the request or becomes a quota denial with `Retry-After`.
The memory, SQLite and SQL adapters expose this contract while their concrete
`consume` methods still return a required decision. Authentication and mail
delivery budgets apply the same result validation before advancing to the next
budget or allowing work.

- Allowed decisions require zero retry duration and run the next middleware.
- Denied decisions require a positive retry duration and return
  `429 {"error":"rate_limit_exceeded"}` with `Retry-After` in whole seconds,
  rounded upward, and `Cache-Control: no-store`.
- A nil/inconsistent decision, key error, store error, or canceled request fails
  through Result handling. The default is a generic 500; applications may map
  operational errors with `onError`. An enclosing request deadline policy handles
  an expired request with its normal 504 response.

429 is defined by [RFC 6585, section 4](https://www.rfc-editor.org/rfc/rfc6585.html#section-4).
The delay form of Retry-After is defined by
[RFC 9110, section 10.2.3](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3).
The built-in refusal does not reveal the identity, namespace, counters, or backend
details. It aborts the chain without invoking `onError` or increasing the Result
error count; access logs record the final 429. Store failures stop processing;
they are not converted to a permitted request or a quota denial. Custom error/log
adapters control the details they expose.

An already committed or aborted request invokes neither key nor store callback.
A key callback that commits/aborts stops before consuming a budget. A store
callback that commits/aborts preserves the response and stops downstream work.
Callback Result errors still use normal error handling without replacing a
committed response. Callbacks should return values rather than write responses,
observe cancellation, be safe for concurrent calls, and must not panic. A request
may consume a budget before cancellation or a later failure; there is no automatic
retry or refund, including an ambiguous external-store failure.

## Memory store

`createMemoryRateLimitStore(maxKeys)` validates a positive capacity and returns a
`MemoryRateLimitStore`. `adapter()` exposes the store callback. `consume(context,
options, key)` can also be used directly; it validates options, key, and context.

The algorithm is a fixed window anchored at the first accepted request for each
namespace/key pair. Requests are admitted atomically under one mutex until the
limit is reached. Denials do not increment the accepted count or extend the
window. At the exact expiry boundary the bucket is removed and the next accepted
request starts a new window. As with fixed windows generally, traffic near a
boundary can use the end of one budget and the start of the next; this is not a
sliding-window guarantee.

Capacity applies across all namespaces. Expired entries are reclaimed lazily when
the next expiry is reached. Full capacity with only live keys returns an
operational error; existing live counters are retained, and no identity is evicted
to make room for a new one. Full stores avoid scanning entries again until the
next expiry. Key lengths and bucket count are bounded; capacity is selected by
the application. Expiration scans run under the mutex and cost up to the chosen
capacity. No background goroutine or timer is created.

Reusing an active namespace/key with a different limit/window returns a policy
conflict error. Choose a distinct namespace for a different policy; intentional
sharing uses identical options. Once an entry expires, a new policy may occupy
that key. Existing accepted counts remain intact after capacity/conflict errors.
Context cancellation is checked before entering and after acquiring the mutex.

The memory store is local to one process and resets on restart. Multiple workers
or replicas each have their own quotas. The optional [SQLite store](#shared-sqlite-store)
shares persistent budgets between processes using the same local database file.
Other deployments can supply an adapter with atomic admission and expiration;
The optional [SQL adapter](#shared-sql-store) supports server databases too.
Redis and external quota services are not selected implicitly.

The provider that owns the store calls `close()` during shutdown. Close is
idempotent, clears entries, and rejects further consumption, including adapters
already obtained. It does not reopen a store. See [SERVICES.md](SERVICES.md) for
HTTP drain and resource ownership; the runnable example closes its singleton in
a provider shutdown hook.

## Shared SQLite store

`SQLiteRateLimitStore` implements the same `RateLimitStore` contract as the memory
store. Both ordinary middleware and `AuthenticationLimiter` can use its adapter:

```kinmokusei
const quotas = createSQLiteRateLimitStore(database, 10000, configuration.quotaKey)?;
quotas.configure(startupContext)?;
api.rateLimit(
  RateLimitOptions { namespace: "api/account", limit: 60, window: time.Minute },
  (context: Context): Result<bstring> => { return context.principal<bstring>(accountKey); },
  quotas.adapter(),
)?;
```

Install `sqliteRateLimitSchema()` through application migrations before serving
requests. It returns a settings table, bucket table and expiry index; construction
neither installs schema nor clears counters. The core imports no SQLite driver.
After installing schema, optionally call `configure(context)` during startup to
pin or verify the protected-key fingerprint and capacity. It acquires the writer
lock and commits only the settings row: it creates no bucket, consumes no
admission and does not prune expired counters. Repeated calls with the same
settings preserve all budgets; conflicting settings, cancellation and storage
errors fail. It does not install schema, rotate keys or reset settings. Without
this call, settings remain lazily pinned by the first committed admission, as
before. Every consume still checks settings independently.
Applications own the `SQLDatabase`, driver, connection configuration and shutdown.
The store has no `close()` that could erase shared quotas. Missing schema or a
closed/unavailable database returns a Result error and stops downstream work.
This adapter requires SQLite 3.24 or newer for
[UPSERT](https://www.sqlite.org/lang_upsert.html#history). Tests use pinned
modernc.org/sqlite v1.41.0 without CGO.

Each consume uses its own SQL transaction and acquires the SQLite writer lock
before reading settings or counters. It then samples time, removes expired
buckets, and atomically admits/increments or denies the requested bucket. This
avoids read-then-write snapshot upgrades between competing processes; see
[SQLite isolation](https://www.sqlite.org/isolation.html). Tests exercise rollback
journal and WAL modes. Configure a suitable busy timeout on every connection;
the example uses `_pragma=busy_timeout(5000)`. Contention/storage errors are errors,
not quota admission. This store does not change pragmas or retry SQL operations.

Counting matches the memory adapter: fixed windows start at the first admitted
request, exact expiry starts a new budget, and denials neither increment counts
nor extend expiry. An active bucket rejects a different limit/window. Limits and
windows must be positive. Capacity is 1–1,000,000 live namespace/key pairs across
the entire table. All namespaces in one SQLite database share this capacity.
Expired rows are reclaimed lazily on consumption. A full table retains live
counters and refuses a new identity; it never evicts one to make room. Cleanup
can touch up to the configured capacity under the writer lock. This is not a
high-throughput benchmark or a sliding-window algorithm.

The quota key is persisted as a domain-separated HMAC-SHA256 reference, including
a length-prefixed namespace. Raw IP/account keys and the secret are not written
to the table. Namespaces, accepted counts, policies and expiry times remain
visible. The protected key must contain 32–1024 bytes of random secret material;
length validation does not establish entropy. References remain correlatable
and are not encryption or general-purpose anonymization. Protect the database
and backups, and do not log the store configuration or raw identities.

All processes must use the same database, secret and capacity. If not already
configured, the first admitted request pins a secret fingerprint and capacity in
the settings table. A process
with different settings fails closed, even after all buckets expire, instead of
creating a separate set of budgets. The settings fingerprint is not the secret.
For intentional key/capacity changes, stop consumers and use a coordinated,
application-owned migration with an explicit budget-reset policy. The adapter
provides no automatic rotation, reset, or mixed-key transition. Policy rollout
also needs consistent namespace/limit/window values across processes.

The default clock is `time.Now`. The advanced
`createSQLiteRateLimitStoreWithClock(database, maxKeys, keySecret, clock)` accepts
a trusted test clock. Clock sampling occurs after writer-lock acquisition. All
process clocks must be synchronized; moving a clock forward may expire a window
early and moving it backward may prolong a denial. Epoch nanoseconds must be
nonnegative and `now + window` must fit signed 64-bit storage. Unsupported times
or overflow fail closed rather than wrapping expiry.

Use this store on a local SQLite database with supported locking/durability
settings. It shares limits among processes on that database; it is not an adapter
for a cross-host distributed filesystem, Redis, PostgreSQL or MySQL. Place the
limiter before business transactions. Its independent admission is not refunded
when later authentication, application work or a business transaction fails.
Do not invoke it while holding a SQLite business write transaction on the same
database. Cancellation and ambiguous commit errors can occur after a budget was
consumed; callers must propagate failures rather than assume no count changed.

`AuthenticationLimiter` can use `quotas.adapter()` without changing its API.
Its own identity-HMAC key must also be stable across processes; use separately
managed keys for the authentication limiter and quota store. The IP/subject
pair still consists of two admissions, not a combined transaction.

The [notes example](examples/notes/README.md#shared-authentication-limits) can
select shared SQLite quotas with `KRANBELK_NOTES_LIMIT_SECRET`. It derives
separate authentication/store keys from that protected master key and configures
the store at startup. Login, registration, sensitive operations and HTML/JSON
session bootstrap use the shared adapter. Once a database has shared settings,
missing or changed keys stop startup rather than falling back to local quotas.
Quota sharing does not itself share authenticated sessions. The example can
separately enable [SQL sessions and stable recent grants](examples/notes/README.md#shared-sessions-and-recent-authentication)
with `KRANBELK_NOTES_SESSION_SECRET`.

The [runnable example](examples/shared-rate-limit/README.md) launches 16 independent
processes against one temporary database: three admissions succeed, thirteen
are denied, and a later process preserves the budget and produces the normal
HTTP 429. It makes no external requests:

```sh
sh scripts/test_shared_rate_limit.sh
```

## Shared SQL store

The optional `adapters/sql-rate-limit` package provides `SQLRateLimitStore` for
`sqlite`, `postgres`, `mysql` and `mariadb`, through the existing `RateLimitStore`
contract. Applications can use its adapter with route limiting,
`AuthenticationLimiter` and `MailDeliveryLimiter` without changing those APIs.
No SQL driver enters the core library; select the driver in the application.

```kinmokusei
import { createSQLRateLimitStore } from "github.com/puffball1567/kranbelk/adapters/sql-rate-limit";

const quotas = createSQLRateLimitStore(database, "postgres", 4096, configuration.quotaKey)?;
quotas.configure(startupContext)?;
app.rateLimit(
  RateLimitOptions { namespace: "api/account", limit: 60, window: time.Minute },
  (context: Context): Result<bstring> => { return ok(context.clientIP()); },
  quotas.adapter(),
)?;
```

Install the three statements returned by `sqlRateLimitSchema(backend)?` through
application-owned migrations before configuration or serving. Factories and
adapter acquisition do no I/O, migration or quota consumption. `configure`
pins/checks one stable key identity and row capacity without consuming a bucket;
each later consume checks them again. The capacity is1–1,000,000 keys and the
protected key is32–1,024 bytes. All workers sharing the tables must agree.
Unsupported dialect, invalid settings, closed database, invalid context and
operational errors fail closed; never catch these failures and admit work.

This package uses separate `kranbelk_sql_rate_limit_settings` and
`kranbelk_sql_rate_limit_buckets` tables and a distinct versioned HMAC domain.
It does **not** reinterpret, clear or migrate the core SQLite store's tables.
Replacing an existing store requires an explicit rollout/budget migration plan;
running old and new stores side by side otherwise gives independent quotas.
Namespaces are1–128 ASCII name characters as in the core limiter, and keys are
1–512 bytes without edge whitespace. Keys and namespaces retain exact case.
Only the namespace, keyed reference, count/policy and expiration are persisted;
raw identity keys and the master key are not stored. Keyed references remain
linkable operational data, not anonymous identities.

Each consume uses its own transaction and locks the singleton settings row
before sampling the trusted application clock, cleaning expired buckets or
reading count/capacity. Server databases explicitly use `READ COMMITTED`, so
reads after lock acquisition observe committed state rather than an earlier
transaction snapshot. This follows the server behavior described by
[PostgreSQL isolation](https://www.postgresql.org/docs/17/transaction-iso.html)
and [MySQL isolation](https://dev.mysql.com/doc/refman/8.4/en/innodb-transaction-isolation-levels.html).
SQLite uses its writer lock. MySQL/MariaDB migrations request InnoDB and the
adapter refuses missing/non-InnoDB tables before mutating them. Checks do not
authorize live schema replacement; coordinate migrations with application workers.

The first accepted consume starts a fixed window. Refusal keeps the accepted
count and returns the exact positive remaining duration. At exact expiration,
the old bucket is removed and a fresh policy may begin. Changing an active
bucket's limit/window is an error; no implicit budget reset occurs. Cleanup,
count increment and new-key capacity checks commit together. If a later policy,
capacity, storage or context check fails, earlier cleanup rolls back too.
Out-of-range nanosecond clocks and expiration overflow are refused. No refunds,
automatic retries, implicit global/anonymous identity or permanent account locks
are added. A commit/connection error can be ambiguous; retries can consume quota
again, so callers must not assume a failed response refunded it.

The injected-clock form is
`createSQLRateLimitStoreWithClock(database, backend, capacity, key, clock)`.
Production workers need coherent clocks; this adapter does not synchronize hosts
or use the database server as its clock. It bounds rows, not file size, WAL or
transaction log retention. A single settings lock serializes writers across
namespaces to enforce global capacity, so database latency/throughput matters.
Do not call the store while holding another business transaction that needs the
same quota tables; use it for admission before starting that work. It does not
join or commit a caller's transaction. The owning provider closes the supplied
`SQLDatabase` after HTTP/workers drain; the adapter owns no extra pool.

The [example and verification harness](examples/sql-rate-limit/README.md) covers
HTTP429, policy/key/capacity drift, exact expiration, cancellation, transactional
cleanup rollback, case isolation, clock sampling after a blocked guard lock,
parallel capacity and16-process admission/restart. SQLite runs in Linux CI;
server-DB verification is explicit against disposable databases.
The notes example continues to use its existing core SQLite store.

## Ordering and test helpers

Install security headers and CORS before a limiter. An allowed preflight ends
at CORS with 204 and consumes no quota. Actual 429 responses retain CORS and
security headers. Group CORS requires a matching OPTIONS route.

An IP limiter placed before authentication can cover authentication attempts.
An account limiter placed after authentication uses `Context.principal<T>(key)`;
an anonymous request is refused before consuming account quota. Placing the
limiter after authorization also excludes permission denials from that budget.
Choose the order according to which operations the policy is meant to count.
Requests admitted by a limiter consume quota even if a later middleware or
controller returns 401, 403, 422, 500, or another failure.

`const client = app.testClient().fromIP("192.0.2.1")?` sets the peer IP for subsequent
in-process requests. IPv4/IPv6 are validated, invalid input preserves the existing
peer, and forwarding headers still follow normal proxy trust. The same test client
and cookie jar are retained. Configure the peer before issuing concurrent requests.
The default client has no peer address; no IP is inferred from headers or test
URLs. Use separate clients to test independent IPs or one account across IPs.

## Authentication attempts

`createAuthenticationLimiter(options, store, keySecret)` combines IP and subject
budgets before password verification or account creation. It uses the existing
`RateLimitStore` contract, so storage ownership, fixed-window memory behavior,
expiration, capacity failures, and external-store responsibilities remain the
same. The factory captures the options and callback. Use one shared instance for
all transports of the same operation, including HTML and JSON login.

Missing store callbacks are rejected without consuming a budget. `allow(null,
subject)` (Go `nil`) returns the existing context error before IP/subject quota
lookups or credential work.

```kinmokusei
const limiter = createAuthenticationLimiter(
  defaultAuthenticationLimitOptions("accounts/login"),
  quotaStore.adapter(),
  configuration.authenticationKey,
)?;

// Inside a Result handler, after bounded parsing into the login DTO:
const permitted = limiter.allow(context, input.Username)?;
if (!permitted) { return ok(); }
const account = accounts.authenticate(input)?;
```

`allow` returns true only for quota admission; credential verification still
follows. False means the response has been denied/aborted and the handler must
return immediately. Result errors must propagate; do not catch them and proceed
with password work. The limiter does not read or reparse the body, require a
particular DTO, look up an account, or receive a password. Install body limits
and protect session creation separately. It does not call `context.next()`.

| `AuthenticationLimitOptions` field | Default |
| --- | --- |
| `namespace` | Argument to `defaultAuthenticationLimitOptions(namespace)` |
| `ipLimit` / `ipWindow` | 60 admissions / one minute |
| `subjectLimit` / `subjectWindow` | 10 admissions / 15 minutes |

These are starting values to tune for the application, traffic, and shared-IP
population. Counts and durations must be positive. The base namespace uses the
ordinary namespace characters; `/ip` and `/subject` are appended, so the base
must fit within 120 bytes. Use a different namespace for a different operation.

The IP is taken from `Context.clientIP()` under the configured trusted-proxy
policy, then canonicalized with `net.ParseIP`. IPv4-mapped IPv6 and IPv4 forms
share a budget. Missing/non-IP peers are errors rather than invented global or
forwarded-header identities. Ordinary IPv6 addresses are counted separately;
there is no implicit subnet or device identification. In-process tests must
set a peer with `TestClient.fromIP`.

Subjects must be canonicalized consistently with account lookup before calling
the limiter. Subject aliases, case folding, Unicode normalization, or tenant IDs
are application concerns. The limiter preserves exact subject bytes. Empty,
oversized (>512 bytes), or whitespace-padded subjects share one separate invalid-
input bucket and still consume IP quota, without hashing unbounded input. This
admission is not input validation; the application must subsequently reject
invalid credentials. Valid but nonexistent subjects use normal subject buckets.

Quota keys are domain-separated HMAC-SHA256 digests, not raw subject/IP values.
The secret must contain 32–1024 bytes; supply cryptographically random material,
keep it out of responses/logs, and do not use a hardcoded example string. Length
validation is not an entropy test. A shared store across processes requires the
same policy, namespace, canonicalization, and protected secret on every process.
Rotating the secret changes the keys and starts fresh budgets; coordinate this
with the store's expiry. These pseudonymous keys remain correlatable under the
same secret and are not a general-purpose anonymization mechanism.

IP admission happens first. Its denial stops before consuming the subject
budget. An admitted IP consumes a count even when the subject budget denies.
Each store admission is atomic; the pair is not one atomic transaction and
has no automatic refund. Every admitted attempt counts, including successful
logins, invalid passwords, downstream errors, and cancellations after consumption.
There is no reset-on-success callback or retry that could overwrite another
request's count. Refusals use the ordinary generic 429, `Retry-After` rounded up,
and `Cache-Control: no-store`; the retry time describes the first denied budget.
No counter, subject, IP, secret, or distinction between the two budgets is
returned in the refusal body.

Already committed/aborted requests consume nothing. A store that commits or
aborts preserves that response and stops credential work. Invalid decisions,
store errors, and cancellation stop processing through Result errors. The
default handler returns a generic 500 for store failure; applications can map
availability errors explicitly without permitting authentication on failure.

The combined policy reduces single-IP password spraying and cross-IP guessing
of a subject. It has no permanent account-lock flag, and the memory adapter's
denials do not extend expiry. An attacker can still temporarily exhaust a known
subject's budget; this availability tradeoff requires application tuning.
See [OWASP's throttling and lockout guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#login-throttling).
It does not stop all distributed attacks, bound concurrent password KDFs, or
replace MFA, edge defenses, monitoring, and recovery. See the
[security model and priorities](SECURITY.md).

## Mail delivery budgets

`MailDeliveryLimiter` reserves bounded account, destination and namespace-wide
mail budgets through any `RateLimitStore`. It has no HTTP dependency and sends
nothing. Admit only **after authenticating the owner** and before issuing/storing
new mail proof; use the existing IP/subject authentication limiter before password
work. Private workers can call the same API with their own authorization policy.

```kinmokusei
const limiter = createMailDeliveryLimiter(
  defaultMailDeliveryLimitOptions("account/recovery-mail"), quotaStore, config.mailBudgetKey)?;
const decision = limiter.consume(workerContext, authenticatedSubject, proposedAddress)?;
if (!decision.allowed()) { return fail(applicationMailBudgetExceeded); }
// Issue pending proof and send once. Do not refund on failure.
```

`MailDeliveryLimitOptions` has `namespace`, `accountLimit/accountWindow`,
`destinationLimit/destinationWindow`, and `totalLimit/totalWindow`. Defaults are
3/account/15 minutes, 3/destination/hour, and 100/namespace/hour. Each axis uses
ordinary rate-policy validation; the factory requires a consume callback and a
32–1024-byte secret. Snapshot options and stable secrets must agree across workers
sharing a store. Memory storage limits one instance; persistent shared storage
and the same namespace/key are necessary to share limits across a deployment.

Subjects retain exact case and bounded UTF-8/no-edge-whitespace semantics. Mailbox
parsing requires a bounded single UTF-8 destination. Abuse buckets ignore display
names and conservatively lowercase the parsed mailbox, including its local part.
This can group case-distinct recipients, intentionally limiting rather than
rerouting them. It does not change the recipient, equate account identities or
normalize provider-specific aliases/plus tags. Total limits still bound sends
across different destination spellings. Account/destination/global keys use
separate HMAC-SHA256 domains; no raw subject/address enters the store key. This
provides keyed references, not anonymous data or an inbox-ownership guarantee.

Reservations run account → destination → total. Each consume is atomic in the
selected store; the three axes are not one transaction. A later refusal, store
failure or cancellation retains earlier reservations. No downstream SMTP/DB
failure refunds them. The first denied decision carries the retry duration; no
budgets reset on successful confirmation. Invalid decisions, canceled contexts,
capacity exhaustion and store errors fail closed. There is no implicit retry,
refund, queue, permanent account lock or exactly-once delivery guarantee.

The optional [notes address-enrollment API](examples/notes/README.md#authenticated-address-enrollment-api)
requires its existing shared SQLite limiter key, uses this policy after fresh
password/MFA and before pending-proof issuance, and retains admitted budgets
across restart. The [HTML forms](examples/notes/README.md#html-recovery-address-enrollment) share
that admission helper, limiter and store with JSON. Confirmation consumes only
sensitive-operation quotas, so a user can confirm already received proof while
send budgets are exhausted. Attempts
from the separately enabled [anonymous reset API](examples/notes/README.md#anonymous-reset-requests)
use submission-only IP/subject/global quotas before any account lookup; their
durable worker resolves a confirmed destination and then consumes a distinct
mail budget before issuance. A caller cannot select that destination. Mail
refusal and worker errors do not propagate into the earlier public acceptance.
The private worker may skip unknown/no-destination accounts without mail quota;
this does not change the public response. Address-enrollment attempts
refused by authentication/CSRF or password/MFA verification consume no mail
reservation; earlier authentication attempt quotas remain applicable.

## Shared Redis store

The optional `adapters/redis-rate-limit` package implements `RateLimitStore` for
one standalone Redis 7+ endpoint. HTTP middleware, `AuthenticationLimiter` and
`MailDeliveryLimiter` accept its ordinary `adapter()`. The module uses pinned
go-redis v9.23.0 and requires Go 1.26.0 language/module support plus the framework's
patched toolchain floor. The core has no new Redis dependency.

```kinmokusei
import { defaultRedisRateLimitOptions, createRedisRateLimitStore } from "github.com/puffball1567/kranbelk/adapters/redis-rate-limit";

const options = defaultRedisRateLimitOptions(redisURL, "myapp.quotas", 4096, configuration.quotaKey);
const quotas = createRedisRateLimitStore(options)?;
quotas.configure(startupContext)?;
app.rateLimit(policy, accountKey, quotas.adapter())?;
// The application owner calls quotas.close() at shutdown.
```

Construction validates the options without connecting. `configure` explicitly
creates the shared state or checks existing settings without consuming/resetting
budgets. Call it during controlled startup, not per request. Every process must
use the same stable application prefix, capacity and protected random 32–1024
byte key. Key fingerprints and capacity are fixed in the stored settings;
changes fail instead of replacing active quotas. Rotation needs an explicit
application migration. Separate applications must use separate prefixes.

`consume` never initializes missing state. Deleted settings, an expired state
hash, wrong Redis types, malformed buckets, conflicting active policies,
transport/authentication/ACL failures and exhausted capacity return Result
errors. There is no memory fallback. Propagate errors before credential or
business work; an error is not permission to proceed. An exhausted valid bucket
returns a denied decision, producing the normal safe HTTP 429 response.

The adapter requires `maxmemory-policy=noeviction`. It checks this with read-only
`CONFIG GET` before configuration and each consume; it never changes server
configuration. Redis's [eviction policy](https://redis.io/docs/latest/develop/reference/eviction/)
can otherwise discard enforcement state. Deploy with a stable server policy and
restrict configuration/key mutation to administrators. Concurrent administrative
changes are outside the contract. Prefer a dedicated quota deployment over an
evicting application cache. A server that forbids `CONFIG GET` is unsupported
and fails closed. Memory exhaustion remains an error.

One non-expiring hash, `kranbelk.rate-limit.v1:<prefix-byte-length>:<prefix>`,
holds versioned settings and HMAC-SHA256 bucket references. Namespace and subject
bytes are length-framed before hashing, so raw usernames, addresses and keys are
not stored. The secret is never stored; the hash includes its domain-separated
fingerprint. Exact key case/Unicode bytes remain distinct. Namespaces follow the
ordinary rate-limit contract. Keys contain 1–512 bytes with no surrounding
whitespace or ASCII control characters. Prefixes contain 1–128 ASCII letters, digits,
dots, underscores, colons or hyphens, starting with a letter.

Lua scripts validate the complete bounded hash before updating it. Atomic server
execution combines expired-bucket cleanup, capacity checks, active-policy
comparison and counter updates, so independent application processes share one
fixed-window budget. Capacity is 1–10000 live buckets; a new key at capacity
returns an error, while existing keys retain their remaining budget. Denials do
not increment the counter or extend the window. A policy can change after its
bucket expires. Expired records are reclaimed on a successful consume. The hash
itself never receives a TTL, and external TTLs are rejected.

Policies accept limits 1–1000000000 and positive `time.Duration` windows whose
expiry fits the signed 64-bit Unix nanosecond range. [Redis TIME](https://redis.io/docs/latest/commands/time/)
is sampled inside the script, after waiting for server execution; processes do
not supply their own clocks. Its resolution is microseconds. Decimal string
arithmetic preserves all nanosecond window/deadline bits beyond Lua's exact
floating-point integer range; overflow fails. Operators must maintain the Redis
wall clock. A backwards clock adjustment can prolong an existing window or
cause a future-deadline consistency error; failures never replenish a budget.

Each consume scans at most the configured capacity plus three settings fields.
Redis [blocks other server work during a script](https://redis.io/docs/latest/develop/programmability/eval-intro/),
so choose a modest capacity and load-test latency. This adapter has no Cluster,
Sentinel routing, global cleanup scan, refund API or password-work semaphore.
It does not promise lossless enforcement across server data loss, asynchronous
replica failover or explicit reconfiguration after state loss. Persistence,
backup/recovery, failover and administrative ACLs belong to the deployment;
process restarts preserve budgets while the Redis data remains present.

The shared optional `adapters/redis-client` factory enforces the same transport
rules as [Redis cache](CACHE.md#shared-redis-cache): verified TLS by default,
explicit plaintext opt-in, no URL query/fragment overrides, bounded pools and
three-second I/O/wait timeouts, caller deadlines and disabled command retries.
Close waits for active operations, closes the owned pool, is idempotent and
retains all shared data. An observed cancellation returns an error. After sending
an operation, a timeout/connection failure may mean its mutation already applied;
there is no automatic replay or refund. Lua atomic execution does not roll back
commands after an error: expired cleanup may survive a failed counter write,
but the caller still receives an error and must not admit work.

The application ACL needs its exact state key and `AUTH`/`HELLO`/`PING` as required
by connection setup, `CONFIG GET`, `EVAL`, `TYPE`, `PTTL`, `HGET`, `HLEN`,
`HGETALL`, `HSET`, `HDEL` and `TIME`. Restrict CONFIG access to the GET subcommand;
application credentials do not need CONFIG SET, FLUSH, ACL administration or
access to other applications' keys. TLS certificate checking cannot be disabled
through this API. The [example](examples/redis-rate-limit/README.md) documents the
disposable-server verification harness.
