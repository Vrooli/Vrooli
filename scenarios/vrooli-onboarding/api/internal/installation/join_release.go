package installation

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// verifyManagedRuntime and verifyFullSetupRuntime are fixture seams for the
// releaseinstall owner. The production values verify signed runtime bytes.
var verifyManagedRuntime = releaseinstall.VerifiedRuntime
var verifyFullSetupRuntime = releaseinstall.VerifiedFullSetupRuntime

// joinTarget is the current host target, overridable by focused tests.
var joinTarget = func() publicbundle.Target {
	return publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

// JoinRuntime is the exact verified release layout that owns this computer's
// Bridge agent. Managed runtimes carry the signed agent digest and managed
// prefix; full releases use their signed agent path and no prefix.
type JoinRuntime struct {
	Release     string
	InstallDir  string
	AgentPath   string
	AgentSHA256 string
	Managed     bool
}

func managedSelection(ctx context.Context, home string) (releaseinstall.RuntimeIdentity, bool, error) {
	receipt, found, err := releaseinstall.ReadReceipt(home)
	if err != nil {
		// A damaged release record may have selected a managed runtime; fail
		// closed so callers never fall back to another executable.
		return releaseinstall.RuntimeIdentity{}, true, err
	}
	if !found || receipt.Runtime == nil {
		return releaseinstall.RuntimeIdentity{}, false, nil
	}
	if err := ctx.Err(); err != nil {
		return releaseinstall.RuntimeIdentity{}, true, err
	}
	identity, verified, err := verifyManagedRuntime(ctx, home)
	if err != nil {
		return releaseinstall.RuntimeIdentity{}, true, err
	}
	if !verified || identity.Runtime == nil {
		return releaseinstall.RuntimeIdentity{}, true, errors.New("the selected managed release could not be verified")
	}
	r := identity.Receipt
	if r.Channel != repocontract.ChannelRelease || r.CLIOnly || r.Dirty || r.Revision == "" ||
		r.SetupProfile != setupcontract.ProfileMinimal || r.DataLeftIn != "" || r.SourceRoot != "" || r.SourceDigest != "" ||
		!nodejoin.FixedReleaseTag(r.Version) || strings.TrimSpace(identity.AgentSHA256) == "" {
		return releaseinstall.RuntimeIdentity{}, true, errors.New("the selected managed release is not a supported signed release")
	}
	return identity, true, nil
}

func fullReleaseReceipt(home string) (repocontract.ReleaseReceipt, bool) {
	receipt, found, err := repocontract.ReadReleaseReceipt(home)
	if err != nil || !found || receipt.Runtime != nil || receipt.Channel != repocontract.ChannelRelease ||
		receipt.CLIOnly || receipt.Dirty || receipt.Revision == "" || receipt.SourceDigest == "" ||
		!nodejoin.FixedReleaseTag(receipt.Version) {
		return repocontract.ReleaseReceipt{}, false
	}
	sourceRoot := strings.TrimSpace(receipt.SourceRoot)
	if sourceRoot == "" || !filepath.IsAbs(sourceRoot) {
		return repocontract.ReleaseReceipt{}, false
	}
	sourceRoot = filepath.Clean(sourceRoot)
	if runsFrom := strings.TrimSpace(receipt.RunsFrom); runsFrom != "" && filepath.Clean(runsFrom) != sourceRoot {
		return repocontract.ReleaseReceipt{}, false
	}
	// A packaged Onboarding app outside a source tree has no VROOLI_ROOT. The
	// installed receipt's own absolute source root is sufficient then; when a
	// source tree is present it must still be the exact installed one.
	if root := strings.TrimSpace(Environment.Getenv("VROOLI_ROOT")); root != "" {
		root = filepath.Clean(root)
		if !filepath.IsAbs(root) || root != sourceRoot {
			return repocontract.ReleaseReceipt{}, false
		}
	}
	return receipt, true
}

func fullInstallDir(home string, receipt repocontract.ReleaseReceipt) (string, bool) {
	dir := strings.TrimSpace(receipt.InstallDir)
	if dir == "" && strings.TrimSpace(receipt.BinaryPath) != "" {
		dir = filepath.Dir(filepath.Clean(receipt.BinaryPath))
	}
	if dir == "" {
		dir = publicbundle.RuntimeBinDir(home)
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	dir = filepath.Clean(dir)
	if binary := strings.TrimSpace(receipt.BinaryPath); binary != "" && filepath.Dir(filepath.Clean(binary)) != dir {
		return "", false
	}
	return dir, true
}

// ResolveJoinRuntime returns the validated managed or full release layout for
// home. Managed runtimes use releaseinstall.VerifiedRuntime; full local setups
// use the authoritative signed identity from VerifiedFullSetupRuntime on
// supported targets. A recorded but damaged selection returns an error so
// callers fail closed. The correct existing public release receipt remains
// usable when no full setup is present, including rootless packaged Onboarding,
// without admitting another tree or a wrong-release receipt.
func ResolveJoinRuntime(ctx context.Context, home string) (JoinRuntime, bool, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		return JoinRuntime{}, false, nil
	}
	identity, selected, err := managedSelection(ctx, home)
	if selected {
		if err != nil {
			return JoinRuntime{}, true, err
		}
		target := publicbundle.Target{OS: identity.Receipt.Runtime.OS, Arch: identity.Receipt.Runtime.Arch}
		_, _, agentName := publicbundle.Paths(target, false)
		return JoinRuntime{
			Release: identity.Receipt.Version, InstallDir: identity.Receipt.InstallDir,
			AgentPath:   filepath.Join(identity.Receipt.InstallDir, agentName),
			AgentSHA256: identity.AgentSHA256, Managed: true,
		}, true, nil
	}
	if publicbundle.Supported(joinTarget()) {
		setup, present, err := verifyFullSetupSelection(ctx, home)
		if present {
			if err != nil {
				return JoinRuntime{}, true, err
			}
			return JoinRuntime{
				Release: setup.Version, InstallDir: setup.InstallDir,
				AgentPath: setup.AgentPath, AgentSHA256: setup.AgentSHA256,
			}, true, nil
		}
	}
	receipt, ok := fullReleaseReceipt(home)
	if !ok {
		return JoinRuntime{}, false, nil
	}
	installDir, ok := fullInstallDir(home, receipt)
	if !ok {
		return JoinRuntime{}, false, nil
	}
	return JoinRuntime{Release: receipt.Version, InstallDir: installDir}, true, nil
}

func verifyFullSetupSelection(ctx context.Context, home string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
	identity, verified, err := verifyFullSetupRuntime(ctx, home)
	if err != nil {
		return releaseinstall.FullSetupRuntimeIdentity{}, true, err
	}
	if !verified {
		return releaseinstall.FullSetupRuntimeIdentity{}, false, nil
	}
	if identity.Channel != repocontract.ChannelRelease || identity.Revision == "" || !nodejoin.FixedReleaseTag(identity.Version) ||
		identity.InstallDir == "" || identity.AgentPath == "" || strings.TrimSpace(identity.AgentSHA256) == "" ||
		!publicbundle.Supported(identity.Target) {
		return releaseinstall.FullSetupRuntimeIdentity{}, true, errors.New("the full setup release identity is not a supported signed release")
	}
	installDir := filepath.Clean(identity.InstallDir)
	agentPath := filepath.Clean(identity.AgentPath)
	if !filepath.IsAbs(installDir) || !filepath.IsAbs(agentPath) {
		return releaseinstall.FullSetupRuntimeIdentity{}, true, errors.New("the full setup release paths are incomplete")
	}
	_, _, agentName := publicbundle.Paths(identity.Target, false)
	if agentPath != filepath.Join(installDir, agentName) {
		return releaseinstall.FullSetupRuntimeIdentity{}, true, errors.New("the full setup agent path does not match its install directory")
	}
	return identity, true, nil
}

// ManagedRelease returns the exact fixed release verified for this account's
// managed runtime, if one is selected. The boolean says a managed selection
// exists: a damaged or changed selection returns an empty release so callers
// fail closed instead of falling back to another layout.
func ManagedRelease(ctx context.Context) (string, bool) {
	home, err := config.HomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", false
	}
	identity, selected, err := managedSelection(ctx, strings.TrimSpace(home))
	if !selected || err != nil {
		return "", selected
	}
	return identity.Receipt.Version, true
}

// JoinRelease returns the tag from the same validated runtime decision used to
// choose the Bridge agent. A checkout, CLI-only install, damaged selection or
// receipt left by another release cannot select what a second computer
// downloads.
func JoinRelease() string {
	home, err := config.HomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	resolved, ok, err := ResolveJoinRuntime(context.Background(), strings.TrimSpace(home))
	if err != nil || !ok {
		return ""
	}
	return resolved.Release
}
