#!/usr/bin/env bash
# Run inside WSL as root while Dukou's headless NFS service is running:
#   wsl.exe -d Ubuntu-24.04 -u root -- bash /mnt/c/.../scripts/wsl-nfs-check.sh WINDOWS_HOST_IP [v3|v4|both|auto3|auto4]
# The address is the Windows host as seen from WSL (the default route gateway).
set -euo pipefail

host="${1:?usage: wsl-nfs-check.sh HOST_IP [v3|v4|both|auto3|auto4]}"
mode="${2:-both}"
mountpoint_dir="/mnt/dukou-nfs-check"
mkdir -p "$mountpoint_dir"

echo "== network =="
ip route | head -4
command -v mount.nfs
command -v rpcinfo || true
ss -lntu | grep -E ':(111|2049)\b' || true
timeout 3 bash -c "exec 3<>/dev/tcp/$host/2049" && echo "host 2049 reachable" || echo "host 2049 unreachable"

run_one() {
  local label="$1" opts="$2"
  echo "== $label mount ($opts) =="
  if mountpoint -q "$mountpoint_dir"; then umount "$mountpoint_dir"; fi
  if ! mount -t nfs -o "$opts" "$host:/" "$mountpoint_dir"; then
    echo "$label mount FAILED"
    return 1
  fi
  echo "$label mount OK"
  find "$mountpoint_dir" -maxdepth 2 -printf '%y %s %P\n' | sort | head -30
  echo "-- file content --"
  cat "$mountpoint_dir/使用说明.txt"
  echo "-- read-only probe --"
  if touch "$mountpoint_dir/__dukou_write_probe" 2>/dev/null; then
    echo "ERROR: write unexpectedly succeeded"
    rm -f "$mountpoint_dir/__dukou_write_probe"
    umount "$mountpoint_dir"
    return 1
  else
    echo "write rejected as expected"
  fi
  echo "-- hidden file probe --"
  if test -e "$mountpoint_dir/.env"; then
    echo "ERROR: hidden .env visible"
    umount "$mountpoint_dir"
    return 1
  fi
  echo "hidden .env not visible"
  umount "$mountpoint_dir"
  echo "$label PASS"
}

case "$mode" in
  v3) run_one NFSv3 "vers=3,proto=tcp,port=2049,mountport=2049,nolock" ;;
  v4) run_one NFSv4 "vers=4,proto=tcp,port=2049" ;;
  both)
    run_one NFSv3 "vers=3,proto=tcp,port=2049,mountport=2049,nolock"
    run_one NFSv4 "vers=4,proto=tcp,port=2049"
    ;;
  auto3)
    echo "== NFSv3 via portmapper =="
    rpcinfo -p "$host" || true
    run_one NFSv3 "vers=3,proto=tcp,nolock"
    ;;
  auto4)
    echo "== NFSv4 without an explicit port =="
    run_one NFSv4 "vers=4,proto=tcp"
    ;;
  *) echo "unknown mode $mode"; exit 2 ;;
esac
