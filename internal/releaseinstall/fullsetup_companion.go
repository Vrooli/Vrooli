package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	installtrust "github.com/vrooli/vrooli/install"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	"golang.org/x/mod/semver"
)

// VerifiedFullSetupCompanion returns the verified, exact-release Windows x64
// Desktop Companion installed by the current account's verified full setup.
// It never downloads, activates, grants access or mutates any file.
//
// A nil companion with a nil error is the safe typed unavailable result: there
// is no verified full setup, this host is not Windows x64, or the verified full
// setup comes from a legacy signed release whose manifest omits the companion.
// A present but damaged, conflicted or mismatched installation returns an error.
func VerifiedFullSetupCompanion(ctx context.Context, home string) (*RuntimeCompanion, error) {
	return verifiedFullSetupCompanion(ctx, home, currentTarget(), installtrust.ReleasePublicKey())
}

func verifiedFullSetupCompanion(ctx context.Context, home string, target publicbundle.Target, anchor []byte) (*RuntimeCompanion, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !publicbundle.RuntimeTarget(target) {
		return nil, nil
	}
	readiness, inspection, err := inspectFullSetup(ctx, home, nil, anchor, false, target)
	if err != nil {
		return nil, err
	}
	if !inspection.present {
		return nil, nil
	}
	if inspection.proof == nil || inspection.conflict || inspection.pending || !fullSetupInstallIntact(readiness) ||
		!inspection.proof.Identity.SetupCompleted {
		return nil, fmt.Errorf("the full setup installation is not verified (%s)", readiness.State)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil {
		return nil, err
	}
	if !found || receipt.Runtime != nil || receipt.CLIOnly {
		return nil, errors.New("this account has no verified full setup installation")
	}
	proof := inspection.proof
	identity := proof.Identity
	if identity.Target != target || identity.Version != receipt.Version || identity.Revision != receipt.Revision {
		return nil, errors.New("the full setup release identity does not match this account")
	}
	if identity.Channel != ChannelRelease || identity.Dirty || !semver.IsValid(identity.Version) || semver.Canonical(identity.Version) != identity.Version {
		return nil, errors.New("the full setup requires an exact clean fixed release")
	}
	published, err := companionPublished(proof.Manifest, target)
	if err != nil {
		return nil, err
	}
	if !published {
		return nil, nil
	}
	asset := publicbundle.CompanionAssetName(target)
	digest, ok := proof.Manifest[asset]
	if !ok || !isHexSHA256(digest) {
		return nil, fmt.Errorf("the retained signed release manifest has no valid digest for %s", asset)
	}
	path := filepath.Join(receipt.InstallDir, publicbundle.WindowsCompanion)
	if ok, detail := verifyInstalledAsset(ctx, path, asset, proof); !ok {
		return nil, errors.New(detail)
	}
	if ok, detail := verifyInstalledAsset(ctx, path+publicbundle.SidecarSuffix, asset+publicbundle.SidecarSuffix, proof); !ok {
		return nil, errors.New(detail)
	}
	return &RuntimeCompanion{
		Path: path, Asset: asset, SHA256: digest,
		Version: identity.Version, Revision: identity.Revision, ManifestSHA256: identity.ManifestSHA256,
	}, nil
}
