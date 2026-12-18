//go:build !windows

package nodebootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/vrooli/platform-go/nodestate"
)

// Older elevated installers could leave individual state files owned by root.
// Only return known private files to the paired runner. Never recursively
// transfer ownership of the state tree, artifacts, links or other users' data.
func (e *Engine) repairAgentFiles(ctx context.Context) error {
	uid := e.rt.Uid
	if name := e.opts.ServiceUser; name != "" {
		resolved, ok := e.resolveUID(ctx, name)
		if !ok || resolved < 0 {
			return fmt.Errorf("cannot resolve Bridge service account %s", name)
		}
		uid = resolved
	}
	for _, name := range []string{
		"", nodestate.CredentialFileName, nodestate.EncryptionKeyFileName,
		nodestate.CredentialGrantsFileName, nodestate.NodeIDFileName, nodestate.ControlPlaneKeyFileName,
		nodestate.FileName, nodestate.StdoutLogFileName, nodestate.StderrLogFileName,
	} {
		path := filepath.Join(e.stateDir, name)
		info, err := os.Lstat(path)
		if name != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect Bridge state: %w", err)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || (name == "" && !info.IsDir()) || (name != "" && (!info.Mode().IsRegular() || stat.Nlink != 1)) {
			return fmt.Errorf("unexpected file type or link in Bridge state: %s", path)
		}
		if stat.Uid == 0 && uid > 0 {
			if filepath.Clean(e.stateDir) != nodestate.DefaultStateDir(e.goos, e.home, e.rt.getenv) || !e.canSudo(ctx) {
				return fmt.Errorf("assign root-owned Bridge state %s to uid %d before continuing", path, uid)
			}
			result, err := e.runAsRoot(ctx, ExecSpec{Name: "chown", Args: []string{"-h", strconv.Itoa(uid), filepath.Base(path)}, Dir: filepath.Dir(path)})
			if err != nil || result.ExitCode != 0 {
				return fmt.Errorf("cannot restore ownership of Bridge state %s to uid %d", path, uid)
			}
			e.logf("    restored runner ownership of %s", filepath.Base(path))
		}
		if name == "" && uid == os.Getuid() && info.Mode().Perm() != 0o700 {
			if err := os.Chmod(path, 0o700); err != nil {
				return fmt.Errorf("restrict Bridge state directory: %w", err)
			}
		}
	}
	return nil
}
