# Shared SQL account storage

This executable fixture exercises the optional
[SQL account store](../../AUTHENTICATION.md#shared-sql-account-store) across
SQLite, PostgreSQL, MySQL and MariaDB. It connects the existing registration,
password-change, role-change, password-reset and credential-session services.
The same fixture also upgrades an existing base installation through the optional
[recovery destination migration](../../AUTHENTICATION.md#sql-recovery-destinations)
and independent [operator-provisioned TOTP migration](../../MFA.md#shared-sql-account-totp-storage).
The optional [MFA recovery-code storage](../../RECOVERY_CODES.md#shared-sql-account-recovery-codes)
is installed after TOTP. An independent
[pending-setup migration](../../MFA.md#sql-totp-lifecycle) exercises proof-based
enrollment, replacement and removal. It is a test harness, not a production HTTP application
or authentication kit.

```sh
sh scripts/test_sql_account.sh
KRANBELK_RACE=1 sh scripts/test_sql_account.sh
```

For a server backend, set `KRANBELK_SQL_DSN` to a disposable local database named
`kranbelk_test`, then run one of:

```sh
sh scripts/test_sql_account.sh postgres
sh scripts/test_sql_account.sh mysql
sh scripts/test_sql_account.sh mariadb
```

The [server fixtures](../sql-backends/compose.yaml) supply suitable disposable
databases. The harness creates its dedicated `kranbelk_sql_accounts` table
without `IF NOT EXISTS`; an existing table causes refusal and is not removed.
PostgreSQL fixtures require an exact `/kranbelk_test?sslmode=disable` URL path/query;
MySQL-family fixtures parse the DSN and require the exact `kranbelk_test` database.
Normal cleanup drops only this run's base/recovery/TOTP/recovery-code/pending-setup/audit/notification tables. Abrupt failure may require explicit
cleanup of this private fixture. Do not point the harness at production data.
`sh scripts/test_sql_account.sh postgres check` only checks source/dependencies
without connecting to a database. Builds use isolated temporary projects.

The same suite checks missing schema/accounts, immutable duplicate registration,
case/accent/quoted subjects, parameterized queries, exact hash/version/role CAS,
password/role proof invalidation, reset replacement/replay/expiry, corrupt rows,
invalid dependencies, context cancellation, last-live-millisecond admission and
clock sampling after acquiring the writer/row lock. Eight concurrent registrations
and eight concurrent resets each admit exactly one writer. PBKDF2 registration
and password replacement run against real storage; other adversarial cases use
an explicitly test-only deterministic hasher. A real HTTP session authenticated
through `CredentialSessions` is refused after the stored role version changes. Further real-cookie checks refuse sessions after
recovery destination confirmation/removal, which also rotate this version.
MySQL-family checks also refuse a fixture table changed to MyISAM.

The recovery suite separates pending/confirmed destinations, replaces old proofs,
rejects replay, stale credentials, exact expiry and candidate/digest/expiry
mismatches, and observes the clock only after the account lock. It preserves the
confirmed destination across password changes while invalidating pending proof.
A private fake reset-mail transport sends only to a confirmed destination; no
external mail is sent. A deleted/recreated subject cannot inherit an orphaned
address or proof; a new enrollment can subsequently confirm its own destination.
MySQL-family recovery reads/writes reject a MyISAM companion table.

Database failure injection rejects the credential-version update AFTER the
companion-row write. Both confirmation and removal must roll back the destination,
pending proof, reset proof and version together. SQLite/PostgreSQL/MariaDB use
private fixture triggers; MySQL uses a temporary CHECK constraint with the same
row/version invariant, avoiding elevated binary-log trigger privileges. These
objects exist only in the disposable fixture and are removed after each check.

The TOTP suite stores no shared key in the database. A protected test resolver
supplies fresh canonical secrets; only a subject-bound fingerprint, factor ID
and consumed watermark persist. It verifies provisioning CAS, atomic credential/
proof invalidation, idempotent configuration without watermark reset, mismatched/
unavailable key refusal, missing active row refusal, cancellation after secret
resolution, a bounded counter window and clock sampling after the row lock.
Eight parallel verifications admit one proof. Password changes preserve enrollment
and replay state. A credential-write failure rolls back initial factor provisioning.
Real-cookie tests reject old sessions after provisioning, require password plus
TOTP for login and reject replay from a second client. The OTP request header is
private fixture plumbing, not a generated production login API.

Deleting/recreating a fixture account leaves a retired factor which is ignored
by the new incarnation; reusing its secret is refused, fresh provisioning uses a
new ID, and the retired factor cannot consume another counter. MySQL-family
TOTP reads/writes require InnoDB. These tests use an explicit eight-digit/no-skew
verifier for deterministic counter assertions; the storage contract also supports
the framework's ordinary six-digit/default-window verifier.

The recovery-code suite requires a current verified password snapshot and a fresh
TOTP, persists only digests, and gives each batch a separate generation while
preserving the protected TOTP factor ID/watermark. It checks copied return arrays,
normalization, replay, wrong/retired generations, eight concurrent consumers,
batch replacement, unavailable-key backup verification, cancellation, stale
passwords and refusal to mint a set using a backup code. A credential-write failure
AFTER old-code removal/new-code insertion must preserve the complete old set and
version; its authorizing TOTP remains consumed. Recreated accounts cannot inherit
retired sets and can issue their own fresh generation. Both code tables require
InnoDB on MySQL-family servers.

A private HTTP fixture logs in two clients with password plus different backup
codes, rejects a third client's replay, then issues a new set with fresh TOTP.
It rebinds the requesting session to the post-commit credential version, retains
that client's access and refuses the other old session. Responses use no-store
and a replacement cookie. This fixture is not a production endpoint; production
issuance also needs application authorization, CSRF and attempt/work limits.

The lifecycle suite prepares fresh factors without changing active credentials,
restores pending state through a second connection, and rejects superseded,
expired, mismatched-key/profile/deadline and consumed setups. Candidate proof is
required for enable/replacement; current fresh TOTP is also required for
replacement/removal. A wrong candidate preserves the old factor but spends the
authorizing TOTP. Injected version-write failures after factor/binding changes
must roll back active factor, credential stamp and pending state; old backup codes
remain usable. Successful changes refuse existing real-cookie sessions, invalidate
old backup sets and spend the newly activated candidate's code. Removal discards
pending setups; re-enrollment cannot reuse an old completed setup. Tests also
cover deadline crossing during proof verification, cancellation, post-lock clock
sampling and MyISAM refusal. Private session-invalidation plumbing is not a
production login implementation; the earlier login fixtures verify actual proofs.

The harness additionally starts sixteen independent registration processes,
checks exactly one insert and fifteen duplicates, and confirms a new process
still sees the account. It stages a digest-only reset challenge, then starts
sixteen redemption processes: exactly one changes credentials, fifteen reject,
and another fresh process still rejects. The new password/version and consumed
proof survive reopening the database. A third phase starts sixteen independent
ownership-confirmation processes: one confirms, fifteen reject, and a fresh
process sees the confirmed destination with both ownership/reset proofs consumed.
A fourth phase provisions a fresh TOTP secret in a mode0600 temporary configuration
file, starts sixteen verification processes with one success/fifteen refusals,
checks replay in a fresh process and admits the next step after reopening.
The configuration file is removed with the temporary fixture; no key/code is
printed or persisted in the database. A fifth phase privately stages one generated
backup code in a separate mode0600 file, points the TOTP secret path at an absent
file, then runs sixteen backup consumers: one use/fifteen refusals. A fresh process
still refuses replay, observes the same generation and counts the remaining code.
The private code file is removed with the fixture and never printed. The earlier
private temporary proof fixture holds
only version/expiry metadata, and is not a production ticket format.

The optional [mutation-audit migration](../../SECURITY_AUDIT.md#shared-sql-account-mutations)
adds a separate event table. Request-bound `withAudit` copies record actual
registration/password/role/reset, recovery-destination and MFA changes in the
same transaction. Tests reject invalid key/context, leave the root store
unaudited, separate operator/owner references, normalize mapped IPv4 sources and
read committed rows through another connection. A missing/temporarily renamed
audit table must roll back registration, password/reset-proof consumption,
recovery-code batch replacement and TOTP activation/pending consumption while
retaining prior records; earlier authorizing TOTP stays spent. MySQL-family tests
refuse MyISAM audit storage. Existing destination/provisioning tests also run
with auditing required. No audit reader or external notification is exposed.

Two final phases persist a prepared ID/key and prior factor/credential metadata in
a separate mode0600 temporary file before activation. Sixteen replacement workers
admit exactly one change, fifteen reject, and a new process refuses replay,
observes the new factor/version, rejects the candidate's spent code and admits its
next step. Sixteen removal workers then admit one disable/fifteen refusals; a
fresh process confirms empty enrollment/code generation and no replay. Both old
and candidate keys are resolvable during replacement. Temporary private files are
removed on cleanup and their contents are never printed. External key-manager
atomicity and public self-service endpoints are outside this storage fixture.

All seven independent-process phases now use audit-bound stores, including
clock-controlled fixtures. After restart there must be exactly seven changed
rows with seven distinct actions: registration, reset redemption, address
confirmation, operator factor enable, backup batch issue, factor replacement and
removal. Duplicate/stale/replayed attempts and TOTP/backup proof consumption must
not add changed records. This checks one audit row per committed mutation across
sixteen competing workers, rather than merely observing in-memory callbacks.

The optional [notification migration](../../ACCOUNT_NOTIFICATIONS.md) adds its own
guard, seed row, event snapshot table and ready index. Tests attach notification
reservation to an audited request store, observe unchanged root bindings and
check capacity refusal rolls back both account and audit writes. Eight concurrent
claimers receive two distinct events exactly once. Worker tests cover delayed
retry, token replacement, stale/double acknowledgment, canceled calls, expired
pre-dispatch ownership, crash recovery, exhausted retention and capacity counting
failed rows. Event IDs remain stable after lost-ack duplicate delivery and audit
retention. A private fake NotificationDispatcher channel checks delivery; no
external mail is sent. Guard-lock clock ordering and missing guard refusal are
verified; MySQL-family tests reject either notification table changed to MyISAM.

The TOTP lifecycle fixture now reserves five notices alongside its five successful
audit mutations. A full outbox during replacement rolls back factor/binding,
pending consumption and the tentative audit event, while the authorizing TOTP
remains spent. All existing seven process phases reserve exactly seven event
snapshots. An eighth phase runs sixteen independent delivery workers: seven
unique event IDs are delivered, nine workers see empty, and a fresh process sees
no remaining notifications while all seven audit records remain. Process delivery
uses a private no-network sink; it does not implement destination-side idempotency
or automatic end-user mail. Failed-event administration is covered below; operator authorization, retention
and recipient/channel policy remain application-owned.

The [failed-event administration](../../ACCOUNT_NOTIFICATIONS.md#failed-event-administration)
fixture starts with the original notification schema: ordinary delivery still
works, while inspection refuses the missing optional column. A separate ALTER
migration preserves both failed rows. Bounded metadata inspection assigns stable,
distinct generations; corrupt metadata, invalid input and canceled operations
are refused. Requeue retains the event ID and saved policy while resetting the
attempt budget. A second failure receives a fresh receipt, and the original
receipt cannot requeue/discard it, even before inspection. Inspection also settles
expired final leases. Eight concurrent repairs/discards admit one each, protect
pending/leased work, retain audit rows and release capacity.

Two final independent-process phases privately stage failed records and their
comparison metadata. Sixteen requeue processes admit one repair/fifteen conflicts;
a fresh process refuses replay and a separate worker delivers the requeued event.
Sixteen discard processes then admit one deletion/fifteen conflicts. Reopening
finds no notification rows and preserves all nine audit rows, including the two
fixture registrations. The generation file stays mode0600 and is deleted with
the temporary fixture; no payload or error detail is printed. These private
actions are test plumbing, not a production operator CLI.

The [renewal/polling fixture](../../ACCOUNT_NOTIFICATIONS.md#explicit-lease-renewal)
checks no-op renewal on the original pre-administration schema, non-shortening
worker policy, authoritative payload/attempt readback, eight parallel renewals
converging without adding durations, cancellation, corrupt snapshots and exact
expiry/stale-owner refusal. It protects the event past its old deadline and
checks guard-lock clock ordering. An empty poller waits and cancels; an idle
poller sees a later commit through another connection, acknowledges it, then
stops. Callback failures retain error identity and saved retry state.

An eleventh sixteen-process phase stages a private lease fixture. All renewers
retain its token/attempt/event and converge on one deadline, which a fresh process
reads after reopening. That process cannot reclaim it at the original deadline,
can acknowledge with the original identity, and retains all ten audit rows.
Post-ack renewal is refused. The lease token stays in a mode0600 temporary file,
is never printed and is deleted during cleanup. This does not install a worker
CLI, automatic heartbeat or external notification endpoint.

The separate [Outbox CLI integration suite](../../scripts/test_outbox_cli.sh)
also generates `app/account_notices.km` with the opt-in command, builds a private
producer, and runs real CLI/child processes against SQLite. It verifies no-DB
schema printing, JSON metadata, failed generation fencing, inherited-mode
isolation, refused old/directory entrypoints, input rejection before compilation,
SIGTERM and restarted recovery. Repeated compiler output is cached only per exact
entrypoint variant with immutable library/database fixtures; operations still run
in fresh real child processes. No application handler or external recipient is
silently configured. The production generated worker is included in the expanded
eight-binary dependency security gate.

These checks establish representative storage/atomicity behavior, not a load
benchmark or a guarantee for arbitrary replica, driver or schema modifications.
See the [full contract](../../AUTHENTICATION.md#shared-sql-account-store) for
migration ownership, policy responsibilities and current integration limits.
