# Password policy and work admission

Kranbelk separates new-password validation from hashing and login. Applications
can compose a `PasswordPolicy` with `AccountRegistrar` and `PasswordChanger`,
and share a limited `PasswordHasher` across their authentication operations.
Both APIs work outside HTTP without a request/context parameter.

## New-password policy

```kinmokusei
const blocklist = createMemoryPasswordBlocklist(config.blockedPasswords)?;
const policy = createPasswordPolicy(defaultPasswordPolicyOptions(), blocklist)?;
// Pass policy.validate to createPasswordChanger; registration can adapt its
// (subject, password) callback to policy.validate(password).
policy.validate(input.NewPassword)?;
```

The default bounds are 15–1024 Unicode code points and at most 1024 bytes.
`PasswordPolicyOptions` selects `minLength`, `maxLength`, and `maxBytes`;
the bounds must satisfy `1 <= minLength <= maxLength <= maxBytes <= 1024`.
Counted code points are not grapheme clusters. Length and valid UTF-8 are checked
before invoking the blocklist. All bytes retain their meaning: no trimming,
case conversion, normalization, truncation, or character-class requirements.
Applications should allow at least 64 characters and avoid periodic password
changes without evidence of compromise. Policy changes do not modify old hashes.

`PasswordBlocklist.contains(password)` receives the complete proposed password
and returns `Result<boolean>`. True refuses the password. Invalid length/encoding
and a blocked password return `passwordRejected()`; errors contain no submitted
value. Callback failures retain their identity and prevent hashing/storage.
A missing callback is a configuration error. If no screening is wanted, supply
an explicitly empty memory blocklist; that only enforces length/encoding.

The memory adapter snapshots the supplied entries into a read-only lookup. It
accepts up to 100,000 valid, nonempty UTF-8 entries of at most 1024 bytes each,
with an 8 MiB total byte bound, including duplicates. Matching is exact and
case-sensitive, against the whole password. A listed word inside a longer
password is not by itself rejected. The list's contents, provenance, updates,
and deployment size belong to the application; Kranbelk supplies no curated or
exhaustive breached-password corpus.

Custom callbacks can use a private local database or another screening adapter.
They must support concurrent calls if the policy is shared. Never send raw
passwords to a remote service or log them; an external lookup needs a deliberately
designed privacy boundary, bounded timeout and failure policy. No network request
is made by the memory adapter or notes example. A screening outage fails closed
for new credentials; it does not prevent verification of existing passwords.

Wire validation at credential creation/change, before hashing and the final
account write. Login, dummy verification, and work-factor upgrades must continue
to verify the stored password without applying new-password rules. Existing
accounts with newly listed or shorter passwords are not silently locked out.
Applications may separately require an authenticated password change under their
account policy. A blocklist does not establish password uniqueness or protect
against phishing. See [NIST's password guidance](https://pages.nist.gov/800-63-4/sp800-63b.html#passwordver).

## Shared password work capacity

The [password reset broker](AUTHENTICATION.md#password-reset) accepts the same
policy callback and shared hasher. It verifies a reset proof before invoking
them, then checks expiry again after hashing. The store still must enforce expiry
and atomic proof consumption at its own write boundary. Public recovery delivery
and account-enumeration protections remain outside this broker.

```kinmokusei
const backend = createPBKDF2PasswordHasher()?;
const passwords = createLimitedPasswordHasher(backend, 4)?;
// Inject this same adapter into registration, login, changes and reauthentication.
```

`createLimitedPasswordHasher` accepts any complete `PasswordHasher` and a capacity
of 1–1024. All three callbacks (`hash`, `verify`, `needsRehash`) share the same
gate, including copies of the returned adapter. An admitted callback retains its
permit until the backend returns or unwinds a panic. The wrapper preserves
arguments, results, operational errors and panics. No mutex is held while calling
the backend. Independently created wrappers have independent capacities: create
one per intended resource budget and inject it, rather than creating one per
request or account. The backend must itself be concurrency-safe.

Admission is immediate. At capacity, `passwordWorkUnavailable()` is returned
without calling the backend, creating a worker, queueing, or waiting. A caller
must treat this as temporary overload, not incorrect credentials, and must not
write credentials or issue an authenticated cookie. For HTTP, use a generic 503
with `Retry-After` and `Cache-Control: no-store`. Keep admission behind bounded
input, authentication/CSRF where applicable, and IP/subject attempt quotas.
Do not automatically retry in a busy loop. If a multi-step operation already
consumed a TOTP or backup proof before later password work was refused, that
proof stays spent; obtain a fresh proof rather than refunding it.

This bounds simultaneous callbacks, not their duration, accumulated CPU time,
request bodies, the number of incoming HTTP connections, or an entire fleet.
The synchronous PBKDF2 primitive cannot interrupt a running derivation on HTTP
cancellation; its permit stays occupied until it actually finishes. Backend
callbacks must not launch untracked work that outlives their return. Tune capacity
and work factor for available CPU/memory. Keep the existing per-hash verification
cost ceiling and attempt quotas. This is an additional layer against distributed
CPU exhaustion, not a distributed quota store or a complete denial-of-service
defense. See [OWASP's work-factor discussion](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html#using-work-factors).

## Notes integration

The notes provider creates one PBKDF2 adapter behind a capacity of four and injects
it into its account repository. HTML/JSON login, unknown-account dummy work,
registration, confirmation, password change, recovery-code issuance, and
work-factor upgrades share it. Full capacity produces a generic 503 with a
one-second retry hint and no replacement cookie. A backend failure remains 500;
IP/subject admission refusal remains 429. Capacity recovers when admitted work
finishes, including after a backend error or panic.

New account seeds, registration and password changes use the common policy.
Optionally set `KRANBELK_NOTES_PASSWORD_BLOCKLIST` to an operator-controlled UTF-8
file with one complete candidate per line. LF and CRLF line endings are accepted;
empty lines are skipped. Spaces are significant, no comments/escapes are parsed,
and newline-containing candidates cannot be represented in this file format.
The file is read once at startup with an 8 MiB read bound and the memory adapter's
entry limits. There is no hot reload. An unreadable, malformed or oversized file
stops startup. With no file configured, only the length/encoding policy applies.

Existing seeded accounts are preserved without reapplying the new-password
policy. JSON/HTML login and conditional hash upgrades remain available even if
the current password appears in a later corpus. Policy refusal returns 422 for
registration/change; a screening backend failure uses the generic 500 handler
and leaves account credentials and session cookies unchanged. There is no hosted
breach service or automatic password reset. See [SECURITY.md](SECURITY.md) for
other implemented controls and remaining work.
