# Shared SQLite quota example

Run from the repository root:

```sh
sh scripts/test_shared_rate_limit.sh
```

The script builds this Kinmokusei program against the local Kranbelk source,
creates an isolated database, applies `sqliteRateLimitSchema()` explicitly, and
starts 16 independent processes. Each consumes the same three-admission budget.
Exactly three print `allowed`, thirteen print `denied`, and a later process
checks the persisted accepted count and middleware's generic HTTP 429 response.
The script removes its temporary files and does not send external requests.
It is also included in `KRANBELK_SQLITE=1 sh scripts/test.sh`; the Linux race CI
job runs this fixture explicitly with CGO disabled.

The driver is test/example-only pinned modernc.org/sqlite v1.41.0; no CGO is
required. Each connection has a busy timeout. The constant key is demonstration
material. Real applications supply the same protected random quota key and
capacity to every process; no startup step should clear persisted counters.

`createSQLiteRateLimitStore` neither migrates schema nor owns the SQL connection.
Use `store.adapter()` with existing rate-limit middleware or the authentication
limiter. Admit quota before business transactions; do not hold a write transaction
on the same SQLite database while calling this independent store.

See [rate-limit contracts](../../RATE_LIMIT.md#shared-sqlite-store) for fixed
windows, shared settings, key privacy, clock/locking constraints and deployment
boundaries. This example uses a local SQLite file; it does not select storage for
an application's existing quotas automatically.
