# Generated leased scheduler contracts

`sh scripts/test_redis_cache_server.sh all scheduler` owns disposable authenticated
Redis servers and verifies interval/cron generated entrypoints over plaintext
opt-in and trusted TLS, plus rejected CA/hostname checks. The default server
runner includes these checks alongside cache/quota/lease contracts.

Seven Go parent tests per backend drive real generated executables. They cover
local listing with invalid Redis configuration, mode/configuration refusal before
registration, one-shot acquisition and busy skip, standby takeover/cancellation,
configuration/task errors, timeout, changed ownership with conditional release,
cooperative/independent-error SIGTERM and source/manifest protection. Standard CLI
commands verify inherited mode reset, list/once execution and forced shutdown
followed by expiry. The fixture uses fake-clock due tasks and private marker files.

`KRANBELK_RACE=1` instruments the generated standalone binary and runs the Go
parent tests with race enabled. CLI-triggered builds use the ordinary compiler;
Go driver race does not instrument those CLI-built binaries. All checks use
isolated local dependency snapshots and the selected compiler. They establish
application behavior, not public Go import-projection/type-boundary guarantees.

`sh scripts/test_scheduler_lease_cli.sh check` needs no Redis. The full script
requires a disposable `KRANBELK_REDIS_URL`; use the owned server runner normally.
The [worker contract](../../REDIS_LEASES.md#generated-scheduler-workers) specifies
single-authority, cooperative, timeout and per-occurrence limitations.
