#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
fixture_dir=$(mktemp -d)
trap 'rm -rf "$fixture_dir"' EXIT HUP INT TERM
mkdir -p "$fixture_dir/bin" "$fixture_dir/source module" "$fixture_dir/bad-module"
printf 'module example.com/check\n\ngo 1.25\n' >"$fixture_dir/source module/go.mod"
cp "$fixture_dir/source module/go.mod" "$fixture_dir/bad-module/go.mod"
touch "$fixture_dir/good binary" "$fixture_dir/bad-binary" "$fixture_dir/error-binary"
cat >"$fixture_dir/bin/govulncheck" <<'SH'
#!/bin/sh
test "${1:-}" = -db=https://vuln.go.dev || exit 88
shift
if [ "${1:-}" = -version ]; then
  if [ "${CHECK_TEST_VERSION_FAIL:-0}" = 1 ]; then printf 'synthetic scanner startup failure\n' >&2; exit 1; fi
  printf 'Scanner: govulncheck@%s\n' "${CHECK_TEST_VERSION:-v1.9.0}"
  exit 0
fi
if [ "$1" = -mode=binary ]; then
  test "$#" = 2 || exit 90
  target=$(basename -- "$2")
elif [ "$1" = ./... ]; then
  test "$#" = 1 || exit 91
  case "${GOFLAGS:-}" in *-mod=readonly*) ;; *) exit 92 ;; esac
  target=$(basename -- "$PWD")
else
  exit 93
fi
printf '%s\n' "$target" >>"$CHECK_TEST_CALLS"
case "$target" in bad-binary|bad-module) printf 'synthetic vulnerable symbol\n'; exit 3 ;; error-binary) exit 1 ;; esac
if [ "${CHECK_TEST_FAIL:-}" = "$target" ]; then exit 3; fi
exit 0
SH
cat >"$fixture_dir/bin/keika" <<'SH'
#!/bin/sh
if [ "$1" = deps ] && { [ "$2" = lock ] || [ "$2" = add ]; }; then exit 0; fi
test "$1" = build && test "$2" = -o || exit 94
target=$(basename -- "$3")
if [ "${CHECK_TEST_BUILD_FAIL:-}" = "$target" ]; then exit 9; fi
if [ "$target" = kranbelk ]; then
  cat >"$3" <<'CLI'
#!/bin/sh
if [ "$1" = make ]; then
  case "$2" in account-notices) touch app/account_notices.km ;; outbox) touch app/outbox.km ;; scheduler) touch app/scheduler.km ;; *) exit 95 ;; esac
  exit 0
fi
test "$1" = new || exit 95
mkdir -p "$2/app"
printf '[project]\nname="fixture"\n' >"$2/kinmokusei.toml"
touch "$2/app/main.km"
CLI
else
  printf '#!/bin/sh\nexit 99\n' >"$3"
fi
chmod +x "$3"
SH
chmod +x "$fixture_dir/bin/govulncheck" "$fixture_dir/bin/keika"
GOVULNCHECK="$fixture_dir/bin/govulncheck"
KEIKA="$fixture_dir/bin/keika"
CHECK_TEST_CALLS="$fixture_dir/calls"
export GOVULNCHECK KEIKA CHECK_TEST_CALLS
runner="$project_dir/scripts/check_go_vulnerabilities.sh"
builder="$project_dir/scripts/check_dependencies.sh"
sh "$runner" --help >"$fixture_dir/output"
if sh "$runner" binary >"$fixture_dir/output" 2>&1; then printf 'empty scan passed\n' >&2; exit 1; fi
if sh "$runner" binary "$fixture_dir/missing" >"$fixture_dir/output" 2>&1; then printf 'missing artifact passed\n' >&2; exit 1; fi
if sh "$runner" source "$fixture_dir/missing" >"$fixture_dir/output" 2>&1; then printf 'missing module passed\n' >&2; exit 1; fi
if CHECK_TEST_VERSION=v0.0.0 sh "$runner" binary "$fixture_dir/good binary" >"$fixture_dir/output" 2>&1; then printf 'wrong scanner version passed\n' >&2; exit 1; fi
if CHECK_TEST_VERSION_FAIL=1 sh "$runner" binary "$fixture_dir/good binary" >"$fixture_dir/output" 2>&1; then printf 'scanner startup error passed\n' >&2; exit 1; fi
grep -F 'synthetic scanner startup failure' "$fixture_dir/output" >/dev/null
: >"$CHECK_TEST_CALLS"
if sh "$runner" binary "$fixture_dir/bad-binary" "$fixture_dir/good binary" >"$fixture_dir/output" 2>&1; then printf 'known finding passed\n' >&2; exit 1; fi
test "$(wc -l <"$CHECK_TEST_CALLS" | tr -d ' ')" = 2
if sh "$runner" binary "$fixture_dir/error-binary" >"$fixture_dir/output" 2>&1; then printf 'scanner error passed\n' >&2; exit 1; fi
if sh "$runner" source "$fixture_dir/bad-module" >"$fixture_dir/output" 2>&1; then printf 'source finding passed\n' >&2; exit 1; fi
sh "$runner" source "$fixture_dir/source module" >"$fixture_dir/output"
: >"$CHECK_TEST_CALLS"
sh "$builder" >"$fixture_dir/output"
test "$(wc -l <"$CHECK_TEST_CALLS" | tr -d ' ')" = 18
: >"$CHECK_TEST_CALLS"
if CHECK_TEST_FAIL=notes sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'artifact finding did not fail the build gate\n' >&2; exit 1; fi
test "$(wc -l <"$CHECK_TEST_CALLS" | tr -d ' ')" = 18
: >"$CHECK_TEST_CALLS"
if CHECK_TEST_FAIL=account-notices sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'account worker finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=account-notices sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'account worker build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=sql-cache sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'SQL cache finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=sql-cache sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'SQL cache build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=redis-cache sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis cache finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=redis-cache sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis cache build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=redis-rate-limit sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis quota finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=redis-rate-limit sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis quota build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=sql-outbox sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'SQL outbox finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=sql-outbox sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'SQL outbox build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=portable-outbox sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Portable outbox worker finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=portable-outbox sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Portable outbox worker build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=cron sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Cron finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=cron sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Cron build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=cron-worker sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Generated cron worker finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=cron-worker sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Generated cron worker build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=redis-lease sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis lease finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=redis-lease sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'Redis lease build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=lease-worker sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'leased worker finding passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=lease-worker sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'leased worker build failure passed the gate\n' >&2; exit 1; fi
if CHECK_TEST_FAIL=gorm sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'source finding did not fail the build gate\n' >&2; exit 1; fi
if CHECK_TEST_BUILD_FAIL=notes sh "$builder" >"$fixture_dir/output" 2>&1; then printf 'build failure passed the gate\n' >&2; exit 1; fi
printf 'dependency gate failure/target checks ok\n'
