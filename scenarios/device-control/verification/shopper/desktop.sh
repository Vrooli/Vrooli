#!/usr/bin/env bash
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=$(realpath "$1")
root=$work/root
test ! -e "$root/opt/trial"
cp "$(dirname "$0")"/desktop.init "$root/init"
chmod +x "$root/init"
cp "$(dirname "$0")"/walk.py "$root/opt/"
ln -sfn bash "$root/usr/bin/sh"
cd "$work"
if [[ ! -e root.img ]]; then
 truncate -s 5G root.img
 mkfs.ext4 -Fq -d root root.img
else
 debugfs -w -f - root.img <<'CMDS'
rm /init
write root/init /init
rm /opt/walk.py
write root/opt/walk.py /opt/walk.py
CMDS
fi
env -i PATH=/usr/bin:/bin HOME="$work" TMPDIR="$work" timeout 300s qemu-system-x86_64 \
  -machine q35,accel=kvm -cpu host -smp 2 -m 3072M -no-reboot \
  -nodefaults -no-user-config -display none -nic none -monitor none \
  -sandbox on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny \
  -serial file:boot.log -serial file:captures -drive file=root.img,if=virtio,format=raw,snapshot=on \
  -kernel root/boot/vmlinuz-* -append "root=/dev/vda rw init=/init console=ttyS0 quiet panic=1"
python3 "$here/receipt.py"
