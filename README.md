# Kranbelk

Kranbelk is a Kinmokusei-first web application framework built on Gin. It keeps
Gin's mature HTTP engine underneath while providing an API designed to be read
and completed naturally in `.km` source.

Kranbelk aims to become a full-stack web framework with the architectural depth
and breadth of Symfony and a developer experience as intuitive as Laravel.
It is in early development: HTTP applications, controllers, safe project
scaffolding, and a dedicated command form the current foundation.
Explicit service injection, provider lifecycle hooks, and typed authentication/
authorization middleware, server-side sessions, cookie adapters, and CSRF
protection and an optional SQL connection/transaction boundary are available.
Named routes, HTML views, one-shot memory or optional SQL session flash, and native form CSRF
are available. Full form workflows, persistence abstractions, and background
processing are still being developed.

For the implementation status and proposed next steps, see
[実装済み機能と進捗](FEATURES.md), [設計方針](DESIGN.md), and
[ロードマップ](ROADMAP.md) and [機能比較表](FEATURE_MATRIX.md) (Japanese).

Authentication adapters and response contracts are documented in
[AUTHENTICATION.md](AUTHENTICATION.md), with a runnable
[bearer/cookie and DI example](examples/authentication/main.km).
Optional password hashing uses the shared `PasswordHasher` contract; the
PBKDF2 adapter supports existing hashes and work-factor upgrades. See
[password hashing](AUTHENTICATION.md#password-hashing). Shared password changes
and credential-bound sessions are described in [account security](AUTHENTICATION.md#password-changes).
[Password policy and work capacity](PASSWORD_SECURITY.md) add whole-password
screening and a shared concurrency bound, with a local blocklist option in notes.
Optional [authenticator-app MFA](MFA.md) provides TOTP verification and atomic
replay prevention, with an operator-provisioned notes example.
[Recovery codes](RECOVERY_CODES.md) provide a single-use backup factor with
subject/version-bound hashes and protected batch replacement.
Optional [HTML mail](NOTIFICATIONS.md#html-mail-with-a-text-alternative) adds a
text alternative and MIME encoding through the existing mail transport API.
[HTML mail templates](NOTIFICATIONS.md#html-mail-templates) render named values
with contextual escaping and bounded input/output.
[An HTML notification channel](NOTIFICATIONS.md#html-notification-channel) applies
these templates to ordinary notifications, queue jobs and SQLite Outbox delivery.
[Mail attachments](NOTIFICATIONS.md#mail-attachments) accept explicit owned bytes
with bounded metadata/content and preserve text/HTML alternatives.
The optional [SQLite outbox](OUTBOX.md) stages durable jobs with business writes,
then delivers through expiring leases with persisted retries and stable IDs.
SQLite projects generate an `outbox:work` entrypoint; `outbox:schema` prints its
SQL for application migrations.
Optional [security audit](SECURITY_AUDIT.md) records structured verification
outcomes with keyed references and an opt-in persistent notes store. Notes account
registration/password/role/recovery-set changes commit atomically with their audit.
Optional [recent authentication](AUTHENTICATION.md#recent-authentication) requires
a short-lived, session-bound verification grant for sensitive operations.
The optional [shared SQL account store](AUTHENTICATION.md#shared-sql-account-store)
connects registration, password/role changes and reset proofs across SQLite,
PostgreSQL, MySQL and MariaDB. Its optional
[recovery destination extension](AUTHENTICATION.md#sql-recovery-destinations)
adds ownership confirmation, removal and a confirmed-only mail resolver.
The independent [SQL TOTP extension](MFA.md#shared-sql-account-totp-storage)
adds operator-provisioned factors and persistent replay protection with externally
protected secrets. [SQL recovery codes](RECOVERY_CODES.md#shared-sql-account-recovery-codes)
add fresh-TOTP issuance and digest-only single-use backup sets. The optional
[TOTP lifecycle](MFA.md#sql-totp-lifecycle) adds expiry-bound preparation and
proof-based enable/replace/disable, with credential/session and old-code
invalidation. Optional [SQL mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
commits changed records with account mutations through a request-bound store.
Optional [SQL event notifications](ACCOUNT_NOTIFICATIONS.md) reserve delivery in
the same transaction and support leased retries across four SQL backends.
Failed-event administration offers bounded metadata inspection and generation-
checked requeue/discard without deleting audit records. Custom workers can
explicitly renew a live lease; the polling API waits cooperatively when idle and
stops on cancellation/errors. Optional `make account-notices --backend ...` and
`account-notices:work/schema/failed/retry/discard` connect these APIs to an
application-owned entrypoint; see [CLI setup](ACCOUNT_NOTIFICATIONS.md#application-cli).
Public self-service routes and recipient/channel policy remain application-owned.
Optional account signup uses [AccountRegistrar](AUTHENTICATION.md#account-registration)
with application-owned policy and atomic create-if-absent storage.
Shared [role changes](AUTHENTICATION.md#account-roles) require an explicit
permission callback, application-owned role validation, and atomic versioned storage.

The [security model](SECURITY.md) describes implemented defenses and remaining
priorities. [Dependency checks](SECURITY.md#dependency-vulnerability-checks) build
and scan representative distributions and the optional GORM module in CI.
[AuthenticationLimiter](RATE_LIMIT.md#authentication-attempts) combines
IP/account quotas before credential work. Generated backends bound request bodies
to 1 MiB; the private notes example adds stricter body/CSP/cookie policies.

Rate-limit policies, store ownership, and middleware ordering are documented in
[RATE_LIMIT.md](RATE_LIMIT.md), with an [IP/account example](examples/rate-limit/main.km).
The optional [SQLite quota store](RATE_LIMIT.md#shared-sqlite-store) shares limits
across processes and restarts without changing the middleware/authentication API.
The optional [Redis quota store](RATE_LIMIT.md#shared-redis-store) shares the same
API, with verified TLS, atomic capacity/budget checks and fail-closed state validation.
The [notes example](examples/notes/README.md#shared-authentication-limits) enables
shared authentication/bootstrap quotas with one protected master-key setting,
checks persisted settings at startup, and refuses a missing or changed key.

Header, URL-encoded and bounded multipart form CSRF protection and session responsibilities are documented in
[CSRF.md](CSRF.md), with a [cookie/DI example](examples/csrf/main.km).

Session lifetimes, cookie policy, rotation, revocation, and the optional SQL
store are documented in [SESSIONS.md](SESSIONS.md), with a
[login/renewal/logout and form/flash example](examples/sessions/main.km).
The [notes shared-session configuration](examples/notes/README.md#shared-sessions-and-recent-authentication)
persists login, CSRF, flash and recent-authentication grants across processes
and restarts with a protected key setting.
Optional [account-wide logout](SESSIONS.md#account-wide-session-revocation)
revokes the current credential-bound user's stored sessions through memory or
SQL adapters. The notes endpoint adds CSRF, recent proof and attempt quotas.
SQL stores also offer [bounded expired-row pruning](SESSIONS.md#bounded-expired-row-cleanup),
with an explicit [notes maintenance command](examples/notes/README.md#session-cleanup).

Optional SQL connection ownership, provider startup, and transaction behavior are
documented in [DATABASE.md](DATABASE.md).
An optional [SQLite notes CRUD example](examples/notes/README.md) exercises the
provider and transactions against a file-backed database through JSON and HTML
routes backed by stored administrator/reader accounts and named policies.
An optional [PostgreSQL, MariaDB, and MySQL integration example](examples/sql-backends/README.md)
checks the same SQL boundary against disposable server databases.

Named routes and root-relative URL generation are documented in
[ROUTES.md](ROUTES.md), with a [runnable example](examples/named-routes/main.km).
`urlForQuery` adds escaped query arrays for filters/pagination; `queryAll` reads
repeated values without exposing the parser's internal array.
Named terminal catch-alls such as `/assets/*path` preserve hierarchy and escape
each segment, with explicit traversal/ambiguity and generation-size checks.
HTML views, layouts, and components are documented in [VIEWS.md](VIEWS.md),
with a [runnable example](examples/views/main.km).
The [HTML form workflow](FORMS.md) combines named routes, replaceable session
flash, typed feedback, CSRF, input restoration, and validation errors in a
runnable example.
The optional [message catalog](LOCALIZATION.md) selects a request locale and
translates validation errors and form notices, including basic plural forms.
The [file storage API](STORAGE.md) provides a replaceable contract and a local
backend for bounded binary files, with a validated multipart request flow.

## Requirements

- Kinmokusei v0.4.12 is the CI compiler. The framework minimum remains v0.4.10.
  Generated applications use published kinmokusei-log v0.2.1; the optional
  Vasest v0.1.1 integration requires v0.4.12. The complete local SQLite/React/race
  suite passes with published dependencies; see the [test matrix](tests/TEST_MATRIX.md).
- Use Go 1.26.12+ on the 1.26 branch or Go 1.27.5+ on newer supported release branches.

Framework sources and new projects declare the Go 1.25 language level. The
resolved HTTP dependencies require Go 1.26 or later, and HTML templates enforce
the patched runtime floor above.
Put the selected patched toolchain's `go` binary on `PATH` before invoking the
compiler. The test scripts use `go env GOROOT` to select that binary.

Kranbelk uses Gin v1.12.0. The CLI and test scripts honor `KEIKA` to select a
compiler executable. Native values use contract-aware storage, JSON snapshots,
and staged input adapters rather than unchecked generic Go interface writes.
The [compiler contract probes](tests/compiler_contracts/README.md) cover these
boundaries separately from the full framework suite.

HTTP values, filesystem paths, configuration collections, callback payloads,
and serialized data use `bstring`, preserving their previous byte-oriented
behavior. Scalar verified `string` arguments can still be passed to these APIs;
explicit collections and callback signatures must use `bstring`. Applications
can retain verified `string` in domain objects and use checked `string(raw)`
conversion when crossing from raw inputs into those objects.

## Current features

- Application and nested route groups
- Named application/group routes and root-relative URL generation with escaped path parameters
- HTML views with shared layouts/components, contextual escaping, and buffered rendering
- Replaceable file storage with a local backend, safe relative keys, bounded reads/writes, and optional public URLs
- Validated multipart upload requests that pass file bytes to the success handler for storage
- [Typed server-sent events](#server-sent-events) with heartbeats, client cancellation, and bounded writes
- GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS, and custom HTTP methods
- Controller method values as route handlers
- Result-returning routes with a shared application error handler
- Application and route-group middleware, including Result-returning middleware
- Request-scoped string values shared by middleware and controllers
- Application/group request IDs and structured access-log snapshots
- Explicit application/group CORS and security headers, opt-in [allowed request hosts](HTTP_POLICY.md#allowed-request-hosts), [HSTS](HTTP_POLICY.md#http-strict-transport-security), [CSP/nonces/report-only](HTTP_POLICY.md#content-security-policy-and-nonces), [Origin/Fetch Metadata guards](HTTP_POLICY.md#origin-and-fetch-metadata-protection), plus separate trusted-proxy IP configuration
- Typed authentication/authorization callbacks, reusable named policies, bearer extraction, and principals in request-scoped DI
- Session-bound header and URL-encoded form CSRF validation, token generation, and generic 403 refusals
- Explicit session stores, bounded memory sessions, persistent attributes, one-shot flash values, secure cookie defaults, idle/absolute expiry, and atomic ID/token rotation
- Explicit rate-limit keys/store adapters, bounded memory quotas, and 429/Retry-After responses
- Optional `database/sql` provider with startup ping, typed DI, bounded pool options, commit or rollback-only transactions, and shutdown ownership
- SQL dialect helpers for placeholders, safely quoted simple identifiers, basic equality-based CRUD statements, counts, and ordered offset pagination across PostgreSQL, MariaDB, MySQL, and SQLite
- Optional SQLite example with authenticated JSON and server-rendered HTML CRUD over the same repository
- Optional PostgreSQL, MariaDB, and MySQL driver integration with a local Compose setup and SQL backend CI matrix
- Path, query, header, cookie, request-method, client-IP, and request-path access
- Typed generic JSON responses and JSON, query, URI, and form request binding
- Opt-in strict JSON binding and application/group request-body size limits
- Request cancellation propagation and cooperative application/group deadlines
- Validation issue integration with `km-validate` or other JSON-serializable issue lists
- Text, status, redirect, header, and cookie responses
- Static directories and individual files at application or route-group paths
- Custom not-found and method-not-allowed handlers
- Read-only route metadata and current-route names for tooling and diagnostics
- Panic recovery enabled by default
- Configurable HTTP server timeouts/header limits and graceful application shutdown
- Typed runtime settings, generated dotenv configuration, and readiness checks
- Typed service keys, unified DEFAULT / REQUEST / TRANSIENT / INSTANCE registration, and explicit constructor injection
- Service providers, startup rollback, and HTTP/resource shutdown with a shared deadline
- [Typed parallel batches](QUEUE.md#parallel-batches) with bounded chunk reads, cooperative cancellation, and worker cleanup
- [Resumable SQL batches](QUEUE.md#using-generated-repositories) with atomic progress checkpoints on SQLite, PostgreSQL, MySQL, and MariaDB
- Explicit access to the underlying Gin context and engine
- In-process HTTP test client with GET, JSON POST, arbitrary methods, headers, explicit peer IPs, and a cookie jar
- `kranbelk` project and component generators
- [Development server source watching and restart](DEVELOPMENT.md) with `kranbelk serve --watch`
- API, server-rendered HTML, and React/TypeScript project presets

## Example

```ts
import { Application, Context, createApplication } from "kranbelk";
import go fmt from "fmt";

class GreetingController {
  public function show(context: Context): void {
    context.json(200, {
      message: "Hello, " + context.param("name") + "!",
    });
  }
}

function main(): void {
  const app: Application = createApplication();
  const greetings = new GreetingController();

  app.get("/health", (context: Context): void => {
    context.json(200, { status: "ok" });
  });
  app.group("/api").get("/hello/:name", greetings.show);

  const [runError] = app.run("127.0.0.1:8080");
  if (runError != nil) {
    fmt.Println("server stopped:", runError);
  }
}
```

The complete example is in [`examples/hello/main.km`](examples/hello/main.km).
It also includes `POST /api/echo`, accepting a strict JSON DTO with a `message`
field. The example limits API request bodies to 1024 bytes.

`Context` provides `bindJSON<T>`, `bindQuery<T>`, `bindURI<T>`, and
`bindForm<T>`. Each accepts a reusable `RequestInput<T>` adapter and returns a
new `Result<T>` value; invalid input returns an error without writing a response.
The adapter reads fresh raw storage and constructs checked native values. See
[request input adapters](REQUEST_VALIDATION.md) for a complete example. Concrete
Go readers can retain Gin's `form`, `uri`, and `binding` tag policies.

`bindJSONStrict<T>` rejects unknown fields (including nested fields), trailing
non-whitespace data, and a second JSON value. Concrete readers apply Gin's
binding validator before returning their raw DTO. It returns an error without
writing a response, just like ordinary
binding. Handle malformed input explicitly as 400 rather than propagating it
to the generic 500 handler:

```ts
const [input, bindError] = context.bindJSONStrict(inputEchoInput());
if (bindError != nil) {
  context.json(400, { error: "invalid_json" });
  return;
}
context.json(200, input);
```

Strict binding does not modify global Gin decoder settings or change
`bindJSON`. Standard Go JSON behavior still applies to duplicate keys and
case-insensitive field matching. Do not use a partially decoded DTO after a
binding failure.

## Static files

Static assets can be mounted on the application or a route group:

```ts
app.staticFiles("/assets", "frontend/dist/assets");
app.staticFile("/favicon.ico", "frontend/dist/favicon.ico");
```

Both methods also exist on `RouteGroup`. Gin serves GET and HEAD requests and
disables directory listings for `staticFiles`.

[FrontendBundle](FRONTEND.md) loads bounded public build output into an immutable
snapshot. Its `index` and `serve` Result handlers support explicit page routes
and `notFoundResult`, with content ETags, HEAD/ranges/conditional requests,
hidden-file/source-map filtering, and public symlink refusal.

## Request-body limits

`Application.limitBody(maxBytes: int64)` and `RouteGroup.limitBody(maxBytes:
int64)` install a size-limit middleware and return `Result<void>`. Register
the limit before the routes it protects. There is no implicit body-size limit.

```ts
const api = app.group("/api");
const [limitError] = api.limitBody(1048576); // 1 MiB
// Handle configuration failure before registering or serving routes.
api.post("/upload", uploadController.store);
```

The limit counts raw request-body bytes, not Unicode characters or decompressed
content. Zero allows only an empty body; a negative limit fails without
installing middleware. The exact limit is accepted. A declared Content-Length
above the limit is rejected without reading the body. Otherwise the middleware
reads through a bounded reader, including for chunked or unknown-length
requests, before downstream handlers run. Oversized input receives 413 with
`{"error":"payload_too_large"}` and cannot reach the controller. Other read
errors use the application error handler. Already-written responses are not
replaced.

Accepted bodies are buffered and replayed for subsequent binding or raw reads.
This deliberately uses memory proportional to the configured limit per active
request; choose limits for your application's concurrency and upload sizes.
The middleware is not a streaming-upload API or a replacement for HTTP server
timeouts. Nested limits apply cumulatively, so a group cannot loosen an
application limit. Group limits do not affect routes outside the group.

## Request cancellation and deadlines

`Context.requestContext()` returns the native Go request context for service,
database and HTTP calls. It preserves parent values and client-disconnect
cancellation. `Context.checkCanceled(): Result<void>` returns the original
cancellation/deadline error without writing or aborting; use `?` to stop a
Result handler or handle the error explicitly.

`Application.requestTimeout(duration)` and `RouteGroup.requestTimeout(duration)`
install cooperative deadline middleware and return `Result<void>`. Register it
before protected routes. A non-positive duration fails without installing
middleware; there is no implicit request deadline. Nested middleware and parent
contexts always retain the earliest deadline. Group deadlines do not affect
outside routes.

```ts
import go time from "time";

const [timeoutError] = app.requestTimeout(5 * time.Second);
// Handle timeoutError before registering routes.
app.getResult("/work", (context: Context): Result<void> => {
  context.checkCanceled()?;
  // Pass context.requestContext() to context-aware DB/HTTP/service calls.
  context.text(200, "completed");
  return ok();
});
```

An expired context receives 504 with `{"error":"request_timeout"}` before the
controller if already expired, or after downstream handlers return otherwise.
Already-written responses are preserved. Timeout responses are direct responses,
not replaceable through `onError`. A pre-canceled request skips downstream
handlers and forwards its cancellation error to the ordinary application error
handler (generic 500 by default); a disconnected client may no longer receive
that response. Other service errors retain the normal error handling behavior.
The derived context is canceled at the end of the middleware to release its timer;
do not retain it for background jobs intended to outlive the request.

This is **cooperative**, not a forced interruption: handlers run synchronously
and must observe cancellation. Middleware cannot stop arbitrary blocking work,
interrupt body reads, or retract a committed/streaming response. Context-aware
operations must receive `requestContext()`, rather than `context.Background()`.
Configure HTTP read/write timeouts separately for transport-level limits.

## Server-sent events

Use `Context.streamEvents` on a GET route to send typed JSON events to a browser
`EventSource`. Complete authentication and authorization in middleware or in the
handler before opening the stream.

```kinmokusei
struct ReportProgress {
  public processed: int;
  public total: int;
}

app.getResult("/reports/events", (context: Context): Result<void> => {
  return context.streamEvents(defaultEventStreamOptions(), (stream: EventStream): Result<void> => {
    return stream.sendWithID("progress", "report-42.120",
      ReportProgress { processed: 120, total: 500 });
  });
});
```

`stream.send(name, value)` also sends an event without assigning an ID. An empty
name sends the default `message` event. Names use the named-route character set.
IDs accept 1–128 ASCII letters, digits, underscores, dots, colons, or hyphens.
`stream.lastEventID()` returns the validated `Last-Event-ID` header or an empty
string on a fresh connection. Duplicate or invalid values receive 400 before
the producer runs. Use the ID to look up the client's position in your own
event source after checking access to it.

The framework flushes a comment when it opens the stream, writes and flushes
each frame synchronously, and serializes those writes with the heartbeat. The
producer can use regular function calls and passes `stream.context()` to any
operation that should stop with the connection. The producer owns the response
until it returns. It sends events through the stream and leaves the HTTP writer
to the framework. Go's HTTP/1 and HTTP/2 server writers support these controls.
Custom HTTP writers must preserve the underlying flush errors and deadlines.
Test streaming over a real local HTTP connection.

The defaults are five seconds per write, five minutes per stream, and a
heartbeat every 15 seconds. Set `heartbeatInterval` to zero to disable it.
Each write uses the earlier of its own deadline and the stream context's deadline,
then clears the write deadline after a successful flush. This lets the stream
outlive the ordinary HTTP `WriteTimeout` while putting a limit on each write.
One event can encode up to 1 MiB of JSON. Use small event payloads so encoding
also fits your memory budget. The stream sends `Cache-Control: no-store, no-transform`
and `X-Accel-Buffering: no`. Reverse proxies must allow streaming to deliver frames
as they arrive.

### Sharing batch progress

Create one `LiveFeed<BatchProgress>` for a batch and use it from its worker and
from the authorized SSE route. In this example the batch reader returns account
IDs and the processor updates each chunk.

```kinmokusei
const progress = createLiveFeed<BatchProgress>("progress", 32)?;

app.getResult("/reports/events", (context: Context): Result<void> => {
  return progress.stream(context, defaultEventStreamOptions());
});

const runReportBatch = (jobContext: contextpkg.Context): Result<void> => {
  defer progress.close();
  return runBatchWithProgress<uint64>(jobContext,
    BatchOptions { chunkSize: 100, parallelism: 8 },
    readAccountIDs, updateAccounts,
    (counts: BatchProgress): Result<void> => { return progress.publish(counts); });
};
```

`runBatchWithProgress` reports cumulative `completedChunks` and `completedItems`
after each successful processor return. It serializes the progress callbacks so
counts are delivered in increasing order. The job context governs the batch,
and each viewer has its own request context and write deadline.

Each feed is local to its process. It encodes a snapshot once and keeps the
latest encoded frame, up to 64 KiB. A new subscriber receives the current
snapshot. A slow connection can skip intermediate snapshots and receive the
latest one when it is ready to write again. Set a per-feed limit of 1–256
connections. Additional connections receive 503 until a slot becomes free.
Call `close()` when the owner finishes. Active viewers can receive the final
snapshot before ending, and subsequent requests receive 204 to end browser
reconnection. To serve the final snapshot to viewers who connect after
completion, call `finish(value, id)` with a valid SSE event ID. It sends and
retains one final snapshot for the lifetime of the feed. Reconnecting with
that ID receives 204. Store batch results separately when they must remain
accessible after a process restart.

#### Sharing progress across processes

SQL batches can stream their [committed checkpoints directly](QUEUE.md#stream-committed-batch-progress).
Dashboards can stream [a selection of batches on one connection](QUEUE.md#stream-progress-for-selected-batches).

For a separate worker and Web server, use `SharedLiveFeed<T>` with the same
[shared cache](CACHE.md) and job-run key in each process. SQLite, the portable
SQL cache, and the Redis cache all use the `CacheStore` adapter. Apply the
selected adapter's normal configuration and migrations first.

```kinmokusei
const options = defaultSharedLiveFeedOptions("account-report-run-42", "progress");
const progress = createSharedLiveFeed<BatchProgress>(cache, options)?;

// Worker progress callback and successful completion.
progress.publish(jobContext, BatchProgress { completedChunks: 2, completedItems: 200 })?;
progress.finish(jobContext, BatchProgress { completedChunks: 5, completedItems: 500 })?;
```

On the Web process, run `progress.relay(serverContext)` as an owned background
task while the server is listening. The protected GET route calls
`progress.stream(context, defaultEventStreamOptions())`. The relay polls once
per feed, updates the in-process snapshot, and shares it with all viewers in
that process. Call `progress.close()` during shutdown to stop the relay and
close its streams. A store error returns to the relay owner, which can retry
the relay. An observed completion or expiration closes the feed.

Use a fresh, application-qualified key per job run with one publishing worker.
Each successful `publish` or `finish` refreshes the TTL. Choose a TTL longer
than the longest expected interval between progress updates. Defaults are a
one-second poll interval and ten minutes of retention. The store uses the
`kranbelk.live-feed` namespace and accepts snapshots of up to 65,000 JSON bytes.
Clients can see the latest snapshot while the feed is active. Keep final job
results in durable application storage when they need to outlive the feed.

## Server configuration and shutdown

Create a server with `app.server(defaultServerOptions(address))`. The returned
`Server` keeps the application's HTTP handler and provides `run`, `serve`,
`shutdown`, `close`, `runUntil`, `serveUntil`, and `native`.

| `ServerOptions` field | Default |
| --- | --- |
| `address` | The supplied listen address |
| `readTimeout` | 30 seconds |
| `readHeaderTimeout` | 5 seconds |
| `writeTimeout` | 30 seconds |
| `idleTimeout` | 60 seconds |
| `maxHeaderBytes` | Go's default (1 MiB) |

Options are copied when the server is created. A blank address or negative
timeout/header limit is a configuration error. Zero values retain Go HTTP
semantics: zero read/write timeouts disable those deadlines, while a zero
header/idle timeout falls back to the read timeout and a zero header-size
limit uses Go's default. Adjust read/write deadlines for long uploads and raw
streaming responses. `Context.streamEvents` applies its own write deadline to
each SSE frame. Handler work stops cooperatively through its context.
Configure routes, middleware, options, and any `native()` customization before
starting the server.

`runUntil(context, grace)` listens until a context is canceled or startup
fails. On cancellation it stops accepting requests and waits for active HTTP
requests within the positive grace period. It waits for this drain before
returning, rather than returning as soon as the listener closes. A grace-period
failure forces a connection close and returns the shutdown error. A context
already canceled before the call returns its error without starting the server.
`serveUntil(listener, context, grace)` provides the same behavior for a supplied
listener. A listener remains caller-owned if preflight fails; once serving
begins, the HTTP server owns its closure.

```ts
import { createApplication, defaultServerOptions } from "kranbelk";
import go contextpkg from "context";
import go os from "os";
import go signal from "os/signal";
import go syscall from "syscall";
import go time from "time";

function start(): Result<void> {
  const app = createApplication();
  // Register the application's routes and middleware here.
  let options = defaultServerOptions("127.0.0.1:8080");
  options.readHeaderTimeout = 3 * time.Second;
  const server = app.server(options)?;
  const [stopContext, stop] = signal.NotifyContext(contextpkg.Background(), os.Interrupt, syscall.SIGTERM);
  defer stop();
  server.runUntil(stopContext, 10 * time.Second)?;
  return ok();
}
```

For manual lifecycle control, `run()` or `serve(listener)` blocks until serving
stops; normal `http.ErrServerClosed` exits are successful Results. Invoke
`shutdown(context)` from another task to stop gracefully. A manual shutdown
timeout does **not** force connections closed; the caller can choose whether to
follow with `close()`. `close()` is the immediate-stop operation. Nil native
servers, listeners, and shutdown contexts are rejected by the applicable APIs;
listener/context checks also reject Go interfaces containing typed nil values.
Closed HTTP servers cannot be restarted: create a new `Server` for a new run.

Shutdown follows Go's HTTP lifecycle: it does not wait for hijacked/WebSocket
connections or application-owned background jobs. Handlers and jobs remain
responsible for observing cancellation. Use one lifecycle owner for managed
`runUntil`/`serveUntil` calls rather than mixing them with external shutdowns.
The original `app.run(address)` remains available with its original Gin behavior;
it does not acquire the defaults above. Newly generated applications and the
hello example use configured servers, handle SIGINT/SIGTERM, and allow a
10-second graceful stop.

## HTTP policies

`app.allowedHosts(["app.example"])?` restricts request authorities before routing,
including automatic redirects. It is opt-in; use `testClient().forHost(...)` to
select the host in application tests and `app.handler()` for custom HTTP servers.

Application and route-group CORS use explicit origin, method, and header lists.
Preflight succeeds with 204 and bypasses later handlers; unsupported requests
receive 403. Group policies need a matching OPTIONS route. Trusted-proxy settings
accept IPs/CIDRs and retain the previous policy when validation fails.

Security-header middleware is opt-in on manually created applications. Generated
applications install nosniff, DENY frame options, and strict-origin-when-cross-origin
referrer policy through their `http-policy` provider. CSP and Permissions Policy
remain explicit application choices.

See [HTTP policies](HTTP_POLICY.md) for configuration, routing scope, and the
[runnable example](examples/http-policy/main.km).

## Services and application lifecycle

Typed service keys, explicit constructor factories, singleton and request scopes,
and provider hooks are available through `Container` and `Kernel`. Startup validates
missing dependencies, cycles, and scope violations before serving. Managed shutdown
drains HTTP requests and then closes provider resources in reverse order within one
shared grace period.

See [Services and application lifecycle](SERVICES.md) for the contracts and the
[runnable injection example](examples/services/main.km). Generated applications
configure logging and routes in `app/providers.km`; controller and service generators
also emit optional provider factories.

## Runtime configuration

`defaultRuntimeOptions()` returns the default listen address
`127.0.0.1:8080`, the server defaults above, and a 10-second shutdown grace.
`runtimeOptionsFrom(values)` converts a `Map<bstring, bstring>` to typed
`RuntimeOptions { server, shutdownGrace }`, without reading or modifying
the process environment. Unknown keys are ignored.

Generated projects include `app/config.km`, `.env.example`, and an explicit
`kinmokusei-env` dependency. Their `loadRuntimeOptions(path, overrides)`
composes defaults → optional dotenv file → selected process variables →
explicit overrides. It does not modify the process environment. Copy
`.env.example` to `.env` to customize local settings; `.env` is ignored by Git.
A missing file uses defaults, while parse and other I/O errors fail startup.

| Key | Default | Accepted values |
| --- | --- | --- |
| `KRANBELK_ADDRESS` | `127.0.0.1:8080` | Non-blank listen address; listen failures are reported at startup |
| `KRANBELK_READ_TIMEOUT` | `30s` | Non-negative Go duration |
| `KRANBELK_READ_HEADER_TIMEOUT` | `5s` | Non-negative Go duration |
| `KRANBELK_WRITE_TIMEOUT` | `30s` | Non-negative Go duration |
| `KRANBELK_IDLE_TIMEOUT` | `60s` | Non-negative Go duration |
| `KRANBELK_MAX_HEADER_BYTES` | `1048576` | Non-negative integer |
| `KRANBELK_SHUTDOWN_GRACE` | `10s` | Positive Go duration |

Defaults apply only to absent keys. An explicitly empty or invalid value
fails instead of silently falling back. Zero server timeouts/header limits
keep the Go HTTP semantics described above; zero shutdown grace is rejected.
Generated `kranbelk serve --address` supplies an explicit process variable,
so that address takes precedence over `.env`. Route listing and smoke tests
do not start a server or validate its runtime settings.

## Request IDs, access logs, and readiness

Register `app.requestIDs(false)` or `group.requestIDs(false)` before routes
to generate a cryptographically random ID for each request. It is available
through `context.requestID()` and the response's `X-Request-ID` header.
The Context method returns an empty string when the middleware is absent.
Nested ID middleware keeps an ID already assigned by its parent.

Incoming IDs are ignored by default. Pass `true` only when trusting the
upstream source: a single header containing 1–128 ASCII letters, digits,
`.`, `_`, or `-` is accepted; invalid or multiple values generate a new ID.

`app.onRequestLog((entry: RequestLog): void => { ... })` registers a sink
for requests that execute Gin's handler chain. `clearRequestLog()` or
`onRequestLog(null)` disables it. Configure the sink before serving; it is called
synchronously and can be
called concurrently by different requests. The sink owns its error handling
and must not panic. Result errors, recovered route panics, and custom error
responses are observed after their HTTP status has been determined.

Each snapshot contains `requestID`, `method`, `route`, `routeName`, `status`, `bytes`,
`duration`, `errorCount`, `deadlineExceeded`, and `canceled`. The route is the
registered pattern, such as `/users/:id`, and is empty for unmatched requests.
`routeName` is the registered name, or empty for anonymous and unmatched routes.
It is also available to middleware and handlers through `context.routeName()`;
see [route metadata](ROUTES.md#route-metadata) for snapshots and named CLI output.
Snapshots do not include parameter values, query strings, headers, bodies, or
error messages. `bytes` counts body bytes written when the handler chain ends;
it excludes Gin's later default 404/405 body and transport overhead. Gin's
automatic path redirects bypass that chain and do not produce snapshots.
Deadline-timer cleanup is not reported as client cancellation.

For local development, `createRequestProfiler(options)` and
`app.profileRequests(profiler)` retain a bounded metadata history alongside the
existing logger. Defaults disable recording; enabled options require an explicit
`development` environment label. Snapshots omit request IDs, raw URLs, bodies,
headers and error messages, and registration adds no diagnostic HTTP route.
See [request profiling](PROFILING.md) for bounds, lifecycle and configuration.

`profiler.renderHTML()` creates an offline summary and history table for an
enabled development collector. It escapes labels and uses no JavaScript or
external resources. Exporting a file remains explicit; see
[HTML reports](PROFILING.md#offline-html-report) for the demo export command.

`profiler.handler(authorize)` provides an explicitly mounted GET inspector for
authenticated developers. It requires an active development collector, an actual
loopback peer and loopback Host, rejects foreign browser contexts, and sends
no-store/CSP policies. Reloading gets a current snapshot without recording the
inspector itself; ordinary access logging continues. See the
[HTTP inspector contract](PROFILING.md#authenticated-loopback-http-inspector).

For optional automatic updates, use `handlerWithOptions` with
`RequestProfileHTTPOptions { refreshSeconds: 2 }`. Polls repeat authorization,
pause in hidden tabs and stop on failure or collector close. The fixed script
uses a per-response CSP nonce; the default view stays script-free. See
[automatic updates](PROFILING.md#automatic-updates) for limits and browser tests.

`DevelopmentErrorPage` provides optional authenticated local HTML errors through
`app.onError(page.handle)`. Explicit development configuration and an
application-selected diagnostic description are required. JSON clients and
unauthorized/remote requests keep a generic 500; raw errors, source files and
request values are not added automatically. See
[development error pages](DEVELOPMENT.md#authenticated-development-error-pages).

For forgotten passwords, `PasswordResetBroker` coordinates a 256-bit expiring
ticket, digest-only storage, password policy/hashing and an atomic store callback.
Its store owns credential-version rotation and single-use consumption. The
framework installs no recovery route or mail flow; see the
[password reset protocol](AUTHENTICATION.md#password-reset) and native example.
The notes example adds a durable SQLite adapter and optional
[redemption endpoint](examples/notes/README.md#redeem-a-password-reset-token).
Its optional [HTML form](examples/notes/README.md#html-password-reset) accepts
body-only secrets and uses CSRF, confirmation, shared quotas and PRG without
restoring token/password values into error pages.
`PasswordResetMailer` adds credential-pinned private delivery through an application-confirmed
destination resolver and an existing mail transport, with a fixed HTTPS URL,
body-only token and deadline bounded by the ticket. See
[private reset mail](AUTHENTICATION.md#private-reset-mail-delivery).
Notes also provides persistent address binding/atomic revocation and optional
[private SMTP configuration](examples/notes/README.md#configure-private-reset-mail).
Its [self-removal API](examples/notes/README.md#remove-your-reset-address) requires
session/CSRF and fresh password/MFA proof; supported address mutations commit
with their audit when configured. A separate [new-address confirmation protocol](AUTHENTICATION.md#confirming-a-new-recovery-address)
and notes private service verify current password/MFA at both steps before atomic
publication. Optional [authenticated enrollment APIs](examples/notes/README.md#authenticated-address-enrollment-api)
connect SMTP and shared account/destination/total send budgets. Its optional
[HTML forms](examples/notes/README.md#html-recovery-address-enrollment) share those
controls and use fixed PRG URLs with blank secret fields. The example's bounded
[recovery proof cleanup](examples/notes/README.md#recovery-proof-cleanup) preserves
live proof, bindings and audit history. Anonymous reset issuance/privacy controls
and change notifications remain application-owned.

Generated apps install request IDs and include `app/logging.km`, which connects
snapshots to `kinmokusei-log` JSON output on standard output. It uses INFO for
successful responses, WARN for 4xx, and ERROR for 5xx or recorded errors.
The `route_name` field contains the configured route name, or an empty string.
Change this module to select a writer, format, level policy, or additional
application logging. A log-write error is reported on standard error without
replacing the HTTP response. Route listing and smoke tests remain quiet.

The generated `/health` route is liveness: it reports that the HTTP application
can respond. Use `Application.readiness(path, check)` or
`RouteGroup.readiness(path, check)` to check application dependencies separately:

```ts
import go contextpkg from "context";

const [registrationError] = app.readiness("/ready", (request: contextpkg.Context): Result<void> => {
  // Pass request to your context-aware dependency checks here.
  const err = request.Err();
  if (err != nil) { return fail(err); }
  return ok();
});
```

Handle registration errors before serving. Paths must start with `/` and the
check must not be nil. Ordinary Gin route-conflict rules still apply.
A successful check sends 200 with `{"status":"ready"}`; a failed check sends
503 with `{"status":"not_ready"}` and records the error without exposing its
message. This committed response is not replaced by `onError`. Checks receive
the native request context and run synchronously; configure cooperative request
deadlines and use context-aware dependency operations. No readiness endpoint or
dependency checks are installed implicitly.

## Request validation

`Context.validate<T>(issues: T[]): Result<void>` connects an issue list to an
HTTP response. An empty list succeeds without changing the response or handler
chain. A non-empty list sends status 422 with
`{"error":"validation_failed","issues":[...]}`, aborts the handler chain,
and returns an error so a Result handler can stop with `?`.

For request-level validation, use `validatedJSONRequest`,
`validatedQueryRequest`, `validatedURIRequest`, or `validatedFormRequest`.
They bind a fresh typed DTO, run rules, and invoke the route's business handler
only for valid input. The [request validation guide](REQUEST_VALIDATION.md)
documents response behavior, form redirects, CSRF, lookup callbacks, and
bounded multipart uploads.

Use the standalone `km-validate` library for validation rules; Kranbelk does
not duplicate its rules or require that library in applications that do not
use it. Add it to your application with
`keika deps add github.com/puffball1567/km-validate@v0.3.0`, then:

```ts
import { Context, validatedJSONRequest } from "kranbelk";
import { Issue, newValidator } from "km-validate";

struct Registration { public Name: string; public Email: string; }

const register = validatedJSONRequest<Registration, Issue>(
  registrationInput, // Define once with createRequestInput; see REQUEST_VALIDATION.md.
  (context: Context, input: Registration): Result<Issue[]> => {
    const validator = newValidator();
    validator.required("name", input.Name)?;
    validator.email("email", input.Email)?;
    return ok(validator.all());
  },
  (context: Context, input: Registration): Result<void> => {
    context.json(201, { name: input.Name });
    return ok();
  })?;
app.postResult("/register", register);
```

In v0.2.0, `requiredIf` and related rules handle conditional fields;
`arrayLength` and `each` validate collections with indexed issue paths;
`file` checks file bytes and detected MIME type; and `unique` / `exists`
accept application-owned lookup callbacks. Return `validator.all()` from the
request rules callback, or pass it to `context.validate` in a custom route.
Read uploads with an application body limit before calling `file`, and use parameterized, request-aware database
queries in lookup callbacks. Lookup failures propagate as server errors rather
than becoming validation issues.

Rule configuration errors propagate as internal errors; ordinary invalid
input becomes 422. Issue order, messages, and JSON field names are preserved.
Only include messages safe to send to a client, not passwords or other secrets.
Lists that cannot be serialized return an error without writing a response;
the default Result error handler then returns a generic 500. Already-written
responses are preserved. The 422 response is committed directly, so `onError`
does not replace it; customize validation presentation by handling the issue
list yourself instead of calling `validate`.

## Result routes and errors

Use `getResult`, `postResult`, `putResult`, `patchResult`, `deleteResult`,
`headResult`, or `optionsResult` for handlers returning `Result<void>`. Both
`Application` and `RouteGroup` provide these methods; `handleResult` supports
custom HTTP methods. A successful handler returns `ok()`, and a failed handler
returns `fail(err)` or propagates an error with `?`.

```ts
app.getResult("/health/detail", (context: Context): Result<void> => {
  context.json(200, { status: "ok" });
  return ok();
});
```

A returned error aborts the handler chain. If the response is not yet written,
the default error handler sends status 500 and
`{"error":"internal_server_error"}` without exposing the error message.
Configure `app.onError((context: Context, err: error): void => { ... })` before
serving requests to map application errors to appropriate HTTP responses.
Groups created by the application share this handler.
`app.onError(null)` restores the default handler. Go callers can pass `nil`
to reset either the error handler or the request log sink. The same error handler
receives the last error added to the native Gin context.

Already-written responses are not replaced, and the error handler is not called
for those responses. Panics continue to use Gin recovery rather than this
Result error path. Existing void-returning routes remain available.

`Application.useResult` and `RouteGroup.useResult` accept middleware returning
`Result<void>` and use the same error handling. Return `ok()` to continue the
handler chain, or propagate a failed operation with `?` to abort it. Call
`context.next()` explicitly when the middleware needs work after downstream
handlers have completed. Register middleware before the routes it protects.

```ts
app.group("/account").useResult((context: Context): Result<void> => {
  const actor = resolveActor(context)?; // Application-specific authentication.
  context.setRequestString("actor", actor)?;
  return ok();
}).getResult("/profile", (context: Context): Result<void> => {
  const actor = context.requestString("actor")?;
  context.json(200, { actor: actor });
  return ok();
});
```

Middleware can pass request-scoped string values to downstream controllers
with `context.setRequestString(name, value)`. Controllers retrieve them with
`context.requestString(name)`. Both return `Result`; a blank name, missing
value, or non-string value is an error. Values do not persist between requests.

## HTTP tests

`app.testClient()` sends requests directly to the application without opening a
network listener. Its `get`, `postJSON`, and `request` methods return
`Result<TestResponse>`. A response exposes `status()`, `body()`, and `header(name)`.
For example:

```ts
const [response, requestError] = app.testClient().get("/health");
if (requestError != nil) {
  // Handle the invalid test request.
} else if (response.status() != 200) {
  // Report an unexpected HTTP response.
}
```

`postJSON` sets `Content-Type: application/json`. `request` accepts a Kinmokusei
`Map<bstring, bstring>` of request headers. Targets must be application paths
beginning with `/`; external URLs and malformed methods return errors. The
client keeps a cookie jar across its requests, allowing login and logout flows
to be tested. Each `app.testClient()` call creates an isolated jar; an explicit
`Cookie` request header overrides automatic cookies for that request. Cookie
path, expiry, and `Secure` attributes are respected. The in-process client uses
HTTP, so it does not send `Secure` cookies.

For component feature tests, explicitly install `createTestAuthenticator<T>` in
the test application's authentication middleware, then use
`app.testClient().actingAs<T>(key, principal)` and `client.asGuest()`.
Authorization and request-scoped DI still run; real HTTP credentials cannot
supply this test identity. See [authenticated feature tests](TESTING.md#authenticated-requests)
for client isolation, cookie behavior and fixture ownership.

The client can be used inside Vasest test cases. Generated projects remain runnable
without Vasest: `kranbelk test` type-checks the app and executes a smoke test
that checks the route table plus actual `/`, `/health`, 404, and 405 HTTP
responses. Vasest suites can be added separately as `tests/*.test.km` files.
Configure the Vasest library as a Kinmokusei dependency in the application,
and install its runner on `PATH`. Then `kranbelk test --vasest`
runs those suites after the smoke test. A failing smoke test prevents the
Vasest run; a failing Vasest run makes the command fail.

## Command-line tools

Build the framework command from this repository:

```sh
keika build -o build/kranbelk cmd/kranbelk/main.km
```

Create an API project or a project with a Vite/React frontend:

```sh
build/kranbelk new example-api --module example.com/acme/example-api
build/kranbelk new example-web --module example.com/acme/example-web --preset react
build/kranbelk new example-html --module example.com/acme/example-html --preset html
build/kranbelk new example-db --module example.com/acme/example-db --database sqlite
```

`--database sqlite|postgres|mariadb|mysql` generates the SQL/GORM provider,
connection settings, and typed DI keys; the default `none` adds no ORM dependencies.
See [database-enabled projects](ORM.md#database-enabled-projects) for DSNs and
pool ownership. Run `serve` or the built executable from the project root to
load `.env` and resolve relative database paths.

Inside a generated project, the command supports the following workflows:

```sh
kranbelk make controller Admin/User
kranbelk make model User
kranbelk make entity User --table users --fields 'name:string:required,email:string:unique,active:bool,nickname:string:nullable'
kranbelk make entity Document --table documents --fields 'title:string:required' --optimistic-lock
kranbelk make model Account --orm gorm --fields 'name:string:required,email:string:unique'
kranbelk make model Team --orm gorm --table teams --migration --backend postgres --fields 'name:string:required' --has-many 'Members:Member:TeamID'
kranbelk make model Member --orm gorm --table members --migration --backend postgres --belongs-to Team --references 'Team:teams'
kranbelk make seeder Accounts
kranbelk make job Reports/Send
kranbelk make task Reports/Generate
kranbelk make request CreateReport --fields 'title:string,count:int'
kranbelk make request Search --source query --fields 'term:string,limit:int'
kranbelk make request Draft --source form --fields 'title:string,count:int'
kranbelk make request Item --source uri --fields 'id:uint64'
kranbelk make service Billing
kranbelk make middleware Auth
kranbelk make migration add_status_to_accounts
kranbelk make migration create_logs --backend postgres --table logs --fields 'message:string:required'
kranbelk make migration create_events --backend postgres --table events --blueprint
kranbelk make migration add_category --backend postgres --table events --blueprint --alter
kranbelk migrate:compile --backend postgres
kranbelk migrate:compile --backend postgres --verify
kranbelk migrate
kranbelk migrate --precompiled
kranbelk migrate:status
kranbelk migrate:rollback
kranbelk migrate:rollback --precompiled
kranbelk db:seed --environment development
kranbelk queue:work
kranbelk queue:work --once --shutdown-grace 10s
kranbelk queue:work --max-jobs 100 --shutdown-grace 10s
kranbelk schedule:list
kranbelk schedule:work
kranbelk schedule:work --once
kranbelk routes
kranbelk test
kranbelk test --vasest
kranbelk build
kranbelk serve --address 127.0.0.1:8080
```

The [HTML preset](VIEWS.md#generated-html-application) generates a layout, typed
controller/page data and server-rendered routes, with JSON health, CSP and
no-store responses. It uses no frontend toolchain; deploy its `resources/views`
with the executable and run from the application root.

SQLite project presets also generate `app/outbox.km`. Install the SQL printed by
`kranbelk outbox:schema` through application migrations, configure its delivery
handler, then run `kranbelk outbox:work` or `kranbelk outbox:work --once`.
Failed jobs can be inspected with `kranbelk outbox:failed --limit 20` and manually
requeued with `kranbelk outbox:retry --id ID --receipt RECEIPT`.
See [Outbox lifecycle and shutdown](OUTBOX.md#polling-worker-and-cli) and
[failed-job administration](OUTBOX.md#failed-job-inspection-and-manual-replay).

Component names may include namespaces such as `Admin/User`. Generated files
never overwrite existing files unless `--force` is passed. Project creation is
transactional, so a failed generation does not leave a partial target directory.
The `--blueprint` command creates an editable `.km` migration. Define the
table inside `up` with methods such as `table.string("name").required()` and
`table.belongsTo("Team", "teams")`, then define `down` with `dropTable`.
For existing tables, `--alter` generates an `alterTable` file with methods for
adding and dropping columns, indexes, foreign keys, and renaming columns or
tables. New columns can specify typed defaults such as
`table.string("status").required().defaultString("pending")`. Edit both `up`
and `down` before applying it. Existing columns can use
`table.defaultString("status", "active")` and `table.dropDefault("status")`.
`migrate:compile` produces reviewable SQL. `--verify` checks that committed SQL
matches its blueprint; `migrate --precompiled` applies the release SQL without
running or rewriting blueprints. Migration execution uses the optional
`golang-migrate` executable and `KRANBELK_MIGRATION_DATABASE_URL`. See
[MIGRATIONS.md](MIGRATIONS.md).
The seed command runs an application-owned entrypoint; see [SEEDING.md](SEEDING.md).
Background commands build and run `app/worker.km` or `app/scheduler.km`.
Configure their queues, handlers, and schedules before use. The generated
worker's memory queue is confined to its process. See [QUEUE.md](QUEUE.md#worker-command)
and [SCHEDULER.md](SCHEDULER.md#scheduler-command) for one-shot and shutdown behavior.

The React preset creates frontend source and configuration but does not install
Node packages. Package installation remains explicit and can use the user's
preferred package manager.

The generated React page loads a greeting from `GET /api/hello`, with loading
and failure messages. Start the backend with `kranbelk serve`, then run
`npm install` and `npm run dev` inside `frontend/`. Vite proxies `/api` to
`http://127.0.0.1:8080`; update `frontend/vite.config.ts` if the backend uses
another address.

After installing dependencies, `kranbelk serve --watch --frontend` starts both
development servers from the project root. Backend edits restart only the backend;
an independent server exit stops its peer. Use `serve --frontend` for one backend
build alongside the frontend. See [development server lifecycle](DEVELOPMENT.md#frontend-development-server)
for script validation, executable selection and shutdown ownership.

Build assets with `kranbelk assets:build` from the project root after installing
the Node dependencies. `kranbelk build --frontend` builds assets first, then the
backend; a frontend failure skips backend compilation. See [build commands](DEVELOPMENT.md#frontend-asset-builds)
for executable selection, validation, and shutdown behavior. Serve `frontend/dist`
through your web server or an explicit Kranbelk static-file configuration,
and route `/api` to the backend on the same origin. Ordinary `kranbelk build`
builds the backend alone. Mount the assets directory
with `staticFiles` and the HTML entry with `staticFile` when serving through
Kranbelk, or use [FrontendBundle](FRONTEND.md) for a bounded snapshot. Client-side
pages can register its `index` handler explicitly; the preset installs no SPA
catch-all.

New React presets include `app/frontend.km`. Set `KRANBELK_FRONTEND_DIR=frontend/dist`
in `.env` or the process environment after building to enable the generated
home page and asset delivery. Process values take precedence; missing settings
keep the original JSON home. Invalid settings/output stop startup and fail route
listing/smoke tests. See [React preset wiring](FRONTEND.md#generated-react-applications).

Generated smoke tests require GET `/` and GET `/health`, validate their default
responses, and check 404/405 behavior. They allow additional routes and do not
depend on route-table ordering. The missing-route probe uses
`/__kranbelk_smoke_missing__`; reserve that path in applications using the
generated test. Adapt `tests/smoke.km` when intentionally changing the default
home, health, or fallback behavior.

## Design direction

Kranbelk owns the web-application experience: controllers, middleware,
configuration integration, dependency injection, validation integration,
errors, and application lifecycle. The full-stack goal also includes persistence,
server-rendered views and forms, persistent session adapters and credential
verification, events, queues, shared cache and remote storage backends, mail,
and internationalization.
Gin remains the HTTP engine.
`make entity` generates a native class, a value struct, a mapped CRUD repository,
and an internal GORM record. Loaded classes can be edited and passed directly
to `save`; updates include zero values and never recreate missing rows.
Entity CRUD/query methods obtain their Context from the request/job scope.
Through request/job DI, Entity repositories join `Database.transaction` or
`manualTransaction` automatically; see [transaction management](DATABASE.md#transaction-management-policy-planned).
See [class Entities](ORM.md#class-entities-and-mapped-repositories) for DI wiring,
method contracts, nullable values, and typed nested relation reads such as
`members.query().with("team").findByID(id)`.
[Named projections](ORM.md#named-projections) generate typed DTOs and select
only their declared root and joined columns with methods such as
`query().pageSummary(20, 0)`.
[Many-to-many relations](ORM.md#many-to-many-relation-reads) use an explicit
join table and support typed `with("roles")` reads and `whereHas("roles", ...)` filters.
[Link updates](ORM.md#many-to-many-link-updates) use generated Repository
methods such as `users.attachRoles(id, ids)` and `users.syncRoles(id, ids)`.
[Declared belongs-to joins](ORM.md#explicit-association-joins) support
`members.query().join("team").where("team.name", "Platform").get()` and
related-column ordering while returning complete root classes.
[Table joins](ORM.md#table-joins) use the scoped `database.table()` API to
join application tables and return typed rows.
[Cursor pagination](ORM.md#cursor-pagination) adds
`query.cursorPage(20, cursor)` with typed `items`, `nextCursor` and `hasMore`,
using root or association JOIN text, integer or timestamp sort columns with
the primary key as a tie-breaker, without offset scans.
[Column counts](ORM.md#column-counts) add `query.countDistinct("teamID")` and
`query.countNotNull("teamID")` while preserving filters and transaction scope.
[Grouped text counts](ORM.md#grouped-text-counts) add
`query.countBy("team.name", 20, 0)` after an explicit JOIN, with typed nullable
keys and group counts.
Use `countByInt` or `countByUint` for [integer keys](ORM.md#grouped-integer-counts).
`havingCount(">=", 2).orderByCount("desc")` filters and ranks groups by count;
`orHavingCount` adds alternatives while preserving the row filters.
[Signed integer aggregates](ORM.md#signed-integer-aggregates) provide
`query.sum("balance")`, `min` and `max` with exact int64 results and explicit NULL handling.
[Grouped integer aggregates](ORM.md#grouped-signed-integer-aggregates) compute
`sumBy`, `minBy` and `maxBy` for each text key, with `orderByAggregate` to sort
groups by the selected value before paging. `avg` and `avgBy` return nullable
floating-point averages for numeric columns. The `ByInt` and `ByUint` variants
group those aggregates by [integer keys](ORM.md#aggregates-by-integer-key).
`--optimistic-lock` adds version-checked updates and deletes; see
[optimistic locking](ORM.md#optimistic-locking) for conflicts and schema setup.

`make model` creates a Kinmokusei struct by default; `make model --orm gorm`
creates a tagged Go model, an importable local module, and a typed CRUD
repository. The optional
[GORM adapter](ORM.md) uses the existing SQL pool for PostgreSQL, MariaDB,
MySQL, and SQLite. SQLite also works with the Pure Go driver and CGO disabled.
GORM is the default ORM for database-enabled generated projects. Class Entity
mapping and unified SQL/GORM transactions are available through the generated
repositories and Database scope described above.

The [SQL migration CLI](MIGRATIONS.md) can generate new-table SQL pairs for
PostgreSQL, MariaDB, MySQL, and SQLite. SQLite uses `--backend sqlite` and a
SQLite-enabled `migrate` binary; SQLite blueprint and alter generation remain
unsupported. Run `sh scripts/test_cli_tools.sh` for independent generator and
real SQLite migration checks without building the framework.

The optional memory, shared SQLite and portable SQL caches use the same `CacheStore` API in
[CACHE.md](CACHE.md). They support namespaced keys, TTL, typed JSON values,
and explicit capacity. SQLite shares values and enforces the entry limit across
processes; its schema and startup configuration remain explicit. Run
`sh scripts/test_shared_cache.sh` for the process/HTTP example.
The [SQL cache adapter](CACHE.md#shared-sql-cache) supports SQLite, PostgreSQL,
MySQL and MariaDB with explicit schema/configuration, binary key/value identity
and a shared capacity. Run `sh scripts/test_sql_cache.sh` for its SQLite contracts
and independent-process/restart checks.
The optional [Redis cache adapter](CACHE.md#shared-redis-cache) keeps that API,
requires TLS by default and validates exact expiry and stored-record bounds.
`sh scripts/test_redis_cache_server.sh` exercises its isolated Redis/TLS fixture.


The typed, synchronous [event dispatcher](EVENTS.md) invokes listeners in
registration order with a caller-provided context. Listener errors stop
delivery. The executable example is `examples/events/main.km`; SQL transactions
can defer events until commit. The [job queue](QUEUE.md) provides bounded
in-process FIFO delivery and named worker handlers. Its executable example is
`examples/queue/main.km`; bounded in-process retry and failed-job recording are
available. The separate [SQLite Outbox](OUTBOX.md) supports durable staging and
delivery; external broker adapters remain roadmap work.

The [interval scheduler](SCHEDULER.md) can enqueue named jobs on a fixed
schedule. It prevents duplicate task execution within one process and provides
a fake clock for deterministic tests. `schedule:list` prints configured task
metadata as JSON without invoking callbacks; [`snapshot()`](SCHEDULER.md#inspecting-registered-schedules)
provides the same inspection within an application.
The optional [cron scheduler](CRON.md) supports five-field expressions with an
explicit timezone. [Shared Redis leases](REDIS_LEASES.md) can coordinate a
scheduler loop across cooperating processes against one Redis authority, with
automatic renewal and cancellation on ownership loss.
`make scheduler --backend interval --lease redis` (or cron with an explicit
timezone) generates this wrapper for standard `schedule:work/list`; see the
[environment and standby contract](REDIS_LEASES.md#generated-scheduler-workers).

[Feature testing helpers](TESTING.md) check exact matching counts and absence of
work on the queue, mail, and notification fakes. The runnable
`examples/testing/main.km` covers guest/forbidden requests, an authenticated
request with scoped DI, queued notification delivery,
and scheduled work advanced with a fake clock, without external services.

The [generated SQLite API tutorial](examples/feature-workflow/README.md) also
connects strict typed input and class Entity repositories to this workflow. Its
feature test verifies multi-row rollback, discarded commit hooks and saved IDs
with pending delivery when enqueue fails after commit. Run
`sh scripts/test_feature_workflow.sh` from this repository. Its
[HTML mode](examples/feature-workflow/README.md#html-forms-and-owned-receipts)
adds cookie session/CSRF, form-scoped operation keys and feedback, replay-safe
redirects and owner-checked receipts through the same service; run
`sh scripts/test_feature_workflow.sh html`. Bearer API requests can opt into
durable deduplication with `Idempotency-Key`, retaining the legacy keyless path.
The [React mode](examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json)
adds cookie-authenticated JSON/CSRF, string IDs, durable operation keys and owned
result lookup through the same service. Matching replays return the saved ID
without another event/job; different input with the same owner/key returns 409.
Run `sh scripts/test_feature_workflow.sh react`;
add `KRANBELK_BROWSER=1` to exercise it in an isolated Chrome session, including
a lost response after commit.

The shared `runIdempotent<T>` API accepts a typed receipt store and a transaction
adapter. Services can use it for their own operations and return a class, struct
or scalar result. It preserves stored results on replay and reports errors that
occur after commit alongside the saved value. See [typed idempotent operations](IDEMPOTENCY.md).

[Mail and notification adapters](NOTIFICATIONS.md) provide validated text
messages, named channel selection, text templates, a notification-to-mail
channel, an optional HTML template channel, and independent fakes for checking
delivery in tests. The executable example is `examples/notifications/main.km`.
The SMTP transport requires verified STARTTLS. A separate SQLite example,
`sh scripts/test_notification_jobs.sh`, saves a note and queues a notification
after commit; a worker renders HTML mail with its own context. The separate
[SQLite Outbox](OUTBOX.md) persists jobs with business writes and delivers after
restart with leases and retries.
Custom workers can [renew an unexpired lease](OUTBOX.md#explicit-lease-renewal)
at checkpoints without changing its owner or attempt budget. Ownership checks
sample time after acquiring SQLite's writer lock; standard delivery retains its
fixed context deadline.

The optional [portable SQL job outbox](OUTBOX.md#portable-sql-job-outbox) extends
durable staging, shared capacity, lease renewal and generation-checked failure
management to SQLite/PostgreSQL/MySQL/MariaDB using the existing Job envelope.
Generate its opt-in worker with `make outbox --backend postgres` and use the
existing `outbox:*` commands; see [portable outbox CLI](OUTBOX.md#portable-outbox-cli).

Reusable functionality that is useful outside a web framework belongs in a
separate Kinmokusei library. Kranbelk will depend on those libraries rather
than hiding general-purpose implementations inside the framework.
Kranbelk will integrate those components through consistent APIs, service
providers, conventions, and configured presets. Standard adapters should make
common workflows easy to start while allowing explicit replacement and
customization. These are design goals, not current implementation claims.

Route registration is currently explicit. This keeps the runtime behavior
clear and works with ordinary controller method values. Decorator-based
registration can be added without replacing this API when Kinmokusei's
callable decorator adapters are available.

## Development

Run the source checks, generated-Go HTTP and generator test matrices, CLI
end-to-end checks, race detector, coverage reports, external-package consumer
check, scaffold compilation, and example build with:

```sh
KRANBELK_RACE=1 KEIKA=keika sh scripts/test.sh
```

Generated Go is a build artifact and is not maintained as source.
Set `KRANBELK_FRONTEND=1` to also install the generated React project's Node
dependencies and run `kranbelk build --frontend` for its TypeScript/Vite assets
and backend executable. CI runs this check
with Node 24 in addition to the backend test matrix.
Set `KRANBELK_SQLITE=1` to include the optional real SQLite CRUD integration
check. It can also run on its own with `sh scripts/test_notes.sh`; see the
[notes example](examples/notes/README.md) for its API and serve command.
The body-limit suite also starts a disposable loopback HTTP server to test
actual known-length and chunked requests. Server lifecycle tests exercise
active-request draining, shutdown deadlines, cancellation, header timeouts,
and header-size rejection over actual HTTP. Generated-app process tests send
SIGINT/SIGTERM during idle and active requests and check startup failure exit
status; Unix signal tests are skipped on Windows.

For the real Vasest integration suite, use Kinmokusei v0.4.12 and provide a local checkout of the published Vasest v0.1.1 source:

```sh
sh scripts/test_vasest_integration.sh <path-to-vasest-source>
```

This creates a disposable Kranbelk project, runs 50 Kinmokusei HTTP test cases
through the actual Vasest runner, and verifies that a failing case propagates
as a command failure. The same suite can be included in `scripts/test.sh` by
setting `KRANBELK_VASEST_SOURCE` to that source checkout.

Include the real `km-validate` integration suite by providing its source as
the second argument:

```sh
sh scripts/test_vasest_integration.sh <path-to-vasest-source> <path-to-km-validate-source>
```

The Vasest suite adds 12 cases covering successful validation, required and
multiple-field errors, Unicode and length boundaries, invalid rule configuration, malformed
JSON, committed responses, request isolation, and Result middleware. For the
full test script, set both `KRANBELK_VASEST_SOURCE` and
`KRANBELK_VALIDATE_SOURCE`. Integration dependencies are copied into disposable
projects and resolved locally; the source checkouts are not modified.

To exercise the v0.3.0 rules against Kranbelk's HTTP response path without
Vasest, run `sh scripts/test_validate_integration.sh <path-to-km-validate-source>`.
This checks conditional, collection, file, and lookup rules, including 422
responses and a backend failure returning a generic 500. Set
`KRANBELK_VALIDATE_SOURCE` to include this check in `scripts/test.sh` even
when Vasest is unavailable.

The automatic push/PR CI runs the HTTP and validation suites with Vasest v0.1.1
and km-validate v0.3.0 from their pinned release tags, including intentional
Vasest failure propagation. It also retains the standalone km-validate HTTP
integration. The `Real library integration` workflow can test another Vasest
source repository and full commit SHA explicitly.

## License

Apache-2.0. See [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md) for direct
framework dependencies and optional database tooling.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development, pull request,
release, and hotfix rules.
