#!/usr/bin/env bash
set -euo pipefail

ROOT="${TEST_ROOT:-/mnt/cephfs/smartdiff-fixtures}"
SRC_BASE="/tmp/smartdiff-seed"

rm -rf "$SRC_BASE" "$ROOT"
mkdir -p "$SRC_BASE/dir-a/sub-a" "$SRC_BASE/dir-b"

printf 'alpha\n' > "$SRC_BASE/dir-a/file-1.txt"
printf 'beta\n' > "$SRC_BASE/dir-a/sub-a/file-2.txt"
printf 'gamma\n' > "$SRC_BASE/dir-b/file-3.txt"

# Use rsync to simulate copy/sync-style test workflows.
rsync -a "$SRC_BASE/" "$ROOT/"

echo "Seed data prepared under $ROOT"

