//go:build darwin || linux

package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/nodestate"
)

// The app, identity, plist, candidate and connection records are real
// disposable files. Only native signing, launchd and the swap syscall are
// substituted. A launchd restart never touches the test host.
type macJobFixture struct {
	pairedUpdate
	t                                      *testing.T
	pid, starts, swaps                     int
	plistUser, program, signature, nodeArg string
	deny, disallow, stale, loseBackup      bool
}

func makeMacJob(t *testing.T) *macJobFixture {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	f := &macJobFixture{t: t, pid: 43, plistUser: "owner", nodeArg: "node", signature: "Signature=adhoc"}
	f.pairedUpdate = pairedUpdate{user: "owner", uid: "501", node: "node", state: filepath.Join(dir, ".state"),
		app: filepath.Join(dir, "Applications", nodestate.BridgeAppName), plist: filepath.Join(dir, "managed.plist"),
		target: "system/" + LaunchdLabel(nodestate.AgentServiceName), runner: f, exchange: f.swap}
	f.program = filepath.Join(f.app, nodestate.BridgeAppExecutable)
	require.NoError(t, os.MkdirAll(filepath.Dir(f.program), 0755))
	require.NoError(t, os.WriteFile(f.program, []byte("old"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(f.app, nodestate.BridgeAppManifest), []byte(nodestate.BridgeAppInfo), 0644))
	require.NoError(t, os.WriteFile(f.plist, []byte("unchanged"), 0644))
	require.NoError(t, os.MkdirAll(f.state, 0700))
	require.NoError(t, os.WriteFile(nodestate.NodeIDPath(f.state), []byte("node\n"), 0600))
	f.publish(0) // The previous release predates PID-stamped status.
	return f
}

func (f *macJobFixture) publish(pid int) {
	digest := ""
	if pid != 0 {
		hash, err := nodestate.AgentDigest(f.program)
		require.NoError(f.t, err)
		digest = fmt.Sprintf("%x", hash)
	}
	require.NoError(f.t, nodestate.Write(f.state, nodestate.Status{
		NodeID: "node", ControlPlaneURL: "https://paired.example", State: nodestate.StateConnected, PID: pid, AgentSHA256: digest}, time.Now()))
}

func (f *macJobFixture) swap(from, to string) error {
	f.swaps++
	if f.loseBackup && f.swaps == 2 {
		return errors.New("failed recovery swap")
	}
	tmp := to + ".test"
	require.NoError(f.t, os.Rename(to, tmp))
	require.NoError(f.t, os.Rename(from, to))
	return os.Rename(tmp, from)
}

func (f *macJobFixture) run(_ context.Context, argv ...string) (string, error) {
	switch strings.Join(argv, " ") {
	case "/usr/bin/plutil -convert json -o - " + f.plist:
		m := map[string]any{"Label": LaunchdLabel(nodestate.AgentServiceName), "UserName": f.plistUser, "ProgramArguments": []string{f.program, "--control-plane-url", "https://paired.example", "--node-id", f.nodeArg, "--state-dir", f.state, "--desktop-companion"}}
		raw, err := json.Marshal(m)
		return string(raw), err
	case "/usr/bin/sudo -n -l /bin/launchctl kickstart -k " + f.target:
		if f.deny {
			return "", errors.New("no permission")
		}
		return "allowed", nil
	case "/usr/bin/sudo -n /bin/launchctl print " + f.target, "/bin/launchctl print " + f.target:
		return fmt.Sprintf("path = %s\nprogram = %s\nstate = running\npid = %d\n", f.plist, f.program, f.pid), nil
	case fmt.Sprintf("/bin/ps -p %d -o uid=", f.pid):
		return " 501\n", nil
	case "/usr/bin/sudo -n /bin/launchctl kickstart -k " + f.target, "/bin/launchctl kickstart -k " + f.target:
		require.Equal(f.t, f.system(), argv[0] == "/usr/bin/sudo")
		f.starts++
		if f.disallow {
			return "", errors.New("kickstart refused")
		}
		f.pid++
		if !f.stale || f.starts > 1 {
			f.publish(f.pid)
		}
		return "", nil
	}
	if argv[0] == "/usr/bin/codesign" {
		switch argv[1] {
		case "--display":
			return f.signature, nil
		case "--verify", "--force":
			return "", nil
		}
	}
	f.t.Fatalf("unexpected command %v", argv)
	return "", nil
}

func (f *macJobFixture) assertUnmodified(value string) {
	f.t.Helper()
	for path, want := range map[string]string{filepath.Join(f.app, nodestate.BridgeAppExecutable): value, f.plist: "unchanged", nodestate.NodeIDPath(f.state): "node\n"} {
		data, err := os.ReadFile(path)
		require.NoError(f.t, err)
		require.Equal(f.t, want, string(data))
	}
}

func TestPairedAgentPreservesPairingAndRestartsOnlyExistingJob(t *testing.T) {
	for _, domain := range []string{"system", "gui/501"} {
		t.Run(domain, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := makeMacJob(t)
				if domain != "system" {
					f.plistUser = ""
					f.target = domain + "/" + LaunchdLabel(nodestate.AgentServiceName)
				}
				result := f.install(t.Context(), []byte("new"))
				require.Equal(t, nodestate.AgentUpdated, result.state)
				require.Equal(t, sha256.Sum256([]byte("new")), result.digest)
				require.Len(t, result.receipt(), 33)
				f.assertUnmodified("new")
				require.Equal(t, nodestate.AgentCurrent, f.install(t.Context(), []byte("new")).state)
				require.Equal(t, 1, f.starts)
				require.Equal(t, 1, f.swaps)
			})
		})
	}
}

