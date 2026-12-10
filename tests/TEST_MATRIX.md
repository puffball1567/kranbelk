# Kranbelk test matrix

The CI compiler is Kinmokusei v0.4.12; the framework minimum remains v0.4.10.
The native framework uses contract-aware storage, JSON snapshots, and staged input adapters.
Standalone [compiler contracts](compiler_contracts/README.md) verify both the
supported replacements and rejection of the old opaque generic boundaries.

2026-12-08: `batch:statuses` uses the selected checkpoint read in generated
batch control entrypoints. SQLite CLI tests verify argument order, case-sensitive
keys, the missing-row shape, exact large cursors, the 100-key limit, and empty
stdout on schema failure. CLI validation tests cover duplicate and invalid
keys and routing the supported commands to version 1 and 2 entrypoints.
Generator tests pass on v0.4.12. Both v0.4.12 and v0.4.10 pass the SQLite CLI
integration and compile the PostgreSQL, MariaDB, and MySQL entrypoints.

2026-12-08: SQL batch progress feeds support opt-in `pauseWhenIdle`. Tests
count SQL reads with no viewers, reject invalid requests before resuming a
poll, and verify that closing one of two viewers keeps polling active. The
first viewer after a pause receives freshly read committed progress. Tests
also cover a prior viewing period completing too late to publish, startup and
relay cancellation, database errors, and replay of the terminal snapshot.
Core and Go race suites pass on Kinmokusei v0.4.12, and focused feed tests
pass on v0.4.10.

2026-12-08: `SQLBatchStatusesFeed` shares one poller across a dashboard's SSE
connections. SQLite HTTP tests verify input order, case-distinct keys,
missing checkpoints, suppression of unchanged snapshots and uncommitted
updates, and completion only when every selected run has finished. They
also verify late replay, acknowledgement after restart, distinct IDs for
different selections, immutable keys after registration, missing migrations,
and standalone relay recovery. A standalone v0.4.10 consumer verifies the
managed feed and HTTP 204 acknowledgement through the typed request scope.

2026-12-08: `database.batchStatuses` and `readSQLBatchStatuses` return selected
checkpoints in input order, with explicit missing entries and case-sensitive
keys. Core tests cover 100 keys, invalid or duplicate input, case-insensitive
or duplicate stored identities, rollback on a failed row scan, and visibility
before and after a concurrent commit. The server-driver probes verify a single
parameterized `SELECT` in a read-only Read Committed transaction. The
generated Repository fixture exercises the lookup through the request-scoped
Database on SQLite, PostgreSQL, MySQL, and MariaDB with Kinmokusei v0.4.12,
and on SQLite with v0.4.10. Core and Go race suites pass on v0.4.12.

2026-12-07: Completed SQL batch feeds replay the final checkpoint to late SSE
clients and return HTTP 204 when a client reconnects with the final event ID.
Tests cover the terminal ID on active streams, missing or unrelated IDs on
late connections, a completed run at kernel startup, malformed IDs, and the
64 KiB limit including the final event ID. Core and Go race suites pass on
Kinmokusei v0.4.12. A standalone v0.4.10 consumer verifies replay and
acknowledgement over HTTP after loading a completed SQLite checkpoint.

2026-12-07: `installSQLBatchProgressFeed` uses the kernel lifetime and closes
an open HTTP event stream within the graceful shutdown budget. Tests cover
startup with a missing migration or mismatched database service, rollback
after a later boot failure, a completed run at startup, error reporting after
startup, and waiting for the relay within the shared cleanup deadline. The
standalone Kinmokusei v0.4.10 fixture resolves the typed feed from a request
scope and verifies completion and shutdown. Core and Go race suites pass on
v0.4.12.

2026-12-07: `SQLBatchProgressFeed` sends committed SQLite checkpoints from
separate worker processes to two real SSE clients through a read-only pool.
The test holds an uncommitted checkpoint, verifies that viewers receive no
update, then checks committed progress, late subscription, final delivery,
and HTTP 204 after completion. Tests also verify exclusive relay ownership and
restart after a database error. Core and race suites pass on Kinmokusei
v0.4.12. A separate import fixture exercises completion on v0.4.10.

2026-12-07: `database.batchPage` and `batch:list` paginate committed batch
progress by run key and filter by completion state. Core tests cover
case-distinct keys, an absent cursor, invalid options and corrupted rows.
Generated pagination fixtures pass on SQLite, PostgreSQL 14.24, MariaDB
10.6.23, and MySQL 8.4.11 using v0.4.12 with Go race detection. The three
server fixtures hold an uncommitted checkpoint and check listing visibility.
SQLite, MariaDB and MySQL fixtures also pass on v0.4.10. The SQLite CLI tests
check read-only queries, exact JSON cursors and version-one entrypoint
compatibility. Core and generator race suites pass.

2026-12-07: `batch:schema` prints DDL without a database connection and
`batch:status` reads a checkpoint as JSON. The SQLite CLI fixture uses a
read-only database file and distinguishes a missing migration, an unknown
run, an empty completed run, and an exact cursor above 2^53. It verifies
entrypoint and argument validation before compilation. PostgreSQL 14.24,
MySQL 8.4.11, and MariaDB 10.6.23 accept the printed DDL and return the same
JSON format. Generated database projects pass on Kinmokusei v0.4.12 and
v0.4.10. The generator race suite passes.

2026-12-07: `database.batchProgress` and `readSQLBatchProgress` return the
committed checkpoint without creating a row. A separate SQLite read-only pool
sees the previous checkpoint while a writer holds an uncommitted update.
Generated fixtures verify visibility during a concurrent batch and after a
failed Outbox stage. PostgreSQL 14.24 uses a Serializable server default, and
MySQL 8.4.11 and MariaDB 10.6.23 use Read Uncommitted server defaults. The read
still sees only committed work. All four DB fixtures pass on Kinmokusei v0.4.12
with Go race detection and on v0.4.10. Core, GORM, and generator race suites pass.

2026-12-06: `runSQLBatchJobStep` commits Repository changes, checkpoints, and
successor jobs together. The SQLite core fixture fills the outbox, retries
after rollback, then lets a committed delivery's lease expire before
acknowledgment. The replay stages no duplicate and the last chunk leaves no
successor. Generated Repository fixtures use the portable outbox on SQLite,
PostgreSQL 14.24, MySQL 8.4.11, and MariaDB 10.6.23 with v0.4.12 and Go race
detection. SQLite, MySQL, and MariaDB also pass on minimum v0.4.10. Core and
generator race suites pass.

2026-12-06: Resumable SQL batches share checkpoints between generated
Repositories and direct SQL on MySQL 8.4.11 and MariaDB 10.6.23. The fixture
verifies rollback and resume, concurrent creation with the same run key, and
independent progress for a case-distinct key while the first worker holds its
lock. Both servers pass with Go race detection on Kinmokusei v0.4.12 and with
`clientFoundRows=true` on v0.4.10. SQLite and PostgreSQL regression fixtures,
core, and GORM adapter race suites pass. The SQL backends workflow now runs the
fixture on all three server backends.

2026-12-06: `runSQLBatch` and generated `Database.runSQLBatch` share a
PostgreSQL checkpoint across raw SQL and Repository calls. With the database
default set to Serializable, the fixture verifies Read Committed inside each
batch step, observes the second worker waiting on the checkpoint lock, and
checks that it resumes from the first worker's committed ID. PostgreSQL 14.24
and SQLite pass on Kinmokusei v0.4.12 with Go race detection and on v0.4.10.
Core, GORM adapter, and generator race suites pass. The SQL backends workflow
runs this fixture against its PostgreSQL service.

2026-12-06: Generated `Database.runSQLiteBatch` shares the SQLite transaction
with Entity repositories and the raw SQL runner's checkpoint. The generated
fixture checks nested transaction refusal, rollback of Repository writes,
resume after a post-commit delivery failure, and the final checkpoint through
the raw SQL API on Kinmokusei v0.4.12 and v0.4.10. Core, GORM adapter, and
generator race suites pass.

2026-12-06: `runSQLiteBatch` resumes after a worker process is killed with
uncommitted business writes pending. Reopening the SQLite database preserves
only committed progress, and resuming updates each row once. Two SQL pools
serialize competing steps under the same key. Tests also cover invalid chunks,
missing or corrupt checkpoints, and rollback on failed checkpoint updates.
The documented example runs through a separate project's imports on v0.4.10.

2026-12-06: `SharedLiveFeed<T>` relays progress and completion from separate
publisher processes through a shared SQLite cache to an actual SSE request.
Tests cover duplicate snapshots, terminal 204, TTL expiry, malformed records,
failed and retried completion writes, canceled reads, and exclusive relay
ownership. Core and race suites pass on v0.4.12. The typed README publisher
example runs through a separate project's imports on the minimum v0.4.10.

2026-12-06: `LiveFeed<T>` and `runBatchWithProgress<T>` deliver the final
progress of a parallel batch to two real HTTP clients. Tests hold one writer
while the publisher and the other reader continue, then verify that the slow
reader skips the superseded frame. They also cover capacity recovery after
cancellation and invalid SSE input, the frame size limit, terminal 204, and
ordered counts for successful chunks. Core and race suites pass on v0.4.12.
The README example runs through imports in a separate project on v0.4.10.

2026-12-05: SSE uses the native typed JSON path and flushes over HTTP/1 and
HTTP/2 beyond the ordinary server write timeout. Tests cover heartbeat and
client cancellation, bounded writes and stream lifetime, invalid resume IDs,
frame validation, and write/flush failures. The core and race suites pass on
Kinmokusei v0.4.12. The source check passes on v0.4.10.

2026-12-05: `runBatch<T>` tests cover option validation, exact worker admission,
short reads, EOF draining, source and worker failure, parent cancellation, and
Kinmokusei exceptions. The generated SQLite Entity fixture scans a cursor into
typed ID chunks, writes through independent Repository scopes, and rolls back a
failed chunk on Kinmokusei v0.4.12 and v0.4.10.

2026-12-05: Generated `Database.table()` INNER and LEFT JOIN queries pass
the Entity relation fixture with native race on SQLite, PostgreSQL 14,
MariaDB 10.6 and MySQL 8.4 using Kinmokusei v0.4.12. SQLite also passes
with minimum v0.4.10. Fixtures exercise typed source mapping, row counts,
paging, NULL results, bound text and rollback shared with Entity writes.
Native tests also cover composite ON conditions, quoted reserved identifiers,
immutable branches and validation before SQL. The adapter and generator
race tests pass (91.3% generator coverage).

2026-12-05: Cursor pages ordered by explicit belongs-to JOIN columns pass
the generated Entity relation fixture with native race on SQLite, PostgreSQL
14, MariaDB 10.6 and MySQL 8.4 using Kinmokusei v0.4.12. SQLite also passes
with minimum v0.4.10. Fixtures cover mixed sort columns, nested self-joins,
missing LEFT JOIN targets, deleted boundaries, eager loading and rollback.
Native adapter race tests verify that cursors retain the selected sort value
when a preload reads a newer value, and that model AfterFind hooks still run.
The generator race suite passes at 91.3% statement coverage.

2026-12-05: Root cursor pages with multiple sort columns pass the generated
Entity relation fixture with native race on SQLite, PostgreSQL 14, MariaDB
10.6 and MySQL 8.4 with Kinmokusei v0.4.12. SQLite also passes with minimum
v0.4.10. Fixtures verify mixed directions, explicit and implicit ID ties,
NULLs at successive boundaries, deleted rows and sort mismatches. Adapter race
tests verify legacy single-column tokens, typed seek bindings and the shared
parameter budget.

2026-12-04: Cursor pagination by a root text, integer or timestamp column
passes the generated Entity relation fixture with native race on SQLite,
PostgreSQL 14, MariaDB 10.6 and MySQL 8.4 with Kinmokusei v0.4.12. SQLite
also passes with minimum v0.4.10. Fixtures cover ties in both directions,
NULL boundaries, deleted rows, exact integers above 2^53, timestamp aliases,
version and sort compatibility, and rollback. The GORM adapter and generator
race tests pass (91.3% generator coverage), including bound seek values,
surrounding OR conditions, and seek budgets.

2026-12-04: All eight generated integer-key sum, minimum, maximum and average
terminals pass the Entity relation fixture with native race on SQLite,
PostgreSQL 14, MariaDB 10.6 and MySQL 8.4 with Kinmokusei v0.4.12. The same
fixture passes on SQLite with minimum v0.4.10. It covers NULL, negative and
unsigned keys above 2^53, exact JSON, integer overflow, JOIN, HAVING, ordered
paging and transaction rollback. Adapter and generator race tests pass
(91.3% generator coverage).

2026-12-04: Generated `countByInt` and `countByUint` pass the Entity relation
fixture with native race on SQLite, PostgreSQL 14, MariaDB 10.6 and MySQL 8.4
with Kinmokusei v0.4.12. SQLite also passes with minimum v0.4.10. Fixtures
cover NULL, zero, negative values, duplicate keys, integers above 2^53 in
JSON, JOIN and HAVING, type checks, and transaction rollback. Native adapter
tests exercise numeric sorting before paging and validation before executing
SQL. The adapter and generator suites pass with race (91.2% generator coverage).

2026-12-04: Generated `avg` and `avgBy` pass the Entity relation fixture
with native race on SQLite, PostgreSQL 14, MariaDB 10.6 and MySQL 8.4 with
Kinmokusei v0.4.12. SQLite also passes on minimum v0.4.10. Coverage includes
integer fractions, floating-point values, empty and all-NULL input, grouped
ordering and paging, JSON, invalid fields and live transactions. Adapter race
tests also cover joined average fields and non-finite results. The CLI
generator suite passes with race at 91.1% statement coverage.

2026-12-03: Generated `orderByAggregate` orders grouped integer sums, minima,
and maxima. Tests cover both directions, ties, all-NULL sums treated as zero,
NULL extrema last, joined values, HAVING, and pagination after sorting. Invalid
directions, count ordering conflicts, and row/scalar/count terminals fail.
The generated relation fixture passed with native race on SQLite, PostgreSQL
14, MariaDB 10.6, and MySQL 8.4 using Kinmokusei v0.4.13. The GORM adapter and
CLI generator suites also passed with race (91.1% generator coverage).

2026-12-03: `sumBy`, `minBy` and `maxBy` group signed integers by text keys.
Generated fixtures check NULL and empty keys, zero and all-NULL aggregates,
int64 precision and overflow, JSON, count HAVING/order, group pagination, and
rollback. The optimistic fixture also groups joined rows by folder and sums the
version field. Native tests check qualified key/value selection and invalid
native query overrides. Generated apps pass native race with v0.4.12 on
SQLite, PostgreSQL 14.24 and MariaDB 10.6.23 in both affected-row modes, plus
an ordinary SQLite build on minimum v0.4.10. GORM race and CLI generator/migration
race pass (91.1% generator coverage). MySQL and remote CI were not run for
this group-aggregate change.

2026-12-03: Joined fields added to named Entity projections. The generated
fixture checks INNER/LEFT JOIN cardinality, root and join columns with the same
database names, explicit DTO field names in HTTP JSON, missing targets and
present empty text, and transaction rollback through a reusable query. Missing
JOINs, type mismatches and eager-loading requests fail. The generator rejects
duplicate and reserved DTO field names and invalid type declarations before
creating artifacts. Native tests check exact SQL aliases, canonical duplicate
path rejection and nullable scan results.

The generated SQLite application passes with v0.4.12 native race and minimum
v0.4.10 in an ordinary build. The GORM module and CLI generator/migration race
suites pass, with 91.1% generator statement coverage (85% gate). Generated
applications also pass native race on PostgreSQL 14.24 and MariaDB 10.6.23
(both affected-row modes). MySQL, the full standard suite and remote CI were
not run for this change.

2026-12-03: Named root-column projections added to generated Entity Query.
Source tests check two named DTOs, actual HTTP JSON with only the declared
fields, NULL versus zero values, exact values beyond 2^53, byte and timestamp
values, JOIN-based filtering and ordering, pagination and transaction rollback.
A subsequent full Entity read retains columns omitted from the projection.
The CLI rejects missing, duplicate, joined, and reserved declaration fields or
names before writing artifacts. Native Go tests verify the exact SELECT column
list with a JOIN and reject invalid fields, deferred scopes, native projection
or preload overrides, and canceled contexts.

The complete GORM module passes race. Generated applications pass with v0.4.12
and native race on SQLite, PostgreSQL 14.24, and MariaDB 10.6.23 (both
affected-row modes). The minimum v0.4.10 passes an ordinary SQLite build.
CLI generator/migration tests pass race at 91.0% coverage (85% gate). MySQL,
the full standard suite, and remote CI were not run for this change.

2026-12-03: Generated Repository many-to-many writes verified locally. The
Entity fixture exercises attach including duplicate IDs and existing links,
detach including absent links, exact and empty sync, reverse ownership, missing
endpoints, and uncommitted reads with automatic rollback or manual commit.
Three native SQLite tests verify rollback after a database rejects an insert
following a delete, rollback-only enforcement when the caller catches that
failure, native scope and owner checks, and eight concurrent replacements.

Generated applications pass native race on SQLite, PostgreSQL 14.24 and
MariaDB 10.6.23 (both affected-row modes) with v0.4.12. The minimum v0.4.10
ordinary SQLite build, complete GORM race suite, and CLI generator/migration
race suite also pass. Generator statement coverage is 91.0% (85% gate).
MySQL, the full standard suite, and remote CI were not run for this change.

2026-12-03: Generated Entity many-to-many reads verified locally. The CLI rejects
overlapping join keys before writing files. The generated SQLite application
checks bidirectional and nested `with` loading, filtered and negated existence,
root counts and pagination, loaded-empty state, invalid target fields, and
rejection of collection joins. A prepared query reads a link inserted inside
the current transaction and stops seeing it after rollback. Saving the root
clears the loaded collection while preserving links and related rows.

The Entity relation suite passes on v0.4.12 with a native race build and on
minimum v0.4.10 with an ordinary build. The GORM module and CLI generator suite
pass race, with 91.1% generator statement coverage (85% gate). The existing SQL
CI workflow includes the changed fixture; server DBs and remote CI were not run
locally for this change.

2026-12-03: Signed integer scalar aggregates added to generated Entity Query.
Source contracts exercise sum/min/max over nullable int/int64 columns, negative
and zero values, empty/all-NULL input, exact values beyond 2^53, int64 maximum
and overflowing sums. Sum returns zero for absent input; min/max distinguish
null from a present zero. Actual HTTP JSON confirms primitive numeric values.
WHERE/OR/groups and existing ORM OR restrictions, declared JOINs,
validated with paths, later complete Entity reads/saves,
prepared transaction queries, rollback and cancellation retain their behavior.
Unsigned/float/text fields, unknown/injected names, invalid orders/with paths,
grouped options and invalid aggregate operations fail. Conditions has no numeric
terminal; generator checks preserve that separation.

Five native Go parent tests supplement the Source contracts with actual SQL,
bound SQL-looking literals, joined-target multiplicity and missing values,
no-SQL refusal, unsupported native query shapes, exact overflow handling,
custom naming-strategy result aliases and concurrent reuse of the same plan.
Go projections do not replace the executable Source and JSON contracts.

Final Source applications pass native race on SQLite with minimum compiler
v0.4.10, CI compiler v0.4.12 and installed v0.4.13. Private socket-only local
PostgreSQL 14.24 and MariaDB 10.6.23 with both clientFoundRows settings pass the
same native application race contracts. MariaDB uses explicit utf8mb4 server
and database settings. The complete GORM module passes race. Docker remains
unavailable; MySQL 8.4/PostgreSQL 17/MariaDB 11.4 container checks were not run
for this change. Unsigned/decimal/float aggregates, average and grouped numeric
results remain future work.

Existing Entity CRUD and optimistic-lock executables pass ordinary SQLite
builds. The optimistic-lock Source fixture additionally verifies sum/min over
signed version metadata with declared JOINs and validated with paths.
Generator/SQLite migration native race remains 92.6% (85% gate).
Compiler-cache, dependency-propagation and branch-flow self-tests pass.
Seventeen binaries plus GORM source pass the reachable vulnerability gate;
imported/unreachable advisory findings remain reported.
SQL workflow YAML parses and includes symmetric push/PR triggers for the new
aggregate fixture and modified optimistic-lock fixture. Core is unchanged;
full standard/core suites, unrelated worker/Redis suites, remote CI, browsers
and real npm builds were not rerun for this change.

2026-12-03: Grouped HAVING alternatives and count ordering verified locally.
Generated Query exposes havingCount/orHavingCount and orderByCount solely for
countBy. Source contracts prove count thresholds, chained AND, OR alternatives,
SQL AND-before-OR precedence, leading OR, independent WHERE restrictions,
count asc/desc, stable NULL/key ties and pagination after HAVING/order. Declared
JOINs, DTO values, later Entity reads/saves, prepared transaction queries and
rollback retain their behavior. Unsupported operators/directions, negative
counts and aggregate options used with row/scalar-count/cursor terminals fail.
Conditions callbacks expose none of these grouped options.

Final Source applications pass native race on SQLite with v0.4.10, CI compiler
v0.4.12 and the installed v0.4.13. Isolated local PostgreSQL 14.24 and MariaDB
10.6.23 (both clientFoundRows settings) pass native application race via private
Unix sockets. The local MariaDB fixture explicitly uses utf8mb4 for server and
database; its initial latin1 fixture failure is not counted as a successful run.
The socket-only scratch servers do not use existing databases. Docker's desktop
API timed out and the default daemon socket was absent: MySQL 8.4/PostgreSQL 17/
MariaDB 11.4 container checks were unavailable for this final change, rather
than silently recorded as passes from older results.

Five native Go parent tests supplement Source contracts with actual comparison
truth tables, zero/max-int64 thresholds, bound HAVING values, precedence,
WHERE/HAVING separation, stable count/key paging, independent branches and
concurrent reuse. Shared 64-node/512-parameter bounds apply to HAVING too;
non-group terminals and callback subplans reject grouped options before SQL.
The complete GORM module passes race. Existing Entity CRUD and optimistic-lock
executables pass ordinary SQLite builds; generator/SQLite migration native race
remains 92.6% (85% gate). Compiler-cache, dependency-propagation and branch-flow
self-tests pass. Seventeen binaries plus GORM source pass the reachable
vulnerability gate; imported/unreachable advisory findings remain reported.
Go projections do not replace executable Source contracts.
Core is unchanged. Full standard/core suites, unrelated worker/Redis tests,
remote CI, browsers and real npm builds were not rerun in this change.

2026-11-29: Typed grouped text counts verified locally.
Generated Query exposes countBy(field, limit, offset) and an Entity-specific
public CountGroup projection with Nullable<bstring> | null value and int64 count.
Conditions has no grouping terminal. Source contracts prove NULL/empty text/
Unicode/SQL-looking keys, duplicates, empty input, NULL-first key order, group
limit/offset after aggregation, validated ignored ordering and JSON shape.
OR/groups, existing ORM OR restrictions, declared LEFT JOIN/EXISTS, validated
with paths, namespaced self-reference, later complete Entity read/save, current
transaction inserts/rollback and cancellation retain their normal behavior.
Invalid names, unjoined qualifiers, nontext fields, page bounds, orders and
association paths fail even over empty input.

Final Source applications pass native race on SQLite with v0.4.12 and minimum
v0.4.10, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 with both clientFoundRows
settings. Five new native Go parent tests add real SQL group paging, correlation,
NULL/duplicate handling, bound literals, no-SQL validation, UTF-8/16 KiB refusal,
concurrent reuse and custom naming-strategy result aliases. The scalar count's
fixed alias is explicitly tagged too, avoiding silent zero results under a
custom column namer. The complete GORM module passes race; supplemental Go
projections do not replace executable Source/JSON contracts.

Existing Entity CRUD and optimistic-lock executables pass ordinary SQLite
builds. Generator/SQLite migration native race reaches 92.6% (85% gate).
Seventeen binaries plus GORM source pass the reachable vulnerability gate;
imported/unreachable advisory findings remain reported. Compiler-cache,
dependency-propagation and branch-flow self-tests pass. SQL workflow YAML and
symmetric push/PR fixture triggers are checked. Core is unchanged; full standard/
core suites, unrelated worker/Redis tests, remote CI and browsers were not rerun
for this change. Numeric grouped keys/results, HAVING, custom aggregate ordering
and general projections remain future work. Text grouping equality/order follows
the configured database collation.

2026-11-28: Entity non-NULL and distinct column counts verified locally.
Generated Query exposes countNotNull(field)/countDistinct(field), returning
int64 scalar results without partial Entity restoration. Conditions has neither
terminal. Source contracts verify SQL NULL versus duplicates/empty text/zero/
false/empty bytes, signed/unsigned/float/time/blob values, empty/all-NULL results,
metadata/storage aliases, validated ignored ordering, OR groups and existing
ORM restrictions. Declared belongs-to/LEFT JOIN/EXISTS compose with qualified
counts, while with paths are validated without eager loading. Later Entity
reads retain complete scalar values and can still be saved. Prepared aggregates
observe uncommitted inserts and rollback; canceled contexts keep their identity.
Unknown/unjoined/object/wildcard/SQL fields, invalid orders and with paths fail,
even over empty data.

Final Source applications pass native race on SQLite with v0.4.12 and minimum
v0.4.10, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 with both clientFoundRows
settings. Five new native Go parent tests supplement these contracts with real
SQL, NULL/duplicate/zero handling, nullable/self joins and alias collision
avoidance, bound SQL-looking literals, scalar result-column collision checks,
ORM/order isolation, no-SQL validation and concurrent reads of shared plans.
The full GORM suite passes race. Generator/SQLite migration native race remains
92.7% (85% gate). SQL workflow YAML and symmetric push/PR fixture triggers are
checked; dependency-propagation and branch-flow self-tests pass. Go projections
do not replace executable Source contracts. General grouped/numeric aggregates
and arbitrary projections remain separate work.

The final implementation also passes the complete default scripts/test.sh with
KRANBELK_RACE=1: core, source examples, API/HTML/React presets, migrations,
background/watch/assets/request/outbox CLI, database/Entity/optimistic reads,
external consumers, lifecycle and generated security/session behavior. Core
remains unchanged at 98.2% implementation and 89.1% raw coverage (98% gate);
generator coverage remains 92.7%. Seventeen binaries plus GORM source pass the
reachable vulnerability gate, with imported/unreachable advisories still reported.

Outbox CLI integration runs independent AccountNotice, Outbox and
Drain/Heartbeat/Portable groups. Each retains its 8-minute deadline and complete
normal/race cases; the command helper allows 3 minutes for compilation/execution.
Runtime readiness, shutdown, lease and protocol assertions retain their separate
deadlines. The CRLF protocol case and all three normal/race groups pass. The
initial baseline exposed the old command/group timeouts; it is not reported as
a successful suite. Remote CI, browser checks, real npm builds and optional
external-source/SQLite extras were not run. Standard tests use an isolated source
copy; production/compiler inputs remain unchanged during execution.

2026-11-28: Root-primary-key Entity cursor pagination verified locally.
Generated Query exposes cursorPage(limit, cursor) and an Entity-specific public
page struct with items/nextCursor/hasMore; Conditions exposes no cursor terminal.
Source contracts verify initial/final/exact-size/empty pages, root ID asc/desc,
lookahead boundaries, reusable plans, root and existing ORM OR restrictions,
belongs-to JOIN/existence/preload composition, complete class saves, nullable
scalar retention and relation invalidation. An actual HTTP JSON response proves
public page fields and nested classes serialize. Prepared queries observe
uncommitted inserts and rollback through the current transaction; canceled
contexts retain their error identity. Deleting earlier/boundary rows and adding
a later row preserves traversal without offset-style skipping. Wrong Entity,
direction, malformed/padded cursor, unsupported ordering, invalid fields/paths,
page-size and shared-node overflow fail.

Final Source applications pass native race on SQLite with v0.4.12 and minimum
v0.4.10, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 with both clientFoundRows
settings. Six new native Go parent tests supplement Source contracts with real
SQL and no OFFSET, root/ORM OR and required-ID guard composition, aliased JOINs,
version/encoding/identity/zero-position refusal before SQL, exact uint64 token
roundtrip, stable 63-node/511-parameter boundaries, native query-shape refusal,
context cancellation and concurrent plan/ORM reuse. The full GORM module passes
race. Go projections do not replace the executable Source/JSON contracts.

Existing Entity CRUD and optimistic-lock executables pass ordinary SQLite
builds. Generator/SQLite migration native race remains 92.7% (85% gate).
Seventeen binaries plus GORM source pass the reachable vulnerability gate;
imported/unreachable advisory findings remain reported. Dependency propagation,
compiler-cache and branch-flow self-tests pass. SQL workflow YAML and symmetric
push/PR cursor-fixture triggers are checked. Core is unchanged; full standard/
core suites, unrelated worker/Redis suites, remote CI and browsers were not rerun.
Arbitrary-column/multiple-column cursors, projections and grouped aggregates
remain future work. Cursor tokens are unsigned positions, not authorization or
a cross-request snapshot; filters must be applied on every page.

2026-11-28: Explicit Entity belongs-to joins verified locally.
Generated Query exposes join/leftJoin with declared single-primary-key belongs-to
paths; Conditions has neither method. Source contracts verify related-column
filters and sorting, canonical aliases, duplicate joins, OR/groups and ID guards,
count/page/exists, LEFT JOIN NULL/NOT NULL, nesting and namespaced self-reference.
Complete root class columns survive overlapping target ID/name columns and can
be saved without losing nullable scalar data or modifying the related class.
with() remains an independent eager-load plan and saved classes invalidate their
relation snapshot. Prepared joins observe an uncommitted insert inside the live
transaction and its absence after rollback. Unknown/unjoined qualifiers,
collections, conflicting join kinds, invalid fields/types and depth overflow fail,
including over empty data.

Source applications pass native race on SQLite with v0.4.12 and minimum v0.4.10,
PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 with both clientFoundRows settings.
Five new native Go parent tests add actual SQL, parameter binding, alias collision
avoidance, shared node/independent path bounds, no-SQL validation, refusal of
non-primary/composite keys, implicit target scopes and native query-shape overrides,
and concurrent immutable reuse. The complete GORM module passes race. Existing
Entity CRUD/optimistic-lock executables pass ordinary SQLite builds; generator
and SQLite migration native race remains 92.7% (85% gate). Compiler-cache,
dependency-propagation and branch-flow self-tests pass, and SQL workflow YAML
and symmetric push/PR fixture triggers are checked. Seventeen binaries plus
GORM source pass the reachable-vulnerability gate; imported/unreachable advisory
findings remain reported.

Core is unchanged. Full standard/core suites, unrelated worker/Redis suites,
remote CI and browsers were not rerun. These joins preserve complete root
Entities; arbitrary tables/ON expressions, collection JOINs, result projections,
aggregates and cursor pagination remain future work. Supplemental Go projections
do not replace the executable Source contracts.

2026-11-28: Entity related-row existence predicates verified locally.
Generated Query/Conditions builders support has/doesntHave and filtered
whereHas/whereDoesntHave with OR variants. Source contracts verify belongs-to,
nullable parents, has-many, nested path and nested callback correlation,
property/storage association aliases, self-reference in a namespace, independent
versus same-row conditions, single callback invocation, reuse and OR/ID guards.
Multiple matching children preserve one root and correct count/page boundaries.
with() loads normal complete association contents independently of filters;
returned classes can be saved and invalidate their loaded snapshot as before.
Prepared predicates/preloads observe an uncommitted related insert in the same
transaction, and see its absence after rollback. Invalid names/fields/types,
unknown paths over empty data, null/empty callbacks and depth/node overflow fail.

Final Source executables pass native application race on SQLite with v0.4.12
and minimum v0.4.10, plus disposable PostgreSQL 17, MariaDB 11.4 and MySQL 8.4
with both clientFoundRows settings. Five new native Go parent tests supplement
Source proofs with real SQL filtering/paging, deterministic parameter binding,
root alias collision avoidance, reverse/self correlation, no-SQL validation,
implicit target query-clause refusal and concurrent plan reuse. The complete
GORM suite passes race; Go interop projections do not replace Source contracts.

Existing Entity CRUD and optimistic-lock executables pass ordinary SQLite
builds. Generator/SQLite migration native race reaches 92.7% (85% gate).
Seventeen binaries plus GORM source pass the reachable vulnerability gate;
imported/unreachable advisory findings remain reported. Dependency propagation,
compiler-cache and branch-flow self-tests pass, and SQL workflow triggers include
the new fixture for pushes and pull requests. Core is unchanged; full standard/
core suites, unrelated worker/Redis suites, remote CI and browsers were not rerun.
General JOIN projection, related-column ordering, aggregates, join-table and
polymorphic/composite relation support remain outside this existence-filter API.

2026-11-28: Entity OR/grouped conditions verified locally.
Generated Query and dedicated Conditions builders accept the OR variants of
equality/comparison/IN/NULL methods plus whereGroup/orWhereGroup callbacks.
Source contracts cover SQL AND-before-OR precedence, explicit/nested grouping,
outer restrictions, parameterized SQL-looking literals, all OR variants,
single callback invocation across terminals, immutable branches and subtree
reuse, null callback/result and empty/invalid branch refusal. Eight-level and
64-node boundaries pass, and depth/combined-node/combined-parameter overflow
fails rather than resetting budgets in each subgroup. Prepared grouped queries
enter the current transaction and retain rollback behavior. findByID conjoins
its ID with the whole expression, even for a root OR.

Final generated native-race applications pass SQLite on v0.4.12 and minimum
v0.4.10, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 with both clientFoundRows
settings. The final Source fixture also constructs an ORM session containing
OR, checks unfiltered reads and confirms the query/ID restrictions cannot be
bypassed. Five new native Go parent tests supplement the Source proof with
real SQL truth tables, deterministic bind order, existing ORM restriction
composition, no-SQL validation, grouped plan sharing and concurrent builds of
filtered/unfiltered reads from a shared OR session. Boolean WHERE trees are
copied before GORM can reorder them; the full final GORM suite passes race.

Existing Entity CRUD and optimistic-lock executables pass ordinary SQLite
builds. Generator/SQLite migration native race remains 92.6% (85% gate).
Seventeen binaries plus GORM source pass the dependency gate, with a fresh
source scan on the final adapter after the shared-WHERE copy correction;
imported/unreachable advisory findings remain reported. Dependency propagation,
compiler-cache and branch-flow self-tests pass. SQL workflow triggers include
the new fixture for pushes and pull requests. Core and unrelated adapters are
unchanged; full standard/core suites, unrelated workers/Redis suites, remote CI
and browsers were not rerun. Source factories/snapshots retain text/nullability
proofs; supplemental Go projections do not replace those checks.

