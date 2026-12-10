#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM

keika_command=${KEIKA:-keika}

cd "$project_dir"
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
go test ./scripts/compiler_cache
if [ -n "${KRANBELK_VASEST_SOURCE:-}" ]; then
  KRANBELK_VASEST_SOURCE=$(CDPATH= cd -- "$KRANBELK_VASEST_SOURCE" && pwd)
fi
if [ -n "${KRANBELK_VALIDATE_SOURCE:-}" ]; then
  KRANBELK_VALIDATE_SOURCE=$(CDPATH= cd -- "$KRANBELK_VALIDATE_SOURCE" && pwd)
fi
"$keika_command" deps lock
"$keika_command" check kranbelk.km
"$keika_command" check cli/generator.km
"$keika_command" check cmd/kranbelk/main.km
"$keika_command" check examples/hello/main.km
"$keika_command" check examples/services/main.km
"$keika_command" check examples/service-scopes/main.km
"$keika_command" check examples/http-policy/main.km
"$keika_command" check examples/authentication/main.km
"$keika_command" check examples/rate-limit/main.km
"$keika_command" check examples/csrf/main.km
"$keika_command" check examples/sessions/main.km
"$keika_command" check examples/named-routes/main.km
"$keika_command" check examples/views/main.km
"$keika_command" check examples/forms/main.km
"$keika_command" check examples/cache/main.km
"$keika_command" check examples/events/main.km
"$keika_command" check examples/queue/main.km
"$keika_command" check examples/scheduler/main.km
"$keika_command" check examples/notifications/main.km
"$keika_command" check examples/storage/main.km
"$keika_command" check examples/testing/main.km
"$keika_command" check examples/profiling/main.km
"$keika_command" check examples/development-errors/main.km
"$keika_command" check examples/password-reset/main.km
"$keika_command" check tests/profiling_browser/main.km
"$keika_command" check examples/frontend-bundle/main.km
"$keika_command" check tests/fixtures/sql_api.km
"$keika_command" check tests/fixtures/fakes.km
"$keika_command" check tests/fixtures/idempotency.km
"$keika_command" check tests/fixtures/password_hashing.km
sh scripts/test_sql_server_test_database.sh postgres check
if [ "${KRANBELK_SQLITE:-0}" = "1" ]; then
  sh scripts/test_notes.sh
  sh scripts/test_seeding.sh
  sh scripts/test_notification_jobs.sh
  sh scripts/test_outbox.sh
  sh scripts/test_shared_rate_limit.sh
  sh scripts/test_shared_cache.sh
fi
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/sessions/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/named-routes/main.km
KRANBELK_EXAMPLE_TEST=1 KRANBELK_VIEWS_ROOT="$project_dir/examples/views" GIN_MODE=release "$keika_command" run examples/views/main.km
KRANBELK_EXAMPLE_TEST=1 KRANBELK_FORMS_ROOT="$project_dir/examples/forms" GIN_MODE=release "$keika_command" run examples/forms/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/csrf/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/rate-limit/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/authentication/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/http-policy/main.km
KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/services/main.km
"$keika_command" run examples/service-scopes/main.km
"$keika_command" run examples/cache/main.km
"$keika_command" run examples/events/main.km
"$keika_command" run examples/queue/main.km
"$keika_command" run examples/scheduler/main.km
"$keika_command" run examples/notifications/main.km
"$keika_command" run examples/storage/main.km
"$keika_command" run examples/testing/main.km
GIN_MODE=release "$keika_command" run examples/profiling/main.km
GIN_MODE=release "$keika_command" run examples/development-errors/main.km
"$keika_command" run examples/password-reset/main.km
if [ "${KRANBELK_BROWSER:-0}" = 1 ]; then sh scripts/test_profile_browser.sh; fi
KRANBELK_FRONTEND_ROOT="$project_dir/examples/frontend-bundle" KRANBELK_EXAMPLE_TEST=1 GIN_MODE=release "$keika_command" run examples/frontend-bundle/main.km
"$keika_command" run tests/fixtures/fakes.km
"$keika_command" run tests/fixtures/idempotency.km
"$keika_command" run tests/fixtures/password_hashing.km
sh "$project_dir/scripts/test_core.sh"
KRANBELK_HTML_RUNTIME_EXPECT=allow sh "$project_dir/scripts/test_html_template_runtime.sh"

