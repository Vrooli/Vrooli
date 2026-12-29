package candidateartifact

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
	"scenario-to-desktop-api/artifactcustody"
	signinggeneration "scenario-to-desktop-api/signing/generation"
	"scenario-to-desktop-api/signing/types"
)

// The native signing tools have no shell interpolation or file-based keys.
// Only an explicitly selected store signer can sign in a candidate workspace.
type windowsPublisher struct {
	signer    string
	timestamp string
}

func (p windowsPublisher) sign(ctx context.Context, path string) error {
	if runtime.GOOS != "windows" {
		return errors.New("Windows signing requires a native publisher")
	}
	key := strings.TrimPrefix(p.signer, "authenticode:")
	cmd := exec.CommandContext(ctx, "signtool.exe", "sign", "/q", "/sha1", key, "/fd", "SHA256", "/tr", p.timestamp, "/td", "SHA256", path)
	if cmd.Run() != nil {
		return errors.New("Windows publisher signing failed")
	}
	return p.verify(ctx, path)
}

func (p windowsPublisher) verify(ctx context.Context, path string) error {
	if runtime.GOOS != "windows" {
		return errors.New("Windows verification requires a native publisher")
	}
	if err := exec.CommandContext(ctx, "signtool.exe", "verify", "/q", "/pa", "/all", "/tw", path).Run(); err != nil {
		return errors.New("Windows rejected the executable signature or timestamp")
	}
	// /tw warns on an absent timestamp. Also require a valid embedded
	// Authenticode signature and a timestamp certificate on this exact file.
	const inspect = `$ErrorActionPreference = 'Stop'
$s = Get-AuthenticodeSignature -LiteralPath $env:VROOLI_VERIFY_EXECUTABLE
if ($s.Status -ne 'Valid' -or $s.SignatureType -ne 'Authenticode' -or $null -eq $s.TimeStamperCertificate -or $null -eq $s.SignerCertificate) { exit 1 }
[Console]::Write($s.SignerCertificate.Thumbprint)`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", inspect)
	cmd.Env = append(cmd.Environ(), "VROOLI_VERIFY_EXECUTABLE="+path)
	result, err := cmd.Output()
	if err != nil || "authenticode:"+strings.TrimSpace(string(result)) != p.signer {
		return errors.New("unverified timestamp or unexpected Windows publisher")
	}
	return nil
}

