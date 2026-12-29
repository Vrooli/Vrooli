package releaseinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestPrepareRuntimeLocalMediaFeedsReviewedInstall(t *testing.T) {
	f := newRuntimeFixture(t)
	home := t.TempDir()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	o := f.optionsFor(t, home, "v1.2.3")
	o.Runtime.Files, o.Runtime.ReviewOnly = f.dir, true
	o.ReleaseBaseURL, o.Download = "", nil
	prepared, err := prepareRuntime(t.Context(), PrepareRuntimeOptions{Target: target, Version: "v1.2.3", Files: f.dir}, f.anchor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.BinaryPath != filepath.Join(f.dir, publicbundle.CLIAssetName(target)) {
		t.Fatalf("binary path = %q", prepared.BinaryPath)
	}
	o.ManifestPath, o.SignaturePath, o.PublicKeyPath = prepared.ManifestPath, prepared.SignaturePath, prepared.PublicKeyPath
	o.BinaryPath, o.SidecarPath = prepared.BinaryPath, prepared.SidecarPath
	review, err := installRuntime(t.Context(), o, f.anchor)
	if err != nil || review.Plan.LocalBytes == 0 || review.Plan.DownloadBytes != 0 {
		t.Fatalf("review = %+v, %v", review.Plan, err)
	}
	o.Runtime.ReviewOnly, o.Runtime.ReviewedSHA256 = false, review.Plan.ReviewSHA256
	installed, err := installRuntime(t.Context(), o, f.anchor)
	if err != nil || installed.BinaryPath == "" {
		t.Fatalf("install = %+v, %v", installed, err)
	}
}

func TestPrepareRuntimeReleaseAddressUsesSignedFilesOnly(t *testing.T) {
	f := newRuntimeFixture(t)
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	f.optionsFor(t, t.TempDir(), "v1.2.3")
	fetched := []string{}
	fetch := func(_ context.Context, address, path string, limit int64) error {
		name := filepath.Base(address)
		if !strings.HasPrefix(address, "https://fixture.invalid/release/") || limit <= 0 {
			return errors.New("unexpected release address")
		}
		raw, err := os.ReadFile(filepath.Join(f.dir, name))
		if err != nil {
			return err
		}
		fetched = append(fetched, name)
		return os.WriteFile(path, raw, 0o600)
	}
	prepared, err := prepareRuntime(t.Context(), PrepareRuntimeOptions{Target: target, Version: "v1.2.3", ReleaseBaseURL: "https://fixture.invalid/release/"}, f.anchor, fetch)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(prepared.ManifestPath)
	prepared.Close()
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepared files remain: %v", err)
	}
	if strings.Join(fetched, ",") != "SHA256SUMS,SHA256SUMS.sig,vrooli-release.pub,"+publicbundle.CLIAssetName(target)+","+publicbundle.CLIAssetName(target)+".fp" {
		t.Fatalf("fetched = %v", fetched)
	}

	for name, mutate := range map[string]func(*PrepareRuntimeOptions){
		"plaintext":   func(o *PrepareRuntimeOptions) { o.ReleaseBaseURL = "http://fixture.invalid/release" },
		"credentials": func(o *PrepareRuntimeOptions) { o.ReleaseBaseURL = "https://user@fixture.invalid/release" },
		"both":        func(o *PrepareRuntimeOptions) { o.Files = f.dir },
		"neither":     func(o *PrepareRuntimeOptions) { o.ReleaseBaseURL = "" },
		"floating":    func(o *PrepareRuntimeOptions) { o.Version = "latest" },
		"arm64":       func(o *PrepareRuntimeOptions) { o.Target.Arch = "arm64" },
	} {
		t.Run(name, func(t *testing.T) {
			options := PrepareRuntimeOptions{Target: target, Version: "v1.2.3", ReleaseBaseURL: "https://fixture.invalid/release/"}
			mutate(&options)
			raw, err := os.ReadFile(filepath.Join(f.dir, publicbundle.CLIAssetName(target)))
			if err != nil {
				t.Fatal(err)
			}
			tampered := func(_ context.Context, address, path string, limit int64) error {
				name := filepath.Base(address)
				if name == publicbundle.CLIAssetName(target) {
					raw[0] ^= 1
				}
				return os.WriteFile(path, raw, 0o600)
			}
			if _, err := prepareRuntime(t.Context(), options, f.anchor, tampered); err == nil {
				t.Fatal("unsafe or untampered selection accepted")
			}
		})
	}
	// A substituted public key never becomes the trust anchor.
	close := prepared
	prepared2, err := prepareRuntime(t.Context(), PrepareRuntimeOptions{Target: target, Version: "v1.2.3", ReleaseBaseURL: "https://fixture.invalid/release/"}, []byte("other anchor"), func(_ context.Context, address, path string, limit int64) error {
		raw, err := os.ReadFile(filepath.Join(f.dir, filepath.Base(address)))
		if err != nil {
			return err
		}
		return os.WriteFile(path, raw, 0o600)
	})
	close.Close()
	if err == nil {
		prepared2.Close()
		t.Fatal("substituted release key accepted")
	}
}

func TestVerifiedPreviousRuntimeOnlyReturnsRetainedVerifiedPredecessor(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	install := func(version string) Result {
		o := f.optionsFor(t, home, version)
		review := f.prepare(t, o)
		result, err := installRuntime(ctx, o, f.anchor)
		if err != nil {
			t.Fatal(err)
		}
		if result.BinaryPath == "" || review.Plan.ManifestSHA256 == "" {
			t.Fatal("incomplete install")
		}
		return result
	}
	first := install("v1.0.0")
	if _, found, err := verifiedPreviousRuntime(ctx, home, target, f.anchor); err != nil || found {
		t.Fatalf("first release reported a predecessor: %v %v", found, err)
	}
	second := install("v1.0.1")
	previous, found, err := verifiedPreviousRuntime(ctx, home, target, f.anchor)
	if err != nil || !found || previous.Version != "v1.0.0" || previous.BinaryPath != first.BinaryPath || previous.ManifestSHA256 == "" {
		t.Fatalf("previous = %+v, %v %v", previous, found, err)
	}
	if err := os.WriteFile(second.BinaryPath, []byte("broken"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, found, err := verifiedPreviousRuntime(ctx, home, target, f.anchor); err != nil || !found || got.ManifestSHA256 != previous.ManifestSHA256 {
		t.Fatalf("damaged active release hid its verified predecessor: %+v %v %v", got, found, err)
	}
	if err := os.WriteFile(filepath.Join(first.InstallDir, "extra"), []byte("stranger"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := verifiedPreviousRuntime(ctx, home, target, f.anchor); err == nil || !found {
		t.Fatalf("damaged predecessor accepted: %v %v", found, err)
	}
}
