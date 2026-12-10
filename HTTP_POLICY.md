# HTTP policies

Kranbelk provides explicit allowed-host, CORS, trusted-proxy, and security-header
APIs. Configure policies before registering their routes and before serving requests. Configuration
failures return `Result` errors and leave the existing policy unchanged.

The runnable [HTTP policy example](examples/http-policy/main.km) demonstrates
host refusals before redirects, preflight, rejected origins, request IDs, and
response headers. Start it with `keika run examples/http-policy/main.km` and use
`/api/items`.

## Allowed request hosts

`app.allowedHosts(authorities)` restricts the destination authority for the whole
application. It is opt-in, including in generated applications. Supply the public
or ingress-facing hosts actually delivered to the backend:

```ts
const app = createApplication();
app.allowedHosts(["app.example", "app.example:8443", "[2001:db8::1]:8443"])?;
```

The list accepts 1–128 explicit DNS names, IPv4 addresses or bracketed IPv6
addresses, each optionally followed by a port. ASCII DNS names are compared
case-insensitively and one trailing DNS dot is removed. Labels are 1–63 bytes,
with alphanumeric edges and optional internal hyphens; the DNS name is at most
253 bytes. Supply punycode for international names. IP literals are normalized;
IPv4-mapped IPv6 remains distinct from IPv4. IPv4 shorthand and leading-zero
numeric aliases are refused. An explicit port must be canonical decimal 1–65535
and is part of the match: `app.example`, `app.example:80` and `app.example:443`
are different authorities. The policy does not infer a port from TLS or headers.
Wildcards, implicit subdomain matching, schemes, paths, user information,
queries, fragments, zones, whitespace, controls and Unicode names are refused.
Each authority input is at most 1024 bytes before validation.

The whole list is validated and copied before replacing the existing policy;
duplicates are removed. Invalid configuration, including an empty list, leaves
the prior policy unchanged. Configure before serving requests. A handler/server
created before configuration observes the configured startup policy, but changing
the policy concurrently with serving is unsupported, like changing router setup.

Matching uses Go's parsed [`Request.Host`](https://pkg.go.dev/net/http#Request). It never uses `Forwarded`,
`X-Forwarded-Host`, `Origin` or a separate `Header["Host"]` entry. A nonempty
absolute request URL authority must agree after normalization; URL user
information and missing request metadata are refused. Canonicalization does not
rewrite the application's request host. Configure proxies to preserve the public
authority or list the exact backend authority they intentionally send. Client-IP
and HSTS proxy trust settings do not select host trust.

The check runs **before the Gin router**, on every method and path, including
static routes, 404/405 and automatic redirects. Refusals return
`400 {"error":"host_forbidden"}` with JSON content type and
`Cache-Control: no-store`; HEAD sends no body. The submitted authority is not reflected and no
redirect Location is set. Refusal does not read or close the body or invoke Gin
middleware, controllers, authentication, `onError` or the request logger. Therefore
router-managed CORS, request IDs and security response headers are absent on this
boundary response. An ingress or an outer HTTP wrapper can record these refusals.

`app.run`, `app.server`, Kernel-managed serving and the built-in TestClient use
this boundary. For a custom Go HTTP server, use `app.handler()` (Go projection
`app.Handler()`) as its handler. `app.native()` still returns the raw Gin engine
for native configuration; serving that engine directly bypasses this guard.
The managed server's native `Handler` is now the protected HTTP handler rather
than the Gin engine itself. Protocol-specific server integration should wrap
the protected handler explicitly.

For application tests, select the authority directly:

```ts
const client = app.testClient().forHost("app.example")?;
const response = client.get("/items")?;
```

TestClient defaults to `example.com`. `forHost` validates and canonicalizes the
authority, mutates and returns that client, and retains its previous setting on
error. Requests and the cookie jar use the selected host; host-only cookies stay
with their host. A normal request-header map entry named `Host` does not replace
the request authority. The test client dispatches through the same protected
handler and does not automatically follow redirects.

