# Shared Redis lease contracts

The isolated native fixture verifies invalid URL/prefix/name/options/context/
callback refusal, TLS-by-default policy, authenticated long work beyond its
original TTL, competing-owner refusal and later acquisition, conditional release,
caller cancellation, independent errors, timeout, corruption, eviction-policy
changes, paused I/O and store close. It also wraps the standard scheduler's run
method as a lease callback.

```sh
KRANBELK_REDIS_URL=... KRANBELK_REDIS_ALLOW_INSECURE=1 KRANBELK_RACE=1 sh scripts/test_redis_lease.sh
sh scripts/test_redis_cache_server.sh
```

Use only a disposable Redis server; the fixture changes policy temporarily and
pauses its command processing. The combined server runner owns authenticated
plain/TLS instances and validates cache, quota and lease protocols plus rejected
trust/hostname checks. Sixteen independent processes compete behind a release
barrier; exactly one callback enters. A separate held process is killed, then a
new process acquires after TTL expiry. Native Go tests verify panic cleanup and
waiting for a canceled callback before release. Race mode instruments the
executable and native Go tests. The combined runner provisions and mutates only
its own disposable Redis instances.

The [lease contract](../../REDIS_LEASES.md) defines single-authority,
cooperative-cancellation and fencing/idempotency limitations.