2026-11-27: Generated Entity read-query filters verified locally.
Source-native contracts cover Unicode and SQL-looking text literals, false/zero,
signed/unsigned/float values, time and nonempty/empty bytes, nullable fields,
scalar/array snapshots, query branching, comparisons/LIKE, NULL/NOT NULL,
empty IN, stable ordering/page/get/count/exists, metadata column aliases,
not-found and invalid field/type/operator/order/association/object refusal.
Queries combine with typed relation restoration and save the returned class.
A prepared query enters the current transaction when executed, sees its update
and sees original values again after rollback. Existing relation/depth/scope
contracts remain in the same executable.

The generated application passes with native race instrumentation on SQLite
under final v0.4.12 and minimum v0.4.10. Disposable PostgreSQL 17, MariaDB 11.4
and MySQL 8.4 also pass native application race; MySQL is checked with both
clientFoundRows settings. Five new native Go parent tests supplement the Source
proof with actual parameterized SQL, schema/type/bounds refusal without SQL,
snapshot/type conversion, result/input isolation and concurrent branches.
The full GORM module passes race. Go JSON supplemental tests do not replace
Source text/nullability contracts: generated Source uses jsonSnapshot and a
non-generic bridge, while the storage-record generic remains a concrete Go type.

Existing generated Entity CRUD and optimistic-lock executables pass on SQLite
with ordinary builds. Generator/SQLite migration native race passes at 92.6%
total coverage (85% gate). Seventeen binaries plus GORM source pass the reachable
vulnerability gate; imported/unreachable advisories remain reported. Dependency
failure propagation, compiler-cache and branch-flow self-tests pass. The SQL
workflow adds real-backend Entity query execution and symmetric fixture triggers;
YAML and the branch-flow self-test are checked after that workflow edit.
Core is unchanged; full standard/core suites, unrelated Redis/worker suites,
remote CI and browsers were not rerun. OR groups, JOIN/related-field predicates,
grouped aggregates and cursor pagination remain future work.

2026-11-27: Generated Redis-leased scheduler workers verified locally.
`make scheduler --lease redis` generates interval/cron work/list entrypoints
without changing the existing unleased templates or application manifests.
Both work backends construct/register the scheduler only after acquisition;
continuous workers wait on healthy busy observations and one-shot workers skip.
Listing validates mode and produces metadata even with invalid Redis settings.
Work refuses invalid mode/name/duration/URL/prefix/transport settings before
registration and does not include the synthetic URL password in diagnostics.

Seven Go parent tests per backend drive generated applications over authenticated
plaintext and trusted TLS, normally and with Go driver race, on final v0.4.12
and minimum v0.4.10. There are 56 parent passes per compiler across those modes,
plus four CA/hostname rejection confirmations per compiler. Standalone generated
executables are built with native race instrumentation. Checks include owned
one-shot work/release, busy skip without registration, standby takeover and
cancellation, configuration/task failure, callback timeout, changed ownership
without stale deletion, cooperative/independent-error SIGTERM and source/manifest
protection. Standard CLI commands verify list/once inherited-mode reset and
forced shutdown followed by key expiry. CLI-triggered builds use the ordinary
compiler; Go driver race does not instrument those CLI-built binaries.
See [the fixture contract](scheduler_lease_cli/README.md).

Existing queue/interval and cron CLI suites pass normal/race. Generator/SQLite
migration native race passes at 92.6% total coverage (85% gate). Compiler-cache,
branch-flow and eighteen-target dependency failure propagation self-tests pass.
The reachable-symbol vulnerability gate passes seventeen binaries, including the
generated leased interval worker, plus GORM source; imported/unreachable advisory
findings remain reported. CI adds the new contracts to the existing Redis job,
with explicit isolated suite selection available for local verification.
Core, Redis/cron adapters and shared client are unchanged. Existing Redis
cache/quota/lease API suites, full standard/core tests, remote CI and browsers
were not rerun here. Coordination retains the documented single-authority,
cooperative and per-occurrence limitations.

2026-11-27: Optional single-authority Redis leases verified locally.
The native executable enters the concrete source RedisLeaseStore factory and
checks invalid URL/prefix/name/context/callback/duration refusal, explicit
plaintext opt-in, authenticated work beyond its initial TTL, busy refusal and
subsequent acquisition, owned release, caller cancellation and independent work
failure, maximum duration, changed ownership without stale deletion, corrupt
records, eviction-policy refusal/change, paused Redis I/O and store close.
The existing interval scheduler's run method is accepted as a callback.

Final v0.4.12 and minimum v0.4.10 both pass authenticated plaintext and trusted
TLS, rejected CA and hostname, with native application race instrumentation.
Sixteen independent processes rendezvous behind a release barrier and admit
one callback; a killed owner is followed by acquisition after TTL expiry.
Two native Go parent tests pass normally and under race: callback panic releases
its owned key and propagates the panic, while canceled work is joined before
return/release and permits subsequent acquisition. These tests use the concrete
source factory emitted into the isolated application, not a public Go projection.
The v0.4.12 combined runner also passes the existing Redis cache/quota contracts,
process/restart, TLS and certificate-rejection regressions.

CI extends the existing isolated Redis job to include leases. The reachable-symbol
vulnerability gate passes sixteen binaries plus GORM source; imported/unreachable
advisory findings remain reported. Seventeen-target failure propagation includes
lease build/scan refusal and passes, as does the branch-flow self-test. Shell and
manifest syntax, workflow YAML and native test formatting checks pass. Core,
CLI, cron adapter and shared Redis client source remain unchanged; full standard,
core/CLI suites, remote CI and browsers were not rerun for this addition. The
[lease contract](../REDIS_LEASES.md) documents cooperative cancellation and
single-authority assumptions; no quorum, fencing, durable occurrence or
exactly-once execution guarantee is claimed.

2026-11-26: Generated cron scheduler CLI verified locally.
`make scheduler --backend interval|cron` selects an explicit scheduler template;
cron requires a validated IANA zone/UTC, and interval rejects a timezone flag.
Existing files are protected unless force is supplied. Invalid forced generation
preserves existing source; generation does not edit manifests or install the
optional package. Interval generation matches the original scaffold exactly.
The generated configureScheduler hook accepts the same generated task callbacks.
Cron preflight rejects invalid action/once and list+once before configuration.

Five new CLI parent tests pass normally and with Go runner race instrumentation
on v0.4.12 and minimum v0.4.10. Real generated programs cover empty JSON arrays,
due snapshots without invocation or occurrence advancement, registration order,
expression/zone/UTC metadata, inherited mode reset, once success/error, generated
Task class listing/execution, direct invalid-mode refusal before a marker-writing
hook, and idle/active/error/forced SIGTERM shutdown. Non-cooperative callbacks
remain subject to CLI stop grace, and independent callback failure stays an error.
Go runner race does not instrument the generated application binaries.

