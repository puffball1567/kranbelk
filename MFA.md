# TOTP authentication

`TOTPVerifier` supplies the RFC 6238 HMAC-SHA1 profile for authenticator apps:
30-second steps, six digits by default, optional eight digits, and a bounded
clock window. It verifies and atomically consumes a factor proof. It does not
verify a password, select enrollment policy, issue sessions, or install routes.
The [notes example](examples/notes/README.md) combines password and TOTP before
issuing a full session. [Single-use recovery codes](RECOVERY_CODES.md) provide a
backup possession factor. The optional SQL account adapter also supplies
[proof-based enrollment, replacement and removal](#sql-totp-lifecycle).
Passkeys, turnkey enrollment routes and helpdesk recovery remain separate work.

## Verifier and persistence

```kinmokusei
const verifier = createTOTPVerifier(TOTPStore {
  load: (subject: bstring): Result<TOTPFactor | null> => {
    return factors.load(subject);
  },
  consume: (expected: TOTPFactor, counter: int64): Result<boolean> => {
    return factors.advanceCounter(expected.subject(), expected.version(), counter);
  },
}, defaultTOTPOptions())?;

// After password verification, for an authoritatively enrolled account:
const receipt = verifier.verify(subject, input.Code)?;
```

The application owns those repository methods, schema, key management, and
cancellation context. Ordinary `verify` calls take no Go/HTTP context argument.
`load` returns `Result<TOTPFactor | null>`: `new TOTPFactor(subject, factorVersion,
secret)` or `ok(null)` for an absent factor (Go adapters return `nil, nil`).
A missing factor returns `authenticationRequired()` before the clock or consume
callback runs. It must not be interpreted as successful verification.
`createTOTPVerifierWithClock` requires an `AuthenticationClock`; a missing clock
or store callback returns the existing configuration Result error without
invoking callbacks. Option validation runs first. `consume` must atomically
compare the current subject and factor version, require `counter > lastCounter`,
then advance the stored counter. Return true only for the one successful write;
false for replay or a competing/deleted/replaced factor. Preserve the old state
on a failed comparison. Return operational failures as errors. A read followed
by an unconditional write is not sufficient across requests or processes.

Factor versions are nonsecret identifiers, never the shared secret itself. They
must never be reused, including after deletion/recreation.
Replacing/disabling a factor must invalidate older authenticated sessions through
an authoritative credential/security version. Compare the verified factor
version against the account snapshot whose password was verified, and include
that version in the credential stamp checked by `CredentialSessions`. Never let
a client-supplied `Code` flag decide whether MFA is required.

The result is an immutable `TOTPVerification` receipt exposing only `subject()`
and `version()`. It contains no secret or code. The store's `TOTPFactor` remains
sensitive and exposes its secret only for server-side verification. Never return
or log that record, the submitted code, or a provisioning URI.

Use this ordering: bounded parsing and admission quota; password verification;
required factor verification/atomic consumption; optional conditional hash upgrade;
version-checked session issuance. Do not issue an ordinary authenticated cookie
or create a recent-authentication grant after only the first factor. Every entry
point, including HTML, JSON, confirmation, and account recovery, must enforce
the account's authoritative factor policy. For sensitive mutations, preserve
factor-version comparisons in the final account write too.

## Format, time, and errors

`defaultTOTPOptions()` is `{ digits: 6, skew: 1 }`. Only six/eight digits and
skew zero/one are accepted. Skew one tests the previous, current, and next step;
skew zero accepts only the current step. The period is fixed at 30 seconds, with
the Unix epoch as T0. All candidates in the window are compared with constant-
time byte comparison; if multiple match, the highest counter is consumed.
The counter watermark prevents replay even when a tolerated future step was
accepted. Older steps remain refused until the authenticator moves past it.
Counters use 64-bit arithmetic, including times beyond 2038.

Codes must be exact ASCII digit strings; leading zeroes matter. Do not trim,
parse as an integer, or accept Unicode look-alike digits. Subjects contain
1–512 bytes without surrounding whitespace. Invalid input, wrong/out-of-window
codes, missing factors, and replay return `authenticationRequired()`; map them
to the same generic response. Invalid store records, invalid clocks and backend
errors remain operational failures. Never continue authentication on error.

The default clock is the server's `time.Now`. The advanced
`createTOTPVerifierWithClock(store, options, clock)` accepts a trusted clock for
testing/deployment integration; never derive it from client input. Keep server
clocks synchronized. A consumed code is not refunded if later session or account
work fails. There is no automatic retry, permanent lock flag, or quota store in
the verifier: compose [AuthenticationLimiter](RATE_LIMIT.md#authentication-attempts)
before it. The six-digit space makes rate limiting essential.

The algorithm and public vectors follow [RFC 6238](https://www.rfc-editor.org/rfc/rfc6238).
This implementation selects its HMAC-SHA1 profile; SHA-256/SHA-512 profiles are
not implemented. SHA-1 here is the keyed OTP MAC, not a password hashing scheme.

## Secrets and provisioning

`createTOTPSecret()` generates 20 random bytes and returns uppercase unpadded
base32. `validateTOTPSecret` accepts canonical encodings of 20–64 bytes. Length
and canonicalization do not establish entropy; use fresh random secrets per
enrollment, not passwords or hardcoded example keys. TOTP requires the verifier
to recover the shared secret; password hashing cannot replace key protection.
Applications can use an encrypted factor store or a protected secret manager.

`totpProvisioningURI(secret, issuer, accountLabel, options)` returns an `otpauth`
URI with the issuer, algorithm, digit count and period. Labels are 1–128 bytes
without colons, control bytes or surrounding whitespace; Unicode and slashes
are safely escaped. The display label need not be the database identifier.
The URI contains the secret. Deliver it only through the authenticated enrollment
channel, avoid access/analytics logs, and never send it to a third-party QR
service. The format follows the [authenticator key URI convention](https://github.com/google/google-authenticator/wiki/Key-Uri-Format).

`totpCode(secret, at, options)` is a provisioning/test utility, not a verifier.
It does not consume a counter and must never be exposed as an HTTP code-generating
endpoint. Secret generation uses the operating system's cryptographic randomness;
there is no predictable fallback if randomness is unavailable.

## Shared SQL account TOTP storage

The optional [SQL account adapter](AUTHENTICATION.md#shared-sql-account-store)
provides operator-provisioned TOTP across SQLite, PostgreSQL, MySQL and MariaDB.
Apply `sqlAccountTOTPSchema(backend)` after the base account migration through the
application's versioned migration process. Its ordered statements add
`totp_binding` to `kranbelk_sql_accounts` and create `kranbelk_sql_account_totp`.
This extension is independent of recovery-destination storage. Existing base
operations do not require it; calling its APIs without the migration is an error.
Factories do not install DDL or enroll accounts.

```kinmokusei
import { sqlAccountTOTPSchema } from "github.com/puffball1567/kranbelk/adapters/sql-account";

// Trusted operator startup, before accepting requests:
const expected = accounts.credential(startupContext, subject)?;
if (expected == nil) { return fail(authenticationRequired()); }
const factorVersion = accounts.configureTOTP(startupContext, expected, protectedSecret)?;

// Request-scoped service setup:
const verifier = createTOTPVerifier(
  accounts.totpAdapter(context.requestContext(), protectedSecrets.load),
  defaultTOTPOptions())?;
const proof = verifier.verify(subject, submittedCode)?;
```

`protectedSecret` and `protectedSecrets.load(subject, factorVersion)` belong to
protected application configuration or a secret manager. The resolver must return
the exact canonical secret for that account/factor ID, or an operational error.
Bind its I/O cancellation to the request/job and do not cache a request-bound
adapter in a singleton. `TOTPFactor` returned by the adapter contains the secret;
it is verifier input, not a public response or log object. A `TOTPVerification`
receipt contains no key/code.

Only a random factor ID, subject-bound SHA-256 configuration fingerprint and
last-consumed counter are persisted. The database does not store the shared
secret, provisioning URI or submitted code. Fingerprints do not protect a
low-entropy chosen key: use `createTOTPSecret()` or an equivalent fresh random
20–64-byte key and preserve it in protected configuration. The adapter is not an
encrypted secret vault. Losing the protected key is not repaired by database
metadata, and a different configured key never silently replaces the active key.

First `configureTOTP` CAS-checks the password credential, installs the factor,
updates its binding, rotates the credential version and invalidates outstanding
reset/pending-ownership proof atomically. Existing `CredentialSessions` cookies
therefore fail their next version check. Repeating the same configuration with
a current credential snapshot returns the existing factor ID without changing
its counter or credential version. A stale credential, changed key, missing active
row or inconsistent binding is an error. Password/role changes, password reset
and destination changes preserve the enrolled factor and its replay watermark.
Persist the generated secret in protected configuration before provisioning;
restart with that same protected value rather than generating a new key each boot.
This provisioning method is a privileged operator operation, not a self-service
endpoint or proof that a user scanned a key.

`accounts.totpVersion(context, subject)` is the authoritative enrollment lookup.
It returns an empty string only for an existing unenrolled account, a nonempty
factor ID for a coherent enrolled account, and errors on an absent account,
missing schema/active row, corrupt state or backend failure. Resolver failure,
missing key and fingerprint mismatch are operational errors. Never convert these
failures into an empty enrollment or password-only authentication.

Login must capture and verify its password credential snapshot BEFORE reading
enrollment. It must require a factor proof for a nonempty factor ID, compare the
receipt's ID and rotate the session with the original verified credential version:

```kinmokusei
// Application-owned bounded password verification, including unknown-account
// handling, returns the authoritative snapshot whose hash was actually verified.
const credential = verifyPassword(context, input)?;
const factorVersion = accounts.totpVersion(context.requestContext(), credential.subject())?;
if (factorVersion != "") {
  const proof = verifier.verify(credential.subject(), input.Code)?;
  if (proof.version() != factorVersion) { return fail(authenticationRequired()); }
}
const session = credentialSessions.rotate(context, credential.subject(), credential.version())?;
```

`verifyPassword` above is an application callback, not a new framework API.
This order and the final `CredentialSessions` check reject concurrent provisioning
between password verification and session issuance. Provisioning storage alone
does not install login middleware. Keep attempt/work limits, uniform failures,
CSRF where appropriate and recent-authentication policy in the application.
An unprotected Result route maps authentication sentinels through its explicit
error handler; authentication middleware maps its own rejections automatically.

Consume locks the base account, verifies the current factor ID/fingerprint, then
requires a strictly increasing counter. It samples time after the lock and bounds
consumption to at most one 30-second step behind/ahead; the verifier performs its
configured code/window selection before this storage boundary. MySQL-family
operations require InnoDB for both tables. No successful consumption rotates the
credential version or discards MFA, so normal session issuance and later password
changes do not reset replay protection. Counter/binding updates survive separate
connections, processes and restarts. A failed provisioning transaction rolls back
its factor row, binding and credential-version/proof changes together.

A deleted/recreated subject starts unenrolled and cannot inherit an orphaned
factor. Reusing that orphan's secret is refused; fresh provisioning uses a new
factor ID. Always use a fresh secret per enrollment, even after separately
cleaning up retained metadata. Application account deletion owns companion-row
retention cleanup. The lifecycle API below adds controlled replacement/removal;
turnkey self-service routes and recipient-specific notification policy remain
follow-up work. [SQL event delivery reservations](ACCOUNT_NOTIFICATIONS.md) are available.
Optional [SQL mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
can commit factor changes and pseudonymous events together.
[SQL recovery codes](RECOVERY_CODES.md#shared-sql-account-recovery-codes)
now supply digest-only backup sets with fresh-TOTP issuance and single use. The existing notes repository is unchanged. The
[SQL account fixture](examples/sql-account/README.md) checks real HTTP login,
missing-key rejection, rollback, clock ordering and independent-process replay.

## SQL TOTP lifecycle

Apply `sqlAccountTOTPSetupSchema(backend)` after the base account and TOTP
migrations. This optional table is independent of recovery-address and backup-code
schemas. It stores one pending setup per account: random factor ID, subject-bound
secret fingerprint, credential version, expiry and verifier profile. It stores
neither the secret nor a submitted code. MySQL-family tables must use InnoDB.

After verifying the current password, retain that `PasswordCredential` snapshot
and prepare a server-generated factor:

```kinmokusei
import { defaultSQLTOTPSetupOptions, SQLTOTPReplacement }
  from "github.com/puffball1567/kranbelk/adapters/sql-account";

const setup = accounts.prepareTOTP(requestContext, expected, defaultSQLTOTPSetupOptions())?;
// Application-owned protected storage, keyed by subject and factor ID:
protectedPendingKeys.save(setup.subject(), setup.version(), setup.secret(), setup.options())?;
// Deliver a provisioning URI only to this authenticated user's private channel.
```

The illustrative `protectedPendingKeys` service is application-owned, not a
built-in store. `SQLTOTPSetup` exposes `subject()`, `version()`, `secret()`,
`expires()` and `options()`. It is a private server object containing a secret;
never return/log the object as JSON or send its provisioning URI to a third-party
QR service. Bind pending-key access to the authorized subject/session and expiry.
Preparation defaults to fifteen minutes, six digits and skew one; options allow
one–sixty minutes at millisecond precision and the ordinary six/eight-digit,
zero/one-step verifier profile. Retain that profile with the protected key for
subsequent login verification. Preparation does not change the active factor or
credential version. A new preparation supersedes the previous one.

On a later request or another server, load the key from protected storage and
call `restoreTOTPSetup(requestContext, expected, factorID, protectedSecret)`.
Restore checks the persisted fingerprint, current credential version and deadline,
and reconstructs expiry/profile from SQL. A constructor or client-supplied ID
alone cannot activate a factor. Expired, superseded, consumed or pre-credential-
change preparations cannot be restored. Expired rows are bounded to one per
account; application maintenance owns their retention and protected-key cleanup.

After the user proves possession of the new authenticator:

```kinmokusei
const restored = accounts.restoreTOTPSetup(requestContext, expected, factorID, protectedSecret)?;
const candidate = SQLTOTPReplacement { setup: restored, code: newAuthenticatorCode };
// First enrollment, for an authoritatively unenrolled account:
const enabled = accounts.enableTOTP(requestContext, expected, candidate)?;
// Alternatively, replacing an existing factor requires its fresh code too:
// const replaced = accounts.replaceTOTP(requestContext, expected, currentCode, currentVerifier.verify, candidate)?;
// Removal also requires the current factor's fresh code:
// const disabled = accounts.disableTOTP(requestContext, expected, currentCode, currentVerifier.verify)?;
```

These are alternative operations, each using its own current password snapshot
and fresh proof. The caller verifies the password; the store performs hash/version
CAS and does not rehash or accept a password itself. Replacement/removal must use
the fresh request-bound `TOTPVerifier.verify` backed by this account store. Backup
codes cannot authorize these operations. Application authorization, CSRF where
appropriate, attempt/work limits and any stronger recent-authentication policy
still apply. No routes or public secret repository are installed.

Replacement/removal consume the current TOTP before starting the mutation
transaction. That proof stays consumed even if the later write fails. Under the
account lock, activation rechecks credentials/current factor, pending metadata,
profile and expiry, verifies the candidate code, installs its accepted counter,
and consumes the pending setup in the same transaction. Time is sampled after
locking and again after candidate verification. A successful activation has
already spent the candidate code: use a later code for subsequent login. Failed
activation preserves the prior active factor, credential stamp, pending setup and
backup set; it does not refund the authorizing current-factor proof.

Every successful enable/replace/disable rotates the credential version and
clears reset proofs atomically. Older credential-bound sessions are rejected.
Replacement uses a new factor ID, making prior backup sets ineligible; removal
clears the active binding and all pending setups, also making backup sets
ineligible. Retired factor counters/fingerprints and optional backup rows remain
for application-owned retention cleanup. Re-enrollment requires a fresh prepared
factor; replaying an old completed setup cannot resurrect its factor or codes.

SQL account methods accepting a current credential use
`PasswordCredential | null`; `SQLTOTPReplacement.setup` uses
`SQLTOTPSetup | null`. Missing credentials, prepared setup or verifier return a
Result error before account lookup or clock sampling. Verifier/resolver
configuration uses `SQLTOTPVerifier | null` and `SQLTOTPSecretResolver | null`.
Configured verifier callbacks still return a required `TOTPVerification`, and the
standard `TOTPVerifier.verify` method can be passed directly. A missing resolver
fails before TOTP storage lookup. Core store adapter callbacks retain their
required credential/factor arguments.

The returned `SQLTOTPChange` contains only `subject()`, `factorVersion()`,
`credentialVersion()` and `previousFactorVersion()`. Removal returns an empty
factor version. The application may rebind the acting session with
`CredentialSessions.rotate` using the returned credential version. Keep both old
and candidate keys resolvable during replacement; persist the candidate key/profile
durably **before** activation so a committed factor can be read by another server.
Only retire the old protected key, identified by `previousFactorVersion()`, after
commit. SQL and an external key manager do not share an atomic transaction; an
ambiguous commit error requires reconciliation before deleting either key.

`configureTOTP` remains privileged bootstrap provisioning, with no ownership-proof
workflow. Do not blindly reapply an old startup secret after a user disables or
replaces it. This lifecycle supplies storage/proof primitives; a complete private
enrollment UI, lost-authenticator/helpdesk recovery and recipient/channel policy
remain application/future work. Optional [SQL event notifications](ACCOUNT_NOTIFICATIONS.md)
reserve post-commit delivery with the same factor/audit transaction. Optional [atomic mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
records successful factor changes when using a request-bound `withAudit` store. The notes example retains its existing
operator-managed MFA behavior.

## Notes example

Set `KRANBELK_NOTES_TOTP_SECRET` in protected server configuration to enroll the
bootstrap administrator. This example supports that one operator-provisioned
factor; it has no public setup/disable/reset endpoint. An existing factor must
match the configured secret. Missing or mismatched configuration stops startup
rather than falling back to password-only login. Factor records for another
subject also stop startup until the operator restores consistent configuration.
Configure this before serving, not concurrently with requests.

SQLite migration 4 stores a random factor ID, a configuration fingerprint and a
last-counter watermark. It stores neither the secret nor the OTP code. Enabling
MFA changes the credential stamp, so old password-only sessions are refused at
their next authentication. Fingerprints are not credentials. IDs and counters
are retained on restart, and the conditional counter update works across separate
database connections. Do not clear the counter or silently overwrite a factor
to recover an account. Recovery, replacement, and removal require a separate
controlled process with credential-version/session invalidation.

For enrolled accounts, login JSON/form input adds `Code`; `/session/confirm`
and `/session/password` also require a fresh factor proof. A pre-issued
`RecoveryCode` can be supplied instead of `Code`, alongside the password; both
alternatives together are refused. The HTML login form uses
`autocomplete="one-time-code"` and never restores the submitted code. Both factors
are required before cookie issuance or a recent grant. Password changes compare
both the old password hash and factor ID in the final write. Accounts without
enrollment retain their existing password flow; registration cannot enable or
select a factor. TOTP counters and backup-code consumption are shared across operations and
logins: a consumed proof cannot be reused for another operation. The
[recovery-code endpoint](RECOVERY_CODES.md#notes-issuance-and-replacement) requires
a fresh TOTP to generate a batch; a backup proof cannot mint more codes.

This is optional TOTP MFA, not a universal requirement for every administrator
or a generic authentication-strength claim on every recent grant. TOTP is not
phishing-resistant. Passkeys and a complete TOTP enrollment/replacement/helpdesk/audit lifecycle
remain priorities; see [OWASP's MFA guidance](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)
and [SECURITY.md](SECURITY.md).
