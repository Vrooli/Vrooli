# Runs only inside the disposable guest after Compute Manager's first boot.
test "$(id -u)" = 0 && test "$(cat /sys/class/dmi/id/product_name)" = VrooliOfflineVerification || exit 1
exec > /run/setup.log 2>&1
set -eu
umask 077
status=initializing
orders=/opt/verification-orders
run=/run/verification-orders
w=/var/tmp/dc-worker-test-guest
pg_started=
pg(){
    pg_bin=$1
    shift
    runuser -u verification-test -- env -i HOME="$run/home" PATH=/usr/bin:/bin \
        LD_PRELOAD="$(cat "$orders/preload")" "$orders/postgres/usr/lib/postgresql/16/bin/$pg_bin" "$@"
}
stop_pg(){
    if [ -n "$pg_started" ]; then
        pg pg_ctl -D "$run/db/data" -w -t 15 -m fast stop
        pg_started=
    fi
}
report(){ printf '<3>VMTEST %s\n' "$*" >/dev/kmsg; }
finish(){
    rc=$?
    trap - EXIT
    if [ "$rc" -ne 0 ]; then
        report "FAILED $status rc=$rc"
        stop_pg || true
        if [ -n "${group:-}" ] && [ -f "$group/memory.events" ]; then
            report "worker-stopped peak_kib=$(($(cat "$group/memory.peak")/1024)) high_events=$(awk '/^high /{print $2}' "$group/memory.events") oom=$(awk '/^oom_kill /{print $2}' "$group/memory.events")"
        fi
        grep -Ei 'failed|refused|denied|cannot|error|not found|no such|invalid|not permitted|missing|available|unrecognized' /run/setup.log |grep -ivE '(key|token|certificate|auth|eyJ|proof|password)' |tail -6 |cut -c1-100 |while IFS= read -r line; do report "$line";done
        systemctl poweroff --no-block
    fi
}
trap finish EXIT
status=timer
test "$(cat /proc/1/comm)" = systemd
test "$(systemctl is-active vrooli-expiry.timer)" = active
test "$(systemctl is-enabled vrooli-expiry.timer)" = enabled
test "$(systemctl show -p NextElapseUSecRealtime --value vrooli-expiry.timer)" != ''
grep -Eq '^ssh-ed25519 [A-Za-z0-9+/=]+$' /root/.ssh/authorized_keys
test -z "$(ls /sys/class/net |grep -Ev '^(lo|isolated0)$' || true)"
test -z "$(ip route show default)"
test -z "$(ip -6 route show default)"
test "$(wc -l < /proc/swaps)" -eq 1
report "boot-ready $(. /etc/os-release; echo "$ID-$VERSION_ID") PID1=systemd kernel=$(uname -r) cpu=$(nproc) mem_kib=$(awk '/^MemTotal:/{print $2}' /proc/meminfo) nic=none dummy=isolated0 default-route=none swap=none"
report "shutdown-timer active enabled deadline=$(systemctl show -p NextElapseUSecRealtime --value vrooli-expiry.timer)"
status=mount
mkdir -p /mnt/verification
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-id/virtio-vrooli-fixtures /mnt/verification
status=extract
tar --skip-old-files -C / -xf /mnt/verification/guest.tar
install -m 0600 /mnt/verification/capacity.json /var/tmp/dc-worker-test-guest/capacity.json
install -m 0600 /mnt/verification/target.test /var/tmp/dc-worker-test-guest/target.test
if [ -s /mnt/verification/checkout.tar ]; then
    status=stage-checkout
    mkdir -p "$orders"
    mount -t tmpfs -o size=416M,nosuid,nodev,noswap,mode=0755 tmpfs "$orders"
    tar --no-same-owner -C "$orders" -xpf /mnt/verification/checkout.tar
    mount -o remount,ro,nodev,nosuid "$orders"
fi
umount /mnt/verification
status=dependencies
ldconfig
for exe in /var/tmp/dc-worker-test-guest/release/verification/runtime/dedicated/node /var/tmp/dc-worker-test-guest/release/verification/runtime/dedicated/chrome-headless-shell-linux64/chrome-headless-shell; do
    if ldd "$exe" |grep -q 'not found'; then
        ldd "$exe" |awk '/not found/{print "missing library " $1}'
        exit 1
    fi
