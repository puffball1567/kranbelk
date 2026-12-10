# MFA recovery codes

Recovery codes are pre-issued, single-use backup possession secrets. They let an
enrolled user authenticate with the current password when the authenticator is
unavailable. They do not reset a forgotten password, remove MFA, or replace the
TOTP key. Prepare and securely store them before losing the authenticator.

## Common API

```kinmokusei
const codes = createRecoveryCodes(10)?;
// After choosing the new, nonsecret factor version in the application's transaction:
for (const code of codes) {
  const digest = recoveryCodeDigest(subject, newFactorVersion, code)?;
  recoveryStore.insertDigest(subject, newFactorVersion, digest)?;
}

const verifier = createRecoveryCodeVerifier(RecoveryCodeStore {
  consume: (subject: bstring, version: bstring, digest: bstring): Result<boolean> => {
    return recoveryStore.consumeActiveDigest(subject, version, digest);
  },
})?;
// The password and authoritative enrollment snapshot must already be verified.
const receipt = verifier.verify(subject, verifiedFactorVersion, input.RecoveryCode)?;
```

The application owns the repository, schema, transaction, cancellation and
enrollment policy. `consume` must atomically verify that the factor version is
still active and delete/mark the matching unused digest. True means exactly one
successful consumption; false covers missing, revoked, stale, or spent codes.
Never use a read followed by an unconditional deletion/update. Operational errors
propagate; do not grant authentication when consumption is uncertain. The result,
`RecoveryCodeVerification`, exposes only `subject()` and `version()`, with no
plaintext secret or digest. Normal calls require no Go/HTTP Context argument.

`createRecoveryCodes(count)` accepts 1–20 and generates independent 160-bit
random values, formatted as four groups of eight base32 characters. The default
notes batch contains ten. Verification accepts ASCII upper/lower case and trims
outer whitespace; hyphens are required. Unicode look-alike letters/digits,
embedded whitespace, and other formats are rejected. Raw input is limited to
64 bytes before normalization. Neither codes nor input are silently truncated.

