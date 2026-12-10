#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
backend=${1:-}
mode=${2:-test}
case "$backend" in
  postgres|mariadb|mysql) ;;
  *) printf 'usage: KRANBELK_SQL_DSN=... sh scripts/test_gorm_backends.sh postgres|mariadb|mysql [test|check]\n' >&2; exit 2 ;;
esac
case "$mode" in
  test) : "${KRANBELK_SQL_DSN:?set KRANBELK_SQL_DSN to a disposable test database}" ;;
  check) ;;
  *) printf 'mode must be test or check\n' >&2; exit 2 ;;
esac

test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
mkdir -p "$test_dir/library" "$test_dir/app/adapter" "$test_dir/app/model"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/LICENSE" "$test_dir/app/adapter/"
cp "$project_dir/LICENSE" "$test_dir/app/model/"
cp "$project_dir/adapters/gorm/adapter.go" "$project_dir/adapters/gorm/execution.go" "$project_dir/adapters/gorm/connection.go" "$project_dir/adapters/gorm/go.mod" "$project_dir/adapters/gorm/go.sum" "$test_dir/app/adapter/"
cp "$project_dir/examples/gorm-backends/model/model.go" "$project_dir/examples/gorm-backends/model/go.mod" "$test_dir/app/model/"
cp "$project_dir/examples/gorm-backends/main.km.in" "$test_dir/app/main.km"
cp "$project_dir/examples/gorm-backends/go.mod" "$test_dir/app/go.mod"
sed 's@= "../.."@= "../library"@' "$project_dir/examples/gorm-backends/kinmokusei.toml" > "$test_dir/app/kinmokusei.toml"

cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
if [ "$mode" = "check" ]; then exit 0; fi
KRANBELK_SQL_BACKEND="$backend" "$keika_command" run main.km
