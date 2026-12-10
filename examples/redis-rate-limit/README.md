# Redis rate-limit example

The optional Redis quota adapter implements the common RateLimitStore contract.
See [setup and contracts](../../RATE_LIMIT.md#shared-redis-store) for application
code, policy bounds, persistence assumptions, TLS and least-privilege ACLs.

```sh
KEIKA=keika sh scripts/test_redis_cache_server.sh
```

The shared Redis integration runner tests both cache and quotas. Docker and
OpenSSL are required. It creates owned loopback-only Redis 7 servers with
private one-day certificates and removes its servers/certificates afterward.
Pass `plain` or `tls` to select one transport. Plaintext is a fixture-only opt-in;
normal adapter options require verified TLS. Each suite uses a randomized prefix.
The runner always enables Go's race detector.

The quota fixture verifies shared admission and capacity across sixteen separate
processes, process-restart denial, HTTP 429 and safe headers, HMAC-only identities,
case/Unicode and tuple/prefix separation, configuration/policy conflicts, exact
large-window arithmetic and short expiry. It rejects corrupt/missing/expiring or
wrong-type state, cancellation, deadline expiry, eviction policies, memory
exhaustion and ACL failures. A least-privilege ACL can configure and consume;
removing script-write permissions prevents admission. Both untrusted CAs and
incorrect hostnames fail with certificate errors on configure and consume.

`sh scripts/test_redis_rate_limit.sh check` performs isolated source checking.
The leaf runtime script accepts `KRANBELK_REDIS_URL`,
`KRANBELK_REDIS_ALLOW_INSECURE=1` for intentional plaintext and
`KRANBELK_RACE=1` for race instrumentation. **Only use a disposable, dedicated
server.** The quota fixture temporarily changes maxmemory/eviction configuration,
creates a fixture ACL user and pauses server commands. It restores configuration
after the expected failures, but the whole server must be discarded on any
unexpected test failure. It never flushes the server. The fixture's non-expiring
quota state and ACL user are removed by disposing of its server.

These tests establish independent application-process sharing, not durability
through Redis server data loss or replica failover. Server persistence and
recovery remain deployment responsibilities.