`recoveryCodeDigest` validates the subject and factor version, then computes a
SHA-256 digest with a domain prefix and length-delimited subject/version binding.
Copying a stored digest to another user or factor version cannot make that code
valid there. Subjects contain 1–512 bytes without surrounding whitespace;
factor versions are nonsecret, never-reused 1–512 byte identifiers. Use the
canonical account identity from the verified snapshot. Codes must come from
the random generator, not user-chosen words. High-entropy lookup secrets permit
fast one-way storage; short user-chosen secrets would require a different policy.
See [NIST's lookup-secret requirements](https://pages.nist.gov/800-63-4/sp800-63b/authenticators/#lookupsecrets).
This API is not a claim of certification or a complete account-recovery policy.

Bad code formats and failed consumption return `authenticationRequired()`.
Configuration/metadata and backend errors retain their identity. Reuse the normal
generic authentication response and [attempt limiter](RATE_LIMIT.md#authentication-attempts).
The verifier does not check a password, issue a session, select whether MFA is
required, or enforce HTTP policy. A successful consumption is not refunded if
later work fails. There is no built-in expiry: the notes codes last until consumed
or replaced. Do not use this scheme as an expiring email/password-reset token.

## Shared SQL account recovery codes

The optional [SQL account store](AUTHENTICATION.md#shared-sql-account-store)
connects the common recovery-code verifier to SQLite, PostgreSQL, MySQL and
MariaDB. Apply `sqlAccountRecoveryCodeSchema(backend)` through explicit application
migrations after the base and [TOTP migrations](MFA.md#shared-sql-account-totp-storage).
It creates `kranbelk_sql_account_backup_sets` and `kranbelk_sql_account_backup_codes`.
It adds no HTTP routes or automatic migrations and does not require the recovery
email extension. MySQL-family operations require InnoDB for all participating
tables.

```kinmokusei
import { sqlAccountRecoveryCodeSchema } from "github.com/puffball1567/kranbelk/adapters/sql-account";

// Application-owned password verification for the authenticated principal:
const credential = verifyCurrentPassword(context, input.Password)?;
const totp = createTOTPVerifier(
  accounts.totpAdapter(context.requestContext(), protectedSecrets.load),
  defaultTOTPOptions())?;
const batch = accounts.issueRecoveryCodes(context.requestContext(), credential,
  input.Code, totp.verify, 10)?;

// After commit, rebind this request's session to the returned credential version.
const session = credentialSessions.rotate(context, credential.subject(), batch.credentialVersion())?;
context.setHeader("Cache-Control", "no-store");
context.json(200, { codes: batch.codes(), csrfToken: session.csrfToken() });
```

`verifyCurrentPassword` above is an application callback, not a new framework API.
Choose its subject from the authenticated principal and retain the snapshot whose
hash was actually verified. Bind services to the request/job context and protect
issuance with current password, a fresh TOTP, attempt/work limits and CSRF where
applicable. A session alone is insufficient. Pass the request-bound
`TOTPVerifier.verify` configured with this SQL account store; it must consume a
fresh proof. Issuance accepts a 6/8-digit TOTP and 1–20 codes. A backup code cannot
be supplied as that TOTP proof.

`issueRecoveryCodes(context, expectedCredential, code, verifyTOTP, count)` first
checks the credential snapshot, consumes TOTP, then enters the batch transaction.
It rechecks the password/credential version and active factor under the account
row lock, removes the old digests, stores a new generation and digests, then
rotates the credential version and invalidates outstanding reset/pending-address
proof. An insertion/version-write failure preserves the entire old set, metadata
and credential version. The authorizing TOTP remains consumed because its
verification committed before the batch transaction. No plaintext batch is
returned unless commit succeeds; an ambiguous commit error is not evidence that
the old set survived.

`SQLRecoveryCodeBatch` is sensitive in-memory return data, with copied code arrays:

| Method | Meaning |
| --- | --- |
| `codes()` | Newly generated plaintext codes for private authenticated delivery |
| `version()` | New recovery-code generation used by `RecoveryCodeVerifier` |
| `factorVersion()` | Active TOTP factor ID, preserved across batch replacement |
| `credentialVersion()` | Updated account version for `CredentialSessions.rotate` |

This adapter gives each code set its own generation. The core verifier's opaque
version argument is bound to that generation, while set metadata also pins the
active TOTP factor. Replacing codes leaves the TOTP factor ID and consumed-counter
watermark intact, so externally protected key lookup and replay protection keep
working. Current users and other sessions must pass the new credential-version
check. Password/role changes, password reset and recovery-destination changes
preserve the current MFA/code set; successful code consumption does not rotate a
session or refund the proof if later work fails.

For backup-factor login, retain the verified password snapshot before reading
MFA and code-generation metadata. Require authoritative TOTP enrollment and a
nonempty `recoveryCodeVersion`; verify the submitted backup code, then rotate a
credential-bound session with the original verified password version:

```kinmokusei
const credential = verifyPassword(context, input)?; // application-owned
const factor = accounts.totpVersion(context.requestContext(), credential.subject())?;
const generation = accounts.recoveryCodeVersion(context.requestContext(), credential.subject())?;
if (factor == "" || generation == "") { return fail(authenticationRequired()); }
const recovery = createRecoveryCodeVerifier(accounts.recoveryCodeAdapter(context.requestContext()))?;
const proof = recovery.verify(credential.subject(), generation, input.RecoveryCode)?;
const session = credentialSessions.rotate(context, credential.subject(), credential.version())?;
```

The generation comes from the server, not the submitted body. Choose exactly one
MFA mechanism per login attempt. The existing generic failure, limiter and
password-verification policies still apply. Backup consumption does not need the
TOTP secret resolver; it still requires coherent active factor metadata and the
current password. Missing schema, corrupt metadata and backend errors propagate
rather than becoming password-only authentication.

`recoveryCodeVersion(context, subject)` returns the active generation or an empty
string for an existing account without an active set/enrollment. It remains the
same when the last code is spent; exhausted sets reject every submitted code.
Consumption locks the base account, checks its current factor and generation,
then deletes exactly one matching digest atomically. Concurrent workers admit one
use. Old generations, already-spent codes and a retired factor are refused.
A deleted/recreated account cannot inherit a former factor's code set; issuing
its own set removes those orphaned rows. Application account deletion still owns
retention cleanup of the companion tables.

There is no persistent plaintext readback or automatic mail delivery. Store/show
the returned codes only through the authenticated private channel. If response
or session delivery fails after commit, authenticate again with a fresh TOTP and
issue another set. The [SQL TOTP lifecycle](MFA.md#sql-totp-lifecycle) now provides
proof-based enable/replace/disable. Replacement and removal make old backup sets
ineligible through the active factor binding; completed setup IDs cannot be
reused to reactivate those sets. Retired rows remain for application-owned cleanup.
Optional [SQL mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations)
commits a changed event with batch replacement; audit failure preserves the old
set while leaving the authorizing TOTP spent. Turnkey self-service routes and
recipient/channel policy are still separate work. Optional [SQL event notifications](ACCOUNT_NOTIFICATIONS.md)
reserve delivery with batch/audit replacement and roll back on staging failure. The existing notes repository retains its own atomic audit behavior. See the
[real database fixture](examples/sql-account/README.md) for rollback, HTTP session
rebinding and independent-process single-use checks.

## Notes issuance and replacement

An enrolled, authenticated user sends `POST /session/mfa/recovery-codes` with
strict JSON `{"Password":"current-password","Code":"fresh-TOTP-code"}` and the
session's CSRF header. The subject always comes from the session. The operation
uses the sensitive-operation quota, checks the current password and a fresh TOTP,
and refuses a recovery code as proof for minting another batch. A recent session
alone is insufficient. It does not create enrollment for an account without MFA.

Within one SQLite transaction, the application compares the password hash and
factor version, advances the factor version, removes old recovery digests, and
inserts the new batch. The TOTP counter watermark is preserved, so version rotation
cannot make an accepted authenticator code reusable. An insertion failure rolls
back the factor version and old set. With optional [audit](SECURITY_AUDIT.md#atomic-account-mutations)
enabled, its mutation row is in that same transaction; an audit append error also
rolls back replacement. The TOTP used to authorize the attempt stays
consumed because its verification preceded the transaction.

After commit, ID/CSRF rotation rebinds the requesting session to the new credential
version. Other sessions and all older recovery codes are invalid at their next
check; already authorized in-flight work is not retroactively canceled. The
TOTP key and account password are unchanged. Migration 5 creates
`account_recovery_codes`, containing only subject, factor version and digest.

Success returns 200 with `codes` and `csrfToken`, and a replacement cookie.
The response is no-store. Show/store the codes through the authenticated private
channel and keep a backup separately from the authenticator; never put them in
logs, query strings, analytics or mail by default. There is no plaintext readback
endpoint. Repeating the POST with the consumed TOTP cannot redisplay the old batch.
A response lost after commit is not evidence that the old set survived. If cookie
preparation/delivery fails, authenticate again with the TOTP and issue a fresh set;
do not blindly retry the same proof.

Malformed/extra fields are 400, missing/invalid authentication or fresh proof
401, CSRF refusal 403, missing enrollment or a mutation conflict 409, and quota
refusal 429. Storage failures use the generic 500 handler. Key configuration is
still mandatory for the enrolled account: backup codes do not silently disable
TOTP when the server's configuration is missing or inconsistent.

## Using a code

HTML/JSON login, `POST /session/confirm`, and `POST /session/password` accept
`RecoveryCode` as an alternative to `Code`, alongside the current password.
Supplying both alternatives is refused. An unenrolled account cannot use a
recovery field to change its factor policy. All alternatives share the existing
IP/subject or sensitive-operation quotas. The HTML form never restores a submitted
secret after failure.

Each code works only once across logins, operations, database connections and
restarts. Password changes invalidate old sessions but leave remaining backup
codes bound to the same enrollment; the new password is still required. Reissuing
a batch invalidates the entire prior set. A recovery login can access authorized
resources and confirm again using another unused code, but cannot mint a batch
without a fresh TOTP. Factor replacement, device migration, enrollment UI,
security notifications and helpdesk recovery remain separate work. Optional
issuance auditing commits atomically with batch replacement. The optional [credential audit](SECURITY_AUDIT.md) records admitted
login/confirmation verification, including the backup-code alternative.
See [OWASP's MFA recovery guidance](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html#resetting-mfa)
and [SECURITY.md](SECURITY.md). These manually entered backup secrets are not
phishing-resistant.
