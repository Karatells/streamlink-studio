#!/usr/bin/env bash
# Prints the description of a build. The panel shows it before an update.
#   release-notes.sh nightly BEFORE SHA   what this push adds to "Unreleased" in CHANGELOG.md, then the rest of it
#   release-notes.sh tag v1.2.0[-beta.1]  the section of the version, or "Unreleased" if there is none yet
set -euo pipefail

section() { awk -v v="$1" '$1 == "##" && $2 == v {on=1; next} /^## / {on=0} on'; }

if [ "$1" = tag ]; then
  notes=$(section "${2%%-*}" < CHANGELOG.md)
  [ -n "$notes" ] || notes=$(section Unreleased < CHANGELOG.md)
  printf '%s\n' "$notes"
  exit
fi

before=$2 sha=$3
items() { git show "$1:CHANGELOG.md" 2>/dev/null | section Unreleased | grep '^- ' || true; }
now=$(items "$sha")
old=$(items "$before")
new=$(grep -vxF -e "$old" <<< "$now" || true)
[ -n "$old" ] || new=$now
earlier=$(if [ -n "$old" ]; then grep -xF -e "$old" <<< "$now" || true; fi)
# nothing written for users: the titles of the commits say what changed
[ -n "$new" ] || new=$(git log --format='- %s' "$before..$sha" 2>/dev/null || true)
last=$(git describe --tags --abbrev=0 --match 'v*' --exclude '*-*' "$sha" 2>/dev/null || true)

[ -z "$new" ] || printf '### New in this build\n\n%s\n\n' "$new"
[ -z "$earlier" ] || printf '### Added earlier%s\n\n%s\n\n' "${last:+ since $last}" "$earlier"
printf 'Automatic build of main @ %s\n' "${sha:0:7}"
