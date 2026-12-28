// Package componentrelease orchestrates the release-authority boundary for
// optional desktop components. Staging is durable and retryable; publishing is
// explicit and uses LPBS's idempotent artifact identity.
package componentrelease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/targetmodel"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/deploy"
)

type Signer interface {
	SignComponent(context.Context, string) error
}

// VrooliSigner delegates the private-key operation to the managed credential
// authority CLI. The key never enters scenario-to-desktop memory or disk.
type VrooliSigner struct{ Executable string }

func (s VrooliSigner) SignComponent(ctx context.Context, stage string) error {
	executable := strings.TrimSpace(s.Executable)
	if executable == "" {
		executable = "vrooli"
	}
	cmd := exec.CommandContext(ctx, executable, "release-authority", "sign-component", "--stage", stage)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("managed component signing failed: %w (%s)", err, safeCommandSummary(output))
	}
	return nil
}

type Publisher interface {
	PublishComponent(context.Context, deploy.ComponentPublishRequest) (*deploy.ComponentPublishResult, error)
}

type Request struct {
	OwnerBundleDir string
	StageDir       string
	CatalogURL     string
	TrustAnchor    string
	RemoteProfile  string
	Platform       string
	Entry          component.Entry
}

type Result struct {
	SignedEntry component.SignedEntry          `json:"signed_entry"`
	Published   *deploy.ComponentPublishResult `json:"published"`
	StageDir    string                         `json:"stage_dir"`
}

func Publish(ctx context.Context, signer Signer, publisher Publisher, req Request) (*Result, error) {
	if signer == nil || publisher == nil {
		return nil, errors.New("component signer and publisher are required")
	}
	if strings.TrimSpace(req.OwnerBundleDir) == "" || strings.TrimSpace(req.StageDir) == "" || strings.TrimSpace(req.RemoteProfile) == "" {
		return nil, errors.New("owner bundle, stage directory, and remote profile are required")
	}
	publicKey, err := os.ReadFile(req.TrustAnchor)
	if err != nil {
		return nil, fmt.Errorf("read release trust anchor: %w", err)
	}
	source := component.Source{CatalogURL: req.CatalogURL, PublicKeyPEM: string(publicKey)}
	if err := source.Validate(); err != nil {
		return nil, fmt.Errorf("validate component catalog source: %w", err)
	}
	platform, arch, err := targetmodel.ProjectDesktopPlatform(req.Platform)
	if err != nil {
		return nil, fmt.Errorf("resolve component target: %w", err)
	}
	expectedOS := platform
	if expectedOS == "mac" {
		expectedOS = "darwin"
	}
	if req.Entry.OS != expectedOS || req.Entry.Arch != arch {
		return nil, fmt.Errorf("component entry target %s/%s does not match requested platform %s", req.Entry.OS, req.Entry.Arch, req.Platform)
	}
	artifactURL, err := componentArtifactURL(req.CatalogURL, req.Entry.ID, req.Entry.OS, req.Entry.Arch)
	if err != nil {
		return nil, err
	}
	if req.Entry.ArtifactURL != "" && req.Entry.ArtifactURL != artifactURL {
		return nil, errors.New("component artifact_url must identify this catalog entry and target")
	}
	req.Entry.ArtifactURL = artifactURL

	if err := ensurePrivateDirectory(req.StageDir); err != nil {
		return nil, err
	}
	archivePath := filepath.Join(req.StageDir, "component.tar.gz")
	entryPath := filepath.Join(req.StageDir, "entry.json")
	buildPath, err := os.CreateTemp(req.StageDir, ".component-build-*.tar.gz")
	if err != nil {
		return nil, fmt.Errorf("create component staging archive: %w", err)
	}
	buildPathName := buildPath.Name()
	if err := buildPath.Close(); err != nil {
		_ = os.Remove(buildPathName)
		return nil, err
	}
	_ = os.Remove(buildPathName)
	defer os.Remove(buildPathName)
	entry, err := bundle.PackageComponent(req.OwnerBundleDir, buildPathName, req.Entry)
	if err != nil {
		return nil, fmt.Errorf("package component: %w", err)
	}
	if err := installOrCompareArchive(buildPathName, archivePath, entry); err != nil {
		return nil, err
	}
	if err := writeOrCompareEntry(entryPath, entry); err != nil {
		return nil, err
	}

	return signAndPublish(ctx, signer, publisher, stagedPackage{dir: req.StageDir, entry: entry, publicKey: publicKey, remoteProfile: req.RemoteProfile, platform: req.Platform})
}