done
if test -r /proc/sys/kernel/apparmor_restrict_unprivileged_userns && [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" = 1 ]; then
    apparmor_parser -r /etc/apparmor.d/vrooli-bubblewrap
fi
status=account
useradd -m -u 1907 -s /usr/sbin/nologin verification-test
install -d /etc/systemd/system/user@1907.service.d
printf '[Service]\nDelegate=cpu memory pids\n' > /etc/systemd/system/user@1907.service.d/delegate.conf
systemctl daemon-reload
systemctl start user@1907.service
status=containment
systemctl set-property --runtime user-1907.slice CPUQuota=150% MemoryHigh=384M MemoryMax=768M MemorySwapMax=0 TasksMax=320
group=/sys/fs/cgroup/user.slice/user-1907.slice
test "$(cat "$group/memory.max")" = 805306368
test "$(cat "$group/memory.high")" = 402653184
test "$(cat "$group/memory.swap.max")" = 0
test "$(cat "$group/pids.max")" = 320
test "$(awk '{ print $1/$2 }' "$group/cpu.max")" = 1.5
# Exercise memory.high on a small sibling before the service is admitted.
# A sustained 224 MiB threshold slowed Chromium beyond the capture budget.
status=pressure-probe
systemd-run --quiet --wait --collect --pipe --slice=user-1907.slice \
    -p User=verification-test -p NoNewPrivileges=yes -p MemoryMax=128M \
    -p MemoryHigh=64M -p MemorySwapMax=0 -p TasksMax=16 -p CPUQuota=100% \
    -p RuntimeMaxSec=25s -- /usr/bin/python3 -I -S -c 'pages=bytearray(64<<20)'
test "$(awk '/^high /{print $2}' "$group/memory.events")" -gt 0
report "pressure recovered sibling_mib=64 sibling_high_mib=64 sibling_max_mib=128"
status=user-bus
test -S /run/user/1907/bus
test -S /run/user/1907/systemd/private
status=worker-tree
test -c /dev/virtio-ports/org.vrooli.review
chown 1907:1907 /dev/virtio-ports/org.vrooli.review
chmod 0600 /dev/virtio-ports/org.vrooli.review
chown -R 1907:1907 /var/tmp/dc-worker-test-guest
chmod 0700 /var/tmp/dc-worker-test-guest /var/tmp/dc-worker-test-guest/release
status=ephemeral-disk
# Only the newly created, blank and serial-pinned guest volume is writable.
scratch=/dev/disk/by-id/virtio-vrooli-ephemeral
test -b "$scratch"
test "$(blockdev --getsize64 "$scratch")" = 134217728
cmp -n 134217728 "$scratch" /dev/zero
test ! -e /dev/mapper/vrooli-state
systemd-cryptsetup attach vrooli-state "$scratch" /dev/urandom plain,cipher=aes-xts-plain64,size=512,hash=plain,headless
state=/var/tmp/dc-worker-test-guest/state
status=ephemeral-filesystem
mkfs.ext4 -q -m 0 /dev/mapper/vrooli-state
mkdir "$state"
mount -t ext4 -o nosuid,nodev,noexec /dev/mapper/vrooli-state "$state"
rmdir "$state/lost+found"
chown 1907:1907 "$state"
chmod 0700 "$state"
report "state attached scratch_mib=128 ephemeral=dm-crypt filesystem=ext4 cpu=150% memory_high_mib=384 memory_max_mib=768 tasks_max=320"
report "worker service-user=1907 cgroups=$(stat -fc %T /sys/fs/cgroup) disk_kib=$(df -Pk /var/tmp/dc-worker-test-guest|awk 'NR==2{print $4}')"
set -- HOME=/home/verification-test XDG_RUNTIME_DIR=/run/user/1907 \
    DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1907/bus GOMAXPROCS=2 \
    VROOLI_VERIFICATION_GUEST_LPBS=1 VROOLI_REVIEWED_CAPACITY_TEST="$w/capacity.json" \
    VROOLI_DEDICATED_VERIFICATION_FIXTURE="$w"
if [ -d "$orders" ]; then
    status=checkout-runtime
    mkdir "$run"
    mount -t tmpfs -o size=256M,nosuid,nodev,noswap,mode=0700,uid=1907,gid=1907 tmpfs "$run"
    install -d -m 0700 -o 1907 -g 1907 "$run/db" "$run/tmp" "$run/home"
    status=install-client
    runuser -u verification-test -- env -i HOME="$run/home" PATH=/usr/bin:/bin sh "$orders/client/verification/install.sh"
    status=postgres-bootstrap
    pg initdb -D "$run/db/data" --username=journey --no-locale --encoding=UTF8 --auth-local=trust --auth-host=reject --no-sync
    pg pg_ctl -D "$run/db/data" -w -t 20 -l "$run/db/log" \
        -o "-c listen_addresses='' -k $run/db -c shared_buffers=16MB -c jit=off -c max_connections=20" start
    pg_started=yes
    test -S "$run/db/.s.PGSQL.5432"
    test -z "$(ss -Hntl 'sport = :5432')"
    report "checkout started socket-only Postgres16 test peers SDK client=$(cat "$orders/client.sha256")"
    set -- "$@" TMPDIR="$run/tmp" PATH="$w/release/verification/runtime/dedicated:/usr/bin:/bin" \
      VROOLI_DEDICATED_JOURNEY_DIR="$orders/landing-page-business-suite/api/journeytest" \
      VROOLI_QUALIFIED_CLIENT_SHA256="$(cat "$orders/client.sha256")" \
      VROOLI_INSTALLED_VERIFICATION_CLIENT="$run/home/.local/bin/device-control-verification" \
      VROOLI_X402_SDK_DIR="$orders/sdk"
else
    set -- "$@" TMPDIR=/var/tmp PATH=/usr/bin:/bin VROOLI_DEDICATED_JOURNEY_DIR="$w"
fi
status=checkout
cd "$w"
if ! runuser -u verification-test -- env -i "$@" "$w/checkout.test" -test.v -test.run '^TestIsolatedCheckout$' -test.timeout=120s > /run/probe.log 2>&1; then
    grep -E '(Error:|Error Trace:|^--- FAIL|permission denied|not found|missing|refused|failed|required|unavailable|^bwrap:|^=== RUN|READY |not permitted|cannot |^fatal|^panic)' /run/probe.log |grep -ivE '(key|token|certificate|auth|eyJ|proof|password|secret|cookie)' |tail -20 |cut -c1-160 |while IFS= read -r line; do report "$line";done
    exit 1
fi
grep -F -- '--- PASS: TestIsolatedCheckout (' /run/probe.log >/dev/null
grep 'READY ' /run/probe.log |cut -c1-192 |while IFS= read -r line; do report "$line";done
status=pressure
peak=$(($(cat "$group/memory.peak")/1024))
cpu=$(awk '/^nr_throttled /{print $2}' "$group/cpu.stat")
high=$(awk '/^high /{print $2}' "$group/memory.events")
oom=$(awk '/^oom_kill /{print $2}' "$group/memory.events")
report "worker-finished peak_kib=$peak oom=$oom high_events=$high cpu_throttled=$cpu"
test "$oom" = 0 && test "$peak" -le 786432 || exit 1
test "$cpu" -gt 0 && test "$high" -gt 0 || exit 1
status=closed
if [ -n "$pg_started" ]; then
    stop_pg
    test ! -e "$run/db/.s.PGSQL.5432"
    umount "$run"
    umount "$orders"
    rmdir "$orders" "$run"
    report "checkout retired socket, disposable database, clients and SDK removed"
fi
systemctl stop user@1907.service
test -z "$(pgrep -u 1907 || true)"
# The guest is responsible for its own cleanup before the host stops it.
# The payload ISO never contained the generated state or buyer artifacts.
status=retire-worker
cd /
test "$(id -u verification-test)" = 1907
test -n "$(find "$state" -name checks.sqlite -type f -size +0c -print -quit)"
umount "$state"
systemd-cryptsetup detach vrooli-state
test ! -e /dev/mapper/vrooli-state
if grep -aFq 'SQLite format 3' "$scratch" || blkid -p "$scratch"; then exit 1; fi
report "state detached scratch opaque without mapping"
find /var/tmp/dc-worker-test-guest /home/verification-test -xdev -delete
test ! -e /var/tmp/dc-worker-test-guest
test ! -e /home/verification-test
status=persistent-timer
install -d -m 0700 /var/lib/verification-reboot
cd /var/lib/verification-reboot
cat /proc/sys/kernel/random/boot_id > first-boot
systemctl show -p NextElapseUSecRealtime --value vrooli-expiry.timer > deadline
sha256sum /root/.ssh/authorized_keys /etc/systemd/system/vrooli-expiry.service /etc/systemd/system/vrooli-expiry.timer > expected
cat > second-boot <<'SECOND'
set -eu
test "$(cat /sys/class/dmi/id/product_name)" = VrooliOfflineVerification
cd /var/lib/verification-reboot
trap 'echo "<3>VMTEST FAILED reboot" >/dev/kmsg' EXIT
test "$(cat /proc/sys/kernel/random/boot_id)" != "$(cat first-boot)"
sha256sum --quiet -c expected
test "$(systemctl is-active vrooli-expiry.timer)" = active
test "$(systemctl is-enabled vrooli-expiry.timer)" = enabled
test "$(systemctl show -p NextElapseUSecRealtime --value vrooli-expiry.timer)" = "$(cat deadline)"
test ! -e /dev/mapper/vrooli-state
test ! -e /opt/verification-orders
test ! -e /run/verification-orders
test -b /dev/disk/by-id/virtio-vrooli-ephemeral
test ! -e /var/tmp/dc-worker-test-guest
test ! -e /home/verification-test
test -z "$(pgrep -u 1907 || true)"
test -z "$(ls /sys/class/net |grep -Ev '^(lo|isolated0)$' || true)"
trap - EXIT
echo "<3>VMTEST reboot-verified new boot, same onboarding key and UTC timer, worker and private state absent" >/dev/kmsg
echo "<3>VMTEST all-tests-passed time=$(date -u +%s)" >/dev/kmsg
SECOND
cat >/etc/systemd/system/verification-reboot.service <<'UNIT'
[Unit]
Description=Check private guest cleanup and persistent expiry across one restart
After=local-fs.target vrooli-expiry.timer
[Service]
Type=oneshot
ExecStart=/bin/sh /var/lib/verification-reboot/second-boot
[Install]
WantedBy=multi-user.target
UNIT
systemctl enable verification-reboot.service
report "restarting disposable guest with original deadline intact"
systemctl reboot --no-block
