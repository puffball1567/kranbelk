#!/bin/sh
set -eu
project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
cd "$project_dir"
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
keika_command=${KEIKA:-keika}
"$keika_command" check tests/profiling_browser/main.km
"$keika_command" build -o "$test_dir/profile-browser" tests/profiling_browser/main.km
node tests/profiling_browser/browser_test.mjs "$test_dir/profile-browser" "${KRANBELK_CHROME:-google-chrome}" "${KRANBELK_BROWSER_ARTIFACTS:-$test_dir/screenshots}"
