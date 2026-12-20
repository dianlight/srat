#!/bin/sh
# Validated manifest patch helper.
#
# Usage:
#   manifest-patch.sh <manifest.json> <jq-filter> [jq args...]
#
# Behavior:
#   1. Applies the jq filter to a COPY of the manifest.
#   2. Validates the result (jq empty + case count preserved unless the filter
#      intentionally changes it).
#   3. Moves the validated copy over the original atomically.
#
# Never overwrite a manifest with unvalidated jq output.
set -eu

MANIFEST=${1:?usage: manifest-patch.sh <manifest.json> <jq-filter> [jq args...]}
FILTER=${2:?usage: manifest-patch.sh <manifest.json> <jq-filter> [jq args...]}
shift 2 || true

TMP="$MANIFEST.patch.$$"
trap 'rm -f "$TMP"' EXIT INT TERM

# 1. patch a copy
jq "$@" "$FILTER" "$MANIFEST" >"$TMP" || {
	echo "ERROR: jq failed; manifest untouched" >&2; exit 1
}

# 2. validate: must parse and keep the original case count
jq empty "$TMP" || {
	echo "ERROR: patched manifest is not valid JSON; manifest untouched" >&2; exit 1
}
OLD=$(jq '.cases | length' "$MANIFEST" 2>/dev/null || echo 0)
NEW=$(jq '.cases | length' "$TMP" 2>/dev/null || echo -1)
if [ "$OLD" != "$NEW" ]; then
	echo "ERROR: case count changed ($OLD -> $NEW); manifest untouched" >&2
	exit 1
fi

# 3. atomic move
mv "$TMP" "$MANIFEST"
echo "OK: manifest patched and validated ($NEW cases)"
