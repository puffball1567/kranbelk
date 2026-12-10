#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
keika_command=${KEIKA:-keika}
status=0
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT HUP INT TERM
cd "$project_dir"

"$keika_command" --version
for name in raw_text native_box safe_generic_json safe_generic_observations staged_input; do
  printf '\nCompiler contract: %s\n' "$name"
  if "$keika_command" check "tests/compiler_contracts/$name.km"; then
    if ! "$keika_command" run "tests/compiler_contracts/$name.km"; then
      printf 'Runtime contract failed: %s\n' "$name" >&2
      status=1
    fi
  else
    status=1
  fi
done

# The replacement APIs must not reopen opaque writes/reflection capabilities.
for name in generic_json generic_binding generic_nil; do
  printf '\nExpected boundary rejection: %s\n' "$name"
  if "$keika_command" check "tests/compiler_contracts/$name.km" >"$test_dir/$name.log" 2>&1; then
    printf 'Unsafe generic boundary unexpectedly accepted: %s\n' "$name" >&2
    status=1
  else
    expected='cannot use T as any'
    if [ "$name" = generic_binding ]; then expected='cannot use *T as any'; fi
    if grep -F "$expected" "$test_dir/$name.log" >/dev/null; then
      printf 'Confirmed: %s\n' "$expected"
    else
      cat "$test_dir/$name.log" >&2
      printf 'Unexpected diagnostic for %s\n' "$name" >&2
      status=1
    fi
  fi
done
exit "$status"
