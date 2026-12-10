# Authentication and authorization

Authentication is explicit application or route-group middleware. It accepts a
callback returning a typed principal, so credential verification can use an
application-owned bearer-token, cookie/session, or other adapter. Kranbelk does
not select a verifier or persistence mechanism for the application.

The executable [authentication example](examples/authentication/main.km) combines
bearer and cookie callbacks, authorization, CORS, a provider, and request-scoped
DI. Its fixed demonstration credentials are not a production token/session
implementation. Run its integration checks with:

```sh
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release keika run examples/authentication/main.km
```

## Registering a protected API

```ts
const userKey = PrincipalKey<User> { name: "user" };
const options = AuthenticationOptions { challenge: "Bearer realm=\"api\"" };
const api = app.group("/api");
api.authenticate<User>(userKey, options, (context: Context): Result<User> => {
  const token = context.bearerToken()?;
  return tokenStore.verify(context.requestContext(), token);
})?;
api.authorize<User>(userKey, options,
  (context: Context, user: User): Result<boolean> => {
    return permissions.canRead(context.requestContext(), user);
  })?;
api.getResult("/profile", (context: Context): Result<void> => {
  const user = context.principal<User>(userKey)?;
  context.json(200, { name: user.name });
  return ok();
});
```

Here `User`, `tokenStore`, and `permissions` belong to the application. A rejected,
expired, or revoked credential must return `fail(authenticationRequired())`.
Wrapped errors retaining that sentinel are accepted. A store outage or a verifier
configuration error must return its operational error instead. Callbacks observe
the request context and return Result errors; they must not panic.

Both `Application` and `RouteGroup` provide `authenticate<T>` and `authorize<T>`.
Create protected groups with `app.group()` (including nested groups) so they share
the application's authentication setup. A manually constructed native group
wrapper has no application setup and rejects authentication registration.
Register middleware before the routes it protects. Group middleware applies only
to matching group routes. Public health and other routes can remain outside the
protected group. Native Gin route registration and automatic redirect behavior
remain unchanged; see [HTTP policies](HTTP_POLICY.md).

Verifier and permission-check configuration accepts
`AuthenticationCallback<T> | null` and `AuthorizationCallback<T> | null`.
Missing callbacks return Result errors before middleware is added or the
application/group authentication setup is changed. Key and challenge validation
retain priority. Invoked callbacks still receive a required `Context` and typed
principal. A verifier accepting `Context | null`, such as `SessionManager.current`,
uses the standard adapter when registered:

```kinmokusei
const verify = createAuthenticationCallback<Session>(manager.current);
api.authenticate<Session>(sessionKey, options, verify)?;
```

Import `createAuthenticationCallback` and `Session` from `kranbelk`. The adapter
preserves the principal and Result failure; ordinary verifiers accepting a required
`Context` can still be passed directly.
After a rejected registration, configure the intended callback and register the
routes normally. Register parent middleware before creating groups that should
inherit it, or install middleware directly on the group.