cd "$project_dir"
"$keika_command" build -o "$test_dir/hello" examples/hello/main.km
"$keika_command" build -o "$test_dir/sql-api" tests/fixtures/sql_api.km
"$keika_command" build -o "$test_dir/kranbelk" cmd/kranbelk/main.km
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_feature_workflow.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_feature_workflow.sh html
if [ "${KRANBELK_FRONTEND:-0}" = 1 ]; then
  KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_feature_workflow.sh react
fi
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_migration_blueprint.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_background_cli.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_watch_cli.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_assets_cli.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_frontend_preset.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_html_preset.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_request_generator.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_outbox_cli.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_database_project.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_entity_repository.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_entity_relations.sh
KRANBELK_CLI_BINARY="$test_dir/kranbelk" sh scripts/test_entity_optimistic.sh

generator_dir="$test_dir/generator"
mkdir -p "$generator_dir"
"$keika_command" emit-go -package kranbelkcli -o "$generator_dir/generator.go" cli/generator.km
cp tests/cli/*_test.go "$generator_dir/"
cd "$generator_dir"
go mod init example.com/kranbelk-generator-test >/dev/null
go mod edit -go=1.25
go test -coverprofile="$generator_dir/coverage.out" ./...
go tool cover -func="$generator_dir/coverage.out"
generator_coverage=$(go tool cover -func="$generator_dir/coverage.out" | awk '/^total:/ { gsub("%", "", $3); print $3 }')
if ! awk -v coverage="$generator_coverage" 'BEGIN { exit !(coverage >= 85.0) }'; then
  printf 'generator statement coverage is %s%%, want at least 85.0%%\n' "$generator_coverage" >&2
  exit 1
fi
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  go test -race ./...
fi

cd "$project_dir"
library_dir="$test_dir/library"
consumer_dir="$test_dir/external-consumer"
mkdir -p "$library_dir" "$consumer_dir"
cp LICENSE kranbelk.km go.mod kinmokusei.lock kinmokusei.toml "$library_dir/"
cp tests/external_consumer/main.km tests/external_consumer/go.mod tests/external_consumer/kinmokusei.toml "$consumer_dir/"
cd "$consumer_dir"
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
"$keika_command" check
"$keika_command" build -o "$test_dir/external-consumer-app"
actual_output=$(GIN_MODE=release "$test_dir/external-consumer-app")
if [ "$actual_output" != "kranbelk external consumer ok" ]; then
  printf 'unexpected external-consumer output:\n%s\n' "$actual_output" >&2
  exit 1
fi

api_app="$test_dir/api-app"
react_app="$test_dir/react-app"
"$test_dir/kranbelk" new "$api_app" --module example.com/api-app --preset api
if "$test_dir/kranbelk" new "$api_app" --module example.com/api-app --preset api; then
  printf 'new unexpectedly overwrote an existing project\n' >&2
  exit 1
fi
cd "$api_app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
cp "$project_dir/tests/fixtures/runtime_config.km" tests/runtime-config.km
"$keika_command" check app/config.km
"$keika_command" run tests/runtime-config.km
cp "$project_dir/tests/fixtures/generated_security.km" tests/generated-security.km
GIN_MODE=release "$keika_command" run tests/generated-security.km
cp "$project_dir/tests/fixtures/access_logging.km" tests/access-logging.km
"$keika_command" check app/logging.km
GIN_MODE=release "$keika_command" run tests/access-logging.km

"$test_dir/kranbelk" make controller Admin/User
if "$test_dir/kranbelk" make controller Admin/User; then
  printf 'make unexpectedly overwrote an existing controller\n' >&2
  exit 1
fi
"$test_dir/kranbelk" make controller Admin/User --force
"$test_dir/kranbelk" make model Blog/Post
"$test_dir/kranbelk" make seeder Accounts
if "$test_dir/kranbelk" db:seed; then
  printf 'db:seed unexpectedly accepted a missing entrypoint\n' >&2
  exit 1
fi
printf 'import go fmt from "fmt";\nfunction main(): void { fmt.Println("seed runner ok"); }\n' > database/seeders/main.km
if "$test_dir/kranbelk" db:seed; then
  printf 'db:seed unexpectedly ran without an environment\n' >&2
  exit 1
fi
seed_output=$("$test_dir/kranbelk" db:seed --environment test)
if [ "$seed_output" != 'seed runner ok' ]; then
  printf 'unexpected seed runner output: %s\n' "$seed_output" >&2
  exit 1
fi
mkdir -p "$test_dir/bin"
go build -o "$test_dir/bin/migrate.exe" "$project_dir/tests/fixtures/commands/main.go"
migrate_trace="$test_dir/migrate-args"
KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" make migration create_posts
if [ "$(tr '\n' '|' < "$migrate_trace")" != 'create|-ext|sql|-dir|database/migrations|-seq|create_posts|' ]; then
  printf 'unexpected migration create arguments\n' >&2
  exit 1
fi
if KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" make migration ../escape; then
  printf 'migration generator accepted an unsafe name\n' >&2
  exit 1
fi
printf 'SELECT 1;\n' > database/migrations/000001_create_posts.up.sql
printf 'SELECT 1;\n' > database/migrations/000001_create_posts.down.sql
"$test_dir/kranbelk" migrate:compile --backend postgres --verify
KRANBELK_MIGRATION_DATABASE_URL='postgres://test:secret@localhost/example' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate --precompiled
if [ "$(tr '\n' '|' < "$migrate_trace")" != '-path|database/migrations|-database|postgres://test:secret@localhost/example|up|' ]; then
  printf 'unexpected precompiled migration arguments\n' >&2
  exit 1
fi
KRANBELK_MIGRATION_DATABASE_URL='postgres://test:secret@localhost/example' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate:rollback --precompiled
if [ "$(tr '\n' '|' < "$migrate_trace")" != '-path|database/migrations|-database|postgres://test:secret@localhost/example|down|1|' ]; then
  printf 'unexpected precompiled rollback arguments\n' >&2
  exit 1
fi
KRANBELK_MIGRATION_DATABASE_URL='postgres://test:secret@localhost/example' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate
if [ "$(tr '\n' '|' < "$migrate_trace")" != '-path|database/migrations|-database|postgres://test:secret@localhost/example|up|' ]; then
  printf 'unexpected migration up arguments\n' >&2
  exit 1
fi
KRANBELK_MIGRATION_DATABASE_URL='postgres://test:secret@localhost/example' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate:rollback
if [ "$(tr '\n' '|' < "$migrate_trace")" != '-path|database/migrations|-database|postgres://test:secret@localhost/example|down|1|' ]; then
  printf 'unexpected migration rollback arguments\n' >&2
  exit 1
fi
KRANBELK_MIGRATION_DATABASE_URL='postgres://test:secret@localhost/example' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate:status
if [ "$(tr '\n' '|' < "$migrate_trace")" != '-path|database/migrations|-database|postgres://test:secret@localhost/example|version|' ]; then
  printf 'unexpected migration status arguments\n' >&2
  exit 1
fi
if KRANBELK_MIGRATION_DATABASE_URL='' KRANBELK_MIGRATE_BINARY="$test_dir/bin/migrate.exe" KRANBELK_MIGRATE_TRACE="$migrate_trace" "$test_dir/kranbelk" migrate; then
  printf 'migration unexpectedly accepted missing database URL\n' >&2
  exit 1
fi
"$test_dir/kranbelk" make service Billing
"$test_dir/kranbelk" make middleware Auth
if "$test_dir/kranbelk" make model ../Escape; then
  printf 'make unexpectedly accepted an unsafe component name\n' >&2
  exit 1
fi

"$keika_command" check app/controllers/admin/user_controller.km
"$keika_command" check app/models/blog/post.km
"$keika_command" check database/seeders/accounts_seeder.km
"$keika_command" check app/services/billing_service.km
cp "$project_dir/tests/fixtures/generated_services.km" tests/generated-services.km
GIN_MODE=release "$keika_command" run tests/generated-services.km
cp "$project_dir/tests/fixtures/generated_auth.km" tests/generated-auth.km
GIN_MODE=release "$keika_command" run tests/generated-auth.km
cp "$project_dir/tests/fixtures/generated_csrf.km" tests/generated-csrf.km
GIN_MODE=release "$keika_command" run tests/generated-csrf.km
cp "$project_dir/tests/fixtures/generated_sessions.km" tests/generated-sessions.km
GIN_MODE=release "$keika_command" run tests/generated-sessions.km
"$keika_command" check app/middleware/auth_middleware.km
routes_output=$("$test_dir/kranbelk" routes)
if [ "$routes_output" != "GET      /
GET      /health" ]; then
  printf 'unexpected route output:\n%s\n' "$routes_output" >&2
  exit 1
fi
cp app/routes.km "$test_dir/routes-before-names.km"
cp "$project_dir/tests/fixtures/named_route_listing.km" app/routes.km
named_routes_output=$("$test_dir/kranbelk" routes)
if [ "$named_routes_output" != "GET      /  home
GET      /health" ]; then
  printf 'unexpected named-route output:\n%s\n' "$named_routes_output" >&2
  exit 1
fi
cp "$test_dir/routes-before-names.km" app/routes.km
"$test_dir/kranbelk" test
vasest_fixture="$test_dir/bin/vasest"
if [ "$(go env GOOS)" = windows ]; then
  vasest_fixture="$vasest_fixture.exe"
fi
cp "$test_dir/bin/migrate.exe" "$vasest_fixture"
vasest_marker="$test_dir/vasest-invoked"
PATH="$test_dir/bin:$PATH" KRANBELK_VASEST_MARKER="$vasest_marker" "$test_dir/kranbelk" test --vasest
test -f "$vasest_marker"
if PATH="$test_dir/bin:$PATH" KRANBELK_VASEST_MARKER="$vasest_marker" KRANBELK_VASEST_EXIT=17 "$test_dir/kranbelk" test --vasest; then
  printf 'test command unexpectedly accepted a failing Vasest runner\n' >&2
  exit 1
fi
cp app/routes.km "$test_dir/original-routes.km"
cp "$project_dir/tests/fixtures/extended_routes.km" app/routes.km
"$test_dir/kranbelk" test
for scenario in missing-home missing-health wrong-health-method; do
  if KRANBELK_SMOKE_SCENARIO="$scenario" "$test_dir/kranbelk" test; then
    printf 'smoke test unexpectedly accepted %s\n' "$scenario" >&2
    exit 1
  fi
done
cp "$project_dir/tests/fixtures/broken_health_routes.km" app/routes.km
vasest_skipped_marker="$test_dir/vasest-skipped"
if PATH="$test_dir/bin:$PATH" KRANBELK_VASEST_MARKER="$vasest_skipped_marker" "$test_dir/kranbelk" test --vasest; then
  printf 'smoke test unexpectedly accepted a degraded health response\n' >&2
  exit 1
fi
test ! -e "$vasest_skipped_marker"
cp "$test_dir/original-routes.km" app/routes.km
"$test_dir/kranbelk" build --output build/api-server
test -x build/api-server

cp "$project_dir/tests/fixtures/lifecycle_routes.km" app/routes.km
"$test_dir/kranbelk" build --output build/lifecycle-server
cp "$test_dir/original-routes.km" app/routes.km
lifecycle_dir="$test_dir/lifecycle"
mkdir -p "$lifecycle_dir"
cp "$project_dir/tests/lifecycle/"*_test.go "$lifecycle_dir/"
cd "$lifecycle_dir"
go mod init example.com/kranbelk-lifecycle-test >/dev/null
go mod edit -go=1.25
KRANBELK_BINARY="$api_app/build/lifecycle-server" go test ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_BINARY="$api_app/build/lifecycle-server" go test -race ./...
fi

cd "$project_dir"
"$test_dir/kranbelk" new "$react_app" --module example.com/react-app --preset react
test -f "$react_app/frontend/package.json"
test -f "$react_app/frontend/src/App.tsx"
test ! -e "$api_app/frontend"
cd "$react_app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
"$test_dir/kranbelk" test
cat > tests/frontend-api.km <<'EOF'
import { createApplication } from "kranbelk";
import { registerRoutes } from "../app/routes";
import go encoding from "encoding/json";
import go bytes from "bytes";
import go os from "os";

function main(): void {
  const app = createApplication();
  const [routeError] = registerRoutes(app);
  if (routeError != nil) { os.Exit(1); }
  const [response, err] = app.testClient().get("/api/hello");
  if (err != nil) { throw new Exception(err.Error()); }
  if (response.status() != 200) { os.Exit(1); }
  let payload = makeMap[bstring, bstring]();
  const decodeError = encoding.Unmarshal(bytes.NewBufferString(response.body()).Bytes(), &payload);
  if (decodeError != nil || payload["message"] != "Hello from Kranbelk!") { os.Exit(1); }
}
EOF
GIN_MODE=release "$keika_command" run tests/frontend-api.km

if [ "${KRANBELK_FRONTEND:-0}" = "1" ]; then
  cd "$react_app/frontend"
  npm install --no-audit --no-fund
  cd "$react_app"
  "$test_dir/kranbelk" build --frontend
  test -s frontend/dist/index.html
fi

if [ -n "${KRANBELK_VASEST_SOURCE:-}" ]; then
  sh "$project_dir/scripts/test_vasest_integration.sh" "$KRANBELK_VASEST_SOURCE" "${KRANBELK_VALIDATE_SOURCE:-}"
fi
if [ -n "${KRANBELK_VALIDATE_SOURCE:-}" ]; then
  sh "$project_dir/scripts/test_validate_integration.sh" "$KRANBELK_VALIDATE_SOURCE"
fi
