# SQLite notes API and HTML example

This optional Kinmokusei application shows Kranbelk's SQL provider, a scoped
repository, and a real file-backed SQLite CRUD API plus server-rendered CRUD pages. It uses
`modernc.org/sqlite` v1.41.0 only in the example; the framework has no SQLite
dependency.

From the repository root, run its integration check:

```sh
sh scripts/test_notes.sh
```

To serve the API and pages on the default Kranbelk address (`127.0.0.1:8080`), run:

```sh
KRANBELK_NOTES_USER=you \
KRANBELK_NOTES_PASSWORD='replace-with-a-long-secret' \
KRANBELK_NOTES_INSECURE_HTTP=1 \
KRANBELK_NOTES_DB="$PWD/notes.db" sh scripts/test_notes.sh serve
```

The command explicitly opts into local plain HTTP. Cookies otherwise default
to Secure; use HTTPS termination for deployed use and omit
`KRANBELK_NOTES_INSECURE_HTTP=1`. Forwarded scheme headers do not change cookie
policy. All routes use a 16 KiB body limit, `Cache-Control: no-store`, nosniff,
frame denial, and a CSP that allows the example's script-free HTML forms.

To add a read-only account at first startup, also set
`KRANBELK_NOTES_READER_USER` and `KRANBELK_NOTES_READER_PASSWORD` (at least 15
Unicode code points and at most 1024 bytes for a new account). The reader can list and view notes in JSON and HTML; writes return
`403`. The HTML pages hide write actions and reject direct visits to the
create/edit forms. Stored roles are checked on every write, including for an
existing session.

Stop the server with Ctrl-C. `KRANBELK_NOTES_DB` can point to another SQLite
file. The script checks the source and prepares an isolated temporary app before
running it. `main.km.in` is copied as `main.km` there because Kinmokusei scans
all `.km` files under the root when locking dependencies; keeping this example
as a template prevents its optional SQLite driver from becoming a framework
dependency. Run the script rather than checking `main.km.in` directly.
The script also sets `KRANBELK_NOTES_VIEWS_ROOT` to this example's templates;
without that setting, only the JSON API is installed. Both transports require
`KRANBELK_NOTES_USER` and a password. New accounts require at least 15 Unicode
code points and at most 1024 bytes; stored shorter credentials can still log in. The first startup
creates a SQL administrator account from these variables, plus the optional
reader account. Later startups retain stored credentials and roles; changing
an environment password does not silently reset an account. The automated
test uses isolated demonstration credentials.

Open `/web/login` for browser sign-in. A visit to `/web/notes` without an
authenticated session redirects there. The login form uses an anonymous
session and hidden CSRF token; successful verification rotates the session ID
and CSRF token. Invalid credentials do not rotate either. The notes list has a
sign-out form that revokes the session.

JSON clients first call `GET /session` to receive an anonymous cookie and CSRF
token. They submit `POST /session/login` with JSON `Username` and `Password`
and the token in `X-CSRF-Token`. The response contains the new token; keep its
rotated cookie and send the new token in `X-CSRF-Token` for POST, PUT, and DELETE
requests. `POST /session/logout` uses the same header and revokes the cookie.
All JSON note routes require a verified session: missing credentials return
`401`, while a missing, stale, or cross-session CSRF token on a write returns
`403`. A valid reader session also receives `403` for writes after CSRF passes.

The API accepts JSON and returns JSON except for a successful delete:

| Request | Body | Success |
| --- | --- | --- |
| `GET /notes` | — | `200` array, up to 100 notes in ID order |
| `GET /notes/:id` | — | `200` note |
| `POST /notes` | `{"title":"first"}` | `201` note and `Location` |
| `PUT /notes/:id` | `{"title":"second","version":1}` | `200` note with incremented version |
| `DELETE /notes/:id` | `{"version":2}` | `204` |

A note has numeric `id`, string `title`, and numeric `version`. The title must
be 1–120 Unicode code points with no leading or trailing whitespace. Updates
and deletes use the supplied version for optimistic locking. Invalid JSON/IDs
return `400`, invalid fields return `422`, missing notes return `404`, stale
versions return `409`, and database errors return a generic `500`.

### Redeem a password reset token

