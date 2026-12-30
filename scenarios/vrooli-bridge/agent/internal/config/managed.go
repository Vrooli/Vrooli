package config

import (
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
)

// A service restart cannot opt into authority from its environment or
// another mode. Check the operating account before reading private state.
func checkManagedArguments(fs *flag.FlagSet, digest, state string) error {
	if raw, err := hex.DecodeString(digest); err != nil || len(raw) != 32 || digest != strings.ToLower(digest) {
		return errors.New("the managed connection requires the reviewed agent digest")
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected managed connection arguments")
	}
	var rejected string
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "node-id", "node-name", "control-plane-url", "state-dir", "work-dir", "vrooli-bin", "service-user", "heartbeat-interval", "print-service-unit", "print-public-key", "pair-request", "pair-request-events", "expected-controller-key", "lan-tls", "discover":
		default:
			rejected = f.Name
		}
	})
	if rejected != "" {
		return fmt.Errorf("managed inventory cannot select --%s", rejected)
	}
	if runtime.GOOS != "windows" {
		return errors.New("managed inventory requires the approved Windows runtime")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	expected := nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv)
	if !strings.EqualFold(state, expected) {
		return errors.New("the managed connection must use the current account's state directory")
	}
	info, err := os.Lstat(expected)
	if err != nil {
		return err
	}
	if err := storage.VerifyPrivateDirectory(expected, info); err != nil {
		return fmt.Errorf("check managed connection access: %w", err)
	}
	if level, err := nodestate.AllowedLevel(expected); err != nil || level != nodestate.LevelLook {
		return errors.New("the managed connection requires an explicit look-only limit")
	}
	return nil
}

// The protected task records the reviewed digest and absolute paths. The
// receipt can invalidate them on recovery. It cannot select a different
// image. The paired CLI independently verifies the full signed generation.
func (c Config) checkManagedInstallation() error {
	if c.Discover || (!c.PrintPublicKey && c.ControlPlaneURL == "") {
		return errors.New("the managed connection requires its approved Bridge address")
	}
	if c.ServiceUser != "" {
		current, err := user.Current()
		if err != nil || !strings.EqualFold(current.Username, c.ServiceUser) {
			return errors.New("the managed connection requires the installing account")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	receipt, active, err := repocontract.ReadReleaseReceipt(home)
	if err != nil || !active {
		return errors.New("managed installation record unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := c.checkManagedPaths(receipt, exe, runtime.GOOS, runtime.GOARCH); err != nil {
		return err
	}
	digest, err := nodestate.AgentDigest(exe)
	if err != nil || fmt.Sprintf("%x", digest) != c.ApprovedAgentSHA256 {
		return errors.New("the running agent differs from the reviewed release")
	}
	if !c.PrintPublicKey && !c.PairRequest {
		raw, err := os.ReadFile(nodestate.NodeIDPath(c.StateDir))
		if err != nil || c.NodeID == "" || strings.TrimSpace(string(raw)) != c.NodeID {
			return errors.New("managed connection node identity changed")
		}
	}
	return nil
}

func (c Config) checkManagedPaths(r repocontract.ReleaseReceipt, exe, goos, goarch string) error {
	root := filepath.Dir(exe)
	if r.Runtime == nil || r.Runtime.OS != goos || r.Runtime.Arch != goarch ||
		r.Runtime.ManifestSHA256 != filepath.Base(root) || filepath.Base(filepath.Dir(root)) != "managed" ||
		!strings.EqualFold(exe, filepath.Join(root, nodestate.AgentServiceName+".exe")) ||
		!strings.EqualFold(root, r.InstallDir) || !strings.EqualFold(r.BinaryPath, filepath.Join(root, "vrooli.exe")) {
		return errors.New("the selected release and managed agent differ")
	}
	if !c.PrintPublicKey && !c.PairRequest && (!strings.EqualFold(c.WorkDir, root) || !strings.EqualFold(c.VrooliBin, r.BinaryPath)) {
		return errors.New("the inventory command and public contracts must match the active release")
	}
	return nil
}
