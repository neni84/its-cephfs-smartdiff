#!/usr/bin/env bash
set -euo pipefail

TOOL="/usr/local/bin/its-cephfs-smartdiff"
ARTIFACTS_DIR="${ARTIFACTS_DIR:-/workspace/artifacts}"
DB_PATH="${DB_PATH:-${ARTIFACTS_DIR}/its-cephfs-smartdiff.db}"
ROOT_PATH="${TEST_ROOT:-/mnt/cephfs/smartdiff-fixtures}"
DIFF_TXT="${ARTIFACTS_DIR}/diff.txt"
DIFF_JSON="${ARTIFACTS_DIR}/diff.json"
DIFF_SUMMARY_JSON="${ARTIFACTS_DIR}/diff-summary.json"
SCAN_OLD_JSON="${ARTIFACTS_DIR}/scan-old.json"
SCAN_NEW_JSON="${ARTIFACTS_DIR}/scan-new.json"

mkdir -p "$ARTIFACTS_DIR"

/workspace/scripts/mount-cephfs.sh auto
/workspace/scripts/prepare-test-data.sh

rm -f "$DB_PATH"

"$TOOL" scan run --db "$DB_PATH" --name scan-old --root "$ROOT_PATH" --json > "$SCAN_OLD_JSON"

# Mutate data set: added + modified + deleted changes.
printf 'beta-modified\n' > "$ROOT_PATH/dir-a/sub-a/file-2.txt"
rm -f "$ROOT_PATH/dir-b/file-3.txt"
mkdir -p "$ROOT_PATH/dir-c"
printf 'delta\n' > "$ROOT_PATH/dir-c/file-4.txt"

"$TOOL" scan run --db "$DB_PATH" --name scan-new --root "$ROOT_PATH" --json > "$SCAN_NEW_JSON"
DIFF_OUTPUT="$("$TOOL" diff --db "$DB_PATH" --old-name scan-old --new-name scan-new)"
"$TOOL" diff --db "$DB_PATH" --old-name scan-old --new-name scan-new --json > "$DIFF_JSON"
"$TOOL" diff --db "$DB_PATH" --old-name scan-old --new-name scan-new --summary-only --json > "$DIFF_SUMMARY_JSON"

printf '%s\n' "$DIFF_OUTPUT"
printf '%s\n' "$DIFF_OUTPUT" > "$DIFF_TXT"

grep -Eq '"added"[[:space:]]*:[[:space:]]*[1-9][0-9]*' "$DIFF_SUMMARY_JSON"
grep -Eq '"modified"[[:space:]]*:[[:space:]]*[1-9][0-9]*' "$DIFF_SUMMARY_JSON"
grep -Eq '"deleted"[[:space:]]*:[[:space:]]*[1-9][0-9]*' "$DIFF_SUMMARY_JSON"

echo "Functional test completed successfully"
echo "Artifacts written to $ARTIFACTS_DIR"

