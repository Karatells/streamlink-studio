#!/bin/sh
# Gives the folders to PUID:PGID and starts the program as this user.
# With "user:" in Docker the container is not root, and the program starts as it is.
set -e
if [ "$(id -u)" = 0 ]; then
  owner="${PUID:-1000}:${PGID:-1000}"
  for dir in "$STUDIO_DATA" "${STUDIO_RECORDINGS:-$STUDIO_DATA/recordings}" "${STUDIO_SAVED:-$STUDIO_DATA/saved}"; do
    mkdir -p "$dir"
    # only when the owner changed: a large library is not walked through at every start
    [ "$(stat -c %u:%g "$dir")" = "$owner" ] || chown -R "$owner" "$dir"
  done
  exec su-exec "$owner" "$@"
fi
exec "$@"
