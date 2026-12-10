#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
launch_dir=$(pwd)
mode=${1:-test}
if [ "$#" -gt 0 ]; then shift; fi
case "$mode" in
  test|serve|prune|recovery-prune|recovery-notices|recovery-work|browser) ;;
  *) printf 'usage: sh scripts/test_notes.sh [test|serve|prune|recovery-prune|recovery-notices|recovery-work|browser] [options]\n' >&2; exit 2 ;;
esac
test_dir=$(mktemp -d)
pids=
cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || :; done
  for pid in $pids; do wait "$pid" 2>/dev/null || :; done
  rm -rf "$test_dir"
}
trap cleanup EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH

mkdir -p "$test_dir/library" "$test_dir/app" "$test_dir/adapter"
cp "$project_dir/LICENSE" "$test_dir/app/"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/examples/notes/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/notes/go.mod" "$test_dir/app/go.mod"
sed -e 's@= "../.."@= "../library"@' -e 's@= "../../adapters/sql-session"@= "../adapter"@' "$project_dir/examples/notes/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"
cp "$project_dir/LICENSE" "$project_dir/adapters/sql-session/index.km" "$project_dir/adapters/sql-session/go.mod" "$test_dir/adapter/"
sed 's@= "../.."@= "../library"@' "$project_dir/adapters/sql-session/kinmokusei.toml" > "$test_dir/adapter/kinmokusei.toml"

cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "$mode" = "serve" ]; then
  : "${KRANBELK_NOTES_USER:?set KRANBELK_NOTES_USER before serving}"
  : "${KRANBELK_NOTES_PASSWORD:?set KRANBELK_NOTES_PASSWORD before serving}"
  database_path=${KRANBELK_NOTES_DB:-notes.db}
  case "$database_path" in
    /*) ;;
    *) database_path="$launch_dir/$database_path" ;;
  esac
  KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_DB="$database_path" KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" GIN_MODE=release "$keika_command" run main.km
elif [ "$mode" = "prune" ] || [ "$mode" = "recovery-prune" ] || [ "$mode" = "recovery-notices" ] || [ "$mode" = "recovery-work" ]; then
  database_path=${KRANBELK_NOTES_DB:-notes.db}
  case "$database_path" in
    /*) ;;
    *) database_path="$launch_dir/$database_path" ;;
  esac
  "$keika_command" build -o "$test_dir/notes" main.km
  maintenance_command=sessions:prune
  if [ "$mode" = "recovery-prune" ]; then maintenance_command=recovery:prune; fi
  if [ "$mode" = "recovery-notices" ]; then maintenance_command=recovery-notices:work; fi
  if [ "$mode" = "recovery-work" ]; then maintenance_command=recovery:work; fi
  KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_DB="$database_path" GIN_MODE=release "$test_dir/notes" "$maintenance_command" "$@"
elif [ "$mode" = "browser" ]; then
  "$keika_command" build -o "$test_dir/notes" main.km
  KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}"
  KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}/recovery-address" address
  KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}/reset-request" request
else
  "$keika_command" build -o "$test_dir/notes" main.km
  KRANBELK_EXAMPLE_TEST=1 KRANBELK_NOTES_REGISTRATION=1 KRANBELK_NOTES_USER=demo KRANBELK_NOTES_PASSWORD=testing-only-secret KRANBELK_NOTES_READER_USER=demo-reader KRANBELK_NOTES_READER_PASSWORD=reader-only-secret KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" GIN_MODE=release "$test_dir/notes"

  (
    # Exercise the real worker CLI against a pinned empty queue: no SMTP I/O.
    export KRANBELK_NOTES_DB="$test_dir/notice-cli.db"
    export KRANBELK_NOTES_PASSWORD_RESET=1 KRANBELK_NOTES_RESET_MAIL=1
    export KRANBELK_NOTES_RESET_MAIL_HOST=smtp.example.invalid KRANBELK_NOTES_RESET_MAIL_PORT=587
    export KRANBELK_NOTES_RESET_MAIL_USERNAME= KRANBELK_NOTES_RESET_MAIL_PASSWORD= KRANBELK_NOTES_RESET_MAIL_TIMEOUT=1s
    export KRANBELK_NOTES_RESET_MAIL_FROM=security@example.test KRANBELK_NOTES_RESET_MAIL_URL=https://notes.example.test/reset
    export KRANBELK_NOTES_RECOVERY_ADDRESS=0 KRANBELK_NOTES_RECOVERY_ADDRESS_URL=
    export KRANBELK_NOTES_RECOVERY_NOTICES=1 KRANBELK_NOTES_RECOVERY_NOTICES_URL=https://notes.example.test/help
    export KRANBELK_NOTES_RESET_REQUESTS=0
    export KRANBELK_NOTES_RESET_NOTICES=0 KRANBELK_NOTES_RESET_NOTICES_URL=
    KRANBELK_EXAMPLE_TEST=recovery-notices "$test_dir/notes"
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery-notices:work --help >"$test_dir/notice-help"
    case "$(cat "$test_dir/notice-help")" in 'usage: notes recovery-notices:work'*) ;; *) exit 1 ;; esac
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery-notices:work --limit 1 >"$test_dir/notice-empty"
    if [ "$(cat "$test_dir/notice-empty")" != '{"delivered":0}' ]; then
      printf 'empty notice worker returned an unexpected summary\n' >&2; exit 1
    fi
    if KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery-notices:work --limit 0 >"$test_dir/notice-invalid" 2>&1; then
      printf 'notice worker accepted invalid CLI limit\n' >&2; exit 1
    fi
    export KRANBELK_NOTES_DB="$test_dir/reset-completion-cli.db"
    export KRANBELK_NOTES_RECOVERY_NOTICES=0 KRANBELK_NOTES_RECOVERY_NOTICES_URL=
    export KRANBELK_NOTES_RESET_NOTICES=1 KRANBELK_NOTES_RESET_NOTICES_URL=https://notes.example.test/account/help
    KRANBELK_EXAMPLE_TEST=recovery-notices "$test_dir/notes"
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:work --limit 1 >"$test_dir/reset-completion-empty"
    test "$(cat "$test_dir/reset-completion-empty")" = '{"processed":0}'
    if KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery-notices:work >"$test_dir/reset-completion-legacy" 2>&1; then
      printf 'notice-only worker accepted reset-completion jobs\n' >&2; exit 1
    fi
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:work --limit 1 >"$test_dir/reset-completion-empty"
    test "$(cat "$test_dir/reset-completion-empty")" = '{"processed":0}'
    printf 'kranbelk notes notice and reset-completion worker CLI ok\n'
  )

  # A test-only key and database: exercise real login routes in separate processes.
  KRANBELK_EXAMPLE_TEST=shared-limits
  KRANBELK_NOTES_DB="$test_dir/shared-notes.db"
  KRANBELK_NOTES_LIMIT_SECRET=isolated-notes-shared-limit-test-key-at-least-32-bytes
  KRANBELK_NOTES_SESSION_SECRET=
  KRANBELK_NOTES_USER=demo
  KRANBELK_NOTES_PASSWORD=testing-only-secret
  KRANBELK_NOTES_READER_USER=
  KRANBELK_NOTES_READER_PASSWORD=
  KRANBELK_NOTES_TOTP_SECRET=
  KRANBELK_NOTES_AUDIT_SECRET=
  KRANBELK_NOTES_PASSWORD_BLOCKLIST=
  KRANBELK_NOTES_VIEWS_ROOT=
  KRANBELK_NOTES_INSECURE_HTTP=1
  GIN_MODE=release
  export KRANBELK_EXAMPLE_TEST KRANBELK_NOTES_DB KRANBELK_NOTES_LIMIT_SECRET
  export KRANBELK_NOTES_SESSION_SECRET
  export KRANBELK_NOTES_USER KRANBELK_NOTES_PASSWORD KRANBELK_NOTES_READER_USER KRANBELK_NOTES_READER_PASSWORD
  export KRANBELK_NOTES_TOTP_SECRET KRANBELK_NOTES_AUDIT_SECRET KRANBELK_NOTES_PASSWORD_BLOCKLIST
  export KRANBELK_NOTES_VIEWS_ROOT KRANBELK_NOTES_INSECURE_HTTP GIN_MODE
  "$test_dir/notes" prepare
  index=0
  while [ "$index" -lt 8 ]; do
    "$test_dir/notes" attempt >"$test_dir/result-$index" 2>"$test_dir/error-$index" &
    pids="$pids $!"
    index=$((index + 1))
  done
  status=0
  for pid in $pids; do
    if ! wait "$pid"; then status=1; fi
  done
  pids=
  if [ "$status" -ne 0 ]; then cat "$test_dir"/error-* >&2; exit 1; fi
  awk '/^allowed$/ {allowed++} /^denied$/ {denied++} END {exit !(allowed == 3 && denied == 5 && NR == 8)}' "$test_dir"/result-*
  "$test_dir/notes" attempt >"$test_dir/restarted"
  if [ "$(cat "$test_dir/restarted")" != denied ]; then
    printf 'restarted notes process bypassed the shared login quota\n' >&2
    exit 1
  fi
  printf 'kranbelk notes shared-process authentication limits ok\n'

  KRANBELK_EXAMPLE_TEST=shared-sessions
  KRANBELK_NOTES_DB="$test_dir/shared-sessions.db"
  KRANBELK_NOTES_SESSION_SECRET=isolated-notes-shared-session-test-key-at-least-32-bytes
  KRANBELK_NOTES_READER_USER=demo-reader
  KRANBELK_NOTES_READER_PASSWORD=reader-only-secret
  KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes"
  KRANBELK_NOTES_SESSION_TEST_FILE="$test_dir/session-proof.json"
  export KRANBELK_NOTES_SESSION_TEST_FILE
  # The handoff contains only isolated test credentials and stays in the private fixture.
  umask 077
  "$test_dir/notes" issue >"$KRANBELK_NOTES_SESSION_TEST_FILE"
  index=0
  while [ "$index" -lt 8 ]; do
    "$test_dir/notes" read >"$test_dir/session-result-$index" 2>"$test_dir/session-error-$index" &
    pids="$pids $!"
    index=$((index + 1))
  done
  status=0
  for pid in $pids; do
    if ! wait "$pid"; then status=1; fi
  done
  pids=
  if [ "$status" -ne 0 ]; then cat "$test_dir"/session-error-* >&2; exit 1; fi
  awk '/^notice$/ {notice++} /^empty$/ {empty++} END {exit !(notice == 1 && empty == 7 && NR == 8)}' "$test_dir"/session-result-*
  "$test_dir/notes" grant >"$test_dir/session-grant"
  "$test_dir/notes" logout
  "$test_dir/notes" revoked >"$test_dir/session-revoked"
  printf 'kranbelk notes shared-process sessions ok\n'
  "$test_dir/notes" issue >"$KRANBELK_NOTES_SESSION_TEST_FILE"
  "$test_dir/notes" issue >"$test_dir/session-peer.json"
  "$test_dir/notes" issue-reader >"$test_dir/reader-session.json"
  "$test_dir/notes" logout-all
  "$test_dir/notes" revoked >"$test_dir/session-revoked"
  KRANBELK_NOTES_SESSION_TEST_FILE="$test_dir/session-peer.json" "$test_dir/notes" revoked >"$test_dir/peer-revoked"
  KRANBELK_NOTES_SESSION_TEST_FILE="$test_dir/reader-session.json" "$test_dir/notes" authenticated
  printf 'kranbelk notes shared-process logout-all ok\n'

  KRANBELK_NOTES_DB="$test_dir/session-prune.db"
  KRANBELK_EXAMPLE_TEST=session-prune "$test_dir/notes" prepare
  unset KRANBELK_NOTES_USER KRANBELK_NOTES_PASSWORD KRANBELK_NOTES_READER_USER KRANBELK_NOTES_READER_PASSWORD
  KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" sessions:prune --limit 2 --batches 2 >"$test_dir/prune-report"
  test "$(cat "$test_dir/prune-report")" = '{"batches":2,"deleted":4}'
  KRANBELK_EXAMPLE_TEST=session-prune KRANBELK_NOTES_PRUNE_REMAINING=3 "$test_dir/notes" check
  if KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" sessions:prune --limit 0 >"$test_dir/prune-error-output" 2>"$test_dir/prune-error"; then
    printf 'session pruning accepted an invalid limit\n' >&2; exit 1
  fi
  test ! -s "$test_dir/prune-error-output"
  if KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_SESSION_SECRET=different-isolated-session-pruning-key "$test_dir/notes" sessions:prune >"$test_dir/prune-error-output" 2>"$test_dir/prune-error"; then
    printf 'session pruning accepted a different key\n' >&2; exit 1
  fi
  test ! -s "$test_dir/prune-error-output"
  KRANBELK_EXAMPLE_TEST=session-prune KRANBELK_NOTES_PRUNE_REMAINING=3 "$test_dir/notes" check
  KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" sessions:prune --limit 2 --batches 10 >"$test_dir/prune-report"
  test "$(cat "$test_dir/prune-report")" = '{"batches":3,"deleted":3}'
  KRANBELK_EXAMPLE_TEST=session-prune KRANBELK_NOTES_PRUNE_REMAINING=0 "$test_dir/notes" check
  KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_DB='' KRANBELK_NOTES_SESSION_SECRET='' "$test_dir/notes" sessions:prune --help >"$test_dir/prune-help"
  printf 'kranbelk notes bounded session pruning ok\n'

  KRANBELK_NOTES_DB="$test_dir/recovery-prune.db"
  KRANBELK_EXAMPLE_TEST=recovery-prune "$test_dir/notes" prepare
  KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:prune --limit 2 --batches 2 >"$test_dir/recovery-prune-report"
  test "$(cat "$test_dir/recovery-prune-report")" = '{"addressVerifications":2,"batches":2,"deleted":4,"passwordResets":2}'
  KRANBELK_EXAMPLE_TEST=recovery-prune KRANBELK_NOTES_RECOVERY_REMAINING=3 "$test_dir/notes" check
  if KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:prune --limit 0 >"$test_dir/recovery-prune-output" 2>"$test_dir/recovery-prune-error"; then
    printf 'recovery pruning accepted an invalid limit\n' >&2; exit 1
  fi
  test ! -s "$test_dir/recovery-prune-output"
  KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:prune --limit 2 --batches 10 >"$test_dir/recovery-prune-report"
  test "$(cat "$test_dir/recovery-prune-report")" = '{"addressVerifications":1,"batches":3,"deleted":3,"passwordResets":2}'
  KRANBELK_EXAMPLE_TEST=recovery-prune KRANBELK_NOTES_RECOVERY_REMAINING=0 "$test_dir/notes" check
  KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_DB='' "$test_dir/notes" recovery:prune --help >"$test_dir/recovery-prune-help"

  KRANBELK_NOTES_DB="$test_dir/recovery-prune-concurrent.db"
  KRANBELK_EXAMPLE_TEST=recovery-prune "$test_dir/notes" prepare
  index=0
  while [ "$index" -lt 8 ]; do
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:prune --limit 2 --batches 2 >"$test_dir/recovery-prune-result-$index" 2>"$test_dir/recovery-prune-error-$index" &
    pids="$pids $!"
    index=$((index + 1))
  done
  status=0
  for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
  pids=
  if [ "$status" -ne 0 ]; then cat "$test_dir"/recovery-prune-error-* >&2; exit 1; fi
  awk -F'[:,}]' '/^\{"addressVerifications":[0-9]+,"batches":[0-9]+,"deleted":[0-9]+,"passwordResets":[0-9]+\}$/ {address+=$2; deleted+=$6; passwords+=$8; count++; next} {bad=1} END {exit (bad || count!=8 || address!=3 || deleted!=7 || passwords!=4)}' "$test_dir"/recovery-prune-result-*
  KRANBELK_EXAMPLE_TEST=recovery-prune KRANBELK_NOTES_RECOVERY_REMAINING=0 "$test_dir/notes" check
  printf 'kranbelk notes bounded cross-process recovery proof pruning ok\n'

  KRANBELK_EXAMPLE_TEST=password-reset
  KRANBELK_NOTES_DB="$test_dir/password-reset-process.db"
  KRANBELK_NOTES_RESET_TEST_FILE="$test_dir/reset-proof.json"
  export KRANBELK_NOTES_RESET_TEST_FILE
  umask 077
  "$test_dir/notes" issue >"$KRANBELK_NOTES_RESET_TEST_FILE"
  index=0
  while [ "$index" -lt 8 ]; do
    "$test_dir/notes" redeem >"$test_dir/reset-result-$index" 2>"$test_dir/reset-error-$index" &
    pids="$pids $!"
    index=$((index + 1))
  done
  status=0
  for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
  pids=
  if [ "$status" -ne 0 ]; then cat "$test_dir"/reset-error-* >&2; exit 1; fi
  awk '/^changed$/ {changed++} /^denied$/ {denied++} END {exit !(changed == 1 && denied == 7 && NR == 8)}' "$test_dir"/reset-result-*
  "$test_dir/notes" redeem >"$test_dir/reset-replayed"
  test "$(cat "$test_dir/reset-replayed")" = denied
  "$test_dir/notes" check >"$test_dir/reset-checked"
  printf 'kranbelk notes cross-process password reset single use ok\n'
  (
    export KRANBELK_NOTES_DB="$test_dir/public-reset-requests.db"
    export KRANBELK_NOTES_PASSWORD_RESET=1 KRANBELK_NOTES_RESET_MAIL=1 KRANBELK_NOTES_RESET_REQUESTS=1
    export KRANBELK_NOTES_RESET_NOTICES=0 KRANBELK_NOTES_RESET_NOTICES_URL=
    export KRANBELK_NOTES_RESET_MAIL_HOST=smtp.example.invalid KRANBELK_NOTES_RESET_MAIL_PORT=587
    export KRANBELK_NOTES_RESET_MAIL_USERNAME= KRANBELK_NOTES_RESET_MAIL_PASSWORD= KRANBELK_NOTES_RESET_MAIL_TIMEOUT=1s
    export KRANBELK_NOTES_RESET_MAIL_FROM=security@example.test KRANBELK_NOTES_RESET_MAIL_URL=https://notes.example.test/web/password-reset
    export KRANBELK_NOTES_RECOVERY_ADDRESS=0 KRANBELK_NOTES_RECOVERY_ADDRESS_URL=
    export KRANBELK_NOTES_RECOVERY_NOTICES=0 KRANBELK_NOTES_RECOVERY_NOTICES_URL=
    export KRANBELK_NOTES_TOTP_SECRET= KRANBELK_NOTES_LIMIT_SECRET=isolated-public-reset-request-key-at-least-32-bytes
    export KRANBELK_EXAMPLE_TEST=reset-requests
    "$test_dir/notes" prepare
    index=0
    while [ "$index" -lt 8 ]; do
      "$test_dir/notes" attempt >"$test_dir/request-result-$index" 2>"$test_dir/request-error-$index" &
      pids="$pids $!"; index=$((index + 1))
    done
    status=0
    for pid in $pids; do if ! wait "$pid"; then status=1; fi; done
    pids=
    if [ "$status" -ne 0 ]; then cat "$test_dir"/request-error-* >&2; exit 1; fi
    awk '/^accepted$/ {accepted++} END {exit !(accepted == 8 && NR == 8)}' "$test_dir"/request-result-*
    KRANBELK_NOTES_REQUESTS_REMAINING=3 "$test_dir/notes" check
    "$test_dir/notes" attempt >"$test_dir/request-restarted"
    test "$(cat "$test_dir/request-restarted")" = accepted
    KRANBELK_NOTES_REQUESTS_REMAINING=3 "$test_dir/notes" check
    # All subjects are unknown and the fixture asserts zero accounts. The real
    # dispatcher drains them without issuing proof or making SMTP/DNS calls.
    KRANBELK_EXAMPLE_TEST=0 "$test_dir/notes" recovery:work --limit 10 >"$test_dir/request-worker"
    test "$(cat "$test_dir/request-worker")" = '{"processed":3}'
    KRANBELK_NOTES_REQUESTS_REMAINING=0 "$test_dir/notes" check
    KRANBELK_EXAMPLE_TEST=0 KRANBELK_NOTES_DB= KRANBELK_NOTES_RESET_REQUESTS=invalid "$test_dir/notes" recovery:work --help >"$test_dir/request-help"
    printf 'kranbelk notes shared-process anonymous reset admission and worker CLI ok\n'
  )
  if [ "${KRANBELK_BROWSER:-0}" = 1 ]; then
    KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}"
    KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}/recovery-address" address
    KRANBELK_NOTES_VIEWS_ROOT="$project_dir/examples/notes" node "$project_dir/tests/notes_reset_browser/browser_test.mjs" "$test_dir/notes" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}/reset-request" request
  fi
fi
