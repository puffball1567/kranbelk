#!/bin/sh
set -eu
: "${KRANBELK_MIGRATE_TRACE:?}"
printf '%s\n' "$@" > "$KRANBELK_MIGRATE_TRACE"
