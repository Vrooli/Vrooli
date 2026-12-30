package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	installtrust "github.com/vrooli/vrooli/install"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	"golang.org/x/mod/semver"
)

// FullSetupRuntimeIdentity is the verified signed full local setup selected by
// the current account for the current target. The paths are local facts for an
// approved local service owner; they are never accepted from browser or
// invitation input. It contains no secrets and no account principal.
type FullSetupRuntimeIdentity struct {
	Version        string
	Revision       string
	Channel        string
	Profile        string
	Publisher      string
	ManifestSHA256 string
	Target         publicbundle.Target
	InstallDir     string
	SourceRoot     string
	BinaryPath     string
	BridgePath     string
	AgentPath      string
	AgentSHA256    string
	BridgeSHA256   string
}

// VerifiedFullSetupRuntime re-authenticates the persisted signed full-setup
// proof offline with the compiled release anchor and returns the exact signed
// CLI, Bridge CLI and agent paths plus their signed digests. It is read-only:
// it never mutates, downloads, activates, registers a service or grants
// authority.
//
// A nil identity with ok=false and a nil error means no full setup is present.
// A present full setup that is damaged, conflicted, pending, not a fixed clean
// release, or whose bytes no longer match the signed manifest returns an error.
func VerifiedFullSetupRuntime(ctx context.Context, home string) (FullSetupRuntimeIdentity, bool, error) {
	return verifiedFullSetupRuntime(ctx, home, currentTarget(), installtrust.ReleasePublicKey())
}

func verifiedFullSetupRuntime(ctx context.Context, home string, target publicbundle.Target, anchor []byte) (FullSetupRuntimeIdentity, bool, error) {
	if err := ctx.Err(); err != nil {
		return FullSetupRuntimeIdentity{}, false, err
	}
	readiness, inspection, err := inspectFullSetup(ctx, home, nil, anchor, false, target)
	if err != nil {
		return FullSetupRuntimeIdentity{}, false, err
	}
	if !inspection.present {
		return FullSetupRuntimeIdentity{}, false, nil
	}
	if inspection.proof == nil || inspection.conflict || inspection.pending || !fullSetupInstallIntact(readiness) ||
		!inspection.proof.Identity.SetupCompleted {
		return FullSetupRuntimeIdentity{}, false, fmt.Errorf("the full setup installation is not verified (%s): %s", readiness.State, readiness.Message)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil {
		return FullSetupRuntimeIdentity{}, false, err
	}
	if !found || receipt.Runtime != nil || receipt.CLIOnly {
		return FullSetupRuntimeIdentity{}, false, errors.New("this account has no verified full setup installation")
	}
	proof := inspection.proof
	identity := proof.Identity
	if identity.Target != target || identity.Version != receipt.Version || identity.Revision != receipt.Revision ||
		identity.Channel != receipt.Channel || identity.Dirty != receipt.Dirty || identity.BuiltAt != receipt.BuiltAt ||
		!strings.EqualFold(identity.SourceDigest, receipt.SourceDigest) || identity.Profile != receipt.SetupProfile {
		return FullSetupRuntimeIdentity{}, false, errors.New("the full setup release identity does not match this account")
	}
	if identity.Channel != ChannelRelease || identity.Dirty || !semver.IsValid(identity.Version) || semver.Canonical(identity.Version) != identity.Version {
		return FullSetupRuntimeIdentity{}, false, errors.New("the full setup requires an exact clean fixed release")
	}
	cliName, bridgeName, agentName := publicbundle.Paths(target, false)
	installDir := filepath.Clean(strings.TrimSpace(receipt.InstallDir))
	sourceRoot := filepath.Clean(strings.TrimSpace(receipt.SourceRoot))
	if !filepath.IsAbs(installDir) || !filepath.IsAbs(sourceRoot) || filepath.Clean(receipt.BinaryPath) != filepath.Join(installDir, cliName) {
		return FullSetupRuntimeIdentity{}, false, errors.New("the full setup installation paths are incomplete")
	}
	bridgePath := filepath.Join(installDir, bridgeName)
	agentPath := filepath.Join(installDir, agentName)
	agentAsset := publicbundle.AgentAssetName(target)
	bridgeAsset := publicbundle.BridgeCLIAssetName(target)
	agentDigest, ok := proof.Manifest[agentAsset]
	if !ok || !isHexSHA256(agentDigest) {
		return FullSetupRuntimeIdentity{}, false, fmt.Errorf("the retained signed release manifest has no valid digest for %s", agentAsset)
	}
	bridgeDigest, ok := proof.Manifest[bridgeAsset]
	if !ok || !isHexSHA256(bridgeDigest) {
		return FullSetupRuntimeIdentity{}, false, fmt.Errorf("the retained signed release manifest has no valid digest for %s", bridgeAsset)
	}
	for path, asset := range map[string]string{
		receipt.BinaryPath: publicbundle.CLIAssetName(target),
		bridgePath:         bridgeAsset,
		agentPath:          agentAsset,
	} {
		if ok, detail := verifyInstalledAsset(ctx, path, asset, proof); !ok {
			return FullSetupRuntimeIdentity{}, false, errors.New(detail)
		}
	}
	return FullSetupRuntimeIdentity{
		Version:        identity.Version,
		Revision:       identity.Revision,
		Channel:        identity.Channel,
		Profile:        identity.Profile,
		Publisher:      identity.Publisher,
		ManifestSHA256: identity.ManifestSHA256,
		Target:         identity.Target,
		InstallDir:     installDir,
		SourceRoot:     sourceRoot,
		BinaryPath:     filepath.Clean(receipt.BinaryPath),
		BridgePath:     bridgePath,
		AgentPath:      agentPath,
		AgentSHA256:    strings.ToLower(agentDigest),
		BridgeSHA256:   strings.ToLower(bridgeDigest),
	}, true, nil
}
