# Cache

Kranbelk provides optional memory, SQL and Redis caches through one adapter contract.
The cache is separate from sessions and rate limiting. Applications choose where
to register it in DI and should close the owned store in a provider shutdown hook.

```km
const store = createMemoryCacheStore(1000)?;
const cache = store.adapter();
const request = contextpkg.Background();
putCachedJSON<string>(cache, request, "profiles", "alice", "Alice", time.Minute)?;
const name = getCachedJSON<string>(cache, request, "profiles", "alice", "guest", decodeName)?;
cache.remove(request, "profiles", "alice")?;
store.close();
```

`CacheStore` has `get`, `put`, and `remove` callbacks. `get` returns `Result<CacheRead | null>` with a descriptor
whose `found()` distinguishes a missing entry from a cached empty string. The
JSON helpers encode/decode typed values and return a supplied fallback on a miss.
Malformed cached JSON and backend failures are errors. The raw callbacks allow
an application to provide a shared or persistent backend without changing its
call sites.

Custom source adapters must declare the nullable `get` result. A successful
`ok(null)` (Go `nil, nil`) is an invalid backend result: `getCachedJSON` returns
`cache store returned no result` before decoding, rather than using the fallback.
A miss is a descriptor with `found() == false`; an empty hit still invokes the
decoder. Raw callback callers must check for `null`. The concrete memory,
SQLite and fake store `get` methods retain required `CacheRead` results.
Missing get/put callbacks return their existing Result errors before backend or
serialization work, and missing decoders are rejected before invoking get.

Namespaces contain 1–128 ASCII letters, digits, `.`, `_`, or `-`, starting with a
letter. Keys contain 1–512 bytes without leading/trailing whitespace or control
characters. Values are at most 64 KiB; TTL must be positive. An entry expires
exactly at its deadline. Removal is idempotent.

The memory store has a fixed entry capacity. A write can replace an existing
key at capacity. Expired entries are reclaimed before capacity is checked;
when all slots are live, a new key returns an error. The store is safe for
concurrent access, respects canceled contexts, and rejects operations after
`close()`. It has no cross-process consistency, eviction of live entries, or
persistence. Callers should plan for cache misses and propagate backend errors.

Run the standalone example with `keika run examples/cache/main.km`.

For isolated tests, `createFakeCacheStore(capacity, startTime)` returns the same
`CacheStore` adapter shape. Each instance owns its entries. `advance(duration)`
moves its clock forward without sleeping, so a TTL boundary can be asserted
exactly. `failNext(error)` makes the next valid get, put, or remove return that
error once without changing the stored data. Close the fake after the test;
operations through its adapter then fail. The regular memory store also accepts
an application-supplied clock through `useClock`, but the fake packages the
clock and failure control together.

## Shared SQLite cache

`SQLiteCacheStore` implements the same `CacheStore` callbacks. Install the SQL
statements returned by `sqliteCacheSchema()` through application migrations,
then configure the backend during startup:

```km
// database is an application-owned SQLDatabase connected to SQLite.
const store = createSQLiteCacheStore(database, 10000)?;
store.configure(startupContext)?;
const cache = store.adapter();
```

Use the existing `putCachedJSON`, `getCachedJSON`, or raw callbacks with this
adapter. Bind the adapter in DI where needed. Call `store.close()` in the owner's
shutdown hook; the SQL provider retains ownership of the pool. Closing the cache
rejects subsequent calls on that wrapper, waits for its active operations, and
retains shared rows. It does not close the database or clear other workers' cache.
The supplied database must use a SQLite driver; this backend does not auto-detect
or translate SQL for other databases. It adds no driver dependency to the core.

Construction performs no SQL and never creates schema. `configure(context)` pins
the capacity in the shared settings row without writing a cache entry. All
instances using these tables must select the same capacity, from 1–1000000
entries across all namespaces. Writes/removals also pin or verify it; reads
require that settings already exist. A missing configuration/schema, incompatible
capacity, canceled context or database failure is an error, never a cache miss
or an automatic memory fallback. Configuration changes require an application-owned
maintenance/migration plan; a worker cannot silently raise the shared limit.

