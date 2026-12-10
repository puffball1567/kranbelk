#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
backend=${1:-sqlite}
mode=${2:-test}
case "$backend" in sqlite|postgres|mysql|mariadb) ;; *) printf 'unsupported SQL account backend\n' >&2; exit 2 ;; esac
case "$mode" in test|check) ;; *) printf 'usage: sh scripts/test_sql_account.sh [sqlite|postgres|mysql|mariadb] [test|check]\n' >&2; exit 2 ;; esac
if [ "$mode" = test ] && [ "$backend" != sqlite ]; then
  : "${KRANBELK_SQL_DSN:?set KRANBELK_SQL_DSN to a disposable kranbelk_test database}"
fi
test_dir=$(mktemp -d)
pids=
initialized=0
cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || :; done
  for pid in $pids; do wait "$pid" 2>/dev/null || :; done
  if [ "$initialized" = 1 ]; then "$test_dir/account" cleanup || :; fi
  rm -rf "$test_dir"
}
trap cleanup EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
mkdir -p "$test_dir/library" "$test_dir/adapter" "$test_dir/app"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/LICENSE" "$project_dir/adapters/sql-account/index.km" "$project_dir/adapters/sql-account/go.mod" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/sql-account/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"
cp "$project_dir/examples/sql-account/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/sql-account/go.mod" "$project_dir/LICENSE" "$test_dir/app/"
sed -e 's@= "../../"@= "../library"@' -e 's@= "../../adapters/sql-account"@= "../adapter"@' "$project_dir/examples/sql-account/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "$mode" = check ]; then exit 0; fi
"$keika_command" build -o "$test_dir/account" main.km
if [ "${KRANBELK_RACE:-0}" = 1 ]; then
  (cd .kinmokusei/gen && CGO_ENABLED=1 go build -buildvcs=false -race -o "$test_dir/account" .)
fi
KRANBELK_SQL_BACKEND=$backend
KRANBELK_ACCOUNT_DB="$test_dir/account.db"
GIN_MODE=release
export KRANBELK_SQL_BACKEND KRANBELK_ACCOUNT_DB GIN_MODE
"$test_dir/account" exercise
"$test_dir/account" init
initialized=1
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" register >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^inserted$/ {inserted++} /^duplicate$/ {duplicates++} END {exit !(inserted == 1 && duplicates == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" register >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = duplicate
KRANBELK_ACCOUNT_PROOF="$test_dir/proof"
export KRANBELK_ACCOUNT_PROOF
"$test_dir/account" prepare-reset
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" redeem >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^changed$/ {changed++} /^rejected$/ {rejected++} END {exit !(changed == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" redeem >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" verify
"$test_dir/account" prepare-address
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" confirm-address >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^confirmed$/ {confirmed++} /^rejected$/ {rejected++} END {exit !(confirmed == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" confirm-address >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" verify-address
KRANBELK_ACCOUNT_TOTP_SECRET="$test_dir/totp-secret"
export KRANBELK_ACCOUNT_TOTP_SECRET
"$test_dir/account" prepare-totp
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" verify-totp >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^verified$/ {verified++} /^rejected$/ {rejected++} END {exit !(verified == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" verify-totp >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" check-totp
KRANBELK_ACCOUNT_BACKUP_FILE="$test_dir/backup-code"
export KRANBELK_ACCOUNT_BACKUP_FILE
"$test_dir/account" prepare-backups
# Backup verification does not depend on the authenticator key resolver.
KRANBELK_ACCOUNT_TOTP_SECRET="$test_dir/unavailable-totp-secret"
export KRANBELK_ACCOUNT_TOTP_SECRET
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" verify-backup >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^used$/ {used++} /^rejected$/ {rejected++} END {exit !(used == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" verify-backup >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" check-backups
KRANBELK_ACCOUNT_TOTP_SECRET="$test_dir/totp-secret"
KRANBELK_ACCOUNT_TOTP_SETUP="$test_dir/totp-setup"
export KRANBELK_ACCOUNT_TOTP_SECRET KRANBELK_ACCOUNT_TOTP_SETUP
"$test_dir/account" prepare-lifecycle
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" replace-lifecycle >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^replaced$/ {replaced++} /^rejected$/ {rejected++} END {exit !(replaced == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" replace-lifecycle >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" check-lifecycle
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" disable-lifecycle >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^disabled$/ {disabled++} /^rejected$/ {rejected++} END {exit !(disabled == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" disable-lifecycle >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" check-disabled
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" deliver-notice >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^delivered [A-Z2-7]+$/ {delivered++; seen[$2]++} /^empty$/ {empty++} END {for (id in seen) {if (seen[id] != 1) exit 1; unique++} exit !(delivered == 7 && unique == 7 && empty == 9 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" deliver-notice >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = empty
"$test_dir/account" check-notices
KRANBELK_ACCOUNT_NOTICE_FAILURE="$test_dir/notice-failure"
export KRANBELK_ACCOUNT_NOTICE_FAILURE
for administration in repair discard; do
  "$test_dir/account" "prepare-notice-$administration"
  operation=retry-failed-notice
  if [ "$administration" = discard ]; then operation=discard-failed-notice; fi
  index=0
  while [ "$index" -lt 16 ]; do
    "$test_dir/account" "$operation" >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
    pids="$pids $!"
    index=$((index + 1))
  done
  status=0
  for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
  pids=
  if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
  awk '/^changed$/ {changed++} /^rejected$/ {rejected++} END {exit !(changed == 1 && rejected == 15 && NR == 16)}' "$test_dir"/result-*
  "$test_dir/account" "$operation" >"$test_dir/restarted"
  test "$(cat "$test_dir/restarted")" = rejected
  if [ "$administration" = repair ]; then
    "$test_dir/account" deliver-notice >"$test_dir/replayed-notice"
    awk '/^delivered [A-Z2-7]+$/ {sent++} END {exit !(sent == 1 && NR == 1)}' "$test_dir/replayed-notice"
  fi
done
"$test_dir/account" check-notice-administration
KRANBELK_ACCOUNT_NOTICE_LEASE="$test_dir/notice-lease"
export KRANBELK_ACCOUNT_NOTICE_LEASE
"$test_dir/account" prepare-notice-renew
index=0
while [ "$index" -lt 16 ]; do
  "$test_dir/account" renew-notice >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
  pids="$pids $!"
  index=$((index + 1))
done
status=0
for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
pids=
if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
awk '/^renewed$/ {renewed++} END {exit !(renewed == 16 && NR == 16)}' "$test_dir"/result-*
"$test_dir/account" check-notice-renew
"$test_dir/account" renew-notice >"$test_dir/restarted"
test "$(cat "$test_dir/restarted")" = rejected
"$test_dir/account" cleanup
initialized=0
