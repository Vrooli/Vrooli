//go:build compute_qualification

package instance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The provider receives this exact script in its synthetic create body. It
// executes only inside a new user and network namespace with disposable /etc
// and /root, no host state or bus, and a fake service manager. Never fall back
// to running guest boot code against the host.
func qualifyFirstBoot(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	helper := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
set -eu
echo "$*" >> /run/actions
case "$*" in
 'daemon-reload') ;;
 'enable --now vrooli-expiry.timer') test -s /etc/systemd/system/vrooli-expiry.timer ;;
 'is-active --quiet vrooli-expiry.timer') test "$MODE" != no_timer ;;
 'start vrooli-expiry.service') test "$MODE" = expired ;;
 *) exit 99 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ready", "no_timer", "bad_clock", "expired"} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cmd := exec.CommandContext(ctx, "bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--uid", "0", "--gid", "0",
			"--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
			"--symlink", "usr/sbin", "/sbin", "--tmpfs", "/tmp", "--ro-bind", helper, "/usr/bin/systemctl", "--tmpfs", "/root", "--tmpfs", "/run", "--dir", "/etc/systemd/system",
			"--proc", "/proc", "--dev", "/dev", "--clearenv", "--setenv", "PATH", "/run:/usr/bin", "--setenv", "MODE", mode, "/bin/sh", "-eu", "-c", `
cat > /run/boot
test "$(id -u)" = 0
test ! -e /run/systemd/private
test "$(wc -l < /proc/net/route)" -eq 1
if [ "$MODE" = expired ]; then
    printf '#!/bin/sh\necho 4102444800\n' > /run/date
    chmod 0700 /run/date
fi
if [ "$MODE" = bad_clock ]; then
    printf '#!/bin/sh\necho unavailable\n' > /run/date
    chmod 0700 /run/date
fi
if [ "$MODE" = ready ]; then
    sh /run/boot
    sh /run/boot
    test "$(stat -c %a /root/.ssh)" = 700
    test "$(stat -c %a /root/.ssh/authorized_keys)" = 600
    test "$(wc -l < /root/.ssh/authorized_keys)" -eq 1
    grep -q '^ssh-ed25519 ' /root/.ssh/authorized_keys
    systemd-analyze calendar "$(sed -n 's/^OnCalendar=//p' /etc/systemd/system/vrooli-expiry.timer)" >/dev/null
    systemd-analyze verify --man=no --generators=no --recursive-errors=no /etc/systemd/system/vrooli-expiry.timer /etc/systemd/system/vrooli-expiry.service
    grep -q '^AccuracySec=1s$' /etc/systemd/system/vrooli-expiry.timer
    grep -q '^Persistent=true$' /etc/systemd/system/vrooli-expiry.timer
    grep -q '^ExecStart=/sbin/shutdown -h now$' /etc/systemd/system/vrooli-expiry.service
    test "$(grep -c '^is-active --quiet vrooli-expiry.timer$' /run/actions)" -eq 2
else
    if sh /run/boot; then exit 1; fi
    test ! -f /root/.ssh/authorized_keys
    if [ "$MODE" = expired ]; then
        grep -q '^start vrooli-expiry.service$' /run/actions
    else
        grep -q '^is-active --quiet vrooli-expiry.timer$' /run/actions
    fi
fi
echo "guest check passed"
`)
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil || strings.TrimSpace(string(out)) != "guest check passed" {
			t.Fatalf("isolated first boot %s: %v %s", mode, err, out)
		}
		t.Logf("isolated Linux first boot: %s. No host bus or network route. Simulated service manager", mode)
	}
}