Writes acquire SQLite's writer lock before checking settings, reclaiming expired
rows, checking total occupancy and inserting/replacing a value, in one transaction.
This prevents independent connections/processes from admitting extra keys at the
capacity boundary. Replacing a key succeeds at capacity; a new key returns an
error when all slots remain occupied. There is no live-entry eviction.
SQLite's [isolation rules](https://www.sqlite.org/isolation.html) serialize writers;
the backend does not implement a distributed lock service or a cache-wide CAS API.
Cache mutations start an independent transaction. Issue them after a business
write commits when sharing the same SQLite file; they do not join or roll back
with the business transaction. [After-commit hooks](EVENTS.md) can coordinate
application-owned invalidation/population.

Reads check settings and the requested entry in one read snapshot without taking
a writer lock. They work with a read-only SQLite connection after configuration.
An empty string remains a hit; absence and expiry return a miss. Namespaces and
keys have byte-exact, case-sensitive identity using separate primary-key columns.
All supplied keys/values use SQL parameters. Key validation and the 64 KiB value
limit follow the memory contract; the schema counts value bytes including NULs.
Malformed stored values/settings, SQL errors and suppressed value writes/removals
return errors.

Expiration is stored as Unix nanoseconds. The clock must be between the Unix
epoch and the maximum signed 64-bit nanosecond timestamp, and `now + TTL` must
fit that range. Equality with the deadline is expired. A writer samples time
after obtaining the lock; a reader samples after its query. Callers may inject
a synchronized clock with `createSQLiteCacheStoreWithClock` for deterministic
tests. Workers must use synchronized wall clocks in deployment; persisted TTLs
are sensitive to clock skew and wall-clock changes.

Expired reads do not delete rows; a successful write reclaims expired entries
before its capacity check, and `remove` deletes the named entry idempotently.
Capacity bounds entries, not SQLite file size or operation duration. Expired-row
cleanup and occupancy counting can examine up to the configured capacity.
Busy-timeout, context deadlines, journal mode, file permissions, disk quotas,
backup and physical space reclamation belong to the database owner. This stores
keys/values in plaintext and is a cache, separate from credential/session/quota
stores. Applications own tenant/identity key selection and authorization.

Run `sh scripts/test_shared_cache.sh` for the executable
[shared-cache example](examples/shared-cache/main.km.in). It builds without CGO,
starts 16 producer processes against one file, admits exactly five distinct
entries, then starts another process to read/remove them through HTTP. Core tests
add WAL/rollback-journal contention, restart, exact TTL boundaries, read-only hits,
clock/expiry bounds, settings conflicts and storage/cancellation failures.

## Shared SQL cache

The optional `adapters/sql-cache` package provides `SQLCacheStore` for SQLite,
PostgreSQL, MySQL and MariaDB through the same `CacheStore` contract:

```kinmokusei
import { createSQLCacheStore, sqlCacheSchema } from "github.com/puffball1567/kranbelk/adapters/sql-cache";

// Apply sqlCacheSchema("postgres") through application-owned migrations first.
const store = createSQLCacheStore(database, "postgres", 10000)?;
store.configure(startupContext)?;
const cache = store.adapter();
```

Choose the backend explicitly. The constructor validates dependencies and capacity
without installing schema or sampling the clock. `configure` persists the shared
capacity; writes/removals also pin or verify it. Reads require existing matching
settings. Missing schema, conflicting settings, canceled contexts and storage
failures return errors. The cache has no automatic memory fallback.
Close the wrapper in its owner's shutdown hook. This waits for its active
operations and retains shared data; the database provider owns the SQL pool.

Use `sqlCacheSchema(backend)` for the three SQL migration statements. Tables are
named `kranbelk_sql_cache_settings` and `kranbelk_sql_cache_entries`, separate from
`SQLiteCacheStore`'s tables. Migrating between these stores requires an explicit
application plan; switching adapters does not reuse or convert existing rows.
No driver is registered or added to the framework's core dependencies.