The existing background queue/interval scheduler suite also passes normal/race.
Generator/SQLite migration native race passes with 92.5% total coverage (85%
gate), and CLI/generator source checks pass minimum v0.4.10. CI adds the generated
cron workflow to Linux standard/race jobs. The reachable-symbol vulnerability
gate passes fifteen binaries plus GORM source, including the generated cron
worker; imported/unreachable advisory findings remain reported. Sixteen-target
failure propagation explicitly tests cron-worker build/scan failures and passes,
as do compiler-cache and branch-flow self-tests. Core and cron adapter are
unchanged; their full suites/native scheduler race, full standard tests, remote
CI and browsers were not rerun here. The prior calendar/native coverage is below.
See [the generated entrypoint contract](../CRON.md#application-entrypoint).

2026-11-26: Optional cron scheduler verified locally.
CronTaskScheduler owns bounded five-field calendar registration in one explicit
IANA zone/UTC. It uses the pinned optional robfig/cron v3.0.1 parser/next-occurrence
calculation, without importing that dependency into the core. Existing task
callbacks are accepted. Source contracts verify ASCII/field/zone/name limits,
nil clock/context/callback rejection, empty/closed/late registration, no name
consumption on refusal, canonical isolated metadata, callback inspection,
coalesced registration-order execution, failure retention/remaining tasks and
invalid clock refusal. Tokyo daily, New York spring gap/fall overlap, leap day
and day-of-month/day-of-week alternative matching pass against real zone data.

Final v0.4.12 and minimum v0.4.10 both pass the executable with native application
race instrumentation, plus seven native Go parent tests in normal and race modes.
Native tests enter the concrete source factory emitted into the isolated app;
they supplement, rather than replace, the source text/nullability contracts.
They cover callback panic cleanup and subsequent loop reuse, close plus ordinary
or independent callback failure, sixteen concurrent sweeps while one callback
blocks, active metadata, single-loop enforcement, idle/active cancellation,
registry/clock-year bounds and a real timer reaching a calendar occurrence.
Clock samples are serialized; callbacks run outside the scheduler lock.

CI adds the contract script to Linux standard and race jobs. The dependency gate
now scans fourteen binaries (including the cron executable) plus GORM source;
reachable-symbol checks pass and imported/unreachable advisories remain reported.
The fifteen-target failure-propagation self-test includes cron build/scan refusal
and passes. Branch-flow self-test passes after the workflow edit. The optional
parser license notice is included. Core and CLI source remain unchanged; full
standard/core/CLI suites, remote CI and browsers were not rerun for this addition.
Cron remains process-local; clock data availability and a designated scheduler
or application-owned leader coordination remain deployment responsibilities.
See [calendar scheduling](../CRON.md).

2026-11-25: Outbox CLI batch controls verified locally.
`outbox:work --max-jobs` counts only acknowledged deliveries; `--stop-when-empty`
ends at an empty eligible poll, retaining delayed/leased/failed work. The controls
work in generated SQLite-only and portable SQL workers. Default work/once keeps
its previous API path. Explicit batch modes require an independent worker
capability marker; malformed counts, once conflicts and unsupported source fail
before compilation. Direct generated-worker preflight rejects invalid count,
empty-mode and once combinations before DB startup. Work/schema/admin commands
reset inherited batch variables.

All 29 Outbox/account-notice CLI cases pass with v0.4.12 in normal and Go runner
race modes across the complete guarded groups. Six new parent tests cover both
stores' empty/bounded/partial batches, future eligibility without attempts,
capacity release, handler failure and real DELETE-trigger acknowledgment failure,
waiting for independent producers, idle cancellation, invalid environment without
DB creation, stale-source rejection without compilation, ordinary old-entrypoint
compatibility, and heartbeat/drain interaction. A stop during drain acknowledges
the active delivery and leaves the next job untouched even below the limit.
Minimum v0.4.10 passes all new batch cases normally and with the Go runner race
detector; CLI/generator source checks also pass. Runner race instrumentation is
not instrumentation of the generated application binaries.

The existing background worker/scheduler CLI regression also passes normal/race,
including queue limits and process shutdown. Generator/SQLite migration native
race passes at 92.4% coverage (gate 85%). The reachable-symbol vulnerability gate
passes thirteen binaries plus GORM source; imported/unreachable advisory findings
remain reported. Fourteen-target failure propagation, compiler-cache and branch-
flow self-tests pass. Core and SQL adapter source are unchanged; native server-DB
delivery, full standard/core suites, remote CI and browsers were not rerun for
this CLI change. Prior four-backend native coverage is recorded below. See
[batch contract](../OUTBOX.md#bounded-batches-with-the-cli).

2026-11-25: Opt-in SQL Outbox drain verified locally.
`deliverOneDraining` / `runDraining` finish an accepted delivery after caller
cancellation or deadline while preserving context values. Claim still uses the
cancelable caller context and checks for cancellation before acceptance. The
existing two-field SQLJobHeartbeatOptions and cancel-on-stop heartbeat methods
remain unchanged. Renewal, ownership/expiry guards and per-job timeout apply
through acknowledgment/retry; parent cancellation never normalizes an
independent failure in drain mode. Polling stops before another claim once
cancellation is observed. This drains one accepted delivery, not the queue.

The CLI requires `--heartbeat --drain`, rejects unsupported source using a
separate capability marker before compilation, and resets inherited drain flags
for work/schema/admin operations. Direct generated-worker invalid mode and
drain-without-heartbeat are rejected before DB startup. All 23 top-level CLI
cases pass normally and with the Go runner race detector. The growing suite is
split into legacy and portable groups, each keeping the existing eight-minute
bound; an inventory guard rejects unclassified tests instead of omitting them.
New real-process cases cover continuous/once completion beyond the initial
lease, pending next job/attempt zero, capacity release, grace-enforced kill and
recovery, job timeout remaining an error and recovery, stale entrypoint refusal,
continued compatibility of ordinary heartbeat without the drain marker, and
inherited-mode isolation. Go runner race does not instrument application binaries.

Final-source SQLite, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 native application
race suites pass, including both MySQL affected-row modes and existing sixteen-
process capacity/delivery/restart tests. New contracts cover canceled acceptance,
lease extension through stop, preserved values, no next claim, durable handler
retry, own timeout, parent deadline, and foreign ownership even when the caller
uses the same error as its stop cause. Minimum Kinmokusei v0.4.10 passes the
new CLI cases plus heartbeat preflight/normal-stop cases in normal/race runner
modes and the SQLite native race suite, compiling the original two-field literal.
CLI/generator checks pass both supported compilers. Generator/SQLite migration
native race passes at 92.4% coverage (gate 85%). Thirteen binary targets plus
GORM source pass the reachable vulnerability gate; imported/unreachable advisory
findings remain reported. Fourteen-target failure propagation, compiler cache
and branch-flow self-tests pass. Core is unchanged; full standard/core suites,
remote CI and browsers were not rerun. Host/process stop bounds and cooperative
callbacks remain required. See [drain contract](../OUTBOX.md#draining-an-active-sql-delivery-on-shutdown).

2026-11-25: SQL Outbox CLI heartbeat verified locally.
`outbox:work --heartbeat auto|duration --job-timeout` explicitly selects renewal
in newly generated portable entrypoints. A separate heartbeat capability marker
rejects unsupported source before compilation. General flag validation also
precedes compilation; generated interval/lease validation precedes database
startup. Work/schema/admin commands reset inherited heartbeat and timeout
variables, retaining fixed-lease delivery when no flag is supplied.

The full existing Outbox/account-notice CLI suite and five new heartbeat cases
pass with Kinmokusei v0.4.12, both normally and with the Go integration runner's
race detector. New cases cover 1.3-second delivery under a one-second lease,
automatic/explicit intervals, bounded execution retaining attempt one, recovery
after expiry, default timeout, inherited configuration, invalid/empty/range and
incompatible arguments, old-entrypoint rejection without compilation, direct
entrypoint rejection without DB creation, and active SIGTERM shutdown after the
original lease has elapsed. Minimum v0.4.10 passes the new heartbeat cases in
normal and race runner modes; CLI/generator source checks also pass that minimum.
These runner race checks do not instrument the generated application binaries.

Normal caller cancellation is returned as the original caller sentinel even
when Go's signal context has a distinct cause; independent callback/renewal
errors remain errors. The SQLite adapter contract suite passes with native
application race instrumentation and minimum v0.4.10. It checks exact cancellation
identity, a custom cause immediately after claim without invoking the callback,
and simultaneous cancellation plus an independent handler error without losing
either error. Existing lease/capacity/restart and sixteen-process scenarios pass.
Server-database delivery was not rerun for this CLI change; its prior four-backend
verification is recorded below.

Generator/SQLite migration tests pass with native race instrumentation and
92.4% statement coverage (gate 85%; portable generator function 100%). Fixture
cache self-tests pass. The final-source dependency gate passes for thirteen
binaries plus GORM source; imported/unreachable advisory findings remain
reported. The fourteen-target failure-propagation self-test and branch-flow
self-test pass. The core is unchanged; full standard/core/coverage suites,
remote CI and browsers were not rerun. Drain-to-completion remains a separate
roadmap item. See [CLI options](../OUTBOX.md#heartbeat-options-for-the-cli).

2026-11-24: Opt-in SQL Outbox heartbeat verified locally.
SQLJobHeartbeatOptions, defaultSQLJobHeartbeatOptions, deliverOneWithHeartbeat
and runWithHeartbeat add periodic renewal with a per-job timeout. A joined
renewal worker owns rolling lease guards; expiry cancels execution independently
of a blocked database renewal. Normal callback completion waits for an in-flight
renewal under its existing deadline. Healthy handler failures follow durable
retry; uncertain renewal, lost ownership, maximum duration and caller cancellation
leave the lease for recovery, with no acknowledgment or immediate retry.

Final-source SQLite, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 actual suites pass
with native application race instrumentation. MySQL also passes with
clientFoundRows=true. Tests cover a 1.3-second delivery under a one-second lease,
a competing claim, retained token/attempt count and extended deadline, ordinary
handler-error retry, automatic interval, maximum-duration cancellation and a
foreign owner. A separate connection holds the guard past expiry; the callback
observes cancellation before releasing the lock blocking renewal. Caller
cancellation during delivery and an atomic-clock cancellation immediately after
claim cannot produce a successful callback/acknowledgment. SQLite injects a
renewal SQL failure and verifies its original error, retained lease/attempt and
later recovery. Invalid options/context/callbacks and empty polls do not deliver.
Idle runWithHeartbeat polling honors deadlines. Existing stage/renew/retry/failed
and sixteen-process producer/consumer/counter scenarios remain passing; those
process cases use the fixed-lease API, not sixteen concurrent heartbeat workers.

The final SQLite suite also passes with minimum Kinmokusei v0.4.10, including
native race and independent process checks. The existing reachable-symbol
dependency gate passes for thirteen binaries plus GORM source; unreachable and
imported advisory findings remain reported. Compiler-cache self-tests pass.
The core source is unchanged (latest 523 tests, implementation98.2% / raw89.1%),
so core/coverage/full standard tests, CLI integration, remote CI and browsers
were not rerun here. Default/generated CLI delivery remains fixed-lease; users
explicitly select heartbeat APIs. Drain-to-completion and external brokers remain
separate roadmap items. Custom clocks/handlers/drivers must honor their documented
concurrency and cancellation contracts.

2026-11-24: Portable SQL Outbox CLI verified locally.
The opt-in `make outbox --backend` writes a protocol v2 entrypoint using the
existing database kernel and optional SQL adapter. Existing outbox worker/schema/
failure/retry commands select it, and `outbox:discard` requires v2. Version 1
SQLite failure/retry remains supported; old entrypoints are refused for disposal
before compilation. General argument validation and environment resets protect
mode, cursor, limit and generation inputs. Generated adapter-specific validation
precedes kernel startup. No schema application or job-data migration is implicit.

Full Outbox/account-notice CLI integration passes with Kinmokusei v0.4.12,
including the existing SQLite delivery/retry/failure/signals/forced-stop cases.
New tests generate all four backend schemas without opening the database,
preserve existing files on refused/invalid generation, and exercise SQLite SQL
Outbox empty-once, independent producer delivery, failure JSON field bounds,
replay/disposal generation fencing, transactional capacity release and SIGTERM
idle shutdown. A compiler sentinel proves invalid disposal flags and a v1
entrypoint cannot start compilation. The Go integration runner passes normal
and -race runs; generated application binaries use the selected compiler's
ordinary build. This turn does not rerun server-DB delivery or the SQL adapter's
separate native race suites (their prior four-backend results remain above/below).

CLI and generator sources pass minimum v0.4.10 checks. The generated application
integration also passes with that compiler in normal and Go race runner modes.
Generator/SQLite migration tests pass with native Go race instrumentation and
92.4% total statement coverage (gate 85%; new generator function 100%). Compiler
cache self-tests pass after the fixture's dependency snapshot was expanded.
The reachable-symbol vulnerability gate passes for thirteen binaries and GORM
source (fourteen targets), now including the generated portable worker. Existing
imported/unreachable advisories remain reported. Self-tests reject worker build
or vulnerability findings and validate the expanded target count. Branch-flow,
shell syntax and changed-document links pass. Core source remains unchanged,
so full standard/core/coverage, remote CI and browsers were not run this turn.

2026-11-24: Portable SQL job outbox verified locally.
SQLJobOutbox uses the existing Job/OutboxOptions/Lease/Read/Failure contracts,
explicit independent schema, shared pinned capacity and a transactional occupancy
counter. SQLite, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4 actual integration
suites pass with native race instrumentation. MySQL also passes with
clientFoundRows=true. The initial MySQL column-level cross-column CHECK was
corrected to a table-level CHECK; final MySQL and minimum-compiler SQLite runs
use that DDL.

Tests cover missing schema/configuration, factory/input/context failures, business
and job rollback, binary payload and object snapshot retention, empty claims,
wrong/stale owners, exact expiry, non-shortening renewal, attempt-preserving
recovery, durable retry delay, delivery errors, final expired attempts and
metadata-only failure generations. Replay retains stable IDs, resets attempts
and rejects a stale receipt or a later failure generation. Generation-checked
disposal releases capacity and rejects duplicate/wrong receipts. SQLite triggers
suppress counter updates and acknowledgments to verify rollback and retained
ownership. MySQL-family non-InnoDB job tables are refused. A blocked producer
samples time after the guard lock; old MySQL/MariaDB REPEATABLE READ snapshots
cannot bypass capacity filled by another connection. Idle polling and caller
cancellation propagate errors.

For every backend, sixteen independent producers yield exactly five inserts and
eleven full errors at capacity five. A fresh process verifies rows and counter.
Sixteen independent consumers deliver five unique IDs, report eleven empty reads,
and acknowledge; another process verifies empty rows and counter. These are
application-process restart tests, not DB-server failover tests. Kinmokusei
v0.4.10 also passes the final SQLite suite, race and both process scenarios.
The fixed-clock fixture was aligned after its lock-wait clock advance before
final runs; this was a fixture correction, not a relaxed timing assertion.

The existing reachable-symbol dependency gate passes for twelve binaries and
GORM source (thirteen targets), on Go 1.26.11 / govulncheck v1.9.0. Imported or
unreachable advisories remain reported under that policy. Failure self-tests
check the count and reject SQL outbox build/finding failures. Ordinary CI gains
SQLite execution/race; the SQL backend workflow gains source path triggers and
server/race execution. Branch policy, shell syntax, workflow YAML/wiring and
changed-document links pass locally. Core source/coverage are unchanged (latest:
523 tests, implementation 98.2% / raw 89.1%). Full standard tests, remote CI,
portable CLI generation, external brokers and browsers were not exercised.

2026-11-24: Standalone Redis shared quotas verified locally.
The optional RedisRateLimitStore preserves the RateLimitStore contract for HTTP,
authentication and mail limiters. The cache and quota adapters now share one
bounded TLS/URL/pool/retry factory in adapters/redis-client. Core source hashes
remain identical to the previous 523-test baseline.

Actual Redis 7 plaintext-opt-in and TLS fixtures pass with native race builds.
Sixteen independent processes sharing a three-admission budget produce exactly
three allows and thirteen denials. Sixteen new keys at capacity five produce
five inserts and eleven capacity errors. Fresh processes verify retained budgets
and safe HTTP 429/Retry-After/no-store responses. Tests cover HMAC-only identity,
case/accent/normalization and framed tuple/prefix isolation, idempotent configure,
secret/capacity/active-policy conflicts, invalid input/context, close retaining
state, cancellation, CLIENT PAUSE deadlines and subsecond expiry. Decimal
addition/subtraction are checked against Redis TIME above 2^53, with exact
stored low bits and explicit int64 expiry overflow refusal.

Missing/deleted settings, malformed/oversized/unknown bucket state, wrong types,
external hash TTLs and full capacity fail closed. Expired buckets free capacity.
Evicting server configuration, actual OOM, forbidden CONFIG and script-write ACLs
are rejected; a command-restricted ACL successfully configures and consumes.
Untrusted CA and hostname mismatch produce certificate errors on configure and
consume for quotas, and configure/read for cache. Existing cache contracts and
its independent sixteen-process suite pass after the transport refactor.

The required Redis CI job now runs both suites. Dependency scans build eleven
binaries and inspect GORM source (twelve targets); the existing reachable-symbol
gate passes on Go 1.26.11 / govulncheck v1.9.0. Imported/unreachable advisory
findings remain reported under that policy. Self-tests reject quota build and
finding failures, and validate the updated target count. Branch-flow self-tests,
workflow YAML, shell syntax and changed-document links pass. Both adapters pass
source checking with the minimum compiler v0.4.10. That compiler also passes
the actual plaintext-opt-in cache/quota suites, native race instrumentation and
both sixteen-process admission/capacity scenarios.
The core suite/coverage were not rerun because core code is unchanged (latest:
523 tests, implementation 98.2% / raw 89.1%). Full standard tests, remote CI,
Redis server-data-loss/failover recovery and browsers were not exercised here.

2026-11-24: Standalone Redis cache verified locally.
The optional Redis module pins go-redis v9.23.0, requires Go 1.26.0 language/module
support and preserves the existing CacheStore API. TLS verification is required
by default; plaintext requires explicit opt-in and URI query overrides are
rejected. Pools/timeouts are bounded, command retries are disabled and dial
attempts are limited to one. Exact nanosecond expiry is encoded in bounded
versioned records; physical Redis TTL rounds up to milliseconds without Duration
overflow. Prefix/namespace lengths make their key framing unambiguous.

Real isolated Redis 7 plaintext-opt-in and TLS suites pass with race-instrumented
executables. Tests cover nil/invalid input before clock work, configuration-secret
redaction, binary/empty/maximum values, key identity and tuple/prefix isolation,
malformed/oversized/wrong-type records, exact expiry equality, physical TTL,
maximum-Duration rounding, observed cancellation and a caller deadline during
CLIENT PAUSE. A read-only ACL user can read but cannot mutate; invalid credentials
return errors. Sixteen independent producers and a restarted process share data.
Close/remove preserve ownership and idempotence. Invalid CA and hostnames fail
with certificate errors on both configure and read, rather than becoming misses.
The minimum compiler v0.4.10 also passes the actual plaintext-opt-in suite,
including native race instrumentation and sixteen producer processes.

The Docker runner creates only owned loopback-only servers and private test
certificates. Certificate copying avoids host bind-mount requirements; the server
runs under its image's Redis user. The required CI test gate now depends on the
Redis job's success. Dependency scans cover ten distributions and GORM source;
the existing reachable-symbol vulnerability gate passes. Failure self-tests
expect eleven targets and reject Redis build/finding failures.
The core source/coverage filter are unchanged, so core/race/coverage were not
rerun (latest: 523 tests, implementation 98.2% / raw 89.1%). Full standard tests,
remote CI and browsers were not run for this optional-adapter feature.

2026-11-24: Portable SQL cache verified locally.
The optional `adapters/sql-cache` module implements the existing CacheStore
contract with separate explicit migrations, binary namespace/key/value storage,
shared capacity, read-only lookup and wrapper-owned close semantics. Mutations
lock the shared settings row before clock/cleanup/capacity checks; server writes
request READ COMMITTED and MySQL-family tables must be InnoDB.

The native executable fixture passes with a race-instrumented binary on SQLite,
PostgreSQL 17, MariaDB 11.4 and MySQL 8.4. Every backend admits exactly five of
sixteen independent writers, preserves data after process restart, permits
replacement at capacity and permits a new key after removal. The MySQL fixture
also passes with clientFoundRows enabled. Owned loopback-only server containers
were stopped and removed after the tests.

Contracts cover separate pools, empty and arbitrary binary values, 64 KiB limits,
case/accent/normalization identity, injection-shaped keys, namespace/key tuple
separation, exact TTL equality, clock/expiry bounds, persisted settings conflicts,
validation before clock access, observed read cancellation, typed JSON/HTTP,
writer-lock clock sampling, close ownership and storage-error propagation.
SQLite additionally verifies read-only hits, corrupt expiry/oversized-value
rejection and suppressed insert/delete rollback, including expired-row cleanup.
MySQL-family fixtures reject MyISAM configuration before reads or mutations.
The complete SQLite fixture also passes on the minimum compiler v0.4.10.

The dependency gate builds/scans nine distributions including the new cache
fixture plus GORM source and passes the existing reachable-symbol policy.
Gate self-tests assert ten scan targets and reject cache findings/build failures.
Workflow syntax and branch-flow self-tests pass; Linux/race and server-backend CI
steps now include the new fixture. The core source and coverage rules are
unchanged, so core/race/coverage were not rerun (latest baseline: 523 tests,
v0.4.12 implementation 98.2% / raw 89.1%). Full standard end-to-end tests, remote
CI and browsers were not run for this adapter feature.

2026-11-23: Bounded worker execution verified locally.
`JobWorker.runJobs` and `queue:work --max-jobs` process a bounded number of
successful jobs without taking the next item. Six new core tests cover FIFO
continuation, validation before dequeue, retry counting, terminal failure/history,
idle cancellation and cancellation after the final successful handler.
The complete 523-test core suite passes normal/race checks with v0.4.12:
implementation coverage 98.2%, raw emitted-Go 89.1%, with the 98% gate unchanged.
All 523 core tests also pass normally on the minimum v0.4.10: implementation
98.1%, raw 93.1%. The queue example runs on both versions, and the CLI source
checks on v0.4.10.

The full worker/scheduler CLI integration passes normally and under the race
detector. It exercises the actual generated worker's one-shot/bounded modes,
failure propagation, inherited-limit override, malformed/conflicting flags,
legacy entrypoint rejection and existing cooperative/forced signal shutdown.
An initial run concurrent with the core race suite exceeded the existing five
minute integration deadline. The isolated retry passes that unchanged deadline
in both modes (241 seconds normal, 89 seconds race). No test deadlines changed.
Independent CLI/SQLite migration tests pass with race detection and generator
coverage 92.4%, retaining the 85% gate. The complete standard end-to-end suite,
remote CI, browsers and server databases were not rerun for this feature; the
preceding standard-suite baseline is recorded below.

2026-11-23: Published dependencies unblock complete v0.4.12 validation.
Generated applications now pin kinmokusei-log v0.2.1. The actual Vasest v0.1.1
runner and km-validate v0.3.0 pass 50 HTTP and 12 validation cases; an intentional
failure correctly fails the CLI. Tagged release sources are copied unchanged
into isolated integration fixtures. No unpublished dependency correction is used.

The complete standard suite passes with SQLite, React builds, race detection and
both real-library integrations enabled. All 517 core tests pass: implementation
coverage 98.2%, raw emitted-Go 89.1%, with the 98% threshold unchanged. Generator
coverage is 92.4%, above the unchanged 85% threshold; independent CLI/race and
real SQLite migration checks pass. GORM/race, generated GORM models, SQL session,
SQL quota and SQL account SQLite integration pass, including quota/account
independent-process and restart scenarios. Updated session and quota examples
also pass on the minimum v0.4.10. Generated logging rejects a missing Application
through Result; nullable Flash/transaction results are checked before use.
The server GORM repository fixture also passes source checking with explicit
nullable lifecycle hooks; its server database execution was not run.

The dependency gate scans all eight built distributions and GORM source and
passes its reachable-symbol vulnerability policy. Gate failure-handling and
branch-flow self-tests pass. CI install pins now select v0.4.12, and ordinary
push/PR validation includes pinned Vasest v0.1.1 as well as km-validate v0.3.0.
Remote CI, real server databases and browser automation were not run here.

The dated entries below record earlier migration stages; their blockers and CI
pins are superseded by this latest result.

2026-11-23: Compiler-generated non-null panic counters distinguished from implementation.
The coverage filter recognizes only an implicit parameter/result/storage guard's
pure nil-check AST and complete literal compiler diagnostic with a Kinmokusei
source position. It excludes the panic body, retaining the surrounding condition,
constructor assignments, native implementation, ordinary error/panic paths and
explicit source non-null assertions. Line/column containment preserves application
statements on the same line; another file's counters and shadowed `panic`/`nil` names
are retained. Unknown forms stay counted. The required threshold remains 98%.

Comparison using the same saved raw profiles:

| Compiler | Raw emitted Go | Previous implementation filter | Corrected implementation filter |
| --- | --- | --- | --- |
| v0.4.10 | 93.1% | 98.1% | 98.1% |
| v0.4.12 | 89.1% | 94.3% | 98.2% |

For v0.4.12, exactly 358 unexecuted generated panic counters were removed.
The retained profile still has the identical 8,519 executed statements; native
business/constructor counters were not removed. The minimum-version profile is
unchanged. Raw files/counts remain intact. Filter self-tests additionally cover
source validation/panics, malformed diagnostics, conditional Result checks,
shadowed builtins, partial/same-line spans and malformed profile ranges.

Fresh full core runs pass all 517 tests, the 98% gate and race detector on both
versions: v0.4.12 implementation 98.2% / raw 89.1%, v0.4.10 implementation 98.1% /
raw 93.1%. Standalone compiler interoperability probes also pass on v0.4.12,
including rejection of opaque generic writes/reflection. No production framework
functions or test thresholds changed for this measurement correction.

The standard suite then exposed an HTML runtime probe reading a failed Result's
payload. The probe now checks its error and preserves rendering/escaping assertions.
Supported Go1.26.11 rendering and unsupported Go1.26.10 rejection both pass on
v0.4.10 and v0.4.12. Public kinmokusei-log latest/main still resolves to v0.2.0,
whose unchecked `stderr` Result remains an upstream migration prerequisite.
A fresh standard suite with SQLite/frontend/race flags passes initial source checks,
executable examples, SQLite components, core gate/race and the corrected HTML
runtime probe; it then stops in the generated API workflow at that public log
library diagnostic. It uses no dependency replacement. Vasest's previous failure
remains tracked separately; this change did not rerun its full integration.
Minimum/CI stay v0.4.10 until the full suite passes with released dependencies.
Remote CI, real server databases and browser automation were not run here.

2026-11-22: SQL account adapter native boundaries verified locally.
Account/TOTP/pending-setup/recovery lookups now return explicit nullable records.
`SQLAccountEventRead.lease` is nullable for an empty claim; renew/ack/retry validate
an optional lease before storage. Transaction-owned setup/change/backup/renewal
receipts use optional local state but successful public Results require a receipt.
Audit and notification bindings are captured immutably for the transaction.
Factories, delivery callbacks, current credentials, MFA setup/verifier and secret
resolver configuration reject omissions through Result errors.

The native example checks each claim before lease access, snapshots captured MFA
receipts, and uses checked channel receives for concurrent results. Failure paths
discard invalid Result payloads and retain persisted-state/proof/rollback assertions.
Core store callback arguments remain required; malformed native credential/factor
objects test their runtime validation instead of constructing an impossible null
required argument. Sixteen configuration cases run before schema installation,
assert their validation errors and verify the clock was not sampled.

The v0.4.12 SQLite integration passes with a race-instrumented program, including
MFA enable/replace/disable, backup single use, atomic audit/notice rollback, lease
renewal, failure administration, and all independent-process/restart scenarios.
The generated account-notice and Outbox CLI suite passes on v0.4.12 with released
dependencies and no local log-library replacement. The complete SQLite and generated
account-notice/Outbox CLI suites also pass on the minimum v0.4.10. The core source and coverage
filter are unchanged; the preceding v0.4.12 94.3% implementation / 89.1% raw report
and failed 98% gate still apply. Public log/Vasest compatibility remains pending,
and minimum/CI remain v0.4.10. Real server databases and remote CI were not run.

2026-11-22: Complete core functional migration and generated-source boundaries verified locally.
All 517 core tests pass normally and under the race detector with v0.4.12.
Missing Context/application/profile/view/flash,
request-input and validation callbacks now reach Result/configuration rejection
without a required-value panic. Native source checks cover missing staged-input
readers/constructors and all public validated-request configuration modes before
any application callback. `SessionManager.current(null)` rejects without storage;
`createAuthenticationCallback` and `createRequestHandler` connect nullable standard
methods to middleware/routes with required Context arguments. INSTANCE values use
`serviceInstance(value)`; factory registrations use `value: null`, preserving scalar
zero instances and rejecting conflicting configuration.

All thirty initial source checks and the standard executable examples pass on
v0.4.12. Notes passes its complete SQLite, credential/session/CSRF, audit, recovery,
mail-notice, maintenance and cross-process scenarios. Seeder/factory, notification
jobs, Outbox, shared rate-limit and shared-cache integrations pass. Generated Entity
CRUD, implicit transactions, related reads and optimistic concurrency pass,
including missing Entity/transaction callbacks. Notes source checks and generated
Entity execution also pass on the minimum v0.4.10. The actual km-validate integration
passes on v0.4.12.

The final v0.4.10 core normal/race suite passes the unchanged implementation gate:
98.0%, raw emitted-Go 93.1%. The v0.4.12 core functional suite passes but its unchanged
implementation profile is 94.3% (raw 89.1%), below the required 98%. Inspection finds
358 uncovered retained statements in blocks containing generated non-null guards;
compiler-inserted checks also occur inside constructors/native implementations.
No coverage exclusions or thresholds were changed. This remains a failed gate,
not a successful full v0.4.12 suite.

Released kinmokusei-log v0.2.0 blocks generated app compilation on v0.4.12 at its
unchecked Result in `stderr`. Its unpublished local source correction was copied
into an isolated verification dependency; no release pin or dependency source was
changed. With that explicit test-only replacement, API/HTML/React feature workflows,
including React concurrent-process persistence, rollback/restart and receipt
retention, pass. Generated frontend/HTML/request presets also pass in that setup.
The final generator suite passes with race detection and 92.4% coverage. These
results do not establish released dependency compatibility. Actual Vasest
integration remains blocked by its CLI's raw/verified text-contract diagnostics.
The minimum and CI pin stay v0.4.10; remote CI, real server databases and real
browser automation were not run for this migration. Additional CLI checks found
remaining SQL account adapter lease/lookup/audit/MFA nullability errors; account
notice CLI is still blocked on v0.4.12. Generated database lifecycle and all server
dialect source/startup rejection checks pass with the test-only log replacement.
Frontend/background retries also exposed repeated-build timeouts. The shared
private test compiler cache now hashes imported local source and dependency
manifests/locks, keeping each real child execution and all test deadlines while
reusing builds with identical inputs. Cache self-tests verify import/Go/manifest
invalidation, entrypoint separation, symlink rejection and refusal to cache
untracked Go embedded data. Frontend and background CLI retries pass with the
same deadlines. Watch's real HTTP fixture passes after resolving the test-only
log replacement before starting the watcher; changes during the initial build
had caused an extra rebuild. Asset CLI and migration blueprint checks pass too.
The shared cache also passes the complete minimum-version Outbox CLI suite and
the HTML preset normal/race tests, including broken runtime templates.

2026-11-21: Migration output and server test-fixture boundaries verified locally.
`writeMigrationBlueprint` accepts missing up/down callbacks via
`MigrationBlueprintCallback | null`. Rejected configuration runs neither callback,
creates no output and preserves existing output. `SQLServerTestOptions` explicitly
allows a missing administrator; callback metadata is checked before required reads.
Context/cancellation/backend/configuration validation retains its order, before
project-path access, DSN/URL builders, target connections or DDL. Valid paths use
a checked administrator without changing borrowed-pool ownership and cleanup.

Native source contracts verify missing administrators and blueprint callbacks
before builders or callbacks. Go regressions verify callback omission cannot
replace an existing reviewed artifact or create a new one. Missing administrator/
source/URL callback configuration rejects even when the project path is absent,
with no builders, DDL, transaction or administrator closure. Existing generated
name/target identity, migration failure, drop retry and error/cleanup tests remain.

Two hundred eighty targeted tests pass normal/race checks on v0.4.12. The complete
v0.4.10 core normal/race suite passes: implementation coverage 98.0%, raw emitted-Go
coverage 93.4%, unchanged 98% gate and exclusions. Migration blueprint CLI compile/
verify integration and PostgreSQL/MariaDB/MySQL server-fixture source checks pass
on v0.4.10, as do all thirty initial source checks. Server fixture execution uses
in-process driver probes; no real server database was created for this change.
Full v0.4.12 runtime/generated-app/dependency migration remains incomplete,
including `current(nil)`; minimum/CI stay v0.4.10. Remote CI and real browsers
were not rerun for this change.

2026-11-21: Typed event listener and security-audit configuration verified locally.
`EventDispatcher.on<T>` accepts `EventListenerCallback<T> | null` and rejects a
missing listener before registering its name/type. A corrected registration can
use another payload type under that name; missing later listeners leave existing
order/type bindings untouched. Native typed payload storage and required callback
arguments are retained. Name validation still precedes listener validation.

Security-auditor factory callback metadata is checked before required reads;
its optional clock input uses `TimeSource | null` for Result rejection. Missing
append/clock or invalid keys do not sample time or append. Invalid action/outcome/
source inputs stop before timestamp sampling. A corrected valid event samples
once and appends once. Existing HMAC domains, private references, metadata bounds,
UTC timestamps, concurrency and backend-error identities remain unchanged.

Native source contracts verify rejected listener name/type reuse and a missing
audit clock before storage. Go regressions cover rejected initial/later listeners,
corrected delivery order/type safety and no clock/append for rejected audit input.
Two hundred seventy targeted tests pass normal/race checks on v0.4.12, including
all event/security-audit tests, event fake and the preceding regression set.
The complete v0.4.10 core normal/race suite passes: implementation coverage 98.0%,
raw emitted-Go coverage 93.5%, unchanged 98% gate and exclusions. Event, feature-
testing and fake examples run on v0.4.12. Generated SQLite API event/commit workflow,
notes credential/audit/security and cross-process scenarios, and all thirty
initial source checks pass on v0.4.10. Full v0.4.12 runtime/generated-app/dependency
migration remains incomplete, including `current(nil)`; minimum/CI stay v0.4.10.
Remote CI, server databases and real browsers were not rerun for this change.

2026-11-21: HTTP authentication and named-policy configuration verified locally.
Application/group verifier and authorization configuration explicitly accept
`AuthenticationCallback<T> | null` and `AuthorizationCallback<T> | null`.
Missing callbacks fail before authentication setup or middleware registration;
key/challenge validation retains priority. `authorizeAbility` accepts a missing
PolicySet for Result rejection. Policy definition rejects a missing rule without
reserving its name; a missing policy request fails before rule execution.
Invoked callbacks keep required Context/principal arguments and native T
contracts, including direct verifier method references.

Native source contracts reject all application/group callback/catalog omissions,
missing rules and missing policy Context, then define the same ability and execute
a verified-string protected group with one verifier/policy invocation. Go regression
coverage repeats rejected registration followed by valid application/group pipelines:
401 skips policy/routes, 403 skips routes, and 200 executes the allowed route once.
Existing unknown-ability denial, operational failures, committed responses,
cancellation, concurrent rules and request-scope cleanup tests remain intact.
The source scenario installs its valid middleware on the group; parent middleware
must be installed before creating a group that should inherit it.

Two hundred sixty targeted tests pass normal/race checks on v0.4.12, including
all HTTP authentication and PolicySet tests plus the preceding regression set.
The complete v0.4.10 core normal/race suite passes: implementation coverage 98.0%,
raw emitted-Go coverage 93.5%, unchanged 98% gate and exclusions. The authentication/
policy example runs on v0.4.12. Generated SQLite API/HTML feature workflows and
all thirty initial source checks pass on v0.4.10. Full v0.4.12 migration remains
incomplete, including `current(nil)`, other runtime callbacks and generated-app/
dependency boundaries; minimum/CI stay v0.4.10. Remote CI, server databases and
React/browser workflows were not rerun for this change.

2026-11-21: Idempotency configuration and callback lifetime verified locally.
Store claim/load/complete and business work explicitly allow missing callbacks
for Result rejection. Concrete transaction callback metadata is checked before
required reads. Invalid configuration enters neither transaction nor receipt/
business work; operation/key validation order and native T contracts are retained.

A per-invocation atomic lifecycle admits one transaction callback, rejects repeats
without a second claim/work, and closes it on return or escaping panic. Retained
callbacks after skipped/begin-failed/success/work-failed/panicked execution cannot
restart storage or business work. Premature transaction return rejects results
without reading unfinished callback state or classifying it as committed success;
a resumed claim/work stops before further stages when it observes closure.
Existing claim/load/work/complete/rollback failures and committed delivery errors
remain distinct. The adapter still owns synchronous execution, rollback and
cancellation; the guard cannot undo already running work or an invalid commit.

Go regressions cover all six missing callback positions without side effects,
late callbacks across exits, concurrent repeated entry, premature return while
claim/work is blocked, original panic/error identity and swallowed panic rejection.
Native source contracts verify missing typed configuration before transaction or
storage work. The class/struct native fixture now explicitly models an absent
stored class and preserves checked receipt construction on load.

Two hundred forty-seven targeted tests pass normal/race checks on v0.4.12.
The complete v0.4.10 core normal/race suite passes: implementation coverage 98.0%,
raw emitted-Go coverage 93.6%, unchanged 98% gate and exclusions. Native class/
struct idempotency fixtures run on both versions. Generated SQLite API and HTML
feature workflows pass on v0.4.10, including repeat/conflict/transaction and
post-commit delivery behavior. All thirty initial source checks pass on v0.4.10.
Full v0.4.12 runtime/generated-app/dependency migration, including `current(nil)`,
remains incomplete; minimum/CI remain v0.4.10. Remote CI, server databases,
React/browser workflows were not rerun for this change.

2026-11-21: SQL seeding and typed fixture boundaries verified locally.
Seed runners accept a missing database for explicit Result rejection. Concrete
seed/migration callback metadata is checked before required callback reads, across
the entire batch, including inactive environment seeds and later migration entries.
Invalid batches perform no callbacks, BeginTx or fixture-connection opening.

Factory make/persist configuration and inspection explicitly allow missing
callbacks for rejection, including for zero rows. Validation produces a typed
internal callback configuration; row generation and inspection keep native T
contracts without opaque generic erasure. Direct insertion retains caller-owned
completion; test factories retain rollback-only success/failure/cancellation.
Native source contracts verify missing configuration precedes row work/storage,
and verified Japanese strings survive make/persist/inspection inside one SQLite
transaction with zero persisted rows after rollback. Fixture closure is checked
on success and deferred cleanup also covers early failures. Go regressions cover
one-sided missing callbacks, zero counts and later/inactive invalid batch entries.

Two hundred thirty-seven targeted tests pass normal/race checks on v0.4.12,
including all SQL seed/factory/SQLite fixture tests and the preceding regression
set. The complete v0.4.10 core normal/race suite passes: implementation coverage
98.0%, raw emitted-Go coverage 93.7%, unchanged 98% gate and exclusions. Generated
seeder integration passes on v0.4.10: repeatable writes, explicit environment
selection, production exclusion and temporary SQLite database isolation/cleanup.
All thirty initial source checks pass on v0.4.10. Full v0.4.12 migration remains
incomplete, including `current(nil)` and other runtime/generated-app/dependency
boundaries. Minimum/CI remain v0.4.10. Remote CI, server databases and real
browsers were not rerun for this change.

2026-11-21: SQL transaction and after-commit configuration boundaries verified locally.
Direct and rollback-only transaction work explicitly accept
`SQLTransactionCallback | null`; event work uses
`SQLTransactionEventsCallback | null`. Missing work fails before pool access or
BeginTx, preserving the existing context/callback validation order. Event scopes
accept a missing database or dispatcher for Result rejection; SQL installation
helpers reject a missing Kernel before registration. Required callback arguments
and native generic event payload contracts remain intact.

Rejected scope configuration does not consume the scope or discard/call pending
events and jobs. A corrected execution commits and delivers each pending effect
once; completed scopes remain single-use. Native source contracts exercise these
missing inputs before storage/work, then verify the scope still accepts capture.
Go regressions verify no BeginTx/work/delivery on rejection, retained job snapshot,
commit-before-listener ordering and no scope reuse. Existing failure, panic,
cancellation, rollback and post-commit delivery-error tests remain unchanged.

Two hundred twenty-five targeted tests pass normal/race checks on v0.4.12,
including SQL connection/provider/transaction/after-commit tests and the prior
Outbox/mail/job/cache/quota/authentication/session regressions. The complete
v0.4.10 core normal/race suite passes: implementation coverage 98.0%, raw emitted-Go
coverage 93.8%, unchanged 98% gate and exclusions. Generated Entity repository
CRUD and the SQLite API feature workflow pass on v0.4.10, including multiple
repositories, transaction rollback and commit-only delivery. Notification-job
and SQLite Outbox integration also pass. All thirty initial source checks pass
on v0.4.10. Full v0.4.12 core/generated-app/dependency migration, including
`current(nil)`, remains incomplete; minimum/CI stay v0.4.10. Remote CI, server
databases, other workflow presets and real browsers were not rerun for this change.

2026-11-20: Outbox boundary validation and lease snapshots verified locally.
Completion, retry and renewal accept missing leases for explicit Result rejection;
validation returns a checked lease before opening a transaction or sampling time.
Missing delivery callbacks and invalid runner configuration fail before claiming
jobs. Database/clock factory inputs explicitly allow configuration rejection.
Cancellation still precedes lease validation, and renewal continues to authorize
only persisted ID/token/state/expiry, ignoring caller job and attempt metadata.

`OutboxLease` copies constructor job input and returns independent copies.
Owner-only receipts may omit the job; `job()` returns `Job | null`, while claim
and renewal results carry validated jobs. Native source contracts cover missing
inputs before clock/storage access and both directions of snapshot isolation.
Go regressions verify rejection leaves pending jobs, attempts, lease tokens and
expiry unchanged even when an existing owner would be eligible for reclaim.

Two hundred nine targeted tests pass normal/race checks on v0.4.12, including
all Outbox tests and the previous mail/job/cache/quota/authentication/session
regressions. The complete v0.4.10 core normal/race suite passes: implementation
coverage 98.0%, raw emitted-Go coverage 93.9%, unchanged 98% gate and exclusions.
SQLite Outbox and notification-job integration pass on v0.4.10. Generated Outbox
and account-notice CLI normal/race tests pass, covering persistent jobs, failure
administration, signal cancellation, reclaim and forced shutdown. All thirty
initial source checks pass on v0.4.10. Full v0.4.12 core/generated-app/dependency
compatibility, including `current(nil)`, remains incomplete; the minimum and CI
pin stay v0.4.10. Remote CI and server databases were not rerun for this change.

2026-11-20: Mail and notification boundary validation verified locally.
Missing messages, notifications, attachments, matchers, HTML templates, workers,
dispatchers and private-mail brokers return Result errors. Missing send/load
callback metadata is checked before required reads. Standard mail/notification
adapter callbacks accept nullable inputs and reject them even when called directly.
Validation returns checked messages for copying, rendering, encoding and dispatch.

Mutable attachments use `MailAttachmentInput[]`; reset recipient registry input
uses `PasswordResetRecipientInput[]`. Both aliases describe nullable elements so
missing cells can be rejected without a non-null read panic. Native contracts
cover mixed valid/null lists, atomic attachment rejection, no adapter delivery,
no recipient lookup or proof issuance for missing configuration, no history
mutation and no frozen channel registration. Go regression tests additionally
verify that invalid notifications do not consume injected failures and that a
later valid delivery still succeeds. Existing SMTP tests use loopback STARTTLS;
no external message is sent.

One hundred eighty-seven targeted tests pass normal/race checks on v0.4.12,
including the preceding job/cache/quota/authentication/session regressions.
Notification, password-reset, feature-testing and fake examples compile and run
on v0.4.12. The complete v0.4.10 core normal/race suite passes: implementation
coverage 98.0%, raw emitted-Go coverage 94.0%, unchanged 98% threshold and exclusions.
Notes reset/recovery mail and cross-process security scenarios, SQLite Outbox and
notification-job integration pass on v0.4.10. All thirty initial source checks
pass on v0.4.10. Full v0.4.12 compatibility remains incomplete, including the
existing `current(nil)` boundary and generated-application/dependency migration.
The minimum compiler/CI pin remains v0.4.10. Remote CI and server databases were
not rerun for this change.

2026-11-20: Job and scheduling boundary validation verified locally.
`JobQueue.take` returns `Result<Job | null>`. A missing or malformed taken job
reaches its existing validation Result error before handler lookup, retry or
failure recording. Queue callback metadata is validated before required reads.
Memory/fake enqueue, the enqueue helper and after-commit capture explicitly reject
missing Job inputs before insertion/capture; concrete take methods and raw enqueue
callbacks retain required Job values. Failed-job storage rejects missing records.
Outbox stage/claim/renew and notification-job construction use the checked Job
returned by validation while preserving the existing limits and error ordering.

Worker handlers, fake matchers, scheduler clocks and scheduled callbacks accept
explicit missing configuration for rejection. New native source contracts cover
missing inputs, one take/no handler/retry/record on an absent job, and unchanged
failed/fake history. Invalid scheduled registration does not sample its clock or
reserve its name; snapshot does not execute it, and a later valid registration
executes only when due. Go regressions cover nil/name/payload take failures before
retry and failure sinks, no dequeue during retry configuration, and unchanged
clock/name state after rejected scheduler registration.

One hundred forty-two targeted tests pass normal/race checks on v0.4.12,
including queue lifecycle/concurrency, retry/error/cancellation, after-commit job
delivery, fake job assertions, schedule ordering/overlap/inspection and prior
cache/quota/authentication/session regressions. Executable queue, scheduler,
feature-testing and fake examples also pass on v0.4.12. The complete v0.4.10 core
normal/race suite passes: implementation coverage 98.0%, raw emitted-Go coverage
94.1%, unchanged 98% threshold and exclusions. SQLite Outbox and notification-job
integration pass. Generated job/task registration and worker/scheduler CLI
normal/race tests pass with v0.4.10 for application compilation, covering execution,
task inspection, signal/active shutdown, unrelated failure preservation and forced
termination. All thirty initial source checks pass on v0.4.10.

The existing `current(nil)` issue and other nullable callback/runtime, generated
application and dependency boundaries still block full v0.4.12 compatibility.
The minimum compiler/CI pin remains v0.4.10; no tests or gates were removed.
Server databases and remote CI were not rerun for this change.

2026-11-20: Cache and quota boundary validation verified locally.
`CacheStore.get` returns `Result<CacheRead | null>`; missing descriptors reach the
existing Result error instead of fallback or decoder execution. A miss retains
the supplied fallback, while an empty hit still reaches the decoder. Missing
get/put callback metadata is validated before use, and `CacheDecoder<T> | null`
allows the existing missing-decoder error before lookup. Memory clock setters
and SQLite cache/quota factories explicitly reject absent clocks/databases;
construction does not sample clocks or perform SQL.

`RateLimitStore.consume` returns `Result<RateLimitDecision | null>`; validation
produces a required decision before downstream access. A missing/inconsistent
decision stays an error rather than permission or a 429 response. Application/
group key callbacks explicitly allow missing input for registration rejection;
authentication/mail-budget factories validate missing consume callbacks without
storage work. Source contracts return absent cache/quota results and assert
existing errors, no decoding/route admission, and no unintended Retry-After.
Go regressions cover descriptor/miss/empty-hit distinctions, decoder refusal
before reads and factory refusal without callback effects. Standard adapters,
shared-cache HTTP lookup and notes reset-request quota callbacks were updated.

One hundred sixteen targeted tests pass normal/race checks on v0.4.12, including
cache/SQLite configuration, TTL/capacity/restart/lock waits, authentication/mail
budget ordering/concurrency, prior authentication/session regressions, and local/
fake storage path/symlink/size/cancellation checks. Executable cache, local-storage
and fake examples pass on v0.4.12, including checked native JSON values.
The complete v0.4.10 core normal/race suite passes: implementation coverage
98.1%, raw emitted-Go coverage 94.3%, unchanged threshold and exclusions. Notes
SQLite security/cross-process workflows, shared-cache/shared-rate sixteen-process
competition, and the SQL-rate adapter SQLite contracts/process-restart suite
also pass. All thirty initial source checks from the main script pass on
v0.4.10. Server databases and remote CI were not rerun.

The existing `current(nil)` diagnostic and other runtime/generated-app/dependency
boundaries still prevent full v0.4.12 compatibility. The minimum compiler and CI
pin remain v0.4.10; no tests or gates were removed.

2026-11-20: Session adapter results and revocation validation verified locally.
`SessionStore.create/load/rotate` return `Result<Session | null>` so incomplete
Go results can reach the existing missing-session Result error. Record validation
returns a checked, required Session before field access or cookie issuance.
Request cancellation is still checked first after callbacks. New regression
cases cover missing create/load/previous/rotated records, cancellation precedence,
no cookie issuance and no downstream rotation/cleanup after an absent input.
Memory and SQL adapters expose matching callbacks while concrete store methods
retain required results. Callback metadata validates incomplete configurations
without invoking callbacks; session options retain validation precedence.

Session mutation methods explicitly reject missing contexts. Bulk revocation
likewise validates absent manager/credential-session inputs and its callback,
then refuses missing contexts before authentication or deletion. Native source
contracts verify these refusals without downstream work. Real source HTTP routes
return `ok(null)` from session adapters and reach a custom Result error handler
with the existing error, issuing no Cookie. Factory regressions assert no
callback side effects.

Seventy-two targeted tests pass normal/race checks on v0.4.12, including existing
session lifetime, rotation/fixation, invalid snapshots, cookie policy, capacity,
concurrency, revocation and prior authentication/password/DI/log regressions.
The complete v0.4.10 core normal/race suite passes: implementation coverage
98.1%, raw emitted-Go coverage 94.5%, unchanged threshold and exclusions. Notes
SQLite security/cross-process workflows, the SQL-session SQLite integration and
the generated API session fixture also pass on v0.4.10, including direct
`manager.current`/`authenticate` callbacks, login CSRF, renewal and old-ID refusal.
All thirty initial source checks from the main test script also pass on v0.4.10.

The v0.4.12 diagnostic for `TestSessionCookieLookupAndCommittedCancellation`
still fails at Go `SessionManager.current(nil)` with a non-null parameter panic.
That complete test remains in the minimum-version suite; it is outside the
targeted latest-version subset above. Read methods retain their required Context
callback type for existing authentication registrations. Resolving that boundary
and other runtime/generated-app/dependency contracts remains necessary before
claiming full v0.4.12 compatibility. No tests or gates were removed, and the
minimum compiler/CI pin remains v0.4.10. Server databases and remote CI were not
rerun for this change.

2026-11-20: Role, TOTP and authentication attribute contracts verified locally.
Role and TOTP load callbacks explicitly return nullable snapshots. Missing role
records preserve the invalid-record Result error before authorization, policy or
replacement; absent TOTP factors return `authenticationRequired()` before clock
sampling or atomic consume. Concrete callback metadata validates incomplete Go
configurations before reading required callbacks. Role authorization/validation
and the TOTP clock accept explicit missing inputs for factory rejection. TOTP
option validation keeps precedence over callback checks.

`SessionAttributeStore.get` returns `Result<SessionAttributeRead | null>`.
Credential-bound sessions and recent authentication preserve their existing
errors for a missing descriptor, separate from a descriptor with `found() ==
false`. Their factories validate managers/credential sessions, attribute
callbacks and version readers without invoking callbacks. Rotation and recent
authentication explicitly reject missing contexts before touching storage;
the credential authentication method retains its required Context argument for
direct route-callback use. Source contracts exercise these early refusals and
assert no downstream work. Existing Go factory tests assert no callback effects.

Fifty-four targeted tests pass normal/race checks on v0.4.12, including role
authorization ordering/CAS, RFC TOTP vectors and atomic replay refusal,
credential-session invalidation/failed preparation, recent-proof session/subject/
secret binding, expiry and concurrent rotation, plus prior password/DI/log
regressions. The complete v0.4.10 core normal/race suite passes: implementation
coverage 98.1%, raw emitted-Go coverage 94.7%, unchanged 98% threshold and
exclusions. Notes security/cross-process SQLite workflows, SQL-account
SQLite/race with all existing sixteen-process competition phases, and the SQL
session SQLite integration also pass. All thirty initial source checks from the
main test script pass on v0.4.10, covering core, CLI/generator, examples and native
fixtures. Adapters and source examples declare the
matching nullable results and check snapshots before using them.

Other runtime boundaries, generated applications and dependencies still need
v0.4.12 migration; the minimum compiler and CI pin remain v0.4.10. Server
databases and remote CI were not rerun for this change.

2026-11-20: Password and recovery lookup contracts verified locally.
Password-change/reset and recovery-address load callbacks return
`Result<PasswordCredential | null>`. Reset/address find callbacks likewise
declare nullable challenges. Missing accounts or proofs reach the existing
no-ticket/rejection path before policy, hashing or writes. Clock-aware factories
and password-validation parameters explicitly accept missing inputs for
configuration validation; concrete store callback metadata is inspected before
reading a required callback. Invalid configurations return their existing Result
errors without invoking the hasher, policy, clock or store. Reset lifetime
validation retains its original precedence.

The existing native source-contract scenario now supplies absent credentials and
proofs using `ok(null)`, checks policy/clock rejection and asserts that no password,
clock or write work runs on these early-absence paths. Go configuration regressions
also assert no callback side effects. SQL-account adapters, notes and executable
reset examples declare matching results and guard absence before using snapshots.

Thirty-nine targeted normal/race tests pass on v0.4.12, including existing DI/log
regressions, reset-mail delivery and version pinning, expiry/replay, operational
failure identity, concurrent single use and SQLite rollback/restart/lock waits.
The executable password-reset/address-confirmation example passes on both
compiler versions. All thirty initial source checks from the main script pass
on v0.4.10, including CLI/generator, examples and native fixtures.
The complete v0.4.10 core normal/race suite passes with implementation coverage
98.1% and raw emitted-Go coverage 95.0%; the 98% threshold and exclusions are
unchanged. Notes SQLite security/cross-process workflows and SQL-account
SQLite/race with all existing sixteen-process competition phases also pass.
No server database or remote CI validation is claimed for this change.

Other callback/nullable boundaries, generated applications and dependencies still
block full v0.4.12 compatibility. The minimum compiler and CI pin remain v0.4.10.

2026-11-20: Callback configuration validation verified locally.
Account registration, bounded password hashing, password policy and recovery-code
verifier factories inspect concrete configuration metadata before reading a
required callback. An incomplete Go configuration returns the existing Result
error without invoking callbacks; account-registration regressions assert that
validation has no callback side effects. Nullable registration policies and DI
factories explicitly permit missing inputs so framework validation can reject
them. Invalid resolvers/HTTP containers and empty internal service-cell results
also retain their existing errors. Request-log and error-handler reset accepts
source `null` and Go `nil`, keeping a valid internal handler after reset.

Seventeen targeted normal/race tests pass on v0.4.12, covering these validation/reset paths,
DI lifetimes and concurrency, request logging, and native service/verified-text
contracts. The executable profiling example also passes on v0.4.12, checking
cross-module callback use and log disabling. Source contracts reject a null factory without reserving its key and
exercise both handler resets. The complete v0.4.10 core normal/race suite passes:
implementation coverage 98.1%, raw emitted-Go coverage 95.3%, unchanged threshold
and exclusions. Initial main-script source checks, notes SQLite security and
cross-process workflows, and SQL-account SQLite/race including all sixteen-process
phases pass on v0.4.10. Server databases and remote CI were not rerun.

Full v0.4.12 runtime compatibility remains pending: other storage callbacks,
nullable arguments and absent class results still need migration, along with
generated applications and dependencies. No tests or gates were removed; the
minimum compiler and CI pin remain v0.4.10.

2026-11-19: Core nullable-state and collection migration verified locally.
Core source type-checks on Kinmokusei v0.4.10 and v0.4.12. Map lookups use their
presence result across DI, authentication state, sessions, cache/storage, jobs,
scheduled tasks, notifications and events. Optional process/lifecycle state uses
explicit nullable types and stable local references. Service factories cache a
value only after a successful Result. Generic registration compares its unused
value against type metadata instead of constructing a zero `T`; idempotency
retains a value only after callback success. Native verified-text registration
tests cover zero defaults, mixed factory/instance refusal and successful lookup.

Reset issuance, reset-recipient resolution and Outbox reads now declare nullable
ticket/descriptor/lease results. Examples, SQL account recipient adapters and
generated provider hooks have matching contracts; absent hooks use `null`.
`clearRequestLog()` explicitly disables a sink, remains fluent/idempotent and is
verified through HTTP alongside legacy Go nil-sink disabling. Logging retains a
valid internal callback while disabled.

The complete v0.4.10 core normal/race suite passes on Linux with Go1.26.11: implementation
coverage 98.1%, raw emitted-Go coverage 95.3%, with the existing 98% threshold and
unchanged exclusions. All initial source checks from the main test script pass.
The native service/event contract test and executable profiling example also pass
on v0.4.12; the profiling example and password-reset workflow pass on v0.4.10.

At this stage, `TestAccountRegistrationConfigurationAndBounds` exposed a
non-null callback read panic on v0.4.12. The callback-validation work recorded
above fixes that case; remaining boundaries still prevent a full compatibility
claim. The minimum compiler and CI pin remain v0.4.10.

With v0.4.10, notes passes its complete SQLite security workflows and cross-process
CLI/session/reset tests. SQL accounts pass SQLite/race and all existing sixteen-
process competition phases. Standalone Outbox, generated Outbox/account-notice
CLI normal/race and full generated HTTP/frontend watch normal/race suites pass.
Generator/CLI/SQLite migration race tests pass on both compiler versions, with
92.2% generator coverage on v0.4.10 and 92.4% on v0.4.12.
No external mail was sent; server-database integrations and remote CI were not
rerun for this type-contract change.

2026-11-19: Standalone CLI nullability migration verified locally.
Process slots, wait-channel errors, shutdown signals and helpers that can succeed
without an error now declare their optional values. Immutable process snapshots
allow guarded access across closure updates. Shutdown aggregation preserves all
original causes for `errors.Is`, including nested forced-stop failures; clean
shutdown remains successful. New regression cases cover absent and combined
failure causes.

CLI type-check/build and the CLI/generator/SQLite migration race suite pass on
both Kinmokusei v0.4.10 and v0.4.12 with Go1.26.11. Generator coverage is 92.2%
and 92.4%, respectively; no coverage exclusions changed. The v0.4.12-emitted
watch module passes normal/race tests with only the generated-HTTP-app fixture
excluded, and the asset CLI suite passes normal/race tests on v0.4.12.

The full generated HTTP watch fixture still fails with v0.4.12 because framework,
generated provider/controller and logging dependency nullability migrations are
pending. The minimum compiler and CI pin therefore remain v0.4.10. With the new
v0.4.12-built CLI and v0.4.10 selected for application compilation, the complete
watch suite passes normal/race tests, including real HTTP reload and frontend
shutdown. This is CLI compatibility, not full-framework v0.4.12 compatibility;
the full core suite and its coverage were not rerun for these CLI-only changes.
The same CLI also passes the complete SQLite Outbox/account-notification
normal/race suite with v0.4.10 for application compilation, including failure
administration, signal cancellation and lease recovery through real child processes.
The complete worker/scheduler CLI suite passes normal/race tests under the same
split, including task execution/listing, graceful active/idle shutdown,
independent cleanup failures and forced termination by deadline/second signal.
The migration blueprint integration also passes with this compiler split:
PostgreSQL/MySQL SQL output, drift and missing-pair refusal, and precompiled
up/down execution through the fixture migration command. No server database is
required by that blueprint test.
The v0.4.12-built CLI binary passes `govulncheck -mode=binary` with no findings.

2026-11-18: Opt-in SQL account notification CLI verified locally.
`make account-notices --backend ...` generates only the application-owned
`app/account_notices.km`; it does not alter dependencies/providers/routes or
install DDL. Four dialect variants and invalid/injected backend refusal are
covered by generator tests. The CLI exposes work/once/poll, fresh/upgrade schema,
bounded failed JSON and generation-checked retry/discard. Every action requires
the v1 source control marker in a regular entrypoint and fixes its own environment
namespace; malformed IDs/receipts/limits/poll/grace fail before compiler invocation.
Schema output occurs before database startup. Default delivery fails explicitly.

The expanded Outbox CLI suite exercises the real generated application and SQLite
through fresh CLI/child processes. Cases cover schema without creating the DB,
failure-only upgrade output, safe scaffold refusal, metadata's exact six fields,
empty/nonempty once, inherited-mode isolation, two failure generations and stale
retry/discard refusal, preserved audit rows, missing-schema failure, rejected old/
directory entrypoints without invoking the compiler and CRLF marker acceptance.
SIGTERM reaches the active worker's context, closes database resources and exits
normally; the unacknowledged event survives and another process reclaims it.
Normal caller cancellation retains its exact sentinel, while simultaneous real
delivery failure retains both error identities; the SQL account/race fixture
checks this independently. No external mail is sent or public admin route installed.

New and existing Outbox CLI tests pass in normal/race harness modes on CI-pinned
Kinmokusei0.4.10 and Go1.26.11. The fixture uses a native test-only compiler cache
for identical entrypoint source variants with immutable database/library files;
each variant is compiled by the real compiler and every command starts a fresh
real child. Explicit fake-compiler traces still prove invalid inputs/protocols
cannot build. Generated child binaries are compiled normally; the separate SQL
account fixture also passes SQLite race. CLI/generator race coverage is92.2%.

Dependency scanning now builds/scans eight binaries, including the generated
account-notice worker, plus GORM source. govulncheck1.9.0 reports no reachable
findings against the official DB; no advisory suppressions. Offline gates cover
the new artifact's build/finding failures and preserve all nine scan targets.
Branch-flow self-test, shell syntax and local doc links pass. Core is unchanged
and not rerun (last implementation98.2%, raw95.4%, exclusions unchanged); no full
standard suite, Chrome or remote CI success is claimed. Recipient policy and the
existing v0.4.12 CLI/generated-app nullability migration remain application/future work.

2026-11-18: Shared SQL account notification renewal/polling verified locally.
`renew` holds the shared guard, samples time afterward and requires the stored
live ID/token. It returns canonical stored event/attempt metadata, preserves
ownership/budget and chooses max(existing deadline, now + configured lease).
No-op/shorter-policy renewals do not depend on affected-row mode; concurrent calls
cannot add durations. `run` uses deliverOne repeatedly, waits on cancellable idle
timers and stops on cancellation or storage/delivery errors with Result identity
preserved. It does not heartbeat or extend deliverOne's existing callback context.

SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4 pass the full account harness on
CI-pinned Kinmokusei0.4.10 and Go1.26.11; SQLite also passes race. Cases include
renewal on pre-administration schema, shorter lease preservation, forged receipt
payload/attempt/expiry replaced by canonical storage, eight simultaneous renewals
converging on one deadline, canceled/nil/corrupt metadata, exact-expiry and
reassigned-owner refusal, guard-lock clock sampling, and acknowledgment using the
original identity while the stored renewed deadline remains live. An empty run
waits/cancels without delivery; a running idle worker sees another connection's
committed event, acknowledges, then stops. Delivery failure retains error identity,
saved retry delay and attempt budget. Invalid polling inputs are refused.

Eleven sixteen-process phases pass. A private mode0600 lease file feeds sixteen
renewers; all retain the token/attempt/snapshot and converge on the same deadline.
A fresh process reads that state after reopening, cannot reclaim at the original
deadline, and acknowledges with the original identity. Post-ack renewal is refused,
no notifications remain and all ten audit rows are retained. Lease tokens and
payloads are not printed; no external mail is sent.

The seven-binary/GORM-source govulncheck1.9.0 scan passes against the official DB,
with no reachable findings/suppressions. Dependency gate and branch-flow self-tests,
shell syntax and changed-doc links pass. Core/generator/notes are unchanged and
were not rerun (last core implementation98.2%, raw95.4%, exclusions unchanged).
No full standard suite, Chrome or remote CI run is claimed. A dedicated worker
CLI, automatic heartbeat, recipient snapshots and the pre-existing v0.4.12
CLI/generated-app migration remain separate work.

2026-11-18: Shared SQL account notification failure administration verified locally.
`failed(context, limit)` returns bounded immutable event ID/action/attempt/policy/
event-time/generation metadata, without event body, identity/source references,
exceptions or active lease tokens. Inspection settles expired final leases and
adopts unversioned failures under the existing guard. `retryFailed`/`discardFailed`
compare ID/state/generation, protect pending/leased work and preserve account/audit
state. Repair resets attempts and availability while retaining the snapshot,
stable delivery ID and saved retry policy. A new failure cannot reuse an earlier
comparison receipt, including before its next inspection.

SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4 pass the full account harness on
CI-pinned Kinmokusei0.4.10 and Go1.26.11; SQLite passes race. The fixture begins
with the original notification schema, exercises normal delivery, rejects admin
inspection without its optional migration, then upgrades existing failed rows
without data loss. Fresh schema includes the column. Cases cover stable bounded
listing/order, invalid limits/IDs/generations, corrupt generation metadata,
canceled administration, stale/repeated repair/discard, a second failure generation,
expired final leases, active-work refusal, audit preservation and capacity release.
Eight concurrent repairs and eight discards each admit one operation/seven conflicts.

Ten sixteen-process phases pass. The prior eight phases retain their original
assertions; new private failure fixtures stage comparison metadata in mode0600
files, admit one repair/fifteen conflicts, reject a restarted replay and deliver
the repaired event from another process. Sixteen discard workers similarly admit
one deletion/fifteen conflicts. Reopening confirms zero reservations with all nine
audit rows retained, including the two additional fixture registrations. No event
payload or error detail is printed, and no external mail is sent.

Seven-binary/GORM-source govulncheck1.9.0 passes against the official database,
with no reachable findings or suppressions. Dependency-gate self-tests, branch-flow
self-test, shell syntax and local doc links pass. Core, generator and notes are
unchanged; their suites were not rerun (last core implementation98.2%, raw95.4%,
exclusions unchanged). No full standard suite, Chrome or remote CI run is claimed.
Production operator authorization/auditing/retention, an administration CLI and
the existing Kinmokusei0.4.12 CLI/generated-app migration remain separate work.

2026-11-18: Optional shared SQL account event notifications verified locally.
`sqlAccountNotificationSchema` installs a singleton guard/seed, immutable event
snapshot table and ready index. Audit-bound `withNotifications` copies reserve
one event in the account/audit transaction; rebinding request audit metadata
preserves notification wiring without changing the root store. Event IDs match
the audit ID and no raw identity/destination, credential, factor secret/code or
exception is stored. The worker is a separate SQLAccountEventOutbox using shared
capacity/lease decisions sampled after the guard lock, with retained per-row
retry delay/budget. Recipient/channel policy is explicitly application-owned.

SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4 pass the full account harness, including
SQLite race. Eight concurrent claimers admit two distinct events; other cases
cover missing schema/guard, invalid factory/context/lease, capacity including
leased/failed rows, delayed retry and changed ownership, stale/double ack,
callback error identity, canceled work, expired pre-dispatch lease, crashed/final
lease exhaustion, lost-ack duplicate delivery with the same stable ID, audit-row
retention independence, post-lock clock sampling and MyISAM refusal for either
notification table. Fake NotificationDispatcher delivery sends no external mail.
MFA replacement capacity failure rolls back factor/credential/pending/audit and
reservation state together, while its authorizing TOTP remains consumed.

All eight sixteen-process phases pass: the earlier registration/reset/address/
TOTP/backup/replacement/removal phases leave seven audit rows and seven event
snapshots. Sixteen delivery workers produce seven unique deliveries/nine empty
reads, then fresh-process replay is empty and the audit rows remain. Fixture
files stay private; payloads/keys/codes are not printed. This establishes storage
ownership behavior, not exactly-once external delivery or a throughput claim.

The full four-backend harness ran with the locally installed compiler; the
SQLite/race harness and CLI generator suite also run on CI-pinned Kinmokusei0.4.10
with Go1.26.11. The long Entity repository template is split into bounded string
expressions, preserving output and avoiding the v0.4.12 parser-depth error.
CLI/race coverage is92.2%. Seven-binary/GORM-source dependency scanning uses
CI-pinned0.4.10, govulncheck1.9.0 and the official database, with no suppressions.
Offline dependency gates, branch-flow self-test, shell syntax and local doc links
are checked. Core is unchanged and was not rerun (last implementation98.2%,
raw95.4%, exclusions unchanged); no full standard suite, Chrome or remote CI run
is claimed. The installed v0.4.12 still reports pre-existing CLI/generated-app
nullability errors; a complete v0.4.12 migration is separate remaining work.
Automatic end-user destination snapshots, public self-service routes, failed-event
inspection/replay CLI and generic application-transaction participation remain
outside this feature.

2026-11-17: Optional shared SQL atomic mutation auditing verified locally.
`sqlAccountAuditSchema` installs an independent changed-event table; request/job
copies from `withAudit` bind trusted actor/source/correlation without mutating a
shared root store. Each actual mutation fixes its subject and uses the core
SecurityAuditor inside the same transaction. Registration, password/role/reset,
recovery destinations, MFA batch issue and factor enable/replace/disable append
keyed references only. New stable core actions are `password_reset`, `mfa_enable`,
`mfa_replace` and `mfa_disable`; prior enum values retain their order.

SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4 pass the complete account fixture using
local Kinmokusei0.4.11 and Go1.26.11, with SQLite race enabled. Tests cover invalid
key/actor/source/correlation, missing schema, duplicate/stale/replayed mutations,
operator/owner isolation, mapped-source normalization, unmodified root binding,
committed rows read through another connection and MyISAM audit-table refusal.
Audit outage rolls back registration, password/version/reset-proof consumption,
backup batch replacement and factor activation/pending consumption; earlier fresh
TOTP proofs stay consumed and retained events are unchanged. Existing destination
and operator-factor fixtures also require successful atomic audit appends.

All seven sixteen-process phases use audited stores, including controlled-clock
stores: registration, reset, address confirmation, factor proof, backup proof,
factor replacement and removal. Fresh-process final inspection finds exactly
seven changed records/seven distinct actions, including operator factor enable
and batch issuance staged between phases; losers, restarts and proof consumption
add none. Private fixture files stay mode0600, no key/code is printed and no
external mail is sent. Production authorization/CSRF/quotas remain application
responsibilities. Public audit reading/retention, notification Outbox and arbitrary
application-transaction participation are not supplied by this feature.

Full core tests and race pass: implementation98.2%, raw95.4%, unchanged exclusions.
Core action tests check names and concurrent recording across all thirteen actions.
The seven-binary/GORM-source govulncheck1.9.0 scan passes with no reachable findings
or suppressions. Offline dependency gates, branch-flow self-test, shell syntax and
changed-document local links pass. No full standard suite, Chrome, external mail,
notes integration rerun or remote CI is claimed; generators and notes are unchanged.

2026-11-17: Shared SQL TOTP preparation/enable/replace/disable verified locally.
The optional `sqlAccountTOTPSetupSchema` stores one pending ID/fingerprint,
credential version, expiry and profile per account, with no plaintext key/code.
`prepareTOTP` generates fresh secrets; `restoreTOTPSetup` rehydrates private state
across connections/processes. Activation consumes pending metadata atomically
with active factor/counter, credential rotation and reset-proof invalidation.
Replacement/removal require current fresh TOTP; activation verifies and spends
the candidate code. SQL/external key-manager atomicity is not claimed.

The complete SQLite, PostgreSQL17, MySQL8.4 and MariaDB11.4 account harnesses pass
using local Kinmokusei0.4.11 and Go1.26.11; SQLite also passes `KRANBELK_RACE=1`.
New cases cover superseded/expired/consumed setup refusal, cross-connection restore,
wrong protected key/candidate code, forged profile/deadline, stale preparations,
backup-proof refusal, cancellation, post-lock time sampling and expiry crossing
during verification. Injected credential-write failures after factor/binding writes
roll back pending/active state and keep old backup codes usable, while the
authorizing current TOTP remains spent. Actual cookie requests reject old sessions
after replacement/removal/re-enrollment. Retired factors and old backup sets are
ineligible, and completed setup replay cannot resurrect them. MySQL-family setup
operations reject MyISAM; MySQL uses clientFoundRows.

Each backend retains all five earlier sixteen-process phases, then runs sixteen
replacement workers and sixteen removal workers: exactly one success/fifteen
refusals per phase. Fresh processes reject repeat changes, check persisted factor/
credential state, refuse the candidate's spent code, and admit its next step.
Candidate key/ID metadata is staged privately in mode0600 files before activation;
keys/codes are never printed or stored as plaintext SQL. No external mail is sent.

The seven-binary/GORM-source dependency scan passes with govulncheck1.9.0 and the
official vulnerability database; no reachable findings, no suppressions. Offline
dependency-gate tests, shell syntax and branch-flow self-test pass. Core,
generators and notes implementation are unchanged; core coverage was not rerun
(last implementation98.2%, raw95.4%, exclusions unchanged). Full standard suite,
Chrome and remote CI were not rerun. Turnkey self-service endpoints, protected-key
repository, helpdesk recovery and audit/notification coupling remain separate work.

2026-11-17: Shared SQL MFA recovery-code sets verified locally.
The optional `sqlAccountRecoveryCodeSchema` creates generation metadata and digest
rows after the base/TOTP migrations. `issueRecoveryCodes` checks the caller's
verified password snapshot, invokes a fresh request-bound TOTP verifier, rechecks
credentials/factor under the base row lock, replaces the set and rotates the
credential stamp atomically. It returns a copied `SQLRecoveryCodeBatch` only after
commit. TOTP factor ID and watermark remain stable; a separate code generation
binds `RecoveryCodeVerifier`. Plaintext codes have no persistent readback.

SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4 pass the complete account harness. New
cases cover invalid issuance dependencies/count, slice ownership, normalized
codes, replay, stale/wrong generations, eight concurrent consumers with one
admission, replacement preserving protected-key lookup, backup verification while
the key resolver is unavailable, stale password snapshots, canceled consumption,
invalid metadata input and refusal to mint with a backup code. A version-write
failure after old rows are removed/new rows inserted preserves the entire old
set, generation and credential stamp; the authorizing TOTP remains consumed.
Recreated accounts ignore retired-factor sets and can issue their own generation.
MySQL-family operations reject either code table switched to MyISAM; MySQL uses
clientFoundRows enabled.

Real HTTP fixtures require password plus a server-selected backup generation,
reject replay from a second client and issue a replacement set with fresh TOTP.
The requesting cookie/CSRF binding rotates to the post-commit credential stamp,
that client retains access and another old authenticated client receives401.
The response is no-store with a replacement cookie. These fixtures are not
production endpoints; application authorization/CSRF/quotas remain required.

Each backend retains all previous registration/reset/address/TOTP process checks,
then privately stages one generated code in a mode0600 file and points the TOTP
configuration path at an absent file. Sixteen backup consumers admit one use and
refuse fifteen. A fresh process refuses replay, sees the same generation and one
remaining digest. No plaintext key/code is printed or stored in SQL. SQLite runs
the full harness and subprocesses with a race-instrumented binary.

Kinmokusei v0.4.11 / Go1.26.11. The seven-binary/GORM-source vulnerability matrix
passes with zero affected symbols, retaining uncalled-package/module notices.
Existing Linux/race/server CI harnesses cover the expanded fixture. Offline gate,
branch-flow self-test, shell syntax and document checks pass. Core/generator/notes
sources and coverage exclusions are unchanged (last core implementation98.2%,
raw95.4%); their full runtime suites, browser E2E and remote CI were not rerun.
Factor self-service/replacement/removal and audit/notification Outbox coupling
remain separate work. See [contract](../RECOVERY_CODES.md#shared-sql-account-recovery-codes)
and [fixture](../examples/sql-account/README.md).

2026-11-16: Operator-provisioned SQL account TOTP verified locally.
The independent optional `sqlAccountTOTPSchema` extension adds an authoritative
factor binding and a table containing factor ID, subject-bound configuration
fingerprint and last-consumed counter. A protected application resolver supplies
the shared secret; no key/code/provisioning URI enters SQL storage. Initial
provisioning CAS-checks credentials and atomically updates factor/binding,
credential version and reset-proof invalidation. Repeating identical configuration
preserves both factor ID and watermark; stale credentials, mismatched/missing
protected configuration and a missing active row fail without downgrade/reset.

All four real backends (SQLite/PostgreSQL17/MySQL8.4/MariaDB11.4) pass the expanded
account harness. New cases cover authoritative unenrolled/missing-state handling,
secret-resolution cancellation, wrong keys, invalid dependencies, monotonic/live
counter bounds, clock sampling after the base row lock, eight concurrent proof
checks with exactly one admission, password-change retention and an invalid clock
without counter persistence. Injected credential-write failure rolls back new
MFA provisioning. CredentialSessions rejects an old cookie after provisioning;
a real request fixture requires password plus TOTP and rejects a second client's
replay. Deleted/recreated accounts ignore retired factor state, reject reusing
its secret, accept fresh configuration and refuse retired factor consumption.
MySQL-family operations reject a MyISAM factor table; MySQL uses clientFoundRows.

Each backend retains the previous independent-process registration/reset/address
checks and adds sixteen TOTP verification processes (one success/fifteen refusals),
a fresh-process replay refusal and acceptance of the next counter after reopening.
Only a mode0600 temporary configuration file holds the generated test key. SQLite
runs the complete harness and subprocesses with a race-instrumented binary. The
new counter fixtures use eight digits/skew0 to avoid adjacent-window collisions;
the core's existing default-profile/RFC tests are unchanged. No external mail is
sent; existing fake-mail address regressions still pass.

Kinmokusei v0.4.11 / Go1.26.11. The seven-binary/GORM-source vulnerability matrix
passes with zero affected symbols and retains uncalled-package/module notices.
Offline gate regression, branch-flow self-test, script syntax and documentation
checks pass; existing Linux/race/server CI harnesses cover the expanded fixture.
Core/generator/notes sources and coverage exclusions are unchanged (last core
implementation98.2%, raw95.4%); their full runtime suites, browser E2E and remote CI
were not rerun. Self-service enrollment, factor replacement/removal, backup codes
for this store and atomic audit/notification integration remain separate work.
See [contract](../MFA.md#shared-sql-account-totp-storage) and
[fixture](../examples/sql-account/README.md).

2026-11-16: Optional SQL recovery destinations verified locally.
The unchanged base schema can be upgraded explicitly with
`sqlAccountRecoverySchema`: one stable account-binding column plus a separate
recovery table. Factories perform no DDL. Existing registration/password/role/reset
operations continue to work without the extension. `recoveryAddressAdapter`,
`passwordResetRecipients` and `removeRecoveryAddress` compose with existing
ownership/reset brokers and the private reset mailer across SQLite/PostgreSQL17/
MySQL8.4/MariaDB11.4.

The full account harness now also verifies pending/confirmed separation,
superseded/replayed/expired ownership proof, exact candidate/digest/expiry CAS,
confirmed-destination retention across password changes with pending-version
invalidation, nil/invalid inputs, writer-lock clock ordering and failure retention.
Confirmation/removal rotate the credential version, clear reset proof and update
both tables atomically. Real-cookie CredentialSessions refuse the old session
after either operation. Injected credential-write failure after companion-row
mutation preserves the old destination, pending/reset proofs and version.
SQLite/PostgreSQL/MariaDB use private test triggers; MySQL uses a temporary CHECK
constraint and needs no elevated trigger/binlog privilege. MySQL passes with
clientFoundRows enabled. MyISAM recovery tables reject both reads and writes.

A private fake reset-mail transport receives nothing for a removed/unconfirmed
destination and selects exactly the newly confirmed address. No external mail
is sent. A direct fixture account deletion/recreation leaves an orphaned recovery
row, which cannot be resolved or confirmed by the new account incarnation; fresh
enrollment must succeed without inheriting the old address.

All four backends retain the prior sixteen-process registration/reset checks,
then run sixteen ownership confirmations with one success/fifteen refusals. A
fresh process still refuses replay, sees the confirmed address/current version,
and finds both ownership/reset proofs consumed. SQLite runs the complete harness
and its subprocesses with a race-instrumented binary. Kinmokusei v0.4.11 /
Go1.26.11. The existing Linux/race/server CI harnesses cover these additions. The real
seven-binary/GORM-source vulnerability matrix passes with zero affected symbols,
retaining uncalled-package/module notices; offline gate and branch-flow
self-tests pass. Remote CI was not run. Core/generator/notes source and coverage exclusions are
unchanged (last core implementation98.2%, raw95.4%); their full runtime suites and
browser E2E were not rerun. See [contract](../AUTHENTICATION.md#sql-recovery-destinations)
and [fixture](../examples/sql-account/README.md).

2026-11-16: Optional shared SQL account store verified locally.
The new `adapters/sql-account` package implements the existing registration,
password-change, role-change and password-reset store contracts across SQLite,
PostgreSQL17, MySQL8.4 and MariaDB11.4. Explicit schema installation and driver
ownership remain outside the core. Loaded subjects must match their indexed
reference byte-for-byte; hash/role/version CAS compares in memory under a writer/
row lock, avoiding SQL collation folding. Each accepted password/role update
rotates a random version and clears its reset proof in the same transaction.
Reset expiry is sampled after locking; an exact-expiry proof is refused.

The common real-DB suite covers duplicate preservation, case/accent/quoted
identities, separate pools, production PBKDF2 registration/password changes,
role authorization, stale/hash-case/version-case CAS, replaced/expired/replayed
proofs, clock/expiry/input/factory validation, canceled contexts and corrupt rows.
A peer connection must time out under the same row lock without sampling its
clock. Failed reset saves preserve prior proof. Last-live-millisecond redemption
succeeds while a writer observing exact expiry rejects. Eight parallel register
and reset attempts each admit exactly one writer. CredentialSessions accepts a
real HTTP cookie session, then refuses it after a stored role/version change.
MySQL/MariaDB reject MyISAM writes; MySQL also passes with clientFoundRows enabled.

Each backend additionally launches16 independent registration processes (one
insert/fifteen duplicates), then16 proof redemption processes (one change/fifteen
refusals). Fresh processes see the persisted account and consumed proof. SQLite
runs the complete harness with a race-instrumented generated binary, including
its process checks. These use Kinmokusei v0.4.11 / Go1.26.11. No external mail is
sent; the new adapter has no SMTP/HTTP startup side effects. Notes retains its
existing richer repository and schema.

Linux normal/race CI and the server-backend workflow now run the account harness.
The dependency matrix adds its binary, for seven binaries plus GORM source;
the offline gate regression expects all eight scans. The real expanded scan
passes with zero affected symbols and retains uncalled-package/module notices.
Branch-flow self-test,
workflow validation and document link checks pass. Core/generator sources and
coverage filters are unchanged (last core implementation98.2%, raw95.4%). Full
standard suite, existing notes runtime/browser E2E and remote CI were not rerun.
See [contract](../AUTHENTICATION.md#shared-sql-account-store) and
[fixture](../examples/sql-account/README.md).

2026-11-15: Dependency security gate and patched dependency/runtime floors verified locally.
The isolated build-and-scan matrix covers six real binaries: the CLI, generated
API/HTML/SQLite presets, notes and the portable SQL quota example. Pinned
`govulncheck@v1.9.0` against the official Go database reports zero affected symbols
on Go1.26.11, after updating x/text, x/net and quic-go. Imported-package/module
notices without called symbols remain and are not suppressed. GORM source also
passes, including a separate real run through the default temporary scanner
installation path. The CI matrix uses CGO_ENABLED=0/current platform; it does not
audit C code, every generation combination, frontend packages or OS images.

The offline gate regression covers empty/missing targets, a wrong scanner
version, scanner startup/scan errors, findings, source read-only mode, paths with
spaces, all seven scan targets, continuing after a finding, source failure and
build failure. Fake application binaries exit unsuccessfully if executed; the
gate succeeds without running them. CI YAML parsing, required-job wiring and
branch-flow self-tests pass. The aggregate gate rejects a failed/cancelled/skipped
security job and retains exact-head promotion handling. The SQL server workflow now selects and runs the
portable quota harness; actual server suites were validated in the preceding
entry and were not repeated for this wiring change.

Core normal/race passes with implementation coverage98.2%, raw95.4% and unchanged
exclusions. GORM Pure Go and race suites pass on Go1.26.11.
Notes check/build/full integration passes, including HTML, sessions,
shared quotas, anonymous reset delivery and independent-process maintenance.
Real generated runtime fixtures accept Go1.26.11 and refuse Go1.26.10; CI now uses
that buildable pre-fix runtime for rejection, since the patched HTTP dependency
requires the Go1.26 compiler line. The wrapper resolves the selected GOROOT
before compiler invocation. Version table tests also cover the Go1.27.4 floor;
no Go1.27 runtime was executed. These runs use Kinmokusei v0.4.11. No external mail
was sent. Full standard suite, browser E2E and remote CI were not run this turn.
See [scope and commands](../SECURITY.md#dependency-vulnerability-checks).

2026-11-13: Optional portable SQL rate-limit adapter verified locally.
`SQLRateLimitStore` was exercised against temporary SQLite and dedicated
PostgreSQL17/MySQL8.4/MariaDB11.4 test servers. The common native suite covers
factory/schema separation, fixed-window/exact-nanosecond expiry, private HMAC key
references, exact identity/namespace case, active-policy/key/capacity conflicts,
context cancellation, invalid/overflow clocks, cleanup rollback and reclaimed
capacity. A second pool must wait behind a guard/writer lock without sampling its
clock; eight concurrent distinct keys fill exactly three global slots. HTTP
middleware admits twice and refuses the third request with429/Retry-After/no-store.
MySQL-family checks reject a table switched to MyISAM. Each backend then runs16
independent processes: three admissions, thirteen refusals, and a later process
still refuses. Linux CI adds the SQLite harness; branch-flow self-test passes.
Core/notes behavior and coverage filters are unchanged; their full suites and
external CI were not rerun for this optional package. Test server containers are
isolated from other local applications and removed after verification.
See the [contract](../RATE_LIMIT.md#shared-sql-store) and
[harness](../examples/sql-rate-limit/README.md).

2026-11-12: Bounded expired recovery-proof maintenance verified locally.
The example recovery:prune command and recovery-prune wrapper open only an existing
regular current-schema database, validate exact migration history/target DDL and
expiry indexes, and avoid kernel startup/migration/configuration/seed operations.
Each writer transaction samples UTC milliseconds after locking, merges at most
two bounded indexed candidate sets and deletes at most the combined --limit.
Exact subject/version/digest/deadline/address predicates protect selected rows.
Native tests cover changed/future/older history, missing index, invalid options/
context/clock, inclusive expiry and +1ms retention, failure after one committed
batch with current-batch rollback, no implicit DB creation/initialization and
retention of live proof/accounts/contacts/tombstones/audit/configuration. A peer
writer attempted in the clock callback proves the write lock is held. Concurrent
issuance waiting behind cleanup persists fresh proof that successfully resets
and authenticates afterward.
Full notes check/build/integration and existing session/quota/form/private mail
regressions passed. Real CLI tests verify per-type/total JSON counts, combined
row/batch budgets, invalid-option failure with no success stdout, no-DB help,
and eight independent cleaners removing each expired row once while preserving
protected state. The wrapper --help was also run directly and passed. Existing
eight-process password-reset single-use checks still pass.
Core library/HTTP UI are unchanged; core/race/coverage and Chrome were not rerun
(last implementation98.2%, raw95.4%, unchanged exclusions). No external mail was
sent; full standard suite and external CI were not run. Maintenance scheduling,
anonymous issuance/privacy controls and previous-owner notices remain separate.
See [cleanup contract](../examples/notes/README.md#recovery-proof-cleanup).

2026-11-12: Script-free recovery-address enrollment forms verified locally.
Enabled enrollment plus views registers request/verify/completion GETs and two
POSTs, and adds the reader-visible notes link. Forms require credential-bound
login and CSRF, reject query/duplicate/unknown/mixed-stage or missing body fields,
and keep submitted address/password/token/MFA values out of view models, flash,
hidden proof fields and redirects. JSON/HTML share the same admission helper,
provider-owned budgets and private confirmation/publication service.
Native HTTP tests cover absent routes when disabled, guest/stale-login redirects,
missing/cross CSRF, invalid address/fresh-password failures, generic delivery
failure with pending proof retained, audit rollback preserving old state,
shared JSON/HTML throttling, confirmation after send caps, PRG/completion reload,
replay rejection and old reset-proof revocation. GET completion does no mutation.
Full notes check/build/integration and shared quotas/sessions/maintenance/eight-
process reset regressions passed. Chrome runs the existing reset flow and new
enrollment flow in isolated profiles: reader login/link, wrong proof/hostile input,
fake delivery, quota retention, blank fields, successful confirmation, reload and
replay. Browser request URLs omit secrets. Desktop1440px/mobile390px screenshots
were inspected; no horizontal overflow. Final copy was rechecked in browser mode.
The core library is unchanged; core/race/coverage were not rerun for this change
(last implementation98.2%, raw emitted-Go95.4%, unchanged exclusions). No external
mail was sent; full standard suite/external CI were not run. Anonymous issuance/
privacy controls, previous-owner notices and pending cleanup remain separate work.
See [HTML enrollment](../examples/notes/README.md#html-recovery-address-enrollment).

2026-11-12: Authenticated enrollment API and shared mail budgets verified locally.
MailDeliveryLimiter provides account/destination/namespace-total reservations via
RateLimitStore, with default3/account/15min,3/destination/hour,100/total/hour.
Core tests cover each cap, window renewal, case/display-name destination buckets,
HMAC key separation/rotation, ordered partial reservations without refund,
invalid options/input/store decisions, callback errors/cancellation and concurrent
account caps. No raw subject/address is passed as a storage key.
Notes separately enables request/confirm JSON routes with configured SMTP/fixed
HTTPS confirmation URL and required stable shared SQLite limiter key. Tests
cover configuration rejection and flag-off route absence, credential-bound login,
missing/cross CSRF, malformed/foreign/query input, wrong password, candidate422,
fresh TOTP/backup codes at both HTTP phases and no mail budget before owner proof.
Account/destination/total quotas return429/Retry-After before issuing replacement
proof, including mailbox case/display-name variants across subjects. Failed SMTP
retains pending proof/reservations, and total limits survive kernel restart.
Confirmation remains available after send quotas are exhausted; real publication
retains login, revokes old reset proof and audits atomically, with generic rollback
on audit failure. Responses omit secrets, do not redirect/rotate cookies, and
anonymous reset issuance remains absent. Enrollment sends use fake transport only.
Core normal/race passed (implementation98.2%, raw emitted-Go95.4%, unchanged
exclusions), and full notes check/build/integration plus existing contact/private
SMTP/shared limits/sessions/maintenance/eight-process reset regressions passed.
Local Kinmokusei v0.4.11 / Go1.26.10. No external mail was sent; full standard suite,
external CI, standalone example runs and browser tests were not rerun. Enrollment
HTML, anonymous issuance/privacy controls, pending cleanup and old-owner notices
remain follow-up work.
See [API/settings](../examples/notes/README.md#authenticated-address-enrollment-api)
and [mail budgets](../RATE_LIMIT.md#mail-delivery-budgets).

2026-11-12: Pending recovery-address ownership confirmation verified locally.
RecoveryAddressBroker/Store bind a distinct-purpose 256-bit token digest to exact
subject, candidate, credential/reset version and millisecond expiry. Pending
issuance never publishes an address or consumes password-reset proof. Core tests
cover configuration/input bounds, candidate/purpose tampering, stale versions,
callback errors/CAS, malformed/expired records, writer-time expiry and concurrent
single use. RecoveryAddressMailer uses one proposed recipient, fixed HTTPS URL,
body-only proof and parent/ticket deadlines; fake delivery, cancellation/close,
context cleanup, ambiguous send failure and direct-constructor validation pass.
Notes migrations24–25 persist pending candidates/digests. Private typed methods
require current password/MFA at request and confirmation, reject credential changes
immediately after proof, and keep the broker private. Writer confirmation publishes
the candidate, advances binding, consumes pending proof, revokes reset proof and
appends audit atomically. Tests cover active-state retention, reissue, wrong/foreign
proof, audit rollback, authenticated actor/origin, removal revocation, exact and
post-lock expiry, independent password changes, reopen, cancellation and current
MFA at both phases. Six authenticated confirmations across two pools produce one
success. The native password-reset example now exercises confirmation/publication
with fake mail and old-reset revocation through concrete source factories.
Core normal/race passed (implementation98.2%, raw emitted-Go95.4%, unchanged
exclusions), native check/run passed, and full notes integration plus existing
shared limits/sessions/maintenance/eight-process reset regression passed. Local
Kinmokusei v0.4.11 / Go1.26.10. No external mail was sent. Full standard suite,
external CI and browser tests were not rerun. Public session/CSRF/form wiring,
destination/global send budgets, pending cleanup and old-owner notices remain
follow-up work; this is not a complete public recovery enrollment endpoint.
See [protocol](../AUTHENTICATION.md#confirming-a-new-recovery-address) and
[notes service](../examples/notes/README.md#confirm-a-new-recovery-address).

2026-11-12: Protected reset-address removal and atomic audit verified locally.
SecurityAction adds stable `reset_address_change` / `reset_address_remove` names.
Notes migrations 20–23 extend the audit action constraint transactionally; tests
preserve all historical event fields and existing contact/proof state, roll back
a failure after table replacement starts, then migrate and reopen successfully.
Private set/remove operations append audit in the address/binding/proof write
transaction when configured, with empty actor for trusted provisioning.
The opt-in self-removal API derives its target from the credential-bound session,
requires CSRF and fresh password/configured MFA, shares sensitive quotas/password
capacity, and compares the verified password/MFA version under the writer lock.
Tests cover guest/stale session and cross-session/missing CSRF, invalid/foreign
fields/query, wrong/missing/combined/spent factor proof, backup-code single use,
quota refusal before password work, overload503, generic audit failure with
address/binding/proof rollback, trusted origin/keyed actor, password/factor races,
other-account preservation, reset-proof revocation and ordinary-session retention.
Provider flag ON/OFF gives protected/absent routes. TOTP consumption remains
committed after a later audited-mutation failure and cannot be replayed.
Core normal/race tests passed (implementation98.2%, raw emitted-Go95.3%, unchanged
exclusions). Full notes integration passed, including contacts/private SMTP,
shared quota/session/maintenance and eight-process reset single-use regressions.
Local toolchain: Kinmokusei v0.4.11 / Go1.26.10. No external mail was sent; full
standard suite, external CI and browser tests were not rerun. New-address
ownership confirmation/provisioning authorization, public issuance/timing and
delivery budgets remain separate work.
See [self-removal API](../examples/notes/README.md#remove-your-reset-address) and
[atomic audit](../SECURITY_AUDIT.md#reset-address-authorization).

2026-11-12: Private notes reset-mail SMTP configuration verified locally.
`validatePasswordResetMailOptions` supports startup validation without accounts,
proof or network I/O. Notes loads explicit optional reset-mail environment
settings, rejects disabled partial settings, invalid flags/host/port/credential
pairs/duration/sender/URL and missing redemption, and validates before provider
boot. Production uses system trust and required STARTTLS, with no environment
switch for fake/plaintext/unverified delivery. No-send startup with an unreachable
reserved hostname succeeds; errors omit supplied configuration values.
The optional singleton delivery service resolves fresh persistent recipients and
uses each caller's context, independent of canceled startup context. Tests cover
disabled-service absence, one factory/no-send warmup, nil/canceled callers,
fake mail through actual redemption, no public issuance route, kernel shutdown
closing the service and selected transport cancellation. Core integration sends
only to loopback STARTTLS, redeems its decoded MIME body, and verifies missing
STARTTLS/untrusted TLS/queue rejection retain proof without plaintext fallback.
Core normal/race tests passed (implementation 98.2%, raw emitted-Go 95.3%, existing
exclusions unchanged). Full notes integration passed, including contact lifecycle,
shared quotas/sessions, maintenance and eight-process single-use regression.
Local toolchain: Kinmokusei v0.4.11 / Go 1.26.10. No external mail was sent; full
standard suite, external CI and browser tests were not rerun. Deployment SMTP
credentials/reachability, ownership confirmation/change authorization and audit,
and public issuance/timing/delivery budgets remain application work.
See [SMTP settings and service lifecycle](../examples/notes/README.md#configure-private-reset-mail).

2026-11-12: Credential-pinned reset delivery and persistent notes contacts verified.
`PasswordResetRecipient` now requires the observed reset credential version as
its third argument; `issueForVersion` rejects a stale binding before proof
replacement, and the store CAS rejects a change after credential lookup. Tests
cover invalid/direct-constructor bindings, stale snapshots, writer-CAS races,
and delivery selected before rotation whose token cannot redeem afterward.
Notes migration 19 persists independently confirmed addresses and removal
tombstones. Private contact mutations rotate a random binding and delete proof
in one writer transaction; the resolver reads address and reset version from one
snapshot. Separate-pool tests cover replacement/removal/restoration, malformed
addresses, missing accounts, cancellation, rollback of address/binding/proof,
lookup races and fresh delivery, preserving login credential versions.
Core normal/race tests passed (implementation 98.2%, raw emitted-Go 95.3%, existing
exclusions unchanged), along with the native password-reset check/run and full
notes integration, including shared quotas/sessions, maintenance and eight-process
single-use regression. Local toolchain: Kinmokusei v0.4.11 / Go 1.26.10. No external
mail was sent. Full standard suite, external CI and browser tests were not rerun.
Ownership confirmation/change authorization and audit, production SMTP wiring and
public issuance/enumeration controls remain follow-up work.
See [delivery and contact lifecycle](../AUTHENTICATION.md#private-reset-mail-delivery).

2026-11-12: Private password-reset mail delivery verified locally.
`PasswordResetMailer` combines a broker, application-confirmed recipient resolver
and existing mail transport. Core tests cover unknown/unconfigured accounts,
foreign/invalid destinations, immutable/case-sensitive memory snapshots and
count/byte/UTF-8 limits; fixed HTTPS path/host validation and secret omission from
headers/URL; successful mailed-proof redemption; lookup/store/transport errors,
ambiguous delivery acknowledgement and reissue; nil/canceled context, close around
lookup/issuance, parent/ticket deadlines and concurrent close. Core normal/race
tests passed with implementation coverage 98.2%, raw emitted-Go coverage 95.3%,
and existing exclusions unchanged. The native password-reset example passes
check/run using fake mail. Notes tests also use fake mail through the new internal
repository connection point, redeem its body token through the real API and
verify retained proof on delivery failure. Full notes integration and existing
shared quota/session/maintenance and eight-process single-use regressions passed.
These are local Kinmokusei v0.4.11 / Go 1.26.10 runs. No external mail was sent;
the full standard suite, external CI, browser tests and production SMTP were not
rerun. Persistent confirmed contacts/lifecycle, production configuration and
public issuance remain separate work.
See [private delivery contracts](../AUTHENTICATION.md#private-reset-mail-delivery).

2026-11-12: Optional notes HTML password-reset redemption verified locally.
The flag/view-enabled provider installs form/completion routes and a sign-in link;
disabled notes exposes neither route nor link. Native tests cover anonymous CSRF,
confirmation/policy failures, required body-only unique declared fields, query
rejection, escaped username, secret omission, unchanged proof after rejected
input/audit rollback, 303 PRG/replay and a shared API/HTML quota. The browser
fixture exercises the actual enabled provider, private loopback SQLite database
and temporary Chrome profile. It follows the sign-in link and verifies blank
token/password/confirmation fields after errors, inert adversarial username,
desktop/mobile screenshots without horizontal overflow, secret-free request URLs,
one committed password/audit change and no changes on completion reload/replay.
`KRANBELK_BROWSER=1 sh scripts/test_notes.sh` passed, including existing notes
API/HTML/shared quota/session/maintenance and eight-process single-use regressions.
Standalone browser mode is `sh scripts/test_notes.sh browser`. Core/CLI/shared
adapter sources are unchanged; the full standard suite, core race and external
CI were not rerun. These runs use Kinmokusei v0.4.11 / Go 1.26.10. Public issuance
and verified private delivery remain separate work.
See [HTML reset contracts](../examples/notes/README.md#html-password-reset).

2026-11-12: Notes durable reset adapter and opt-in redemption API verified.
`sh scripts/test_notes.sh` checks/runs the real Kinmokusei SQLite application.
Migrations 17–18 preserve accounts upgraded from version 16 and add one digest/
credential-version/deadline row per subject. HTTP tests cover default-off routing,
anonymous session/CSRF, strict input/role injection, common known/unknown-subject
proof refusal, reissue/replay/exact expiry, password policy, dedicated subject
quota, password-work 503 without consumption, and password/audit trigger failures
rolling back credentials and proof together. Successful redemption issues no
auth cookie, invalidates old bound sessions and preserves reader role/TOTP
factor/counter. A second connection redeems persisted proof; independent password
change invalidates an older proof. An injected clock expires at the write-time
sample and is rejected after earlier broker proof/hash checks. Eight independent
processes using the same private synthetic ticket admit exactly one replacement
and seven refusals; a later process rejects replay and verifies persisted
password/role/proof state. Existing notes HTTP/HTML, shared limits, shared sessions,
logout-all and session-pruning regressions passed. These local runs use
Kinmokusei v0.4.11 / Go 1.26.10. Core/CLI/shared adapter sources are unchanged;
the full standard suite, core race tests, external CI and browser tests were not
rerun. Public issuance, verified private delivery and recovery HTML remain work.
See [notes reset contracts](../examples/notes/README.md#redeem-a-password-reset-token).

2026-11-12: Expiring single-use password reset broker verified locally.
Core tests cover factory lifetime/callback limits, 256-bit canonical tokens,
digest-only subject/version/expiry binding, unknown-account internal nil tickets,
reissuance, subject case, proof/replay rejection, changed credentials, malformed
stored state, input/encoding bounds, policy/hash/store failures, exact expiry,
hash-time expiry and clock regression. Sixteen concurrent memory-adapter callers
allow one successful reset. A reference SQLite account adapter verifies reopening
the database, precommit failure rolling back both password/version and proof,
12 callers over two independent pools permitting one commit, and storage-time
expiry after the broker's earlier hash/proof check with a held writer lock.
Core normal/race tests passed; implementation coverage is 98.2%, raw emitted-Go
coverage 95.3%, with existing exclusions unchanged. The native example checks and
runs real PBKDF2/policy, reissuance, successful replacement, replay and expiry.
These local runs use Kinmokusei v0.4.11 / Go 1.26.10. The full standard suite,
external CI, browser tests and other SQL reset adapters were not run. No public
recovery routes, mail flow or standard account schema are installed.
See [password reset contracts](../AUTHENTICATION.md#password-reset).

2026-11-11: Authenticated local development error pages verified locally.
`DevelopmentErrorPage` integrates explicitly through `onError`, defaults to
disabled/production and requires authorization plus application-selected details
when enabled. Core tests cover unsafe configuration/direct construction, missing
callbacks, conservative bounded Accept negotiation, JSON priority, raw error and
request-value omission, escaped/invalid-UTF-8 diagnostics, maximum output, invalid
details, callback failures/cancellation, closed states, response preservation and
concurrent close with original error/profiler accounting. Core normal/race tests
passed with implementation coverage 98.2%, raw coverage 95.2%, and unchanged
coverage exclusions. The native example passes check/run, including local HTML,
JSON/remote fallback and close. The Chrome diagnostic fixture checks desktop and
mobile rendering, hostile text remaining inert, expired authentication and close;
its existing profiler live-update/failure/visibility tests also passed. These
local runs use Kinmokusei v0.4.11 / Go 1.26.10. No full standard suite or external
CI was run. Unhandled panic payloads/stacks remain under native recovery and are
not displayed. See [error page contracts](../DEVELOPMENT.md#authenticated-development-error-pages).

2026-11-11: Opt-in profiler automatic updates verified locally.
`handlerWithOptions` captures a zero/manual or 2–60-second refresh interval.
Core tests cover rejected limits, unchanged manual/offline behavior, fresh nonce
matching the fixed script and both CSP policies, escaped adversarial labels,
inherited marker removal and authorization on every request, including close.
The native profiling example checks both modes without a listener. A separate
loopback native fixture and isolated Chrome profile verify actual DOM updates,
HttpOnly credentials, XSS/private-data omission, no inspector samples, hidden-tab
pause and pending abort/resume, a single pending poll, five-second timeout,
network/malformed responses, expired authentication, denied redirects/unrelated
HTML and close. Failed updates preserve the last snapshot and stop further
polling. Desktop/mobile screenshots and history scroll/focus preservation are
checked. Core normal/race tests passed with implementation coverage 98.2%, raw
coverage 95.2%, and existing exclusions unchanged. Kinmokusei v0.4.11 / Go 1.26.10
were used. The full standard suite and external CI were not rerun. The browser
test is included with `KRANBELK_BROWSER=1`; its fixture is always type-checked.
See [automatic-update contracts](../PROFILING.md#automatic-updates).

2026-11-11: Authenticated loopback profiler HTTP inspector verified locally.
`RequestProfiler.handler` requires an active development collector and explicit
authorization callback. Tests cover IPv4/IPv6/mapped loopback peers and hosts,
malformed/remote/zoned peers, DNS-rebinding-style and mismatched absolute hosts,
untrusted forwarding headers, foreign/opaque/duplicate Origin and Fetch Metadata,
GET-only handling, denial before authorization, callback errors/cancellation,
earlier responses and shutdown before/during authorization. A real HTTP server
checks fresh snapshots on reload, no inspector samples, normal access logging,
escaped metadata and private-data omission, sandbox CSP/no-store and removal of
inherited CORS/cache validators. Concurrent HTTP rendering/record/clear/close
passes race verification. The expanded Kinmokusei profiling example passes
check/run with authenticated local access, remote denial and closed-state denial.
Core normal/race tests passed with implementation coverage 98.2%, raw coverage
95.2%, and existing exclusions unchanged. These runs use Kinmokusei v0.4.11 and
Go 1.26.10. The complete standard suite, external CI and browser E2E were not
rerun. The view updates on explicit reload; automatic updates, debug error pages
and SQL/CPU instrumentation remain separate work.
See [HTTP inspector contracts](../PROFILING.md#authenticated-loopback-http-inspector).

2026-11-11: Typed idempotency coordinator integrated with report creation.
`runIdempotent<T>` validates operation/key/callbacks and coordinates atomic
claim, typed load, work and completion through one managed transaction.
Core tests cover fresh/replayed struct results, zero scalar results, canonical
input conflicts, nil references, each callback failure, rollback cleanup,
begin/commit failures, committed delivery errors and skipped/repeated/swallowed
transaction callbacks. The native [typed fixture](fixtures/idempotency.km)
passes check/run with class and struct results and verifies snapshot replay.
Normal core tests and race verification passed; implementation coverage is
98.2%, raw emitted-Go coverage is 95.2%, with existing exclusions unchanged.
The report service now uses this API with its scoped SQL receipt adapter.
SQLite API/HTML tests and React production build/client/HTTP/persistence tests
passed. PostgreSQL 14.24, MariaDB 10.6.23 and MySQL 8.4.11 passed the same
two-process deduplication, input/owner/key boundaries, rollback/reuse, restart
and retention regression scenarios. Both MySQL-family DSNs use
`clientFoundRows=true`. These are local runs with Kinmokusei v0.4.11 and
Go 1.26.10; the complete standard suite, external CI and browser E2E were not
rerun. Storage serialization, atomic claims and shared transaction scope remain
adapter contracts. See [IDEMPOTENCY.md](../IDEMPOTENCY.md).

2026-11-11: Report receipt retention verified on all four SQL backends.
A separate nullable-column/index migration adds completion milliseconds. The
persistence fixture writes a legacy report/audit/receipt before applying that
migration and verifies replay afterward. The service timestamps new receipts
inside their creation transaction using its configured clock.
The maintenance function deletes complete rows strictly before an explicit
cutoff in batches of 1–1000. Tests cover an equal cutoff, rejected limits,
oldest-first ordering and deterministic owner/key ties. Two app processes prune
while a new receipt is created, then drain the remaining eligible rows. Report
and audit counts stay constant through deletion, legacy NULL-time and newer
receipts survive, and deletion adds zero events/jobs. A deleted key can create a
new intent whose newer receipt survives the same cutoff.
SQLite, PostgreSQL 14.24, MariaDB 10.6.23 and MySQL 8.4.11 passed the generated
React HTTP, concurrent-process and restart scenarios. Both MySQL-family DSNs
set clientFoundRows=true. SQLite API/HTML feature tests and React production
build/client/HTTP regressions also passed. These local runs use Kinmokusei
v0.4.11 / Go 1.26.10. Core, generator and adapter sources are unchanged.
See the [retention contract](../examples/feature-workflow/README.md#receipt-retention).

2026-11-11: Server SQL persistence verified for durable report submissions.
Generated React applications used PostgreSQL 14.24, MariaDB 10.6.23 and MySQL
8.4.11 with the schema for each backend. Both MySQL-family DSNs enabled
`clientFoundRows=true`. Ten matching requests across two app processes produced
one creation and nine replays with the same ID. Conflicting concurrent inputs
returned 201 and 409. Case-distinct owners and operation keys stayed separate,
Unicode titles round-tripped, and failed saves released their keys. The fixture
verified report/audit/receipt counts, pending delivery replay, and original IDs
without new hooks after both app processes were stopped and a fresh one started.
SQLite API/HTML feature tests and React build, client, HTTP and persistence tests
passed. These local runs used Kinmokusei v0.4.11 and Go 1.26.10. The server database
coverage uses the React HTTP entrypoint. Browser, full suite, race and remote CI
were outside this run. See the [server DB test instructions](../examples/feature-workflow/README.md#running-the-persistence-test-with-a-server-database).

2026-11-11: SQLite submission receipts connected to bearer API and HTML.
Bearer requests with one valid Idempotency-Key use the shared createOnce service;
absent headers retain legacy creation and numeric JSON IDs. Empty/invalid keys
return 400 without falling back. Matching replay returns 200/unknown, changed
canonical input returns fixed 409. Authenticated/authorized owner-key GET returns
the saved ID or 404; tests check reader/guest denial and no-store. A failed keyed
transaction leaves no claim; reuse by the same owner and independent use by
another owner preserve report/receipt atomicity and hook counts. Pending delivery
replay does not enqueue again. The keyless flow, worker retry and scheduler remain
green in the same fixture.
HTML GET allocates a random key via 303 before displaying its pending-key URL.
Generated form input requires a unique body key matching one URL value: missing,
query-only, repeated and mismatched keys fail 400. CSRF still guards a committed
replay. Same-key/same-input POST returns the original receipt redirect; changed
valid input renders a fixed 409 page with owner-protected recovery links. Pending
GET redirects only the owner's receipt; another owner's key yields a blank form
without disclosure. Flash feedback is session/key-scoped and two same-session
tabs retain independent escaped one-shot input. Tests also cover rollback/key
reuse, pending enqueue, flash outage during GET/replay, no invented replay notice,
complete receipt/report/audit row counts, event/job totals, DB errors and logout.
Kinmokusei v0.4.11 / Go 1.26.10 generated, checked, built and ran API/HTML scenarios.
React production TypeScript/Vite build, client/HTTP and two-process/restart
persistence regressions passed with the shared modules. Logs omit private fixture
values and SQL. Core, generator, adapter and React UI/API sources were unchanged.
These are normal builds; full standard suite, race, browser and remote CI were
not rerun. All three fixtures apply the receipt schema; production migration and
module wiring remain explicit. Other SQL backends, generic response replay and
receipt cleanup policy remain outside this example's contract. See
[bearer API keys](../examples/feature-workflow/README.md#bearer-api-submission-keys) and
[HTML forms](../examples/feature-workflow/README.md#html-forms-and-owned-receipts).

2026-11-10: Durable React/SQLite submission keys passed locally.
The report service now writes an owner/key receipt, Report and ReportAudit in
one managed transaction. Matching canonical title replays return 200 with the
saved string ID and unknown delivery; a changed title returns fixed 409 without
writes/hooks. Fresh saves retain 201/queued and 202/pending. GET submission
lookup is authenticated, authorized and owner-scoped. API/HTML retain their
existing creation contract and shared persistence path.
HTTP tests cover missing/invalid keys, replay, conflict, owner separation,
receipt/Entity atomicity, rollback/key reuse, pending enqueue, CSRF and logout.
Client tests cover stable key headers, 200 replay/409 mapping, exact ASCII keys,
key/ID final-newline rejection, token response validation and GET-only recovery.
The persistence runner starts two independent servers on one private database:
ten matching concurrent requests yield one 201 and nine 200 with one report,
event and job. Concurrent mismatched payloads yield 201/409. Raw duplicate
headers, invalid lengths/characters, owner/key separation, rollback/reuse and
post-commit queue failure pass. After both processes stop, a new process reopens
the database and returns the original ID via replay/GET with empty new queue and
event histories remaining empty. This verifies persistence, not in-memory locks.
Chrome drops every response for one committed key, including transport replays.
The page blocks another submit, recovers by GET, and reloads the pending-key URL
without another application POST. One report/event/job remains; there is no
reliance on the audit-title constraint for submission replay. Recovery UI and
mobile screenshots were inspected. Logs omit private fixtures and SQL traces.
Kinmokusei v0.4.11 / Go 1.26.10 and Node v23.3.0 passed generated source checks,
normal builds, real TypeScript/Vite production build, client/HTTP/persistence and
Chrome tests. Existing API/HTML workflow regressions passed. Core, generator and
adapter sources are unchanged; full standard suite, race and remote CI were not
rerun. Other SQL backends, generic response replay and receipt expiry are outside
this example; memory-backed notifications still need durable staging where
required. See [durable submissions](../examples/feature-workflow/README.md#durable-submission-keys).

2026-11-10: Generated React/SQLite report workflow passed locally.
The generated React app uses the same scoped Entity repositories, title rules
and report service as API/HTML. Cookie JSON routes match one trusted principal
to the session, require CSRF, use no-store and bounded strict input, and return
uint64 IDs as decimal strings. Owned GET receipts never repeat creation and
return unknown delivery status rather than claiming durable tracking.
Client tests cover full-range IDs, malformed/error responses, fixed errors,
same-origin credentials and a single POST attempt. HTTP scenarios cover
guest/reader denial, missing/cross-session CSRF, validation/extra fields/body
limits, owner-only receipts, second-insert rollback, post-commit queue failure,
worker recipients and logout. Output scans reject private strings/SQL traces.
Using Kinmokusei v0.4.11 / Go 1.26.10 and Node v23.3.0, dependency installation,
TypeScript/Vite production build, client tests and source check/build/HTTP tests
passed. An isolated real Chrome session passed title escaping, duplicate-submit
prevention, reload GET, preserved validation input, pending delivery, worker
drain, other-owner rejection and logout. A loopback proxy drops one response
after a committed POST; the page blocks resubmission, with database/event/queue
counts proving one creation. Desktop and 390px screenshots were inspected and
mobile overflow was checked. Instrumented application fetch counts reject
extra calls on double submit, receipt reload and blocked resubmission. Proxy
POST counts are tracked separately: Chrome replayed the disconnected POST on
the wire despite one application fetch. Its duplicate insert rolls back through
the example's global title constraint with no extra event/job; this invariant
does not supply general creation idempotency. A blocked resubmit adds neither
a fetch call nor a proxy POST.
The page guard is not server idempotency and does
not reconcile outcomes across reloads/tabs; delivery remains memory-backed.
React mode is included by `KRANBELK_FRONTEND=1`; browser execution additionally
requires `KRANBELK_BROWSER=1`. The fixture alone owns login/control routes and
insecure loopback cookies. These are ordinary builds, not race-instrumented;
the entire standard suite and remote CI were not rerun. Core, generator and
adapter sources were unchanged. Shell/JavaScript syntax, branch-flow self-test,
whitespace and documentation links/anchors/fences passed.
See the [React workflow](../examples/feature-workflow/README.md#react-reports-and-cookie-authenticated-json).

2026-11-09: Generated HTML/SQLite report workflow passed locally.
The API and HTML modes share scoped report services/repositories and title
normalization/validation. HTML cookie sessions are checked against the single
trusted principal, then form CSRF and the generated URL-encoded adapter guard
writes. Tests cover guest/reader/mismatched-session denial, missing/cross-session/
duplicate tokens, duplicate fields, 413 limits, bounded escaped one-shot feedback,
session isolation, owned receipt GETs and 404 for other/missing records.
A failed second Entity insert rolls back the first and discards hooks. A queue
failure after commit preserves the saved receipt; optional post-commit flash
put/take failure falls back without repeating creation, while pre-save flash
failure aborts before persistence. Generic database errors, logout, retained
private-data omission and separate-context worker delivery are checked.
Kinmokusei v0.4.11 / Go 1.26.10 generated both modes, checked/built their entrypoints
and executed the complete feature scenarios successfully with the default error
handler. Output scanning found no private fixture strings or SQL traces. Shell,
branch-flow and documentation checks passed. Test-only login/logout helpers and
insecure cookies are confined to the fixture. These executables use normal
builds and in-process HTTP; standard-suite/race/browser/remote CI were not rerun.
Core, CLI generator and adapter sources were unchanged. The standard suite now
includes the HTML mode. See [HTML workflow contracts](../examples/feature-workflow/README.md#html-forms-and-owned-receipts).

2026-11-09: Generated query/form/URI request adapters passed locally.
`make request --source` preserves default JSON generation and adds explicit
source-checked scalar adapters. The emitted fixtures verify query decoding,
fresh storage, signed/unsigned ranges, bool/finite float conversion, checked
text, declared duplicate rejection and source mismatch before rules. URL-encoded
form tests cover POST/PUT/PATCH, malformed and missing media types, body limits,
no query fallback, unrelated token fields, and missing/query-only versus valid
body CSRF tokens. URI/query readers ignore other parameter sources and GET
bodies. Existing JSON typing, strictness and application-rule checks remain green.
Using Kinmokusei v0.4.11 / Go 1.26.10, source checks, both request fixtures,
CLI harness normal/race and generator normal/race suites passed. Generator
coverage is 92.1%. The emitted fixtures are normal builds; the Go CLI/generator
suites provide separate race instrumentation. Branch-flow self-test, shell/Go
formatting and documentation links passed. The standard suite and remote CI
were not rerun; core/adapter sources were unchanged. See
[request source generation](../REQUEST_VALIDATION.md#generate-form-query-and-uri-requests).

2026-11-08: Typed JSON request generation passed locally.
`make request --fields` creates a namespaced class, private raw scalar DTO and
fresh-storage input factory with checked text construction. The generated-app
fixture verifies numeric/bool/text round trips, signed/unsigned boundaries,
zero-valued fresh input, preserved whitespace, malformed/unknown/trailing JSON,
type/range failures, source mismatch and body limits before application rules.
Explicit rule issues return 422 without reaching the handler. CLI tests cover
help, arity, invalid names/types/modifiers, no writes for invalid generation,
existing-file preservation, invalid-force preservation and explicit overwrite.
Generator unit cases also cover schema size/count limits and normalized duplicates.
The SQLite authentication-to-notification example now uses the generated request;
its normalization, rollback, commit-time delivery failure, worker and scheduler
checks pass. Using Kinmokusei v0.4.11 / Go 1.26.10, source checks, the request
fixture, CLI harness normal/race and generator normal/race suites passed.
Generator coverage is 91.9%. The emitted request/workflow executables are normal
builds; the CLI and generator Go suites supply separate race instrumentation.
Branch-flow self-test, shell/Go formatting and documentation checks passed.
The new script is part of the standard suite; the entire standard suite and
remote CI were not rerun. Core/adapter sources were unchanged.
See [request generation](../REQUEST_VALIDATION.md#generate-a-typed-json-request).

2026-11-08: Server-rendered HTML project preset passed locally.
`new --preset html` creates a ViewSet loader, shared layout/page, typed page data,
Result controller/routes, named greeting and JSON health. The generated fixture
checks contextual escaping, CSP/no-store/provider headers, parsed-template
snapshot isolation and missing/malformed-template rejection before route installation.
Real compiled HTTP checks cover escaped greeting data, HTML/JSON types, 404/405
and response policies. CLI tests verify smoke/routes, and the compiled application
refuses startup after a template syntax error. Generator tests cover all three
presets and each optional database choice.
Using Kinmokusei v0.4.11 and Go 1.26.10, source checks, the generated fixture,
HTML CLI/HTTP harness normal/race, existing React preset normal/race and generator
normal/race suites passed. Generator coverage is 91.5%. The generated server and
fixture binaries are ordinary builds; the Go harness supplies race instrumentation.
Branch-flow self-test, shell/Go formatting and documentation checks passed.
The new HTML script is wired into the standard suite; the entire standard suite,
remote CI and browser rendering were not rerun for this increment. Core sources
were unchanged. Template files must be deployed alongside the executable and
resolved from the application root. The starter has no session/auth/form workflow.
See [the generated HTML starter](../VIEWS.md#generated-html-application).

2026-11-08: Schedule metadata inspection passed locally.
`TaskScheduler.snapshot()` returns independently owned metadata in registration
order without invoking the clock/callbacks, advancing due times or freezing
configuration. Tests cover empty/closed instances, mutation isolation, due
execution after inspection, in-callback/running/failed state, and concurrent
registration/readers. The Kinmokusei scheduler example exercises the public API.
`schedule:list` returns a JSON array without running due callbacks. The real CLI
checks empty registries, metadata order/duration/UTC time, inherited work/list
and once overrides, incompatible/old entrypoint rejection, invalid arguments,
nonregular files and compilation failure. Existing worker/scheduler tests pass.
Kinmokusei v0.4.11 / Go 1.26.10 source checks, example execution and core,
background CLI and generator normal/race suites passed. Implementation coverage
is 98.2%, raw coverage is 95.2%, and generator coverage is 91.5%. Formatting,
branch-flow self-test and documentation checks passed. The entire standard suite
and remote CI were not rerun. See [schedule inspection](../SCHEDULER.md#inspecting-registered-schedules).

2026-11-08: Scheduled task generation passed locally.
`make task Reports/Generate` creates a class handler that preserves cancellation
and deadline errors and fails explicitly while unimplemented. The generated
application registers its bound method with the scheduler; fake-clock checks
verify no early execution, exactly one due invocation, and CLI propagation of
both unimplemented and application errors. Help, namespace/suffix handling,
invalid names/arity, existing-file preservation and explicit overwrite passed.
Kinmokusei v0.4.11 / Go 1.26.10 source checks and the complete background CLI
normal/race suites passed. The complete generator normal/race suites also passed,
with 91.5% statement coverage. Existing worker/scheduler signal, forced shutdown
and failure handling remained green. Core and SQL adapter sources were unchanged;
the entire standard suite was not rerun for this increment. See
[task generation](../SCHEDULER.md#scheduler-command).

2026-11-08: Generated SQLite API feature workflow passed locally.
The real CLI creates the standard app and Report/ReportAudit class Entities.
Authentication, scoped DI, strict typed JSON, body/Unicode/byte limits, committed
SQL visibility in event listeners, rollback with discarded hooks, isolated
principal-derived recipients and committed-but-pending delivery passed.
The worker recovers one transient mail failure with bounded retry; the fake
clock advances an hourly reminder without sleeping for the interval. No network
listener, SMTP service or external queue is used. The runner rejects private
fixture values and SQL traces in process output. Adapter race tests also verify
discarded default/debug SQL logs and an explicitly parameterized session logger.
Using Kinmokusei v0.4.11 and Go 1.26.10, the complete standard configuration
(`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1`) ran in consecutive
sections with unchanged validation commands; both exited 0. Core implementation
coverage is 98.1%, raw emitted-Go coverage is 95.1%, and generator coverage is
91.5%. The adapter normal, race and CGO-disabled suites, branch-flow self-test,
formatting and documentation checks passed. The generated workflow executable
runs normally; the core/adapter/CLI suites supply separate race instrumentation.
Remote CI and the generated React/Vite production build were not run.
See the [workflow tutorial](../examples/feature-workflow/README.md).

2026-11-08: Offline request profile HTML reports passed locally.
The independent core normal/race suite and default/HTML-output example modes
passed using Kinmokusei v0.4.11 and Go 1.26.10. The complete standard test
configuration with `KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1`
ran in consecutive sections with unchanged validation commands; both exited 0.
Core implementation coverage is 98.2%, raw emitted-Go coverage is 95.2%, and
generator coverage is 91.5%. Tests parse the report DOM to verify escaped labels,
UTF-8 replacement, fixed document policies and absence of active/link/resource
elements and injected attributes. Disabled/closed/unsafe collectors return no HTML.
Empty states, placeholders, flags, maximum duration/count summaries, 4096 rows
below 20 MiB, independently owned output, and concurrent recording/rendering/
clear/close pass. Real request secrets remain absent from the report. Snapshot
capture releases the collector lock before rendering; exported data is not revoked
by later clear/close. Headless Chrome rendered the static demo at 1440×1000 and
390×1000, and both screenshots were inspected. Branch-flow self-test, Go formatting
and documentation links/whitespace passed. HTTP publication/file ownership remain
application-controlled. This is local static-report browser verification, not
login/React E2E; the live inspector, debug error display and SQL/CPU instrumentation
remain unimplemented. Remote CI and generated React/Vite production build were
not run. See [HTML report contracts](../PROFILING.md#offline-html-report).

2026-11-08: Development request profiling passed locally.
The independent core normal/race suite and executable Kinmokusei profiling example
passed using Kinmokusei v0.4.11 and Go 1.26.10. The complete standard test
configuration with `KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1` was
split into consecutive sections without changing validation commands; both
completed with exit code 0. Core implementation coverage is 98.1%, raw emitted-Go
coverage is 95.1%, and generator coverage is 91.5%.
Tests cover disabled defaults, explicit development enablement, unsafe direct
construction, copied options, capacity/metadata exact and overflow bounds,
chronological eviction at 4096 rows, independently owned strings/snapshots,
clear/close, and 32 concurrent writers/readers. HTTP checks preserve existing
logging and success/error/panic/abort/404/405 behavior, omit private IDs, raw URL
values, headers, cookies, bodies and exception content, and add no inspector route.
Deadline and explicit cancellation remain distinct; native redirects are outside
the middleware observation point. Factory and constructor implementation coverage
is retained. Branch-flow self-test, shell syntax, formatting and documentation
links/whitespace passed. Environment labels and custom exports are application-owned.
The profiler UI and SQL/CPU instrumentation remain unimplemented. These are local
HTTP/fixture results; remote CI, a real browser and the generated React/Vite
production build were not run. See [profiling contracts](../PROFILING.md).

2026-11-07: Authenticated feature testing passed locally.
The independent core normal/race suite and updated executable feature example
passed using Kinmokusei v0.4.11 and Go 1.26.10. The standard configuration
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
ended with status 143 near its final React project setup. Preceding stages
passed; the remaining React generation/smoke/API checks were rerun separately
and completed with exit code 0. Core implementation coverage is 98.1%, raw
emitted-Go coverage is 95.1%, and generator coverage is 91.5%.
Tests verify explicit test authentication, per-client selection/guest reset,
unchanged real verifiers, normal authorization/scoped DI/CSRF/body limits,
invalid keys, nil/typed-nil and zero principals, name/type and verified/raw-text
separation, malformed/canceled/expired contexts, preserved cookies, in-flight
selection snapshots, 32 concurrent requests/selections, and registry cleanup
after responses and recovered panics. Actual HTTP credentials cannot forge the
private in-process reference. The example checks guest/forbidden/authorized
requests before scoped DI, queued notification delivery, worker execution, and
fake-clock scheduling. Principal objects remain caller-owned and are not
deep-copied. Branch-flow self-test, Go formatting and documentation links/whitespace
passed. These are local HTTP/fixture results; remote CI, a real browser and the
generated React/Vite production build were not run.

2026-11-07: Concurrent development servers passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
completed with exit code 0 using Kinmokusei v0.4.11 and Go 1.26.10. Core
implementation coverage is 98.1%, raw emitted-Go coverage is 95.2%, and
generator coverage is 91.5%. The independent watch suite also passed normally
and under race detection. Tests verify `serve --frontend` with/without watch,
relative npm executable paths, dev metadata validation without starting tools
or reflecting contents, startup failures, backend-only reload, initial build
failure recovery, independent zero/nonzero exits, peer cleanup and error joining.
A frontend exit cancels an active compiler. Both children receive shutdown before
waiting, share one grace deadline, and observe a latched second signal; PID checks
verify exited children were reaped. The emitted supervisor runs under race
instrumentation. An actual compiler/generated API and a signal-aware HTTP/proxy
frontend fixture respond together and retain the frontend across backend reload.
Existing asset, React wiring, SQLite, lifecycle, generator, and consumer checks
also passed. Branch-flow self-test, shell syntax, formatting and documentation
links/whitespace passed. Only direct children are supervised; tools own descendant
shutdown. Actual npm execution covers the asset-build fixture, not a Vite dev
server. The generated React/Vite production build, real browser, and remote CI
were not run. See [lifecycle](../DEVELOPMENT.md#frontend-development-server).

2026-11-07: Opt-in frontend wiring in new React presets passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
completed with exit code 0 using Kinmokusei v0.4.11 and Go 1.26.10. Core
implementation coverage is 98.1%, raw emitted-Go coverage is 95.2%, and
generator coverage is 91.5%. Generated integration checks verify absent settings,
the commented `.env.example`, disabled wiring, dotenv settings, process precedence,
explicit empty values, malformed configuration, sanitized bundle errors, and
independent application snapshots. New React route registration returns a Result
consumed by main, provider boot, route listing, and smoke callers. API presets
retain void registration and do not generate the frontend module. CLI route and
smoke commands execute built entrypoints in the project's working directory;
dotenv-only success/failure and process configuration pass normally and under
race detection. A compiled generated server verifies HTML/assets/API/404 responses,
request IDs, graceful shutdown, and invalid-bundle failure before listening without
reflecting the configured path. Existing SQLite, lifecycle, generator, consumer,
security, and generated API/React checks also pass. Branch-flow self-test, shell
syntax, formatting and documentation links/whitespace passed. These are local
HTTP/fixture results; a real browser, the generated React/Vite production build,
and remote CI were not run. See [configuration](../FRONTEND.md#generated-react-applications).

2026-11-07: Frontend bundle delivery passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
completed with exit code 0 using Go 1.26.10. Core implementation coverage is
98.1%, raw emitted-Go coverage is 95.2%, and generator coverage is 91.4%.
The independent core/race suite and executable Kinmokusei HTML/JS/API example
also passed. Tests cover directory/FS snapshot loading, explicit page routes,
fallback files and API precedence, unknown page/API 404 and known-method 405,
Unicode/percent filenames, HEAD, MIME/nosniff/cache headers, ETags, conditional
GET and ranges. Hidden/maps/traversal/backslash/control paths and nonregular
public entries are refused. Root/index/nil/read/open/stat/close/walk failures
return generic errors without private content or filesystem paths. File-count
and byte boundaries pass exactly and fail on overflow; input mutation cannot
change captured data, and 64 readers run concurrently. Committed/aborted
responses, cancellation and default/custom Result fallback error logging are
preserved. Branch-flow self-test, shell syntax, formatting and documentation
links/whitespace passed. These are local HTTP/fixture results; a real browser,
the generated React/Vite production build, and remote CI were not run.

2026-11-07: Frontend asset build CLI passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 KRANBELK_REAL_NPM=1 sh scripts/test.sh`
completed with exit code 0 using Go 1.26.10. Core implementation coverage is
98.1%, raw emitted-Go coverage is 95.2%, and generator coverage is 91.4%.
The independent asset suite also passed normally and under race detection.
Tests verify standalone asset builds, frontend-before-backend ordering, custom
output paths, paths with spaces, relative executable resolution, missing tools,
frontend/backend failures, and plain backend builds without valid frontend
metadata. Invalid/missing/symlink metadata, JSON/script shape, empty scripts,
exact/overflow 1 MiB bounds, and omission of metadata from errors are checked.
Signals cover graceful cancellation, deadline force, original stop failure, and
cancellation as the first tool finishes; remaining stages do not start.
The actual npm fixture runs a small Node script without installing dependencies.
Generated React dependency installation and the full TypeScript/Vite build were
not run locally; the optional frontend test path now uses `build --frontend`.
Existing background/watch/Outbox lifecycle tests passed after sharing command
management. Branch-flow self-test, shell syntax, formatting and documentation
links/whitespace passed. These are local results, not a remote CI result.

2026-11-07: Development source watching passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.2%, and generator coverage is 91.4%. The independent watch suite also
passed normally and with race detection. Tests check `serve --watch`, content
changes with preserved size/mtime, excluded output/frontend/storage trees,
coalesced saves, old-process exit before restart, initial/later build failure
recovery, and edits during a delayed build that suppress a known stale result.
Process fixtures verify active-build cancellation, shutdown expiry, second
signal, normal/failed application exit, and independent stop failures. A copied
test executable runs the emitted watch loop itself with race instrumentation.
An actual compiler/generated HTTP application changes its response after editing
routes. Snapshot tests cover skipped symlinks, `.env` hashing without reflected
values, and exact/overflow limits of 8 MiB per file, 64 MiB total, and 8192 files.
CLI help/missing entrypoint/invalid grace, branch-flow self-test, shell syntax,
Go formatting and documentation links/whitespace passed. These are local
results, not a remote CI result; frontend build/serving remains separate work.

2026-11-06: Fake history assertions passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; implementation coverage is 98.1%, raw emitted-Go coverage is
95.2%, and generator coverage is 91.4%. Tests check exact matching counts and
absence on queue/mail/notification fakes, nil matchers and negative counts,
zero matches among nonmatching entries, successful history only, retained
enqueue history after dequeue, and pending failure preservation. Mismatches
exclude recorded recipients, bodies and payloads. Independent snapshots support
matcher mutation/reentry, new work during matching, propagating matcher panic,
close clearing history, and 32 concurrent writers/assertions. The executable
source example verifies an in-process POST, queued mail/audit delivery with a
worker-owned context, and fake-clock scheduling without sleeps or external
delivery. Branch-flow self-test, shell syntax, Go formatting and documentation
links/whitespace passed. These are local results, not a remote CI result.

2026-11-05: Named-route metadata passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; implementation coverage is 98.1%, raw emitted-Go coverage is
95.2%, and generator coverage is 91.4%. The focused core/race suite and runnable
source example also passed. Tests cover method-specific names on shared paths,
nested groups, custom/Result handlers, independent snapshots and applications,
anonymous/native routes, middleware abort/preflight, errors and recovered panic,
404/405, redirects outside the handler chain, and 64 concurrent requests with
descriptor reads. Headers, query parameters, cookies and request-scoped string
values cannot select the registered name; failed native registration does not
publish metadata for an existing handler. Generated CLI output preserves
anonymous rows and appends registered names; actual JSON logging verifies
`route_name` and absence of private request/error data. Branch-flow self-test,
shell syntax, formatting and local documentation links also passed. These are
local results, not a remote CI result.

2026-11-05: Named catch-all URL generation passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.2%, and generator coverage is 91.4%. Focused core/race and the runnable
named-route example also passed. Tests cover final whole-segment wildcard
registration, mixed ordinary/group parameters, per-segment escaping, explicit
root/trailing slashes and native capture regeneration. Unicode, reserved/raw
bytes and literal percent encodings roundtrip without another decode. Invalid
patterns cannot reserve a name or install a route. Dot/empty interior segments,
double leading slashes, backslashes and ASCII controls refuse; 64 segments,
4096 normalized input bytes and 8192 encoded bytes are checked at exact bounds,
including a native leading slash at maximum input length. Query composition,
actual HTTP/redirects, root authority separation, private value errors and
64 concurrent generations passed. Existing SQLite notes/shared cache/Outbox,
CLI/race, Entity/Repository, lifecycle and React-preset smoke checks passed.
Branch-flow self-tests, Go formatting, whitespace and document links passed.
These are URL-generation rules, not inbound filtering, resource authorization
or automatic filesystem serving. Remote CI, browser tests, frontend build and
external delivery were not run.

2026-11-04: Named-route query generation and repeated-value reads passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.1%, and generator coverage is 91.4%. Focused core/race and the runnable
named-route example also passed. Application/nested-group URL generation keeps
path parameters separate, sorts keys, preserves repeated-value order and empty
values, omits empty arrays, and retains literal bracketed names/raw protocol bytes.
Tests cover 128-key/512-value limits, individual byte limits, exact 8192-byte
encoded queries and escape expansion, ASCII-control refusal, private error text,
existing route/path guards and detached groups. Actual HTTP and redirects
roundtrip query data; 64 concurrent generators preserve stable output. queryAll
returns independent arrays, preserves single-value/fallback semantics and isolates
32 concurrent requests. Existing SQLite notes/shared cache/Outbox, CLI/race,
Entity/Repository, lifecycle and React-preset smoke checks passed. Branch-flow
self-tests, Go formatting, whitespace and documentation links passed. These are
generation limits, not inbound validation or deployment URL limits. Remote CI,
browser tests, frontend build and external delivery were not run.

2026-11-04: Explicit Outbox renewal and lock-time ownership checks passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.1%, and generator coverage is 91.4%. Focused core/race and the CGO-disabled
Outbox example also passed. Renewal retains the current owner token and attempt
budget, returns persisted job/attempt data, and neither accumulates intervals nor
shortens the stored deadline under a backward clock/shorter policy. Exact expiry,
stale owners, pending/failed/completed jobs refuse renewal. WAL/rollback-journal
tests exercise 32 concurrent renewals and acknowledgment races. Claim, ack, retry
and renew each wait for the writer lock before sampling time; expiry/cancellation
while blocked cannot mutate an old claim, and a new claim gets a fresh interval.
Corrupt metadata, invalid context/clock, SQL failure and suppressed renewal roll
back the update. The fake-clock source example confirms survival past the old
deadline and refusal after completion without sleeping. Existing SQLite notes,
shared cache, CLI/race, Entity/Repository, lifecycle and React-preset smoke checks
passed, as did branch-flow self-tests, Go formatting, whitespace and document
links. No schema migration is needed. This is explicit custom-worker renewal;
standard delivery retains its fixed context deadline, with no automatic heartbeat
or overall duration cap. Remote CI, browser tests, frontend build and external
delivery were not run; idempotency and overall job deadlines remain app-owned.

2026-11-04: Shared SQLite cache passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.1%, and generator coverage is 91.4%. Focused core/race and the standalone
CGO-disabled shared-cache example also passed. Tests cover explicit schema and
persisted capacity configuration, settings conflicts, TTL equality and overflow,
byte-exact namespace/key separation, cached empty values, JSON helpers and
read-only hits. Separate connections under WAL and rollback journals preserve
the shared insertion limit and permit replacement at capacity. Sixteen producer
processes admit exactly five entries; a fresh process reads/removes them through
HTTP. Reopening retains data, wrapper close retains borrowed pools/shared rows,
and time is sampled after writer-lock acquisition. Cancellation while waiting
leaves rows untouched; invalid inputs, corrupt data/settings, missing schema,
SQL failures and suppressed value writes/removals return errors. Existing SQLite
notes, CLI/race, Entity/Repository, lifecycle and React-preset smoke checks passed.
Branch-flow self-tests, Go formatting, shell syntax, whitespace and documentation
links passed. A CGO-disabled process check was added to CI; remote CI, browser
tests, frontend build and external delivery were not run. This optional backend
uses SQLite; file-size budgets, clock synchronization and post-commit cache
updates remain application-owned.

2026-11-04: Allowed request hosts passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed with exit code 0
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.1%, and generator coverage is 91.4%. Focused core/race and the HTTP policy
example also passed. Tests cover canonical DNS/IPv4/bracketed-IPv6 authorities,
explicit ports, malformed/ambiguous values, size bounds, captured configuration,
failed-update retention and startup configuration through prebuilt handlers/servers.
Unlisted hosts and URL authority conflicts cannot use forwarding/Origin/header-map
spoofs. Fixed 400/no-store refusals precede redirects, routes, fallback handlers,
request logging and middleware, leave bodies unread/unclosed and omit HEAD bodies.
Host-aware TestClient cookie isolation, 64 concurrent mixed requests, actual HTTP
and Kernel-managed serving are verified. Existing SQLite notes, CLI/race,
Entity/Repository, lifecycle and React-preset smoke checks passed; branch-flow
self-tests, Go formatting, whitespace and documentation links also passed.
This is startup-only opt-in policy; serving the native Gin engine directly
bypasses it. These are local results; remote CI, browser tests, frontend build
and external delivery were not run.

2026-11-03: Origin/Referer and Fetch Metadata protection passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.0%, and generator coverage is 91.4%. Focused core/race and the HTTP policy
example also passed. The matrix covers app/nested-group scope, strict/compatible
missing evidence, every known site signal, exact Origin/Referer matching, Origin
precedence and configured cross-site frontend exceptions. Duplicate/opaque/invalid
origins, malformed/oversized referrers, unknown/ambiguous metadata and substring,
Host and forwarding spoof attempts refuse. Configuration is atomic and captured.
The guard does not read/close bodies; no-store refusals and Vary merging, safe
methods, fallback scope, CORS preflight, response/cancellation state and CSRF
lookup precedence are tested. Sixty-four concurrent mixed senders and actual
HTTP requests preserve policy boundaries. Existing SQLite notes, CLI/race,
Entity/Repository, lifecycle and React-preset smoke checks passed, along with
branch-flow self-tests, Go formatting, whitespace and documentation links.
These are local results; remote CI, actual browser tests, frontend build and
external delivery were not run. Headers are forgeable outside browsers; retain
credentials, permissions and CSRF tokens. This unsafe-method policy does not
isolate safe resources or validate request hosts, and compatibility mode explicitly
permits some missing-evidence requests.

2026-11-03: Structured CSP, request nonces and report-only passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 95.0%, and generator coverage is 91.4%. Focused core/race and the view example
also passed. Tests cover atomic configuration, sorted/deeply captured directives,
exact header-size limits including nonce overhead, invalid/injectable source
values, static nonces and missing/unsupported/duplicate nonce selectors.
Nonces use 32 cryptographic random bytes and unpadded base64url; 64 concurrent
requests get distinct values while stacked enforced/report-only policies share
one request's value. Incoming headers do not supply it. Missing/invalid request
state, cancellation and committed/aborted response paths are covered. CSP headers
precede error/404/405/preflight responses when installed in that order. ViewSet
binds explicit nonce data with ordinary escaping, reasserts no-store and discards
buffered HTML after state corruption. Actual HTTP header checks and generated
CSP opt-in checks passed, as did existing SQLite notes, CLI/race, Entity/Repository,
lifecycle and React-preset smoke checks. Branch-flow self-tests, Go formatting,
whitespace and documentation links passed. These are local results; remote CI,
actual browser CSP enforcement, frontend build and external delivery were not run.
Policy semantics, browser support, nonce-aware cache deployment and reporting
endpoints/collection remain application-owned.

2026-11-03: Bounded multipart CSRF passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.9%, and generator coverage is 91.4%. Focused core/race and the executable
CSRF example also passed. Application/group configuration is atomic and captured.
Tests refuse duplicate/file/transfer-encoded tokens, malformed/truncated MIME,
ambiguous headers/dispositions, existing form caches, missing bodies and exceeded
byte/part bounds before expected-token lookup. Native form parsing and temporary
files are absent during scanning; an unchanged replay supports native form values
and binary upload bytes afterward. Header precedence and safe methods leave the
body unread, canceled/read-failed requests and body callbacks committing/aborting
responses stop subsequent work, and 32 distinct concurrent sessions retain their
token boundaries. Actual chunked HTTP uploads cover acceptance, the CSRF cap's
403 and an outer body cap's 413. The session-authenticated example checks upload
handoff and cross-session rejection with universal/per-file limits. Existing
SQLite notes, CLI/race, Entity/Repository, lifecycle and React-preset smoke checks
passed, as did branch-flow, Go formatting, whitespace and documentation links.
These are local results; remote CI, frontend build and external delivery were
not run. Multipart bounds apply to body-token parsing; keep universal body/file
limits for the header-token path and choose a concurrent-upload memory budget.

2026-11-03: Opt-in HSTS passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.9%, and generator coverage is 91.4%. The focused core/race suite also passed.
Application/group tests verify native TLS and explicit terminator IP/CIDR trust,
IPv4/IPv6/mapped boundaries, ignored spoofed/duplicate/list/whitespace scheme
values, URL/forwarded-IP independence and Unix/typed-nil local metadata. Actual
HTTP/TLS servers confirm transport classification. Validation errors leave no
partial middleware; options/range snapshots, zero-age withdrawal, subdomains,
preload prerequisites, group/handler replacement and concurrent mixed transports
are covered. Policies precede error/404/405/CORS-preflight responses as configured.
The executable HTTP-policy example refuses implicit scheme forwarding; generated
applications retain opt-in HSTS even with a supplied HTTPS scheme header. Existing
SQLite notes, CLI/race, Entity/Repository, lifecycle and React-preset smoke checks
passed. Branch-flow self-tests, Go formatting, shell syntax, whitespace and
updated-document link checks also passed. These are local results; remote CI,
frontend build and external delivery were not run. HSTS advertises browser policy;
TLS/certificates/redirects and domain-wide preload decisions remain deployment-owned.

2026-11-03: Bounded SQL session cleanup passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. Final focused notes and SQL session
fixtures passed on SQLite, PostgreSQL 17, MariaDB 11.4 and MySQL 8.4. Server
checks used disposable isolated containers removed with their temporary data.
Tests cover bounded/idempotent counts, idle/absolute expiry, live-row retention,
corrupt optional JSON, invalid limits/contexts, missing/closed storage and
concurrent calls across pools. MySQL/MariaDB use direct limited DELETE to avoid
the derived-selection lock upgrade observed in concurrent InnoDB testing.
Notes maintenance verifies the existing key fingerprint without migrations,
metadata pinning, account seeding or web startup. Tests retain settings/history
and live sessions, refuse missing/changed keys and absent schema, encode special
file-path characters and prevent database creation even after preflight unlink.
A deliberately failed later pass preserves earlier committed deletions. Separate
command processes run without administrator credentials and verify JSON counts,
pass budgets and refusal without success output. The public script's `prune --help`
also passed. Existing CLI/race, Entity/Repository, lifecycle and React-preset smoke
checks passed, as did branch-flow, shell syntax, whitespace and documentation-link
checks. These are local results; remote CI, frontend build and external delivery
were not run. Row/pass bounds do not cap scans, query duration or total stored
sessions; concurrent zero counts do not guarantee an empty backlog. Applications
own scheduling and later retries.

2026-11-03: Account-wide session logout passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. The focused core/race and notes suites
also passed. The SQL session fixture passed on SQLite, PostgreSQL 17, MariaDB
11.4 and MySQL 8.4; server checks used isolated disposable containers that were
removed afterward. The optional SessionRevocationStore leaves the existing
SessionStore contract intact. Memory revocation holds one mutex and SQL uses a
parameterized DELETE with binary identity comparison. Tests retain anonymous,
case/accent/Unicode-distinct and quoted subjects, remove flash/attributes, reject
invalid subjects/contexts and return idempotent counts. Sixteen memory callers
count 32 deletions once; eight SQL callers across pools count eight once.
SQLite also exercises a NOCASE subject column. SessionRevoker derives the subject
from current credential-bound authentication, captures its adapter and clears
the cookie after confirmed bulk/per-ID revocation. Stale/anonymous identity,
nil callbacks/context, cancellation, negative counts, backend failures and
authentication/revocation callbacks committing or aborting responses fail
without a successful cookie. Notes requires CSRF, recent proof, quotas and an
empty body; failed SQL DELETE retains peers, successful logout revokes the actor
and peers while retaining another account, persists across restart and permits
fresh login without changing credentials. Independent-process fixtures revoke
two sessions and retain a reader account. Existing CLI/race, DB/Entity/Repository,
external-consumer, lifecycle and React-preset smoke checks passed. Branch-flow
self-tests, shell syntax, Go formatting and whitespace checks passed. These are
local results; remote CI, frontend build and external delivery were not run.
Already-authenticated requests may finish and new credential verification can
establish later sessions; this operation preserves account credentials/policies.

2026-11-03: Optional shared SQL sessions in notes passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. The focused final notes fixture and
`sh scripts/test_sql_session.sh` (SQLite) also passed. Notes now selects the
existing SQL session, flash and attribute adapters with a protected master-key
setting, using a separate derived key for stable recent-authentication signing.
Migrations 1–9 remain unchanged; frozen versions 10–16 install session storage
and its configuration fingerprint. Tests cover anonymous bootstrap/login across
instances, ID/CSRF rotation and old-proof refusal, full shutdown/restart retaining
authenticated cookies, recent grants, escaped one-shot feedback and absolute
deadlines. Logout/password changes reject peer sessions; copying a recent grant
to another session remains forbidden and fresh confirmation restores that grant.
Missing/short/oversized/changed keys and missing columns refuse startup.
Attribute preparation failure and missing session storage return generic 500
without a fresh cookie or memory fallback. In a separate fixture one process
issues a session, eight independent processes authenticate with it and exactly
one consumes the flash; later processes verify the recent grant, log out and
refuse the old cookie. Test credentials stay in a private temporary handoff file
and are not printed. Existing CLI/race, DB/Entity/Repository generation,
external-consumer, lifecycle and React-preset smoke checks passed. Branch-flow
self-tests, shell/TOML syntax and whitespace checks passed. These are local
results; remote CI, frontend build and external delivery were not run. Shared
mode is opt-in; key/mode rollout, SQL expired-row pruning, retention and total
session-capacity policy remain application-owned.

2026-11-03: Shared notes authentication limits passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. The focused core/race suite and the
final notes fixture with frozen migrations also passed. SQLiteRateLimitStore's
explicit configure operation pins/verifies settings without creating, consuming,
pruning or resetting buckets; tests cover repeated calls across pools, exhausted
and expired counters, conflicting configuration, cancellation and storage errors.
The notes master-key setting derives separate authentication/store keys and
selects shared login, registration, sensitive-operation and bootstrap quotas.
Two app instances share HTML/JSON budgets and retain denials after restart.
Missing, short, oversized or changed keys refuse shared startup; a missing
bucket table produces generic 500/no cookie without falling back to memory.
A deliberately corrupt stored password still gets 429 after exhaustion, proving
that denied work does not enter verification. Eight independent processes reach
credential work exactly three times and return 429 five times; a later process
remains denied. Migrations 1–6 stay unchanged and versions 7–9 snapshot the quota
schema. Existing CLI/race, generated DB/Entity/Repository, external-consumer,
lifecycle and React-preset smoke checks passed. Branch-flow self-tests, shell
syntax, Go formatting and whitespace checks passed. These are local results;
remote CI, frontend build and external delivery were not run. Notes sessions and
recent-authentication grants still require affinity or separately configured
shared stores/stable signing keys when distributing authenticated requests.

2026-11-03: HTML notification channel integration passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.1%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. The focused core/race suite also passed.
The configured channel maps title/body/recipient into a trusted HTMLMailTemplate,
retains the existing version-1 notification-job envelope and sends through the
existing MailTransport. Tests cover fixed envelope addresses, escaped HTML with
unchanged plain text, captured adapters, invalid configuration/notifications,
nil/canceled contexts, missing fields and preserved transport error identity.
Thirty-two concurrent dispatches retain distinct subject/text/HTML combinations.
Queue delivery uses a worker context after producer cancellation. SQLiteOutbox
tests verify rollback without sending, a failed send retaining its pending
attempt, database reopen, stable-ID retry using the worker's updated layout and
acknowledgment only after success. Both executable SQLite examples render escaped
HTML through fake transports. Existing CLI/race, generated DB/Entity/Repository,
external-consumer, lifecycle and React-preset smoke checks passed. Branch-flow
self-tests, Go formatting and whitespace checks passed. These are local results;
no remote CI, frontend build or live-provider notification was run. Templates
belong to worker configuration; layout changes also affect pending/retried jobs.
The channel adds no attachments, payload limits remain unchanged, and Outbox
delivery retains its existing at-least-once contract.

2026-11-03: Bounded explicit-byte mail attachments passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.0%, raw emitted-Go coverage
is 94.8%, and generator coverage is 91.4%. The focused core/race suite also passed.
MailAttachment snapshots input bytes and exposes only copied payload reads;
MailMessage.attach validates before changing its list. Tests cover Unicode/ASCII
filename metadata, path/control/invalid-UTF8 refusal, concrete non-composite MIME
types, nil/duplicate entries, exact 5 MiB per-file and 10 MiB aggregate limits,
ten-file capacity and unchanged prior state after a failed append. Direct public
field mutation cannot bypass validation before callback/SMTP dialing. Mixed MIME
parsing and actual verified-TLS SMTP delivery recover both plain and nested HTML
alternatives and byte-exact binary/empty attachments. Base64 padding/chunk cases
at 0/1/2/3/56/57/58/114/115 bytes keep lines within 76 characters. Fresh outer and
nested boundaries, Unicode filename decoding, input/history list isolation,
immutable shared payloads, failed-send history and 32 concurrent sends pass.
Cutting output at every byte propagates partial mixed/alternative/attachment
write errors. The KM example renders and records a CSV attachment on HTML mail.
Existing SQLite/shared quota, runtime allow fixture, worker/Outbox CLI, generated
DB/Entity/Repository, external-consumer, lifecycle and React-preset smoke checks
passed. A separate Go 1.25.0 binary still verifies the unsupported HTML-runtime
refusal after this source change. Branch-flow self-tests, formatting and whitespace
checks passed. These are local results, not remote CI, live-provider delivery,
client rendering, malware scanning or streaming/inline-image support. MIME type
parameters and attachment-bearing notification-job envelopes are not implemented;
queue/outbox payload limits remain unchanged. No frontend build or external
notification was run.

2026-11-03: Escaping HTML mail templates and patched-runtime refusal passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully
using Go 1.26.10; core implementation coverage is 98.0%, raw emitted-Go coverage
is 94.7%, and generator coverage is 91.4%. The focused core/race suite also passed.
Source-level KM examples and the runtime fixture exercise named values through
public factories across the package boundary. Core tests cover unchanged plain
subject/text values, HTML/quoted-attribute/URL/JavaScript escaping, literal nested
CSS closing braces, inert unsafe-URL output, missing values in all three sources,
header/envelope validation and native uninitialized-template refusal. Input name,
count, UTF-8 and byte budgets, source limits, raw expansion and escaped output
limits include exact 1 MiB boundaries. Repeated overflow returns without a blocked
producer or partial message; 32 concurrent renders retain distinct data, and an
actual local verified-TLS SMTP exchange decodes the rendered alternatives.
Template errors do not expose source markup or submitted values. Runtime policy
tables and separate real binaries verify Go 1.26.10 acceptance and Go 1.25.0
refusal before HTML mail template execution/ViewSet registration. CI Go jobs now
use the 1.26 branch/latest stable; the race job also checks unsupported-runtime
refusal. Workflow YAML, branch-flow self-tests, shell syntax, formatting and
whitespace checks passed. Existing SQLite, queue/Outbox CLI, generated DB/Entity/
Repository, external-consumer, lifecycle and React-preset smoke checks passed.
These are local results; remote CI, Go 1.27 execution, live-provider delivery,
mail-client rendering and frontend build were not run. The restricted placeholder
API is for trusted template sources, not arbitrary user-authored HTML or a
sanitizer. Attachments, inline images and rich notification-job payloads remain
separate work. The language level remains Go 1.25, distinct from the supported
security toolchain floor.

2026-11-03: HTML mail delivery with a text alternative passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
its core implementation coverage is 98.0%, raw emitted-Go coverage is 94.7%, and
generator coverage is 91.4%. The final buffered-tail flush-failure case also
passed `KRANBELK_RACE=1 sh scripts/test_core.sh`, bringing core implementation
coverage to 98.1% with raw coverage unchanged. HTML mail uses the existing
MailMessage/transport contracts and a new validating factory; legacy text-only
construction and empty text remain valid. MIME parsing checks text-first/HTML-last
alternatives, UTF-8, quoted-printable, independent normalized line endings,
fresh boundaries and exact recovered content. A local verified-TLS SMTP server
receives both bodies; a server without STARTTLS receives no auth/envelope/data.
Invalid/missing/blank/oversized/non-UTF8 bodies, header injection and post-factory
mutation fail validation. Cutting plain/rich output at every byte, including an
unterminated buffered tail, preserves write failure identity. Fake history keeps
independent HTML/text/recipient snapshots; failed and 32 concurrent sends obey
existing history rules. The KM notification example records HTML mail without an
external delivery. Existing SQLite integrations, shared quota, worker/Outbox CLI,
generated DB/Entity/Repository, external-consumer, lifecycle and React-preset
smoke checks passed. Branch-flow self-tests, formatting and whitespace checks
passed. These are local results, not remote CI, live-provider delivery or mail
client rendering tests. HTML template rendering, sanitization, attachments,
inline images and rich notification-job payloads are not implemented. No frontend
build or external notification was run.

2026-11-02: Shared SQLite rate-limit storage passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.6%, and
generator coverage is 91.4%. The final default-clock/schema-ownership test also
passed `KRANBELK_RACE=1 sh scripts/test_core.sh` with the same coverage.
Real SQLite tests cover fixed-window admission/denial, exact expiry, active policy
conflicts, shared capacity, restart persistence, HMAC references and persistent
secret/capacity mismatch refusal. In DELETE and WAL modes, 64 concurrent callers
across two pools admit exactly seven; concurrent identities cannot exceed the
shared row bound. Writer-lock clock sampling, cancellation without mutation,
invalid/overflowing clocks, malformed persisted fields, missing schema, closed
storage and failed/silently suppressed writes fail closed. HTTP authentication
instances share subject budgets and stop password work on quota/storage refusal
without exposing identities or driver errors. The KM fixture runs 16 independent
processes: three admissions and thirteen denials, followed by a later process's
persisted-count check and generic HTTP429. Store construction neither installs
schema nor resets counters. The fixture is wired into SQLite integration testing
and the Linux race CI job (CGO disabled); remote CI was not run. Existing generated
DB/Entity/Repository, Outbox CLI, external-consumer, lifecycle and React-preset
smoke checks passed. Branch-flow self-tests, shell syntax, CI YAML parsing,
formatting and whitespace checks passed. These results cover a local SQLite file,
not cross-host storage, other quota backends or fleet-wide password-work budgets.
Existing notes quotas remain memory-backed until explicitly adapted. No frontend
build or external notification was run.

2026-11-02: Failed-outbox inspection and fenced manual replay passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.6%, and
generator coverage is 91.4%. Focused core and actual Outbox CLI suites also passed
with and without the race detector. Real SQLite tests cover bounded metadata-only
pages, exclusive ID cursors, read-only inspection, concurrent same-generation
replay with one winner, unchanged job ID/body/creation/retry policy, immediate
eligibility with a reset attempt budget, stale worker lease refusal, and rejection
of old receipts after a new failure at the same frozen clock. Legacy empty-token
rows can be replayed once, and exhausted crashed leases receive fresh independent
failure receipts. Invalid context/options/metadata/clock/store fail closed.
Generated-app CLI tests exercise JSON output without payloads, inherited mode
and debug-logging overrides, replay followed by delivery of the same ID, stale
receipt errors, argument validation, CRLF entrypoints and refusal to execute
entrypoints without administration protocol support. Missing/directory entrypoints
and command help pass through the background CLI suite. The schema is unchanged;
all workers must be upgraded before enabling replay of legacy failures. Existing
worker shutdown/recovery, generated DB/Entity/Repository and external-consumer
checks passed. Branch-flow self-tests, shell syntax, formatting and whitespace
checks passed. These are local SQLite results, not remote CI, other backends,
automatic replay/retention, or an HTTP administration endpoint. No frontend build
or external notification was run.

2026-11-02: SQLite outbox worker CLI passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.1%, raw emitted-Go coverage is 94.5%, and
generator coverage is 91.4%. The final guard against cancellation between claim
commit and callback start additionally passed `KRANBELK_RACE=1 sh scripts/test_core.sh`.
Core tests exercise serial draining, bounded/cancelable idle polling, invalid
intervals, preserved independent errors, pure cancellation identity, and leaving
unfinished leases without invoking a stopped callback. New SQLite projects
generate an outbox entrypoint using their existing DB configuration; other
presets do not acquire it. Actual CLI tests apply SQL printed by `outbox:schema`
without DB startup, stage jobs through a separate KM producer, run at most one
job per `--once`, and deliver remaining persisted jobs from another process.
They cover inherited mode-flag overrides, missing schema/unknown-handler errors
without silent acknowledgment, durable retry, idle/active cancellation,
preserved independent shutdown failures, forced termination after grace/second
signal, and later lease recovery. The Outbox CLI suite passed with and without
the race detector; POSIX signal cases run on the current Linux host and skip on
Windows. Branch-flow self-tests, shell syntax, formatting and whitespace checks
passed. These are local results, not remote CI, other database/broker adapters,
drain-to-completion, heartbeat support or automatic notes alert delivery. No
frontend build or external notification was run.

2026-11-02: Durable SQLite job outbox passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.1%, raw emitted-Go coverage is 94.5%, and
generator coverage is 91.4%. The final backward-clock execution-budget guard was
additionally verified with `KRANBELK_RACE=1 sh scripts/test_core.sh` and
`sh scripts/test_outbox.sh`, retaining the same coverage. Core tests use pinned
modernc.org/sqlite v1.41.0 as a test-only dependency; the shipped core still does
not import a SQLite driver. Real database tests cover atomic business/job commit
and rollback, capacity rollback, snapshot/reopen persistence, 16 claimers across
two pools with exactly one owner, and eight concurrent producers sharing a
two-row budget without partial business commits. Lease/token fencing, exact
expiry, persistent retry delay/attempts, final crashed-claim exhaustion, failed
retention, cancellation/panic/deadline, clock jumps, malformed storage, backend
failures and delivery-success/ack-failure replay are exercised. A fake destination
deduplicates repeated stable IDs. The KM example commits a notification with a
note, reopens the DB, dispatches to a fake channel and acknowledges the job.
Branch-flow self-tests, shell syntax, formatting and whitespace checks passed.
These are local SQLite results, not remote CI, other SQL backends, exactly-once
effects, automatic notes alerts or an external transport delivery. No frontend
build or load/durability benchmark was run.

2026-11-02: Atomic notes account-mutation auditing passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage remains 98.1%, raw emitted-Go coverage is 94.4%,
and generator coverage is 91.4%. The focused notes suite also passed. With audit
enabled, registration/password/role/recovery-set writes append audit records in
the same transaction. HTTP tests inject audit failure after domain writes and
verify rollback of accounts, hashes, revisions, factor versions and code sets,
with no replacement cookie. They cover opaque duplicate responses (including
audit outage), no false changed event on domain failure, stale revision and
revoked-actor refusal, canceled writes, request-origin snapshot isolation,
preserved old sessions after rollback and invalidation after successful changes.
Recovery tests retain the consumed TOTP counter and old backup set on audit
failure, reject TOTP replay, then replace the set and revoke old sessions after
recovery. Separate connections and reopen retain committed changes and records.
Branch-flow self-tests passed. These are local SQLite behavioral results, not
remote CI, other database adapter tests, alert delivery, tamper detection or
audit coverage for arbitrary/native writes. No frontend build was run.

2026-11-02: Structured security audit and opt-in SQLite credential audit passed
locally. `KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed
successfully; core implementation coverage is 98.1%, raw emitted-Go coverage is
94.4%, and generator coverage is 91.4%. Focused notes and core/race suites also
passed; the final core/race run additionally checks distinct reference domains
using identical raw values. Core tests cover random IDs/UTC times, canonical
IP aliases, HMAC identity/source/correlation references and key ID, key rotation,
bounded invalid-input markers, configuration/store errors and concurrent appends.
SQLite HTTP tests cover admitted HTML/JSON login and confirmation, verified/
denied/unavailable outcomes, actor binding, rejected forwarded/request-ID spoofing,
insertion failure with no new cookie or session rotation, usable existing reads
and logout, prior hash upgrade retained, storage recovery, CSRF/input/quota
precedence, separate-connection/restart history and missing/invalid-key startup
refusal. Branch-flow self-tests passed. These are local behavioral results, not
remote CI, a retention/alerting system or transactional account-mutation auditing.
The concrete audit store was exercised on SQLite only; no frontend build or
independent tamper-resistance assessment was run.

2026-11-02: Password policy, blocklist screening and shared work admission passed
locally. `KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed
successfully; core implementation coverage is 98.0%, raw emitted-Go coverage is
94.4%, and generator coverage is 91.4%. Focused core/race and notes suites also
passed. Core tests cover one shared capacity across hash/verify/rehash and copied
adapters, immediate overload refusal without backend work, preserved inputs and
results, and permit release after errors/panics. Policy tests cover valid UTF-8,
code-point/byte bounds, exact whole-password matching, immutable corpus snapshots,
concurrent reads, configuration/corpus limits and backend failures before new
hashing/account writes. Notes HTTP tests cover bounded LF/CRLF corpus loading,
blocked seeds/registration/password changes, unchanged existing JSON/HTML login
during a screening outage, generic 500 on screening failure, shared overload
across login/registration/confirmation/password changes/recovery issuance/dummy
work, 503/no-store/Retry-After without cookies, CSRF precedence, and successful
registration/login after capacity recovers. Branch-flow self-tests passed.
These are local behavioral results, not remote CI, a load benchmark, a deployed
breach corpus or a distributed work limiter. The concrete account store was
exercised on SQLite only; no external breach service or frontend build was run.

2026-11-02: MFA recovery codes passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.3%, and
generator coverage is 91.4%. Focused core/race and notes suites also passed.
Core tests cover bounded 160-bit generation, canonical format and paste handling,
subject/version-bound digests, backend failures, secret-free receipts, and exactly
one winner for 16 concurrent consumptions. SQLite HTTP tests cover fresh
password/TOTP issuance, authentication/CSRF and strict actor-bound input, no
plaintext readback, hashed storage, HTML/JSON recovery login, confirmation and
password changes, cross-connection replay, restart persistence, old code/session
revocation, preserved TOTP counters, insertion-failure rollback, and shared
authentication quotas. A recovery proof cannot issue another batch.
Branch-flow self-tests passed. These are local results; the concrete recovery
store was exercised on SQLite only. Backup codes do not reset passwords or
implement TOTP enrollment/device replacement, passkeys, or helpdesk recovery.

2026-11-01: TOTP verification and optional notes MFA passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.2%, and
generator coverage is 91.4%. The final secret-free verification receipt was
additionally checked with `KRANBELK_RACE=1 sh scripts/test_core.sh` and
`sh scripts/test_notes.sh`; final core raw coverage is 94.3%, with the same
98.0% implementation gate. Tests cover RFC 6238 SHA-1 vectors with six/eight
digits and post-2038 times, canonical secrets, provisioning URI escaping,
bounded clock tolerance, expiry, error propagation, and exactly one winner for
16 concurrent uses of a code. SQLite HTTP tests cover pre-MFA session
invalidation, password-only/wrong-code refusal without a cookie, HTML/JSON
login, confirmation and password-change enforcement, code replay across
operations and separate connections, retained factor/counter state after
restart, missing/mismatched configuration refusing startup, and unchanged
non-MFA flows. Branch-flow self-tests passed. These are local results, not
remote CI, passkey/device interoperability tests, or a complete self-service
enrollment/recovery implementation. The concrete factor store was tested on
SQLite only.

2026-10-31: Recent authentication passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.2%, and
generator coverage is 91.4%. New core/race tests cover session/subject/secret-bound
proofs, exact expiry, future/malformed/tampered values, copying between logins,
ordinary renewal without refreshing, preserved absolute lifetime, and one winner
for concurrent old-ID rotation. Backend/clock/cancellation errors fail closed;
proof-write failures, credential-version races and committed/aborted preparation
callbacks issue no replacement cookie and clean up the new session.
SQLite notes HTTP tests cover strict confirmation input, current-subject binding,
authentication/CSRF, wrong passwords, recent-role denial followed by permission,
ID/CSRF rotation, another login staying unconfirmed, and credential invalidation.
The final sensitive-quota ordering adjustment was additionally verified with
`sh scripts/test_notes.sh`. Branch-flow self-tests passed. These are local results;
recent authentication is not an implementation of MFA, and SQL session attribute
backends were not newly exercised by this milestone.

2026-10-31: Authentication abuse protection and security defaults passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.1%, and
generator coverage is 91.4%. Core/race tests cover combined IP/subject quotas,
HMAC keys, canonical peers, invalid-input bounds, configuration snapshots,
concurrent admission, expiry, cancellation, and fail-closed store behavior.
Debug/release panic tests verify that native error output omits request headers,
query tokens, panic values and stack dumps while request-log metadata remains.
The generated backend's 1 MiB body boundary is tested before the handler.
SQLite notes tests cover HTML/JSON login sharing a production-size subject budget
across IPs, no password work or cookie after denial/store failure, Secure/HttpOnly
cookies, CSP/no-store and a 16 KiB body bound, 14 versus 15 Unicode password code
points, and preserved short-password login. The final HTML/JSON session-bootstrap
quota sharing was additionally verified with `sh scripts/test_notes.sh`.
Branch-flow self-tests passed. These are local behavioral results, not a remote
CI result, dependency vulnerability scan, or independent security audit.

2026-10-31: Account role changes passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.1%, and
generator coverage is 91.4%. Core/race tests cover required authorization,
callback ordering and failures, invalid snapshots/input, and one successful
concurrent replacement. The final notes HTTP input adjustment was additionally
verified with `sh scripts/test_notes.sh`: the typed JSON body accepts usernames
containing Unicode and `/`. SQLite tests cover authentication/CSRF, reader and
self-change rejection, role validation, live HTML/JSON promotion/demotion,
stale versions after a role returns to its old value, actor revocation at write,
revision exhaustion, unchanged credentials, version-2 schema upgrade, restart,
and database failure. Branch-flow self-tests passed. These are local results;
the concrete role store was tested on SQLite, not other database backends or
remote CI.

2026-10-30: Account registration passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage is 98.0%, raw emitted-Go coverage is 94.0%, and
generator coverage is 91.4%. Core tests cover policy/hash/storage failures,
input boundaries, duplicate preservation, and exactly one successful concurrent
registration. The SQLite notes example verifies the disabled-by-default route,
session/CSRF requirements, strict input and role-injection rejection,
server-selected reader access, identical success/duplicate responses, preservation
of existing administrator credentials and role, no automatic login, and login
after restart. These results are local validation, not remote CI results.

2026-10-30: Password changes and credential-bound sessions passed locally.
`KRANBELK_SQLITE=1 KRANBELK_RACE=1 sh scripts/test.sh` completed successfully;
core implementation coverage remains 98.0%, raw emitted-Go coverage is 94.0%,
and generator coverage is 91.4%. New core/race tests cover current-password
verification, policy/backend failures, atomic compare-and-swap conflicts,
concurrent changes, subject-bound session metadata, version changes during
login, cancellation, and metadata/cleanup failures before cookie issuance.
The SQLite notes HTTP example verifies CSRF, wrong/weak credentials, strict
input, successful changes, invalidation of current/other logins, old-password
refusal, replacement-password login, and logout during a credential-DB outage.
The SQL session integration verifies version-bound authentication across
separate connections on SQLite, PostgreSQL 14, and MariaDB. Branch-flow
self-tests passed. These results are local validation, not remote CI results.

2026-10-26: `KRANBELK_RACE=1 sh scripts/test.sh` passed locally on v0.4.10,
including native examples, core tests, migration blueprints, background CLI
signal/cleanup tests, generators, an external consumer, generated API/React
backend smoke tests, and process lifecycle tests. Generator coverage is 90.8%.
Core implementation coverage is 98.0%, with race detection passing; the
unfiltered emitted-Go coverage is 93.9%. The 98% implementation gate is preserved: compiler-owned forwarding,
inspection/runtime helpers, embedded stdlib bodies, and test scenarios are
excluded from that profile; constructor initializers and native implementations
containing framework logic remain included. The unfiltered emitted-Go result is
also reported. Filter self-tests ensure real implementations are retained.
Go behavioral tests use concrete source factories to establish native generic
contracts, with separate negative tests for proof-less Go projections.
New regressions cover raw/verified service/event separation, strict JSON finishing
before construction, invalid query UTF-8, bodyless JSON statuses, serialization
failure before commitment, explicit typed template execution, and request-state
cleanup. Local SQLite notes, SQL session, generated GORM model/repository, and
km-validate HTTP integration tests also passed. PostgreSQL 14 tests verified the
ORM example, generated repositories/DI and SQL sessions. These are local checks, not a
claim that remote CI or every platform/backend has run.

Historical migration checks follow; earlier failures are superseded above.

2026-10-25: `sh scripts/check_compiler_contracts.sh` passed on v0.4.10,
including raw/verified text conversion, native generic box contracts, generic
JSON snapshots, typed-nil observations and staged input construction. Partial
JSON decode and invalid raw UTF-8 leave the old destination/alias unchanged;
successful input publishes exactly once. The three old direct generic Go
probes remain rejected as expected. `KRANBELK_RACE=1 sh scripts/test.sh` was
attempted with the updated compiler and stops at the initial framework check
(`kranbelk.km:152: cannot use T as any`); core runtime/race tests have not run.
The independent CLI suite also passed on v0.4.10: CLI type-check/build,
generator tests, and real SQLite migration apply/rollback/reapply with race
detection. Generator statement coverage remains 90.8%.

2026-10-25: `sh scripts/test_cli_tools.sh` passed with Kinmokusei v0.4.9,
including CLI type-check/build, the full generator test suite, and real SQLite
migrations through golang-migrate v4.20.1's Pure Go driver. Race detection
passed; generator statement coverage was 90.8% (minimum 85.0%). Tests verify
generated identity/column types, Unicode and binary data, typed defaults,
unique/required/foreign-key constraints, indexes, composite primary-key
nullability, SQL-only apply/rollback/reapply without a compiler, and DDL rollback
plus the upstream dirty-state marker after failure. Unsupported SQLite
blueprint options are rejected before creating files. The independent
`cli-tools` CI job is included in the required aggregate check; branch-flow
self-tests and workflow configuration validation passed locally. Framework
compatibility remains subject to the compiler requirements above.

2026-10-25: SQLite support in the independent GORM adapter passed
`go test -race -coverprofile=coverage.out ./...` (97.0% adapter statement
coverage) and `CGO_ENABLED=0 go test ./...`. Tests use temporary file databases
and the Pure Go `modernc.org/sqlite` driver, with no compiler dependency or
external service. They cover caller-owned pool reuse, Unicode CRUD, has-many
and belongs-to loading, ordered pagination, unique/foreign-key enforcement,
explicit zero-value updates, deletion, persistence after reopening,
cancellation, initialization failure, and shared SQL/GORM commit/rollback with
ordinary and prepared statements. The independent CI job includes the
CGO-disabled run. Branch-flow self-tests passed after the workflow change.
This validates the native adapter; default framework wiring and class Entity
mapping remain pending.

2026-10-23: The independent GORM adapter passed `go test -race ./...`, including
real PostgreSQL 14 and MariaDB integration runs. Shared native SQL/GORM writes
remain uncommitted outside the transaction, commit/roll back together, and
reject reuse after completion with ordinary and prepared statements. Driver
tests also cover MySQL routing, cancellation, original-session isolation, and
24 concurrent units of work. The default CI now runs the adapter in its own
job, and the SQL backend workflow runs its database tests before the blocked
framework integration. High-level automatic repository participation remains
unimplemented.

2026-10-21: `KRANBELK_RACE=1 sh scripts/test.sh` and
`sh scripts/branch_flow.sh self-test` passed locally with Kinmokusei v0.4.3
and Go 1.25. Core statement coverage was 98.0%; generator coverage was 91.0%.
Background CLI process signal tests ran on Linux; Windows skips those tests.
The final core sources also passed all core tests with race detection and
98.0% statement coverage. GORM model/repository generation passed type-checking,
build, and schema tests without a live database.

| Area | Normal cases | Failure cases | Edge cases |
| --- | --- | --- | --- |
| Generated request sources | Explicit query/form/URI sources, scalar conversion, fresh storage, checked text, finite floats | Duplicate declared query/form values, malformed/range-invalid values, wrong source/media/method, body limits and CSRF failure | Body/query/path separation; unrelated keys ignored; JSON remains the default; form validation/auth/CSRF stay explicit |
| Generated JSON requests | Namespaced class and typed scalar input adapter; fresh decoded storage; checked text; generated SQLite workflow integration | Malformed/unknown/trailing JSON, wrong types/overflows, body cap, non-JSON binding, explicit validation failure; invalid schemas/names and implicit overwrite | Transport fails before rules; rule issues skip handler; business rules/normalization/presence policy stay explicit; invalid generation cannot truncate an existing file |
| Generated HTML preset | Shared layout/page, typed data, named routes, escaped greeting, JSON health, CSP/no-store/security headers | Missing/malformed templates fail before route installation; CLI smoke/routes and compiled startup reject syntax errors | Parsed templates remain unchanged after file edits; real HTTP checks HTML/JSON and 404/405; all preset/database combinations covered by generator tests; no Node dependency |
| React frontend preset wiring | New React module, opt-in HTML/asset delivery with health and API routes; default JSON home; generated main/provider/smoke checked registration | Explicit empty/missing output and malformed dotenv fail, validation errors omit configured paths, smoke/list/startup propagate errors | Commented `.env.example` stays disabled, process overrides file, per-app snapshots stay independent, real compiled HTTP server retains request-ID/provider middleware, API preset keeps void registration and no frontend module |
| Frontend bundle delivery | Directory/FS factories, explicit page routes, asset fallback and API precedence; ETag, MIME, HEAD, conditional GET and ranges | Missing root/index, nil FS/context, nonregular public file, read/open/stat/close/walk failures, hidden/map/traversal/control/backslash paths; generic read errors | Input/filesystem edits cannot change snapshots, 64 concurrent readers, exact/overflow 8 MiB/file, 64 MiB total and 8192-file bounds, committed/aborted responses and cancellation, Result fallback default/custom error logging, executable source example |
| Frontend asset build CLI | `assets:build`, ordered `build --frontend`, custom output and executable paths with spaces; plain backend build remains independent | Missing/symlink directories or metadata, invalid JSON/script shape, blank build, size overflow, missing tool, frontend/backend failures; metadata content absent from validation errors | Exact 1 MiB metadata, relative tool path resolved before child cwd, graceful/forced shutdown and stop error, cancellation at handoff skips backend, real npm fixture without dependency installation; optional React build uses combined CLI |
| Development source watch | `serve --watch`, content changes including same size/mtime, old process joined before restart, coalesced saves, actual compiler/generated HTTP app reload | Initial/later build failure waits for edits, runtime/stop failures preserved, active compiler cancellation, shutdown deadline and second signal | Changes during build skip a known obsolete result; generated/frontend/storage output ignored, symlinks skipped, exact 8 MiB/file, 64 MiB total and 8192-file bounds; watch source and subprocess tests under race detection |
| Concurrent development servers | `serve --frontend` with/without watch; regular bounded dev metadata, relative npm executable, backend reload preserves frontend, real generated backend plus HTTP/proxy frontend fixture | Frontend/backend/compiler exits and startup failures stop peers; non-watch build failure exits, watch build failure recovers, invalid metadata never starts tools or exposes contents | Both direct children receive shutdown before waiting, shared deadline and latched second signal, child reaping and error preservation, active compiler cancellation, emitted supervisor source under race detection; scripts own descendants |
| Fake history assertions | Exact matching count including zero, total absence, typed job/mail/notification matchers; HTTP → worker → mail/audit and fake-clock scheduling example | Nil matcher, negative count, count mismatch; errors omit recorded recipient/body/payload; assertions do not consume pending failures | Taken jobs remain counted, failed sends remain absent, one independent snapshot per assertion, matcher mutation/reentry/panic, new writes excluded from the active snapshot, close clears history, 32 concurrent writers/assertions under race detection |
| HTTP methods | GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS, custom methods | unsupported method receives 405 | fluent registration identity |
| Result routes | method × application/group × success/failure matrix | returned errors abort and use default/custom error handlers | no internal detail leakage, empty success, committed response preservation, reset handler, last native error |
| Result middleware | application/group × default/custom error handler × success/internal/validation outcome (12 combinations) | failed middleware does not reach controller; group errors use application handler | fluent identity, group isolation, `next` before/after order, late errors preserve committed response |
| Routing | direct, grouped, nested groups, path parameters | unknown route receives 404 | native Gin route escape hatch |
| Static assets | directory and single-file mounts on application and group | missing asset receives 404 | GET/HEAD, nested and Unicode files, directory listing disabled, fluent identity |
| Route metadata | Method, full pattern, handler and registered name; distinct names by HTTP method, nested groups and custom/Result handlers; Context and RequestLog names; generated CLI and real JSON logging | Anonymous/native routes and unmatched 404/405 use empty names; failed native registration cannot label an existing handler; input headers/query/cookies/request values cannot supply names | Independent snapshots and applications, middleware abort/preflight, errors/panic, redirects bypass logging, 64 concurrent requests and descriptors, executable source example |
| Named routes and URLs | Application/group/nested-group GET, POST, custom method and Result routes; generated links and redirect reach handlers | Invalid/duplicate names or patterns, unknown name, missing/extra/unsafe path values, detached group | Root-relative paths, Unicode and reserved-character escaping, trailing slash, 64 concurrent URL generations |
| Named catch-all URLs | One final whole-segment wildcard, mixed ordinary/group parameters, independently escaped hierarchy, native leading slash and explicit root/trailing slash, query composition | Nonterminal/repeated/partial/duplicate-name patterns, missing/extra values, dot/empty interior segments, double leading slash, backslash/ASCII control; 64 segments / 4096 input bytes / 8192 encoded bytes | Unicode/reserved/raw bytes and literal percent-encoding roundtrip, root authority separation, exact bounds, native capture regeneration, real HTTP/redirect, 64 concurrent URL generations, executable source example; generation does not filter incoming requests |
| Named-route query URLs | Application/group urlForQuery keeps path parameters separate from query arrays, stable key order and repeated-value order, literal bracketed keys, raw protocol bytes, empty versus omitted | Key/value byte and ASCII-control limits, 128 keys / 512 values / 8192 encoded bytes, query expansion, route/path validation and detached groups; query errors expose no submitted data | Exact boundaries, Unicode/punctuation/space/plus roundtrip, actual HTTP and redirect, immutable returned URL, 64 concurrent generators; queryAll returns independent arrays and preserves single-value methods across 32 requests; executable source example |
| HTML views | Shared layout, component and page through `fs.FS`; standalone page; generated named URL in rendered page | Nil/missing files or layout, duplicate view, missing page, bodyless/committed response, template execution failure | Contextual text/URL escaping, buffered output before commit, no partial/private error leak, 32 concurrent renders, Kinmokusei executable example |
| Request data | method, path, query, default query, headers, client IP | missing cookie | Unicode query/body data |
| Responses | status, text, JSON, redirect, cookies | panic becomes 500 | percent signs remain literal; 204 has no body |
| Safe panic recovery | Panic still recovers; request-log route/status remains available | String/error panic payloads, cookies, authorization/CSRF headers, query tokens and stack source are not dumped | Debug/release modes and native aborted-connection behavior; default native error output stays empty |
| JSON binding | valid DTO | malformed, empty, missing required field, wrong field type | Unicode and content-type charset |
| Strict JSON binding | valid/nested DTO, surrounding whitespace, Unicode | unknown/nested unknown fields, multiple JSON values, trailing garbage, invalid types/numbers, missing required field | 23 input cases, nil target does not consume body, nil body, disabled validator, standard duplicate-key/case behavior, ordinary binding unchanged, unknown-length size-limit interaction |
| Request-body limits | application/group × actual/unknown/underreported/overreported length × empty/below/exact/above/Unicode body (40 combinations) | oversize becomes 413 before controller; I/O failures use default/custom error handler; invalid negative configuration leaves routes unchanged | zero/nil body, bounded read of at most limit+1 bytes, original-body close, committed response preservation, nested limits, 32 concurrent isolated requests, 6 real HTTP known/chunked cases |
| Allowed request hosts | Opt-in application-wide canonical DNS/IPv4/bracketed-IPv6 authorities and explicit ports, captured/atomic configuration, protected handler / server / Kernel / host-aware TestClient | Invalid or unlisted authority, URL userinfo/conflict and missing metadata return fixed 400/no-store before routing or middleware; forwarded headers cannot override Request.Host | Normalization and list/label/port bounds, caller mutation, prebuilt handlers, redirect/fallback/method matrix, unread bodies, cookie host isolation, 64 concurrent requests and actual HTTP / Kernel serving, executable policy example |
| Origin and Fetch Metadata guard | Application/group exact configured Origin/Referer senders, explicit missing-header policy, safe-method bypass and captured options | Opaque/disallowed/ambiguous origin, malformed Referer and unknown/duplicate Fetch Metadata refuse with generic 403/no-store; unverified same-site/cross-site cannot use compatibility fallback | Header/body untouched, Host/forwarding spoof refusal, no substring trust, Origin precedence, Vary merging, method/fallback/CORS/response/cancellation matrix, CSRF lookup precedence, 64 concurrent mixed senders, actual HTTP and executable policy example |
| Structured CSP and request nonces | Application/group directives, immutable sorted serialization, enforced/report-only headers and shared per-request 32-byte nonce | Empty/invalid/oversized/injectable policies, static nonce values and unsupported/missing/duplicate nonce selectors fail atomically; missing/invalid nonce state is operational | Exact policy-size bounds including nonce overhead; deep option snapshots; 64 concurrent distinct request nonces; same-request policy sharing; no inbound nonce trust; error/404/405/preflight and response/cancellation handling; escaped HTML/ViewSet no-store, invalid-state output discard, real HTTP headers and executable view example |
| HSTS transport policy | Application/group opt-in, max-age/withdrawal/subdomains/preload, direct TLS and explicitly trusted TLS terminators | Negative age, inconsistent preload and invalid ranges fail atomically; plaintext/untrusted/ambiguous forwarded schemes emit no HSTS | IPv4/IPv6/mapped ranges, independent client-IP trust, Unix/typed-nil metadata, option snapshots, downstream replacement, 404/405/recovered failures/preflight, 32 concurrent mixed requests and actual HTTP/TLS servers |
| Generated security defaults | Generated provider accepts a body at 1 MiB and retains normal security headers | 1 MiB + 1 byte receives 413 before the handler; an untrusted scheme header cannot opt the generated app into HSTS | Private notes uses 16 KiB, no-store/CSP, Secure cookies by default and explicit development HTTP opt-in |
| Query binding | typed values | missing required field, invalid number, nil target | Unicode, repeated key, empty query |
| URI binding | typed path parameter | invalid number, missing required value, nil target | absent path segment receives 404 |
| Form binding | URL-encoded typed values | missing required field, invalid number, nil target | Unicode and empty form |
| Validation responses | application/group × void/Result handlers × nil/empty/one/multiple issues (16 combinations) | 422 aborts downstream processing; unserializable issues become generic 500 | Unicode, issue order and JSON shape, uncommitted status replacement, committed response preservation, 32 concurrent isolated requests, NaN |
| Typed request validation | Strict JSON, query, URI, and form binding before rules and a typed handler; real km-validate v0.2 integration | Malformed/unknown JSON 400, rule issue 422, backend failure 500, invalid form 303 redirect, missing invalid callback response 500 | Fresh DTO per request; handler only runs after validation; existing form flash/CSRF example uses the wrapper |
| Named policies | Typed named rules used by bearer/cookie authorization and protected route middleware | Unknown ability denies, malformed/duplicate rule rejected, operational error and cancellation propagate | Concurrent registration/checks under race detector; reader 403 and administrator 204 in a protected route |
| Password reset broker | Expiring 256-bit tickets, digest-only subject/version/expiry binding, reissuance and policy/hash orchestration | Malformed/cross-subject/stale/replayed proof, exact/hash-time expiry, invalid records and callbacks, policy/hash/store failures and clock regression | Native PBKDF2 example; memory concurrency; SQLite reopen, two-pool single use, rollback of credential/proof writes and storage-time expiry after a writer lock |
| Private reset mail | Credential-pinned recipient resolver, bounded UTF-8/version snapshot, fixed HTTPS URL and body-only token; parent/ticket deadline | Missing/foreign/invalid/unbound destination, stale recipient or writer CAS, bad URL/configuration, canceled/closed service, lookup/store/transport errors and ambiguous acknowledgement | Core normal/race and concurrent close; native fake delivery and redemption; notes persistent contacts with replacement/removal/tombstone/rollback and real API; no external send or public issuance |
| Notes reset SMTP configuration | Explicit environment opt-in, bounded settings and fixed HTTPS form URL; singleton private service, no-send startup and per-call contexts | Disabled partial settings, invalid config with safe errors, missing redemption, nil/canceled caller, disabled service lookup and post-shutdown send | Native fake/API redemption and startup-context isolation; selected-send cancellation; core loopback STARTTLS/MIME redemption and TLS/queue rejection; no external send/public issuance |
| Notes reset-address removal/audit | Self-only session/CSRF, fresh password/MFA, shared sensitive quota/gate, writer credential CAS; atomic contact/binding/proof/audit | Missing/stale session, wrong/cross CSRF, foreign fields/query, wrong/spent/combined factors, quota/overload, password/factor race and audit failure | Migration19→23/reopen and failed-upgrade rollback; TOTP/backup code single use without refund on audit failure; session/other accounts retained, proof revoked; opt-in route; no public registration/issuance |
| New recovery-address confirmation | Distinct-purpose bound token, pending-only issuance, fixed HTTPS/body-only mail and private typed password/MFA authorization at both phases | Invalid/tampered/reissued/cross-account proof, wrong/spent factor, cancellation/close, store/delivery failure, stale auth/version and exact/writer expiry | Atomic publication/binding/consumption/revocation/audit with rollback; reopen; six authenticated calls/two pools publish once; concrete native example; no public route or external mail |
| Mail delivery budgets/enrollment API | Account/destination/total reservations after fresh owner proof; configured SMTP, fixed HTTPS URL, required SQLite/shared key, guarded JSON request/confirm | Missing config/login/CSRF, foreign/invalid/query DTO, wrong/spent factors, cap refusal and partial consumption, canceled/invalid store results and failed delivery | Core concurrent/HMAC/window tests; actual notes HTTP/fake mail, proof retention/audit rollback, confirmation despite exhausted send caps, restart persistence; no anonymous reset issuance |
| Recovery-address HTML enrollment | Reader navigation, guarded body-only staged forms, JSON-shared mail budget helper, fixed PRG and empty secret fields | Guest/stale sessions, CSRF, duplicate/foreign/query/missing fields, invalid address/proof, quota/SMTP/audit failure | Full notes regressions; Chrome desktop/mobile login→fake mail→quota→confirm→reload/replay; token/password absent from responses/URLs; no external mail |
| Recovery proof cleanup | Existing-file/schema/index validation, post-writer-lock expiry, oldest bounded merge, combined row/pass budget, per-type JSON summary | Missing/drifted/future/old metadata, missing index, invalid context/options/clock, batch failure, concurrent cleaners/issuer | No initialization; inclusive boundary, +1ms/live preservation, tombstone/audit retention, committed-prefix/current-batch rollback; real reissue redemption; eight CLI processes; wrapper help |
| Notes reset redemption | Opt-in API, guest-session CSRF, own quota/shared hasher, durable SQLite proof, transactional password/audit mutation | Default absent route, invalid/replayed/expired/stale proof, strict JSON, quota/503, database/audit failures | Legacy schema upgrade, no login cookie, old bound-session rejection, preserved role/MFA, another connection, write-time expiry, eight-process single use and restarted replay/state checks |
| Notes HTML reset | Optional sign-in link/form, guest CSRF, confirmation, shared broker/quota and PRG completion | Missing/duplicate/unknown/body-versus-query fields, proof/policy/CSRF/audit failures; secrets not restored in HTML or flash | Native notes regressions and real enabled provider in Chrome desktop/mobile, escaped input, blank secret fields, no secret URL and no repeated mutation on reload/replay |
| Account role changes | Immutable subject/role/version snapshot; required authorization, role validation, atomic replacement; notes administrator API and live HTML/JSON permissions | Denial or invalid snapshot/input cannot write; callback failures preserve identity; missing target, self-change, CSRF and role injection rejected | Concurrent changes have one winner; SQLite stale version after promotion/demotion, revoked actor at write, revision exhaustion, credential preservation, old-schema upgrade and restart |
| Locale and messages | English/Japanese form validation and success notices, weighted `Accept-Language`, parent-language and default fallback, English/French/Japanese basic plurals | Invalid locale/key/text, malformed weights, missing key, invalid parameter | Catalog concurrent reads/writes under race detector; translated form survives POST/redirect/GET and HTML escaping |
| Multipart request validation | Bounded `uploadBytes` passed to km-validate `file`; missing, oversized, and valid uploads | Invalid field/limit; missing file 422, file over limit 422 | At most limit + 1 file bytes read; request body limit remains a separate middleware |
| Middleware | application and group middleware | abort stops downstream handler | before/after ordering through `next` |
| Request-scoped values | middleware to controller across route groups | blank name, missing value, non-string native value | empty value, Unicode, isolation across requests |
| Request context/deadlines | application/group × default/custom handler × success/deadline/business error/pre-canceled/pre-expired (20 combinations) | non-positive duration rejection; deadline becomes 504; original cancellation errors reach the handler | parent values/earliest deadline, group isolation, timer cleanup, no-write cancellation checks, committed/uncommitted × nil/error returns, 32 concurrent requests, real client disconnect and downstream HTTP cancellation |
| Server | handler works through `ServeHTTP` | invalid listen address returns an error | custom 404 and 405 handlers |
| Server options | factory preserves application handler and native HTTP configuration | blank address; each of 4 timeouts and header limit × negative/zero/positive (15 cases), plus 6 address cases | documented defaults, options snapshot, zero values retain Go semantics |
| Runtime configuration | typed defaults, all server settings and shutdown grace; real kinmokusei-env file/process/explicit layering | empty/invalid/negative/overflow durations, zero grace, invalid address/header limits, malformed file and I/O errors; invalid config exits before serving | absent vs present-empty, unknown keys, input snapshot, process environment remains unchanged |
| Request IDs | application/group × trust policy × absent/empty/valid/boundary/invalid/multiple header matrix | malformed or untrusted IDs are replaced | nested ID preservation, group isolation, fluent identity, 32 concurrent unique IDs |
| Access logs | success, empty response, Result failure, mapped error, panic, committed response, 404/405; generated real kinmokusei-log adapter | nil writer/application rejected by adapter; reset disables sink | final status, route pattern instead of input values, error count, cancellation/deadline distinction, timer cleanup, 32 concurrent snapshots; default fallback body is written after snapshot |
| Development request profiler | Explicit development-only collector, default disabled, existing logger coexistence, bounded chronological ring, copied metadata and snapshots, clear/close | Invalid capacity/environment, nil/duplicate attachment, oversized/invalid fields and negative counts; request IDs/URL values/body/header/error contents omitted | Exact 1/4096 row and 32/512/128-byte metadata bounds, short substrings own storage, response/error/panic/abort/404/405, cancellation/deadline distinction, native redirects excluded, 32 concurrent writers/readers and permanent close, executable Kinmokusei example |
| Offline profiler HTML | Active development snapshot with summary, chronological table, empty state, fixed static styles and document policies; demo stdout export | Disabled/closed/unsafe collectors return no HTML; adversarial labels remain text, malformed UTF-8 becomes replacement characters; no active/link/resource elements or injected attributes | Maximum 4096-row report below 20 MiB, maximum duration/count summaries, isolated exports after clear/close, concurrent recording/rendering/clear/close, HTTP private-data omission, Chrome desktop/narrow rendering |
| Profiler HTTP inspector | Explicit authenticated GET, loopback peer/Host, current snapshot on reload, diagnostic exclusion with normal access logging | Disabled/closed collector, nil authorization, foreign/ambiguous browser metadata, spoofed forwarding headers, Host mismatch, callback denial/error/cancellation, non-GET | Real HTTP requests, IPv4/IPv6/mapped peers, removal of CORS/cache validators, sandbox CSP/no-store, preserved earlier responses, concurrent rendering/record/clear/close under race and native Kinmokusei example |
| Profiler automatic updates | Explicit 2–60-second polling, captured settings, fresh script nonce, repeated authorization, current DOM and preserved table scroll/focus | Bad intervals, hidden-tab abort, five-second timeout, network/malformed/redirect/login responses, expired credentials and collector close | Script-free manual/offline defaults; actual Chrome desktop/mobile, single pending poll, pause/resume, stopped requests preserve last snapshot and stop fetching; escaped labels and inspector exclusion |
| Development error pages | Explicit development, authenticated loopback HTML, selected diagnostic text and static route, original error observability | Unsafe construction, missing callbacks, remote/denied/canceled requests, invalid Accept/details, callback failures, close, already written responses | Core normal/race, native example, Chrome desktop/mobile, escaping/UTF-8 and output bounds, JSON fallback, no raw exception or request data, concurrent close and unchanged profiler errors |
| Readiness | application/group × success/failure × default/custom error handler | nil checker and relative path rejected without registration; dependency error returns 503 without internal detail | request values/cancellation preserved, group isolation, request ID and access-log correlation |
| Server lifecycle | manual/managed active-request drain; idle managed cancellation; supplied listener and listen-address variants | 8 startup/closed-exit combinations, nil/typed-nil server arguments, invalid grace, pre-canceled context, manual canceled shutdown, listener close failure | serve loop normal exit, idempotent stop, cancellation during accept, failed preflight retains listener ownership, shutdown does not return before active request completes |
| Shutdown deadlines | manual and managed deadline cases | deadline returned; managed deadline force-closes connection | manual timeout leaves active request open until explicit close; request-context cancellation |
| HTTP server limits | real request succeeds within configured limits | incomplete headers hit read-header timeout; large headers receive 431 before controller | loopback TCP/HTTP, bounds on every test wait, rejected requests do not reach handler |
| Generated-app process lifecycle | SIGINT/SIGTERM × idle/active request (4 cases) | invalid listen address exits unsuccessfully (1 case) | emitted scaffold is compiled and launched, active response finishes before normal process exit, Unix signal matrix skipped on Windows |
| HTTP test client | GET, JSON POST, custom method and headers return status/body/headers without a listener; login/logout cookie replay | malformed method/target, nil application, invalid JSON | missing route, Unicode response, recovered handler panic, response isolation, cookie path/expiry/Secure rules, explicit header override, isolated jars |
| Authenticated feature tests | Explicit typed `createTestAuthenticator`, client-local `actingAs` / `asGuest`, normal authentication/authorization and scoped principal resolution | Invalid keys, nil/typed-nil principals, name/type mismatches, malformed/expired/canceled contexts; network credentials and real verifiers cannot be bypassed | Zero scalar identity, verified/raw text separation, in-flight selection snapshots, 32 concurrent requests/selections, cookie preservation, CSRF/body-limit enforcement, panic/response registry cleanup, executable authenticated HTTP-to-worker/notification example |
| Component generation | controller, model, service, middleware | unknown kind and invalid names | nested namespaces, existing suffixes, snake/kebab case |
| File generation | new file and forced overwrite | existing file, blank root, unsafe path | rejected writes preserve original contents |
| Project presets | API and React, generated greeting API | invalid module, preset, target, and temporary target | transactional creation, valid frontend JSON, opt-in real TypeScript/Vite build |
| CLI workflow | new, make, routes, test, optional Vasest runner, build; extra routes and a legitimate `/missing` route | existing project/file and traversal name; missing home/health, wrong health method, degraded health response and failing Vasest runner make test fail | generated sources type-check, smoke is independent of route count/order, reserved missing-route probe, Vasest is skipped after a smoke failure, and built executable is runnable |
| Background CLI | Namespaced job generation, generated worker/scheduler type checks, one-job execution and one due-task sweep | Missing/nonregular entrypoint, invalid arguments/grace, source build failure, worker handler failure and scheduler task failure | POSIX CLI-only shutdown signal reaches idle/active child, cooperative cleanup, timeout/second-signal force stop, inherited one-shot variables overridden, temporary executable removed; Windows signal tests skipped |
| Real Vasest integration | generated project runs 50 Kinmokusei HTTP cases covering routes, middleware, binding, strict JSON, body limits, server factory/lifecycle, request context/deadlines, cookies, and Result errors | malformed method/body/numbers, unknown/extra JSON data, oversize body, negative limit/timeout, blank/bad server address, nil lifecycle arguments, invalid grace, pre-canceled context, request deadline, missing route, wrong method, and intentional failing suite | Unicode, exact/zero body boundary, group/request-value/cookie/context isolation, context cleanup, server handler/defaults and normal closed exit, internal detail hiding, committed response, failure exit status |
| Real km-validate integration | 12 additional Kinmokusei/Vasest cases using the actual validation library and external-package imports | missing/multiple invalid fields, invalid rule configuration (500 not 422), malformed JSON (400) | Unicode rune lengths, exact upper boundary, just-over boundary, committed response, sequential request isolation, Result middleware validation |
| km-validate v0.2.0 HTTP integration | real v0.2.0 library and Kranbelk test client without Vasest | conditional required, indexed array issue, MIME mismatch, uniqueness/existence, field comparisons return 422; lookup error returns generic 500 | valid input continues with 200; backend detail is not exposed |
| Service registration | Typed keys, explicit factories, dependency snapshots | Duplicate/missing services, wrong key type, nil factory/value, undeclared dependency | Graph cycles, singleton-to-scoped dependency, registration freeze, cached constructor failures |
| Service lifetimes | Shared singleton, independent scoped controllers, context propagation | Resolution after scope/container closure, scoped access without a scope | Concurrent construction once per lifetime, errors and panic recovery close HTTP scope |
| Unified service scopes | One register API for DEFAULT / REQUEST / TRANSIENT / INSTANCE, existing-object identity, direct transient lookups, explicit job scopes | Invalid scope, nil/typed-nil instance, factory/value conflict, instance factory dependencies, indirect singleton-to-request dependency through a transient | Per-consumer transient cache under concurrent resolution, cross-request isolation, zero scalar instance, uncached direct transient failures, caller-owned resource cleanup, four-scope Kinmokusei example |
| Providers and kernel | All register phases before warmup/boot, reverse shutdown | Registration/constructor/boot failure, canceled startup, duplicate/late providers | Partial cleanup includes failing provider, concurrent lifecycle attempts, single-use kernel |
| Kernel HTTP shutdown | Drain requests before resource cleanup, listener and signal serving | Listen failure, HTTP drain timeout, provider failure | One shared deadline, fresh startup cleanup context, all hooks attempted after expiry |
| Generated DI | Standard logging/routes providers, service singleton/controller scoped factories | Stopped kernel refuses resolution | Namespaced provider keys, package consumer type checks and executable constructor injection example |
| CORS actual requests | Application/group × origins × credentials; wildcard and explicit null | Unsupported/malformed/multiple origins and methods return 403 before controller | Origin validation, snapshots, custom methods, no-Origin bypass, nested scopes, error and panic headers, 32 concurrent requests and access logs |
| CORS preflight | Application/group matching OPTIONS; allowed methods/headers, credentials, max age | Unsupported method/header, malformed lists and duplicate method values | 204/no body before later auth middleware; Vary preservation, ordinary OPTIONS, global fallback vs group routing, committed response |
| Trusted proxies | IP/CIDR, IPv4/IPv6/mapped addresses, trusted chains, X-Forwarded-For/Real-IP | Untrusted peers, malformed headers, invalid configuration leaves previous policy intact | Input snapshot, disable forwarding, header precedence, mapped-host boundary, platform and Unix shortcuts, typed nil metadata |
| Security headers | Application/group defaults, custom CSP/Permissions/CORP, inheritance and explicit override | Invalid enumerations, controls and non-ASCII values rejected before install | Error/404/405/preflight responses, disabled options, snapshot, parallel reads, generated standard provider |
| Authentication/authorization | Application/group success, typed principal and explicit challenge | Missing/wrapped credential sentinel (401), policy denial (403), verifier/policy failure and typed nil (operational error) | Middleware order, committed/aborted responses, callbacks and controllers skipped, hidden refusal details, CORS preflight and security headers |
| Principal isolation and DI | Kernel-created scopes see later provider authentication; 64 concurrent requests | Wrong name/type (including interface widening), double authentication, absent/corrupt context | Context values/deadlines/cancellation, scoped cache, singleton exclusion, inherited HTTP contexts reset |
| Credential adapters | Strict single-header bearer extraction; executable bearer/cookie callback example | Missing/duplicate/malformed bearer fields, non-ASCII, ignored query token; missing cookie, reader denied | Explicit mechanisms/challenges, example self-test and generated-app auth provider with generated service dependency |
| Rate-limit middleware | Application/nested groups, snapshot, shared routes, independent IP/account quotas | Invalid configuration/key/decision, key/store failure, cancellation/deadline, 429 stops controller | Retry-After rounding including maximum duration, no-store, inherited CORS/security/request-ID headers, committed/aborted responses, zero-error access logs |
| Authentication attempt limiter | Shared IP/subject budgets, opaque HMAC keys, options/store snapshots, expiry and canonical IPv4/mapped IPv6 | Invalid peer/configuration/decision, bounded invalid-subject bucket, cancellation, store/close failure and committed/aborted responses stop credential work | Concurrent admission has exactly the allowed winners; notes shares HTML/JSON login quotas across IPs, protects registration/mutations and both HTML/JSON session bootstrap; Unicode password policy preserves legacy login |
| Notes shared authentication limits | One master-key setting selects SQLite for login, registration, sensitive actions and bootstrap; separate derived keys, schema versions 7–9, five-second per-connection busy timeout | Missing/short/oversized/changed key refuses shared startup; missing bucket table yields generic 500 before verification/cookie, without fallback; 429 retains Retry-After/no-store/security headers | Two app/DB instances share HTML/JSON and operation budgets, restart preserves refusals, corrupt password proves denied requests skip verification; eight independent processes admit exactly three credential attempts and deny five, later process remains denied; session sharing is selected separately |
| Notes shared SQL sessions | Opt-in SQL sessions/flash/attributes with a stable recent-authentication key; frozen migrations 10–16 and startup fingerprint; generic flash adapter for existing screens | Missing/short/oversized/changed key or missing columns refuses startup; stale ID/CSRF and transferred recent grant reject; attribute preparation/store failure yields generic 500/no fresh cookie, no memory fallback | Anonymous bootstrap/login on different instances, full restart retains authenticated Cookie/grant/flash and absolute expiry; logout/password changes revoke across nodes; one process issues a session, eight new processes authenticate and consume exactly one flash, later processes verify recency, log out and reject the old Cookie |
| SQLite quota startup configuration | Explicit configure pins/verifies key fingerprint/capacity with no bucket creation, admission, cleanup or reset; construction stays read-only and consumes still verify settings | Nil/canceled context, conflicting key/capacity, failed/suppressed settings insert, changed settings, missing schema and closed DB return errors | Repeated configure through independent pools preserves live/expired buckets and exhausted budgets; canceled first configure pins no settings; real notes worker startup races share one configuration |
| Recent authentication | Session/subject/credential-bound HMAC proof, fresh-verification rotation, same-key sharing and captured age policy | Missing/malformed/tampered/copied/future/expired proof denies; backend/clock/cancellation failures propagate; failed preparation, version race and committed/aborted response issue no cookie | Exact age boundary, ordinary renewals/reads do not refresh; concurrent rotation has one winner; notes confirmation verifies CSRF/current subject/password, rotates ID/token, isolates other logins and rejects changed credentials |
| TOTP MFA | RFC SHA-1 vectors, six/eight digits, 30-second steps, provisioning URI and secret-free receipt | Invalid subject/code/key/options/clock, missing/mismatched factor, backend failure, old or consumed counter rejects | One of 16 concurrent verifications wins; first epoch step and post-2038 vectors; notes enforces enrolled factor on HTML/JSON login, confirmation/password changes, cross-connection replay and restart, with no secret stored in SQL |
| Failed outbox administration | Bounded, exclusive-ID-cursor metadata pages; immediate explicit replay preserves ID/body/creation/retry policy; legacy empty-receipt compatibility | Invalid options/context/metadata/clock/store and pending/active/missing/changed-generation jobs refuse replay; payload and active lease tokens absent | Same-generation concurrent replays succeed once; frozen-clock re-failure and exhausted crashed leases create fresh receipts; old worker leases cannot mutate replay; actual CLI JSON/replay/mode overrides and old-entrypoint guard |
| Outbox worker and generated CLI | Cancelable empty polling, serial drain, one eligible job per `--once`, schema output before DB startup, existing SQLite DB configuration | Invalid poll/CLI options, missing schema/entrypoint, unknown handler and independent failures stay nonzero; no automatic schema install | SQLite-only generation; inherited mode flags overridden, persistent retries and next-process delivery, active/idle cancellation, forced stop on grace/second signal, unfinished leases recovered; pure cancellation retains identity while joined unrelated failures remain visible |
| SQLite job outbox | Business/job atomic commit and rollback, reopen persistence, snapshot jobs, shared capacity and fenced leases, notification dispatch | Full capacity aborts producer transaction; invalid context/options/job/lease/time/storage, expired/stale owner, corrupt row and exhausted job refuse execution/ack | Two independent DB pools: 16 claimers have one owner, eight producers cannot exceed capacity; retry delay/attempt persistence, crash recovery, canceled/timed-out/panicking handlers, ack failure repeats a stable ID, fake destination deduplication and KM notification example |
| Outbox explicit renewal | Current owner renews to max(persisted deadline, now + configured interval), immutable persisted job/attempt snapshot, no token rotation or extra attempt | Expired/exact-boundary, stale owner and pending/failed/completed jobs return lease-lost; bad context/time, corrupt row, suppressed/failed SQL and closed DB do not extend | WAL/rollback-journal 32 concurrent renewals and ack race; shorter policy/backward clock cannot shorten, repeated renewals do not accumulate; claim/ack/retry/renew writer wait expiry/cancellation matrix and executable fake-clock example |
| Atomic account-mutation audit | Registration/password/role/recovery-set changes commit with audit rows; duplicate registration records conflict with unchanged public 204 | Audit insert failure rolls back account/hash/role revision/factor version/code set with no cookie; domain failure, canceled or stale/revoked-actor writes do not leave false changed rows | HTTP actor/target/origin binding and repository snapshot isolation; duplicate outage response parity, preserved old sessions on failure, successful credential/session invalidation, spent TOTP retained after rollback, old backup set usable, separate-connection/reopen persistence |
| Security audit | Explicit action/outcome, random ID/UTC time, HMAC identity/IP/correlation references and key ID; immutable store record | Missing callbacks/key/clock, invalid source/time/enums; malformed identities/correlation use bounded keyed markers; append errors preserve identity | Concurrent event appends, stable aliases and key separation; SQLite HTML/JSON login and confirmation, safe actor binding, ignored forwarding/client-request-ID spoofing, no cookie after audit failure, unchanged old sessions/logout, prior hash upgrade retained, quota precedence, cross-connection/restart history and missing-key startup refusal |
| Password work admission | One capacity across hash/verify/rehash, copied adapters and different callers; unchanged arguments/results | At capacity, immediate sentinel with no backend call or queue; invalid capacity/nil callbacks refused | Concurrent admission and capacity recovery after backend errors/panics; notes HTML/JSON login, registration, confirmation/password changes, recovery issuance and dummy work share slots; HTTP503/no-store/Retry-After, no cookie, CSRF precedence and recovery |
| New-password screening | UTF-8/code-point/byte bounds, full exact matching, immutable local corpus and custom lookup | Invalid configuration/input/corpus bounds, rejected candidate and backend outage stop new hashing/account writes without exposing secrets | Unicode/space/case/substring behavior, concurrent reads, 8 MiB/100000-entry limits; notes bounded LF/CRLF file loading, seed/registration/change refusal, existing login during screen outage and preserved sessions |
| MFA recovery codes | 160-bit generation, subject/version-bound hashes, ASCII case/paste normalization and secret-free receipt | Bad formats/metadata rejected before storage; wrong password, ambiguous proof, missing enrollment and replay denied; backup proof cannot mint a batch | One of 16 concurrent consumptions wins; SQLite HTML/JSON login, confirmation/password change, cross-connection and restart persistence, fresh password/TOTP issuance, old code/session revocation, unchanged TOTP counter, insertion rollback and shared quotas |
| Mail attachments | Explicit immutable bytes, atomic attach, plain mixed and nested HTML alternatives, binary/empty files, Unicode filename parameters and base64 lines | Paths/controls/invalid UTF-8/type/composite metadata, nil attachments, duplicate names, count/per-file/aggregate overflow and direct-field bypass refused before callback/SMTP | Actual verified-TLS SMTP parse and byte-exact round trip, 57-byte chunk/padding boundaries, maximum 5/10 MiB and ten-file limits, independent history lists/byte snapshots, 32 parallel sends, partial wire failure at every byte |
| HTML notification channel | Configured template renders fixed title/body/recipient values into text/HTML mail through existing direct, queue and Outbox dispatch; unchanged v1 job envelope | Missing transport/template, invalid sender/recipient/header, missing fields, blank alternative, nil/canceled context and transport failures stop delivery and preserve error identity | 32 concurrent dispatches under race detector; canceled producer does not cancel worker; Outbox rollback, failed send retains pending attempt, reopen retries stable ID with worker's updated layout, success acknowledges; executable SQLite queue/Outbox examples |
| HTML mail templates and runtime floor | Shared named values for subject/text/HTML, escaped markup/attributes/URLs/JS, literal CSS closing braces, immutable snapshots and existing MailMessage output | Missing values, unsupported expressions, invalid UTF-8/names/maps, envelope/header errors, raw/escaped size overflow and invalid HTML context return no partial mail or submitted values | Exact 1 MiB boundaries, bounded overflow termination then reuse, 32 concurrent renders and actual TLS MIME delivery; runtime policy tables plus real Go 1.25 refusal for template/ViewSet registration and patched-runtime acceptance |
| HTML mail delivery | Existing MailMessage/transport with optional HTML and required UTF-8 text alternative; ordered multipart/alternative, per-part QP, normalized line endings and fresh boundaries | Missing/blank/invalid-UTF8/oversized bodies, header injection and post-factory mutation fail validation; partial output at every byte retains error identity | Actual verified-TLS SMTP MIME parse recovers both bodies including Unicode/dot lines; TLS downgrade refused before envelope/auth/data; fake snapshots, failure history, 32 concurrent sends, max-sized bodies and legacy empty-text construction preserved |
| SQLite shared quota store | Same fixed-window adapter, metadata-only keyed identities, independent namespace/key budgets, reopen persistence and stable shared settings | Invalid context/key/options/time/configuration, overflow, policy/capacity conflict, malformed persisted values and failed/suppressed writes stop admission; HTTP store failure stays generic | DELETE/WAL modes across two pools: 64 callers admit seven, concurrent new keys obey capacity; clock sampled after writer lock, canceled wait preserves counters; authentication across instances denies before password work; 16 independent KM processes admit three and deny thirteen, later process returns HTTP429 |
| Memory quota store | Fixed-window atomic admission, exact expiry, separate namespaces, provider close | Capacity exhaustion retains live counters; active policy conflicts; canceled lock wait; consumption after close | 128 concurrent requests admit exactly the quota, concurrent keys obey capacity, mixed expiries, denied requests do not extend window, lazy reclamation |
| Rate-limit examples and client | Peer-IP builder, executable provider-owned IP/account example, generated authenticated API | Invalid peer preserves previous IP; spoofed forwarding ignored unless trusted | IPv4/IPv6, absent default peer, independent clients, account quota spans peers, preflight/anonymous requests skip account quota, shutdown rejects later consumption |
| Header CSRF scope/transport | Application/nested group, GET/HEAD/OPTIONS bypass, supported/custom modifying methods, custom-header snapshot | Missing/wrong/duplicate/comma/control-length/non-ASCII tokens, cookie/query/form do not supply token | 403/no-store stops controller, group/public/fallback boundaries, min/max format, body remains unread and downstream JSON binding succeeds |
| Multipart CSRF transport | Application/group header-or-field verification, bounded raw replay, native upload/form handoff and captured options | Duplicate/file/transfer-encoded tokens, malformed/truncated MIME, ambiguous Content-Type/disposition, pre-parsed caches, nil bodies and exceeded byte/part limits refuse before token lookup; callback compares unequal tokens normally | No native form cache or temporary files during scanning; actual/unknown/misdeclared lengths, header/safe-method body preservation, body-error/cancellation/committed-response handling, 32 concurrent distinct sessions and actual chunked HTTP upload with outer 413; executable session/upload example |
| Form CSRF transport | Opt-in URL-encoded `_token` and existing header, form fields remain available downstream | Duplicate/malformed/oversized form, wrong token, query-only submission, wrong media type and invalid header | 64 KiB body limit, header precedence leaves body unread, option snapshot and POST-to-redirect session example |
| CSRF failures/lifecycle | Expected token callback and refreshed expected value | Missing/wrapped sentinel (403), invalid expected token or store failure (operational), canceled/expired request | Committed/aborted response preserved, no callback after commit or malformed submission, no implicit Authorization bypass |
| CSRF sessions/integration | Cookie authentication, server-held per-session token, request-scoped DI, CORS/preflight and access logs | Anonymous 401, different-session 403 including same-user sessions | Cryptographic token generator, 64 concurrent requests, executable cookie example, generated standard providers and token factory |

| Session lifetime/store | Anonymous/verified subject snapshots, load touches idle, ID/token rotation, idempotent revoke | Invalid lifetime/subject/context, exact expiry, capacity exhaustion, collision and closed store | Absolute deadline unchanged on refresh, immutable snapshots, mixed expiry cleanup, full-capacity rotation, canceled lock waits |
| Session concurrency | 64 rotations have one winner, parallel creation obeys capacity | Losing/old/revoked IDs refused | Atomic replacement, delayed loaded read writes no cookie and cannot restore rotated ID; race detector |
| Memory session flash | Keyed one-shot values, overwrite, empty value, 32-key and 16 KiB limits | Invalid key/context/ID, canceled lock wait, expiry/revocation/close | 64 concurrent readers get one winner; rotation transfers unread values; POST redirects and GET consumes once in executable example |
| Optional SQL session flash | Existing session row gains optional columns, cross-connection put/take, overwrite, empty value, 32-key limit, rotation transfer | Invalid key/value/ID, canceled context, malformed stored JSON, expired and revoked sessions | Actual up/down migration files and version-checked updates yield one winner in eight concurrent takes; SQLite, PostgreSQL, MariaDB, and MySQL integration passed locally |
| Session attributes | Repeated reads, empty/missing distinction, overwrite, remove, 32-key limit, rotation transfer, cross-connection SQL reads | Invalid key/value/ID, cancellation, malformed stored JSON, expiry/revocation/close | Memory store and optional SQL migration use separate attribute state from one-shot flash; SQL writes/removals use row version checks; SQLite, PostgreSQL, MariaDB, and MySQL integration passed locally |
| Form feedback and flash adapter | Typed JSON feedback, fallback when absent, one-shot retrieval after session rotation, separate sessions and executable forms/notes examples | Missing callbacks/context, invalid key, oversized or unserializable value, malformed stored JSON, nil adapter result, backend error, cancellation | Consuming malformed feedback removes it; callbacks can use a backend other than the memory session store |
| Cache store and adapter | Raw and typed JSON values, miss versus empty value, TTL expiry, namespace isolation, explicit capacity and removal, executable example | Invalid key/TTL/value/context, full capacity, closed store, malformed JSON, missing/nil callbacks, backend error | Overwrite at capacity, expired-slot reclamation, cancellation and 64 concurrent workers under the race detector |
| Shared SQLite cache | Existing adapter/JSON helpers, explicit schema/settings, byte-exact namespace/key identity, persisted TTL and values, empty/missing distinction, read-only hits | Incompatible capacity, invalid/overflowing time, canceled contexts, malformed/missing data/schema and failed/suppressed SQL operations propagate errors; closed wrapper retains data/pool | WAL and rollback-journal multi-connection insertion/replacement, exact shared capacity, expiry/restart/removal, writer-lock time sampling and canceled wait rollback, 16 producer processes followed by a new process's HTTP read/remove |
| Memory job queue and worker | FIFO enqueue/take, handler dispatch and propagated handler failure, executable example | Invalid name/payload/context, full or closed queue, duplicate/missing handler, missing adapter callback | Wake on enqueue, cancellation and close; concurrent producers under the race detector |
| Worker retry and failed jobs | Successful retry, exhaustion, bounded failed-job record and snapshots, executable example | Invalid policy/record, failed sink joined with handler error, closed/full store, terminal context errors | Cancellation during handler/backoff and while acquiring a store lock; race detector |
| Fake queue and after-commit jobs | Accepted enqueue history, worker execution, SQL save followed by post-commit enqueue | Invalid input, one-shot enqueue/take failure, full/closed fake, rollback and failed commit discard, post-commit enqueue failure marker | Concurrent producers and independent snapshots under the race detector |
| Interval scheduler | Registration order, due/missed ticks, continuous run loop, queued-job example, fake clock | Invalid name/interval/callback/context, duplicate task/runner, callback failure, close during sweep | Per-task overlap suppression, caller cancellation, close wake-up, concurrent fake-clock advances under the race detector |
| Mail and notification adapters | Direct mail and notification-to-mail mapping, independent fake snapshots, executable example | Invalid addresses, recipient count, subject/body limits, missing callbacks, cancellation, one-shot failures, closed fakes | Concurrent notification sends under the race detector |
| SMTP mail transport | Local TLS server receives envelope and decoded UTF-8 text with optional authentication | Invalid configuration, missing STARTTLS, untrusted certificate, refused authentication/sender/recipient/DATA/queue/QUIT, closed connection, canceled exchange | Verified STARTTLS precedes authentication and delivery; cancellation interrupts a blocked SMTP response |
| Notification dispatcher and text template | Named mail/audit channel selection, template rendering, bounded output and executable example | Invalid/duplicate/missing channel, malformed placeholder, missing value, empty title, oversized output, channel failure | Ordered delivery, cancellation stops later channels, close during active send, concurrent rendering under the race detector |
| Notification delivery job | SQL save stages a serialized notification job, commit enqueues it, worker sends to mail/audit channels with its own context; runnable SQLite example | Rollback discards it; invalid/duplicate channel, nil notification/worker/dispatcher, oversized or malformed payload and unsupported version fail | Job snapshots the message before enqueue; canceling the request after commit does not cancel worker delivery |
| Local file storage | Binary roundtrip, replacement, missing versus empty file, idempotent removal, public/private URL and executable example | Invalid/traversal keys and prefixes, outside-root symlink, 32 MiB limit, canceled context, failed read/write/rename and closed store | Temporary files are removed on failure; cancellation before rename preserves the old file; operations use an `os.Root` confined to an existing directory |
| Validated upload to storage | Form and file rules run before one successful write; real `km-validate v0.2.0` fixture persists the accepted bytes | Missing file or invalid form 422, over-limit file and total body 413, storage failure generic 500 | The same per-request byte slice reaches rules and handler; 16 concurrent uploads keep their contents separate |
| Typed event dispatcher | Synchronous listener order, registration snapshot, unobserved event, executable example | Invalid name, nil listener/context/payload, type mismatch, listener failure, canceled context, closed dispatcher | Listener can register another listener without deadlock; 32 concurrent dispatches under the race detector |
| Isolated cache/storage/event fakes | Existing adapters and dispatcher work with independent instances, controllable cache TTL, copied storage bytes, watched typed events, executable Kinmokusei fixture | One-shot backend/listener errors, invalid keys and prefixes, cancellation, closed fakes, event type mismatch | Fake listener records only watched events; SQL commit delivery is visible and rollback emits nothing |
| HTML form example | Named action/redirect, anonymous session, hidden CSRF, typed input, success notice | Missing/cross-session token and invalid title | Invalid value and error restored once after 303, HTML attribute escaped, independent clients isolated |
| Bounded SQL session cleanup | `pruneBatch` deletes at most 1–1000 idle/absolute-expired rows; existing unbounded prune stays intact; notes command limits passes and emits JSON | Invalid limits/context, closed/missing schema, wrong/missing key or configuration, missing DB and invalid command options fail; no database creation/migrations/account seeding | Separate-pool concurrent bounded counts, live-row retention and corrupt optional payloads; SQLite escaped paths and unlink-before-open race; later-batch failure preserves earlier commits; real command processes need no administrator credentials |
| Account-wide session revocation | Separate optional store contract, memory/SQL exact-subject deletion, captured adapter, credential-bound high-level logout and configured cookie clearing | Empty/padded/oversized subject, nil/canceled context, closed store, invalid factory, stale/anonymous identity, negative count, callback/response failure prevent successful cookie; SQL write failure remains generic in notes | Sixteen memory revokers remove 32 sessions once under race; eight SQL revokers across pools count eight deletions once; case/accent/Unicode/quoted subjects and anonymous/other users retained on SQLite (including NOCASE), PostgreSQL 17, MariaDB 11.4 and MySQL 8.4; notes checks CSRF, recent proof, no target body, peer/restart/process revocation and fresh login without credential changes |
| Cookie session adapter | HTTPS defaults, host-only Path=/, HttpOnly, all SameSite modes, issue/delete flags | Invalid names/prefix policy/options/callbacks, duplicate/malformed IDs, invalid external snapshots, adapter errors | Configuration snapshots, absolute-cookie expiry vs server idle, rounding/max age, unrelated cookies preserved, committed/aborted response and cancellation before/after callbacks |
| Session HTTP/integration | Anonymous bootstrap, login CSRF, verified scoped principal, renewal and logout | Failed demo verifier leaves ID intact; old IDs/tokens refused; absent/expired session 401, store failure operational | Cookie jar replay, independent sessions, no-store, public routes, CORS preflight, executable provider lifecycle and generated-app fixture |
| SQL adapter and provider phases | Explicit `database/sql` driver, startup ping via prepare context, typed singleton and HTTP request context | Invalid/canceled startup, unregistered driver, failed ping/begin/execute/commit, closed pool | All registrations/preparations precede warmup/boot; failed prepare closes earlier pool; shutdown closes after use |
| SQL pool options | Configured open/idle limits and connection ages before ping, including provider setup | Zero/negative open limit, invalid idle limit, negative lifetime/idle age | Invalid options fail before connecting or registering; one open connection blocks a second acquisition until context deadline |
| SQL dialect syntax | PostgreSQL numbered and MySQL/MariaDB/SQLite question-mark placeholders; quoted identifiers for all four | Zero position, unsupported dialect, empty/qualified/unsafe or overlong identifiers | SQL backend integration example uses the dialect for placeholders and its generated table name |
| SQL CRUD statement builder | Insert, projected and unfiltered select, optimistic update, and conditional delete across four dialects | Empty/duplicate/unsafe columns, unsafe table, missing UPDATE/DELETE condition | Values remain separate driver parameters; update placeholders continue after SET columns; backend example runs generated statements against MySQL |
| SQL count and offset pagination | Filtered count, ordered SELECT with multiple ASC/DESC keys and limit/offset across four dialects | No order, zero limit, negative offset, duplicate/unsafe order column | Checked integers are embedded; equality values remain bound parameters; PostgreSQL 14, MariaDB 11.4, and MySQL 8.4 examples verify the ordered second page |
| SQL transactions | BeginTx, context-aware native execution, successful commit | Callback failure and cancellation roll back, rollback failure joins cause, callback panic rolls back | Cancellation before/after begin and after callback, HTTP success emitted only after commit, internal driver error hidden by handler |
| SQL after-commit events | Deferred typed events run in registration order after successful commit with the request context | Callback failure, cancellation, panic, and failed commit discard events; listener failure is marked as post-commit | Probe driver verifies commit precedes listeners, the scope closes after use, and the original listener error remains inspectable |
| SQL rollback-only helper | Successful callback is rolled back with request context | Nil/canceled context, nil callback, begin failure, callback error, rollback failure, callback commit, panic, and closed pool | Callback and rollback errors both retained; context cancellation propagated; real SQLite example leaves successful isolated insert absent |
| Optional SQLite notes example | File-backed JSON/HTML CRUD, SQL administrator/reader accounts, PBKDF2 password hashes and policy-based writes, persistence across restart | Anonymous 401/HTML login redirect, unknown/wrong credentials, malformed stored hash generic 500, reader write 403 in both transports, missing/cross-session CSRF 403, invalid input, stale version, canceled query, rollback and closed-pool generic 500 | Session rotation/revocation, reader action links hidden, live role change checked on each write, account and note data survive restart, no SQLite dependency in the core package |
| SQLite example migrations | Version 1 schema and history applied atomically; repeat startup retains one history row and stored data; older compatible unversioned notes file is recorded | Nonconsecutive definitions, invalid SQL rolls back schema and history, changed or newer history and incompatible legacy columns are rejected | Metadata belongs to the example and stays separate from the optional SQL migration CLI |
| Schedule inspection | Registration-order metadata snapshots, independent values, next-run and running state; generated CLI JSON including empty arrays | Incompatible/legacy/missing/nonregular entrypoints, invalid args/grace, compilation failure, inherited mode conflicts | No callbacks/clock calls or scheduler state changes; inspect from callbacks and concurrently with registration; CLI does not query a separate running process |
| Task generation | Namespaced class, optional Task suffix, explicit scheduler registration and due execution | Invalid names/arity, unimplemented handler, application failure, canceled/deadline contexts, existing-file refusal | Only explicit --force replaces a file; registration does not execute the task; generated app exercises the real CLI and scheduler |
| SQL migration CLI | Generate numbered up/down SQL, verify committed blueprint SQL, apply, show version, roll back one step, reapply from precompiled SQL against disposable databases | Invalid migration name, missing database URL, empty or missing SQL pair, and drift from blueprint are rejected before running migrate | Fake binary proves precompiled up/down skips invalid blueprint source and preserves arguments; the flow runs against PostgreSQL, MariaDB and MySQL in the SQL backend CI matrix |
| SQL seeds | Named callbacks run in order and commit once; explicit environment selection; generated seeder and app-owned CLI entrypoint; repeat SQLite seed leaves one row | Nil database/context, empty/invalid/duplicate names, nil callback, untagged/duplicate/invalid environments, no matching seed, canceled context, callback failure and closed pool | Probe driver and disposable PostgreSQL, MariaDB, MySQL databases verify production exclusion and rollback; generated-app SQLite example verifies idempotent seeding twice |
| Typed SQL test factory | Deterministic typed rows inserted and inspected in one rollback-only transaction; direct insert also works in a caller-owned committing transaction | Invalid count/callbacks/context/transaction, nil generated row, make/persist/inspect failures, cancellation before begin and during generation | Probe driver verifies insert order, context propagation, rollback without commit, and the public Kinmokusei API fixture type-checks |
| Disposable SQLite test DB | Private file database created, named schema callbacks committed in order, independent test instances, explicit close removes the directory | Invalid or duplicate migrations, canceled context, missing driver, ping/migration failures and callback panic clean up resources | Probe driver verifies ordering and cleanup; generated app runs the helper with modernc SQLite |
| Disposable server SQL test DB | Generated database created with dialect-safe identifier, existing migration CLI applies numbered files, repeated instances are isolated, close drops only its generated name | Invalid options and URLs rejected before creation; target identity mismatch, open and migration failures clean up; drop failure can be retried | Probe driver verifies all three dialects and failure paths; PostgreSQL, MariaDB and MySQL integration examples run against real disposable databases |
| Optional server SQL backends | PostgreSQL 14, MariaDB 10.6/11.4, and MySQL Community 8.4 locally: driver registration, pool, generated Unicode CRUD, optimistic update, commit, rollback-only and callback failure, deletion | Stale version changes no row; canceled transaction is rejected; failed work persists no row | Disposable unique table is dropped after the check; generated CRUD SQL ran against all three families; CI matrix remains configured |
| Generated React report workflow | Real TypeScript/Vite build, cookie JSON/CSRF, shared Entity service, string IDs, owned receipts, queue/worker | Guest/reader/token/input denial, SQL rollback, queue failure, malformed client responses, missing/other owner, logout, lost response after commit | Client uint64 boundaries; Chrome double submit and unknown-outcome guard; reload uses GET; JSX escaping, HttpOnly cookie, desktop/390px screenshots; no real mail; test-only login/controls |
| Durable report submission example | SQLite owner/key receipt shares Entity transaction; replay200/unknown, fresh201/queued or202/pending, owner-scoped GET | Invalid/repeated key headers, payload409, SQL rollback, post-commit queue failure, other owner | Two processes: 10 same-key requests create once; conflicting inputs201/409; process restart retains ID without hooks; Chrome transport replay and GET/pending-URL recovery; no automatic receipt expiry or durable mail promise |
| Report receipt retention | Completion timestamp and index migration, explicit exclusive cutoff, bounded deletion across four SQL backends | Invalid batch limits, boundary equality, unknown legacy age, concurrent cleanup and new receipt | Legacy data migrates before use; oldest-first ordering; reports/audits and newer receipts survive; deleted key reuse is a new intent; pruning adds zero hooks |
| Bearer/HTML submission entrances | Optional bearer header preserves keyless API; keyed replay200 and owner GET. HTML pending URL/hidden field, replay303, conflict409 recovery page | Invalid/empty/duplicate key transports, mismatched keys, same-key changed input, CSRF even on replay, other owner and logout | Same-session tabs isolate flash; replay/GET survive post-commit queue/flash failure; no duplicate events/jobs, no partial claims; database errors remain generic |
| Generated HTML report workflow | Cookie principal/session match, form CSRF and typed input, shared Entity transaction/service, owned receipt and notification worker | Guest/reader/cross-session denial, bad tokens/fields/body, SQL rollback, post-commit queue/flash failure, missing/other owner, DB outage, logout | Escaped one-shot feedback; receipt is a GET and saved ID survives optional-notice errors; no unprotected JSON write route in cookie-auth fixture; no real mail/listener/browser |
| Generated app feature workflow | Standard SQLite API providers, strict DTO, class Entities, transaction, typed event, queue, mail retry and scheduled reminder | Guest/forbidden requests, malformed/extra/trailing JSON, invalid length, body overflow, second insert failure, post-commit enqueue failure | Separate pool proves commit precedes listeners; rollback discards staged hooks; principals determine owner/recipient; committed failure returns saved ID with pending delivery; process output contains no SQL/private fixtures |
| Optional GORM adapter | Existing pool ownership, provider/typed DI registration, PostgreSQL/MariaDB/MySQL dialects, Go and Kinmokusei model mapping, association preload, count, ordered page, update/delete, GORM rollback and cancellation | Nil pool, unsupported dialect and rolled-back write; SQL values absent from default/debug logs; opt-in parameterized logger isolated to its session | Adapter unit tests use fake SQL pools and race detector; disposable PostgreSQL 14, MariaDB 10.6 and MySQL 8.4 passed locally |

The behavioral tests execute Go emitted from the Kinmokusei sources; generated
Go is not maintained as project source. CLI tests additionally exercise complete
generated projects with a local Kranbelk dependency.
