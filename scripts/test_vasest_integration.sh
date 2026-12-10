#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if [ "$#" -lt 1 ] || [ "$#" -gt 2 ] || [ ! -f "$1/vasest.km" ]; then
  printf 'usage: sh scripts/test_vasest_integration.sh <vasest-source-directory> [km-validate-source-directory]\n' >&2
  exit 2
fi
vasest_source=$(CDPATH= cd -- "$1" && pwd)
validation_source=""
if [ "$#" -eq 2 ] && [ -n "$2" ]; then
  if [ ! -f "$2/validate.km" ]; then
    printf 'km-validate source must contain validate.km\n' >&2
    exit 2
  fi
  validation_source=$(CDPATH= cd -- "$2" && pwd)
fi
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

vasest_library="$test_dir/vasest-library"
kranbelk_library="$test_dir/kranbelk-library"
mkdir -p "$vasest_library/cmd/vasest" "$kranbelk_library" "$test_dir/bin"
cp "$vasest_source/vasest.km" "$vasest_source/go.mod" "$vasest_source/kinmokusei.toml" "$vasest_source/kinmokusei.lock" "$vasest_library/"
cp "$vasest_source/LICENSE" "$vasest_library/"
cp "$vasest_source/cmd/vasest/main.km" "$vasest_library/cmd/vasest/"
cp "$project_dir/LICENSE" "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$kranbelk_library/"

cd "$vasest_library"
"$keika_command" deps lock
"$keika_command" build -o "$test_dir/bin/vasest" cmd/vasest/main.km

kranbelk_cli=${KRANBELK_CLI_BINARY:-"$test_dir/bin/kranbelk"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  cd "$project_dir"
  "$keika_command" deps lock
  "$keika_command" build -o "$kranbelk_cli" cmd/kranbelk/main.km
fi
"$kranbelk_cli" new "$test_dir/app" --module example.com/kranbelk-vasest-integration --preset api

cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../kranbelk-library github.com/puffball1567/kranbelk@v0.1.0
"$keika_command" deps add --offline --replace ../vasest-library github.com/puffball1567/vasest@v0.1.1
cp "$project_dir/tests/fixtures/http.test.km" tests/http.test.km
"$keika_command" check tests/http.test.km
expected_files=1
if [ -n "$validation_source" ]; then
  mkdir -p "$test_dir/validation-library"
  cp "$validation_source/LICENSE" "$validation_source/validate.km" "$validation_source/go.mod" "$validation_source/kinmokusei.toml" "$validation_source/kinmokusei.lock" "$test_dir/validation-library/"
  "$keika_command" deps add --offline --replace ../validation-library github.com/puffball1567/km-validate@v0.3.0
  cp "$project_dir/tests/fixtures/validation.test.km" tests/validation.test.km
  "$keika_command" check tests/validation.test.km
  expected_files=2
fi

if ! passing_output=$(PATH="$test_dir/bin:$PATH" "$kranbelk_cli" test --vasest 2>&1); then
  printf 'real Vasest integration failed:\n%s\n' "$passing_output" >&2
  exit 1
fi
case "$passing_output" in
  *'50 passed, 0 failed'*"$expected_files file(s) passed, 0 failed"*) ;;
  *) printf 'unexpected real Vasest result:\n%s\n' "$passing_output" >&2; exit 1 ;;
esac
if [ -n "$validation_source" ]; then
  case "$passing_output" in
    *'12 passed, 0 failed'*) ;;
    *) printf 'unexpected validation suite result:\n%s\n' "$passing_output" >&2; exit 1 ;;
  esac
fi

cp "$project_dir/tests/fixtures/failing.test.km" tests/failing.test.km
if failing_output=$(PATH="$test_dir/bin:$PATH" "$kranbelk_cli" test --vasest 2>&1); then
  printf 'real Vasest failure was not propagated:\n%s\n' "$failing_output" >&2
  exit 1
fi
case "$failing_output" in
  *'FAIL intentional failure / must fail'*"$expected_files file(s) passed, 1 failed"*) ;;
  *) printf 'unexpected real Vasest failure result:\n%s\n' "$failing_output" >&2; exit 1 ;;
esac

printf 'real Vasest integration: 50 HTTP cases passed; failing suite correctly rejected\n'
if [ -n "$validation_source" ]; then
  printf 'real km-validate integration: 12 validation cases passed\n'
fi
