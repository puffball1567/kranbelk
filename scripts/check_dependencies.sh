#!/bin/sh
set -eu
if [ "${1:-}" = --help ]; then
  printf 'usage: sh scripts/check_dependencies.sh\nBuild and scan the CLI, API/HTML/SQLite presets, notes, SQL/Redis cache and leases, cron scheduler, quota/account examples, generated account-notice/portable-outbox/cron workers and GORM source.\n'
  exit 0
fi
if [ "$#" -ne 0 ]; then printf 'unexpected dependency-check arguments\n' >&2; exit 2; fi
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
CGO_ENABLED=0
export PATH CGO_ENABLED
mkdir -p "$work_dir/framework/cli" "$work_dir/framework/cmd/kranbelk" "$work_dir/bin" "$work_dir/gorm"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$work_dir/framework/"
cp "$project_dir/cli/"*.km "$work_dir/framework/cli/"
cp "$project_dir/cmd/kranbelk/"*.km "$work_dir/framework/cmd/kranbelk/"
cp "$project_dir/adapters/gorm/adapter.go" "$project_dir/adapters/gorm/connection.go" "$project_dir/adapters/gorm/execution.go" "$project_dir/adapters/gorm/go.mod" "$project_dir/adapters/gorm/go.sum" "$project_dir/LICENSE" "$work_dir/gorm/"
for adapter in redis-lease cron sql-session sql-cache sql-outbox sql-rate-limit sql-account redis-client redis-cache redis-rate-limit; do
  mkdir -p "$work_dir/framework/adapters/$adapter"
  cp "$project_dir/adapters/$adapter/index.km" "$project_dir/adapters/$adapter/go.mod" "$project_dir/adapters/$adapter/kinmokusei.toml" "$project_dir/LICENSE" "$work_dir/framework/adapters/$adapter/"
done
cd "$work_dir/framework"
"$keika_command" deps lock
"$keika_command" build -o "$work_dir/bin/kranbelk" cmd/kranbelk/main.km
for preset in api html sqlite; do
  if [ "$preset" = sqlite ]; then
    "$work_dir/bin/kranbelk" new "$work_dir/$preset" --module "example.com/security-$preset" --database sqlite
  else
    "$work_dir/bin/kranbelk" new "$work_dir/$preset" --module "example.com/security-$preset" --preset "$preset"
  fi
  cat >>"$work_dir/$preset/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../framework"
TOML
  if [ "$preset" = sqlite ]; then
    mkdir -p "$work_dir/$preset/adapter"
    cp "$work_dir/gorm/"* "$work_dir/$preset/adapter/"
    cat >>"$work_dir/$preset/kinmokusei.toml" <<'TOML'
[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
  fi
  cd "$work_dir/$preset"
  if [ "$preset" = sqlite ]; then
    "$keika_command" deps add --offline --replace ../framework/adapters/sql-account github.com/puffball1567/kranbelk/adapters/sql-account@v0.1.0
    "$work_dir/bin/kranbelk" make account-notices --backend sqlite
  fi
  "$keika_command" deps lock
  "$keika_command" build -o "$work_dir/bin/$preset" app/main.km
  if [ "$preset" = api ]; then
    "$keika_command" deps add --offline --replace ../framework/adapters/cron github.com/puffball1567/kranbelk/adapters/cron@v0.1.0
    "$work_dir/bin/kranbelk" make scheduler --backend cron --timezone UTC --force
    "$keika_command" deps lock
    "$keika_command" build -o "$work_dir/bin/cron-worker" app/scheduler.km
    sed 's/go-version = "1.25"/go-version = "1.26.0"/' kinmokusei.toml > "$work_dir/lease-manifest"
    mv "$work_dir/lease-manifest" kinmokusei.toml
    "$keika_command" deps add --offline --replace ../framework/adapters/redis-client github.com/puffball1567/kranbelk/adapters/redis-client@v0.1.0
    "$keika_command" deps add --offline --replace ../framework/adapters/redis-lease github.com/puffball1567/kranbelk/adapters/redis-lease@v0.1.0
    "$work_dir/bin/kranbelk" make scheduler --backend interval --lease redis --force
    "$keika_command" deps lock
    "$keika_command" build -o "$work_dir/bin/lease-worker" app/scheduler.km
  fi
  if [ "$preset" = sqlite ]; then
    "$keika_command" build -o "$work_dir/bin/account-notices" app/account_notices.km
    "$keika_command" deps add --offline --replace ../framework/adapters/sql-outbox github.com/puffball1567/kranbelk/adapters/sql-outbox@v0.1.0
    "$work_dir/bin/kranbelk" make outbox --backend sqlite --force
    "$keika_command" deps lock
    "$keika_command" build -o "$work_dir/bin/portable-outbox" app/outbox.km
  fi
done
for example in redis-lease cron notes sql-cache sql-outbox sql-rate-limit sql-account redis-cache redis-rate-limit; do
  # Keep executable examples outside the library source root. Otherwise their
  # native driver imports would be attributed to the core package by the compiler.
  mkdir -p "$work_dir/$example"
  cp "$project_dir/examples/$example/main.km.in" "$work_dir/$example/main.km"
  cp "$project_dir/examples/$example/go.mod" "$project_dir/LICENSE" "$work_dir/$example/"
  sed -e 's@= "../.."@= "../framework"@' -e 's@= "../../"@= "../framework"@' -e 's@= "../../adapters/@= "../framework/adapters/@' "$project_dir/examples/$example/kinmokusei.toml" >"$work_dir/$example/kinmokusei.toml"
  cd "$work_dir/$example"
  "$keika_command" deps lock
  "$keika_command" build -o "$work_dir/bin/$example" main.km
done

failed=0
if sh "$project_dir/scripts/check_go_vulnerabilities.sh" binary "$work_dir/bin/kranbelk" "$work_dir/bin/api" "$work_dir/bin/html" "$work_dir/bin/sqlite" "$work_dir/bin/notes" "$work_dir/bin/sql-cache" "$work_dir/bin/sql-outbox" "$work_dir/bin/redis-cache" "$work_dir/bin/redis-rate-limit" "$work_dir/bin/sql-rate-limit" "$work_dir/bin/sql-account" "$work_dir/bin/account-notices" "$work_dir/bin/portable-outbox" "$work_dir/bin/cron" "$work_dir/bin/cron-worker" "$work_dir/bin/redis-lease" "$work_dir/bin/lease-worker"; then :; else failed=1; fi
if sh "$project_dir/scripts/check_go_vulnerabilities.sh" source "$work_dir/gorm"; then :; else failed=1; fi
if [ "$failed" -ne 0 ]; then exit 1; fi
printf 'Kranbelk dependency checks passed\n'
