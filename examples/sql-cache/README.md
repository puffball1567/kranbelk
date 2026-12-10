# Shared SQL cache example

The optional `adapters/sql-cache` module implements Kranbelk's `CacheStore` for
SQLite, PostgreSQL, MySQL and MariaDB. The core adds no SQL driver dependency.
See [cache contracts](../../CACHE.md#shared-sql-cache) for application setup.

```sh
KEIKA=keika sh scripts/test_sql_cache.sh
KRANBELK_RACE=1 KEIKA=keika sh scripts/test_sql_cache.sh
```

For a server backend, set `KRANBELK_SQL_DSN` to an explicitly disposable
`kranbelk_test` database, then pass `postgres`, `mysql` or `mariadb` to the script.
The example creates/drops only its own cache tables and refuses existing tables.
Never point this fixture at production data. Schema is installed by the example,
not by cache construction or its read path. The script copies all sources into
an isolated project, preserving the working tree and dependency source.

`check` as the second argument type-checks without executing the fixture. Use
`KRANBELK_RACE=1` to build the actual application with Go's race detector before
running its contract checks and all independent child processes.

The fixture covers:

- Missing schema/configuration, capacity conflicts and factory validation before
  clock invocation; invalid namespace/key/value/TTL and canceled/nil contexts.
- Separate connection pools, empty values, arbitrary binary bytes, 64 KiB values,
  byte-exact case/accent/normalization identity and SQL injection-shaped keys.
- Exact nanosecond TTL equality, clock/expiry overflow and clock sampling after
  waiting for a shared writer lock; cancellation observed after a read.
- Typed JSON values through the ordinary HTTP/CacheStore API.
- SQLite read-only hits, corrupt expiry/value rejection and suppressed insert/delete rollback, including retention
  of expired rows when a later write fails.
- InnoDB enforcement for MySQL/MariaDB and identical replacements independent of
  the driver's affected-row reporting.
- Closing a wrapper without closing its borrowed pool or deleting shared rows;
  storage failures remain errors.

Sixteen independent writers attempt distinct keys against capacity five. Exactly
five store a value and eleven receive capacity refusal. A fresh process observes
all five, replaces existing entries at capacity and cannot add another key. After
one entry is removed, a new process can occupy the released slot; restart reads
retain the other entries and the replacement. Both normal and `clientFoundRows`
MySQL connections are supported.

The fixture checks persisted data and process exit status. It does not demonstrate
Redis, live eviction, distributed locks, tenant authorization or physical storage
quotas. Namespace/key selection, application migrations, synchronized clocks and
query deadlines remain application-owned.
