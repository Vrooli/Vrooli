package releaseinstall

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	installtrust "github.com/vrooli/vrooli/install"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	"golang.org/x/mod/semver"
)

// PrepareRuntimeOptions acquires the fixed release assets a reviewed managed
// install needs. Files selects an absolute local release folder; otherwise
// ReleaseBaseURL is a credential-free HTTPS release address. Nothing is
// installed or changed on the account.
type PrepareRuntimeOptions struct {
	Target         publicbundle.Target
	Version        string
	ReleaseBaseURL string
	Files          string
}

// PreparedRuntime names the verified bootstrap files handed to Install. Close
// releases any private temporary copies.
type PreparedRuntime struct {
	ManifestPath  string
	SignaturePath string
	PublicKeyPath string
	BinaryPath    string
	SidecarPath   string
	cleanup       func()
}

// Close removes temporary files created for a release address. Local media is
// never copied or changed.
func (p PreparedRuntime) Close() {
	if p.cleanup != nil {
		p.cleanup()
	}
}

type runtimeFetchFunc func(context.Context, string, string, int64) error

// PrepareRuntime authenticates and acquires one fixed runtime release from a
// release address or local media. It checks the manifest signature, the
// compiled public key and the CLI and sidecar digests before returning paths
// that Install can use. No script is run and no untrusted file name is used.
func PrepareRuntime(ctx context.Context, options PrepareRuntimeOptions) (PreparedRuntime, error) {
	return prepareRuntime(ctx, options, installtrust.ReleasePublicKey(), download)
}

func prepareRuntime(ctx context.Context, options PrepareRuntimeOptions, anchor []byte, fetch runtimeFetchFunc) (PreparedRuntime, error) {
	var prepared PreparedRuntime
	if !publicbundle.RuntimeTarget(options.Target) {
		return prepared, errors.New("the managed connection requires the Windows x64 target")
	}
	if !semver.IsValid(options.Version) || semver.Canonical(options.Version) != options.Version {
		return prepared, errors.New("select an exact release tag, for example v1.2.3")
	}
	if (options.Files == "") == (options.ReleaseBaseURL == "") {
		return prepared, errors.New("choose either local release files or one release address")
	}
	cliAsset := publicbundle.CLIAssetName(options.Target)
	sidecarAsset := cliAsset + publicbundle.SidecarSuffix
	authenticate := func(manifestPath, signaturePath, publicKeyPath string) (runtimeRelease, error) {
		var release runtimeRelease
		key, err := readRegular(publicKeyPath, signatureLimit)
		if err != nil || !bytes.Equal(bytes.TrimSpace(key), bytes.TrimSpace(anchor)) {
			return release, errors.New("unexpected managed release public key")
		}
		raw, err := readRegular(manifestPath, manifestLimit)
		if err != nil {
			return release, err
		}
		sig, err := readRegular(signaturePath, signatureLimit)
		if err != nil {
			return release, err
		}
		release.proof = map[string][]byte{ManifestAsset: raw, SignatureAsset: sig}
		if err := release.authenticate(options.Target, anchor); err != nil {
			return runtimeRelease{}, err
		}
		if release.signed[cliAsset] == "" || release.signed[sidecarAsset] == "" {
			return runtimeRelease{}, errors.New("this release does not include the managed Windows runtime")
		}
		return release, nil
	}
	verifyFiles := func(release runtimeRelease, binaryPath, sidecarPath string) error {
		for _, file := range []struct{ asset, path string }{{cliAsset, binaryPath}, {sidecarAsset, sidecarPath}} {
			if err := requireRegular(file.path); err != nil {
				return err
			}
			if err := release.signed.VerifyFile(file.asset, file.path); err != nil {
				return err
			}
		}
		return nil
	}

	if options.Files != "" {
		if err := checkRuntimePath(options.Files); err != nil {
			return prepared, err
		}
		prepared.ManifestPath = filepath.Join(options.Files, ManifestAsset)
		prepared.SignaturePath = filepath.Join(options.Files, SignatureAsset)
		prepared.PublicKeyPath = filepath.Join(options.Files, PublicKeyAsset)
		prepared.BinaryPath = filepath.Join(options.Files, cliAsset)
		prepared.SidecarPath = filepath.Join(options.Files, sidecarAsset)
		release, err := authenticate(prepared.ManifestPath, prepared.SignaturePath, prepared.PublicKeyPath)
		if err != nil {
			return PreparedRuntime{}, err
		}
		if err := verifyFiles(release, prepared.BinaryPath, prepared.SidecarPath); err != nil {
			return PreparedRuntime{}, err
		}
		return prepared, ctx.Err()
	}

	address, err := url.Parse(options.ReleaseBaseURL)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return prepared, errors.New("a managed release needs a credential-free HTTPS release address")
	}
	dir, err := os.MkdirTemp("", "vrooli-runtime-prepare-")
	if err != nil {
		return prepared, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	failed := func(err error) (PreparedRuntime, error) { cleanup(); return PreparedRuntime{}, err }
	prepared = PreparedRuntime{
		ManifestPath: filepath.Join(dir, ManifestAsset), SignaturePath: filepath.Join(dir, SignatureAsset),
		PublicKeyPath: filepath.Join(dir, PublicKeyAsset), BinaryPath: filepath.Join(dir, cliAsset),
		SidecarPath: filepath.Join(dir, sidecarAsset), cleanup: cleanup,
	}
	for _, item := range []struct {
		asset string
		path  string
		limit int64
	}{
		{ManifestAsset, prepared.ManifestPath, manifestLimit},
		{SignatureAsset, prepared.SignaturePath, signatureLimit},
		{PublicKeyAsset, prepared.PublicKeyPath, signatureLimit},
	} {
		if err := ctx.Err(); err != nil {
			return failed(err)
		}
		if err := fetch(ctx, joinReleaseURL(options.ReleaseBaseURL, item.asset), item.path, item.limit); err != nil {
			return failed(err)
		}
	}
	release, err := authenticate(prepared.ManifestPath, prepared.SignaturePath, prepared.PublicKeyPath)
	if err != nil {
		return failed(err)
	}
	for _, item := range []struct {
		asset string
		path  string
		limit int64
	}{
		{cliAsset, prepared.BinaryPath, int64(1 << 30)},
		{sidecarAsset, prepared.SidecarPath, 1 << 20},
	} {
		if err := ctx.Err(); err != nil {
			return failed(err)
		}
		if err := fetch(ctx, joinReleaseURL(options.ReleaseBaseURL, item.asset), item.path, item.limit); err != nil {
			return failed(err)
		}
	}
	if err := verifyFiles(release, prepared.BinaryPath, prepared.SidecarPath); err != nil {
		return failed(err)
	}
	return prepared, ctx.Err()
}

func requireRegular(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return errors.New("expected a regular release file")
	}
	return nil
}
