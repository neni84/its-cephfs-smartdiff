#!/usr/bin/env bash
set -euo pipefail

MOUNT_MODE="${1:-auto}"
MOUNT_POINT="${MOUNT_POINT:-/mnt/cephfs}"
MON_ADDR="${MON_ADDR:-127.0.0.1}"
MON_PORT="${MON_PORT:-6789}"
FS_NAME="${CEPHFS_NAME:-cephfs}"

mkdir -p "$MOUNT_POINT"

if mountpoint -q "$MOUNT_POINT"; then
  exit 0
fi

# Wait until client credentials are available.
for i in $(seq 1 60); do
  if ceph auth get-key client.admin >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

ADMIN_KEY="$(ceph auth get-key client.admin)"

mount_kernel() {
  mount -t ceph "${MON_ADDR}:${MON_PORT}:/" "$MOUNT_POINT" -o "name=admin,secret=${ADMIN_KEY},mds_namespace=${FS_NAME},_netdev"
}

mount_fuse() {
  ceph-fuse -n client.admin --client_fs "$FS_NAME" "$MOUNT_POINT"
}

case "$MOUNT_MODE" in
  kernel)
    mount_kernel
    ;;
  fuse)
    mount_fuse
    ;;
  auto)
    if ! mount_kernel; then
      echo "Kernel mount failed, falling back to ceph-fuse" >&2
      mount_fuse
    fi
    ;;
  *)
    echo "Invalid mount mode: $MOUNT_MODE (use: auto|kernel|fuse)" >&2
    exit 2
    ;;
esac

echo "CephFS mounted at $MOUNT_POINT"

