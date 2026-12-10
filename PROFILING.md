# Development request profiling

Enable the in-memory request profiler explicitly during application setup:

```kinmokusei
let options = defaultRequestProfilerOptions();
options.enabled = true;
options.environment = "development";
options.capacity = 100;
const profiler = createRequestProfiler(options)?;
app.profileRequests(profiler)?;
```

Import `defaultRequestProfilerOptions` and `createRequestProfiler` from `kranbelk`.
The [executable example](examples/profiling/main.km) exercises successful/error
requests, named route metadata, existing logging, private-data omission and the
authenticated HTTP inspector without opening a listener:

```sh
GIN_MODE=release keika run examples/profiling/main.km
```

## Explicit enablement

Defaults are `enabled: false`, `environment: "production"`, `capacity: 100`.
An enabled factory rejects every environment label except the exact string
`"development"`. Capacity must be 1–4096 even when disabled. Options are copied;
later edits do not change a profiler. Direct construction with unsafe settings
leaves recording disabled. Gin debug mode, CLI development mode, and environment
variables do not enable profiling automatically.

The environment label comes from the application's trusted configuration. It is
not deployment detection: preserve a production label and disabled setting in
production configuration. Generated application providers do not install this
collector automatically.

Attach once per application before serving requests. Nil or duplicate collectors
return errors without replacing the existing collector. `onRequestLog` remains
independent and can still be installed or replaced; profiling records before that
callback. A disabled/closed collector retains no new samples.

## Captured metadata and bounds

`profiler.snapshot()` returns the latest samples in oldest-to-newest order:

| Field | Meaning / retained bound |
| --- | --- |
| `sequence` | Local accepted-sample counter, reset by clear |
| `method` | HTTP token, 1–32 bytes |
| `route` | Registered route pattern, at most 512 bytes; empty for unmatched routes |
| `routeName` | Registered route name, at most 128 bytes |
| `status`, `bytes`, `duration` | Middleware-observed response status, byte count, wall-clock duration |
| `errorCount` | Number of errors recorded on the native request context |
| `deadlineExceeded`, `canceled` | Separate deadline and explicit-cancellation flags |

The collector stores at most its configured number of rows, overwriting the
oldest when full. Oversized/invalid metadata, status outside 100–999, and negative
byte/duration/error counts are ignored. String storage is copied, so a short
substring cannot retain an unrelated large request buffer. Snapshots own their
row slice; modifying a returned row cannot change the collector. Runtime
allocations, temporary snapshots and allocator overhead are additional to the
retained-row bound.

Automatic capture uses the existing `RequestLog` observation point. Handler
errors, recovered panics and middleware aborts retain their normal responses.
Automatic router redirects and pre-router Host rejection do not reach this
middleware. Native final 404/405 bodies can be written afterward, so `bytes` is
not a final socket-byte measurement. `duration` is wall time through middleware,
not CPU time, SQL timing or a distributed trace.

## Offline HTML report

`profiler.renderHTML()` returns `Result<bstring>` containing a complete,
self-contained report. It requires an enabled development collector; disabled
or closed collectors return an error without partial HTML. An enabled empty
collector renders an empty-state page.

```kinmokusei
const report = profiler.renderHTML()?;
```

The page shows retained requests, requests with 5xx statuses or recorded errors,
the slowest wall time, and the same chronological metadata table as `snapshot()`.
All variable text is HTML-escaped. Invalid UTF-8 in raw labels is displayed with
replacement characters while the collector's original bytes remain unchanged.
The report uses static inline styles, a restrictive meta CSP and no-referrer
policy, with no JavaScript, navigation links or external resources. Large tables
scroll within their container on narrow screens.

Export the executable example's demo collector to a private local file:

```sh
umask 077
KRANBELK_PROFILE_REPORT=1 GIN_MODE=release keika run examples/profiling/main.km > request-profile.html
```

Open that file in a browser. For an application report, call its own collector;
the example creates an isolated demo. File writing, permissions and disposal are
owned by the caller. The framework adds no endpoint or disk output automatically.
For an explicit HTTP view, use the protected handler described below.

Rendering captures one consistent bounded snapshot, then releases the collector
lock before building HTML. It can complete after a concurrent clear/close.
Previously returned HTML and saved files are caller-owned and are not revoked
by clear/close. Rendering and retained caller copies consume memory in addition
to the collector's retained-row bound. This report does not add stack traces,
SQL/CPU instrumentation or a live diagnostic connection.

## Authenticated loopback HTTP inspector

`profiler.handler(authorize)` creates a Result handler for an explicitly chosen
GET route. It requires an enabled development collector and a non-nil callback
at construction. The callback must verify the application's authenticated
developer and return a permission decision:

```kinmokusei
const inspector = profiler.handler((context: Context): Result<boolean> => {
  return developerAccess.permitted(context);
})?;
app.getResult("/_profiler", inspector);
```

Here `developerAccess` is an application-owned authorization service. There is
no built-in credential, public default route or environment-variable switch.
The example's fixed bearer value is confined to its in-process test; it is not
an application credential. Mount the handler before serving requests, alongside
the application's usual middleware. Middleware and router policies can reject
a request before it reaches this handler.

Each GET renders the current bounded metadata snapshot. The default handler
updates on reload, using the same escaped, static table as the offline report,
with no script or automatic polling. Requests reaching the inspector handler
are excluded from automatic profiler capture, including denied requests, while
normal access logs still observe them. A reload cannot displace application
samples from the ring. The handler does not clear samples or change application state.

