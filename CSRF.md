# CSRF protection

`Application.csrf` and `RouteGroup.csrf` implement header-based synchronizer-token
validation. `csrfForm` also accepts a native URL-encoded form field;
`csrfMultipart` accepts a bounded multipart form field. The application supplies the expected server-held token for the
current session. Configure the middleware before protected routes and before
serving requests. No session store or authentication mechanism is selected
automatically. The explicit standard store/cookie adapter and an anonymous login
flow are described in [SESSIONS.md](SESSIONS.md) and
[examples/sessions/main.km](examples/sessions/main.km).

The [CSRF example](examples/csrf/main.km) combines cookie authentication, a
session-specific token, request-scoped DI, CORS, and a noncached token endpoint.
Its fixed demonstration cookie IDs are not a production session implementation.
Run its integration checks with:

```sh
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release keika run examples/csrf/main.km
```

## Configure protection

After the application's cookie authenticator, register:

```ts
account.csrf(defaultCSRFOptions(), (context: Context): Result<string> => {
  const session = context.principal<Session>(sessionKey)?;
  return ok(session.csrfToken());
})?;
account.post("/update", updateAccount);
```

For a native HTML form, register `csrfForm(defaultFormCSRFOptions(), expected)`
instead. It accepts the same `X-CSRF-Token` header or a hidden `_token` field:

```html
<form method="post" action="/account/update">
  <input type="hidden" name="_token" value="{{.CsrfToken}}">
  <button type="submit">Save</button>
</form>
```

Render the token from the current session in a noncached page. The
[session example](examples/sessions/main.km) submits a URL-encoded form and
shows a one-shot flash value after its redirect. The
[HTML form example](FORMS.md) also restores invalid input and displays its
validation error after a redirect.

`Session` and its persistence belong to the application. The expected callback can
also resolve a request-scoped service with `context.services()`; kernel-installed
scopes see the authenticated principal. See [AUTHENTICATION.md](AUTHENTICATION.md)
and [SERVICES.md](SERVICES.md).

