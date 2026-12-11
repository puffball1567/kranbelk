# Security model

Kranbelk provides composable controls and safer generated defaults. Applications
still own account policy, deployment boundaries, authorization rules, secrets,
and external services. Local regression tests are not an independent security
audit or a claim that every attack is prevented.

## Implemented controls

| Threat or boundary | Control and contract |
| --- | --- |
| Development inspector exposure | The optional [profiler HTTP handler](PROFILING.md#authenticated-loopback-http-inspector) requires explicit development enablement, a loopback socket peer and Host, and application authorization. It rejects foreign/ambiguous browser contexts, omits private request data, sends no-store and sandboxed CSP policies, and stops rendering after close. No route is installed automatically. |
| Inspector automatic updates | Opt-in [polling](PROFILING.md#automatic-updates) repeats the same authorization and network checks for every GET. One pending request, hidden-tab suspension and a five-second timeout bound each loop. Errors, redirects and unrecognized responses stop updates while preserving the last snapshot. A per-response nonce permits only the fixed script; default/offline reports remain script-free. |
| SQL trace disclosure | The [GORM adapter](ORM.md#sql-logging) discards SQL logs by default, including failed queries. Explicit application logging and returned driver errors remain application-owned; opt-in parameterized logging cannot remove secrets embedded in SQL literals or error text. |
| Public frontend files | [FrontendBundle](FRONTEND.md) snapshots public build output before serving, omits hidden/source-map entries, rejects nonregular public entries, and bounds file count and captured bytes. Request paths are validated against the snapshot; payload delivery does not read the source filesystem. Page routes and fallback selection remain explicit application choices. |
| Password guessing and spraying | [AuthenticationLimiter](RATE_LIMIT.md#authentication-attempts) checks IP and canonical-subject budgets before password work; HTML and JSON can share the same counters. Store failure stops authentication. The optional [SQLite quota store](RATE_LIMIT.md#shared-sqlite-store) preserves shared budgets across processes/restarts, hashes stored keys and rejects inconsistent shared settings. |
| Credential audit | [SecurityAuditor](SECURITY_AUDIT.md) appends bounded structured events with keyed identity/IP/correlation references. Opt-in notes auditing persists admitted login/confirmation outcomes and stops fresh cookie issuance on audit failure. Registration/password/role/recovery-set/reset-address mutations commit with their audit row or roll back on append error. |
| Shared SQL quota | The optional [SQL rate-limit adapter](RATE_LIMIT.md#shared-sql-store) uses a guard-row transaction for budget, expiry and capacity across SQLite/PostgreSQL/MySQL/MariaDB. Server transactions use READ COMMITTED; MySQL-family tables must be InnoDB. Clocks are sampled after locking, identities use HMAC references and key/capacity/policy drift fails closed. Separate tables/domains do not silently replace existing core SQLite quotas. Writers serialize globally; coherent clocks and a transactional write primary remain deployment requirements. |
| Password CPU exhaustion | A shared [limited password hasher](PASSWORD_SECURITY.md#shared-password-work-capacity) admits a bounded number of callbacks without a queue. Notes shares four slots across login, registration and sensitive operations, returning generic 503 on overload. |
| Shared SQL cache | The optional [SQL cache adapter](CACHE.md#shared-sql-cache) preserves binary namespace/key/value identity, a shared capacity, exact TTL boundaries and error propagation across four SQL backends. Mutations lock the settings row before time/cleanup/capacity checks; MySQL-family tables must be InnoDB. SQL parameters, independent migrations and configuration conflicts prevent accidental reinterpretation of existing SQLite cache data. Keys/values remain plaintext; tenant selection, authorization, synchronized clocks and database access controls belong to the application. |
| Shared Redis cache | The optional [Redis cache adapter](CACHE.md#shared-redis-cache) requires verified TLS by default and rejects URL query overrides. A private length-framed prefix isolates application/namespace/key tuples. A read-only Lua script bounds returned data, and version/expiry/size checks reject corrupt values. Authentication, ACL, transport and cancellation errors remain errors; writes are not automatically replayed. Redis owns eviction/persistence; applications own tenant selection, ACLs and clock synchronization. |
| Shared Redis quotas | The optional [Redis quota adapter](RATE_LIMIT.md#shared-redis-store) uses HMAC references, verified TLS, stable configuration, a non-expiring state hash and atomic bounded cleanup/capacity/counters. Redis server time and decimal nanosecond arithmetic avoid application-clock skew and floating-point rounding. Missing/corrupt state, eviction policy, OOM, ACL and transport failures return errors before protected work. A stable noeviction server policy, persistence/failover recovery and administrative access remain operator responsibilities. |
| New credential screening | [PasswordPolicy](PASSWORD_SECURITY.md#new-password-policy) validates UTF-8/code-point/byte bounds and screens the entire password. Callback errors prevent new hashing/storage; notes optionally loads an operator-supplied local blocklist at startup. |
| Credential storage | [PasswordHasher](AUTHENTICATION.md#password-hashing) and the optional PBKDF2-HMAC-SHA256 adapter provide random salts, bounded encoded costs, constant-time digest comparison, and conditional work-factor upgrades. |
| Account mutations | Registration inserts only if absent; password and role replacements compare expected state atomically. Role changes require an authorization callback. The concrete notes store rechecks the actor at the write. |
| Password reset proof | The optional [PasswordResetBroker](AUTHENTICATION.md#password-reset) generates 256-bit, expiring tokens and supplies only a subject/version/expiry-bound digest to storage. Its atomic adapter must compare current proof/version/expiry, rotate credentials and consume proof in one write. Core checks occur before hashing and again afterward. SQLite reference tests cover rollback, restart, concurrent single use and late expiry. Public HTTP/mail recovery, enumeration controls, maintenance and non-bound-session revocation remain application-owned. |
| Notes reset redemption | The optional [notes endpoint](examples/notes/README.md#redeem-a-password-reset-token) requires a session/CSRF proof and its own IP/subject quota. Its SQLite adapter checks version/expiry after taking a writer lock and commits proof consumption, password change and optional audit together. It issues no authentication cookie, keeps MFA/roles intact and rejects old bound sessions. Public issuance and verified private recovery delivery are not installed. |
| Reset browser form | The opt-in [HTML reset form](examples/notes/README.md#html-password-reset) shares that broker/quota, requires anonymous-session CSRF and password confirmation, rejects URL/duplicate/unknown fields, and renders no token/password/confirmation values. It stores no proof in flash, uses no-store/no-referrer and script-free CSP, and redirects to a secret-free informational page after commit. Browser autofill/history are client-owned. |
| Private reset mail | [PasswordResetMailer](AUTHENTICATION.md#private-reset-mail-delivery) resolves an application-confirmed destination, validates a fixed HTTPS URL, and puts proof only in the text body. No configured destination means no issuance. Cancellation/close are checked around lookup/issuance and transport context cannot outlive proof. Send failure is ambiguous and does not roll back proof. Recipients pin the observed reset version; stale lookup or writer CAS rejects issuance. The notes private adapter atomically rotates address bindings and revokes proof, including removal tombstones. Optional notes SMTP settings fail startup on invalid configuration, use system trust/STARTTLS, send nothing at boot and cancel private delivery on shutdown. Optional self-removal requires session/CSRF, fresh password/MFA and writer-time credential CAS; address mutations commit with audit when configured. RecoveryAddressBroker/Mailer and the notes private confirmation service keep pending candidates separate and require fresh password/MFA at both stages before atomic publication/audit. Opt-in enrollment JSON routes require login/CSRF, current password/MFA, configured STARTTLS and stable shared SQLite limits; account/destination/total send reservations precede pending proof. Budgets persist across restart and failures, while confirmation remains available. Optional script-free enrollment HTML shares the same quotas/store, rejects query/duplicate/mixed-stage fields, renders blank secret fields and uses fixed PRG URLs. Anonymous requests and address/completion notices have separate notes opt-ins and a bounded Outbox dispatcher; the core private mailer alone installs none of those public flows. |
| Anonymous reset requests | The opt-in [JSON request API](examples/notes/README.md#anonymous-reset-requests) returns empty202 without account/recipient lookup, hashing or SMTP. A bounded subject/time Outbox job is resolved privately by `recovery:work` under current confirmed-recipient/version checks and shared send budgets. Submission IP/global/subject quotas do not depend on account eligibility; subject refusal remains202. Jobs expire at10minutes and have one send attempt, retaining ambiguous proof/failed state without automatic reissue. Anonymous jobs stop at800 shared rows, reserving200 slots for address notices. This removes direct account-dependent HTTP work, not all network/storage timing differences. |
| Anonymous request HTML | The opt-in [request form](examples/notes/README.md#html-reset-requests) shares JSON submission quotas and asynchronous dispatch. It requires session/body CSRF and unique body-only username fields, never restores submitted identities, and redirects accepted/suppressed subjects to one fixed generic page. Receipt reload does no account lookup, enqueue or delivery. Views retain no-store/no-referrer/script-free CSP. Browser autofill/history are client-owned. |
| Reset-completion notices | The optional [completion hook](examples/notes/README.md#reset-completion-notices) stages a confirmed-recipient snapshot with password/proof/audit in one write; any staging/capacity/audit error restores all state. It sends no password/proof and makes no SMTP call inside the transaction. The independently pinned policy is enforced by updated reset adapters, including request-scoped instances. `recovery:work` retries informational delivery after commit, preserving the snapshot across address changes. Missing confirmed destination means no notice; at-least-once delivery can duplicate mail and cannot undo the reset. |
| Recovery proof cleanup | The notes [recovery:prune command](examples/notes/README.md#recovery-proof-cleanup) opens an existing current-schema file, checks history/target tables/indexes and removes only expired reset/address proof within combined row/batch budgets. Writer-lock time checks and exact selected-record predicates preserve concurrent live issuance; confirmed bindings/tombstones, accounts and audits remain. Each failed batch rolls back without undoing earlier commits. Scheduling and filesystem/operator authorization remain deployment-owned. |
| Session fixation and changed credentials | Login rotates ID/token; credential-bound sessions check the authoritative subject/version on authentication. Changing credentials invalidates old bindings at their next check. |
| MFA recovery codes | [RecoveryCodeVerifier](RECOVERY_CODES.md) consumes a subject/version-bound digest once. Notes requires password plus a backup code, and fresh password/TOTP to issue a new batch; rotation revokes old codes and sessions atomically. |
| Optional TOTP MFA | [TOTPVerifier](MFA.md) checks authenticator codes and atomically advances a per-factor counter. The notes example requires both factors for enrolled accounts before cookie issuance, confirmation, or password changes. |
| Sensitive-operation recency | [RecentAuthentication](AUTHENTICATION.md#recent-authentication) binds a short-lived verification grant to the current session, subject and credential version. Notes requires recent proof for role changes and all-session logout; confirmation rotates ID/CSRF without extending absolute expiry. |
| Account-wide logout | [SessionRevoker](SESSIONS.md#account-wide-session-revocation) uses the current credential-bound subject, revokes matching memory/SQL rows and clears the current cookie after success. Notes adds CSRF, recency and quotas. SQL uses binary identity comparison; other accounts/anonymous sessions are retained. This does not stop already-authenticated requests or future verified logins. |
| Cross-site requests | [CSRF](CSRF.md), explicit [CORS](HTTP_POLICY.md#cors), Secure/HttpOnly cookie defaults, and scoped authentication/authorization. Multipart token scanning has byte/part bounds, no pre-validation temporary files and a replay for normal upload validation. Keep universal body/file limits, including the header path. CORS is not an authentication or CSRF replacement. |
| Browser sender checks | Opt-in [origin protection](HTTP_POLICY.md#origin-and-fetch-metadata-protection) uses exact configured Origin/Referer senders and bounded Fetch Metadata checks for unsafe methods. Host/forwarding headers and unknown subdomains do not choose trust. It reads no body and complements credentials, permissions and CSRF tokens. |
| Request destination | Opt-in [allowed hosts](HTTP_POLICY.md#allowed-request-hosts) matches explicit canonical DNS/IP authorities and ports before routing, redirects and middleware. Forwarding headers cannot replace the destination. Refusals return fixed 400/no-store without reading bodies; native Gin serving bypasses this boundary. Host checks do not authenticate senders or validate TLS/SNI. |
| Untrusted input and output | Typed/staged input construction, strict JSON where selected, SQL parameters/identifier validation, and contextual HTML escaping. |
| CSP and inline scripts/styles | Opt-in [structured CSP](HTTP_POLICY.md#content-security-policy-and-nonces) captures directive sources, emits enforced/report-only headers and shares a cryptographic nonce per request. ViewSet binds explicitly supplied nonce data with normal escaping and no-store. Source selection, browser behavior and report collection remain application-owned. |
| HTML mail template data | `HTMLMailTemplate` uses named string placeholders and context-aware escaping with input/expansion/output bounds. Raw HTML values and template functions/loops are not exposed. Missing/invalid values and failed rendering produce no partial mail. HTML mail and existing ViewSet registration require patched stable Go runtimes; unsupported versions refuse execution. [Contract](NOTIFICATIONS.md#html-mail-templates). |
| Resource use | Server read/header/write/idle timeouts, configurable header/body limits, and bounded memory stores. Generated API/React backends limit request bodies to 1 MiB before handlers. |
| Shared cache capacity | Optional [SQLite cache](CACHE.md#shared-sqlite-cache) pins one capacity across workers, checks occupancy under a writer lock, bounds values to 64 KiB and uses parameterized keys. TTL overflow, incompatible settings and storage failures are errors. Capacity bounds rows, not database file size; keys/values are plaintext and tenant/authorization key selection belongs to the application. |
| Outbox ownership | [Explicit lease renewal](OUTBOX.md#explicit-lease-renewal) retains the owner token and attempt budget; expired/stale/non-leased jobs cannot renew. Claim/renew/completion read time after acquiring SQLite's writer lock, so a blocked expired owner cannot acknowledge or retry using stale time. External effects still require destination idempotency and cooperative cancellation. |
| Proxy impersonation | Forwarded-IP headers are ignored by default; trusted proxies must be configured explicitly. |
| Error and cache exposure | Generic default HTTP errors; authentication/CSRF/quota refusals avoid credential details. The private notes example uses `no-store` and restrictive response headers. |
| Development error pages | Optional [DevelopmentErrorPage](DEVELOPMENT.md#authenticated-development-error-pages) requires explicit development enablement, loopback peer/Host, HTML preference and developer authorization. It renders only bounded application-selected text and static route metadata with escaping and no-store/sandbox CSP. Missing authorization, description failures, JSON preference and close fall back to generic errors. Raw exceptions, stacks and request values are not automatically exposed. |
| Panic diagnostics | Native panic recovery runs with request/panic dumps disabled in both debug and release modes. Request-log route/status metadata remains available without emitting panic payloads, cookies, query tokens, or stack source. |
| Development request profiler | [Explicit development configuration](PROFILING.md) gates a bounded in-memory metadata ring; default and production settings retain no samples. It omits request IDs, raw URLs, bodies, headers and error messages, adds no diagnostic HTTP routes, and owns copied bounded strings. Environment labels, static route labels and any custom export remain application-owned. |
| Offline profiler reports | [HTML export](PROFILING.md#offline-html-report) requires an active development collector. Labels are escaped text, malformed UTF-8 is replaced, and the static document has no scripts, links or external resources. Meta CSP/referrer policy accompanies fixed metadata only. Reports/files are caller-owned snapshots; clear/close does not revoke existing exports, and any HTTP publication needs application-owned controls. |

Body limits in generated `app/providers.km` are an application setting: adjust
the 1 MiB policy for deliberate upload routes before registration. The body
limiter buffers within its bound; it is not a streaming upload mechanism.
Manual applications select their own limits and policies. Native escape hatches
retain the native library's behavior and can change these assumptions.

## Notes example defaults

The [SQLite notes example](examples/notes/README.md) applies a 16 KiB request-body
limit before decoding, a restrictive CSP for its script-free pages, nosniff,
frame denial, and `Cache-Control: no-store`. New passwords need at least 15
Unicode code points and no more than 1024 bytes. Existing shorter or newly
blocklisted credentials can still log in; no stored password is silently replaced. New-password policy
does not trim passwords, forbid Unicode/whitespace, or impose character-class
rules. Optional `KRANBELK_NOTES_PASSWORD_BLOCKLIST` selects a bounded local corpus
for new seeds, registration and changes; no configured file means length/encoding
checks only. There is no bundled breach corpus. See [OWASP's password guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#implement-proper-password-strength-controls).

HTML/JSON login shares an IP/subject limiter. Registration and sensitive
password/role changes have separate budgets. Sensitive changes use the actor's
authenticated subject; clients cannot choose a different actor in the body.
Role changes additionally require a verification within five minutes. Password
login marks that session as recent; `POST /session/confirm` verifies the current
password to renew the grant. Ordinary activity/renewal does not extend it and
confirmation on one login grants nothing to other logins. Accounts with the
operator-provisioned TOTP factor must also supply a fresh
authenticator code or pre-issued single-use backup code for login, confirmation
and password change. Backup codes cannot mint another batch. Issuance requires
fresh password/TOTP verification, returns plaintext once, and stores only hashes.
The recent grant does not itself encode a universal MFA-strength claim. Backend
failures prevent cookie issuance. See [MFA.md](MFA.md) for the factor policy and remaining lifecycle
work.
Session bootstrap through `GET /session` and `GET /web/login` shares a limit of
120 requests per minute per IP before issuing a cookie. The provider closes the
owned memory store; shared SQLite counters survive provider/database shutdown.

Optional `KRANBELK_NOTES_AUDIT_SECRET` enables persistent login/confirmation
verification and transactional account-mutation audit. Records contain keyed
references, not raw credentials, identities, addresses or request IDs. Audit append failure stops fresh cookie
issuance. A mutation audit append error rolls back that account change; existing
reads/logout remain available. Once records exist, missing key
configuration refuses startup. See [audit boundaries](SECURITY_AUDIT.md).

Cookies are Secure by default. Serve behind HTTPS termination; the example's
plain HTTP listener does not itself establish TLS. For local HTTP only, explicitly
set `KRANBELK_NOTES_INSECURE_HTTP=1`. Cookie policy is not inferred from forwarded
scheme headers. Public registration remains disabled unless explicitly enabled.

This example's default session store and memory quota store are process-local.
Restart resets them. Its default per-start random quota secret
is suitable for that lifetime. Optional `KRANBELK_NOTES_LIMIT_SECRET` selects
[shared SQLite limits](examples/notes/README.md#shared-authentication-limits) for
login, registration, sensitive operations and bootstrap. A stable protected master
key derives separate authentication/store keys. Startup pins/verifies settings
without spending quota; missing/changed keys on a shared database refuse startup,
and storage failures never fall back to memory.
Optional `KRANBELK_NOTES_SESSION_SECRET` selects shared SQL sessions, CSRF,
credential bindings, flash and stable recent-authentication signing keys.
Missing/changed keys stop shared-session startup; old ID replay, proof transfer,
logout and password-change revocation stay enforced across workers/restarts.
Memory/SQL worker rollout, key rotation and maintenance scheduling remain
application-owned. The [notes cleanup command](examples/notes/README.md#session-cleanup)
checks the existing key fingerprint and bounds expired-row deletions per pass
without bootstrapping the application. It does not enforce total storage capacity
or a query-duration budget. See [shared session configuration](examples/notes/README.md#shared-sessions-and-recent-authentication).
Applications must also tune quotas for
shared networks and choose whether temporary subject throttling meets their
availability needs. Changing only an IP header does not create a trusted peer.

## Application responsibilities

Configure HTTPS termination, proxy trust, secure secret distribution, database
privileges, and backup/recovery according to the deployment. Select a CSP that
matches the application's assets. Optional [HSTS](HTTP_POLICY.md#http-strict-transport-security)
advertises a browser HTTPS policy only for direct TLS or explicitly trusted TLS
terminators. Its peer list is separate from client-IP forwarding; untrusted or
ambiguous scheme headers are ignored. Generated apps keep it opt-in with
subdomains/preload disabled. TLS, certificates and HTTPS redirects belong to the deployment.
Keep dependencies and the Go/Kinmokusei toolchain updated and scan the versions
actually shipped. Restrict management endpoints through application policies;
do not accept role assignments or actor identities through generic account input.

Use request IDs and access-log status/route fields for operational correlation.
Do not add passwords, authorization headers, cookies, CSRF/recovery tokens, quota
secrets, or whole authentication bodies to logs. [Security event recording](SECURITY_AUDIT.md) and durable audit policy are separate
from ordinary access logging. Notes supplies an opt-in SQLite credential audit;
supported registration/password/role/recovery-set/reset-address writes share
their audit transaction. Monitoring, retention and other operation hooks remain application policy. Callback and
backend errors can contain application data; custom error/log adapters must
choose what to expose.

Default panic recovery deliberately does not print arbitrary panic values or
native request/stack dumps. A panic still produces the native recovery response,
and the access-log callback can record its safe route/status metadata. Broken
connections keep native abort behavior. Diagnostic integrations must redact at
their trust boundary; enabling a separate native recovery logger can reintroduce
sensitive output even in a development environment.

## SQL account storage

The optional [SQLAccountStore](AUTHENTICATION.md#shared-sql-account-store)
uses explicit schema ownership, exact identity/credential comparisons under
transaction locks, fresh versions and atomic proof invalidation on password/role
changes. Reset consumption checks expiry after locking and atomically changes
credentials with proof removal. InnoDB is required for MySQL-family writes.
The optional [recovery extension](AUTHENTICATION.md#sql-recovery-destinations)
CAS-confirms/removes destinations with credential/proof invalidation in the same
transaction. A stable account binding prevents an orphaned destination from being
inherited when its subject is deleted/recreated.
The account reference is an index, not encryption; private subject/password/role
columns and backups still require deployment controls. Operator-provisioned [SQL TOTP](MFA.md#shared-sql-account-totp-storage) stores
no shared secret and preserves consumed counters across configuration reloads.
[SQL recovery-code sets](RECOVERY_CODES.md#shared-sql-account-recovery-codes)
retain the TOTP ID/watermark, replace digest generations atomically and consume
backup proofs once across workers. A failed set replacement preserves the old set
without refunding its authorizing TOTP. The [SQL TOTP lifecycle](MFA.md#sql-totp-lifecycle)
binds pending metadata to current credentials, verifies candidate possession and
consumes setup atomically with factor/version/proof changes. Replacement/removal
require a fresh current TOTP and invalidate old sessions/backup sets. External
secret durability/cleanup, endpoint authorization, private provisioning delivery,
CSRF/quotas and recipient/channel policy remain application-owned. Optional
[SQL event notifications](ACCOUNT_NOTIFICATIONS.md) reserve only immutable keyed
event data with the account/audit transaction, enforce shared capacity and leased
ownership, and retain a stable ID for destination-side deduplication. Delivery
is at least once; no end-user destination is implicitly selected. Optional
[SQL mutation auditing](SECURITY_AUDIT.md#shared-sql-account-mutations) appends keyed
changed records in the account transaction; append failure rolls back the mutation
without refunding earlier factor proofs. The binding is request/job-local and
uses the actual changed subject; it does not authorize the actor.
It does not add public endpoints, silently seed privileged accounts or replace
the notes repository's existing atomic security operations.

## Dependency vulnerability checks

Run `sh scripts/check_dependencies.sh` with the supported patched Go toolchain
and Kinmokusei installed. The isolated build covers the CLI, generated API/HTML/
SQLite applications, the notes example and the portable SQL/Redis cache/quota, SQL outbox and SQL account examples.
It also builds the opt-in generated account-notice and portable-outbox workers, then scans these thirteen
binaries and the optional GORM module's source. Only the CLI
scaffolding commands run; the application binaries are built, then inspected
without starting their servers or workers. Builds use `CGO_ENABLED=0` on the
current Go toolchain and platform. GORM source inspection also uses that Pure Go
configuration; cgo-only Go paths and C code are outside this CI gate.

The runner installs pinned `govulncheck@v1.9.0` into a temporary directory and
queries the official [Go vulnerability database](https://vuln.go.dev).
`GOVULNCHECK` may name an existing scanner of that exact version. Text mode
preserves findings as a failing exit status; scanner/database failures, missing
targets and build failures also fail the check. All remaining scan targets run
after a finding. There is no advisory suppression list. Source checks use
`-mod=readonly`. The required CI `test` gate requires the `dependency-security`
job on full validation runs; release promotion retains its exact tested devel
HEAD requirement.

The framework's dependency floors are `golang.org/x/text@v0.44.0`,
`golang.org/x/net@v0.64.0` and `github.com/quic-go/quic-go@v0.59.1`.
The GORM module selects `golang.org/x/text@v0.41.0`.
Build applications with
Go 1.26.12+ on the 1.26 branch, or Go 1.27.5+ on newer supported branches.
These floors address the observed Unicode/HTTP findings, including
[Unicode normalization](https://pkg.go.dev/vuln/GO-2026-6629),
[HTTP/2](https://pkg.go.dev/vuln/GO-2026-6617),
[HTTP/3](https://pkg.go.dev/vuln/GO-2026-5676) and the
[standard HTTP server](https://pkg.go.dev/vuln/GO-2026-6859). Go 1.26.12 and
1.27.5 also include the December 2026 HTTP and MIME fixes
([Go release history](https://go.dev/doc/devel/release)).
The module language level remains independent of the security toolchain floor.
A locally configured `GOTOOLCHAIN` can select an older compiler even when a
newer executable is on PATH; select the intended patched toolchain explicitly
and check `go version` before building.

For an application's own release artifact or native Go module, run:

```sh
sh scripts/check_go_vulnerabilities.sh binary /path/to/application
sh scripts/check_go_vulnerabilities.sh source /path/to/go-module
```

These are point-in-time static checks against the available database.
[Govulncheck](https://pkg.go.dev/golang.org/x/vuln@v1.9.0/cmd/govulncheck)
source and binary analyses have different precision and cannot establish the
absence of vulnerabilities. Imported-package/module notices without reachable
symbols do not fail the gate; reflection and dynamic behavior can escape the
analysis. The matrix covers representative generated applications, not every
preset combination, application-owned code, JavaScript dependencies, operating
system packages, deployment configuration, or other target platforms. Scan and
retest each actual release artifact after updating its dependencies/toolchain.

## Next security work

The remaining priorities are explicit:

- Passkeys, turnkey TOTP enrollment/replacement routes, helpdesk/password recovery
  and explicit authentication-strength policies. SQL proof-based lifecycle
  primitives and optional operator-provisioned notes MFA are implemented; TOTP
  is not phishing-resistant.
- Aggregated abuse/authorization events, retention, tamper detection and alerting.
  The [SQLite outbox](OUTBOX.md) supplies durable notification-job staging and
  leased retry primitives; notes alert recipients/workers are not yet wired.
  Structured events, opt-in SQLite login/confirmation records and atomic audits
  for registration/password/role/recovery-set changes are implemented.
- Curated blocklist deployment/update policy and any privacy-preserving remote
  breach adapter. The local screening contract is implemented; password length
  alone and an empty or incomplete corpus are insufficient.
- Expiring, single-use recovery grants with atomic consume/change and session
  revocation, without automatic login or account-enumerating replies.
- Additional shared-quota backends, fleet-wide password-work budgets, and continued
  adversarial tests for distributed abuse and backend outages. The implemented
  shared-hasher bound limits simultaneous callbacks within one process.

Throttling is one layer, not MFA or comprehensive credential-stuffing protection;
see [OWASP's credential-stuffing guidance](https://cheatsheetseries.owasp.org/cheatsheets/Credential_Stuffing_Prevention_Cheat_Sheet.html).

## Reporting

Do not put credentials, private user data, or working exploit details into a
public issue. Use the repository host's private vulnerability-reporting channel
when available, and include affected versions, a minimal reproduction, and the
observed impact. No separate security contact or response-time guarantee is
declared here.

The optional [SQL job outbox](OUTBOX.md#portable-sql-job-outbox) binds payload
values as parameters, bounds stored payloads/capacity, checks owner deadlines
after guard locking, and fences failure replay/disposal by generation. Business
changes, jobs and occupancy roll back together when staging errors propagate.
Only InnoDB tables are accepted on MySQL-family servers. Producers and failed-job
administration require application authorization; payload encryption, retention,
clock synchronization and destination idempotency remain application concerns.

Portable Outbox CLI disposal requires a version 2 entrypoint and exact failed
generation references. Argument validation precedes compilation, inherited
administration flags are reset, and generated input validation precedes database
startup. Schema output does not open the database. These checks protect command
semantics; application source and operator access remain trusted.

[Automatic SQL Outbox renewal](OUTBOX.md#automatic-sql-lease-renewal) is opt-in.
An independent deadline guard cancels work if a blocked renewal exceeds its known
lease; renewal failures and lost ownership never become successful delivery or
immediate retry. A bounded job context also limits acknowledgment/retry.
Cooperative cancellation, synchronized clocks and destination idempotency remain
required; a canceled callback is not forcibly terminated by the library.

[Outbox CLI heartbeat options](OUTBOX.md#heartbeat-options-for-the-cli) require an
explicit flag and a compatible entrypoint. General input checks precede build;
lease-relative interval checks precede DB startup. Work and administration reset
inherited heartbeat/timeout settings. Caller-owned shutdown cancellation is
normalized without dropping an independent delivery or renewal error.

[SQL Outbox drain](OUTBOX.md#draining-an-active-sql-delivery-on-shutdown) is an
explicit option requiring heartbeat and a compatible entrypoint in the CLI.
Only accepted delivery is detached from caller cancellation/deadlines; claim
remains cancelable. Per-job timeout and lease ownership/expiry guards continue
to cancel delivery. CLI stop grace and a second signal retain forced termination.
Inherited environment cannot enable drain through the CLI. Applications should
set the grace deliberately and keep destination operations idempotent; drain
cannot guarantee completion after process termination or acknowledgment loss.

[Outbox batch controls](OUTBOX.md#bounded-batches-with-the-cli) validate bounded,
canonical job counts and mode compatibility before compilation and require an
explicit worker capability marker. Generated work preflight rejects malformed
batch environment values before database startup. Work/schema/admin commands
reset inherited batch controls. Only acknowledged deliveries count toward the
limit; handler/acknowledgment errors remain failures, and empty-poll exit leaves
ineligible jobs stored for existing recovery/administration flows.

[Optional calendar scheduling](CRON.md) bounds task names, expressions and
registry size, rejects control characters/descriptors/inline time-zone overrides,
and requires an explicit available IANA zone or UTC. It never evaluates shell
commands or starts a worker on import. Registration closes at execution start;
per-task state prevents overlapping invocations within one instance. Callback
execution occurs outside scheduler locks and cleanup clears running state after
panic. Cancellation remains cooperative; replicas require application-owned
leader coordination. The parser is optional and its executable is covered by
the reachable-symbol dependency gate.

[Scheduler generation](CRON.md#application-entrypoint) validates the selected
backend and explicit cron zone before writing; source strings are quoted and
existing entrypoints require explicit force to replace. Dependency installation
remains explicit. The cron worker validates action/once input before application
configuration; list mode only snapshots registered metadata, including due tasks.
The CLI resets inherited work/list flags, preserves independent handler failure
on shutdown and retains forced termination for non-cooperative callbacks.
The generated cron worker is included in the reachable-symbol dependency gate.

[Shared Redis leases](REDIS_LEASES.md) use private random owner tokens, bounded
names/durations/I/O and conditional renewal/release with noeviction checks.
An independent conservative deadline cancels work on uncertain ownership; work
and renewal are joined before release. TLS/authentication use the existing shared
transport. This coordinates one Redis authority and cooperative callbacks; it
is not a quorum/fencing guarantee. Failover, pause and irreversible side effects
require the resource-level idempotency/fencing assumptions in the lease contract.

[Generated leased schedulers](REDIS_LEASES.md#generated-scheduler-workers) validate
work modes, names, transport and duration configuration before task registration.
Busy workers do not register tasks; they wait cancelably or skip a one-shot run.
Listing registers only metadata without opening Redis. Independent work failure
is retained on shutdown, and forced termination leaves expiry-based recovery.
The generator protects existing source unless force is explicit and leaves
dependency/Go-version changes to the application.

[Generated Entity read queries](ORM.md#filters-ordering-and-result-methods) resolve
only generated scalar/metadata properties or their schema columns, quote columns
and ordering through structured clauses, and bind scalar values separately.
Operators, field/type shapes, predicate/parameter counts and payload sizes are
bounded before SQL. Source snapshots preserve text/nullability boundaries and
reject object/NULL comparisons; dedicated methods express SQL NULL. Immutable
plans retain no ORM session or transaction and use the live scope at execution.
Existing SQL failure/rollback and silent logger policies remain in force.

[OR/grouped conditions](ORM.md#or-and-grouped-conditions) retain complete
expression boundaries. ID lookup ANDs its identifier around all user conditions;
already attached ORM WHERE expressions are grouped before combining them.
Boolean trees are copied for filtered and unfiltered reads to avoid GORM's
WHERE-node reordering changing shared scopes. Dedicated group callbacks receive
no query terminals. Empty/null/invalid groups fail instead of removing a
restriction, and nested/reused groups share root depth/node/parameter budgets.

[Related-row predicates](ORM.md#related-row-existence-filters) resolve declared
association references and scalar columns from schema metadata, quote identifiers
and bind values in correlated EXISTS expressions. Many-to-many predicates check
both join-table keys and correlate the target through the matching link. Separate internal
aliases preserve root/self-reference correlation. Related callbacks retain no
session and share root budgets; unsupported target/join query clauses and relation
metadata fail before SQL. These filters preserve root row counts/paging and the
existing execution scope, while related-row authorization remains application-owned.

[Many-to-many writes](ORM.md#many-to-many-link-updates) verify the owner under
its explicit Repository WHERE constraints and bound primary key. Association
metadata supplies quoted table and column identifiers, and target IDs are bound
and capped. A database write failure rolls back standalone changes or marks the
active Kranbelk transaction rollback-only. Applications authorize both endpoints.

[Explicit association joins](ORM.md#explicit-association-joins) accept only declared
belongs-to paths referencing a single target primary key. Joined qualifiers
require an explicit join and resolve readable schema fields; raw ON/SQL fragments
are not accepted. Quoted private aliases are shared with the EXISTS allocator
to avoid self/root shadowing. Only root columns are selected, preventing related
ID/name collisions from changing the Entity later passed to save. Join paths
share the node budget and have independent path/hop bounds. Unsupported native
query shapes and implicit target scopes fail rather than being overwritten or
omitted; related-row authorization remains application-owned.

[Entity cursor pagination](ORM.md#cursor-pagination) bounds its page size and
strictly decodes fixed-size versioned tokens before SQL. Entity identity and
primary-key direction must match; the uint64 position is bound separately.
The seek guard shares capacity limits and is ANDed outside user/ORM OR trees,
so a cursor cannot broaden those restrictions. Plans capture no execution
session and retain current cancellation/transaction behavior. Unsupported
order/projection/native query shapes fail rather than being silently replaced.
Tokens are unsigned traversal positions and must not be used as authorization;
apply tenant/authorization conditions on every page as with ordinary queries.

[Named projections](ORM.md#named-projections) select only the declared root
and explicitly joined scalar columns via quoted schema identifiers. Joined
types are checked against schema metadata, and fixed SQL aliases keep root and
target fields separate. They return DTOs with dedicated fields,
preserve normal query restrictions, and disable Entity hooks and preloads on
the partial storage rows. Native query-shape overrides and deferred scopes
fail validation.

[Entity column counts](ORM.md#column-counts) resolve count fields through the
same scalar allowlist and explicit join scopes as reads. COUNT/DISTINCT are
fixed structured expressions; values cannot supply column names or SQL.
Scalar results are separated from Entity restoration, and existing WHERE/OR
restrictions are retained. Invalid unused order fields and with paths still
fail validation. Native projection/join/preload/group/paging overrides are
rejected, while authorization predicates and the live execution scope remain
application-owned as for other queries.

[Grouped text counts](ORM.md#grouped-text-counts) validate fields and query shapes
before SQL, quote grouping/order identifiers and bind filter values. Group limits
bound returned rows; NULL and empty keys remain distinct, and invalid UTF-8 or
keys above 16 KiB fail without replacement/truncation. The public typed projection
is separated from storage/Entity models. Explicit result aliases remain stable
under custom naming strategies. Authorization/tenant predicates and execution
context remain application-owned and apply before aggregation.

Grouped `havingCount` comparisons bind nonnegative counts and allow only fixed
comparison operators. They share root node/parameter budgets. `orderByCount`
accepts only asc/desc, and stable key ordering breaks equal-count ties. These
options are rejected by non-group terminals and condition callbacks; they cannot
silently remove a restriction when a query is reused for another result shape.

OR HAVING alternatives retain SQL AND-before-OR precedence within the grouped
condition only. They cannot widen row WHERE/tenant predicates. Immutable plans
copy HAVING slices, and each execution builds its own boolean-expression tree.

[Signed integer aggregates](ORM.md#signed-integer-aggregates) allow only the fixed
sum/min/max operations and signed integer schema fields. Identifiers are quoted,
WHERE values remain bound and unsupported result types/query shapes fail before
SQL. Results scan into int64 without floating-point conversion; arithmetic/scan
overflow remains an error. Scalar projections never restore partial Entities and
retain request/job context, transaction and existing authorization predicates.
