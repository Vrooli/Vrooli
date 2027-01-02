package apppackage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// This runs in a new mount, network, IPC, and PID namespace. No shared PATH,
// source, keyring, network or builder home is present. Keep only the probe
// programs and their system libraries outside the read-only app. The child
// cannot see the directory in which the release check will be written.
const desktopProbe = `
set -eu
"$1" </dev/null >/dev/null 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
status() {
 /bin/curl -q --noproxy '*' --max-time 2 --silent --output /dev/null --write-out '%{http_code}' "$@" "$address"
}
address="http://127.0.0.1:$API_PORT$2"
until first=$(status); do
 kill -0 "$pid" 2>/dev/null || exit 41
 /bin/sleep 0.1
done
[ "$first" = 401 ] || exit 42
[ "$(status --header 'X-Vrooli-Desktop-App-Token: invalid')" = 401 ] || exit 43
[ "$(status --header @/run/header)" = 200 ] || exit 44
kill -0 "$pid" 2>/dev/null || exit 45
kill -TERM "$pid"
wait "$pid" || exit 46
trap - EXIT
`

func (r StartRequest) tryDesktop(ctx context.Context, home, tree string) error {
	if runtime.GOOS != "linux" {
		return errors.New("this target requires an isolated native desktop startup check")
	}
	sandbox, err := exec.LookPath("bwrap")
	if err != nil {
		return errors.New("private desktop startup requires bubblewrap")
	}
	token := rand.Text()
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/tmp", "--tmpfs", "/home/trial", "--ro-bind", tree, "/app",
		"--ro-bind", "/bin/sh", "/bin/sh", "--ro-bind", "/usr/bin/sleep", "/bin/sleep", "--ro-bind", "/usr/bin/curl", "/bin/curl"}
	for _, lib := range []string{"/lib", "/lib64", "/usr/lib", "/usr/lib64", "/etc/ld.so.cache", "/usr/share/zoneinfo", "/etc/localtime"} {
		args = append(args, "--ro-bind-try", lib, lib)
	}
	for name, value := range map[string]string{"proof": token, "header": "X-Vrooli-Desktop-App-Token: " + token + "\n"} {
		path := filepath.Join(home, name)
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			return err
		}
		args = append(args, "--ro-bind", path, "/run/"+name)
	}
	a := component.DesktopApp{Path: "/app", Binary: "/app/" + r.Entry.Desktop.Binary, DataDir: "/home/trial/data", ArchiveSHA256: r.Entry.SHA256}
	args = append(args, "--remount-ro", "/", "--chdir", filepath.Dir(a.Binary), "/bin/sh", "-c", desktopProbe, "trial", a.Binary, r.Entry.Desktop.Health)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sandbox, args...)
	cmd.Env = a.Environment(r.Entry.ID, "/home/trial", "/run/proof", 18888)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("isolated app health or shutdown: %w", ctx.Err())
		}
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			switch failed.ExitCode() {
			case 41:
				return errors.New("the packaged API exited before it answered")
			case 42, 43:
				return errors.New("the packaged API did not deny direct access")
			case 44, 45:
				return errors.New("the packaged API failed authenticated readiness")
			case 46:
				return errors.New("the packaged API did not shut down cleanly")
			}
		}
		return fmt.Errorf("isolated startup trial failed: %w", err)
	}
	return nil
}