The shared capacity is 1–1,000,000 entries across all namespaces. Mutations acquire
the settings-row lock before sampling time, reclaiming expired entries and
checking occupancy. Server transactions use READ COMMITTED so reads after that
lock observe other committed writers; see [PostgreSQL isolation](https://www.postgresql.org/docs/16/transaction-iso.html)
and [InnoDB isolation](https://dev.mysql.com/doc/refman/8.4/en/innodb-transaction-isolation-levels.html).
MySQL-family tables must be InnoDB. Every operation checks their configured engine
and rejects nontransactional tables. DDL and direct table writes are owned by the
application and must not run concurrently with cache operations.

A live existing key can be replaced at capacity, including an identical value
and expiry. New keys fail when all slots are live. Writes verify saved bytes and
expiry instead of relying on driver-specific affected-row counts. Removal is
idempotent and verifies that the entry is absent. Errors roll back both the
mutation and its expired-row cleanup. All writers using these tables must use
this adapter and the same capacity; there is no live eviction or cache-wide CAS.
Writers serialize globally. These transactions are independent of business
transactions; use after-commit hooks for application-owned invalidation.

Namespace and key occupy separate binary primary-key columns, keeping case,
accents and Unicode normalization forms distinct under database collations.
Values also use binary columns: empty strings, NULs, arbitrary byte sequences
and the complete 64 KiB maximum round-trip through all four backends. All supplied
namespace/key/value data use bound SQL parameters. Validation matches the memory
cache's namespace, key, value and TTL bounds.

A get checks settings and data in one SELECT snapshot and never deletes expired
rows or takes the shared writer lock. A configured SQLite store can be read
through a read-only connection. An absent or expired entry is a miss; invalid
stored data and SQL failures are errors. The clock is sampled after the read,
and observed cancellation prevents returning its data. Writers sample time after
locking. Expiry equality is expired, and both the clock and `now + TTL` must fit
the non-negative signed 64-bit Unix-nanosecond range.
`createSQLCacheStoreWithClock(database, backend, capacity, clock)` supports an
application-supplied synchronized `TimeSource`; missing DB/clock values are
rejected before construction.

This cache stores keys and values in plaintext. Applications own tenant and
identity selection, authorization, clock synchronization, query deadlines, pool
limits, database permissions and disk budgets. Entry capacity does not bound
physical database size or cleanup duration. Cache values must remain disposable.

Run `sh scripts/test_sql_cache.sh` for SQLite, or pass `postgres`, `mysql` or
`mariadb` with `KRANBELK_SQL_DSN` pointing to a disposable `kranbelk_test` database.
See the [executable example](examples/sql-cache/README.md) for contracts and
independent-process/restart checks.

## Shared Redis cache

The optional `adapters/redis-cache` package implements the same `CacheStore`
contract for a standalone Redis 7+ endpoint. It uses the pinned official
[go-redis client](https://redis.io/docs/latest/develop/clients/go/connect/),
v9.23.0. This optional module requires Go 1.26.0 language/module support and the
framework's patched Go toolchain floor; core modules retain their Go 1.25 level.

```kinmokusei
import { defaultRedisCacheOptions, createRedisCacheStore } from "github.com/puffball1567/kranbelk/adapters/redis-cache";

const options = defaultRedisCacheOptions(redisURL, "myapp.cache");
const store = createRedisCacheStore(options)?;
store.configure(startupContext)?;
const cache = store.adapter();
// Use putCachedJSON/getCachedJSON or the ordinary raw callbacks.
```

Create one store at application startup, share its adapter and call
`store.close()` from the owner's shutdown hook. The store owns its client pool.
Close waits for active operations, is idempotent and retains server-side keys.
Its Result reports a client close error. `configure` pings the configured server;
construction performs URL/prefix validation and creates a lazy client.
The optional `adapters/redis-client` package shares the bounded transport factory
with the Redis quota adapter; the CacheStore API remains the same.

TLS is the default requirement: use `rediss://` with normal certificate and host
verification. System trust roots apply; Unix deployments may set `SSL_CERT_FILE`
for a private CA. URI query/fragment overrides are rejected, including
`skip_verify`. Invalid connection configuration returns static errors that do
not echo the URL or credentials. Plain `redis://` requires an explicit
`options.allowInsecureTransport = true`, intended for controlled development or
an operator-selected protected transport. Username/password and database selection
use the ordinary URI fields. Arbitrary client query options, Unix sockets,
Sentinel and automatic Cluster routing are outside this adapter.

The client honors caller deadlines, uses bounded pools (eight active connections,
two concurrent dials) and three-second dial/read/write/pool-wait timeouts.
Command retries are disabled, and a dial sequence has one attempt. See
[go-redis production guidance](https://redis.io/docs/latest/develop/clients/go/produsage/)
for its underlying timeout/retry behavior. A connection failure, authentication
or ACL failure, wrong stored type and malformed record all return errors.
Only an absent/expired key returns a miss. There is no automatic memory fallback.
Observed cancellation prevents returning read data and prevents a write when
noticed before sending. Cancellation after a command was sent cannot undo a
server-side write; a transport failure may have an uncertain outcome. The
adapter does not automatically replay a failed write or removal. Plain
cancellation without a deadline can wait for the current network I/O timeout.

Application prefix, namespace and key form an injective, length-prefixed binary
key. Prefixes contain 1–128 ASCII letters/digits/dots/underscores/colons/hyphens,
starting with a letter; namespace/key validation follows the ordinary cache
contract. Prefix and namespace boundaries cannot collide even when a prefix
contains colons. Redis ACLs can restrict keys to
`kranbelk.cache.v1:<prefix-byte-length>:<prefix>:*`. Applications own tenant
selection and permissions; choose a stable private application prefix.

Values use an internal versioned record containing an exact signed 64-bit Unix
nanosecond expiry and up to 64 KiB of raw value bytes. Empty strings, NULs and
non-UTF-8 values remain distinct from misses. A read-only `EVAL_RO` script checks
stored string length before returning data, bounding its response, then the
adapter validates record structure, canonical expiry and value length. Redis
ACLs need PING, EVAL_RO, GET and STRLEN for reads, with SET/DEL for mutations and
the connection/authentication commands required by the client. Arbitrary raw
Redis values are not compatible cache records.

The application checks exact nanosecond expiry, including equality at the
deadline. Redis receives a physical PX expiry rounded up to milliseconds without
Duration overflow, so sub-millisecond TTLs and the valid maximum TTL are accepted.
A server key may remain briefly after its logical expiry; reads still return a
miss. `createRedisCacheStoreWithClock(options, clock)` permits deterministic tests.
Workers must use synchronized wall clocks. Clock values and `now + TTL` must fit
the non-negative signed 64-bit Unix-nanosecond range.

Redis owns memory limits, eviction and persistence; this adapter sets no global
entry-count capacity. Eviction or server data loss can create an early miss.
Cache values remain disposable. Keys and values are plaintext inside Redis;
transport TLS and Redis ACL/database access controls protect their use.
No server-wide flush, key scan, CONFIG change or mutation script is used.

Run `sh scripts/test_redis_cache_server.sh` with Docker, OpenSSL, the supported
Go toolchain and Kinmokusei on Unix. It creates and removes isolated loopback
servers and test certificates, exercising explicit plaintext opt-in, verified
TLS, authentication/ACLs, invalid CA/host rejection and independent processes.
See [the executable fixture](examples/redis-cache/README.md) for details.

## Typed JSON values

`getCachedJSON<T>` requires an explicit `CacheDecoder<T>` with signature
`(payload: byte[]) => Result<T>`. Passing `null` (Go `nil`) returns the existing
configuration error, even for a cache miss.
The decoder reads fresh concrete raw storage and constructs checked native values;
it must not decode into the fallback or shared reference-bearing fields. It runs
only on a cache hit, and the fallback is used only for a miss. For verified text:

```km
import go json from "encoding/json";
function decodeName(payload: byte[]): Result<string> {
  let raw: bstring = b"";
  const err = json.Unmarshal(payload, &raw);
  if (err != nil) { return fail(err); }
  return string(raw);
}
```

Encoding uses `jsonSnapshot`: serialization errors retain their message, but not
the original concrete error identity or unwrap chain. Backend errors still retain
ordinary `errors.Is` behavior. See the [working example](examples/cache/main.km).

`MemoryCacheStore.useClock` and clock-aware SQLite cache/quota factories accept
`TimeSource | null`, where `TimeSource` is `() => time.Time`. A missing clock is
rejected before invocation or state mutation. SQLite cache factories also reject
a missing database before construction; validation does not install schema or
sample the clock.
