//go:build darwin || linux

package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go/nodestate"
)

// A paired update replaces one managed app bundle. It cannot render, unload,
// install or change a launchd unit. An interrupted request after the exchange
// still has a bounded local path back to the original service.
type pairedUpdate struct {
	user, uid, state, node string
	app, plist, target     string
	runner                 commandRunner
	exchange               func(string, string) error
}

type updateResult struct {
	state  nodestate.AgentUpdateState
	digest [32]byte
}

func failed(state nodestate.AgentUpdateState) updateResult { return updateResult{state: state} }

func (r updateResult) receipt() []byte {
	b := []byte{byte(r.state)}
	if r.state == nodestate.AgentCurrent || r.state == nodestate.AgentUpdated {
		b = append(b, r.digest[:]...)
	}
	return b
}

func (j pairedUpdate) install(ctx context.Context, build []byte) updateResult {
	check, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	old, err := j.appDigest(check, j.app)
	if err != nil {
		return failed(nodestate.AgentUnmanagedApp)
	}
	if !j.managedUnit(check) {
		return failed(nodestate.AgentUnmanagedService)
	}
	if j.system() {
		if _, err := j.runner.run(check, "/usr/bin/sudo", "-n", "-l", "/bin/launchctl", "kickstart", "-k", j.target); err != nil {
			return failed(nodestate.AgentRestartDenied)
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(j.app), ".bridge-update-")
	if err != nil {
		return failed(nodestate.AgentStagingFailed)
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(stage)
		}
	}()
	pending := filepath.Join(stage, nodestate.BridgeAppName)
	next, err := j.stage(check, pending, build)
	if err != nil {
		return failed(nodestate.AgentStagingFailed)
	}
	// Recheck the exact service and local identity after staging. Never
	// treat a stale status file as evidence that the new process connected.
	pid := j.runningPID(check)
	if pid == 0 {
		return failed(nodestate.AgentUnexpectedProcess)
	}
	if !j.connected(pid, 0, "") {
		return failed(nodestate.AgentStateUnavailable)
	}
	if !j.managedUnit(check) || check.Err() != nil {
		return failed(nodestate.AgentUnmanagedService)
	}
	want := hex.EncodeToString(next[:])
	if next == old && j.connected(pid, 0, want) {
		return updateResult{nodestate.AgentCurrent, old}
	}
	if current, err := j.appDigest(check, j.app); err != nil || current != old || check.Err() != nil {
		return failed(nodestate.AgentUnmanagedApp)
	}
	if err := j.exchange(pending, j.app); err != nil {
		return failed(nodestate.AgentSwapFailed)
	}
	keepBackup = true
	if j.restartAndVerify(ctx, pid, want) {
		verify, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		installed, err := j.appDigest(verify, j.app)
		if err != nil || installed != next {
			// Never swap an unexpected third-party change out of the way.
			return failed(nodestate.AgentRollbackUnconfirmed)
		}
		keepBackup = false
		return updateResult{nodestate.AgentUpdated, installed}
	}

	// No network action is required to restore the old app. If the old
	// process survived a denied restart, leave it alone.
	recovery, stop := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer stop()
	if err := j.exchange(pending, j.app); err != nil {
		return failed(nodestate.AgentRollbackUnconfirmed)
	}
	keepBackup = false
	current := j.runningPID(recovery)
	if (current == pid && j.connected(pid, 0, "")) || j.restartAndVerify(recovery, current, "") {
		return failed(nodestate.AgentRolledBack)
	}
	return failed(nodestate.AgentRollbackUnconfirmed)
}

func (j pairedUpdate) stage(ctx context.Context, app string, build []byte) ([32]byte, error) {
	bin := filepath.Join(app, nodestate.BridgeAppExecutable)
	if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		return [32]byte{}, err
	}
	if err := os.WriteFile(filepath.Join(app, nodestate.BridgeAppManifest), []byte(nodestate.BridgeAppInfo), 0644); err != nil {
		return [32]byte{}, err
	}
	if err := os.WriteFile(bin, build, 0700); err != nil {
		return [32]byte{}, err
	}
	if _, err := j.runner.run(ctx, "/usr/bin/codesign", "--force", "--sign", "-", "--timestamp=none", app); err != nil {
		return [32]byte{}, err
	}
	return j.appDigest(ctx, app)
}

