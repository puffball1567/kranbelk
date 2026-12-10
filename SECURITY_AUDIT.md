# Security audit events

`SecurityAuditor` creates structured events and synchronously appends them through
an application-owned `SecurityEventStore`. It is separate from HTTP access logs
and the general event dispatcher. It accepts no request bodies, arbitrary
metadata, free-text messages, exceptions, credentials, cookies, or token fields.

```kinmokusei
const audit = createSecurityAuditor(SecurityEventStore {
  append: (event: SecurityEvent): Result<void> => {
    return auditRepository.append(event);
  },
}, config.auditKey)?;

audit.record(SecurityAction.LOGIN, SecurityOutcome.DENIED, SecurityEventContext {
  actor: "", subject: input.Username, source: trustedPeerIP, correlation: requestID,
})?;
```

Ordinary `record` calls take no Go/HTTP Context. The store callback captures its
repository, cancellation context, or SQL transaction. Use one stable key and a
concurrency-safe store/clock for a shared auditor. The factory requires an append
callback and a 32–1024 byte secret. Generate a high-entropy key with operating
system cryptographic randomness, keep it out of source/logs, and distribute it
through protected configuration. Length alone does not establish key entropy.

`createSecurityAuditorWithClock` explicitly accepts `TimeSource | null` for
Result-based rejection. Missing append callbacks or clocks and invalid secret
lengths fail during construction, before the clock is sampled or an event is
appended. Construction itself does not read the clock. Unsupported actions,
outcomes and malformed source IPs also fail before timestamp sampling or append.
A later valid record samples once and appends one structured event; existing
UTC/HMAC/domain separation, bounds and backend-error propagation still apply.

## Record and trust boundaries

Each immutable `SecurityEvent` exposes `id()`, `at()`, `action()`, `outcome()`,
`actor()`, `subject()`, `source()`, `correlation()`, and `keyID()`. The ID is freshly
random. Timestamps come from the server clock and are converted to UTC;
pre-epoch/year-10000 values are rejected. `createSecurityAuditorWithClock` accepts
a trusted clock for integration/tests, not a client-selected timestamp.

Actions are explicit `SecurityAction` values: `LOGIN`, `CONFIRMATION`,
`REGISTRATION`, `PASSWORD_CHANGE`, `ROLE_CHANGE`, `MFA_RECOVERY_ISSUE`, `LOGOUT`,
`RESET_ADDRESS_CHANGE`, `RESET_ADDRESS_REMOVE`, `PASSWORD_RESET`, `MFA_ENABLE`,
`MFA_REPLACE` and `MFA_DISABLE`. These serialize as `reset_address_change`,
`reset_address_remove`, `password_reset`, `mfa_enable`, `mfa_replace` and
`mfa_disable`; stores with action constraints must allow an action before using it.
Outcomes are `SecurityOutcome.VERIFIED`, `DENIED`, `UNAVAILABLE`, `CHANGED`, or
`CONFLICT`. Unsupported native enum values fail before append. Applications
choose truthful combinations at the corresponding operation boundary. A
`VERIFIED` event means credential proof was checked; it does not establish
cookie delivery, a completed login, or a committed account mutation.

Actor and subject are transformed into domain-separated HMAC-SHA256 references.
The same identity has the same reference in either field under the same key.
An empty identity remains an empty reference (for example, an anonymous actor).
Identities must be valid UTF-8, at most 512 bytes and without surrounding
whitespace; nonempty invalid input maps to a fixed keyed invalid-identity marker
instead of hashing arbitrarily large input or copying it into the record.
Distinct invalid identities intentionally share that marker. This does not
authenticate or authorize the input; choose the actor from trusted authenticated
state, and distinguish a submitted target identity from a verified actor.

`source` is an optional IP address without a port or zone, limited to 64 bytes.
Nonempty invalid source data is an error. IPv4 and IPv4-mapped IPv6 addresses are
canonicalized before deriving the source reference. Use the server's configured
proxy-trust policy, never a raw forwarding header. `correlation` is an optional,
separately keyed reference to a request/job ID, limited to 128 UTF-8 bytes with no
surrounding whitespace; invalid nonempty data uses a fixed domain marker. A
correlation ID must not be an authentication token. No raw identities, addresses,
or correlation IDs are retained by the event.