`KRANBELK_NOTES_PASSWORD_RESET=1` explicitly installs
`POST /session/password-reset`. The route is absent by default. This is a
redemption endpoint for a token already obtained from a trusted private recovery
channel; it does not issue tokens or send email. A new notes database starts
without a confirmed recovery destination. The persistent contact/confirmation
services below expose anonymous requests only with the separate
[request setting](#anonymous-reset-requests). The HTML redemption form below
consumes an already-issued token.
Do not accept a destination supplied in a recovery request.

An application-owned private flow obtains a broker with
`const broker = accounts.passwordResetBroker(context)?`, then calls
`broker.issue(subject)?` internally and delivers a non-nil ticket only through
an established destination. The returned ticket and
the broker's nil/CAS distinctions must never be exposed by a public issuance API.
See the [broker protocol](../../AUTHENTICATION.md#password-reset).

The repository also offers
`accounts.passwordResetMailer(context, recipients, transport, options)?` for a
private application service. Supply a `PasswordResetRecipients` resolver holding
only destinations confirmed outside the reset request, an existing SMTP adapter
and fixed sender/HTTPS form URL. The mailer issues a ticket and sends one plain
text message to the configured destination; its token is separate from the URL.
An unknown destination/account sends nothing. A delivery error leaves persisted
proof because acknowledgement may have been lost; retry issues a new proof.
Its lifetime is bounded by the supplied context and ticket deadline. See
[the mail API and contact lifecycle contract](../../AUTHENTICATION.md#private-reset-mail-delivery).
Use `accounts.passwordResetRecipients(context)` for the persistent resolver.
A trusted private caller can save an independently confirmed address using
`setConfirmedResetAddress(context, subject, address)` or revoke it using
`removeResetAddress(context, subject)`. Neither method verifies ownership or
provides HTTP authorization: never mark an address confirmed merely because it
was submitted in a request. The served provider does not expose these trusted
mutations. Public issuance requires the separate opt-in below.
Optional SMTP configuration is described below.

Migration 19 stores address bindings separately from login credentials. Changing,
removing or reconfirming an address rotates its binding and deletes reset proof
in one writer transaction. An empty-address tombstone prevents reuse after
removal. The resolver reads address and reset version from one snapshot; the
mailer pins issuance and the writer CAS to that version. Old snapshots cannot
issue against a changed account, and an already selected old-address token
cannot redeem afterward. Contact changes leave login sessions and MFA unchanged.
Supported contact changes/removals also append a transaction-bound audit event
when `KRANBELK_NOTES_AUDIT_SECRET` is configured. Trusted private provisioning uses
an empty actor, never a claimed logged-in identity. Private callers still own
authorization for trusted provisioning. Use the private
[ownership-confirmation service](#confirm-a-new-recovery-address) for new addresses;
the trusted setter itself does not verify ownership.
Tests use `FakeMailTransport`, real API redemption and separate SQLite pools to
verify rotation, removal, rollback and stale-recipient races; no external message
is sent.

JSON clients first call `GET /session`, retaining its anonymous cookie and CSRF
token. A logged-in session is not required to redeem a reset proof. Submit:

```json
{"Username":"account-name","Token":"private-reset-token","NewPassword":"new-long-password"}
```

Use `Content-Type: application/json` and the bootstrap's `X-CSRF-Token` header.
The request is subject to the same 16 KiB body limit, no-store/security headers,
strict JSON boundary and account password policy as other notes operations.
Unknown fields such as `Role` are rejected. Only the body carries the proof;
no query-token reset route or automatic token logging is added.

| Outcome | Response |
| --- | --- |
| Successful password replacement and proof consumption | 204, no new authentication cookie |
| Invalid JSON or invalid/missing/reissued/expired/stale/replayed proof | 400 |
| Missing session cookie / failed CSRF | 401 / 403 |
| Refused new-password policy or byte bounds | 422 |
| IP/subject attempt budget exhausted | 429 with Retry-After |
| Shared password-work gate full | Generic 503 with Retry-After; proof retained |
| Precommit database/audit failure | Generic 500; transaction rolls back |

Known and unknown subjects with an invalid proof have the same empty 400 response
and no replacement cookie. This is not a timing-equality guarantee. Issuance
response/timing protection and delivery budgets are handled by the separately
enabled [anonymous request flow](#anonymous-reset-requests). Redemption has its own `notes/password-reset` limiter:
60 attempts per IP/minute and 10 per subject/15 minutes by default. When shared
SQLite authentication limits are configured, it uses that same protected store
and key derivation with its own namespace. It does not spend login/registration
budgets. Proof checks precede policy/hash work; valid requests share the existing
four-slot password hasher. Error bodies contain no proof, password or SQL details.

The repository stores one digest/version/expiration row per subject. A new
issuance replaces the older row using the current credential hash/version. Its
write transaction starts with an UPDATE before credential reads, establishing
SQLite's writer transaction before taking the version/expiry decision; see
[SQLite transaction behavior](https://www.sqlite.org/lang_transaction.html#deferred_immediate_and_exclusive_transactions).
Redemption matches the exact digest/version/deadline and samples current time
after this lock. Proof removal, password replacement and an optional audit row
commit together. A write or audit error rolls them all back. Old bound sessions
reject their old credential version on the next authenticated request; existing
session rows remain subject to normal expiry/cleanup. A reset neither changes
roles nor removes/consumes TOTP or recovery factors, and normal login still
requires enrolled MFA.

With `KRANBELK_NOTES_AUDIT_SECRET`, successful redemption records the existing
`password_change` action with outcome `changed`, an empty actor reference and
the keyed target-subject reference. Possessing a reset token does not establish
a logged-in actor identity. Request origin/correlation use the existing trusted
metadata and HMAC audit contract. Proof/password fields never enter the event.
Optional [reset-completion notices](#reset-completion-notices) commit a job in
that same transaction. A separate reset-specific audit action remains outside
this existing action schema.

Only digests are stored; the table holds no plaintext token or delivery address.
Rows are removed on success or replaced on reissue; expired unused rows remain
until application maintenance. The one-row-per-subject key bounds repeated
issuance for existing accounts. Private delivery, bounded cleanup and optional
anonymous requests are described below. A standard framework-wide account store
remains follow-up work.

`sh scripts/test_notes.sh` checks default-off behavior, guest CSRF redemption,
strict input, quota/overload, reissue/replay/expiry, mutation/audit rollback,
credential-session invalidation, unchanged role/MFA and another database
connection. It also captures a synthetic ticket in a private temporary file,
starts eight redemption processes and checks one winner, seven denials, replay
denial and persisted state after restart. These private test controls are never
installed in the served application.

### Confirm a new recovery address

The repository offers a private, typed two-step ownership-confirmation service.
It never marks a destination confirmed merely because an address was submitted.
Both steps require the owner's current password and configured MFA, with a
current credential/reset binding checked after proof verification:

```kinmokusei
accounts.requestRecoveryAddress(workerContext, authenticatedSubject,
  RecoveryAddressRequest {
    Address: proposedAddress, Password: currentPassword,
    Code: currentTOTP, RecoveryCode: "",
  }, transport, RecoveryAddressMailOptions {
    sender: "security@example.test",
    confirmationURL: "https://notes.example.test/account/recovery-address",
  })?;
// Later, authenticate again and submit the separately delivered token:
accounts.confirmRecoveryAddress(workerContext, authenticatedSubject,
  RecoveryAddressConfirmation {
    Token: deliveredToken, Password: currentPassword,
    Code: freshTOTP, RecoveryCode: "",
  })?;
```

Use either TOTP or an unused recovery code, never both; leave both empty without
MFA. Issuance consumes its own MFA proof, so confirmation needs a fresh one.
Use `withAuditOrigin(trustedPeerIP, requestID)` for request-bound audit references.
Select the subject from authenticated state when wiring an HTTP entrance; the
methods verify its proof but do not implement a session/CSRF boundary. The
low-level notes broker is private to the repository.

`transport` can be an explicitly configured SMTP adapter or a fake. The fixed
confirmation URL must point at an application form accepting body-only proof; it
is not derived from HTTP headers. The existing `notes.password-reset-mail` service can also send confirmation
mail when enrollment is explicitly enabled as described below. The private
repository methods remain available for trusted application use; they do not
implicitly enforce the HTTP/mail quotas. An optional script-free form is described below; no background queue is added. Mailbox syntax checks and submitted address text alone establish
no ownership.

Migration 24 stores one pending candidate/version/digest/deadline per account;
25 indexes expiration. Plaintext tokens are never stored. Issuing/reissuing only
replaces this pending row, keeping the active destination and password-reset
proof. The mail body carries a separate 256-bit confirmation token valid for
15 minutes by default. It is a distinct purpose from password reset.

At confirmation, the candidate comes from saved proof, not confirmation input.
A SQLite writer transaction checks its exact address/digest/version/deadline,
current password/MFA/contact binding and actual time after acquiring the lock.
It publishes the address, rotates the binding, consumes pending proof, deletes
password-reset proof and appends `reset_address_change/changed` atomically when
auditing is configured. The verified account is both actor and subject. Audit
failure rolls back all this state. Password, role, MFA configuration and the
ordinary login binding are unchanged by publication itself.

Old pending proofs fail after reissue, password/MFA/contact change or exact
expiry. Supported contact changes/removal also delete the pending row. A
conditional password-hash upgrade during verification changes the binding and
can require a new confirmation request. TOTP/backup proof already consumed is
not refunded on later failure. A delivery error may follow acceptance, so pending
proof remains; reissuing supersedes it. Do not blindly retry one-time proofs or
assume an ambiguous write/delivery error means nothing happened.

Tests use only fake confirmation mail, real PBKDF2 proof and SQLite. They cover
unknown/wrong account proof, reissue/cross-account misuse, active-state retention,
transactional audit rollback, exact/writer-time expiry, independent password
changes, reopen, six authenticated confirmations across two pools with one
success, current MFA at both steps, cancellation and credential changes immediately
after proof verification. [Expired pending-row cleanup](#recovery-proof-cleanup) and the shared send budgets
below are available. [Previous-destination notices](#previous-destination-notices)
can be enabled separately. [Anonymous request admission](#anonymous-reset-requests)
uses its own opt-in and worker. [Core protocol](../../AUTHENTICATION.md#confirming-a-new-recovery-address).

### Authenticated address enrollment API

To expose the JSON enrollment endpoints, enable redemption and configured SMTP
as above, provide the existing protected shared-limit key, then opt in separately:

```sh
export KRANBELK_NOTES_RECOVERY_ADDRESS=1
export KRANBELK_NOTES_RECOVERY_ADDRESS_URL=https://notes.example.test/account/recovery-address
```

This requires `KRANBELK_NOTES_PASSWORD_RESET=1`, `KRANBELK_NOTES_RESET_MAIL=1`, valid
SMTP settings and `KRANBELK_NOTES_LIMIT_SECRET` (32–1024 bytes from protected
configuration). The URL is a fixed trusted HTTPS application form URL with a path and no
query/fragment. It can point to your frontend or the built-in
[HTML enrollment form](#html-recovery-address-enrollment) when views are enabled. The flag accepts only `0`/`1` and
is disabled by default. A URL left behind while disabled, enrollment without
mail, an invalid URL, or missing shared-limit key refuses startup. There is no
memory-limit fallback for this feature and no environment switch for fake mail.

Both routes require a credential-bound login cookie and its `X-CSRF-Token` with
`Content-Type: application/json`. The subject always comes from the session,
including for administrators. The DTOs accept only their declared fields and
reject query strings. No input can select another username; confirmation cannot
supply a new candidate. Body limits and no-store/security headers remain in force.

| Route | Body fields | Success |
| --- | --- | --- |
| `POST /session/password-reset/address/request` | `Address`, `Password`, optional `Code` or `RecoveryCode` | Empty202 after synchronous transport acceptance; address is still pending |
| `POST /session/password-reset/address/confirm` | `Token`, `Password`, optional `Code` or `RecoveryCode` | Empty204 after atomic publication/audit |

Fresh current password/configured MFA is required at both stages. They share the
sensitive-operation IP/subject limiter and password-work gate. Request validates
the candidate, verifies password/MFA, then reserves mail budget **before** issuing
new proof. Default reservations are 3 per account/15 minutes, 3 per destination/
hour and 100 total/hour under `notes/recovery-address/mail`. This namespace covers
enrollment confirmation sends only; the private password-reset sender does not
use it. These typed defaults are application policy, not environment tuning.

Destination abuse buckets ignore display names and lowercase the parsed mailbox;
this does not change the actual recipient. All three axes use the existing shared
SQLite store and a derived stable key. Reservations survive process/kernel restart.
A later-axis denial retains earlier counts. Delivery/backend failure and ambiguous
SMTP acknowledgement do not refund budgets. Store failure fails closed. Syntax,
authentication/CSRF and wrong password/MFA refusals do not consume mail budgets;
authentication attempt quotas still apply. MFA already consumed before a mail
budget denial is not refunded, so retry requires fresh proof.

HTTP429 has a generic `rate_limit_exceeded` body and rounded-up `Retry-After` for
the first denied budget. It issues no new token or replacement pending proof.
Confirmation uses no mail reservation and remains available after send-budget
exhaustion. Invalid JSON/query/unknown fields return400, invalid candidate422,
missing/stale login or wrong password/MFA401, CSRF403, stale credential race409,
and password-capacity refusal503. Store/audit/SMTP errors return generic500.
Responses contain no token/password/address or selected budget identity, and do
not rotate login cookies. SMTP delivery may have happened before an error: do not
assume500 means proof was erased or automatically resend a one-time request.

The provider uses the configured STARTTLS/system-trust transport and caller-owned
context with ticket/SMTP deadlines; shutdown closes delivery. It captures trusted
peer/request-ID references for successful confirmation audit. Tests use a code-only
fake transport seam and verify guarded/absent routes, invalid settings, own-account
targeting, fresh password/TOTP/backup codes, audit rollback, destination/account/
total quotas, failed-send retention, privacy of stored keys and budget persistence
across restart. No external mail is sent.

This enrollment setting does not expose anonymous password-reset issuance; use
the separate [anonymous request setting](#anonymous-reset-requests). Optional
[old-destination notices](#previous-destination-notices) and
[recovery proof cleanup](#recovery-proof-cleanup) are available as
an explicit bounded maintenance command. The optional HTML entrance below shares its policy.

### HTML recovery address enrollment

Enable the same enrollment/SMTP/shared-limit settings as the API and provide the
notes view root through `KRANBELK_NOTES_VIEWS_ROOT`. The `serve` wrapper supplies
this root for the example. For confirmation mail leading to the built-in form,
set the trusted URL explicitly:

```sh
export KRANBELK_NOTES_RECOVERY_ADDRESS_URL=https://notes.example.test/web/recovery-address/verify
```

No additional HTML flag is needed. With views and enrollment enabled, the signed-in
notes list includes **Recovery address**, including for reader accounts. Without
both, the routes/link are absent. A missing/broken enabled template stops startup.
No action derives the mail URL from request Host/forwarding headers.

| Route | Behavior |
| --- | --- |
| `GET /web/recovery-address` | Request form: address, current password, optional TOTP or recovery code |
| `POST /web/recovery-address/request` | Authenticate, reserve the same mail budgets as JSON, issue pending proof and send once;303 to verification |
| `GET /web/recovery-address/verify` | Confirmation form: received token, current password, fresh TOTP or recovery code |
| `POST /web/recovery-address/confirm` | Verify and atomically publish/audit;303 to completion |
| `GET /web/recovery-address/complete` | Authenticated informational page, no form and no mutation |

Anonymous/stale credential-bound sessions redirect to the fixed sign-in URL
before form processing. Signed-in POSTs require their hidden CSRF token (the
usual explicit CSRF header is also supported). Password/MFA is checked freshly
at both steps. Forms are script-free and retain the existing no-store/CSP/frame
protection; the enrollment group sets `Referrer-Policy: no-referrer` before
authentication/CSRF handling. Browser autofill/history are client-owned.

Only URL-encoded body fields are accepted. Required `Address`/`Password` or
`Token`/`Password` must occur once in the body; optional `Code`/`RecoveryCode` and
`_token` also cannot repeat. Unknown/mixed-stage fields and query parameters are
rejected. No username is accepted: the session selects the owner. View models
contain no submitted address, password, confirmation token, TOTP or recovery code.
Every new/error form starts with blank fields; none is put in flash/session data,
hidden proof fields, redirects or response URLs. The hidden CSRF value is the
only session token rendered. Re-enter details after an error.

The HTML/API send handlers use one admission helper and the same provider-owned
limiter/store. HTTP429 includes `Retry-After`, preserves existing pending proof,
and links to the confirmation step. Send quotas do not prevent confirming already
received proof. Failed owner proof returns a generic401 form, invalid bodies400,
invalid address422, lost credential comparison409 and password-work overload503.
Backend/delivery/audit failures render generic500 without private error details;
the message avoids treating an ambiguous failure as definite non-delivery.
Earlier middleware failures, including sensitive-operation quotas, can retain
the existing JSON rejection. Credentials/CSRF are never rotated by these handlers.

The fixed303 transitions implement Post/Redirect/Get. Completion reload does no
SQL mutation, and submitting the same confirmation proof again is rejected.
Visiting completion directly is informational, not proof that a change happened.
Transactional publication, proof revocation and audit rollback are identical to
the JSON/private service. An audit failure keeps the old address/reset proof and
pending confirmation; already consumed MFA proof is not refunded.

`sh scripts/test_notes.sh` checks authenticated views, strict fields/query,
missing/cross CSRF, no secret reflection, shared JSON/HTML budgets, delivery failure,
audit rollback, session preservation, PRG/reload/replay and disabled routes.
`KRANBELK_BROWSER=1 sh scripts/test_notes.sh` or `sh scripts/test_notes.sh browser`
also runs both the existing reset browser flow and this enrollment flow in
isolated Chrome profiles. The enrollment flow signs in a reader, follows the link,
checks fresh-proof errors and hostile input, requests fake mail, checks quota
retention, confirms once, reloads and rejects replay. Desktop1440px/mobile390px
screenshots and request-URL checks cover layout/secret omission. No real mail or
production-only control route is used.

### Remove your reset address

With `KRANBELK_NOTES_PASSWORD_RESET=1`, an authenticated account can remove its
own recovery destination using `DELETE /session/password-reset/address`. This
does not require SMTP configuration. Send the current login cookie, JSON content
type and that session's `X-CSRF-Token`, with a typed body:

```json
{"Password":"current-account-password","Code":"current-TOTP-if-configured","RecoveryCode":""}
```

The current password is always required, together with the configured MFA proof.
Use either `Code` or `RecoveryCode`, never both; omit/empty both for an account
without MFA. This operation checks proof again even if login or a recent
confirmation already succeeded. It uses the shared sensitive-operation IP/subject
budgets and password-work gate. The target is always the authenticated subject;
unknown fields such as `Username`/`Address`, malformed JSON and any query string
are rejected. A reader can remove its own address; being an administrator grants
no ability to select another account through this endpoint.

Success is empty HTTP204, with no new/cleared cookie. In one writer transaction,
the adapter checks the verified password/MFA version, rotates the reset binding,
saves an empty-address tombstone, deletes outstanding reset proof and appends
`reset_address_remove/changed` when audit is configured. Other accounts, password,
role and MFA configuration remain unchanged. Removing an already empty address
still rotates its binding and records a fresh mutation. It does not delete the
account or reset its password/MFA. The ordinary session remains valid when its
credential binding has not changed.

Missing/stale login or wrong password/MFA returns HTTP401, CSRF failure403, invalid
body/query400, a credential change after proof verification409, quota refusal429,
and password-work overload503 with `Retry-After: 1`. Storage/audit failures return
a generic500. Audit failure restores address, binding and reset proof together.
TOTP/backup codes already consumed for proof, and a conditional password-hash
upgrade during verification, are not rolled back; such an upgrade can invalidate
the older session binding. Do not automatically retry one-time proofs after an
ambiguous response. No password, code, raw address or reset token enters the audit
row or response. Optional [previous-destination notices](#previous-destination-notices)
are staged atomically and delivered separately after commit.

Migrations 20–23 extend the audit action constraint transactionally and preserve
all existing event fields. Integration tests verify migration rollback/reopen,
self-only targeting, cookie/CSRF checks, wrong/ambiguous/spent MFA proof, overload
and quota rejection, audit rollback, password/factor writer races and retention
of the ordinary session. Registration/replacement uses the separate
[ownership-confirmation service](#confirm-a-new-recovery-address), with an optional
[authenticated JSON entrance](#authenticated-address-enrollment-api). The [HTML entrance](#html-recovery-address-enrollment) is available with the same
enrollment settings and a configured view root. This deletion endpoint cannot mark a new
destination confirmed.

### Configure private reset mail

Enable the private delivery service explicitly, alongside redemption:

```sh
export KRANBELK_NOTES_PASSWORD_RESET=1
export KRANBELK_NOTES_RESET_MAIL=1
export KRANBELK_NOTES_RESET_MAIL_HOST=smtp.example.test
export KRANBELK_NOTES_RESET_MAIL_FROM=security@example.test
export KRANBELK_NOTES_RESET_MAIL_URL=https://notes.example.test/web/password-reset
```

Supply credentials through protected process configuration when the relay needs
authentication. No password belongs in source or a command example. The complete
settings are:

| Variable | Required/default | Meaning |
| --- | --- | --- |
| `KRANBELK_NOTES_RESET_MAIL` | Disabled; `0` or `1` | Register the private service only for `1` |
| `KRANBELK_NOTES_RESET_MAIL_HOST` | Required when enabled | DNS name or unbracketed IPv4/IPv6; no scheme or port |
| `KRANBELK_NOTES_RESET_MAIL_PORT` | `587` | Decimal 1–65535; implicit TLS port 465 is unsupported |
| `KRANBELK_NOTES_RESET_MAIL_USERNAME` | Empty | SMTP PLAIN identity after verified STARTTLS |
| `KRANBELK_NOTES_RESET_MAIL_PASSWORD` | Empty | Required together with username; preserved without trimming |
| `KRANBELK_NOTES_RESET_MAIL_TIMEOUT` | `10s` | Positive duration, at most `2m`, for the entire SMTP exchange |
| `KRANBELK_NOTES_RESET_MAIL_FROM` | Required when enabled | One fixed sender mailbox |
| `KRANBELK_NOTES_RESET_MAIL_URL` | Required when enabled | Fixed trusted HTTPS reset form URL with a path and no query/fragment |
| `KRANBELK_NOTES_RECOVERY_ADDRESS` | Disabled; `0` or `1` | Opt in to authenticated enrollment with shared limits |
| `KRANBELK_NOTES_RECOVERY_ADDRESS_URL` | Required for enrollment | Fixed trusted HTTPS ownership-confirmation form URL |

Username/password must both be set or both empty. Their limits are 1024/4096
bytes. Leaving both empty supports a relay accepting unauthenticated submission,
while still requiring STARTTLS and a valid certificate. The transport uses system
trust; no environment setting disables certificate validation, enables plaintext
fallback or switches to fake delivery. Keep secure cookies enabled for deployment
and configure the form/frontend at the selected HTTPS URL. HTTP Host/forwarding
headers never select the sender, SMTP server or form URL.

Settings left behind while the flag is disabled fail startup rather than being
silently ignored. Syntax, bounds, redemption enablement, sender and URL are
validated during service registration before provider boot/listening; errors do
not include supplied settings. Startup creates the transport without dialing,
issuing a token or sending a message. This validates configuration shape, not
SMTP reachability, credentials or inbox delivery.

Application code inside the example can resolve the configured service after
successful kernel startup:

```kinmokusei
const services = kernel.services().resolver()?;
const delivery = services.get(resetMailKey)?;
delivery.send(workerContext, canonicalSubject)?;
```

Each call resolves the current persistent confirmed destination, creates account
callbacks using the caller's context, and synchronously sends one message. It
does not retain startup's temporary context. Parent cancellation/deadline and the
ticket expiry bound delivery; kernel shutdown closes the service, cancels selected
context-aware calls and rejects later calls. Cancellation is cooperative and does
not wait for a transport ignoring context. Closing/delivery failure cannot undo a
message already accepted by SMTP, so issued proof is retained and callers must
handle ambiguous acknowledgement without blindly retrying.

This SMTP setting alone installs no anonymous reset-issuance endpoint or automatic worker.
The separately enabled [enrollment API](#authenticated-address-enrollment-api)
connects the ownership-confirmation process. Resolve only from trusted private application code until
the separate public request flow is enabled. Fake injection is a
code-level test seam, unavailable through environment settings. Tests verify
configuration rejection, no-send startup, fake delivery through real redemption,
caller/startup/shutdown contexts and disabled service absence. The core suite
also sends to an isolated loopback STARTTLS fixture and rejects missing STARTTLS
or an untrusted certificate; it sends no external mail.

### Anonymous reset requests

After configuring redemption and private SMTP above, enable the JSON request
route separately and provide the existing stable shared-limit key:

```sh
export KRANBELK_NOTES_RESET_REQUESTS=1
# KRANBELK_NOTES_LIMIT_SECRET: the protected 32–1024 byte shared quota key
```

Without the flag, `POST /session/password-reset/request` is absent. With it,
clients first obtain an anonymous cookie and CSRF token through `GET /session`,
then post strict JSON with only `Username` and the `X-CSRF-Token` header:

```json
{"Username":"alice"}
```

Subject strings must be valid UTF-8, 1–512 bytes with no edge whitespace, and
are matched exactly. The caller cannot choose a destination or URL. Unknown
fields, query parameters, malformed/trailing JSON and invalid subjects return
400; missing cookie returns401 and failed CSRF403. Input checks do not query
account state.

For a valid admitted request, the response is **empty HTTP202**, `no-store`, with
no new cookie, location, receipt, destination or token. Existing accounts,
unknown names and accounts without a confirmed address follow this same path.
The HTTP handler performs no account lookup, password work, proof issuance or
SMTP call. It durably stages a subject/time job; all eligibility decisions occur
in the worker. This removes direct account/SMTP latency from the response path,
following [OWASP's asynchronous recovery guidance](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html).
It is not a constant-time network or resource-isolation guarantee: DB contention,
traffic and infrastructure still affect timing. Clients should display a generic
message such as “If this account is eligible, recovery instructions will be sent.”

Admission uses shared SQLite submission budgets: 30/IP/hour, 300 total/hour and
3/subject/15 minutes. IPs are canonicalized; subject matching is case-sensitive.
IP/global refusal returns empty429 with rounded `Retry-After`, independently of
account existence. Subject refusal is silently202 and queues nothing. Keys are
HMAC references, not raw subjects/IPs. Each reservation is atomic; earlier
reservations survive later refusal, cancellation or staging failure. Other
authentication/confirmation budgets remain separate and no account is locked.
Use [shared sessions](#shared-sessions-and-recent-authentication) too when cookie
bootstrap and requests may reach different application workers.

Migration30 adds a fingerprint of the sender/reset URL, shared key identity and
versioned request policy. Startup requires the same configuration on every
producer/worker; omission, URL/key drift or missing shared limits refuses startup.
Once enabled, disabling/changing this policy needs an application-owned migration
and a plan for queued requests. SMTP credentials can rotate without changing it.

Run the bounded dispatcher explicitly with the same DB, redemption, SMTP,
request/notice flags and shared key as the application:

```sh
sh scripts/test_notes.sh recovery-work --help
sh scripts/test_notes.sh recovery-work --limit 10
# A prebuilt binary accepts: notes recovery:work --limit 10
```

Help needs no configuration. Limits default to10, maximum100, using the same
canonical decimal syntax as the notice worker. Working requires an existing file,
exact current migration/Outbox/settings schema and matching persisted policies;
it does not migrate, seed accounts or install policies. With persisted MFA, provide
the protected `KRANBELK_NOTES_TOTP_SECRET` and its `KRANBELK_NOTES_USER` subject;
the worker verifies/loads existing factor configuration without creating factors,
consuming codes or requiring account passwords. Missing/wrong factor settings
refuse startup before claiming jobs.

The dispatcher handles reset requests, address notices and optional
[reset-completion notices](#reset-completion-notices). Output is only
`{"processed":N}`; this counts acknowledged jobs, including unknown/ineligible,
expired and mail-budget-suppressed requests. It is not an email-delivery count
or a public status API. The first failure exits nonzero and preserves earlier
acknowledgements. The old `recovery-notices:work` command refuses a DB with public
requests or completion notices configured, so it cannot consume a job through
the wrong handler.

Only the subject, format version and submission time enter request jobs. There
is no address, password or plaintext proof in them. The worker discards jobs at
age10minutes or older, resolves the **currently confirmed** recipient and pins
issuance to that credential/contact version. Unknown accounts or missing/removed
destinations are acknowledged without proof or mail. Before issuance it reserves
3/account/15minutes, 3/destination/hour and100 total/hour in a separate shared mail
budget; refusal also acknowledges without issuing proof. SMTP errors and these
decisions never change a previously returned HTTP202.

Each reset job gets **one delivery attempt** with a three-minute lease. A send
error or ambiguous SMTP acknowledgement marks the job failed and may leave
valid issued proof. A crashed worker leaves its lease until reclaim marks the
exhausted job failed. There is no automatic reissue/resend: that could supersede an
already delivered token. A new admitted request or deliberate private Outbox
requeue issues a fresh token; operators must account for possible duplicates.
Successful/ignored requests are deleted. Failed jobs retain plaintext subject/time
for private inspection; restrict DB/backups accordingly. The anonymous producer
refuses staging when total Outbox occupancy reaches800 (empty503); notices retain
the remaining200 slots up to their1000-row limit. Storage failure returns generic
500. These failures depend on queue/storage state, not account eligibility.
The example installs no automatic scheduler, failed-job purge or account lockout.

Tests cover uniform replies, strict input/CSRF, no synchronous mail/proof,
redemption, recipient changes, SMTP failure without automatic reissue, silent
subject limits, capacity, MFA loading, mixed dispatch and8-process admission.
The real CLI is also tested against unknown-only jobs without external SMTP.
The optional HTML request form below shares this service. Reset-completion
notifications have the separate opt-in below.

### HTML reset requests

With `KRANBELK_NOTES_RESET_REQUESTS=1` and a configured view root, the provider
adds a “Forgot your password?” link to the sign-in page and these named routes:

| Route | Behavior |
| --- | --- |
| `GET /web/password-reset/request` | Show an anonymous request form, reusing the current session or creating an anonymous cookie/CSRF pair |
| `POST /web/password-reset/request` | Check the body/CSRF and call the same request service as JSON |
| `GET /web/password-reset/requested` | Show generic recovery instructions without account lookup, session creation or further submission |

There is no additional enablement flag. The HTML routes/link are absent when
public requests or views are disabled. The existing “Use a reset token” link and
redemption form remain available with their own redemption/view settings.
Existing signed-in cookies may use this public flow without changing their
identity; the request handler requires only a valid session/CSRF pair.

The script-free form posts exactly one body `_token` and `Username`, without URL
parameters. Missing/invalid subject, duplicate/unknown fields and query parameters
return400; failed or cross-session CSRF returns403, and absent session returns401.
Its username control follows the existing128-character UI limit; the shared
service still enforces its bounded UTF-8 subject rules. Submitted identities are
never placed in the view model, flash, URL or restored inputs, including error
pages. Browser autofill/history remain client-owned.

Known, unknown, address-less and silently subject-suppressed requests all return
the same303 redirect to `/web/password-reset/requested`, with no new cookie or
receipt. The completion page contains the same generic instructions and fixed
sign-in/token-form links for every subject, with no form or input. Direct visits
are informational and prove no request was accepted or delivered. Reloading it
does not enqueue, issue proof or send mail. No account/recipient lookup, password
work or SMTP call runs on these HTML routes. Responses use `no-store`,
`no-referrer` and the existing restrictive script-free CSP.

JSON and HTML use the same service instance and SQLite IP/subject/global budgets;
switching formats cannot bypass a limit. IP/global refusal renders a blank
generic429 form with `Retry-After`. A full queue renders503 and other staging
failures render generic500, retaining earlier quota reservations and exposing no
supplied identity or backend message. Accepted jobs follow the same dispatcher,
expiry, current-recipient and single-attempt rules above. The completion page is
not a delivery-status endpoint.

Native tests cover default-off routes/link, body provenance, missing/duplicate/
extra fields, CSRF, generic errors, queue capacity, reload and shared JSON/HTML
quotas, then issue/deliver and redeem a real proof with FakeMailTransport. The
Chrome suite follows the sign-in link, checks blank error inputs and adversarial
content, compares known/unknown completion pages, reloads, shares a session with
an API client, and runs a bounded fake worker before using the mailed token in
the existing reset form. Desktop/mobile screenshots and URL/secret checks are
included. Run `sh scripts/test_notes.sh browser`, or set `KRANBELK_BROWSER=1` for
the full native/process/browser suite. No external SMTP is contacted.

### Reset-completion notices

With password-reset redemption and private SMTP configured, enable informational
mail after a successful password reset:

```sh
export KRANBELK_NOTES_RESET_NOTICES=1
export KRANBELK_NOTES_RESET_NOTICES_URL=https://app.example.test/account/help
```

This setting is independent of public reset requests and address-change notices;
it works with privately issued tokens and either JSON or HTML redemption. It is
off by default. The URL is a fixed trusted HTTPS help/sign-in page without query,
fragment or credentials. It carries no proof and must not perform an automatic
undo or account mutation. The sender uses the existing reset SMTP configuration.
No new password, hash, digest, reset token or MFA secret enters the notice.

Migration31 adds a fingerprint of the sender/help URL and versioned delivery
policy. Startup pins it, and every updated reset adapter checks the stored policy
under the writer lock. Later startup cannot silently omit, disable or change the
setting; a privately constructed account repository must configure it too before
redeeming tokens. Changing the pinned policy requires an application-owned
migration and a plan for queued notices. SMTP credentials can rotate without
changing it. Coordinate the rollout and stop older application/worker processes
before activation: persisted settings cannot change an already running older
binary's behavior.

At successful redemption, the writer consumes the exact proof, replaces the
password, appends the existing optional `password_change/changed` audit event and
stages one notice job **in the same transaction**. Its recipient is the confirmed
address read under that writer lock. Staging failure, queue capacity or audit
failure rolls back password, proof, audit and notice together; API/HTML storage
failures return generic500 and the unconsumed proof may still be used. Incorrect,
expired, replayed or policy-rejected proof stages no notice. Concurrent redemption
commits one password update and one notice. Existing role and MFA state remain.

There is no SMTP call in the password transaction. The job contains only version,
subject and recipient. It is an immutable destination snapshot: later removal or
change of the recovery address does not reroute or discard this completed-reset
alert. If no nonempty confirmed destination exists at commit time, a privately
authorized reset still succeeds and stages no mail; the adapter invents no
fallback destination and accepts none from redemption input. Normal authenticated
password changes and merely requesting reset instructions do not use this hook.

Run the existing bounded dispatcher with the same database, redemption, SMTP and
all configured request/notice settings:

```sh
sh scripts/test_notes.sh recovery-work --limit 10
# Prebuilt example: notes recovery:work --limit 10
```

The completion-only worker requires no account password, shared-quota key or MFA
secret: it sends the committed recipient snapshot and performs no account lookup.
When public requests are enabled too, their existing quota/factor requirements
still apply. Workers verify the current migration/Outbox/settings schema and
matching policies without migrating, seeding accounts or installing policy.
`recovery-notices:work` refuses completion-notice settings, including omission of
a persisted completion policy; use the combined dispatcher.

Completion notices use a three-minute lease, five attempts and a one-minute retry
delay. Retry sends the same informational event without reissuing proof or
changing credentials. Delivery is **at least once**: SMTP acceptance followed by a
lost acknowledgement/crash can duplicate a notice. Mail failure after commit
cannot roll back the reset. Exhausted jobs remain `failed` for private inspection
and deliberate Outbox requeue; they are not automatically purged. Acknowledged
jobs are deleted. There is no automatic worker/scheduler installation.

The 1,000-row Outbox limit includes completion/address notices and all pending,
leased and failed jobs. Anonymous producers stop at800 rows, leaving200 shared
slots for security notices; a completely full Outbox refuses a reset that must
stage a notice. Monitor/drain the backlog. Pending/failed jobs contain plaintext
account/confirmed-mailbox data, so restrict DB/backups to trusted operators.

Tests use only FakeMailTransport. They cover token/policy rejection, missing
destination, atomic audit/staging/capacity rollback, visibility before commit,
request-scoped repositories, API/HTML redemption, proof replay, immutable recipient
after removal, independent-pool restart/retry, policy omission/mismatch, unchanged
MFA/role, three job kinds in one dispatcher and concurrent single consumption.
The real CLI is exercised with an empty completion queue and no external SMTP.

### Previous-destination notices

With redemption and private SMTP configured above, opt in to notifications for
changes/removal of an already confirmed recovery address:

```sh
export KRANBELK_NOTES_RECOVERY_NOTICES=1
export KRANBELK_NOTES_RECOVERY_NOTICES_URL=https://app.example.test/account/help
```

The URL is a fixed HTTPS help/sign-in page without query, fragment or credentials;
it carries no proof and performs no automatic cancellation or account mutation.
This opt-in does not require the public enrollment API. Migrations 26–29 install
the SQLite Outbox and a fingerprint of the sender/help URL/delivery policy.
Startup pins that policy; later startup or private account repositories cannot
silently disable or change it. All producers and workers must use the same
settings. SMTP credentials may rotate without changing the fingerprint. Changing
the pinned policy requires an application-owned migration and a plan for queued
notices; deleting the settings row is not a configuration switch.

The account writer snapshots the previous nonempty address and saves one notice
job together with the new binding, proof invalidation and optional audit. Failed
staging, a full Outbox or audit failure rolls back the complete mutation. Initial
enrollment and repeated removal of an empty address have no old destination and
stage no notice. Reconfirmation of a nonempty address rotates its binding and
stages a change notice. Merely requesting confirmation stages no change notice.
No SMTP call runs inside the writer transaction.

Run a bounded worker explicitly, for example from a scheduler, using the same DB,
redemption, SMTP and notice environment settings as the application:

```sh
sh scripts/test_notes.sh recovery-notices --help
sh scripts/test_notes.sh recovery-notices --limit 10
# A prebuilt example binary accepts: notes recovery-notices:work --limit 10
```

`--limit` defaults to 10 and accepts canonical decimal integers 1–100. Help needs
no DB, mail settings or account credentials. Working requires an existing regular
database file, exact current migration history/Outbox schema and an existing
matching policy. It never migrates, seeds accounts or changes policy. Successful
output is only `{"delivered":N}`; the first failure exits nonzero, preserving
earlier acknowledged sends. There is no daemon installed by the example.

Jobs store a bounded account identifier, the **previous** recipient and the
change/removal kind. They contain no new destination, password, verification or
reset token. Delivery uses this committed snapshot even after subsequent address
changes. Messages contain a fixed subject, quoted account label and plain-text
help link. Restrict DB/backups to trusted operators: pending/failed jobs contain
the old address in plaintext. Acknowledged jobs are deleted.

Delivery is **at least once**. A crash or lost SMTP acknowledgement can produce a
duplicate; notices must remain informational. The worker uses a three-minute
lease, five attempts and a one-minute retry delay. A failed delivery retains its
job and cannot undo the committed address change. Exhausted jobs stay `failed`
for private inspection/requeue through the [Outbox API](../../OUTBOX.md); they are
not automatically purged. The 1,000-row capacity counts pending, leased and failed
jobs and can block later address mutations until operators resolve the backlog.
The [recovery dispatcher](#anonymous-reset-requests) handles these notices,
optional reset-request jobs and completion notices together. Use `recovery:work`
when public requests or completion notices are configured; the notice-only
command refuses those configurations. Other job
types need an application dispatcher. Reset-proof cleanup does not delete jobs.

Tests use FakeMailTransport only and cover confirmation/removal, transactional
rollback, capacity, policy mismatch/omission, visibility from a second pool,
restart/retry, two workers and malformed payload rejection. Anonymous requests
have the separate opt-in above.

### HTML password reset

With both `KRANBELK_NOTES_PASSWORD_RESET=1` and the view root configured, sign-in
shows **Use a reset token**, linking to `GET /web/password-reset`. The normal
serve script configures the view root. Disabling the feature omits the routes
and link; a missing/broken enabled template stops startup like other notes views.
The form is script-free and uses an anonymous session and hidden CSRF field.
It asks for Username, Token, NewPassword and Confirmation. Recovery-token input
uses a password field; new-password fields use the `new-password` autocomplete
hint. Browser autofill/history behavior belongs to the client.

`POST /web/password-reset` accepts only URL-encoded body fields. Missing,
duplicate or unknown fields and URL query parameters are rejected; query values
cannot fill missing body fields. GET form/completion URLs also reject query
parameters. Keep reset tokens out of URLs and upstream logs. No token-bearing
link, hidden reset proof or password value is generated by these pages.

The form uses the same broker, transactional audit and `notes/password-reset`
budget as JSON redemption. Failed confirmation/policy checks return 422; invalid
proof returns the same generic 400 across subjects. Error views retain only the
entered username (bounded and escaped), with token/password/confirmation left
blank in server responses. No secret is put in flash or session attributes.
CSRF failures, quotas, overload and backend failures retain the existing 401/403,
429, 503 and generic 500 behavior. Middleware failures may return the existing
generic JSON error instead of a form. Form views and POST rejection responses
use no-store/no-referrer plus the existing restrictive CSP and frame denial.

Success responds 303 to `/web/password-reset/complete`, a static informational
screen linking to sign-in. It contains no form or identifying receipt, issues no
authentication cookie, and performs no account lookup or mutation on reload.
The user signs in normally, including MFA when enrolled. A later POST with the
spent token is rejected without another password/audit update. Confirmation/policy
refusals, wrong-token submissions and precommit audit failures do not consume the
stored proof. A current unexpired proof can still be used later. The shared
layout includes a mobile viewport declaration.

The native notes integration test checks body provenance, missing/duplicate/extra
fields, CSRF, confirmation/policy failures, escaped usernames, secret omission,
query rejection, audit rollback, PRG/replay and shared API/HTML budgets. Run the
actual Chrome form flow separately or alongside that suite:

```sh
sh scripts/test_notes.sh browser
KRANBELK_BROWSER=1 sh scripts/test_notes.sh
```

The browser test uses a private temporary database, loopback listener and isolated
Chrome profile. It follows the sign-in link, submits confirmation/policy failures
and an adversarial username, verifies blank secret fields, checks desktop/mobile
screenshots, then confirms one update and no repeated update after reload/replay.
Its token-issuing test control is enabled only by the explicit private fixture
mode, never by the served notes provider. Node 22+ and Chrome are required;
`KRANBELK_CHROME` selects the binary and `KRANBELK_BROWSER_ARTIFACTS` the screenshot
directory. The separate anonymous JSON/HTML request flow, private SMTP delivery
and authenticated enrollment are available through the opt-in settings above.

### HTML notes and authenticated password changes

The HTML routes use the same repository and SQLite file:

| Request | Purpose |
| --- | --- |
| `GET /web/notes` | List notes and show a one-shot notice |
| `GET /web/notes/new` and `POST /web/notes` | Create form and submission |
| `GET /web/notes/:id` | Show a note and its delete form |
| `GET /web/notes/:id/edit` and `POST /web/notes/:id` | Edit form and submission |
| `POST /web/notes/:id/delete` | Delete with the current version |

HTML note forms use named URLs, a verified server-side session, a hidden CSRF
token, and `303` redirects. Invalid input is restored with a one-shot error;
successful changes show a one-shot notice. Template output is HTML-escaped.
Updates and deletes use the same optimistic version check as the JSON API;
after a conflict, the screen displays the attempted title alongside the
current version for review. A missing note returns `404`. The memory session
and flash store is local to one process, while notes and accounts remain in
SQLite. Cookies are Secure by default; integration checks and explicitly selected
local HTTP mode disable that flag for their HTTP transport.
Passwords use Kranbelk's shared [PasswordHasher adapter](../../AUTHENTICATION.md#password-hashing)
with a random salt and 600,000 PBKDF2-HMAC-SHA256 iterations. Existing encoded
hashes remain readable. A successful login upgrades an older work factor using
an atomic old-hash predicate; a competing password change is preserved and
prevents that stale login. Wrong passwords never rewrite stored hashes. The
integration checks cover migration, unchanged current hashes, and competing
changes, alongside the existing HTML / JSON login and role checks.
The example also supplies `POST /session/password` with strict JSON
`CurrentPassword` / `NewPassword`, authenticated-session and CSRF checks.
A successful change uses an atomic old-hash predicate, clears the current cookie,
and invalidates every old credential-bound session. The old password no longer
logs in; the replacement can establish a fresh session. Clients call
`GET /session` again to obtain an anonymous session/token before signing in.
Bindings use the stored hash's fingerprint, so work-factor-only upgrades also
invalidate older bound sessions. Public recovery requests require the separate
opt-in above; direct mail delivery remains private application code. See the
[shared password-change and binding contracts](../../AUTHENTICATION.md#password-changes).

The provider shares a limited hasher with four simultaneous callback slots
across login, registration, confirmation, password changes and recovery-code
issuance, including dummy work and hash upgrades. At capacity it returns generic
503/no-store with `Retry-After: 1`, without calling the hasher or issuing a new
cookie. This process-local capacity complements the IP/subject quotas.

Optionally set `KRANBELK_NOTES_PASSWORD_BLOCKLIST` to an operator-controlled
UTF-8 file containing one full password per LF/CRLF line (empty lines skipped,
spaces significant). It is loaded once at startup, bounded to 8 MiB and 100,000
entries; invalid/unreadable files refuse startup. No corpus is bundled and no
password is sent to an external service. The common policy rejects listed new
seeds/registration/password changes, never existing logins or hash upgrades.
Without a file, length/encoding checks still apply. See the
[policy and capacity contract](../../PASSWORD_SECURITY.md).

Set `KRANBELK_NOTES_AUDIT_SECRET` to a protected, random 32–1024 byte key to
persist admitted HTML/JSON login and confirmation verification outcomes.
Migration 6 adds `security_audit_events`: action/result/time and keyed references
to actors, subjects, peer IPs and server-generated request IDs. No raw password,
cookie, identity, address or request ID is written to that table. Records persist
across connections/restarts; once history exists, missing key configuration
refuses startup. Audit write failure returns generic 500 before fresh cookie
issuance, while existing reads and logout remain usable. Earlier MFA consumption
or hash upgrades can already have committed. Verification rows describe proof
checks, not evidence of cookie delivery. Bodies/CSRF/quota denials stay ahead of recording;
quota-denied floods do not append rows. Registration, password/role changes and
recovery-set replacement and supported reset-address changes/removals append
their mutation audit in the same transaction.
Audit append failure rolls those writes back; actor/version comparisons remain
in the write, and request origin is captured on a separate repository instance.
Duplicate registrations record `conflict` with the same public 204 response;
with a failed audit store both new/duplicate registrations return generic 500.
Earlier MFA consumption stays spent. Post-commit cookie/delivery failure cannot
undo either committed row. Bootstrap seeds, raw SQL and automatic hash upgrades
are outside these mutation hooks. Monitoring, retention and notifications remain
separate work. See the
[audit contract](../../SECURITY_AUDIT.md).

Self-service TOTP enrollment/replacement,
helpdesk recovery, passkeys, a hosted breach adapter, and
a complete production account-management flow remain separate work. See the
[security model and remaining priorities](../../SECURITY.md).

Authentication endpoints use bounded, provider-owned quotas. HTML and JSON
login share 60 admissions/minute/IP and 10 admissions/15 minutes/subject.
Registration has a separate budget with the same starting values; password and
role changes share a separate budget keyed by the authenticated actor. All
admitted attempts count, including success. Quota refusal returns generic 429
with `Retry-After`, before password work; a store failure stops authentication.
Session bootstrap through `/session` and `/web/login` shares a separate limit of
120 requests/minute/IP. Identity/IP
keys in the default combined limiter use a per-start random HMAC secret. This
default memory store is process-local and resets on restart. Optional shared
SQLite limits are described below. Tune these starting values for
shared-IP users and temporary subject throttling. See
[AuthenticationLimiter](../../RATE_LIMIT.md#authentication-attempts).

The integration suite uses larger injected budgets for its general CRUD
fixtures, and separately tests production-size quotas across HTML/JSON and two
IPs, denial before password hashing, failed storage, bootstrap refusal, secure
cookie flags, and body/header limits. It also checks 14 versus 15 Unicode
password code points and existing short-password login.

### Shared authentication limits

Set `KRANBELK_NOTES_LIMIT_SECRET` to a protected, random 32–1024 byte master key
to select SQLite quotas in the same `KRANBELK_NOTES_DB` file. Keep the same key,
database and limit policies on all processes. Versions 7–9 of the example's
explicit migration history create the settings/bucket tables and expiry index;
versions 1–6 and existing account data stay unchanged. The example adds a
five-second SQLite busy timeout to each connection, including when the supplied
source already has query parameters. Contention/cancellation errors stop work.

Two HMAC-SHA256 operations with fixed, distinct purpose labels derive the
authentication and store keys from the master key, using the standard
[Go HMAC implementation](https://pkg.go.dev/crypto/hmac). No master/derived key,
raw username or IP is stored in quota rows. Startup uses
`SQLiteRateLimitStore.configure` to pin/verify the store-key fingerprint and
4096-bucket capacity without spending a request admission. This boot step pins
the configuration even if no request has arrived yet, and the committed settings
remain pinned if a later startup step fails.

Login HTML/JSON, registration, sensitive account operations and session bootstrap
share their respective budgets across independent processes and restarts.
Denied requests keep the normal 429, Retry-After and no-store response. Storage
failure returns a generic 500 before password work or fresh cookie issuance;
there is no memory-store fallback. Once shared settings exist, removing the key,
changing it, or supplying an invalid length prevents startup. Restart/shutdown
does not delete counters. Expired rows are reclaimed by consumption, not startup.

Enable shared mode with all workers stopped; an already-running memory worker
does not switch modes. Key/capacity/policy changes require a coordinated rollout
and an explicit application-owned migration/reset policy. There is no automatic
rotation, reset endpoint, or supported mixed-key transition. This is a shared
local SQLite file, not a cross-host distributed filesystem quota service.
Sessions use memory by default. Enable the shared session configuration below
as well when distributing authenticated HTTP requests between workers.

`sh scripts/test_notes.sh` checks two app instances, HTML/JSON login, registration,
sensitive actions, bootstrap limits, restart, missing/changed keys and a storage
failure. It then runs eight independent processes against a separate temporary
database: exactly three login attempts reach credential verification and five
receive 429. A later process remains denied. The script uses isolated test keys
and makes no external requests. See the [shared-store contract](../../RATE_LIMIT.md#shared-sqlite-store).

### Shared sessions and recent authentication

Set `KRANBELK_NOTES_SESSION_SECRET` to a protected, random 32–1024 byte master key
to use the existing SQL session adapter on `KRANBELK_NOTES_DB`. Every worker must
use the same database, key, cookie configuration and session lifetime. Also set
`KRANBELK_NOTES_LIMIT_SECRET` as described above for shared authentication quotas.
The two settings are independent: session persistence alone does not share limits.

Migrations 10–15 add the session table, expiry index, flash and attribute columns.
Migration 16 adds an application-owned settings fingerprint. Migrations 1–9 are
unchanged. Startup pins/verifies the fingerprint and checks the session columns
within one writer transaction. The master key derives distinct HMAC-SHA256 values
for the configuration fingerprint and recent-authentication signing key. Removing
or changing a configured key, supplying an invalid key length or losing required
session columns refuses startup. There is no memory fallback. The settings stay
pinned even if a later boot step fails; shutdown does not revoke live SQL sessions.

An anonymous Cookie/CSRF pair from one worker can log in through another. Login
and confirmation rotate both values, invalidate the old ID, and preserve the
original absolute deadline. Credential bindings, recent-authentication grants
and one-shot form feedback persist in SQL attributes/flash. A fresh process can
accept the same authenticated Cookie, verify the original recent grant and read
feedback once without a new login. Grants stay bound to their session, subject,
credential version and original verification time; restart does not refresh them.
Logout revokes the session across workers. Password/factor changes invalidate
credential-bound sessions against the shared account state as before.

SQL/attribute failures return generic 500 before issuing a fresh Cookie.
Preparation failure after rotation may already have invalidated the old ID, so
obtain a new anonymous session before retrying. Cookie flags, CSRF checks, no-store
and body limits still apply. The master key signs recent-authentication grants;
it does not encrypt SQL rows or turn the opaque session ID into a signed Cookie.
Treat session IDs/CSRF tokens in the database and backups as sensitive credentials;
use a protected database directory and appropriate file/access permissions.
These boundaries retain the [session lifecycle controls](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).

Enable shared sessions with all workers stopped. Existing memory sessions are
not migrated and require a new login. Do not mix memory and SQL workers behind
one cookie namespace. Key rotation needs a coordinated application-owned
revocation/migration policy; there is no automatic rotation or reset endpoint.
SQL mode has no total-row cap equivalent to the memory store's 1000-session
capacity. Expired sessions are refused on access; schedule the
[bounded cleanup command](#session-cleanup) or an application-owned
`SQLSessionStore.pruneBatch(context, limit)` task and define storage/retention limits. No
background cleanup task or total session-capacity policy is installed implicitly.
See the [SQL session contract](../../SESSIONS.md#persistent-sql-store).

`sh scripts/test_notes.sh` verifies cross-instance login, CSRF/ID rotation,
restart persistence, absolute deadlines, recent-grant transfer refusal, shared
logout, password-change revocation, wrong/missing keys and storage failures.
It also issues one session in a separate process, starts eight readers with the
same Cookie, and confirms exactly one consumes the flash value. Further
processes verify the recent grant, log out and reject the old Cookie. Only
isolated test credentials enter a private temporary handoff file; it is removed
with the fixture and is never printed to the test log. No external request is made.

### Session cleanup

For an existing notes database configured with shared SQL sessions, run:

```sh
# Supply the same protected session key used by the serving workers.
export KRANBELK_NOTES_SESSION_SECRET
KRANBELK_NOTES_DB=/path/to/notes.db \
  sh scripts/test_notes.sh prune --limit 100 --batches 1
```

The helper builds the notes executable and invokes its application command,
`notes sessions:prune [--limit N] [--batches N]`. `--limit` defaults to 100
(range 1–1000); `--batches` defaults to 1 (range 1–100). A zero-deletion pass
ends the command early. Successful stdout is JSON, for example
`{"batches":1,"deleted":100}`; `batches` counts executed passes, including an
empty final pass. `--help` requires no database or key.

The command checks the existing shared-session key fingerprint before deleting.
It needs database filesystem access and the session key, but no administrator
username/password, templates or web server. It does not run migrations, pin new
settings or seed accounts. Missing/wrong keys and missing schema fail with a
nonzero exit and no successful JSON summary. Use an existing regular database
file path, relative to the shell launch directory or absolute; SQLite URI/DSN
inputs and `:memory:` are refused. An encoded `file:` URI with `mode=rw` avoids
creating a missing database, including one removed between preflight and opening.

Each pass commits separately. If a later pass fails, earlier deletions remain
committed; rerun cleanup after resolving the failure. The executable cancels
database work on interrupt/termination. Live sessions remain, and malformed
flash/attribute payloads do not block expired-row deletion. The SQLite connection
waits up to five seconds for busy locks; deletion counts and pass counts do not
bound scans or total command duration. Concurrent cleaners can overlap, so zero
is not a fleet-wide completion guarantee. Schedule subsequent invocations using
your own scheduler. No cron job, background cleanup or total-row capacity limit
is installed.

`sh scripts/test_notes.sh` checks the command in independent processes without
administrator credentials, validates its JSON counts and batch budget, and
retains a live session. It also covers missing/wrong keys, escaped file paths,
absent schema, no implicit database creation, and partial failure after one
committed batch.

### Recovery proof cleanup

For an existing, fully migrated notes database, remove expired password-reset and
pending address-confirmation rows with:

```sh
KRANBELK_NOTES_DB=/path/to/notes.db \
  sh scripts/test_notes.sh recovery-prune --limit 100 --batches 1
```

The wrapper builds the example and invokes
`notes recovery:prune [--limit N] [--batches N]`. Filesystem access to the database
is the operator boundary. The command opens the existing file directly rather
than starting the application kernel; account/session/SMTP configuration is
unnecessary. `--help` works without a database. This is an example-application
command, not a globally installed Kranbelk account-storage adapter.

`--limit` defaults to 100 and accepts canonical decimal 1–1000; `--batches` defaults
to 1 and accepts 1–100. The limit is the **combined** number of deleted rows across
both proof tables per batch, not an allowance for each table. One invocation can
delete at most `limit × batches` rows. It stops on an empty pass, which counts in
`batches`. Successful stdout contains only counts, for example:

```json
{"addressVerifications":2,"batches":2,"deleted":4,"passwordResets":2}
```

It selects the oldest expired candidates first, with unspecified order for equal
deadlines. Each indexed table contributes at most `limit` candidates to a merge
of at most twice that many, and at most `limit` rows are deleted. Expiration means
`expires_ms <=` the UTC millisecond time sampled **after acquiring SQLite's writer
lock**, consistent with rejecting proof at exact expiry. Each delete also matches
the selected subject/version/digest/deadline and candidate address where present.

The command checks the current exact migration history and the expected two
target-table/expiry-index definitions before writing, and checks again under
each batch's writer lock. Older, newer, altered or missing schema/indexes refuse
pruning; migrate/repair separately. Regular filesystem paths are accepted,
including escaped `?`/`#` characters; raw SQLite URI/DSN and `:memory:` are refused.
The existing-file `mode=rw` open prevents implicit database creation. No migration,
account initialization or configuration registration is performed.

A batch is one transaction across both tables. On failure that batch rolls back;
earlier batches remain committed. The command returns nonzero with no successful
JSON summary on an error, so failure does not imply that no earlier rows were
removed. Interrupt/termination cancels database work. Row/batch limits bound
deletions and candidate merging, not every database read, lock wait or elapsed
runtime. The connection uses the existing five-second busy timeout. Concurrent
cleaners serialize writes; zero deletions is not a fleet-wide completion receipt.
Schedule subsequent runs through the deployment's own scheduler.

Unexpired proof, accounts/passwords/roles, notes, confirmed recovery addresses,
removal tombstones/bindings, audit history, sessions and quota settings remain
unchanged. Housekeeping does not append a successful account-mutation audit event.
Issuance racing cleanup writes a fresh live proof after the writer lock is
released; the test redeems that new proof successfully afterward. A non-expired
proof invalidated by a credential change can remain stored until its deadline;
redemption still refuses its old binding. Active bindings/tombstones are not
expiry data and must not be pruned to make an old binding reusable.

`sh scripts/test_notes.sh` covers inclusive expiry, combined budgets, metadata
refusal without deletion/initialization, rollback after a committed batch,
writer-lock clock sampling, live-proof retention, concurrent reissue/redemption
and eight independent CLI cleaners. It runs without administrator credentials
or mail and verifies JSON counts, help and retained accounts/bindings/audits.
No automatic background job or total account/proof-capacity policy is installed.

### Log out all sessions

`POST /session/logout-all` accepts an empty body, the current session Cookie and
`X-CSRF-Token`. The account comes from the authenticated credential-bound session;
it accepts no username or target-account payload. A nonempty body is 400, missing
authentication is 401, and invalid CSRF or an absent/expired recent proof is 403.
Use `POST /session/confirm` with the current password and any required MFA proof
first when confirmation is needed. The normal sensitive-operation quota applies.

Success returns empty 204 and clears the current Cookie. All stored sessions for
that exact subject are revoked, including their flash and recent/credential
attributes. Other accounts and anonymous sessions stay valid. The same operation
uses the memory adapter by default or SQL when shared sessions are configured.
SQL deletion is one parameterized operation with binary subject comparison, so
case/accent-insensitive collations cannot revoke a different account. The
password, roles and credential version are unchanged; a fresh login is allowed.
Requests already authenticated before revocation may finish with that snapshot.

A store failure returns generic 500 and no successful logout Cookie. Revocation
can already have committed when a later logout/connection step fails; obtain a
fresh anonymous session/login after recovery. This does not install audit hooks
or automatically retry a failed operation. See the
[core revocation contract](../../SESSIONS.md#account-wide-session-revocation).

The notes script tests CSRF, forbidden target payloads, recent-proof refusal and
confirmation, memory/SQL peer revocation, another account staying valid,
unchanged credentials, restart and a failed DELETE. Its separate-process fixture
also revokes two sessions while retaining a reader account's session.

Account registration is opt-in. To expose `POST /session/register`, set
`KRANBELK_NOTES_REGISTRATION=1` when serving. It is disabled by default.
Registration accepts only JSON `Username` / `Password`, requires the session
cookie and `X-CSRF-Token` obtained from `GET /session`, and creates a reader.
Readers can read this example's shared notes; enabling public signup changes
who can obtain that access. The route never accepts a client-selected role and
does not log in or replace the current session. Both a new username and an
already-used username receive an empty 204 response; an existing account's
password/role stays unchanged. Sign in through `POST /session/login` separately.
Malformed input is 400 and policy refusal is 422. The test script explicitly
enables registration and verifies disabled mode, CSRF, role rejection, hashing,
duplicate/admin preservation, reader permissions, and persistence across restart.
See the [registration contract](../../AUTHENTICATION.md#account-registration).

Administrators can assign `admin` or `reader` using
`PUT /accounts/role` with strict JSON `{"Username":"alice","Role":"reader"}`
and their session's `X-CSRF-Token`. The body accepts existing usernames with
`/` and Unicode. Readers cannot assign roles, and administrators cannot
change their own role. A successful change returns empty 204 and preserves
passwords and session cookies. Existing sessions use the new role on their next
permission check in both HTML and JSON routes. Unknown JSON fields are 400,
invalid roles 422, missing authentication 401, permission/CSRF/self-change
rejection 403, missing account 404, and a concurrent change or exhausted role
revision 409. The shared `AccountRoleChanger` requires an authorization callback
and compares an immutable role snapshot during persistence. This example also
rechecks the actor's current administrator role inside the update statement.
It rejects stale versions even after a role changes back to its former value.
The integration check covers these cases, revoked-actor writes, preservation
of passwords, role persistence after restart, and database failures. This
single-role example does not provide a role catalog, multi-role membership,
account deletion. Optional role-change audit commits with the role/revision update. See the
[role-change contract](../../AUTHENTICATION.md#account-roles).

Role changes also require a proof of verification within five minutes. Successful
HTML/JSON password login marks that session as recent. After expiry, ordinary
reads remain authenticated, while role changes return
`403 {"error":"reauthentication_required"}`. Normal session renewal cannot
transfer the grant to a new ID, and continued activity does not refresh its time.
Authentication, CSRF, role policy, and the sensitive-operation quota still apply.

To confirm again, send `POST /session/confirm` with strict JSON
`{"Password":"your-current-password"}` and the current session's CSRF header.
The subject comes from the session; extra subject/role fields are rejected.
Success returns 200 containing a new CSRF token and a replacement cookie. Use
both for subsequent writes. The session's original absolute deadline does not
move. Wrong passwords return 401 without rotating, malformed input 400, and
missing CSRF 403. A backend failure never grants recency or issues a replacement
cookie; a failure after rotation can invalidate the old ID, requiring fresh
bootstrap/login. Other logins of the same user remain unconfirmed. Credential
changes invalidate the binding even when its recent-proof time has not expired.
For an enrolled TOTP account, confirmation additionally requires a fresh `Code`
or a pre-issued unused `RecoveryCode`.
Recent proof alone is not a universal authentication-strength claim. See the
[recent-authentication contract](../../AUTHENTICATION.md#recent-authentication).

Authenticator-app MFA is opt-in for the bootstrap administrator. Supply a fresh
random canonical base32 key through protected server configuration in
`KRANBELK_NOTES_TOTP_SECRET` before startup, and provision that same key into the
authenticator using the [TOTP setup helpers](../../MFA.md#secrets-and-provisioning).
An existing factor must match its configured key. Missing/mismatched configuration
stops startup; it never silently disables MFA. This sample supports one operator-
provisioned factor and provides no public enable/disable/reset endpoint.

For enrolled accounts, JSON and HTML login adds `Code` (exactly six ASCII digits,
including leading zeros). `/session/confirm` also accepts `Code`, and
`/session/password` accepts `Code` alongside its current/new password. Both factors
must succeed before login or confirmation issues a cookie. Password-only calls
to those operations fail for an enrolled user. The factor's random ID joins the
credential stamp, invalidating pre-enrollment sessions. Each accepted counter is
consumed once across all operations and database connections, with a bounded
one-step clock tolerance. Restart does not reset it. A later failure does not
refund a code; use the next authenticator step. Other accounts keep their password
flow, and signup cannot enable or choose a factor. The integration suite checks
all of these paths, including a missing/wrong key at restart and an unchanged
replay cursor. See [MFA.md](../../MFA.md) for persistence and recovery boundaries.

An enrolled user can prepare ten backup codes with
`POST /session/mfa/recovery-codes`, strict JSON `Password` / `Code`, and the current
CSRF header. Fresh password and TOTP proof are required; a recent session or a
recovery proof alone cannot issue codes. The 200 response contains `codes` and a
new `csrfToken`, plus a replacement cookie. Save the codes privately before losing
the authenticator. There is no plaintext readback endpoint. The same transaction
replaces the old digests and factor version; other sessions and old codes become
invalid, while the TOTP counter stays monotonic. Failed insertion rolls back the
set and version. Delivery failure after commit requires a fresh TOTP/login and
new issuance, rather than retrying the consumed proof.

HTML/JSON login, confirmation and password change accept `RecoveryCode` instead
of `Code`, with the current password. Both alternatives together are refused.
Each code is usable once across operations, connections and restarts. The HTML
form never restores the secret. These paths share the existing quotas. Password
changes leave unused codes available with the new password; batch replacement
revokes the entire previous set. Migration 5 stores subject/factor-version-bound
SHA-256 digests in `account_recovery_codes`, never plaintext. Device replacement,
TOTP enrollment UI and out-of-band security notifications remain separate work.
See the [recovery-code contract](../../RECOVERY_CODES.md).

The integration check exercises login/logout, ID/token rotation, 401/403 and
cross-session CSRF isolation, API and HTML CRUD against the same records,
form input restoration, HTML escaping, one-shot notices, validation,
optimistic conflicts, a canceled query,
rollback-only test isolation, failed-work transaction rollback, persistence
of notes and account roles across restart, reader 403s in both transports,
live role changes, malformed stored hashes, and a closed-pool failure.

On startup, the example applies its own numbered SQL migrations in one
transaction. Version 1 creates notes; version 2 creates accounts; version 3 adds
the monotonic `role_version` column; version 4 stores factor IDs, configuration
fingerprints and one-time counter watermarks in `account_totp`; version 5 creates
`account_recovery_codes`; version 6 creates `security_audit_events`; versions 7–9
create the shared rate-limit settings, buckets and expiry index. Versions 10–16
create the shared session table/index, flash/attribute columns and configuration
fingerprint. Versions 17–18 add the reset digest/version/expiration table and
its expiry index. Existing
account data is preserved. `account_recovery_codes` stores neither the TOTP
secret nor plaintext recovery codes.
`notes_schema_migrations` records each version and its exact SQL.
The same version is skipped on restart; a changed statement, missing history,
or a database created by a newer example version stops startup. A failed SQL
statement rolls back both schema changes and migration records. A database
created by the earlier notes example, which has a `notes` table but no history,
is accepted and recorded as version 1 after checking that its expected columns
are queryable. An incompatible legacy table stops startup without recording a
migration. This demo does not fully compare column types or constraints.

The integration check covers initial application, repeat startup, legacy data,
incompatible legacy columns, changed or newer history, and an invalid migration
that leaves no schema behind.
Migration definitions and the history table belong to this SQLite example.
The account repository and its initial environment-based seeding belong to
this example. Framework-wide account management, the migration CLI, and an ORM
are separate concerns. The example does not coordinate concurrent migrator
processes.
