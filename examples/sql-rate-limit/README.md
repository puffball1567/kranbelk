# Shared SQL rate limits

This executable example exercises the optional
[SQL rate-limit adapter](../../RATE_LIMIT.md#shared-sql-store) with SQLite,
PostgreSQL, MySQL or MariaDB. It uses the same `RateLimitStore` boundary as the
existing route, authentication and mail limiters. It installs no production
routes, account schema, defaults or automatic migrations.

Run the temporary SQLite checks:

```sh
sh scripts/test_sql_rate_limit.sh
```

For a server database, provide `KRANBELK_SQL_DSN` for an explicitly disposable
database named `kranbelk_test` on your local test server, then select the backend:

```sh
sh scripts/test_sql_rate_limit.sh postgres
sh scripts/test_sql_rate_limit.sh mysql
sh scripts/test_sql_rate_limit.sh mariadb
```

The existing [server fixtures](../sql-backends/compose.yaml) can supply these
databases. Driver syntax is the standard PostgreSQL URL or Go MySQL DSN; never
point the script at production data. The harness requires the disposable database
name and creates its dedicated `kranbelk_sql_rate_limit_*` tables without
`IF NOT EXISTS`. Existing tables cause refusal rather than data deletion. Normal
completion removes only this run's fixture tables. Abrupt process/server failure
may require private fixture cleanup before rerunning. Its hard-coded HMAC key is
test data and must never become application configuration.

`sh scripts/test_sql_rate_limit.sh postgres check` only resolves dependencies and
checks compilation, without opening a server connection. All modes build in an
isolated temporary project so compiler outputs do not race the root workspace.

Each backend runs the same source checks: separate-pool shared budgets, exact
nanosecond expiration/retry, policy/secret/capacity mismatch, key and namespace
case, absent schema, input/factory validation, canceled contexts, overflow,
expired-row rollback and reclaimed capacity. A second connection waits behind a
held writer/guard lock and must not sample time before acquiring it. Eight
parallel new keys must fill exactly three available slots. HTTP middleware must
admit twice, return normal429 on the third request and avoid executing its handler
again. MySQL-family checks also reject a fixture table changed to MyISAM.

The harness then launches16 independent processes: exactly three consume one
shared budget, thirteen are refused, and a fresh process remains refused after
restart. Logs and DSNs are local test inputs, not public API or deployment
credentials. This establishes the bounded fixed-window contract; it is not a
throughput benchmark or a guarantee for arbitrary driver/server/replication setups.
