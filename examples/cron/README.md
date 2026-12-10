# Optional cron scheduler contracts

`main.km.in` exercises the public Kinmokusei API with the core fake clock. The
isolated fixture validates bounded five-field expressions and explicit zones,
null/duplicate/closed registration, snapshot isolation and callback inspection,
coalesced sweeps, ordinary failure and invalid clock behavior. Calendar checks
cover Tokyo, New York's spring gap and repeated fall time, leap day and the
standard day-of-month/day-of-week alternative rule.

```sh
sh scripts/test_cron.sh
KRANBELK_RACE=1 sh scripts/test_cron.sh
KEIKA=/path/to/minimum-keika KRANBELK_RACE=1 sh scripts/test_cron.sh
```

The race mode instruments the executable itself. Additional native tests check
panic cleanup, independent callback failure during close, sixteen concurrent
sweeps with a blocked callback, single-loop enforcement, registry/clock bounds,
real timer wakeup and idle/active cancellation.
The fixture runs only its synthetic callbacks and contacts no external service.
See [the API contract](../../CRON.md). The scheduler is opt-in and process-local.

`scripts/test_cron_cli.sh` verifies interval/cron generation, overwrite and
manifest protection, due metadata without callback execution, once success and
failure, generated task registration, preflight mode refusal and idle/active/
failed/forced signal shutdown. Its Go runner supports `KRANBELK_RACE=1`.
