#!/bin/sh
set -eu
printf 'vasest invoked\n' > "$KRANBELK_VASEST_MARKER"
exit "${KRANBELK_VASEST_EXIT:-0}"
