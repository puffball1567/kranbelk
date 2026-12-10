#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
executable_suffix=$(go env GOEXE)
cd "$project_dir"
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk$executable_suffix}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library/adapters/sql-account" "$test_dir/library/adapters/sql-outbox" "$test_dir/checks"
cp LICENSE kranbelk.km go.mod kinmokusei.toml kinmokusei.lock "$test_dir/library/"
cp LICENSE adapters/sql-account/index.km adapters/sql-account/go.mod adapters/sql-account/kinmokusei.toml "$test_dir/library/adapters/sql-account/"
"$cli" new "$test_dir/app" --module example.com/outbox-cli --database sqlite
mkdir -p "$test_dir/app/adapter"
cp LICENSE adapters/gorm/adapter.go adapters/gorm/execution.go adapters/gorm/connection.go adapters/gorm/go.mod adapters/gorm/go.sum "$test_dir/app/adapter/"
cp tests/outbox_cli/producer.km "$test_dir/app/tests/outbox_producer.km"
cp tests/outbox_cli/sql_producer.km "$test_dir/app/tests/sql_outbox_producer.km"
cp LICENSE adapters/sql-outbox/index.km adapters/sql-outbox/go.mod adapters/sql-outbox/kinmokusei.toml "$test_dir/library/adapters/sql-outbox/"
cp tests/outbox_cli/account_producer.km "$test_dir/app/tests/account_producer.km"
cp "$test_dir/app/app/outbox.km" "$test_dir/template.km"
cat >> "$test_dir/app/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
cd "$test_dir/app"
"$keika_command" deps add --offline --replace ../library/adapters/sql-account github.com/puffball1567/kranbelk/adapters/sql-account@v0.1.0
"$keika_command" deps add --offline --replace ../library/adapters/sql-outbox github.com/puffball1567/kranbelk/adapters/sql-outbox@v0.1.0
"$cli" make account-notices --backend sqlite
cp app/account_notices.km "$test_dir/account-template.km"
"$keika_command" deps lock
"$keika_command" check app/outbox.km
"$keika_command" build -o "$test_dir/producer$executable_suffix" tests/outbox_producer.km
"$keika_command" check app/account_notices.km
"$keika_command" build -o "$test_dir/account-producer$executable_suffix" tests/account_producer.km
"$cli" make outbox --backend sqlite --force
cp app/outbox.km "$test_dir/sql-template.km"
"$keika_command" check app/outbox.km
"$keika_command" build -o "$test_dir/sql-producer$executable_suffix" tests/sql_outbox_producer.km
cp "$test_dir/template.km" app/outbox.km
cp "$project_dir/tests/outbox_cli/"*_test.go "$test_dir/checks/"
. "$project_dir/scripts/compiler_cache.sh"
install_test_compiler_cache

cd "$test_dir/checks"
go mod init example.com/outbox-cli-checks >/dev/null
go mod edit -go=1.25 -require=modernc.org/sqlite@v1.41.0
go mod tidy
# Keep the per-run timeout as the integration suite grows. All groups use
# the same immutable dependency fixture and compiler cache. Refuse unclassified
# tests rather than silently omitting a future suite from the selected groups.
test_names=$(go test -list . ./... | sed -n '/^Test/p; /^Example/p; /^Fuzz/p')
if [ -z "$test_names" ]; then printf 'outbox CLI test inventory is empty\n' >&2; exit 1; fi
for name in $test_names; do
  case "$name" in
    TestAccountNotice*|TestOutbox*|TestDrain*|TestHeartbeat*|TestPortable*) ;;
    *) printf 'unclassified outbox CLI test: %s\n' "$name" >&2; exit 1 ;;
  esac
done
export KEIKA="$test_dir/cached-keika.exe" KRANBELK_CLI_BINARY="$cli"
export KRANBELK_SQL_OUTBOX_TEMPLATE="$test_dir/sql-template.km" KRANBELK_SQL_OUTBOX_PRODUCER="$test_dir/sql-producer$executable_suffix"
export KRANBELK_OUTBOX_APP="$test_dir/app" KRANBELK_OUTBOX_TEMPLATE="$test_dir/template.km" KRANBELK_OUTBOX_PRODUCER="$test_dir/producer$executable_suffix"
export KRANBELK_ACCOUNT_NOTICE_TEMPLATE="$test_dir/account-template.km" KRANBELK_ACCOUNT_NOTICE_PRODUCER="$test_dir/account-producer$executable_suffix"
for group in '^TestAccountNotice' '^TestOutbox' '^Test(Drain|Heartbeat|Portable)'; do
  go test -v -run "$group" -timeout 8m ./...
  if [ "${KRANBELK_RACE:-0}" = "1" ]; then
    go test -race -run "$group" -timeout 8m ./...
  fi
done