For application feature tests, install the explicit
[test authenticator](TESTING.md#authenticated-requests) and select a typed
principal with `TestClient.actingAs`. Normal authentication and policy middleware
still run; actual HTTP requests cannot supply the test-only identity.

## Named policies

`createPolicySet<T>()` stores named abilities for one principal type. Register
each ability once at application startup, then pass the catalog and ability to
`authorizeAbility<T>` on an application or route group. The same policy set can
serve bearer and cookie routes without tying it to either credential source:

```km
const policies = createPolicySet<User>();
policies.define("profile.view", (context: Context, user: User): Result<boolean> => {
  return ok(user.administrator);
})?;
api.authorizeAbility<User>(userKey, options, policies, "profile.view")?;
```

An unknown ability returns `false`, so the existing middleware sends a 403.
For object-level decisions or a different response flow, call `allows` inside
an application-owned handler or the lower-level `authorize` callback.
Invalid or duplicate registrations return errors. A registered rule can use
`context.requestContext()` for a database lookup; its operational error remains
an error and is not converted to a 403. The policy check rejects a canceled
request before and after the rule. Policy registration and checks are safe to
call concurrently. This catalog supplies reusable decisions; it does not
provide account storage or automatically load an object for a resource policy.

`authorizeAbility` explicitly accepts `PolicySet<T> | null` for configuration
rejection. `define` accepts `AuthorizationCallback<T> | null` and rejects a
missing rule without reserving its ability name. A later valid definition of
that name remains possible. `allows` accepts `Context | null`; a missing request
fails before a rule is invoked. These checks preserve unknown-ability denial,
operational error propagation and cancellation handling.

The [authentication example](examples/authentication/main.km) uses one named
policy for both bearer and cookie routes.
The optional [SQLite notes example](examples/notes/README.md) stores account
password hashes and roles in SQL and uses `PolicySet<Session>` to restrict HTML
and JSON writes while keeping reads available to a reader account. It is an
example-owned account repository, not a framework-wide account store.

## Authentication abuse protection

Use [AuthenticationLimiter](RATE_LIMIT.md#authentication-attempts) before password
verification/hashing to combine IP and canonical-subject admission budgets. The
notes example shares login counters between HTML and JSON, uses separate
registration and authenticated-mutation budgets, limits session bootstrap, and
stops credential work on quota-store failure. It also installs body/header
policies and defaults to Secure cookies. See [SECURITY.md](SECURITY.md) for
implemented defenses, deployment boundaries, and remaining MFA/recovery/audit
work. Throttling and password length do not replace those controls.

## TOTP multi-factor authentication

The optional [TOTP verifier](MFA.md) supports authenticator-app codes with
atomic replay prevention. Applications verify the password and the account's
required factor before issuing a full credential-bound session. The notes
example supports an operator-provisioned administrator factor; it enforces it
on HTML/JSON login, confirmation, and password change. Optional
[single-use recovery codes](RECOVERY_CODES.md) serve as a backup factor with the
current password. The optional [SQL lifecycle](MFA.md#sql-totp-lifecycle) supplies
proof-based factor preparation/enable/replace/disable; turnkey self-service routes,
passkeys and a universal authentication-strength policy remain separate work.

## Password hashing

`PasswordHasher` is an optional callback adapter with `hash`, `verify`, and
`needsRehash`. Account lookup, password policy, storage, login endpoints, and
session management remain application-owned. Select an adapter through ordinary
application configuration / DI; no global credential verifier is installed.

```kinmokusei
import { createPBKDF2PasswordHasher, authenticationRequired } from "kranbelk";

const passwords = createPBKDF2PasswordHasher()?;
const encoded = passwords.hash(newPassword)?;
// Persist encoded when creating or deliberately changing an account password.
```

For login, load the existing account and its stored hash through the
application's repository, then verify the submitted password against it:

```kinmokusei
const stored = account.passwordHash;
const matched = passwords.verify(submittedPassword, stored)?;
if (!matched) { return fail(authenticationRequired()); }
const upgrade = passwords.needsRehash(stored)?;
if (upgrade) {
  const replacement = passwords.hash(submittedPassword)?;
  // Persist with a version or old-hash predicate in the application's repository.
}
```

The explicit PBKDF2 adapter uses Go's `crypto/pbkdf2` with HMAC-SHA256, a
32-byte derived key, and a fresh cryptographic salt of at least 128 bits. Its
default write cost is 600,000 iterations, matching the existing notes format
and the [published PBKDF2-HMAC-SHA256 work factor](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html#pbkdf2).
OWASP prefers Argon2id for new applications; this adapter supplies a standard
library implementation and compatibility with existing notes databases. Other
algorithms can implement the same `PasswordHasher` contract without changing
account storage or middleware. This is an explicit PBKDF2 selection, not an
automatically chosen universal hashing algorithm.

`defaultPBKDF2PasswordOptions()` returns `iterations: 600000` and
`maxVerifyIterations: 2400000`. Use
`createPBKDF2PasswordHasherWithOptions(options)` to configure the work factor.
Creation requires 600,000–10,000,000 iterations; the verification ceiling must
be at least that write cost and at most 10,000,000. Configuration is copied by
the factory, and the adapter can be shared concurrently. Benchmark/tune the
cost and login rate limits for the application. Derivation is synchronous;
the primitive itself does not accept an HTTP request or interrupt an ongoing
KDF when a request is canceled.

Hashes are bounded ASCII strings:
`pbkdf2-sha256$iterations$salt$hex-digest`. The parser accepts only this algorithm,
a canonical positive decimal iteration count within the verification ceiling,
a 26–128 character ASCII alphanumeric/`_`/`-` salt, and a 32-byte hex digest.
The whole encoded input is limited to 256 bytes. Malformed/unsupported hashes
and excessive encoded costs fail before running the KDF and return
`invalidPasswordHash()` (use `errors.Is` for wrapped errors). A derivation
failure is propagated as an operational error. A valid hash with the wrong
password returns `false`, with constant-time derived-key comparison.

`hash` accepts 1–1024 bytes and rejects other lengths. `verify` returns false
for empty or oversized passwords. Password bytes are not trimmed, normalized,
or truncated; UTF-8, whitespace, and embedded NUL retain their exact meaning.
Minimum length / breached-password rules belong to account policy, separately
from the hashing primitive. Existing hashes with a lower positive work factor
can be verified for migration, but cannot be created by this adapter's factory.
`needsRehash` reports a lower stored work factor; it does not downgrade a stronger
supported hash, check a password, or write to storage. Unsupported algorithms
or costs above the configured ceiling are errors rather than automatic fallbacks.

Call `needsRehash` only after successful verification. Save a replacement with
an atomic old-hash or version predicate so a concurrent password change cannot
be overwritten. If that predicate loses, reject/restart the authentication
rather than issuing a session from stale credentials. The
[SQLite notes example](examples/notes/README.md) uses this adapter, preserves
existing hashes, upgrades old work factors on successful login, and tests the
competing-change case. Wrong passwords do not trigger an upgrade. Shared
registration and password-change services are described below; forgotten-password
recovery remains separate work. [Account-wide session logout](SESSIONS.md#account-wide-session-revocation)
is available with the current credential-bound identity. Shared
role changes are described under [account roles](#account-roles).

## Account registration

`createAccountRegistrar(passwords, store, validateRegistration)` provides shared
policy validation, password hashing, and create-if-absent persistence. The
application supplies the canonical subject, account/profile policy, store, and
server-selected default roles. No account table, route, session, or email flow
is installed automatically.

The factory requires every hasher/store callback and an
`AccountRegistrationPolicy` validation callback. A missing callback returns a
configuration Result error before hashing, validation or persistence runs. Go
callers can pass `nil` and source callers can pass `null` for a missing policy;
neither is accepted as a valid registrar configuration.

```kinmokusei
const registrar = createAccountRegistrar(passwords, registrationStore, validateRegistration)?;
registrar.register(subject, password)?;
```

The registration store has one callback:
`AccountRegistrationStore.insert(subject, encodedHash): Result<boolean>`.
It must atomically insert only when the account identity is available, backed
by a database unique constraint. Return false for the expected uniqueness
conflict and leave the existing account entirely unchanged, including its
password, roles, and credential version. Return operational failures as errors.
Use a transaction when creating an account also requires profile/role rows.
The service deliberately has no read-before-insert existence check and does
not retry or overwrite a duplicate. SQLite notes uses
`ON CONFLICT(username) DO NOTHING`; a generic update-on-conflict or ignoring
unrelated database errors does not meet this contract.

Subjects must contain 1–512 bytes without surrounding whitespace; passwords
must contain 1–1024 bytes. Bounds are checked before callbacks. The application
policy then runs before hashing or storage; it can impose stronger password
and identity rules. Normalize identities consistently before calling registration
and login. No trimming, case folding, role assignment, or password normalization
is inferred. The store receives an encoded hash, never the password argument.
Empty, oversized (>4096 bytes), or verbatim-password hash results are rejected;
the chosen hasher remains responsible for its cryptographic format. Registration
does not enroll a TOTP factor or accept its code as setup input.

`registrationRejected()` identifies invalid base input. Policy errors keep
their identity. `accountAlreadyExists()` identifies the store's duplicate
result; hashing/storage failures are preserved rather than becoming duplicates.
The service returns no credential snapshot and does not automatically log in,
issue a cookie, send mail, or change an existing principal. Store callbacks
capture the request/job's repositories and cancellation context, so ordinary
`register` calls take no Context argument. The service's own fields are
immutable; concurrent use also requires concurrency-safe callbacks. As with
password changes, the store owns transaction/cancellation outcomes; an ambiguous
commit error is not a claim that no account was created.

The notes example adds an opt-in `POST /session/register` accepting strict JSON
`Username` / `Password`. It requires an existing session and its CSRF token,
uses a 1–128 byte username and a new-password policy of at least 15 Unicode
code points and at most 1024 bytes, and
assigns only the reader role on the server. Unknown fields such as `Role` are
rejected. Set `KRANBELK_NOTES_REGISTRATION=1` to expose this route; it is absent
by default. In this shared-notes example, new readers can read all notes.
Registration does not establish an authenticated session; sign in separately.

Both successful and duplicate registration requests return the same empty 204
response, with no new session cookie. Malformed input is 400, invalid policy
input is 422, a missing session is 401, and missing/incorrect CSRF is 403.
Operational failures follow the application's normal error handler. The common
service keeps the duplicate signal for applications whose identity/privacy
policy permits a different response; the example follows
[OWASP's generic-response guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#authentication-and-error-messages).
This is not a guarantee of identical end-to-end timing. Email verification,
registration/login abuse controls and recovery remain application concerns or
separate framework work. Role changes use the separate service below.

## Account roles

`createAccountRoleChanger(store, authorize, validateRole)` coordinates a single
role assignment. The application supplies the role vocabulary, authoritative
store, and permission check; no role hierarchy, account schema, routes, or
global authorization policy is inferred.

```kinmokusei
const changer = createAccountRoleChanger(roleStore,
  (expected: AccountRole, replacement: bstring): Result<boolean> => {
    return permissions.canAssignRole(authenticatedActor, expected.subject(), replacement);
  }, validateRole)?;
changer.change(targetSubject, "reader")?;
```

`AccountRole` is an immutable snapshot constructed with `(subject, role, version)`
and read through `subject()`, `role()`, and `version()`. The store exposes:

- `AccountRoleStore.load(subject): Result<AccountRole | null>` loads the current
  assignment, or returns `ok(null)` for an absent account (Go `nil, nil`).
- `AccountRoleStore.replace(expected, replacement): Result<boolean>` atomically
  checks the snapshot's subject/version and replaces only the role, advancing
  its version. False means a conflict; operational failures remain errors.

Versions must never be reused, even when a role changes back to an earlier
value. A monotonic revision or unique write token can provide this property;
the role name itself cannot. Account deletion/recreation must also use a fresh
version. A failed compare must leave the role, version, credentials, and other
account data unchanged. The service does not retry a conflict or silently
upsert a missing account. Even a same-role assignment follows authorization,
validation, and atomic replacement; it does not bypass these checks as a no-op.

Base inputs are checked before callbacks: subject 1–512 bytes and role 1–128
bytes, neither with surrounding whitespace. The loaded snapshot must match the
requested subject, have a valid role, and contain a 1–512 byte non-whitespace-
padded version. Load is followed by the required authorization callback, then
the application's role validator, then replacement. Denial cannot reach policy
validation or storage writes. Unknown role names must be rejected by the
application validator; roles are never trimmed or normalized automatically.

An absent role snapshot returns the existing invalid-record error before
authorization, policy or replacement runs. The factory requires
`AccountRoleAuthorization` and `AccountRoleValidation` callbacks. Missing store,
authorization or validation callbacks return a configuration Result error
without invoking callbacks; source callers use `null` for missing policies.

Use `errors.Is` with `accountRoleRejected()` for base input rejection,
`accountRoleForbidden()` for an authorization callback returning false, and
`accountRoleChanged()` for a lost replacement comparison. Callback errors retain
their identity, including the application's missing-account and role-policy
errors. Capture the trusted actor and request/job repositories in scoped
callbacks; `change` takes no Context or caller-provided actor field.
Concurrent use requires concurrency-safe callbacks. Cancellation, transactions,
and ambiguous commit outcomes belong to the storage adapter.

Permission checks performed before an update are snapshots. The store must
also protect any permissions/invariants that can change concurrently, using
an atomic predicate or appropriate transaction/locking. The common service
does not serialize an actor's demotion against writes by itself. It does not
invalidate sessions or update cached principals. Authorization must read
authoritative roles on subsequent requests (or use an application versioning
scheme); see [OWASP's per-request permission guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html#validate-the-permissions-on-every-request).
Already authorized in-flight requests are not retroactively canceled.

The SQLite notes example installs `PUT /accounts/role`, with strict
JSON `{"Username":"alice","Role":"reader"}` (or role `admin`). The target is in
the body so existing usernames containing `/` or Unicode work without route
encoding rules. It requires a credential-bound authenticated session, its CSRF
token, and the `accounts.manage` policy, which
loads the actor's current role from SQL. Readers cannot assign roles, and
administrators cannot change their own role. The update rechecks that the actor
is still an administrator in the same SQL statement as the role/version compare.
It changes only role and `role_version`; passwords and session cookies stay
unchanged. Stored roles are checked on every protected write, so promotion or
demotion applies to existing sessions at their next permission check.

Success is empty 204. Malformed/unknown JSON fields produce 400, invalid role
input 422, missing authentication 401, CSRF/permission/self-change rejection
403, missing target 404, and a stale comparison, revoked actor during the write,
or exhausted revision 409. Storage failures use the normal generic error handler.
Migration 3 adds `role_version` to existing accounts without altering passwords
or roles. The concrete store and SQL integration are currently SQLite-specific;
the shared callback API permits other backends. Multi-role membership, role
catalog administration and account deletion remain application-owned. The optional
notes audit records role changes atomically with the role/revision write; see
[transactional auditing](SECURITY_AUDIT.md#atomic-account-mutations).

## Credential audit

[SecurityAuditor](SECURITY_AUDIT.md) records explicit structured outcomes through
an application-owned append callback. Identity/IP/correlation data becomes keyed
references; passwords, cookies, exceptions and arbitrary metadata are absent.
The opt-in notes SQLite audit covers quota-admitted HTML/JSON login and
confirmation. Audit failure prevents a new authentication/recent-grant cookie;
it does not undo earlier factor consumption or hash upgrades. A verified event
means proof verification, not delivered cookies. Notes registration, password/role
changes and recovery-set replacement commit a mutation audit in the same SQL
transaction; audit append failure rolls those writes back. Earlier factor
consumption stays spent, and later HTTP delivery failure cannot undo committed
database changes. Retention, monitoring, alerts and additional application writes
require their own policy.

## Password policy and capacity

[Password security](PASSWORD_SECURITY.md) provides `PasswordPolicy` for bounded
Unicode length and whole-password blocklist screening, with a local immutable
adapter or an application-owned `PasswordBlocklist` callback. Apply it when
creating/changing credentials; login and hash upgrades verify existing passwords
without applying new-password rules. Screening errors prevent account writes.

`createLimitedPasswordHasher(backend, capacity)` shares an immediate admission
gate across hash/verify/rehash callbacks. Inject one adapter across account
operations; copies share capacity. `passwordWorkUnavailable()` indicates overload,
not a bad password. The notes provider defaults to four simultaneous callbacks
and generic 503/no-store responses with `Retry-After`, before credential writes or
cookie issuance. The hashing primitive itself remains independently usable.

## Password changes

`createPasswordChanger(passwords, store, validateNewPassword)` provides the
shared current-password verification, policy validation, hashing, and atomic
replacement flow. It has no HTTP/Go Context argument; a scoped store captures
its request/job repository and cancellation context.

```kinmokusei
const changer = createPasswordChanger(passwords, credentialStore, validateNewPassword)?;
changer.change(authenticatedSubject, currentPassword, newPassword)?;
```

Use the authenticated principal's subject. Account selection is not taken from
an untrusted password-change request. `PasswordChangeStore.load(subject)`
returns a read-only `PasswordCredential(subject, encodedHash, version)` snapshot.
Its callback type is `Result<PasswordCredential | null>`; a missing snapshot is
rejected before password verification, policy validation or replacement work.
The shared service verifies the current password before invoking the policy
callback or hashing a replacement. Invalid credentials return
`authenticationRequired()`; policy and backend failures retain their identity.
Missing callbacks and invalid/foreign credential records are rejected. Using
an authenticated subject and rechecking the current password follows
[OWASP change-password guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#change-password-feature).

`replace(expected, replacementHash)` must atomically match the subject and
expected hash/version, store the new hash, and advance the credential version
in the same operation/transaction. It returns false when the comparison loses;
the service returns `credentialsChanged()` without retrying or overwriting.
Errors propagate; the service does not infer that a failed/ambiguous database
commit left the old password in place. If using a separately stored version,
never reuse it, including when recreating an account with the same subject.
`passwordHashVersion(encodedHash)` supplies a stable SHA256 fingerprint when
the encoded hash itself is the credential version. This helper is a version
identifier, not a password verifier. Fresh salted replacement hashes then
advance the version in the same single database update, with no extra column.

The store owns persistence and transaction boundaries; the application owns
password policy. The protocol accepts encoded hashes up to 4096 bytes and
nonempty versions up to 512 bytes. The current-password input is bounded to
1–1024 bytes; policy and the selected hasher validate the new password. Empty,
oversized, or unchanged replacement encodings are refused before storage.

The [notes example](examples/notes/README.md) provides
`POST /session/password` with strict JSON `CurrentPassword`, `NewPassword`, and
an optional `Code` or `RecoveryCode` that is required for enrolled TOTP accounts.
It uses credential-bound authentication and CSRF, verifies the current password,
and enforces its new-password policy of at least 15 Unicode code points and
at most 1024 bytes. Existing short passwords can still be verified for login. Statuses are 400 for malformed
input, 401 for invalid credentials, 422 for policy refusal, 409 for a lost
replacement comparison, and 204 after success. It clears the current cookie;
all old bound sessions are refused on their next authenticated request. The
endpoint is an application example, not a globally installed account schema or
route. The registration service is separate from this flow; forgotten-password
recovery has a separate [broker protocol](#password-reset) and opt-in notes
redemption endpoint, private SMTP delivery and separately enabled
[asynchronous anonymous requests](examples/notes/README.md#anonymous-reset-requests).
Role changes use [AccountRoleChanger](#account-roles).

## Password reset

`PasswordResetBroker` provides forgotten-password token issuance, proof checks,
new-password validation/hashing and a storage-owned atomic replacement. It has
no HTTP/Go Context parameter and installs no account schema, mail sender or route.
An application supplies a scoped `PasswordResetStore` capturing its repositories
and cancellation context:

```kinmokusei
const broker = createPasswordResetBroker(passwords, accounts.passwordResetStore(),
  policy.validate, defaultPasswordResetOptions())?;
const ticket = broker.issue(canonicalSubject)?;
// A non-nil ticket goes only to the account's established private recovery channel.
// Never return ticket.token() from a public issuance endpoint.
broker.reset(canonicalSubject, submittedToken, newPassword)?;
```

Here `accounts.passwordResetStore()` is an application adapter, not a generated
method. `passwords` should be the same bounded hasher used for other credential
operations, and `policy` the application's new-password policy. The example
separates issuance and redemption conceptually; a real application invokes them
from separate delivery/input flows. A successful reset does not log the user in
or change MFA configuration. The [native runnable example](examples/password-reset/main.km)
uses real PBKDF2 and password policy with a small serial in-memory account adapter:

```sh
keika run examples/password-reset/main.km
```

### Tickets and errors

`issue(subject)` returns `Result<PasswordResetTicket | null>`; a present ticket
has `token()` and `expires()`. Check `null` before using a ticket directly.
A missing account returns `ok(null)` for internal delivery selection. An account
read error remains an operational failure. Invalid/foreign credential records
are rejected; a lost issuance CAS returns `credentialsChanged()`.

Tokens contain 32 cryptographically random bytes encoded as 43 canonical unpadded
base64url characters. Only a domain-separated SHA256 digest is passed to storage.
It binds the exact subject bytes, credential version, token and expiration in
milliseconds. Reissuance atomically replaces the previous challenge, invalidating
its token. Subject and version bytes are not normalized; subjects are 1–512 bytes
without surrounding whitespace. Do canonicalization at the application boundary.

`PasswordResetOptions.lifetime` defaults to 15 minutes. The factory accepts
1–60 minutes at millisecond precision. `createPasswordResetBrokerWithClock`
adds an explicit clock callback; the ordinary factory uses `time.Now`. Clock
samples are converted to UTC milliseconds and require years 1970–9998.
Persist expirations without losing that precision and keep broker/store clocks
consistent. Shortening the lifetime can reject an older challenge whose remaining
window exceeds the new setting. Store waits consume the ticket's original window.

`reset(subject, token, password)` rejects malformed/noncanonical tokens, missing
or mismatched challenges, wrong proofs, stale credentials and expired tickets.
It compares valid digests in constant time. It verifies proof and current
credential version before policy validation or hashing, then rechecks expiry and
clock progression after hashing. At the exact expiration the ticket is invalid.
New password input is bounded to 1–1024 bytes; the supplied policy owns further
validation. Empty, oversized, plaintext or unchanged encoded replacements fail
before the write callback.

Invalid/replayed/expired/stale proofs and a lost replacement comparison return
`passwordResetRejected()`, recognizable with `errors.Is`. Invalid password bounds
return `passwordRejected()`; policy and operational failures retain their identity.
Framework errors contain no token/password/subject values. Adapter errors and
logging remain application-owned. A database commit error can be ambiguous; the
broker does not infer that storage retained the old credentials or unused ticket.

### Atomic storage contract

`PasswordResetStore` has four callbacks. None receives a plaintext reset token:

| Callback | Required behavior |
| --- | --- |
| `load(subject)` | Return `Result<PasswordCredential \| null>`: a fresh credential, or `ok(null)` for a missing account |
| `save(expectedCredential, digest, expires)` | Compare the account's current hash/version and replace that subject's older challenge atomically; return false on a lost comparison |
| `find(subject)` | Return `Result<PasswordResetChallenge \| null>`: an immutable challenge, or `ok(null)` when absent |
| `replace(expectedChallenge, replacementHash)` | Atomically verify the stored challenge/digest/expiry and current credential version, store the replacement, advance the credential version and remove outstanding reset proof; return false when any comparison loses |

Custom source adapters must declare these nullable callback results and use
`ok(null)` for absence; Go adapters continue to return `nil, nil`. An unknown
account issues no ticket, while a missing challenge or credential during reset
returns `passwordResetRejected()` before policy, hashing or storage writes.
Required write snapshots remain non-null.

Password-change/reset factories require a `PasswordValidation` callback, and
clock-aware reset/address factories require an `AuthenticationClock`. Passing
`null` (Go `nil`) for either returns a configuration Result error. Missing store
or hasher callbacks are also rejected before invoking any callback; invalid
reset lifetime options retain precedence over callback validation.

Digest equality alone is insufficient for `replace`. It must bind subject,
digest, exact expiration and version to the expected snapshot, and verify that
the current account version is still that version. Sample current time after
acquiring the write lock and require persisted expiration strictly greater than
that time. The broker's earlier check cannot authorize a write after a lock wait
or hashing delay. Under concurrent redemptions, only one replacement can commit.
Use account lifetime identifiers or never-reused versions when an account can be
deleted/recreated under the same subject.

Use one transaction for password/version change, challenge removal and any
required transactional audit. A precommit failure must roll all of them back.
`passwordHashVersion(replacement)` can bind version to a fresh salted encoding;
credential-bound sessions then reject the old version. Other session systems
must implement their own revocation. Notification delivery belongs after durable
commit, with its outcome distinguished from a failed/ambiguous credential write.

The [SQLite integration adapter](tests/password_reset_sqlite_test.go) uses an
app-owned account table with nullable reset fields, CAS issuance, and a writer
transaction sampling time after `BEGIN IMMEDIATE`. Two pools and a reopened pool
verify persistence, rollback, concurrent single use and expiration after the
broker has completed its earlier proof/hash checks. This is a reference test
adapter, not a standard account schema or a claim of other SQL backend support.
Callbacks own concurrency, transaction cleanup, cancellation and capacity/expired
row maintenance. The broker itself retains no per-account mutable state.

### Private reset mail delivery

`PasswordResetMailer` connects a broker, application-confirmed recovery
destinations and an existing `MailTransport`. Its operation is deliberately
private: it does not register an HTTP endpoint, verify address ownership or
provide public issuance/enumeration controls.

```kinmokusei
const recipients = createMemoryPasswordResetRecipients([
  new PasswordResetRecipient("alice", "alice@example.test", currentResetCredential.version()),
])?;
const mailer = createPasswordResetMailer(broker, recipients, transport,
  PasswordResetMailOptions {
    sender: "security@example.test",
    resetURL: "https://app.example.test/web/password-reset",
  })?;
defer mailer.close();
mailer.send(workerContext, "alice")?;
```

`transport` can be the configured SMTP adapter or a fake in tests. Only use
destinations whose ownership was established through a separate trusted process.
Mailbox parsing verifies syntax, not ownership. A reset request supplies only a
subject; it cannot supply or override the destination. Custom persistent
resolvers implement `PasswordResetRecipients.load(subject)`, returning an
immutable `PasswordResetRecipient(subject, address, version)` or `ok(null)`.
Its return type is `Result<PasswordResetRecipient | null>`; check `null` before
using a resolved descriptor directly.
Read the address and the broker's reset credential version in one consistent
storage snapshot. The descriptor retains no password hash. A foreign subject,
invalid mailbox or invalid version fails before issuance. The version is required:
update earlier two-argument recipient construction to include this binding.

`createMemoryPasswordResetRecipients` accepts `PasswordResetRecipientInput[]`,
where `PasswordResetRecipientInput` is `PasswordResetRecipient | null`. A missing
element rejects the entire registry with a Result error; it never creates a
partial resolver. Use this alias for separately declared input arrays. Empty
registries remain valid. Both reset and recovery-address mailer constructors and
factories explicitly accept a missing broker for configuration validation. Missing
brokers or adapter callbacks fail before recipient lookup or token issuance,
including when a directly constructed mailer is used.

The mailer calls `broker.issueForVersion(subject, version)`. Unlike ordinary
private `issue(subject)`, this pins issuance to the version observed with the
address. A different current version returns `credentialsChanged()` without
replacing existing proof. The existing atomic `store.save` CAS also rejects a
change after the broker's credential read. Neither check retries with a fresh
version: the application must resolve the confirmed address again.

The memory resolver snapshots its input, rejects duplicate subjects, and returns
fresh descriptors. It supports at most 100,000 entries and 8 MiB of subject/address/version
bytes, with each mailbox at most 1024 bytes. Subjects retain the broker's exact
1–512-byte/no-surrounding-whitespace rules; account identifiers and addresses also
require valid UTF-8 to avoid lossy identity rendering. Separate resolver instances
and changed input slices do not update an existing snapshot. Capacity bounds
stored input, not all allocator/compiler overhead.

`validatePasswordResetMailOptions(options)` performs the same sender/URL
validation during application startup without requiring account callbacks,
resolving a destination or issuing proof. It performs no network operation.

The sender must be one valid bounded mailbox. `resetURL` is a fixed trusted HTTPS
form URL of at most 2048 bytes, with an explicit path, valid host/port, no userinfo,
query, fragment, dot segment, backslash or control character. Its host is
canonicalized. It is never taken from request Host/forwarding headers or expanded
with token/subject values. The plain-text message has one configured recipient,
a fixed subject, a quoted account label, the form URL, a separate token line and
the absolute expiration. It contains no HTML or attachment. The token never
enters headers or the URL. No new password exists during issuance.

`send(context, subject)` checks cancellation and closed state before lookup and
before issuance/delivery. A missing destination or account returns success without
sending. These paths have different work/timing from a real delivery; this is
not a public account-existence privacy guarantee. Backend, lookup, issuance and
transport failures retain their identity and must not be exposed/logged as a
public issuance result. The transport receives a child context with the earlier
of the parent deadline and ticket expiration; it is canceled after the callback
returns. Use a transport that honors context and has its own end-to-end timeout.
Broker/store clocks and delivery wall time must be coherent.

Issuance persists before synchronous delivery. Lookup/configuration failures do
not issue a ticket. Cancellation or close during/after issuance can leave a
stored proof without sending. A send error may mean the message was delivered
but acknowledgement was lost; the mailer propagates it and does not invent a
rollback or erase proof. Calling `send` again issues a new ticket and invalidates
the previous one. It performs no automatic retry, background send, transactional
SMTP or durable mail staging. Concurrent sends can deliver out of order; only
the latest stored challenge remains redeemable. `close()` is permanent/idempotent
and concurrency-safe; it cannot revoke already selected delivery or proof.

The resolver and account adapter jointly own recovery-destination lifecycle.
Atomically advance a fresh, never-reused reset binding, change/remove the address
and revoke outstanding proof. Both the broker's load and its write CAS must use
that binding. Preserve a tombstone on removal: restoring the same address must
not restore a previous binding. Ordinary password/MFA changes must also advance
the reset credential version. Memory snapshots become stale after these changes;
refresh them from trusted account data. They do not implement ownership checks.

A delivery selected before a concurrent change may still reach the previous
address. Its ticket is bound to the previous version and cannot reset the changed
account; adapters must enforce that version at redemption's write boundary too.
If the application also needs to prevent any in-flight message from reaching an
old mailbox, stop admission and quiesce delivery across workers before making the
change. `close()` alone does not wait or revoke proof. Never put the plaintext
ticket in a generic persistent notification job. The notes
[public request flow](examples/notes/README.md#anonymous-reset-requests) instead
queues only subject/time and resolves eligibility in a bounded worker.

The native broker example also exercises fake delivery and redemption. The
notes repository offers an internal scoped connection point:

```kinmokusei
const recipients = accounts.passwordResetRecipients(workerContext);
const mailer = accounts.passwordResetMailer(workerContext, recipients, transport,
  PasswordResetMailOptions { sender: sender, resetURL: trustedFormURL })?;
defer mailer.close();
mailer.send(workerContext, canonicalSubject)?;
```

The notes repository persists independently confirmed destinations through
`setConfirmedResetAddress(context, subject, address)` and removes them through
`removeResetAddress(context, subject)`. These are trusted internal operations,
not ownership-verification endpoints; never pass an address from an unverified
request directly to them. Migration 19 stores an address and random binding per
account. Writes acquire the SQLite writer lock, update the binding/address and
delete outstanding proof in one transaction. Removal retains an empty-address
tombstone. Repeated confirmation also rotates the binding. Reset versions combine
this binding with the existing password/MFA version; login session versions stay
unchanged by contact management. Reset credential and address reads share one
transaction snapshot, and each send resolves fresh data.

Its fake-mail tests cover real API redemption, failed-delivery proof retention,
separate-pool contact replacement/removal, rollback, cancellation, restoring the
same address, and a contact change immediately after lookup. The served provider
can optionally configure SMTP through its
[private delivery service](examples/notes/README.md#configure-private-reset-mail).
That service validates configuration before provider boot and sends nothing at
startup; each private send uses its caller's context and shutdown cancels delivery.
SMTP enablement alone exposes no anonymous reset issuance or ownership-confirmation
route; the separate enrollment flag below is required. Supported private contact
mutations append audit in their transaction when configured. An optional
[self-removal API](examples/notes/README.md#remove-your-reset-address) requires
session/CSRF and freshly verified password/MFA, with credential-version checks
under the writer lock. The separate enrollment protocol below confirms new-contact
ownership; authorization of trusted private provisioning remains the caller's
responsibility.
Fake transports retain plaintext messages for tests and are not production
delivery/secret storage.

### Confirming a new recovery address

`RecoveryAddressBroker` and `RecoveryAddressMailer` implement a pending-address
confirmation protocol. They are separate from password-reset issuance: a token
sent to a proposed address can confirm that address, but cannot reset a password.
The broker does not authenticate the account owner. Authorize both issuance and
confirmation independently, passing a freshly verified current reset credential
version from trusted account state. A version string alone is not an
authentication capability. Do not expose these low-level calls directly as routes.

```kinmokusei
const verification = createRecoveryAddressBroker(store, defaultRecoveryAddressOptions())?;
const mailer = createRecoveryAddressMailer(verification, transport,
  RecoveryAddressMailOptions {
    sender: "security@example.test",
    confirmationURL: "https://app.example.test/account/recovery-address",
  })?;
defer mailer.close();
mailer.send(workerContext, verifiedSubject, proposedAddress, verifiedResetVersion)?;
// Later, after authenticating the owner again:
verification.confirm(verifiedSubject, submittedToken, freshlyVerifiedResetVersion)?;
```

`RecoveryAddressStore` supplies `load(subject)`, `save(expectedCredential,
address, digest, expires)`, `find(subject)` and `replace(expectedChallenge)`.
A missing record returns `ok(null)` from load/find, whose results are
`PasswordCredential | null` and `RecoveryAddressChallenge | null`, respectively.
Missing credentials reject issuance with `credentialsChanged()` and confirmation
with `recoveryAddressRejected()`; a missing challenge rejects confirmation before
clock or write work. `RecoveryAddressChallenge`
contains immutable subject/address/version/digest/expiry fields; a
`RecoveryAddressTicket` exposes only its token and expiry. Factory validation
requires all callbacks and a 1–60 minute lifetime at millisecond precision;
`defaultRecoveryAddressOptions()` selects 15 minutes. A trusted clock can be
supplied through `createRecoveryAddressBrokerWithClock`.

Subjects use the reset protocol's 1–512-byte/no-edge-whitespace rules plus valid
UTF-8; proposed addresses are bounded single UTF-8 mailboxes of at most 1024 bytes.
The 256-bit random token is canonical 43-character base64url. Only its SHA-256
digest is saved, binding the exact subject, proposed address, credential/reset
version and millisecond deadline under a distinct recovery-address purpose.
Mailbox parsing establishes syntax; possession of the delivered proof plus
independent account authorization establishes confirmation under this protocol.
It is not proof of a person's legal identity or exclusive mailbox access.

Saving pending proof must CAS the current credential hash/version and replace
only the account's older pending verification. It must not publish the new
address or erase still-valid password-reset proof. Confirmation accepts no new
address input: it reads the candidate from saved proof. It verifies the expected
version, token, bound digest and strict expiry before calling replace. Invalid or
stale confirmation returns `recoveryAddressRejected()`; stale issuance returns
`credentialsChanged()`. Store errors retain their identity for private handling.

Inside one writer transaction, replace must compare the exact pending address,
digest, version and deadline, recheck current account/reset binding and sample
actual time **after acquiring the writer lock**. Only then publish the candidate,
advance a fresh reset binding, consume pending proof and revoke outstanding
password-reset proof. Include mutation audit in that same transaction. Losing a
CAS or reaching exact expiry rejects; rollback must restore all affected state.
Credential/MFA/contact changes must invalidate the old binding without reuse.
The broker's precheck is insufficient to enforce single use or writer-time expiry.

`RecoveryAddressMailOptions` requires a fixed sender and HTTPS confirmation form
URL, with the same bounds/path/host/no-query policy as reset mail. The message
has one proposed recipient, a fixed subject, plain text, a quoted account label,
a fixed URL, a separate confirmation-token line and expiration. It has no HTML,
attachments, password or token-bearing URL. Delivery checks cancellation/close
around issuance and gives the transport the earlier parent/ticket deadline,
canceling its child context afterward. `close()` is permanent/concurrency-safe
but does not wait or retract an already selected message. Transport failure may
follow delivery, so pending proof remains; retry issues new proof. No plaintext
proof enters a durable job, and no automatic resend/background task is installed.
Use coherent broker/store/delivery clocks and a context-aware transport.

Notes provides [authorized persistent confirmation](examples/notes/README.md#confirm-a-new-recovery-address)
through typed request/confirmation methods, fresh password/MFA checks at both
steps, a private broker, migrations 24–25 and transactional publication/audit.
The native example and confirmation tests use fake delivery. Notes can separately
enable [authenticated JSON enrollment](examples/notes/README.md#authenticated-address-enrollment-api)
with login/CSRF and fresh password/MFA at both stages. Its configured SMTP service
reserves shared account/destination/total mail budgets after owner verification
and before issuance; failed delivery retains reservations and proof. The core
[MailDeliveryLimiter](RATE_LIMIT.md#mail-delivery-budgets) is also usable by private
services. An optional [script-free enrollment form](examples/notes/README.md#html-recovery-address-enrollment)
shares the same authentication/quota/store and uses body-only fields, blank secret
inputs, no-store/no-referrer and fixed PRG URLs. The notes
[recovery cleanup command](examples/notes/README.md#recovery-proof-cleanup) removes
expired reset/address proof in bounded writer transactions without application
startup or changes to active bindings/audit. A separate
[anonymous JSON request flow](examples/notes/README.md#anonymous-reset-requests)
uses uniform acceptance, submission quotas and asynchronous account resolution.
Optional
[previous-destination notices](examples/notes/README.md#previous-destination-notices)
stage an informational job with publication/removal and audit, then deliver it
through a separately invoked SQLite Outbox worker after commit.

`createRecoveryAddressNotice(subject, previousAddress, removed, options)` composes
such a message without performing I/O. `RecoveryAddressNoticeOptions` contains a
fixed `sender` and HTTPS `securityURL`, validated by
`validateRecoveryAddressNoticeOptions` under the reset-mail URL/mailbox rules.
The account label is bounded UTF-8 and JSON-quoted in plain text; the destination
must be a bounded single mailbox. Headers are fixed for change/removal. No new
address, password, proof or automatic undo action is included. The caller must
obtain the previous address from trusted transactional state. Queue only the
committed previous recipient and event kind; deliver outside the transaction
using `sendMail`. Retries may duplicate an already accepted notice.

### Reset-completion notices

`createPasswordResetNotice(subject, confirmedAddress, options)` composes a
plain-text informational message without I/O. `PasswordResetNoticeOptions`
contains a fixed `sender` and HTTPS `securityURL` under the existing bounded
mailbox and reset-mail URL rules; `validatePasswordResetNoticeOptions` validates
them without delivery. The bounded UTF-8 subject is JSON-quoted in the body.
The mail subject is fixed, with no password, proof, attachments or automatic
undo action. Only trusted confirmed transactional state may select its recipient.

The optional [notes completion hook](examples/notes/README.md#reset-completion-notices)
captures that recipient and stages a subject/recipient job with proof consumption,
password replacement and optional audit. Failure rolls the whole transaction
back. It covers JSON, HTML and private broker redemption; ordinary authenticated
password changes are separate. Missing confirmed destination means no notice,
without inventing a fallback. Delivery through `recovery:work` occurs after commit
and keeps the snapshot even after later address changes/removal. Mail errors
cannot undo the completed reset. Notice retry never issues new reset proof and
may duplicate an already accepted message. Configuration is independently opt-in
and pinned; updated adapters cannot omit it silently.

### Public recovery flow remains application-owned

This broker does not supply a complete public recovery endpoint. Return uniform
issuance responses for known/unknown accounts, address timing differences, and
apply per-IP/subject attempt and issuance budgets. Use the established recovery
destination from the account record, not an untrusted request-supplied address.
Use fixed trusted HTTPS recovery URLs, protect token-bearing pages from caching,
referrer/log leakage and guessing, confirm new input, and notify the owner after
reset. Do not expose internal nil-ticket or CAS distinctions publicly. These
boundaries follow [OWASP's recovery guidance](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html).
The broker does not reset MFA factors or replace account-compromise recovery.
The [notes SQLite adapter and opt-in redemption endpoint](examples/notes/README.md#redeem-a-password-reset-token)
implement this protocol, including transactional audit, bound-session rejection
and retained MFA. Its [HTML form](examples/notes/README.md#html-password-reset)
shares the broker/quota, accepts body-only fields and never restores secrets in
server responses. A private mail API and notes persistent confirmed-contact
adapter, protected self-removal/audit and an authorized pending-address protocol
are available above, along with opt-in authenticated enrollment JSON routes and
shared send budgets and optional HTML enrollment. Notes also provides opt-in
anonymous JSON requests: the HTTP path performs no account lookup, proof issuance
or SMTP call; a subject/time Outbox job is resolved later under shared mail
budgets and the existing version-pinned mailer. Missing accounts/destinations and
worker failures never alter the earlier empty202 response. This is a structural
separation of account-dependent work, not a constant-time guarantee across
network or DB contention. Reset jobs expire after10minutes and receive one send
attempt; an ambiguous failure retains proof/failed job without automatic reissue.
The `recovery:work` dispatcher also handles prior-address notices, whose retry
policy remains independent. See the [full contract](examples/notes/README.md#anonymous-reset-requests).
The [HTML request form](examples/notes/README.md#html-reset-requests) shares this
admission service and quotas, accepts only unique body username/CSRF fields and
redirects all accepted/silently suppressed subjects to the same informational
page. Submitted identities never enter its view model, flash or URL. The form
and receipt perform no account lookup or SMTP work; reload creates no request.
It is enabled by the existing public-request flag together with views, and keeps
the existing no-store/no-referrer/script-free policy.
The optional [SQL account adapter](#shared-sql-account-store) now provides the
registration/password/role/reset storage boundary across four SQL backends.
The optional recovery extension also stores ownership-verified destinations.
Operator-provisioned [SQL TOTP](MFA.md#shared-sql-account-totp-storage) is also
available, together with [proof-based factor management](MFA.md#sql-totp-lifecycle).
Self-service routes and recipient/channel policy remain application-owned;
[SQL event delivery reservations](ACCOUNT_NOTIFICATIONS.md) are available;
[optional atomic mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
is available; notes retains its richer existing repository. Notes provides optional
production reset SMTP wiring; deployment credentials, connectivity and integration
of the new-address confirmation service remain application responsibilities.

## Shared SQL account store

The optional `github.com/puffball1567/kranbelk/adapters/sql-account` package provides
`SQLAccountStore` for SQLite, PostgreSQL, MySQL and MariaDB. It plugs into the
existing account services; applications keep their registration rules, role
catalog, authorization, password policy and HTTP/session configuration.
It adds no database driver to the core and installs no HTTP routes.

```km
import { createSQLAccountStore, sqlAccountSchema } from "github.com/puffball1567/kranbelk/adapters/sql-account";

// At application startup, after explicit migrations:
const accounts = createSQLAccountStore(database, "postgres")?;
const passwords = createPBKDF2PasswordHasher()?;

// In a request-scoped service factory, bind cancellation once:
const registration = createAccountRegistrar(passwords,
  accounts.registrationAdapter(context.requestContext(), "reader"), registrationPolicy)?;
const changes = createPasswordChanger(passwords,
  accounts.passwordChangeAdapter(context.requestContext()), passwordPolicy.validate)?;
const resets = createPasswordResetBroker(passwords,
  accounts.passwordResetAdapter(context.requestContext()), passwordPolicy.validate,
  defaultPasswordResetOptions())?;

// Ordinary service calls need no native SQL/transaction argument:
registration.register(subject, password)?;
// changes.change(subject, currentPassword, replacementPassword)?;
// resets.reset(subject, privateToken, replacementPassword)?;
```

`registrationPolicy` and `passwordPolicy` are application-owned. Bind adapters to
the current request/job context; do not keep request-bound services in singleton
registrations. The initial role is trusted server configuration, not an incoming
form field. `roleAdapter(context)` connects to `createAccountRoleChanger` and
retains its explicit authorization and role-validation callbacks. Direct adapter
callbacks are privileged storage operations; they do not authenticate a caller.

`credential(context, subject)` returns `Result<PasswordCredential | null>`;
check for `null` before using the immutable snapshot. `role(context, subject)`
likewise returns `Result<AccountRole | null>` with `ok(null)` for absence.
`version(context, subject)` fails with `authenticationRequired()` for an absent
account and can be passed directly to
`createCredentialSessions(manager, attributes, accounts.version)`. Login code
must verify the password and required factors before rotating a credential-bound
session. The adapter does not implement login/enrollment endpoints; its optional
[TOTP lifecycle](MFA.md#sql-totp-lifecycle) supplies enrollment storage and proof checks.

Apply each statement returned by `sqlAccountSchema(backend)` through an explicit
application migration before use. It creates only `kranbelk_sql_accounts`, with
one optional reset digest/expiry per account; the factory performs no schema
installation or seed operation. Existing tables are not silently adopted by
`CREATE IF NOT EXISTS`. The application owns the pool and closes it through its
normal lifecycle. Server writes use READ COMMITTED transactions. MySQL/MariaDB
mutations require InnoDB and reject a nontransactional fixture table.

Identity is byte-exact UTF-8 of 1–512 bytes, without surrounding whitespace or
NUL. No case/accent/Unicode normalization is inferred. An SHA-256 reference
indexes the identity, and every loaded row must reproduce the exact requested
subject. The reference is not encryption or a private identifier: the subject,
encoded password and role remain stored in plaintext columns. Hashes are opaque
1–4096-byte UTF-8 strings without NUL; the chosen `PasswordHasher` owns their
cryptographic format. Roles contain 1–128 UTF-8 bytes without surrounding
whitespace or NUL. Never return credential snapshots through public JSON or logs.

Registration inserts once under the unique reference and never overwrites an
existing row. Password/role replacement locks the row, then compares the observed
values and version in memory. This avoids SQL collation changing CAS semantics.
Every accepted password or role update writes a fresh random credential version
and clears the reset proof in the same transaction. Work-factor upgrades through
this password replacement path also invalidate older credential-bound sessions.
Use `CredentialSessions`; a plain subject-only session does not check versions.

Reset issuance CAS-checks the current credential/hash and replaces its previous
proof. Redemption checks the exact version, digest and millisecond expiry under
the writer/row lock, samples the clock after locking, updates password/version
and removes the proof atomically. Expiry is inclusive: the exact expiry instant
is rejected. Save accepts at most a one-hour future expiry, matching the broker's
supported lifetime. Concurrent redemption admits at most one writer. Factories
also offer `createSQLAccountStoreWithClock` for deterministic tests.
Only the digest is stored; callers must use `PasswordResetBroker` to verify the
plaintext token. Missing schema/corrupt storage, cancellation and backend errors remain
operational errors, not successful writes.

This is a reusable storage baseline, not a complete authentication starter kit.
It has one role per account. The optional recovery extension below supplies
confirmed address storage, and a separate [TOTP extension](MFA.md#shared-sql-account-totp-storage)
stores factor bindings and replay watermarks with externally protected secrets.
[SQL recovery codes](RECOVERY_CODES.md#shared-sql-account-recovery-codes) add
fresh-TOTP issuance, generation replacement and single-use backup verification.
The [SQL TOTP lifecycle](MFA.md#sql-totp-lifecycle) adds expiry-bound preparation,
restoration and proof-based enable/replace/disable. Account deletion, turnkey
factor-management endpoints and recipient/channel policy remain outside this
baseline. Optional [SQL event notifications](ACCOUNT_NOTIFICATIONS.md) reserve
delivery of each changed event through `withNotifications`. Optional [mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
uses `sqlAccountAuditSchema` and a request-bound `withAudit` store; mutation and
pseudonymous event commit together. Mutations own their transactions; joining an
application's business transaction is not supported yet. The existing notes repository is unchanged because its
proofs, MFA, audit and notification jobs have additional atomic requirements.
Public recovery/registration endpoints still need enumeration-resistant replies,
CSRF where appropriate, attempt quotas and controlled delivery. Replication/read
routing must preserve authoritative version reads; the adapter does not make a
lagging replica safe for credential decisions.

The [executable contract fixture](examples/sql-account/README.md) exercises all
four backends, separate pools, production PBKDF2, session invalidation, row-lock
clock ordering and independent-process registration/reset contention.

## SQL recovery destinations

The optional SQL account recovery extension connects the existing
`RecoveryAddressBroker` and `PasswordResetMailer` to all four SQL backends.
It is enabled by an explicit migration, without changing the base
`sqlAccountSchema` or automatically modifying an existing installation.

Apply the ordered statements returned by `sqlAccountRecoverySchema(backend)`
after the base account migration. They add a `recovery_binding` column to
`kranbelk_sql_accounts` and create `kranbelk_sql_account_recovery`. Use the
application's versioned migration process, including normal handling for
nontransactional DDL on MySQL-family servers. Factories and callbacks do not
install/repair either schema. Existing base account operations work without the
extension; its callbacks fail if the extension schema is missing.

```km
import { sqlAccountRecoverySchema } from "github.com/puffball1567/kranbelk/adapters/sql-account";

// Bind these services once per request/job after the optional migration:
const ownership = createRecoveryAddressBroker(
  accounts.recoveryAddressAdapter(context.requestContext()),
  defaultRecoveryAddressOptions())?;
const resetMailer = createPasswordResetMailer(resetBroker,
  accounts.passwordResetRecipients(context.requestContext()), transport,
  PasswordResetMailOptions {
    sender: "accounts@example.test",
    resetURL: "https://example.test/password/reset",
  })?;

// Obtain this snapshot AFTER independently authorizing the operation and
// verifying the current password/required factors. A username alone is not proof.
const credential = accounts.credential(context.requestContext(), subject)?;
if (credential == nil) { return fail(authenticationRequired()); }
const ticket = ownership.issue(subject, candidateAddress, credential.version())?;
// Deliver ticket.token() privately to candidateAddress, through the existing
// RecoveryAddressMailer or an application-controlled transport.
// ownership.confirm(subject, submittedToken, authorizedCurrentVersion)?;
```

`recoveryAddressAdapter(context)` returns `RecoveryAddressStore`.
`passwordResetRecipients(context)` returns `PasswordResetRecipients` and selects
only an ownership-confirmed address. `removeRecoveryAddress(context, expected)`
CAS-checks a `PasswordCredential` snapshot and removes the confirmed and pending
destination state. These are privileged storage/service operations; the
application still authorizes enrollment, confirmation and removal. Use fresh
password/MFA verification, request-bound context, CSRF where applicable and
account/destination/global delivery quotas before issuance. No public endpoint,
automatic account lookup on HTTP acceptance, SMTP connection or automatic login
is added. The private reset mailer is not an enumeration-resistant HTTP endpoint.

Issuance retains the current confirmed destination while replacing only its
pending challenge. Only digest, candidate, credential version and millisecond
expiry are stored; plaintext tokens are not persisted. Confirmation locks the
base account before observing proof/time, then checks the exact candidate,
digest, version and expiry in memory. Its writer samples the clock after locking
and rejects the exact expiry instant. Save permits at most one hour of lifetime.
Confirmation publishes the candidate and consumes its proof, rotates the account's
credential version and clears outstanding password-reset proof in one transaction.
Removal performs the same version/proof invalidation with an empty destination.
Either operation therefore invalidates old `CredentialSessions` cookies and
recent-authentication bindings that check this version; neither creates a new
session automatically. A database failure after the destination write rolls back
both tables. MySQL/MariaDB require both tables to use InnoDB.

Password/role changes invalidate pending ownership proof through their credential
version update. A confirmed destination remains owned across these changes, and
its resolver returns the current account version. Pending proof from an older
version is ignored and is bounded to one slot per account; it is overwritten or
cleared on the next enrollment/removal. The resolver reads destination, account
identity, binding and credential version together in one SQL statement. The mailer
then CAS-issues reset proof for that version. A concurrent address change/removal
makes the earlier proof unusable even if delivery to the earlier address finishes.
External delivery cannot be retracted after SMTP acceptance.

The additional random `recovery_binding` is stable for one account incarnation
and is independent of its changing credential version. New registrations start
with an empty binding; first authorized enrollment initializes it. Recovery rows
with another/absent binding never qualify. Deleting and recreating the same
subject therefore cannot inherit an orphaned destination or proof. Application
account deletion still owns removal of the companion row for data retention;
the binding check does not implement an account-deletion workflow.

Addresses and metadata are private plaintext columns, not an encrypted address
book. No case folding or mailbox normalization is inferred. Only confirmed
candidates are eligible for delivery, and the application chooses its identity
and mailbox policy. Prior-owner/completion notices, security audit and durable
notification jobs are not yet coupled to these mutations. The optional
[TOTP extension](MFA.md#shared-sql-account-totp-storage) remains enrolled across
destination updates and password reset. Notes keeps its
existing richer repository and atomic Outbox/audit behavior. See the
[SQL account fixture](examples/sql-account/README.md) for production-hasher,
private fake-mail, rollback, session and independent-process tests.

## Credential-bound sessions

`createCredentialSessions(manager, attributes, readVersion)` combines an
existing `SessionManager`, its store's `attributeAdapter()`, and an authoritative
`readVersion(context, subject)` callback. It works with memory and SQL session
attributes; SQL requires the existing attribute migration. It does not require
a shared transaction between the credential database and the session backend.

The factory requires all three attribute callbacks, a manager and a
`CredentialVersionReader`. Missing configuration returns a Result error before
any callback runs. Source callers can pass `null` (Go `nil`) for a missing manager
or reader so the factory can reject it. `rotate`/`rotatePrepared` also reject a
missing Context before version reads or session mutation. The authentication
method retains its `Context` argument for direct use as a route callback.

After password verification, retain the version from that verified snapshot:

```kinmokusei
const credential = accounts.authenticate(input)?;
const session = credentialSessions.rotate(context, credential.subject(), credential.version())?;
```

Use `credentialSessions.authenticate` as the authentication callback on protected
routes. Keep the base manager's `start`/`current` for anonymous bootstrap and
its `logout` for sign-out. Logout can remain protected by the session ID and
CSRF independently of credential-database availability. A version reader returns
`authenticationRequired()` for a missing account and propagates operational
errors; it must observe the current account state on each authentication check,
not a snapshot cached across credential changes. The binding is trusted server
metadata under reserved attribute key `kranbelk.credentials.version`; clients
must not be allowed to set it through an arbitrary attribute-writing endpoint.
It consumes one attribute slot.

Rotation checks the verified version before replacing the ID, binds a digest
of both subject and version, and checks the version again before issuing the
cookie. The binding cannot be transferred to another subject with the same
version. Authentication refuses missing/mismatched bindings, including older
unbound authenticated sessions: require a fresh login rather than backfilling
their version. Invalid backend records or failures are errors, not anonymous
successes. Context cancellation is checked around version reads and binding.

`SessionManager.rotatePrepared` is the advanced metadata preparation hook used
by this integration; ordinary callers continue to use `rotate`. Preparation
runs after atomic ID rotation and before cookie issuance. A Result failure or
observed cancellation prevents the cookie and attempts to revoke the new ID;
cleanup failures are joined with the original failure. The old ID is already
invalid. If cancellation/backend failure also prevents cleanup, an unissued
record can remain until expiry. Preparation callbacks must leave the response
uncommitted and return Result errors. Committing or aborting the response during
preparation is now rejected before cookie issuance and triggers the same cleanup.
`CredentialSessions.rotatePrepared(context, subject, verifiedVersion, prepare)`
adds an optional trusted preparation callback after binding and before the final
version check; it preserves the base manager's cleanup contract.

Credential changes refuse all old bound sessions at the next authentication
check, including the current device. A login racing a change cannot establish
a reusable session from the old verified snapshot, even if a change occurs
just after the final pre-cookie check. Requests authenticated before the change
may finish with their existing principal snapshot, as with ordinary session
revocation. Session records can remain until logout/expiry; validity is checked
against current credentials, not a best-effort deletion loop.

The notes example uses `passwordHashVersion`, so a work-factor-only rehash also
invalidates its older bound sessions. Applications that want to retain those
sessions should use a separate never-reused credential version and advance it
only for actual password/security changes. Failed password changes leave the
version unchanged. The framework does not automatically retain a logged-in
current device after a successful password change.

## Recent authentication

`createRecentAuthentication(credentials, attributes, options, keySecret)` adds a
short-lived proof of recent verification to credential-bound sessions. It does
not verify passwords, infer authentication strength, or install routes. The
application chooses which fresh proof to accept and which operations require it.
This is a foundation for step-up flows, not an MFA implementation.

The factory rejects missing credential sessions or attribute callbacks without
invoking storage. `allow` and `rotate` reject a missing Context before touching
session state. Attribute adapters may report no result with `null`; this is an
operational error, distinct from a valid descriptor with `found() == false`.
Neither state grants recent authentication.

```kinmokusei
const recent = createRecentAuthentication(credentialSessions,
  sessionStore.attributeAdapter(), defaultRecentAuthenticationOptions(),
  configuration.recentAuthenticationKey)?;

// Only after fresh password/MFA verification, using that verified version:
const account = accounts.authenticate(input)?;
const session = recent.rotate(context, account.subject(), account.version())?;

// Inside an already authenticated/authorized sensitive Result handler:
const permitted = recent.allow(context)?;
if (!permitted) { return ok(); }
return changeAccountRole(input);
```

Use the same attribute backend as `CredentialSessions`. The options contain
`maxAge`, defaulting to five minutes; accepted values are whole seconds from
one second to one hour. Configuration is captured at construction. The secret
must be 32–1024 bytes of protected random material, shared consistently when
sessions/attributes are shared across processes. Secret length alone does not
establish entropy. Changing the secret invalidates recent proofs, while ordinary
credential-bound authentication can continue. Callbacks/backends must be safe
for concurrent requests; server clocks must be trustworthy and synchronized.

The [notes example](examples/notes/README.md#shared-sessions-and-recent-authentication)
can select SQL sessions/attributes and stable recent-proof signing with
`KRANBELK_NOTES_SESSION_SECRET`. Its startup fingerprint rejects missing/changed
keys instead of silently switching to memory or accepting a mixed-key rollout.
The existing session/credential/time binding still applies across restarts and
independent worker processes.

`rotate(context, subject, verifiedVersion)` must only follow actual fresh
verification. Supplying a stored version or calling it on ordinary activity
does not establish a new proof of identity. The method rotates the session ID
and CSRF token, stores the credential binding and recent proof before issuing
the replacement cookie, then rechecks the current credential version. It
preserves the original session creation time and absolute expiry. Preparation
failure, cancellation, a version race, or response commitment/abort prevents
the cookie; cleanup follows `rotatePrepared`. Wrong-password handling belongs
before this call and leaves the existing session unchanged.

The reserved attribute `kranbelk.authentication.recent` holds an opaque timestamp
and HMAC-SHA256 proof bound to the session ID, subject, and credential binding.
It consumes one additional attribute slot. Do not expose arbitrary writes to
reserved metadata. A copied proof is invalid in another session, including a
second login of the same user. Normal `SessionManager.rotate` or
`CredentialSessions.rotate` cannot transfer or refresh it, even if the backend
copies attributes. Ordinary reads do not refresh its time or issue a cookie.

`allow(context)` first performs credential-bound authentication, then checks
the proof. An absent, malformed, tampered, future-dated, or expired proof returns
false and aborts with `403 {"error":"reauthentication_required"}` and no-store.
Return immediately rather than continuing sensitive work. The exact age boundary
is expired; timestamps have one-second precision, so a grant can expire up to
one second earlier than the configured age. Backend/clock errors and cancellation
propagate as Result errors, never as permission. The ordinary authentication
middleware should run first so invalid sessions receive its normal 401.

Recent proof is a time-limited verification gate. Existing authorization rules,
CSRF, mutation compare-and-swap, and authoritative role checks still apply.
Requests that passed a check are not retroactively canceled. Do not treat a
password-only recent grant as evidence that MFA occurred; a future MFA policy
must explicitly control which verifications can issue its grant. See
[OWASP's sensitive-operation guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#require-re-authentication-for-sensitive-features)
and [session renewal guidance](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html#renew-the-session-id-after-any-privilege-level-change).

The notes example marks password logins as recent for five minutes and requires
recency for the administrator role-change API, after authentication, CSRF,
authorization, and the sensitive-operation quota. To refresh it, authenticated
clients send `POST /session/confirm` with strict JSON `{"Password":"..."}` and
their current CSRF token. The subject always comes from the session; injected
username/role fields are rejected. Enrolled TOTP accounts must also supply a
fresh `Code` or an unused `RecoveryCode`; password-only confirmation is refused. Wrong passwords are 401, malformed input 400,
missing authentication 401, and CSRF refusal 403. Quota refusal is 429; backend
failures use the generic error handler. Success returns 200 with a new CSRF token
and replacement cookie. Use that token on subsequent writes. Confirmation does
not change the password or roles, and it grants no recency to other logins.
Password changes already verify the current password on every operation and
require a fresh factor proof when the account is enrolled. Recovery-code
issuance additionally requires the current password and TOTP; see
[TOTP policy](MFA.md) and [backup codes](RECOVERY_CODES.md).

## Responses and control flow

| Condition | Response | Further processing |
| --- | --- | --- |
| Verifier returns `authenticationRequired()` | 401, `{"error":"unauthenticated"}`, configured `WWW-Authenticate` | No policy or controller |
| Authorization has no authenticated principal | Same 401 response | No policy callback or controller |
| Policy returns `ok(false)` | 403, `{"error":"forbidden"}` | No controller |
| Verifier/policy returns an operational error | Application `onError`, generic 500 by default | No controller |
| Successful verifier returns a typed nil principal | Operational error | No policy or controller |
| Principal key/type mismatch or a second authentication publishes another identity | Operational error | No controller |
| Verification and policy both succeed | Controller runs | Principal available in request scope |

Expected 401/403 refusals do not call `onError` or increment the Result error
count. Access logging observes their final status. Error descriptions, principal
values, and credentials are not included in the built-in refusal body.
Operational errors follow normal Result error handling; custom error/log adapters
remain responsible for the information they expose.

Already committed responses are preserved. An authentication/authorization
middleware reached after a response is committed or the request is aborted stops
without invoking its callback. A callback that commits a response or aborts also
stops downstream processing; it does not publish a new principal. Its Result
error, if any, still follows normal error handling without replacing a committed
response. Callbacks should normally return values rather than write responses.

`AuthenticationOptions.challenge` is required even for authorization, since an
unconfigured/misordered authenticator must produce a complete 401 response.
There is no implicit scheme. HTTP requires a `WWW-Authenticate` challenge on 401;
see [RFC 9110, section 15.5.2](https://www.rfc-editor.org/rfc/rfc9110.html#section-15.5.2).
Registration validates a nonempty token scheme, printable ASCII, and no surrounding
whitespace or header controls. The remainder is an opaque application-supplied
challenge: its parameter grammar, quoting, and scheme semantics are the adapter's
responsibility. Do not put credentials or dynamic unescaped input in a challenge.
The example cookie adapter explicitly uses the private `Session` scheme; this is
not a browser login/redirect or a standard session protocol supplied by Kranbelk.

## Typed request identity and DI

`PrincipalKey<T>` has a nonempty, trimmed name. Reads require exactly the same
name and declared type used by authentication; changing the key's generic type
to an interface does not widen access. Each HTTP request has one principal slot.
A second authenticator cannot overwrite it, including nested app/group policies.
Use a single composed verifier if a route supports multiple credential methods.

Use `Context.principal<T>(key)` in handlers or
`principalFromContext<T>(context, key)` in request-scoped factories:

```ts
container.scoped<CurrentUser>(currentUserKey, nil,
  (services: ServiceResolver): Result<CurrentUser> => {
    const user = principalFromContext<User>(services.context(), userKey)?;
    return ok(new CurrentUser(user));
  })?;
```

Configuring authentication or authorization enables the application's outer
middleware to allocate fresh authentication state for every request, including
fallback responses. Ordinary apps without authentication keep their existing
request context unchanged. An inherited authentication carrier is always reset. Request contexts retain their
values, deadlines, and cancellation. A synchronized state carrier lets a scope
created by the kernel before provider-installed authentication see the published
principal without replacing its context. Concurrent requests cannot share this
state, even if a caller supplies a previous request's context to a new request.
The framework publishes once and does not clone the principal; applications must
avoid mutating shared principal objects after publication.

Resolve identity-dependent scoped services after authentication. As with all DI
factories, a failure caused by resolving before authentication is cached for that
scope; authentication does not reconstruct an already resolved service.
Singleton factories and the root resolver use a background context and cannot
obtain an HTTP identity. Pass a principal explicitly to a singleton's operation
or resolve a request-scoped wrapper. Context values captured by a scope reflect
its creation time; install request deadline/value middleware before request scopes
when those later values must be visible to scoped factories. Authentication uses
the shared carrier specifically to work with the kernel's existing ordering.

Manual `scopeFor(context)` retains an identity if the supplied context already
contains it; ordinary background scopes are unauthenticated. Closing a resolver
prevents further service resolution, but does not erase previously retained
principals or context values. Their retention is owned by the caller.

## Bearer and cookie adapters

`Context.bearerToken()` reads exactly one `Authorization` field. It accepts a
case-insensitive Bearer scheme, one or more ASCII spaces, and the ASCII token
alphabet with optional trailing `=` padding defined in
[RFC 6750, section 2.1](https://www.rfc-editor.org/rfc/rfc6750.html#section-2.1).
Missing, duplicate, wrong-scheme, or malformed fields return the authentication
sentinel. Tokens are not decoded or verified. Query parameters, form fields, and
cookies are not fallback token sources. This helper and generic refusal policy
are not a complete OAuth server or its detailed error-response implementation.

The standard `SessionManager.authenticate` callback resolves an opaque cookie
through an explicit `SessionStore` and requires a nonempty verified subject.
`MemorySessionStore` provides bounded, process-local storage. Missing, expired,
or revoked sessions use the authentication sentinel; store failures remain
operational errors. Cookie defaults, idle/absolute expiry, ID/token rotation,
revocation, and an anonymous-session login flow are documented in
[SESSIONS.md](SESSIONS.md) and the [session example](examples/sessions/main.km).
Credential verification remains application-owned. No store or authentication
mechanism is selected automatically; bearer-only routes can remain stateless.

## CORS ordering

Install security headers and CORS before authentication, and authentication before
authorization and identity-consuming handlers/services. An allowed preflight ends
at CORS with an empty 204 response and never invokes the verifier or policy. An
actual request retains CORS and security headers on a 401/403 response. A group
CORS policy needs a matching OPTIONS route; application CORS also handles fallback
preflights. Avoid placing authentication before CORS on browser-facing routes.

## Cookie requests and CSRF

Use explicit `csrf` middleware after cookie authentication on state-changing
request groups. The expected token must come from server-side state for the current
session. The [CSRF contract](CSRF.md) and [cookie/DI example](examples/csrf/main.km)
cover token transport, operational failures, preflight ordering, and session
isolation. `SessionManager` supplies cookie policy and lifecycle operations
separately; its `Session.csrfToken()` can supply the expected secret. Anonymous
login routes can use `current` to publish their anonymous session, while protected
account routes use `authenticate`. Use `rotate` after credential verification
and return the newly issued token; old IDs and tokens are no longer valid.

Native authentication state is request-scoped and removed when the request
finishes. Cancellation derived from the live request still carries its principal;
a retained context cannot retrieve that principal after request completion. Jobs
must receive an explicit principal snapshot/payload and their own execution
context. Request DI scopes follow the same bounded lifecycle. Native references
are not stored in Gin's opaque `any` slots or Go context values.
