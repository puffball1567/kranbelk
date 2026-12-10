#!/bin/sh
set -eu

# Keep text output: govulncheck's JSON/SARIF/VEX modes return success even when
# findings exist. A gate must preserve the scanner's normal failure status.
scanner_version=v1.9.0
database_url=https://vuln.go.dev
if [ "${1:-}" = --help ]; then
  printf 'usage: sh scripts/check_go_vulnerabilities.sh binary FILE... | source MODULE...\n'
  exit 0
fi
mode=${1:-}
if [ "$#" -gt 0 ]; then shift; fi
case "$mode" in binary|source) ;; *) printf 'expected binary or source mode\n' >&2; exit 2 ;; esac
if [ "$#" -eq 0 ]; then printf 'vulnerability check requires at least one target\n' >&2; exit 2; fi
for target in "$@"; do
  if [ "$mode" = binary ]; then
    if [ ! -f "$target" ]; then printf 'missing binary scan target: %s\n' "$target" >&2; exit 2; fi
  elif [ ! -f "$target/go.mod" ]; then
    printf 'missing source module scan target: %s\n' "$target" >&2; exit 2
  fi
done

scan_dir=$(mktemp -d)
trap 'rm -rf "$scan_dir"' EXIT HUP INT TERM
PATH="$(go env GOROOT)/bin:$PATH"
export PATH
if [ -n "${GOVULNCHECK:-}" ]; then
  scanner=$(command -v "$GOVULNCHECK")
  scanner=$(CDPATH= cd -- "$(dirname -- "$scanner")" && pwd)/$(basename -- "$scanner")
else
  mkdir -p "$scan_dir/bin"
  GOBIN="$scan_dir/bin" go install "golang.org/x/vuln/cmd/govulncheck@$scanner_version"
  scanner="$scan_dir/bin/govulncheck"
fi
if ! "$scanner" -db="$database_url" -version >"$scan_dir/version" 2>&1; then
  cat "$scan_dir/version" >&2
  exit 1
fi
cat "$scan_dir/version"
if ! grep -Fx "Scanner: govulncheck@$scanner_version" "$scan_dir/version" >/dev/null; then
  printf 'scanner version does not match pinned %s\n' "$scanner_version" >&2; exit 1
fi

launch_dir=$(pwd)
failed=0
for target in "$@"; do
  case "$target" in /*) absolute_target=$target ;; *) absolute_target="$launch_dir/$target" ;; esac
  printf 'Checking Go %s: %s\n' "$mode" "$absolute_target"
  if [ "$mode" = binary ]; then
    if "$scanner" -db="$database_url" -mode=binary "$absolute_target"; then :; else failed=1; fi
  else
    # Do not repair or update a module while reporting it as the scanned source.
    if (cd "$absolute_target" && GOFLAGS="${GOFLAGS:-} -mod=readonly" "$scanner" -db="$database_url" ./...); then :; else failed=1; fi
  fi
done
if [ "$failed" -ne 0 ]; then printf 'Go vulnerability checks failed; inspect findings or scanner errors above\n' >&2; exit 1; fi
printf 'Go vulnerability checks passed\n'
