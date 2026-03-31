#!/usr/bin/env bash
set -euo pipefail

POOL_DATA="cephfs_data"
POOL_META="cephfs_metadata"
FS_NAME="cephfs"
PG_NUM="8"

wait_for_ceph() {
  local retries=120
  local delay=2
  local i

  for ((i=1; i<=retries; i++)); do
    if ceph -s >/dev/null 2>&1; then
      return 0
    fi
    sleep "$delay"
  done

  echo "Ceph is not ready after waiting ${retries} attempts" >&2
  return 1
}

create_pool_if_missing() {
  local pool_name="$1"
  if ! ceph osd pool ls | grep -Fxq "$pool_name"; then
    ceph osd pool create "$pool_name" "$PG_NUM"
  fi
}

wait_for_ceph

create_pool_if_missing "$POOL_DATA"
create_pool_if_missing "$POOL_META"

if ! ceph fs ls | grep -q "name: ${FS_NAME}"; then
  ceph fs new "$FS_NAME" "$POOL_META" "$POOL_DATA"
fi

echo "CephFS bootstrap completed"
ceph fs ls

