# Shared Redis leases

The optional `adapters/redis-lease` package coordinates cooperating processes
against one Redis authority. It can wrap a scheduler's continuous `run` callback
or another bounded operation. The owner token stays private; callers receive
`false` for a healthy busy observation, `true` after owned work and release
succeed, or an error.

```kinmokusei
import { createRedisLeaseStore, defaultRedisLeaseStoreOptions, defaultRedisLeaseRunOptions } from "github.com/puffball1567/kranbelk/adapters/redis-lease";
import go time from "time";

const leases = createRedisLeaseStore(defaultRedisLeaseStoreOptions(redisURL, "my-app"))?;
leases.configure(workerContext)?;
let options = defaultRedisLeaseRunOptions();
options.timeout = 24 * time.Hour;
const completed = leases.run(workerContext, "scheduler.main", options, scheduler.run)?;
```

The callback has the existing `(context) => Result<void>` shape. Built-in
interval and optional cron schedulers' `run` methods can use that shape. Create
and configure a fresh scheduler inside the callback when a host retries after
cancellation/closure. A busy observation does not wait or execute the callback;
standby retry/backoff and process restart policy remain application-owned.
Importing the module does not start a worker or acquire a lease.

## Configuration and bounds

`defaultRedisLeaseStoreOptions(url, prefix)` requires TLS (`rediss://`) by default.
Plaintext requires explicit `allowInsecureTransport = true`, normally only in an
isolated test environment. It reuses the bounded authenticated
[Redis transport](CACHE.md#shared-redis-cache): no URL query/fragment options or
verification bypass, bounded pool/dial/read/write behavior and no implicit retry.
Names and prefixes are public application identifiers; do not put secrets in them.
Prefixes are 1–128 ASCII letters/digits/underscore/dot/colon/hyphen, starting with
a letter. Lease names use the same bound without colon. Namespaces are framed
under a private versioned lease prefix, separate from cache and quota keys.

The server must use `maxmemory-policy=noeviction`, and the client needs permission
for CONFIG GET as well as the lease commands. `configure(context)` is an optional
readiness check; acquisition and every renewal also check policy. No schema or
server configuration is installed. Corrupt records, missing expiry and invalid
responses are errors, not healthy busy observations.

`defaultRedisLeaseRunOptions()` selects a 30-second lease and a 15-minute callback
timeout. Lease durations must be whole milliseconds from 1 second through 1 hour;
callback timeout accepts 1ms–24h. Renewal occurs every lease/3. Network operations
have a budget of at most lease/6 or 3 seconds, whichever is smaller. Callback
maximum duration starts after acquisition; bounded cleanup is separate.

## Ownership and cancellation

Acquisition uses an atomic expiring owner record. Renewal and release compare the
cryptographically random owner token before changing the key. Renewal replaces
the duration without adding time and never shortens a longer observed TTL. An
old owner cannot delete a newer owner's record. A conservative local deadline
starts before each acquisition/renewal request; an independent guard cancels work
at that deadline even while Redis I/O is blocked. Uncertain acquisition never
executes work and attempts conditional cleanup using its own token.

Caller cancellation, callback timeout, observed ownership loss, renewal failure
or store close cancel accepted work. The library waits for both the callback and
renewal routine before conditional release. A callback must cooperate with its
context; the library cannot forcibly stop arbitrary code. Callback panic
propagates after cleanup attempts and release; cleanup failure can leave a key
until expiry. Work failure and independent renewal/release failure remain errors.
Normal caller cancellation is preserved as the original caller error when no
independent failure remains. Use `errors.Is(err, redisLeaseLost())` to inspect
observed ownership loss.

The store owns its connection pool. `close()` cancels accepted work and closes
that pool, so cleanup can itself fail and leave the key for expiry. For orderly
shutdown, cancel the caller context, wait for `run` to return, then close the
store. Never delete its keys manually to speed up takeover.

## Coordination limits

This is a **single-authority lease**, with no quorum protocol or monotonic
fencing token. It is suitable for coordinating cooperative workers under the
stated Redis/clock/ownership assumptions. It does not establish exactly-once
business execution or prevent a paused/uncooperative old process from performing
side effects after expiry. Redis restart, key mutation or asynchronous failover
can remove a key early. Protect irreversible operations with application-level
idempotency or a resource-enforced fencing/version check, and assess the
[Redis authority/failover assumptions](https://redis.io/docs/latest/develop/clients/patterns/distributed-locks/)
for the deployment. The implementation uses the expiring conditional ownership
pattern documented for [SET](https://redis.io/docs/latest/commands/set/); random
ownership tokens serve conditional release, not fencing.

For cron use, this coordinates which process runs a scheduler loop; it does not
persist calendar occurrences, replay missed schedules or deduplicate individual
runs across a handoff. [Cron](CRON.md) and [interval scheduling](SCHEDULER.md) retain
their in-process behavior.

See [the executable contracts](examples/redis-lease/README.md) for real server,
TLS, concurrent process, crash and native race validation.

## Generated scheduler workers

Generate an optional leased worker for either scheduler backend:

```sh
kranbelk make scheduler --backend interval --lease redis --force
kranbelk make scheduler --backend cron --timezone Asia/Tokyo --lease redis --force
```

Choose one command; `--force` replaces an existing entrypoint. The generator does
not install dependencies or edit manifests. Add the optional `redis-lease`
package (and `cron` when selected) explicitly and set the application's
`go-version` to at least `1.26.0`, as required by the shared Redis client.
Existing generation without `--lease` remains unchanged.

Configure these environment variables for `schedule:work`:

| Variable | Contract |
| --- | --- |
| `KRANBELK_SCHEDULER_REDIS_URL` | Required authenticated Redis endpoint; TLS is the default |
| `KRANBELK_SCHEDULER_LEASE_PREFIX` | Required bounded application namespace |
| `KRANBELK_SCHEDULER_LEASE_NAME` | Required bounded worker name, shared by cooperating replicas |
| `KRANBELK_SCHEDULER_LEASE_DURATION` | Optional whole-millisecond duration, 1s–1h; default 30s |
| `KRANBELK_SCHEDULER_LEASE_TIMEOUT` | Optional maximum owned execution time, 1ms–24h; generated worker default 24h |
| `KRANBELK_SCHEDULER_REDIS_ALLOW_INSECURE` | Empty/0 requires TLS; explicit 1 enables plaintext for isolated testing |

The generated worker uses a 24-hour maximum instead of the library's 15-minute
default. Reaching that limit returns an error; a process supervisor/application
owns restart policy. Invalid modes, names, durations and transport settings are
rejected before task registration in work mode. URL/prefix validation is also
performed before registration; URL credentials are not included in diagnostics.

`schedule:work` attempts acquisition and waits one second between healthy busy
observations. Standby cancellation exits normally without changing another
owner's key. After acquisition, it constructs a fresh scheduler, calls the
generated `configureScheduler` hook, then runs the scheduler inside the lease.
Renewal/ownership failure, configuration failure and independent callback failure
are errors and do not automatically retry. Cooperative shutdown releases the
owned key; forced CLI termination relies on expiry.

`schedule:work --once` attempts acquisition once and succeeds without registering
or invoking tasks when busy. If acquired, it performs one local `runDue` sweep;
this does not create durable per-occurrence deduplication across invocations.
`schedule:list` validates its mode and calls the registration hook for metadata
without creating a Redis client or reading lease configuration. Keep registration
free of business side effects because listing invokes that hook too.

The generated worker retains the single-authority/cooperative assumptions above.
Run `sh scripts/test_redis_cache_server.sh all scheduler` to verify both generated
backends against disposable authenticated plaintext/TLS servers, certificate
rejection, native executable race checks and standard CLI workflows.
The [generated worker tests](tests/scheduler_lease_cli/README.md) describe the
instrumentation and source/manifest protection checks.
