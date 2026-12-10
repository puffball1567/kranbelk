#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
cd "$project_dir"
cli=${KRANBELK_CLI_BINARY:-$test_dir/kranbelk$(go env GOEXE)}
if [ -z "${KRANBELK_CLI_BINARY:-}" ]; then
  "$keika_command" build -o "$cli" cmd/kranbelk/main.km
fi
mkdir -p "$test_dir/library" "$test_dir/checks"
cp LICENSE kranbelk.km go.mod kinmokusei.lock kinmokusei.toml "$test_dir/library/"
cp tests/request_generator/*_test.go "$test_dir/checks/"
"$cli" new "$test_dir/app" --module example.com/request-generator
cd "$test_dir/app"
"$keika_command" deps remove github.com/puffball1567/kranbelk
"$keika_command" deps add --offline --replace ../library github.com/puffball1567/kranbelk@v0.1.0
"$cli" make request Reports/Create --fields 'title:string,count:int,total:int64,id:uint64,score:float64,active:boolean'
"$cli" make request Counters --fields 'count:int'
"$cli" make request Search --source query --fields 'term:string,limit:int,total:int64,id:uint64,ratio:float64,active:boolean'
"$cli" make request Draft --source form --fields 'title:string,count:int,total:int64,id:uint64,ratio:float64,active:bool'
"$cli" make request Item --source uri --fields 'id:uint64,part:int,active:boolean,ratio:float64,title:string'
"$cli" make request Label --source query --fields 'name:string'
"$keika_command" check app/requests/reports/create_request.km
"$keika_command" check app/requests/counters_request.km
cp "$project_dir/tests/fixtures/generated_request.km" tests/generated-request.km
cp "$project_dir/tests/fixtures/generated_request_sources.km" tests/request-sources.km
"$keika_command" build -o "$test_dir/request-fixture" tests/generated-request.km
GIN_MODE=release "$test_dir/request-fixture"
"$keika_command" build -o "$test_dir/request-sources" tests/request-sources.km
GIN_MODE=release "$test_dir/request-sources"
cd "$test_dir/checks"
go mod init example.com/request-generator-checks >/dev/null
go mod edit -go=1.25
KRANBELK_CLI_BINARY="$cli" go test -v -timeout 2m ./...
if [ "${KRANBELK_RACE:-0}" = "1" ]; then
  KRANBELK_CLI_BINARY="$cli" go test -race -timeout 2m ./...
fi