`keyID()` is a domain-separated keyed fingerprint. It identifies which key was
used, without storing that key. Different keys separate every reference domain.
Keep a stable key across processes/restarts when correlation is required; key
rotation deliberately changes aliases and key ID. There is no automatic migration
or correlation across keys. These are pseudonymous records, not anonymous data
or encryption. Protect access, transport, backups, retention and the key itself.
An authorized operator with the key can derive references for known identities.

## Storage and failure contract

The append callback receives only the bounded immutable record. It owns storage,
transactions, deadlines, capacity and commit outcomes. Errors preserve their
identity and are never interpreted as successful recording. There is no
background queue, automatic retry, delivery notification or implicit network
transport. An ambiguous append error is not proof that no row committed; a new
call creates a new event ID. Store adapters must enforce their own durability
and any desired idempotency.

For atomic mutation auditing, bind the store callback to the same transaction as
the account write and record the mutation within that transaction. A generic
after-commit listener cannot make the mutation and audit row atomic. External
alerts need their own reliable delivery/outbox policy. [SQLiteJobOutbox](OUTBOX.md)
can stage a job in this same transaction; the notes example has not yet wired
alert recipients or workers. The API does not install
automatic account hooks, a tamper-evident ledger, retention jobs, or an audit
reader route. Application policies must control how recording failure affects
each operation; do not infer a completed action solely from an attempted event.

## Shared SQL account mutations

The optional SQL account adapter can append successful account changes through
`SecurityAuditor` in the account's own transaction, across SQLite, PostgreSQL,
MySQL and MariaDB. Apply `sqlAccountAuditSchema(backend)` through an explicit
migration after the base schema. It creates `kranbelk_sql_account_audit`; factories
and `withAudit` do not install DDL. MySQL-family audit storage must use InnoDB.

Bind trusted actor/request metadata in a request-scoped service factory:

```kinmokusei
import { SQLAccountAuditContext }
  from "github.com/puffball1567/kranbelk/adapters/sql-account";

const requestAccounts = accounts.withAudit(config.auditKey, SQLAccountAuditContext {
  actor: authenticatedSubject,
  source: trustedPeerIP,
  correlation: serverRequestID,
})?;
// Pass the usual adapters to the existing high-level services:
const passwordStore = requestAccounts.passwordChangeAdapter(requestContext);
const resetStore = requestAccounts.passwordResetAdapter(requestContext);
// TOTP enable/replace/disable use requestAccounts directly.
```

`withAudit` returns a separate store sharing the database, dialect and clock.
It does not mutate the root store or another request's binding. Use it for each
request/job that requires auditing, including any time-controlled store copies.
The key must be a protected, high-entropy 32–1024 byte secret, stable across
workers when correlation is required. Actor may be empty for an anonymous reset
or registration; otherwise it must be a valid account identity. Source must be
empty or an IP address without a port/zone; correlation must be empty or a bounded
128-byte identifier. Invalid context is rejected before a bound store is returned.
Select actor from authenticated state and source from configured proxy trust;
never copy them from a mutation body. The actual mutation fixes the subject.
This binding records attribution; it does not authorize the actor.

| Operation that actually changes state | Audit action |
| --- | --- |
| Registration | `registration` |
| Password replacement, including a conditional hash upgrade | `password_change` |
| Role replacement | `role_change` |
| Reset-token redemption | `password_reset` |
| Recovery-address confirmation/removal | `reset_address_change` / `reset_address_remove` |
| Recovery-code batch issue/replacement | `mfa_recovery_issue` |
| Initial operator provisioning or proof-based TOTP enable | `mfa_enable` |
| TOTP replacement/removal | `mfa_replace` / `mfa_disable` |

Every row has outcome `changed`, a random event ID, UTC millisecond timestamp,
action and the auditor's keyed actor/subject/source/correlation references and
key ID. It has no password/hash, TOTP key/code, recovery code/digest, token,
email address or credential/factor version. A missing audit table, append error,
invalid clock, cancellation or nontransactional audit table fails the mutation;
account data, credential version, proofs, factor/pending state and audit row
roll back together. Earlier independently consumed TOTP proofs remain spent.
Return values, including recovery-code batches, are delivered only after commit.
Commit ambiguity still requires reconciliation rather than assuming no write.

