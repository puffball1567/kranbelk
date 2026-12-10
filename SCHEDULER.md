# Interval scheduling

`TaskScheduler` registers named callbacks with `every(name, interval, handler)`.
Registration and `useClock` belong in application startup. Names follow the
named-route format. Intervals must be positive and no longer than 24 hours.
The first execution is due one full interval after registration.

`useClock` requires a `TimeSource` (`() => time.Time`), and `every` requires a
`ScheduledTaskCallback`. Passing `null` (Go `nil`) returns the existing Result
error. Name and interval validation retain precedence over the missing callback
check. Invalid registration does not sample the clock, reserve the name or
execute a task; a later valid registration under that name can succeed.

```km
const scheduler = createTaskScheduler();
defer scheduler.close();
scheduler.every("reports.hourly", time.Hour,
  (context: contextpkg.Context): Result<void> => {
    return enqueueJob(queue, context, new Job("reports.generate", "hourly"));
  })?;
scheduler.run(workerContext)?;
```

`run(context)` runs one scheduling loop until the context is canceled, a task
fails, or `close()` requests a graceful stop. A second loop on the same
instance is rejected. `close()` wakes a sleeping loop and cancels the context
passed to an active callback; the callback must honor that context for prompt
shutdown. Caller cancellation returns its context error. A callback failure
stops the loop and returns the callback error. Closing during a callback does
not hide an unrelated callback failure.

`runDue(context)` is available for an application-owned trigger and for tests.
It checks each registered task once using one clock reading and returns the
number of successful callbacks. Tasks run in registration order. A task whose
interval elapsed while it was busy does not overlap with itself; missed ticks
are coalesced into one later execution. A failed callback is not retried in the
same interval. Registration closes after the first `runDue` or `run` call.

For deterministic tests, create a `FakeClock`, install `clock.now` before
registering tasks, call `clock.advance(duration)`, then call `runDue`. The fake
clock is safe to advance concurrently. The continuous `run` loop uses real
timers, so advancing a fake clock alone does not wake it. Run
`keika run examples/scheduler/main.km` for an executable queue integration.

The [feature testing example](examples/testing/main.km) combines the fake clock
with HTTP, queue, mail, and notification assertions. See [testing helpers](TESTING.md)
for exact matching counts without sleeping or contacting external services.

The scheduler is process-local. It does not persist schedules or coordinate
multiple application instances. Run one designated scheduler process, or add
an external leader lock before running the same schedule on several instances.
For five-field calendar expressions and explicit time zones, use the optional
[CronTaskScheduler](CRON.md). Durable scheduling remains future work.

## Inspecting registered schedules

`scheduler.snapshot()` returns independent `TaskSchedule` values in registration
order, with `name`, `interval`, `nextRun` and `running`. It does not call the
clock or any task, start a sweep, freeze registration or change a due time.
You can inspect from inside a callback and concurrently with registration or
execution. Modifying the returned slice or rows does not change the scheduler.
After `close()`, the last metadata remains available; previously returned values
are not revoked. Callbacks and captured services are never included.

For generated applications, use:

```sh
kranbelk schedule:list
kranbelk schedule:list --shutdown-grace 10s
```

This builds and runs `app/scheduler.km` in listing mode and prints one JSON array
to stdout, including `[]` for an empty registry. Each entry contains a task name,
a duration string such as `1h0m0s`, a UTC `nextRun` formatted with RFC3339Nano,
and a boolean `running` flag. Entries keep registration order. Task callbacks
are not run, including callbacks whose due times have passed, and listing does
not require tasks to be implemented yet.

This is a newly configured scheduler in the CLI process. It does not inspect a
separate running scheduler or provide persistent job history. Application
initialization and registration code still execute; keep business work inside
callbacks and keep stdout free of unrelated output when consuming the JSON.
Normally `running` is false and `nextRun` is relative to this process's startup.

