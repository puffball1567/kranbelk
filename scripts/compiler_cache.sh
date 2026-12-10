#!/bin/sh
# Source after preparing a fixture. Dependency snapshots and the selected
# compiler must stay immutable; local Kinmokusei/Go source is hashed per build.
install_test_compiler_cache() {
  mkdir -p "$test_dir/compiled-entrypoints"
  KRANBELK_TEST_REAL_KEIKA=$(command -v "$keika_command")
  KRANBELK_TEST_KEIKA_CACHE="$test_dir/compiled-entrypoints"
  export KRANBELK_TEST_REAL_KEIKA KRANBELK_TEST_KEIKA_CACHE
  go build -buildvcs=false -o "$test_dir/cached-keika.exe" "$project_dir/scripts/compiler_cache/main.go"
  KEIKA="$test_dir/cached-keika.exe"
  export KEIKA
}
