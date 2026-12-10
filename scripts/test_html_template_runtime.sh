#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
keika_command=${KEIKA:-keika}
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
case "${KRANBELK_HTML_RUNTIME_EXPECT:-}" in
  allow|deny) ;;
  *) echo 'KRANBELK_HTML_RUNTIME_EXPECT must be allow or deny' >&2; exit 1 ;;
esac
mkdir -p "$test_dir/library" "$test_dir/app"
cp "$project_dir/LICENSE" "$test_dir/app/"
cp "$project_dir/kranbelk.km" "$project_dir/go.mod" "$project_dir/kinmokusei.toml" "$project_dir/kinmokusei.lock" "$project_dir/LICENSE" "$test_dir/library/"
cp "$project_dir/tests/fixtures/html_template_runtime.km.in" "$test_dir/app/main.km"
cat > "$test_dir/app/go.mod" <<'MOD'
module example.com/html-runtime-guard

go 1.25
MOD
cat > "$test_dir/app/kinmokusei.toml" <<'TOML'
[project]
name = "html-runtime-guard"
version = "0.1.0"
go-module = "example.com/html-runtime-guard"
go-version = "1.25"
[package]
entry = "main.km"
min-kinmokusei = "0.4.10"
backend = "go"
license = "Apache-2.0"
[target]
cgo = "disabled"
[dependencies]
"github.com/puffball1567/kranbelk" = "v0.1.0"
[imports]
"kranbelk" = "github.com/puffball1567/kranbelk"
[replace]
"github.com/puffball1567/kranbelk" = "../library"
TOML
cd "$test_dir/app"
"$keika_command" deps lock
"$keika_command" check main.km
"$keika_command" run main.km
