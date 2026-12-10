#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}

mkdir -p "$test_dir/library"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cd "$project_dir"
"$keika_command" build -o "$test_dir/kranbelk" cmd/kranbelk/main.km
"$test_dir/kranbelk" new "$test_dir/app" --module example.com/kranbelk-seeding-example --preset api
cd "$test_dir/app"
cat >> kinmokusei.toml <<EOF

[replace]
"github.com/puffball1567/kranbelk" = "../library"

[go.dependencies]
"modernc.org/sqlite" = "v1.41.0"
EOF
"$test_dir/kranbelk" make seeder Accounts
cp "$project_dir/examples/seeding/accounts_seeder.km.in" database/seeders/accounts_seeder.km
cp "$project_dir/examples/seeding/main.km.in" database/seeders/main.km
cp "$project_dir/examples/seeding/test_database.km.in" database/seeders/test_database.km
"$keika_command" deps lock
"$keika_command" check database/seeders/main.km
"$keika_command" check database/seeders/test_database.km
"$keika_command" run database/seeders/test_database.km
first=$(KRANBELK_SEED_DSN="$test_dir/seed.db" "$test_dir/kranbelk" db:seed --environment test)
second=$(KRANBELK_SEED_DSN="$test_dir/seed.db" "$test_dir/kranbelk" db:seed --environment test)
if [ "$first" != 'seed accounts: 1' ] || [ "$second" != 'seed accounts: 1' ]; then
  printf 'unexpected SQL seed results: %s / %s\n' "$first" "$second" >&2
  exit 1
fi
if KRANBELK_SEED_DSN="$test_dir/seed.db" "$test_dir/kranbelk" db:seed --environment production; then
  printf 'development seed unexpectedly ran in production\n' >&2
  exit 1
fi
printf 'kranbelk SQL seeding integration ok\n'