Duplicate registration, stale CAS, rejected/failed mutations and idempotent TOTP
configuration do not produce changed rows. Reads, login/proof consumption,
pending setup/reset/address-proof issuance and cookie delivery are outside this
mutation log. In particular, `changed` does not prove that a session or response
was delivered. Record authentication failures separately under application
admission/work limits. An unbound root store deliberately preserves existing
unaudited behavior; route/service wiring must consistently select the bound store
when audit is required. No request metadata is implicitly read from globals.

This extension supplies atomic mutation auditing, not a user-facing audit reader,
retention policy or tamper-evident ledger. An optional [SQL notification Outbox](ACCOUNT_NOTIFICATIONS.md)
can reserve delivery of the same immutable event in this transaction. Access/retention,
recipient/channel policy and external delivery remain application-owned. The mutations still own their
transactions; they cannot yet join an application's audit/business transaction.
The notes example keeps its existing repository and audit schema unchanged.
The [SQL account fixture](examples/sql-account/README.md) checks audit outages,
actor isolation and one-event-per-change behavior across independent processes.

## Notes integration

Set `KRANBELK_NOTES_AUDIT_SECRET` in protected configuration to enable audit
storage in the SQLite notes example. Migration 6 creates `security_audit_events`
without changing earlier migrations or existing account data. Migrations 20–23
extend its action constraint by copying existing event fields into a replacement
table within the same migration transaction. Historical migration statements and
event IDs/timestamps/references remain unchanged; a failed upgrade restores the
old table, rows and migration history. Rows have only
the event's ID, timestamp, action/outcome, four reference fields and key ID;
they have no foreign key to account existence. Unknown-account attempts can be
recorded without creating an account. The table persists across connections
and restarts. No HTTP read, modify, delete, or key-disclosure endpoint is added.

The current integration records admitted credential verification for HTML/JSON
login and `POST /session/confirm`:

- A checked password and any required MFA proof produce `verified` before
  session/recent-grant rotation. The verified subject is also the actor.
- Wrong password, missing/invalid factor or spent code produce `denied`. Login
  has no verified actor; confirmation keeps its authenticated session actor.
- Operational credential failures produce `unavailable`, without copying the
  exception or revealing which factor failed.

Bounded parsing, session/CSRF checks, and IP/subject quotas remain ahead of this
recording. Rejected bodies, CSRF failures, unauthenticated confirmations and
quota-denied attempts do not append rows. Their HTTP statuses remain available
to access logging. This avoids making an already-throttled request write another
audit row. Aggregated abuse/authorization events remain separate work. Notes
generates server-selected request IDs, returns `X-Request-ID`, and records a
keyed correlation reference instead of trusting a client-supplied ID.

With audit enabled, append failure returns a generic 500 before fresh login or
confirmation cookie issuance; HTML does not redirect as if login succeeded.
The previous anonymous/authenticated session and recent grant are not rotated.
An earlier TOTP/recovery consumption or conditional password-hash upgrade may
already have committed. Those effects are not refunded or rolled back by a
later audit failure. A verified audit row can also survive a later session
rotation/cancellation failure; it still means verification, not cookie delivery.
Existing authenticated reads and logout do not require an audit write.

### Atomic account mutations

With audit enabled, the following notes repository writes append a `changed`
event through a store bound to the **same SQL transaction** as the account write.
The existing `AccountRegistrar`, `PasswordChanger` and `AccountRoleChanger` use
that transaction inside their insert/replace callbacks. Ordinary service calls
still do not require callers to manage a transaction or pass an auditor.

| Action | Atomic write | Actor and subject |
| --- | --- | --- |
| `registration` | Insert the new reader account and audit row | Anonymous actor, submitted new subject |
| `password_change` | Compare/replace the expected hash and factor version, and append the row | Verified current subject in both fields |
| `password_change` from reset redemption | Consume the matching unexpired reset proof, replace the password and append the row in one transaction | Empty actor; target subject is keyed. A reset proof does not establish a logged-in actor |
| `reset_address_change` | Save a separately confirmed destination, rotate its binding, delete reset proof and append the row | Empty actor for trusted private provisioning; keyed target subject |
| `reset_address_remove` | Save an empty-address tombstone, rotate its binding, delete reset proof and append the row | Freshly verified self for the protected removal API; empty actor for trusted private removal |
| `role_change` | Compare role/revision, recheck the administrator at the write, advance revision, append the row | Authenticated administrator and target subject |
| `mfa_recovery_issue` | Replace the recovery set/factor version and append the row | Freshly verified current subject in both fields |

