#!/bin/sh
# Prints what CHANGELOG.md says of a version, such as 0.1.0: a release's notes. There is
# no release of a version it does not name.
set -eu
cd "$(dirname "$0")/.."

notes=$(awk -v heading="## [$1]" '/^## / { found = index($0, heading) == 1; next } found' CHANGELOG.md)
[ "$(printf %s "$notes" | tr -d '[:space:]')" ] || { echo "CHANGELOG.md says nothing under ## [$1]" >&2; exit 1; }
printf '%s\n' "$notes" | sed '/./,$!d'