Before authorization, the handler checks all of these boundaries:

- The collector is still enabled and the method is GET.
- The actual socket peer is an IPv4/IPv6 loopback address, with no zone.
- Host is `localhost` or an IP loopback literal, with an optional valid port.
  An absolute request URL must agree with Host. Forwarded client, Host and scheme
  headers cannot satisfy these checks; trusted-proxy configuration does not relax them.
- If supplied, `Sec-Fetch-Site` is exactly one `same-origin` or `none` value.
  If supplied, `Origin` is exactly one origin matching the request's actual TLS
  state and Host, including the explicit port. Missing browser headers are
  allowed for authenticated local tools; opaque, duplicate and foreign origins
  are rejected.

Network/browser denial, an unauthorized decision or a closed collector produces
an empty 404. Authorization errors propagate through normal Result handling,
whose default response is a generic 500. The application owns any custom error
handler and authorization side effects. A canceled request does not render a
report. Previously written or aborted responses are preserved.

Responses use `no-store`, `nosniff`, no-referrer, `DENY` framing, same-origin CORP
and a sandboxed restrictive CSP. Inherited CORS allow-origin/credentials/exposure
headers, cache validators and Refresh are removed. Conditional request headers
do not produce a reusable 304. Application middleware must preserve these
policies after the handler returns. The inspector deliberately supports local
direct access; a reverse proxy or tunnel must not substitute loopback checks for
developer authentication. Production configuration must leave the collector
disabled and omit the route.

Closing the collector prevents later requests from rendering. A report already
captured can finish after concurrent clear/close, and previously delivered
responses remain caller-owned. Debug exception pages and SQL/CPU instrumentation
remain separate work.

## Automatic updates

Enable periodic updates explicitly with `RequestProfileHTTPOptions`:

```kinmokusei
const inspector = profiler.handlerWithOptions(
  RequestProfileHTTPOptions { refreshSeconds: 2 },
  (context: Context): Result<boolean> => { return developerAccess.permitted(context); }
)?;
app.getResult("/_profiler", inspector);
```

`refreshSeconds` accepts 0 for the static view or a whole number from 2 through
60. The options are copied at handler creation. `handler(authorize)` retains its
static default. Neither API enables a disabled collector or registers a route.

The automatic view requires JavaScript and uses same-origin credentialed GETs
to its own URL, with no-store and redirects disabled. Each GET repeats all the
loopback, Host, browser-context and authorization checks. Authentication is
application-owned; use an authenticated developer session that the browser can
send on later requests. The script does not store credentials or copy an initial
custom Authorization header into future requests.

Updates preserve the history table's horizontal scroll position and keyboard
focus. Only one update runs at a time. The next interval starts after the previous
request completes. Updates pause in hidden tabs and resume after an interval
when visible; hiding also aborts the pending request. A five-second timeout,
network failure, non-success status, redirect, unexpected content type/response
marker or malformed report stops automatic updates. The last displayed snapshot
remains visible with a generic stopped message. Reload to retry; error bodies,
login pages and exception details are never substituted into the report.
Leaving the page stops its timers and pending request. Returning from a browser
back/forward cache requires a reload to restart updates.

Automatic responses include one fixed script and a fresh cryptographic nonce
in both its script element and CSP. The policy permits only that nonce for
scripts and self-origin connections. Its sandbox allows scripts and same-origin
access for polling, while `frame-ancestors 'none'`, DENY framing, no-store and
other inspector policies remain. No external resources or wildcard script
sources are enabled. Labels remain escaped HTML text and never enter executable
code. The default HTTP view and offline export remain script-free. Application
middleware must preserve these response policies after the handler returns.

Each update renders the full bounded snapshot. Choose an interval/capacity
appropriate for local development; concurrent browser tabs own separate polling
loops and response copies. Closing the collector makes subsequent polls return
404 and stop. It does not erase an already displayed snapshot.

Run the isolated Chrome integration test with:

```sh
sh scripts/test_profile_browser.sh
```

It builds a loopback-only native fixture, uses a temporary Chrome profile and
test-only HttpOnly cookie, checks updates and failure/visibility behavior, and
captures desktop/mobile screenshots. `KRANBELK_CHROME` selects the browser and
`KRANBELK_BROWSER_ARTIFACTS` selects the screenshot directory. Node 22+ and Chrome
are required. `KRANBELK_BROWSER=1 sh scripts/test.sh` includes this test in the
standard suite. The native fixture is always type-checked; the ordinary profiling
example checks both handler modes in process without opening a listener.

## Data ownership and exposure

Automatic capture omits request IDs, raw URL paths, parameter/query values,
headers, cookies, request/response bodies, exception messages and stack traces.
Only static route patterns/names identify handlers; applications still own the
contents of those labels. A custom caller of `record(RequestLog)` owns the safety
of the supplied metadata. Render or export samples with the application's normal
escaping and access controls.

`profileRequests` adds no HTTP route or debug error page. An HTTP inspector
requires the explicit protected handler above. Existing logging retains its own
data and privacy contract; authorize callbacks should not log credentials.

Recording, snapshots, clear and close are safe concurrently. `clear()` drops
samples and resets sequence numbering while preserving enablement. `close()`
permanently disables recording and drops samples; repeated calls are safe. The
application owns shutdown of its profiler. Existing returned snapshots remain
caller-owned after either operation. Separate collectors isolate applications;
explicitly sharing one collector merges their samples.
