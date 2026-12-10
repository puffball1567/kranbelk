#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
preset=${1:-api}
backend=${2:-sqlite}
case "$preset:$backend" in
  api:sqlite|html:sqlite|react:sqlite) receipt_schema=report_submissions.sql ;;
  react:postgres) receipt_schema=report_submissions.postgres.sql ;;
  react:mariadb|react:mysql) receipt_schema=report_submissions.mysql.sql ;;
  *) echo 'usage: test_feature_workflow.sh [api|html|react] [sqlite|postgres|mariadb|mysql]' >&2; exit 2 ;;
esac
if [ "$backend" != sqlite ]; then
  : "${KRANBELK_SQL_DSN:?set a disposable test database DSN for the server persistence test}"
  KRANBELK_DB_DSN=$KRANBELK_SQL_DSN
  export KRANBELK_DB_DSN
fi
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cd "$project_dir"
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library"
cp LICENSE kranbelk.km go.mod kinmokusei.toml kinmokusei.lock "$test_dir/library/"
"$cli" new "$test_dir/app" --module example.com/feature-workflow --database "$backend" --preset "$preset"
mkdir -p "$test_dir/app/adapter" "$test_dir/app/orm-models"
cp LICENSE "$test_dir/app/orm-models/"
cp LICENSE adapters/gorm/adapter.go adapters/gorm/execution.go adapters/gorm/connection.go adapters/gorm/go.mod adapters/gorm/go.sum "$test_dir/app/adapter/"
cat >> "$test_dir/app/kinmokusei.toml" <<'TOML'

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.replacements]
"github.com/puffball1567/kranbelk/adapters/gorm" = "./adapter"
TOML
cd "$test_dir/app"
"$cli" make entity Report --table workflow_reports --fields 'owner_id:string:required,title:string:required,recipient:string:required'
"$cli" make entity ReportAudit --table workflow_report_audits --fields 'report_id:uint64:required,title:string:unique'
"$cli" make request CreateReport --fields 'title:string'
cp "$project_dir/examples/feature-workflow/workflow.km.in" app/workflow.km
cp "$project_dir/examples/feature-workflow/report_submissions.km.in" app/report_submissions.km
mkdir -p resources/sql
cp "$project_dir/examples/feature-workflow/$receipt_schema" resources/sql/report_submissions.sql
cp "$project_dir/examples/feature-workflow/report_submissions_retention.sql" resources/sql/
cp "$project_dir/examples/feature-workflow/submission_schema_test.km.in" tests/submission_schema.km
cp "$project_dir/examples/feature-workflow/feature_test.km.in" tests/workflow.km
if [ "$preset" = html ]; then
  "$cli" make request CreateReportForm --source form --fields 'title:string,submissionKey:string'
  cp "$project_dir/examples/feature-workflow/report_forms.km.in" app/report_forms.km
  cp "$project_dir/examples/feature-workflow/report_form.html" resources/views/pages/
  cp "$project_dir/examples/feature-workflow/report_receipt.html" resources/views/pages/
  cp "$project_dir/examples/feature-workflow/report_conflict.html" resources/views/pages/
  cp "$project_dir/examples/feature-workflow/html_test.km.in" tests/workflow.km
fi
if [ "$preset" = react ]; then
  cp "$project_dir/examples/feature-workflow/react_api.km.in" app/react_reports.km
  cp "$project_dir/examples/feature-workflow/react_test.km.in" tests/workflow.km
fi
if [ "$preset:$backend" = react:sqlite ]; then
  cp "$project_dir/examples/feature-workflow/react/"* frontend/src/
  cd frontend
  npm install --no-audit --no-fund
  npm run build
  ./node_modules/.bin/tsc --ignoreConfig src/reportClient.ts --target ES2022 --module ESNext --lib ES2022,DOM --strict --skipLibCheck --outDir "$test_dir/client-js"
  printf '{"type":"module"}\n' > "$test_dir/client-js/package.json"
  node "$project_dir/tests/react_workflow/client_test.mjs" "$test_dir/client-js/reportClient.js"
  cd ..
  KRANBELK_FRONTEND_DIR="$PWD/frontend/dist"
  export KRANBELK_FRONTEND_DIR
fi
"$keika_command" deps lock
"$keika_command" check app/main.km
"$keika_command" check tests/workflow.km
"$keika_command" build -o "$test_dir/feature-workflow" tests/workflow.km
if [ "$backend" != sqlite ]; then
  node "$project_dir/tests/react_workflow/persistence_test.mjs" "$test_dir/feature-workflow" "$test_dir/app" "$backend"
  exit 0
fi
if ! GIN_MODE=release "$test_dir/feature-workflow" > "$test_dir/output" 2>&1; then
  cat "$test_dir/output"
  exit 1
fi
if grep -E 'private-|INSERT INTO|UPDATE workflow_' "$test_dir/output"; then
  echo 'workflow leaked private values or SQL traces' >&2
  exit 1
fi
grep -F "kranbelk generated $preset feature workflow ok" "$test_dir/output"
if [ "$preset" = react ]; then
  node "$project_dir/tests/react_workflow/persistence_test.mjs" "$test_dir/feature-workflow" "$test_dir/app"
fi
if [ "$preset" = react ] && [ "${KRANBELK_BROWSER:-0}" = 1 ]; then
  browser_artifacts=${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/browser}
  node "$project_dir/tests/react_workflow/browser_test.mjs" "$test_dir/feature-workflow" "$test_dir/app" "${KRANBELK_CHROME:-google-chrome}" "$browser_artifacts"
fi