The CLI overrides inherited `KRANBELK_SCHEDULER_ACTION` and
`KRANBELK_SCHEDULER_ONCE`: list uses `list`/`0`, while `schedule:work` uses `work`
and its explicit `--once` choice. Before building a listing entrypoint, the CLI
requires `export const schedulerControlVersion = 1;`. Older entrypoints must
adopt the current generated listing branch and marker while preserving their
own registrations; adding the marker alone does not implement listing. This
compatibility check prevents an old work-only entrypoint from accidentally
running tasks when asked for a list. Custom application code still owns how
it handles listing mode. The command uses the existing build/signal/shutdown
handling and returns configuration, compilation and serialization failures.

## Scheduler command

Create a task class inside a generated application:

```sh
kranbelk make task Reports/Generate
```

This writes `app/tasks/reports/generate_task.km` with a `GenerateTask` class
and `handle(context): Result<void>`. Namespaces and optional `Task` suffixes
follow the other generators: `Reports/GenerateTask` selects the same file.
Invalid names are rejected; existing files require explicit `--force` to replace.
The generated handler checks cancellation/deadline first, then returns an
unimplemented error. Replace that error with your task's work before enabling it.
Registration, interval and task name remain explicit application choices.

Import the task in `app/scheduler.km` and register its method before starting:

```km
import { GenerateTask } from "./tasks/reports/generate_task";
import go time from "time";

// Inside runScheduler, after creating the scheduler:
const task = new GenerateTask();
scheduler.every("reports.generate", time.Hour, task.handle)?;
```

Pass the callback's context to database, queue and external operations, and
return their failures. The scheduler does not automatically retry a failed
callback; durable jobs belong in a configured queue or Outbox. Task classes
can receive application services through their constructors. They are not
automatically discovered, instantiated or assigned a schedule.

New API and React projects include `app/scheduler.km`. Register tasks with
`scheduler.every(...)` in its `runScheduler` function before starting it:

```km
import go time from "time";
// After creating the scheduler:
scheduler.every("reports.hourly", time.Hour,
  (context: contextpkg.Context): Result<void> => {
    return generateReport(context);
  })?;
```

```sh
kranbelk schedule:work
kranbelk schedule:work --once --shutdown-grace 10s
```

The command builds and runs that entrypoint using the same temporary executable,
error propagation, signal forwarding, and shutdown grace as
[`queue:work`](QUEUE.md#worker-command). The generated template deliberately
starts without tasks; register at least one, otherwise it returns an error.
The CLI sets `KRANBELK_SCHEDULER_ONCE=1` with `--once`, otherwise `0`, overriding
an inherited value. Custom entrypoints must honor that variable themselves.

Continuous mode runs the existing scheduling loop. One-shot mode calls
`runDue` once and returns, without waiting or forcing tasks to become due.
Newly registered interval tasks are first due after one full interval, so a
fresh process's immediate sweep usually runs zero callbacks. Repeated external
invocations do not preserve elapsed intervals; use continuous mode for these
process-local schedules. Tests can install a fake clock before registration
and advance it before the one-shot sweep.

Use one designated scheduler process. Separate CLI processes have independent
registries and no shared duplicate suppression. A scheduler that enqueues jobs
for a separate worker needs an explicitly configured shared backend; the
default memory queue cannot bridge them. Cron, leader locking, and durable
queue delivery remain separate roadmap items.

## Generating scheduler entrypoints

`make scheduler --backend interval` creates the standard interval entrypoint.
`make scheduler --backend cron --timezone Asia/Tokyo` creates an optional
calendar entrypoint for the [cron adapter](CRON.md#application-entrypoint).
Both protect existing `app/scheduler.km` by default and accept explicit `--force`.
The generator validates options before writing and leaves application dependency
selection and existing registrations under application ownership. Cron metadata
uses expression/timezone fields; the interval listing schema is unchanged.

## Shared lease coordination

[RedisLeaseStore](REDIS_LEASES.md) provides optional single-authority lease
coordination around the scheduler's `run` callback. It renews while healthy and
cancels work on observed ownership/renewal failure. It does not change local
schedule semantics or supply durable per-occurrence deduplication; applications
must account for the documented cooperative/failover/fencing limits.
`make scheduler --backend interval --lease redis` generates that integration,
including standby waiting and a registration hook. Its required environment,
one-shot busy behavior and maximum runtime are in the
[generated worker contract](REDIS_LEASES.md#generated-scheduler-workers).
