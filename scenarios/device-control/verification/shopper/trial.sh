#!/usr/bin/env bash
# A separate, disposable guest for the desktop trial. No external network,
# interactive monitor or writable host mount reaches the fixture.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(realpath "${1:?work directory}")
cd "$work"
[[ -d base/root ]] || bash "$here/prepare-base.sh" "$work/base" postgresql-16
[[ -d images ]] || bash "$here/../../../scenario-to-desktop/verification/trial/build.sh" "$work/images"
test -x images/run
test -x base/root/usr/lib/postgresql/16/bin/initdb
(cd "$here/../../../landing-page-business-suite/api" && CGO_ENABLED=0 go test -tags trialguest -c -o "$work/site.test" .)
test ! -e base/root/opt/walk.py
install -m755 "$here/desktop.init" base/root/init
mkdir -p base/root/opt/trial
install -Dm644 "$here/../../../landing-page-business-suite/config/variant_space.json" base/root/opt/config/variant_space.json
cp -a images/. base/root/opt/trial/
install -m755 site.test base/root/opt/trial/
truncate -s 5G trial.img
mkfs.ext4 -Fq -d base/root trial.img
env -i PATH=/usr/bin:/bin HOME="$work" TMPDIR="$work" timeout 200s qemu-system-x86_64 \
  -machine q35,accel=kvm -cpu host -smp 2 -m 3072M -no-reboot \
  -nodefaults -no-user-config -display none -nic none -monitor none \
  -sandbox on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny \
  -serial file:trial.log -serial file:trial.events -drive file=trial.img,if=virtio,format=raw,snapshot=on \
  -kernel base/root/boot/vmlinuz-* -append "root=/dev/vda rw init=/init console=ttyS0 quiet panic=1"
grep -F "fresh and offline" trial.log
grep -F "trial completed" trial.log
grep -F "stopped version 1.1.0, admitted 1, opened 0, failed 1" trial.log
grep -F "ready version 1.1.1, admitted 1, opened 1, failed 0" trial.log
python3 - <<'PY'
import json
from pathlib import Path
assert Path('trial.events').stat().st_size < 4096
events=[json.loads(row) for row in Path('trial.events').read_text().splitlines()]
assert [(r['version'], r['event']) for r in events]==[
 ('1.0.0','started'),('1.0.0','applying 2'),('1.1.0','started'),
 ('1.0.0','started'),('1.0.0','failed 2'),('1.0.0','recovered with document'),
 ('1.0.0','applying 3'),('1.1.1','started'),('1.1.1','applying 3'),
 ('1.1.1','opened 3'),('1.1.1','repaired with document')]
print('Confirmed crash recovery, repair, exact installed bytes and retained document.')
PY