func TestPairedAgentDoesNotCertifyReplacedBytesStillRunningOldImage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := makeMacJob(t)
		f.publish(f.pid)
		// Simulate an interrupted exchange before launchd restarted.
		require.NoError(t, os.WriteFile(f.program, []byte("new"), 0700))
		result := f.install(t.Context(), []byte("new"))
		require.Equal(t, nodestate.AgentUpdated, result.state)
		require.Equal(t, 1, f.starts)
		f.assertUnmodified("new")
	})
}

func TestPairedAgentRefusesBeforeChangingWorkingInstall(t *testing.T) {
	for name, mutate := range map[string]func(*macJobFixture){
		"unrelated node":           func(f *macJobFixture) { f.nodeArg = "other" },
		"wrong executable":         func(f *macJobFixture) { f.program = "/unrelated" },
		"root daemon":              func(f *macJobFixture) { f.plistUser = "root" },
		"other login":              func(f *macJobFixture) { f.uid = "502" },
		"missing authority":        func(f *macJobFixture) { f.deny = true },
		"managed signing identity": func(f *macJobFixture) { f.signature = "Authority=Developer ID" },
		"stale PID":                func(f *macJobFixture) { f.publish(555) },
		"different manifest": func(f *macJobFixture) {
			require.NoError(f.t, os.WriteFile(filepath.Join(f.app, nodestate.BridgeAppManifest), []byte("other"), 0644))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := makeMacJob(t)
			mutate(f)
			require.Len(t, f.install(t.Context(), []byte("new")).receipt(), 1)
			require.Zero(t, f.swaps)
			require.Zero(t, f.starts)
			f.assertUnmodified("old")
		})
	}
}

func TestPairedAgentRestoresOriginalAfterFailedRestart(t *testing.T) {
	for _, mode := range []string{"no fresh connection", "restart denied", "rollback swap failed", "controller cancelled"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := makeMacJob(t)
				f.stale = true
				f.disallow = mode == "restart denied"
				f.loseBackup = mode == "rollback swap failed"
				ctx := t.Context()
				if mode == "controller cancelled" {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
					defer cancel()
				}
				r := f.install(ctx, []byte("new"))
				require.Equal(t, 2, f.swaps)
				if f.loseBackup {
					require.Equal(t, nodestate.AgentRollbackUnconfirmed, r.state)
					paths, err := filepath.Glob(filepath.Join(filepath.Dir(f.app), ".bridge-update-*", nodestate.BridgeAppName, nodestate.BridgeAppExecutable))
					require.NoError(t, err)
					require.Len(t, paths, 1)
					backup, err := os.ReadFile(paths[0])
					require.NoError(t, err)
					require.Equal(t, "old", string(backup))
					return
				}
				require.Equal(t, nodestate.AgentRolledBack, r.state)
				f.assertUnmodified("old")
				if f.disallow {
					require.Equal(t, 1, f.starts)
				} else {
					require.Equal(t, 2, f.starts)
				}
			})
		})
	}
}
