# Redis cache example

The optional Redis module uses the existing CacheStore contract. It pins the
official go-redis client v9.23.0, requires Go 1.26.0 module/language support and
uses the framework's patched Go toolchain requirement. See [cache setup and
contracts](../../CACHE.md#shared-redis-cache).

```sh
KEIKA=keika sh scripts/test_redis_cache_server.sh
```

Docker and OpenSSL are required on the Unix test host. The runner creates private
loopback-only Redis 7 servers, generates a one-day test CA/server certificate,
and removes its containers, volumes and certificates afterward. Certificates
are copied into the TLS container; no host-directory Docker sharing is required.
`plain` or `tls` as an argument selects one transport's scenarios. Plaintext is
an explicit fixture-only opt-in; the adapter's default requires TLS.

The shared server runner also runs the [Redis quota fixture](../redis-rate-limit/README.md).
That fixture changes configuration only on these disposable servers; the cache
adapter itself never changes server configuration.

The cache fixture covers:

- Empty/missing and arbitrary binary values, 64 KiB bounds, JSON/HTTP integration.
- Exact key case/accent/normalization, namespace/key tuples and framed prefixes.
- Invalid URI/prefix/key/TTL/context inputs before work, URL-secret redaction and
  refusal of query-based TLS overrides.
- Logical nanosecond expiry, physical millisecond TTL, maximum-Duration rounding,
  malformed/oversized records and wrong Redis value types.
- Cancellation during clock sampling and caller deadlines during a server pause.
- Successful authentication, a read-only ACL user and denied writes/authentication.
- Idempotent removal and close without deleting another client's shared data.
- Verified TLS plus certificate-error refusal of an untrusted CA and bad host.
- Sixteen independent producer processes and a fresh process reading all values.

`test_redis_cache.sh check` performs isolated source checking without a Redis
connection. `test_redis_cache.sh` can target an explicitly disposable server via
`KRANBELK_REDIS_URL`; the script always creates its own randomized key prefix.
It leaves those keys to TTL or disposal of that test server. Set
`KRANBELK_REDIS_ALLOW_INSECURE=1` only for a deliberately plaintext fixture.
Set `KRANBELK_RACE=1` to build the executable with Go's race detector.
The server runner always enables it. Do not point the fixture at production:
it also creates a temporary read-only ACL user and pauses the disposable server.

Redis eviction, persistence, deployment ACLs and clock synchronization remain
operator-owned. This is a standalone-endpoint cache, with no entry-count quota,
Sentinel, Cluster routing or distributed lock API. It never flushes a server,
changes CONFIG or silently falls back to memory after an error.