func (j pairedUpdate) appDigest(ctx context.Context, app string) ([32]byte, error) {
	var zero [32]byte
	bin := filepath.Join(app, nodestate.BridgeAppExecutable)
	manifest := filepath.Join(app, nodestate.BridgeAppManifest)
	for _, p := range []string{manifest, bin} {
		if resolved, err := filepath.EvalSymlinks(p); err != nil || resolved != p {
			return zero, errors.New("unexpected app path")
		}
		if f, err := os.Lstat(p); err != nil || !f.Mode().IsRegular() || f.Size() <= 0 || f.Size() > nodestate.MaxAgentBuildBytes {
			return zero, errors.New("unexpected app file")
		}
	}
	if info, err := os.ReadFile(manifest); err != nil || string(info) != nodestate.BridgeAppInfo {
		return zero, errors.New("unrecognized app metadata")
	}
	if _, err := j.runner.run(ctx, "/usr/bin/codesign", "--verify", "--strict", app); err != nil {
		return zero, err
	}
	// Never replace a Developer ID or otherwise managed identity with an
	// ad-hoc signature. Only local builds from the paired bootstrap qualify.
	signature, err := j.runner.run(ctx, "/usr/bin/codesign", "--display", "--verbose=2", app)
	if err != nil || !slices.Contains(strings.Fields(signature), "Signature=adhoc") {
		return zero, errors.New("a locally signed build is required")
	}
	return nodestate.AgentDigest(bin)
}

func (j pairedUpdate) system() bool { return strings.HasPrefix(j.target, "system/") }

func (j pairedUpdate) managedUnit(ctx context.Context) bool {
	info, err := os.Lstat(j.plist)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 {
		return false
	}
	raw, err := j.runner.run(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", j.plist)
	var unit struct {
		Label, Program, UserName string
		ProgramArguments         []string
	}
	if err != nil || json.Unmarshal([]byte(raw), &unit) != nil || unit.Label != LaunchdLabel(nodestate.AgentServiceName) {
		return false
	}
	if (j.system() && unit.UserName != j.user) || (!j.system() && unit.UserName != "") {
		return false
	}
	id, err := os.ReadFile(nodestate.NodeIDPath(j.state))
	if err != nil || strings.TrimSpace(string(id)) != j.node {
		return false
	}
	status, err := nodestate.Read(j.state)
	if err != nil || status.NodeID != j.node || status.ControlPlaneURL == "" {
		return false
	}
	bin := filepath.Join(j.app, nodestate.BridgeAppExecutable)
	want := []string{bin, "--control-plane-url", status.ControlPlaneURL, "--node-id", j.node, "--state-dir", j.state}
	args := unit.ProgramArguments
	return (unit.Program == "" || unit.Program == bin) && len(args) > len(want) &&
		slices.Equal(args[:len(want)], want) && slices.Contains(args, "--desktop-companion") && !slices.Contains(args, "--provision-helper")
}

func (j pairedUpdate) launchctl(ctx context.Context, verb string) (string, error) {
	args := []string{"/bin/launchctl", verb}
	if verb == "kickstart" {
		args = append(args, "-k")
	}
	if j.system() {
		args = append([]string{"/usr/bin/sudo", "-n"}, args...)
	}
	return j.runner.run(ctx, append(args, j.target)...)
}

func (j pairedUpdate) runningPID(ctx context.Context) int {
	raw, err := j.launchctl(ctx, "print")
	if err != nil || !strings.Contains(raw, "state = running") {
		return 0
	}
	pid := parseLaunchctlPID(raw)
	if pid <= 1 {
		return 0
	}
	pathOK, programOK := false, false
	for _, line := range strings.Split(raw, "\n") {
		switch strings.TrimSpace(line) {
		case "path = " + j.plist:
			pathOK = true
		case "program = " + filepath.Join(j.app, nodestate.BridgeAppExecutable):
			programOK = true
		}
	}
	uid, err := j.runner.run(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "uid=")
	if err != nil || !pathOK || !programOK || strings.TrimSpace(uid) != j.uid {
		return 0
	}
	return pid
}

func (j pairedUpdate) connected(pid int, since int64, digest string) bool {
	status, err := nodestate.Read(j.state)
	if err != nil || status.NodeID != j.node || status.State != nodestate.StateConnected || status.UpdatedUnix < since {
		return false
	}
	if digest == "" { // Existing or restored agents may predate PID-stamped status.
		return status.PID == 0 || status.PID == pid
	}
	return status.PID == pid && status.AgentSHA256 == digest
}

func (j pairedUpdate) restartAndVerify(ctx context.Context, oldPID int, digest string) bool {
	ctx, stop := context.WithTimeout(ctx, 80*time.Second)
	defer stop()
	started := time.Now().Unix()
	if _, err := j.launchctl(ctx, "kickstart"); err != nil {
		return false
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
			// Waiting on the unprivileged status avoids repeated elevated
			// launchctl queries while the node is still reconnecting.
			status, err := nodestate.Read(j.state)
			if err != nil || status.State != nodestate.StateConnected || status.UpdatedUnix < started ||
				(digest != "" && (status.PID <= 1 || status.PID == oldPID || status.AgentSHA256 != digest)) {
				continue
			}
			if pid := j.runningPID(ctx); pid > 0 && pid != oldPID && j.connected(pid, started, digest) {
				return true
			}
		}
	}
}
