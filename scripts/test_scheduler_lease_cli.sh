#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in ''|check|refuse) ;; *) printf 'usage: sh scripts/test_scheduler_lease_cli.sh [check|refuse]\n' >&2; exit 2 ;; esac
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
cli=${KRANBELK_CLI_BINARY:-"$work_dir/kranbelk"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  (cd "$project_dir" && "$keika_command" deps lock && "$keika_command" build -o "$cli" cmd/kranbelk/main.km)
fi
mkdir -p "$work_dir/library" "$work_dir/redis-client" "$work_dir/redis-lease" "$work_dir/cron" "$work_dir/bin"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$work_dir/library/"
for adapter in redis-client redis-lease cron; do
  cp "$project_dir/adapters/$adapter/index.km" "$project_dir/adapters/$adapter/go.mod" "$project_dir/LICENSE" "$work_dir/$adapter/"
  sed 's@= "../.."@= "../library"@' "$project_dir/adapters/$adapter/kinmokusei.toml" > "$work_dir/$adapter/kinmokusei.toml"
done
"$cli" new "$work_dir/app" --module example.com/scheduler-lease-cli
cd "$work_dir/app"
sed 's/go-version = "1.25"/go-version = "1.26.0"/' kinmokusei.toml > "$work_dir/manifest"
mv "$work_dir/manifest" kinmokusei.toml
printf 'module example.com/scheduler-lease-cli\n\ngo 1.26.0\n' > go.mod
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --replace ../library github.com/puffball1567/kranbelk@v0.1.0
for adapter in redis-client redis-lease cron; do "$keika_command" deps add --replace "../$adapter" "github.com/puffball1567/kranbelk/adapters/$adapter@v0.1.0"; done
"$keika_command" deps lock
test_dir=$work_dir
. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache
for backend in interval cron; do
  if [ "$backend" = cron ]; then
    "$cli" make scheduler --backend cron --timezone UTC --lease redis --force
    kind=CronTaskScheduler
    register='scheduler.cron("fixture", "* * * * *", work)?;'
    advance='clock.advance(time.Minute)?;'
  else
    "$cli" make scheduler --backend interval --lease redis --force
    kind=TaskScheduler
    register='scheduler.every("fixture", time.Second, work)?;'
    advance='clock.advance(time.Second)?;'
  fi
  cp app/scheduler.km "$work_dir/generated-$backend.km"
  sed '/\/\/ Register scheduler\./a\  registerFixture(scheduler)?;' "$work_dir/generated-$backend.km" > app/scheduler.km
  sed -e "s@__SCHEDULER_TYPE__@$kind@g" -e "s@__REGISTER_TASK__@$register@g" -e "s@__ADVANCE_CLOCK__@$advance@g" "$project_dir/tests/scheduler_lease_cli/fixture.km.in" >> app/scheduler.km
  "$keika_command" check app/scheduler.km
  if [ "${1:-}" = check ]; then continue; fi
  : "${KRANBELK_REDIS_URL:?set KRANBELK_REDIS_URL to a disposable Redis server}"
  "$keika_command" build -o "$work_dir/bin/$backend" app/scheduler.km
  if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go build -race -buildvcs=false -o "$work_dir/bin/$backend" .); fi
  KRANBELK_SCHEDULER_REDIS_URL=$KRANBELK_REDIS_URL
  KRANBELK_SCHEDULER_REDIS_ALLOW_INSECURE=${KRANBELK_REDIS_ALLOW_INSECURE:-0}
  KRANBELK_SCHEDULER_LEASE_PREFIX="kranbelk-scheduler-${work_dir##*/}-$backend"
  KRANBELK_SCHEDULER_LEASE_NAME=main
  KRANBELK_SCHEDULER_LEASE_DURATION=1s
  # Leave room for a TLS handshake under the race detector.
  case "$KRANBELK_REDIS_URL" in
    rediss://*) KRANBELK_SCHEDULER_LEASE_DURATION=3s ;;
  esac
  KRANBELK_SCHEDULER_LEASE_TIMEOUT=10s
  KRANBELK_SCHEDULER_TEST_BINARY="$work_dir/bin/$backend"
  KRANBELK_SCHEDULER_TEST_CLI=$cli
  export KRANBELK_SCHEDULER_REDIS_URL KRANBELK_SCHEDULER_REDIS_ALLOW_INSECURE KRANBELK_SCHEDULER_LEASE_PREFIX KRANBELK_SCHEDULER_LEASE_NAME KRANBELK_SCHEDULER_LEASE_DURATION KRANBELK_SCHEDULER_LEASE_TIMEOUT KRANBELK_SCHEDULER_TEST_BINARY KRANBELK_SCHEDULER_TEST_CLI
  if [ "${1:-}" = refuse ]; then
    if KRANBELK_SCHEDULER_ACTION=work KRANBELK_SCHEDULER_ONCE=1 "$work_dir/bin/$backend" >"$work_dir/refusal" 2>&1; then printf 'scheduler accepted invalid Redis TLS\n' >&2; exit 1; fi
    grep -i "${KRANBELK_REDIS_EXPECT_ERROR:-certificate}" "$work_dir/refusal" >/dev/null
    printf '%s scheduler Redis TLS refusal ok\n' "$backend"
    continue
  fi
  cp "$project_dir/tests/scheduler_lease_cli/"*_test.go .kinmokusei/gen/
  (cd .kinmokusei/gen && go test -v -timeout 3m ./...)
  if [ "${KRANBELK_RACE:-0}" = 1 ]; then (cd .kinmokusei/gen && CGO_ENABLED=1 go test -v -race -timeout 3m ./...); fi
done