func (b ExistingBuildOwner) PrepareWindows(ctx context.Context, scenario, signer, desktop string) error {
	cfg, err := candidateSigner(ctx, scenario, signer)
	if err != nil {
		return err
	}
	if err := configureWindowsProject(desktop, cfg.Windows, signer); err != nil {
		return err
	}
	owner := windowsPublisher{signer: signer, timestamp: cfg.Windows.TimestampServer}
	paths, err := windowsServiceBinaries(filepath.Join(desktop, "bundle"), scenario)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := owner.sign(ctx, path); err != nil {
			return fmt.Errorf("sign bundled executable %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

func configureWindowsProject(desktop string, config *types.WindowsSigningConfig, signer string) error {
	settings, err := signinggeneration.WindowsCandidateSettings(config, signer)
	if err != nil {
		return err
	}
	manifest := filepath.Join(desktop, "package.json")
	pkg, err := readJSONMap(manifest)
	if err != nil {
		return err
	}
	build, _ := pkg["build"].(map[string]any)
	win, _ := build["win"].(map[string]any)
	targets, _ := win["target"].([]any)
	scripts, _ := pkg["scripts"].(map[string]any)
	if len(targets) != 1 || scripts["dist:win"] != "npm run build && electron-builder --win" ||
		scripts["predist:win"] != nil || scripts["postdist:win"] != nil ||
		build["publish"] != nil || build["afterAllArtifactBuild"] != nil || win["publish"] != nil || win["azureSignOptions"] != nil || win["signtoolOptions"] != nil {
		return errors.New("the generated project must have one unpublished Windows package target and no preconfigured signer")
	}
	target, _ := targets[0].(map[string]any)
	arch, _ := target["arch"].([]any)
	if target["target"] != "nsis" || len(arch) != 1 || arch[0] != "x64" {
		return errors.New("the desktop project must build the exact NSIS x64 package")
	}
	maps.Copy(win, settings)
	data, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(manifest, append(data, '\n'), 0600)
}

// Sign only first-party runtime and service binaries selected by the pinned
// manifest. Never scan a third-party payload and sign arbitrary files in it.
func windowsServiceBinaries(bundle, scenario string) ([]string, error) {
	var declaration struct {
		App struct {
			Scenario string `json:"scenario"`
		} `json:"app"`
		Services []struct {
			Type     string `json:"type"`
			Binaries map[string]struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
			} `json:"binaries"`
		} `json:"services"`
	}
	raw, err := os.ReadFile(filepath.Join(bundle, "bundle.json"))
	if err != nil || json.Unmarshal(raw, &declaration) != nil || declaration.App.Scenario != scenario {
		return nil, errors.New("invalid Windows service declaration")
	}
	files := map[string]bool{"runtime/win-x64/runtime.exe": true}
	for _, optional := range []string{"bin/vrooli.exe", "runtime/win-x64/runtimectl.exe"} {
		if _, err := os.Lstat(filepath.Join(bundle, filepath.FromSlash(optional))); err == nil {
			files[optional] = true
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	for _, svc := range declaration.Services {
		bin, ok := svc.Binaries["win-x64"]
		if !ok || svc.Type == "ui-bundle" {
			continue
		}
		if !fs.ValidPath(bin.Path) || !strings.HasPrefix(bin.Path, "bin/") || !strings.HasSuffix(bin.Path, ".exe") ||
			strings.ContainsAny(bin.Path, "\\:\x00") || bin.SHA256 != "" {
			return nil, errors.New("Windows signing requires a local unsealed service binary")
		}
		files[bin.Path] = true
	}
	var selected []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(bundle, filepath.FromSlash(name))
		real, err := filepath.EvalSymlinks(path)
		if err != nil || !strings.EqualFold(real, path) {
			return nil, errors.New("service signing cannot follow links or missing paths")
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, errors.New("missing Windows service executable")
		}
		selected = append(selected, path)
	}
	return selected, nil
}

type binaryVerifier func(context.Context, string) error

func verifiedBinary(ctx context.Context, path, name, signer string, verify binaryVerifier) (artifactcustody.WindowsBinary, error) {
	var empty artifactcustody.WindowsBinary
	digest, _, err := digestFile(path)
	if err != nil {
		return empty, err
	}
	f, err := openRegularFile(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	table, err := windowsinstaller.CertificateTableDigest(f)
	if err != nil {
		return empty, err
	}
	if err := verify(ctx, path); err != nil {
		return empty, err
	}
	// Prove that the verified path still identifies the same bytes after
	// platform verification. No recorded hash predates an in-place rewrite.
	current, err := os.Lstat(path)
	info, statErr := f.Stat()
	if err != nil || statErr != nil || !os.SameFile(current, info) {
		return empty, errors.New("Windows executable replaced during verification")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.NewSectionReader(f, 0, info.Size()))
	if err != nil || n != info.Size() || fmt.Sprintf("sha256:%x", h.Sum(nil)) != digest {
		return empty, errors.New("Windows executable changed during verification")
	}
	return artifactcustody.WindowsBinary{Bytes: n, Name: name, SHA256: digest, SignatureDigest: table, SignerRef: signer, TimestampVerified: true}, nil
}

func (b ExistingBuildOwner) VerifyWindows(ctx context.Context, scenario, signer, path string) (*artifactcustody.WindowsInventory, error) {
	if _, err := candidateSigner(ctx, scenario, signer); err != nil {
		return nil, err
	}
	owner := windowsPublisher{signer: signer}
	setup, err := verifiedBinary(ctx, path, filepath.Base(path), signer, owner.verify)
	if err != nil {
		return nil, fmt.Errorf("installer: %w", err)
	}
	dist := filepath.Dir(path)
	project, err := readJSONMap(filepath.Join(filepath.Dir(dist), "package.json"))
	if err != nil {
		return nil, err
	}
	build, _ := project["build"].(map[string]any)
	product, _ := build["productName"].(string)
	inventory := &artifactcustody.WindowsInventory{Installer: setup, Executable: product + ".exe", Payload: make(artifactcustody.WindowsPayload)}
	err = readInstaller(ctx, path, product, inventory.Payload, func(name, path, digest string) error {
		entry, err := verifiedBinary(ctx, path, name, signer, owner.verify)
		if err != nil || entry.SHA256 != digest {
			return fmt.Errorf("%q has no verified matching Windows publisher and timestamp", name)
		}
		if name == "Uninstall "+inventory.Executable && inventory.Uninstaller.Name == "" {
			inventory.Uninstaller = entry
		} else {
			inventory.Signed = append(inventory.Signed, entry)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(inventory.Signed, func(a, b artifactcustody.WindowsBinary) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if _, err := inventory.BuildInputs(setup.SHA256, signer); err != nil {
		return nil, err
	}
	return inventory, nil
}