The synchronizer-token pattern keeps the expected secret in server-side session
state and compares the submitted value with that state; see the
[OWASP CSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html#synchronizer-token-pattern).
The callback must obtain a cryptographically unpredictable token bound to the
current valid session. Reading the expected value from the same incoming header,
cookie, or query would not implement this contract. A token attached only to a
user ID cannot distinguish that user's separate sessions.

`createCSRFToken()` creates a token with two independent `crypto/rand.Text()` calls.
Generate and persist it when session state is established. Reuse that session's
stored token when issuing and validating it; generating a new expected token on
every POST would reject legitimate submissions. Session/token replacement and
revocation are owned by the session adapter. The middleware obtains the expected
value on each protected request and does not cache it across requests.

## Transport and method scope

`defaultCSRFOptions()` selects `X-CSRF-Token`. `CSRFOptions.headerName` can choose a
custom `X-` header such as `X-XSRF-Token`. Registration requires a valid HTTP header
token with a nonempty `X-` suffix; automatically supplied credential/origin headers
such as Cookie and Authorization cannot be configured as the CSRF header. Options
are copied at registration, so changing the original value does not alter an
installed policy.

GET, HEAD, and OPTIONS bypass validation and do not call the token callback.
Every other method, including custom methods and TRACE, requires a token.
Application middleware also covers 404/405 fallback chains. Group middleware
covers matching routes and nested groups; unmatched and wrong-method fallbacks
are outside that group's policy. Existing Gin automatic redirects remain outside
middleware; see [HTTP_POLICY.md](HTTP_POLICY.md).

A protected request must contain exactly one configured header value. Tokens must
have 26–128 characters from ASCII letters, digits, `_`, and `-`, without whitespace.
Duplicate fields, comma-joined values, invalid characters, and invalid lengths are
refused. Token format validation does not prove entropy: external token generators
remain responsible for unpredictable values. The expected token uses the same
format, and byte comparison uses `crypto/subtle.ConstantTimeCompare`.

The header-only `csrf` method has no query, cookie, form, or JSON-body fallback
and never reads the request body. `csrfForm` only checks the form when the header
is absent and the media type is `application/x-www-form-urlencoded`. It reads at
most 64 KiB, checks `Request.PostForm` rather than query parameters, and rejects
missing, duplicate, malformed, or oversized submissions. A malformed or duplicate
header is refused without trying the form. A valid header takes precedence and
leaves the body unread. Form parsing populates `PostForm` for downstream handlers;
it consumes the raw request body. Use the separate `csrfMultipart` API below for multipart forms. The
form field name can be configured in `FormCSRFOptions`; it must be a nonempty HTTP
token of at most 128 bytes.
The middleware neither issues a token nor sets a cookie implicitly. An
application-owned authenticated GET endpoint can return its stored token in a
response body with `Cache-Control: no-store`, as in the example. Tokens do not
belong in URLs, logs, or a separate CSRF cookie in this synchronizer-token API.

## Multipart upload forms

For cookie-authenticated file forms, install `csrfMultipart` before form binding
or upload parsing. Supply the same session-specific callback as for the header
or URL-encoded transports:

```ts
let options = defaultMultipartCSRFOptions();
options.maxBodyBytes = 1048576;
options.maxParts = 128;

// Install authentication first. This limit also protects the header-token path.
uploads.limitBody(1048576)?;
uploads.csrfMultipart(options, expectedSessionToken)?;
uploads.postResult("/document", uploadDocument);
```

```html
<form method="post" action="/uploads/document" enctype="multipart/form-data">
  <input type="hidden" name="_token" value="{{.CsrfToken}}">
  <input type="file" name="document">
  <button type="submit">Upload</button>
</form>
```

`Application` and `RouteGroup` expose the same method. `MultipartCSRFOptions`
defaults to `headerName: "X-CSRF-Token"`, `formField: "_token"`, a 1 MiB body
limit and 128 parts. Body limits accept 1–67108864 bytes; part limits accept
1–1000. Header/field naming follows the existing CSRF options. Registration
validates everything before installation and captures all options. Choose one
form transport for each protected route/group: installing header-only or
URL-encoded-only CSRF earlier will still require that earlier policy to pass.

When the header is absent, exactly one `Content-Type` must identify
`multipart/form-data` with a valid boundary. The middleware reads at most
`maxBodyBytes + 1` bytes, independent of the declared Content-Length. It scans
all parts up to the part limit and requires one ordinary named token field,
before or after file parts. Duplicate tokens, file-valued tokens (even an empty
filename), transfer-encoded tokens, ambiguous/invalid dispositions, malformed
boundaries, truncated bodies and exceeded limits get the same generic 403.
Query parameters and pre-parsed form caches are not token sources. Install the
middleware before any code that populates `Form`, `PostForm` or `MultipartForm`;
an already populated cache is refused on this body-token path.

Scanning uses an in-memory replay and the standard
[multipart reader](https://pkg.go.dev/mime/multipart#Reader.NextRawPart), without
`ParseMultipartForm` or temporary files. The original body is closed after a
bounded read and replaced by its unchanged bytes. No native form cache is
populated by CSRF. After validation, `bindForm`, `uploadBytes` and
`validatedUploadRequest` can parse the replay normally; their own file validation,
storage and native temporary-file lifecycle still apply. Body bytes, including
multipart headers and framing, count toward the limit. This buffers the body and
does not impose a process-wide memory or concurrent-upload budget.

Header precedence and safe-method bypass remain the same: a valid header leaves
the body unread by CSRF, while a malformed/duplicate header refuses without
falling back to the body. Therefore `maxBodyBytes`/`maxParts` are body-token
parsing limits, **not universal upload limits**. Keep `limitBody` before this
middleware and retain per-file/content rules after it. The outer body limit
returns its normal 413; a CSRF parsing-limit refusal returns 403. Large uploads
can use the header transport to avoid the additional CSRF replay, while still
using the application's total-body limit.

Malformed submissions do not enter token lookup or upload handlers. Body I/O
failures produce the generic refusal; observed request cancellation propagates
as an operational error. If reading the body commits/aborts a response, further
token lookup and handlers stop. Expected-token callback and constant-time compare
behavior are shared with the other transports. The executable
[CSRF example](examples/csrf/main.km) includes a session-authenticated upload,
per-file validation and a separate total-body limit, with cross-session refusal.

## Refusals and operational errors

| Condition | Response | Further processing |
| --- | --- | --- |
| Missing, duplicate, malformed, or unequal submitted token | 403 `{"error":"csrf_forbidden"}`, `Cache-Control: no-store` | No downstream middleware/controller |
| Expected callback returns `csrfTokenMissing()` or an error wrapping it | Same generic 403 | No controller |
| Expected callback returns an operational error | Application `onError`, generic 500 by default | No controller |
| Successful callback returns an empty/malformed expected token | Operational error | No controller |
| Valid token matches the current session | Normal handler chain | Expected value is not reflected in a refusal |

The missing-token sentinel represents an absent/expired token in the adapter.
Store outages and configuration errors must be operational errors rather than
that sentinel. Cookie authentication should generally run first, so an absent
session receives the authenticator's 401 before CSRF validation. Anonymous/login
flows need their own established anonymous session and token contract; they are
not exempted automatically.

Malformed/missing submissions are refused before consulting the expected-token
callback. Expected refusals do not call `onError` or increase the Result error
count; access logs capture the final 403. Built-in errors and refusal bodies do
not disclose token values, session IDs, or callback error details. Custom error
and log handlers control any details they expose.

An already committed or aborted request does not invoke the callback. A callback
that commits/aborts and returns successfully stops downstream work without further
token validation. Callback Result errors still follow normal error handling, and
committed responses are preserved. Callbacks must be concurrent-safe, observe
request cancellation, and must not panic. Known cancellation fails before token
lookup; an enclosing request deadline policy retains its normal 504 behavior.

## Authentication and CORS ordering

Install security headers and CORS before cookie authentication and CSRF. Include
the configured token header in CORS `allowedHeaders` for a browser frontend.
Credentialed CORS also needs explicit allowed origins and `allowCredentials`.
An allowed preflight returns 204 without invoking either authentication or CSRF;
a group CORS policy needs a matching OPTIONS route. Actual refusals retain CORS,
security headers, and request IDs installed earlier.

Place bearer-only routes outside a cookie-protected group when their explicit
credential policy does not need CSRF. This middleware does not infer a bypass
from an Authorization header or choose between cookie and bearer authentication.
Webhooks and other exceptions should likewise use separately configured routes.

This API provides token generation and header verification, rather than cookie
issuance, session persistence, SameSite policy, login/logout, expiration, refresh,
rotation, or revocation. Those are provided separately by the explicit
[session adapter](SESSIONS.md); its rotation replaces both the ID and CSRF token.
The separate [`originProtection`](HTTP_POLICY.md#origin-and-fetch-metadata-protection)
middleware checks explicit Origin/Referer senders and Fetch Metadata before
token validation. Use it as an additional layer, with a configured origin list;
passing it never bypasses the session token. Signed double-submit cookies remain
outside this synchronizer-token API. CORS and security headers have their own
explicit policies.
