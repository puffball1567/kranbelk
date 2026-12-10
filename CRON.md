# Calendar scheduling

The optional `adapters/cron` package provides `CronTaskScheduler` for five-field
calendar expressions. The core `TaskScheduler` remains the fixed-interval option.
Both accept the existing `ScheduledTaskCallback`, including generated task
classes' `handle` methods. Importing the optional package adds the pinned
`github.com/robfig/cron/v3` parser; the core package has no new dependency.

```kinmokusei
import { createCronTaskScheduler } from "github.com/puffball1567/kranbelk/adapters/cron";

const scheduler = createCronTaskScheduler("Asia/Tokyo")?;
scheduler.cron("reports.weekday", "0 9 * * MON-FRI", reports.handle)?;
scheduler.run(workerContext)?;
```

Install the optional package using the same dependency/version selection as the
framework. Set up registrations before starting the worker and close the owned
scheduler during shutdown. The package does not install a provider or start a
background worker on import.

## Expressions and time zones

Expressions have `minute hour day-of-month month day-of-week` fields. Lists,
ranges, positive steps and three-letter month/weekday names follow the pinned
[parser specification](https://pkg.go.dev/github.com/robfig/cron/v3@v3.0.1).
Sunday is `0`; weekdays run through `6`. When both day-of-month and day-of-week
are restricted, either matching condition can make the day eligible. Seconds,
`@` descriptors and inline `TZ=` / `CRON_TZ=` overrides are rejected. Expressions
are limited to 256 printable ASCII bytes and normalized to single spaces.
Unreachable calendars such as February 30 are rejected when no occurrence is
found within the parser's five-year search horizon.

The factory requires an explicit IANA zone or `UTC`. `Local`, path-like input,
invalid/unknown zones and names over 128 bytes fail without falling back to the
host's local zone. Named zones must be available in the deployment's Go/OS time
zone database. All registrations in one scheduler share its configured zone.
Metadata retains that zone and the next instant.

The pinned [calendar calculation](https://github.com/robfig/cron/blob/v3.0.1/spec.go)
uses real occurrences in that zone. A wall-clock time absent in a spring DST gap
is skipped. A repeated local time during a fall overlap can run at both real
instants. The tests cover both New York transitions, Tokyo daily scheduling,
leap-day scheduling and day-of-month/day-of-week matching. Use `UTC` when the
application needs scheduling independent of local DST changes.

## Execution and inspection

`runDue(context)` samples the configured clock once, invokes due callbacks in
registration order and returns the number that completed successfully. A missed
span is coalesced into one invocation per due task; the next occurrence is
calculated after the sampled current time. Concurrent sweeps skip a task already
running. The next occurrence advances before a callback runs, so a failure is
not retried in the same occurrence. A failure stops the sweep before later tasks;
a later sweep can still run those tasks. Cancellation is checked between tasks.
A manual sweep keeps its caller-owned context; close prevents later callbacks,
while cancellation of an already executing manual callback remains caller-owned.

`snapshot()` returns independent `CronTaskSchedule` values with `name`,
`expression`, `timezone`, `nextRun` and `running`. It does not invoke callbacks or
read the clock, freeze registration or move an occurrence. It is safe to inspect
from a callback and concurrently with a sweep. Captured callbacks/services stay
private; snapshots remain available after close.

`run(context)` owns one continuous loop per instance and waits until the next
occurrence, rechecking the clock at least once per minute. Registration freezes
when execution starts. Caller cancellation cancels an active callback's context
and returns the caller error. `close()` is idempotent, stops the loop and cancels
a callback owned by that loop, and can be called inside that callback. The loop waits for
the callback to return; an independent callback failure is retained when close
happens at the same time. A callback panic propagates to the caller while cleanup clears
running/loop state. Callbacks must cooperate with cancellation.

Task names are limited to 128 ASCII characters, start with a letter and otherwise
use letters, digits, underscore, dot or hyphen. There are at most 10000 tasks per
instance. Invalid names, nil callbacks and duplicate registrations fail before
consuming a name. `useClock(clock)` must precede registration; clock values must
have years 1970–9994. Use the core `FakeClock` and explicit `runDue` calls for
repeatable tests. Custom clocks must be concurrency-safe, return promptly and
not panic or reenter the scheduler while it samples them. Advancing a fake clock
does not itself wake real timers.

The scheduler is process-local. Run one designated process or use an
application-owned leader lock across replicas. It provides no persistent history
or replay after a worker crash. This contract is separate from durable queue
redelivery and destination idempotency.

## Application entrypoint

Add the optional cron package as an explicit application dependency at the
matching framework version, then generate its entrypoint:

```sh
kranbelk make scheduler --backend cron --timezone Asia/Tokyo
```

The command writes `app/scheduler.km`. Existing projects normally already have
an interval entrypoint; generation refuses to overwrite it. Preserve existing
registrations before explicitly adding `--force`. The generator does not modify
the dependency manifest or install a package. Interval generation is also
available with `make scheduler --backend interval`; that backend rejects a
`--timezone` option rather than ignoring it. Cron requires an explicit valid zone
and rejects `Local`, malformed names and zones unavailable on the generating
host before writing. The worker validates zone availability again at startup.

Implement the generated `configureScheduler(scheduler)` hook to register tasks:

```kinmokusei
export function configureScheduler(scheduler: CronTaskScheduler): Result<void> {
  const reports = new ReportsTask();
  scheduler.cron("reports.weekday", "0 9 * * MON-FRI", reports.handle)?;
  return ok();
}
```

Task classes from `make task` have the required callback signature. Their default
handler returns an implementation error until application code is supplied.
The generated hook is the startup registration point; keep business work inside
the registered callbacks.

Use the standard commands to inspect and run this entrypoint:

```sh
kranbelk schedule:list
kranbelk schedule:work --once
kranbelk schedule:work --shutdown-grace 10s
```

Cron listing emits one JSON array, including `[]` when no tasks are registered.
Each row contains name, expression, timezone, a UTC RFC3339Nano nextRun and running.
Rows keep registration order; listing does not run due callbacks, read the clock
again or advance an occurrence. Configuration code still runs. Interval listing
keeps its existing interval-based schema. The common `schedulerControlVersion`
marker identifies list-mode support; cron rows describe calendar expressions
instead of interval durations. An empty registry can be listed, but work/once
requires task registration. Once executes one due sweep, not a wait until the
next future calendar occurrence.

The CLI overrides inherited action/once flags for each operation. A directly run
cron entrypoint rejects unknown action/once values and list+once combinations
before constructing/configuring the scheduler. Work uses the existing signal,
shutdown-grace and second-signal forced-stop behavior. Ordinary caller
cancellation is a normal CLI stop; unrelated callback failure remains an error.
Custom application entrypoints can still own their scheduler and listing branch.

See [the executable contracts](examples/cron/README.md) for API validation and
[scheduler CLI tests](scripts/test_cron_cli.sh) for generated workflows.
Fixed-interval scheduling is documented in [SCHEDULER.md](SCHEDULER.md).

## Coordinating worker instances

The optional [RedisLeaseStore](REDIS_LEASES.md) can wrap a cron worker's `run`
callback so cooperating processes do not all start a continuous loop while a
healthy shared lease is owned. This is single-authority lease coordination, not
per-occurrence persistence or exactly-once execution; the lease contract explains
failure/fencing assumptions. Keep list-only inspection outside that lease, and
create a fresh scheduler inside work when retrying after a canceled owner.
`make scheduler --backend cron --timezone Asia/Tokyo --lease redis` generates the
lease wrapper and keeps `schedule:list` independent of Redis. See the
[generated worker contract](REDIS_LEASES.md#generated-scheduler-workers) for
explicit dependencies, environment, standby and one-shot behavior.