type stagedPackage struct {
	dir           string
	entry         component.Entry
	publicKey     []byte
	remoteProfile string
	platform      string
}

// signAndPublish signs a staged package once and uploads it. A second try
// uploads the package that was signed the first time.
func signAndPublish(ctx context.Context, signer Signer, publisher Publisher, stage stagedPackage) (*Result, error) {
	signedPath := filepath.Join(stage.dir, "entry.signed.json")
	signed, err := readSignedEntry(signedPath)
	if errors.Is(err, os.ErrNotExist) {
		if err := signer.SignComponent(ctx, stage.dir); err != nil {
			return nil, err
		}
		signed, err = readSignedEntry(signedPath)
	}
	if err != nil {
		return nil, fmt.Errorf("load signed component entry: %w", err)
	}
	if !sameCanonicalEntry(signed.Entry, stage.entry) {
		return nil, errors.New("signed component entry does not match the packaged stage")
	}
	if err := signed.Verify(string(stage.publicKey)); err != nil {
		return nil, fmt.Errorf("verify managed component signature: %w", err)
	}
	published, err := publisher.PublishComponent(ctx, deploy.ComponentPublishRequest{
		RemoteProfile: stage.remoteProfile, Entry: signed, ArchivePath: filepath.Join(stage.dir, "component.tar.gz"), Platform: stage.platform,
	})
	if err != nil {
		return nil, fmt.Errorf("publish component through LPBS: %w", err)
	}
	return &Result{SignedEntry: signed, Published: published, StageDir: stage.dir}, nil
}

func componentArtifactURL(raw, id, osName, arch string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return "", errors.New("component catalog URL must be an absolute URL without query or fragment")
	}
	query := url.Values{}
	query.Set("id", id)
	query.Set("os", osName)
	query.Set("arch", arch)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func ensurePrivateDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create component stage: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("component stage must be a real directory")
	}
	return os.Chmod(path, 0o700)
}

func installOrCompareArchive(built, target string, entry component.Entry) error {
	if existing, err := os.Open(target); err == nil {
		defer existing.Close()
		digest := sha256.New()
		if _, err := io.Copy(digest, existing); err != nil {
			return fmt.Errorf("read staged component archive: %w", err)
		}
		if hex.EncodeToString(digest.Sum(nil)) != entry.SHA256 {
			return errors.New("existing component archive differs from the newly packaged release")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect staged component archive: %w", err)
	}
	if err := os.Link(built, target); err != nil {
		return fmt.Errorf("install component archive without overwriting: %w", err)
	}
	return nil
}

func writeOrCompareEntry(path string, entry component.Entry) error {
	if existing, err := os.ReadFile(path); err == nil {
		var current component.Entry
		if err := json.Unmarshal(existing, &current); err != nil || !sameCanonicalEntry(current, entry) {
			return errors.New("existing unsigned component entry differs from the packaged release")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	encoded, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create unsigned component entry without overwriting: %w", err)
	}
	_, writeErr := file.Write(append(encoded, '\n'))
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func readSignedEntry(path string) (component.SignedEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return component.SignedEntry{}, err
	}
	var signed component.SignedEntry
	if err := json.Unmarshal(raw, &signed); err != nil {
		return signed, err
	}
	return signed, nil
}

func sameCanonicalEntry(a, b component.Entry) bool {
	left, leftErr := a.CanonicalBytes()
	right, rightErr := b.CanonicalBytes()
	return leftErr == nil && rightErr == nil && string(left) == string(right)
}

func safeCommandSummary(output []byte) string {
	text := strings.Join(strings.Fields(string(output)), " ")
	if len(text) > 256 {
		text = text[:256]
	}
	return text
}