An audit append error before commit rolls back the account write, versions and
any new recovery digests. No logout or replacement cookie is attempted. Old
credential-bound sessions and recovery sets remain valid against that unchanged
state. A domain write error leaves no false `changed` row. Stale compare-and-swap
or actor-revocation failures do not append a successful change. Setting a role to
its existing value still advances its revision and is an actual persisted change.

Duplicate registration records `registration/conflict` without replacing existing
credentials. Both new and duplicate registrations require the audit write. Their
normal HTTP response remains the same empty 204; if the audit store fails, both
return generic 500. This avoids exposing account existence through different
responses specifically during an audit outage. Rejected policy/input, denied
permissions, quota refusal, and stale password/role comparisons do not append
these mutation events; aggregated failure events remain separate work.

HTTP mutation handlers capture peer/request-ID origin in a new repository via
`withAuditOrigin`, not shared mutable fields on the application repository.
Actor/target still come from verified operation state, not origin metadata or
request-selected actor fields. Trusted non-HTTP repository calls can omit origin;
then source/correlation references are empty. No raw passwords, hashes, role
values, recovery addresses, reset tokens, factor versions, recovery codes or
request bodies are added to the audit
schema. These events identify the operation and subjects; they are not snapshots
from which account state can be reconstructed.

Successful mutation events mean the database write committed with its audit row,
not that the later HTTP response/cookie was delivered. Cookie cleanup/rotation
and network delivery happen afterward and cannot roll the database back. A
commit error can also have an ambiguous outcome: never assume every HTTP500
means neither row persisted, and do not blindly retry credential proofs. TOTP or
backup-code consumption, and a conditional hash upgrade used to authenticate a
recovery-code issuance or reset-address removal, can precede the mutation
transaction and stay committed
when that later mutation rolls back. Accepted TOTP counters are not refunded.

Bootstrap account seeds, startup factor provisioning, automatic login hash
upgrades and arbitrary/native SQL writes are outside these mutation hooks.
The reset-address extension additionally uses migrations 20–23 as described
above. Direct SQL and trusted provisioning without audit configuration do not
acquire automatic auditing outside the supported repository methods.

An invalid configured key refuses startup. With no key and no history, auditing
is disabled. Once rows exist, missing key configuration refuses startup instead
of silently disabling audit. Explicit rotation to a different valid key is
supported, with the alias changes described above. There is no automated
retention/deletion policy, shared log-capacity quota, dashboard, tamper detection,
notification, or automatic audit coverage for arbitrary application writes yet.
Provision storage and monitor failures/growth according to deployment policy.

These boundaries follow [OWASP's security logging guidance](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html).
See [SECURITY.md](SECURITY.md) for other implemented controls and remaining work.

### Reset-address authorization

The optional notes `DELETE /session/password-reset/address` route derives the
subject from a credential-bound session and requires CSRF, shared sensitive
operation quotas and freshly checked password/MFA proof. It accepts no target
username or replacement address. An existing recent-authentication grant does
not replace this operation's fresh proof. Before writing, the transaction holds
the SQLite writer lock and compares the verified password/MFA version to current
state; a concurrent credential/factor change refuses removal. A successful
`reset_address_remove/changed` event identifies the verified actor and subject
using equal keyed references and captures trusted peer/request-ID references.

An audit append error rolls back the address, binding and reset-proof deletion;
it returns a generic HTTP500 without a success cookie. TOTP/backup-code consumption
used for authorization is earlier and stays consumed. Wrong proofs, rejected
bodies/CSRF, quota refusal and stale authorization append no mutation event.
The private [ownership-confirmation service](examples/notes/README.md#confirm-a-new-recovery-address)
requires current password/MFA at issuance and confirmation. Successful publication
uses `reset_address_change/changed` with the verified subject in both actor fields;
candidate/binding publication, pending-proof consumption, reset-proof revocation
and audit share one writer transaction. Merely issuing or delivering pending
proof does not append a successful mutation event. Pending tokens and raw candidate
addresses never enter an audit event.

Private `setConfirmedResetAddress` / `removeResetAddress` also append transactionally
when auditing is configured, with no invented authenticated actor. Those methods
remain trusted provisioning operations: they do not verify mailbox ownership or
authorize their caller. See [removal API](examples/notes/README.md#remove-your-reset-address).
