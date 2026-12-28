#!/usr/bin/env bash
# Qualify the diskless Linux guest boundary before adding any shopper actions.
# Only the signed distribution kernel, static BusyBox and our own init enter
# the guest. There is no virtual NIC, host filesystem, app or credential.
set -euo pipefail
kernel=${1:?provide a trusted readable distribution kernel}
[[ -f "$kernel" && -r "$kernel" && -r /dev/kvm && -w /dev/kvm ]]
kernel=$(realpath "$kernel")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work"/root/{bin,dev,proc,sys,tmp}
cp "$(command -v busybox)" "$work/root/bin/busybox"
cp "$(dirname "$0")/probe.init" "$work/root/init"
chmod 755 "$work/root/init"
(cd "$work/root"; find . -print0 | cpio --quiet --null -o --format=newc) > "$work/initrd"
cd "$work"
sha256sum "$kernel" initrd
previous=
for run in 1 2; do
  env -i PATH=/usr/bin:/bin HOME="$work" timeout 45s qemu-system-x86_64 \
    -machine q35,accel=kvm -cpu host -smp 1 -m 384M -no-reboot \
    -nodefaults -no-user-config -display none -nic none -monitor none \
    -sandbox on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny \
    -serial "file:serial-$run" -kernel "$kernel" -initrd initrd \
    -append "console=ttyS0 quiet panic=1"
  receipt=$(tr -d '\r' <"serial-$run" | grep -Ex 'fresh and offline [a-f0-9-]{36}')
  [[ -n "$receipt" && "$receipt" != "$previous" ]]
  echo "$receipt"
  previous=$receipt
done