This is a destination check, separate from [sender checks](#origin-and-fetch-metadata-protection),
authentication and CSRF tokens. TLS/SNI, certificate and DNS configuration remain
deployment responsibilities. Applications should use configured public URLs for
security-sensitive absolute links.

## CORS

The browser's sharing and preflight protocol is defined by the
[Fetch Standard](https://fetch.spec.whatwg.org/#http-cors-protocol). Kranbelk's
middleware validates configured origins and rejects unsupported origin, method,
or preflight-header requests with `403 {"error":"cors_forbidden"}` before the
controller. It does not replace authentication, authorization, or CSRF protection.
Requests without an `Origin` header continue through the normal handler chain.

```ts
import { Context, createApplication, defaultCORSOptions } from "kranbelk";

function configure(): Result<void> {
  const app = createApplication();
  let options = defaultCORSOptions(["https://web.example"]);
  options.allowedMethods = ["GET", "POST"];
  options.allowedHeaders = ["Content-Type", "Authorization"];
  options.allowCredentials = true;
  app.cors(options)?;
  app.get("/items", (context: Context): void => {
    context.json(200, { items: ["Kinmokusei"] });
  });
  return ok();
}
```

| `CORSOptions` field | Default from `defaultCORSOptions(origins)` | Contract |
| --- | --- | --- |
| `allowedOrigins` | Supplied list | At least one explicit HTTP origin; `null` is supported explicitly; `*` must stand alone |
| `allowedMethods` | GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS | Nonempty list of exact, case-sensitive HTTP method tokens |
| `allowedHeaders` | Content-Type, Authorization | Explicit names checked case-insensitively on preflight; empty permits no requested headers |
| `exposedHeaders` | X-Request-ID | Explicit response header names; empty emits no exposure header |
| `allowCredentials` | false | `true` requires explicit origins and emits the credentials header |
| `maxAge` | zero | Nonnegative whole seconds; emits `Access-Control-Max-Age: 0` to disable preflight caching |

Use the origin serialized by the browser: `http://` or `https://`, a lowercase
ASCII hostname (punycode for international names) or a bracketed IPv6 address,
and an optional nondefault port. Paths, trailing slashes, user information,
queries, fragments, whitespace, malformed ports, and subdomain patterns are
rejected. Explicit default ports and ports with leading zeroes are rejected.
Matching is exact; Kranbelk does not normalize incoming origins or expand a
subdomain wildcard. The literal `null` is accepted only when listed or when `*`
is configured. `*` permits all supported origin forms and cannot be combined
with credentials. Wildcards in methods or header lists are not supported.

Origins and methods are deduplicated. Header names are canonicalized and
deduplicated. The registration takes a snapshot of every list, so editing the
original options later does not change the installed policy.

An origin-bearing actual request must use an allowed method. The middleware
sets `Access-Control-Allow-Origin`, optional credentials, and optional exposed
headers before running the handler. These headers remain on allowed-origin
validation errors, mapped application errors, and recovered panics. Actual request
headers are not filtered; `allowedHeaders` controls preflight negotiation.

An OPTIONS request with `Origin` and `Access-Control-Request-Method` is preflight.
A successful preflight returns 204 with no body, allowed methods/headers, and max
age. It aborts the handler chain, so place CORS before authentication middleware.
Multiple origin or requested-method values, empty requested methods, unlisted
methods/headers, and malformed requested-header lists fail. Multiple header-list
lines and repeated permitted names are accepted.

`Vary: Origin` is added to every response that enters the CORS middleware,
including responses to requests without Origin. OPTIONS responses also vary by
`Access-Control-Request-Method` and `Access-Control-Request-Headers`, including
ordinary OPTIONS and rejected preflight. Existing Vary values and `Vary: *` are
preserved. Response code must preserve these Vary tokens if it modifies Vary.
Rejections omit CORS grants and do not expose the submitted values in the body.
A response already committed by earlier middleware is not overwritten; install
policies before handlers that can send a response.

### Application and group routing

`app.cors(options)` handles matching routes and Gin's 404/405 fallback chains.
It can therefore answer preflight without an explicit OPTIONS route, even for
an unknown URL. This response declares the CORS policy; it does not prove that
the URL or intended HTTP method has an application handler.

`group.cors(options)` applies only when a route in that group matches. Register
an OPTIONS route for each protected route pattern:

```ts
const api = app.group("/api");
api.cors(options)?;
api.get("/items", handler);
api.options("/items", (context: Context): void => { context.status(204); });
```

Use the same pattern for parameterized routes. Group middleware is inherited by
nested groups, but does not run for unmatched routes or wrong-method fallback.
It does not affect routes outside the group. Policies installed after a route was
registered do not retroactively alter that route's handler chain.

Use one CORS policy per route. If policies overlap, actual requests must pass all
applicable checks and inner policy settings replace prior CORS grants. Preflight
is answered by the first applicable policy, which aborts before later policies.
Do not use overlapping policies to calculate a preflight-policy intersection.
Gin's automatic path redirects happen before middleware and do not receive these
headers; use canonical URLs or configure redirect behavior through the native API.

## Trusted proxies and client IP

The default application ignores forwarded-IP headers and disables Gin's trusted
platform shortcuts. Enable only the proxies that terminate requests for your app:

```ts
app.trustedProxies(["192.0.2.10", "2001:db8::/32"])?;
```

`trustedProxies(proxies)` accepts individual IPv4/IPv6 addresses and CIDRs, not
hostnames, wildcards, or host:port strings. The entire list is validated before
applying it. IPs and networks are canonicalized, including IPv4-mapped IPv6
addresses, so a mapped single address retains its host-only trust boundary. The
input is copied. `nil` or an empty list disables forwarding again. All-address
CIDRs are accepted only when explicitly supplied.

For TCP requests, `Context.clientIP()` uses Gin's peer-address and proxy-chain
logic. Forwarded headers are considered only when the immediate peer is trusted.
`X-Forwarded-For` takes precedence over `X-Real-IP`; chains are examined from the
right and stop at the first untrusted hop. An invalid forwarded value can fall
back to the other header, then to the immediate peer. This configures client IP
only; it does not trust forwarded scheme, host, port, or the RFC Forwarded header.

Applying the API resets Gin's platform shortcuts and forwarded-header names to
that contract. Kranbelk's `Context.clientIP()` also ignores forwarded headers for
Unix sockets and typed-nil local-address metadata, returning a parsed peer IP or
an empty string when no peer IP exists. The native Gin APIs retain native behavior;
explicit native configuration can change these assumptions.

## Security response headers

`app.securityHeaders(options)` and `group.securityHeaders(options)` install
response-header middleware. The API is opt-in for manually composed applications.
Generated applications enable `defaultSecurityHeadersOptions()` through the
`http-policy` provider before route registration. The same provider installs a
1 MiB request-body limit before handlers; adjust it in generated
`app/providers.km` for the application. The private notes example additionally
selects a restrictive CSP, no-store, and a 16 KiB body limit; these are not
universal asset policies for other applications.

| Field | Default | Accepted configuration |
| --- | --- | --- |
| `contentTypeNosniff` | true | Emits `X-Content-Type-Options: nosniff` when enabled |
| `frameOptions` | DENY | DENY, SAMEORIGIN, or empty to leave it unconfigured |
| `referrerPolicy` | strict-origin-when-cross-origin | One named Referrer Policy value, or empty |
| `contentSecurityPolicy` | empty | Explicit printable ASCII policy text |
| `permissionsPolicy` | empty | Explicit printable ASCII policy text |
| `crossOriginResourcePolicy` | empty | same-origin, same-site, cross-origin, or empty |

Frame values use [X-Frame-Options](https://www.rfc-editor.org/rfc/rfc7034).
Referrer values follow [Referrer Policy](https://www.w3.org/TR/referrer-policy/#referrer-policies).
CSP and Permissions Policy are supplied by the application; this API rejects
control characters and non-ASCII text, but does not parse their directive grammar
or verify that the policy matches the application's assets and integrations.
HSTS and structured CSP policies have separate opt-in APIs:
[HSTS](#http-strict-transport-security) and [CSP/nonces](#content-security-policy-and-nonces).

Configured nonempty values replace earlier values. Empty values and a disabled
nosniff option leave existing headers unchanged, allowing group policies to inherit
application defaults. Downstream handlers can explicitly override headers. Group
policies use the same matching-route scope as other group middleware. Install
security headers before CORS and other rejecting middleware when their error and
preflight responses should also carry the headers. Application-level policies
cover 404/405 and recovered errors; Gin's automatic redirects bypass middleware.
The options are captured at registration and are safe for concurrent requests.

## Origin and Fetch Metadata protection

`app.originProtection(options)` and `group.originProtection(options)` add a
sender check for unsafe methods. This is an opt-in layer alongside
authentication and CSRF tokens; generated applications do not select trusted
frontend origins automatically.

```ts
const senders = ["https://app.example", "https://web.example"];
account.originProtection(defaultOriginProtectionOptions(senders))?;
// Follow with the route's authentication and CSRF policy, then its handlers.
```

Configure the policy before routes and serving requests. `allowedOrigins`
contains 1–128 explicit HTTP(S) origins, including the application's public
origin when same-origin pages submit to it. The serialized form matches the
[CORS origin rules](#cors): exact lowercase ASCII hosts, optional nondefault
ports, and bracketed IPv6. Each origin is at most 2048 bytes. Wildcards, `null`,
paths, user information and malformed/noncanonical origin values are refused.
The list is deduplicated and captured at registration; configuration failures
install no middleware. Never derive this list from request `Host` or forwarding
headers. The list identifies senders, not a request-host allowlist.

`defaultOriginProtectionOptions(senders)` sets `allowMissing: false`.
GET, HEAD and OPTIONS bypass the guard entirely; every other method requires
the following checks:

1. After HTTP parsing, a present `Sec-Fetch-Site` must have exactly one lowercase value:
   `same-origin`, `same-site`, `cross-site` or `none`. Empty/unknown, duplicate,
   whitespace-padded and comma-joined values are refused.
2. A present `Origin` must be a single allowed serialized origin. It takes
   precedence; an invalid/disallowed/opaque origin never falls back to Referer.
3. Without Origin, a present `Referer` must be one absolute HTTP(S) URL whose
   exact extracted origin is allowed. Paths/queries are ignored for matching.
   Values over 8192 bytes, whitespace/control characters, user information,
   fragments, opaque/relative URLs and parsing failures are refused.
4. Without both Origin and Referer, strict mode refuses. Explicit
   `allowMissing: true` permits missing evidence only when Fetch Metadata is
   absent, `same-origin` or `none`. It still refuses unverified `same-site` and
   `cross-site` senders.

An explicit allowed Origin/Referer can authorize the sender check even when
Fetch Metadata says `cross-site` or `same-site`; this supports configured
frontends on another origin/site. Other subdomains are not trusted implicitly.
`same-origin` and `none` metadata do not bypass strict mode's evidence requirement.
Unknown future metadata values are refused by this policy. Mode/destination/user
headers (`Sec-Fetch-Mode`, `Sec-Fetch-Dest`, `Sec-Fetch-User`) are not consulted.
The [Fetch Metadata specification](https://www.w3.org/TR/fetch-metadata/#sec-fetch-site-header)
defines the browser signals; this implementation protects unsafe methods rather
than implementing a resource-isolation policy for safe reads.

Origin/Referer precedence follows the
[OWASP origin-verification model](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html#using-standard-headers-to-verify-origin).
These headers can be forged by non-browser clients. Passing the guard grants no
identity, permission, CORS sharing or CSRF-token exemption. Keep token protection
on cookie-authenticated routes. CLI/webhook/bearer-only or deliberately opaque
flows can use separately configured routes and their own credentials/proofs.

Refusals return `403 {"error":"origin_forbidden"}` with `Cache-Control: no-store`
and stop later handlers without reading or closing the request body. Values are
not reflected in the refusal. Both accepted and refused unsafe requests add
`Vary: Origin, Referer, Sec-Fetch-Site`, preserving existing Vary fields and `*`.
Safe methods do not add those variations themselves. Committed/aborted requests
stop without later work; observed cancellation propagates as an operational error.

Install security headers and CORS before the guard, then authentication/CSRF
according to the application's pipeline. Earlier policies keep their own refusal
contract; a successful CORS preflight remains 204. Application middleware also
covers unsafe 404/405 fallbacks; groups protect matching routes. Automatic Gin
redirects bypass middleware. The
[HTTP policy example](examples/http-policy/main.km) checks an explicit cross-site
frontend, Referer fallback and rejected missing/unverified sender information.

## Content Security Policy and nonces

`app.csp(options)` and `group.csp(options)` build a CSP response header from a
directive map. Configure it during startup before routes and serving requests.
This is opt-in; generated applications keep their asset policy unconfigured. The existing raw `SecurityHeadersOptions.contentSecurityPolicy`
remains available for an application-owned policy string.

```ts
let policy = defaultCSPOptions();
policy.directives["script-src"] = ["'self'"];
policy.nonceDirectives = ["script-src"];
pages.csp(policy)?;

// In the handler, pass this value explicitly in the ViewSet data:
const nonce = context.cspNonce()?;
```

```html
<script nonce="{{.nonce}}">document.documentElement.dataset.ready = "yes";</script>
```

`defaultCSPOptions()` sets `default-src`, `base-uri`, `script-src` and `style-src`
to `'self'`, and `object-src`/`frame-ancestors` to `'none'`. `nonceDirectives` is
empty and `reportOnly` is false. These are a starting policy for an explicitly
configured application; adjust sources for its assets and integrations.

The map accepts 1–64 directives. Names are lowercase tokens beginning with a
letter, at most 64 bytes. Each directive has at most 128 source/value tokens;
an empty array emits a bare directive such as `upgrade-insecure-requests`.
Values must be nonempty printable ASCII tokens without whitespace, semicolons
or commas. Separate sources into array entries. Static `'nonce-...'` values are
refused; use `nonceDirectives`. The serialized policy, including generated nonce
sources, must fit 16384 bytes. Names are sorted for deterministic output; all
arrays/maps are captured as immutable directive text during registration.
Validation failures install no middleware. This validates serialization and
nonce configuration, not every directive's grammar, browser support or policy strength.

Nonce selectors may be distinct configured `script-src`, `script-src-elem`,
`style-src` or `style-src-elem` directives. Selected directives cannot contain
`'none'`. The middleware appends a nonce source to each selected directive.
A request receives one 32-byte cryptographic random value, encoded as unpadded
base64url; subsequent application/group policies share it. Separate requests
receive separate values. Incoming headers, query values and public request-string
storage do not supply the nonce. `Context.cspNonce()` returns an operational
error when nonce middleware is absent or its internal state is invalid.

Render this nonce only on trusted script/style elements. The framework does not
rewrite HTML or add nonces to submitted markup. Ordinary ViewSet data retains
contextual HTML escaping. CSP nonce sources and per-response randomness follow
the [CSP source-list and nonce model](https://www.w3.org/TR/CSP3/#security-nonces).
The browser policy complements output escaping and input handling.

Set `reportOnly: true` to emit `Content-Security-Policy-Report-Only` while keeping
an enforced policy separate. Installing both modes shares the request nonce.
Report-only policies observe violations without enforcement, as described by
[CSP report-only disposition](https://www.w3.org/TR/CSP3/#header-content-security-policy-report-only).
Configure `report-to`/reporting endpoints or other reporting directives yourself;
the framework does not install a report collector or deliver notifications.
Policy grammar/support, report validation, rate limits and retention belong to
the application. Without a reporting destination, this API only sets the header.

Nonce-enabled middleware sets `Cache-Control: no-store`. ViewSet reasserts it
immediately before sending successfully rendered nonce-bearing HTML, including
when earlier code attempted a public cache policy. Preserve that setting when
writing other response types. Keep nonce-bearing HTML and its headers together;
avoid shared caches, stale body reuse and conditional 304 responses. ViewSet
already refuses bodyless rendering statuses. Apply dynamic nonce policies to
the HTML routes that need them; static policies do not change cache headers.

Install CSP before CORS/authentication/rejecting middleware to cover those
responses. Application scope includes 404/405 and recovered errors; matching
group scope follows the other policies. Automatic Gin redirects bypass it.
A later policy replaces the same mode's header, including a raw CSP installed
through `securityHeaders`; modes are independent and policies are not merged.
Handlers can explicitly replace headers. Committed/aborted or already canceled
requests do not run later CSP work. The
[view example](examples/views/main.km) binds one nonce to its inline script and
both policy headers and checks escaping, cache policy and request isolation.

## HTTP Strict Transport Security

`app.hsts(options)` and `group.hsts(options)` add `Strict-Transport-Security`
on responses to secure requests. This is separate from `securityHeaders` and
is disabled in generated applications until explicitly installed:

```ts
import { defaultHSTSOptions } from "kranbelk";

let hsts = defaultHSTSOptions();
hsts.maxAgeSeconds = 300;
// Only when these peers terminate browser HTTPS and overwrite the scheme header:
hsts.trustedProxies = ["192.0.2.10", "2001:db8::/32"];
app.hsts(hsts)?;
```

| Field | Default | Contract |
| --- | --- | --- |
| `maxAgeSeconds` | 300 | Nonnegative whole seconds. Zero emits `max-age=0` to withdraw a learned policy; it does not disable the middleware |
| `includeSubDomains` | false | Adds `includeSubDomains`; opt in only when subdomains also support HTTPS |
| `preload` | false | Adds `preload`; requires `includeSubDomains` and at least 31536000 seconds |
| `trustedProxies` | empty | IP addresses/CIDRs allowed to assert HTTPS through a single exact `X-Forwarded-Proto: https` value |

The short initial lifetime permits staged deployment. Increase it explicitly
after validating HTTPS operation. Browser policy applies to the **whole hostname**,
including paths outside a route group; group registration only limits which
responses advertise it. HSTS behavior and `max-age=0` follow
[RFC 6797](https://www.rfc-editor.org/rfc/rfc6797#section-6.1).
Subdomain/preload rollout needs a domain-wide decision. The
[preload service](https://hstspreload.org/#deployment-recommendations) describes
staged deployment and keeps preload opt-in; adding the directive does not submit
a domain or validate its eligibility. This API performs no external registration.

Direct native TLS establishes a secure request regardless of forwarded headers.
On a plaintext backend connection, only the immediate peer's parsed IP is checked
against this policy's list. The trusted terminator must remove client-supplied
scheme headers and write exactly one lowercase `https` value. After HTTP parsing, empty, duplicate,
comma-separated, differently cased or whitespace-padded values do not qualify.
Untrusted peers, malformed peer addresses and Unix/typed-nil local-address metadata
cannot establish forwarded HTTPS. Request URL schemes, `Forwarded`, `X-Forwarded-Ssl`,
`X-Forwarded-For` and platform shortcuts are not consulted for HSTS.

This list is independent of `app.trustedProxies`, which configures client IPs.
Neither API enables the other. Each HSTS registration owns its captured options
and parsed ranges, including IPv4-mapped IPv6 boundaries; later mutation of the
source array or client-IP settings does not change it. Hostnames, wildcard strings,
ports and malformed networks fail before any middleware is installed. Explicit
all-address CIDRs are accepted; use the actual terminator ranges for deployment.

Install HSTS before CORS/authentication or other rejecting middleware when those
responses should carry it. Application scope covers matched routes, 404/405 and
recovered failures; automatic Gin redirects bypass middleware. Later group/handler
values replace earlier values with one header. A request that does not qualify
leaves existing headers unchanged. Concurrent requests do not share transport state.

TLS listeners, certificate validation/renewal and HTTP-to-HTTPS redirects remain
deployment responsibilities. This middleware advertises browser policy; it does
not reject HTTP, change secure-cookie behavior, or establish an authentication
transport check. Learned parent-domain and preloaded policies are also outside
the application's control. The executable
[HTTP policy example](examples/http-policy/main.km) opts in for direct TLS and
verifies that HTTP and an unconfigured forwarded scheme receive no HSTS.

## Authentication and deployment

Authentication/authorization adapters, typed request principals, rate limiting,
CSRF, and cookie-session integration are implemented; their contracts are in
[AUTHENTICATION.md](AUTHENTICATION.md) and [SESSIONS.md](SESSIONS.md).
[SECURITY.md](SECURITY.md) describes the security boundaries and remaining work.
Policies remain explicit for manually composed applications.

## Rate limits

Application/group `rateLimit` middleware accepts explicit keys and a store
adapter. The bounded memory store, fixed-window behavior, 429/Retry-After response,
and operational-error contract are in [RATE_LIMIT.md](RATE_LIMIT.md). Install CORS
before limiting, and choose authentication/authorization order according to the
operations to be counted. The [rate limit example](examples/rate-limit/main.km)
uses provider-owned storage and separate IP/account namespaces.

## CSRF

Application/group `csrf` middleware validates a custom header against an explicit
server-held session token. The method/transport scope, generic 403 response, and
store-error contract are in [CSRF.md](CSRF.md). Install CORS before authentication
and CSRF, and permit the configured header in preflight. The
[cookie/DI example](examples/csrf/main.km) keeps separate tokens for separate
sessions, including sessions belonging to the same user.
