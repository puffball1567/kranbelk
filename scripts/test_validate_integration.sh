#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if [ "$#" -ne 1 ] || [ ! -f "$1/validate.km" ]; then
  printf 'usage: sh scripts/test_validate_integration.sh <km-validate-source-directory>\n' >&2
  exit 2
fi
validation_source=$(CDPATH= cd -- "$1" && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

mkdir -p "$test_dir/kranbelk-library" "$test_dir/validation-library" "$test_dir/bin"
cp "$project_dir/LICENSE" "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$test_dir/kranbelk-library/"
cp "$validation_source/validate.km" "$validation_source/go.mod" "$validation_source/kinmokusei.toml" "$validation_source/kinmokusei.lock" "$test_dir/validation-library/"
cp "$validation_source/LICENSE" "$test_dir/validation-library/"

kranbelk_cli=${KRANBELK_CLI_BINARY:-"$test_dir/bin/kranbelk"}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  cd "$project_dir"
  "$keika_command" deps lock
  "$keika_command" build -o "$kranbelk_cli" cmd/kranbelk/main.km
fi
"$kranbelk_cli" new "$test_dir/app" --module example.com/kranbelk-validation-integration --preset api

cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../kranbelk-library github.com/puffball1567/kranbelk@v0.1.0
"$keika_command" deps add --offline --replace ../validation-library github.com/puffball1567/km-validate@v0.3.0
cp "$project_dir/tests/fixtures/validation_v02.km" tests/validation_v02.km
cp "$project_dir/tests/fixtures/validated_request.km" tests/validated_request.km
"$keika_command" check tests/validation_v02.km
"$keika_command" check tests/validated_request.km
GIN_MODE=release "$keika_command" run tests/validation_v02.km
GIN_MODE=release "$keika_command" run tests/validated_request.km
