package candidateartifact

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/signing"
)

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

type PinnedUIBuilder struct{ Runner CommandRunner }

func (b PinnedUIBuilder) Build(ctx context.Context, scenarioRoot string) error {
	if b.Runner == nil {
		return errors.New("LPBS UI command runner unavailable")
	}
	uiRoot := filepath.Join(scenarioRoot, "ui")
	var pkg struct {
		PackageManager string `json:"packageManager"`
	}
	raw, err := os.ReadFile(filepath.Join(uiRoot, "package.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return err
	}
	if !strings.HasPrefix(pkg.PackageManager, "pnpm@10.34.9+") || !strings.Contains(pkg.PackageManager, "sha512.") {
		return fmt.Errorf("pinned LPBS UI package manager is not the expected integrity-pinned pnpm 10.34.9: %q", pkg.PackageManager)
	}
	version, err := b.Runner.Run(ctx, uiRoot, "pnpm", "--version")
	if err != nil {
		return fmt.Errorf("check pnpm version: %w: %s", err, strings.TrimSpace(string(version)))
	}
	if strings.TrimSpace(string(version)) != "10.34.9" {
		return fmt.Errorf("pnpm version %q does not match source lock metadata", strings.TrimSpace(string(version)))
	}
	if output, err := b.Runner.Run(ctx, uiRoot, "pnpm", "install", "--frozen-lockfile"); err != nil {
		return fmt.Errorf("install pinned UI dependencies: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if output, err := b.Runner.Run(ctx, uiRoot, "pnpm", "run", "build"); err != nil {
		return fmt.Errorf("build pinned LPBS UI: %w: %s", err, strings.TrimSpace(string(output)))
	}
	info, err := os.Stat(filepath.Join(uiRoot, "dist"))
	if err != nil || !info.IsDir() {
		return errors.New("pinned LPBS UI build did not produce ui/dist")
	}
	return nil
}

// ExistingBuildOwner adapts S2D's current build owner to a synchronous
// candidate materialization call while preserving the build-domain behavior.
type ExistingBuildOwner struct {
	Service build.Service
	Store   build.Store
	Timeout time.Duration
}

func (b ExistingBuildOwner) Build(ctx context.Context, scenarioName, desktopPath, target string) (BuildResult, error) {
	if b.Service == nil || b.Store == nil {
		return BuildResult{}, errors.New("S2D build owner unavailable")
	}
	if target != TargetLinuxX64 {
		return BuildResult{}, fmt.Errorf("unsupported candidate target %q", target)
	}
	config, err := signing.NewFileRepository().Get(ctx, scenarioName)
	if err != nil || config == nil || !config.Enabled || config.Linux == nil || strings.TrimSpace(config.Linux.GPGKeyID) == "" || config.Linux.ManagedKey == nil {
		return BuildResult{}, errors.New("configured managed Linux signer is required for candidate materialization")
	}
	scriptPath := filepath.Join(desktopPath, "scripts", "sign-linux-artifacts.js")
	script, err := os.ReadFile(scriptPath)
	if err != nil {
		return BuildResult{}, fmt.Errorf("read pinned LPBS signer script: %w", err)
	}
	match := regexp.MustCompile(`const GPG_KEY_ID = ["']([^"']+)["']`).FindSubmatch(script)
	if len(match) != 2 || !strings.EqualFold(strings.TrimSpace(string(match[1])), strings.TrimSpace(config.Linux.GPGKeyID)) {
		return BuildResult{}, errors.New("pinned LPBS signer script key does not match the configured S2D managed signer")
	}
	id := uuid.NewString()
	status := build.NewBuildStatus(id, scenarioName, desktopPath, []string{target}, time.Now().UTC())
	status.Framework, status.TemplateType = "electron", "candidate-source"
	b.Store.Save(status)
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Minute
	}
	buildCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, err = build.ExecuteScenarioBuild(buildCtx, b.Service, b.Store, id, build.ScenarioBuildRequest{ScenarioName: scenarioName, DesktopPath: desktopPath, Platforms: []string{target}, Clean: true, Unsigned: false})
	if err != nil {
		if errors.Is(buildCtx.Err(), context.DeadlineExceeded) {
			return BuildResult{}, errors.New("S2D candidate build timed out")
		}
		return BuildResult{}, err
	}
	if err := buildCtx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return BuildResult{}, errors.New("S2D candidate build timed out")
		}
		return BuildResult{}, err
	}
	if status.Status != "ready" {
		return BuildResult{}, fmt.Errorf("S2D candidate build status %s: %v", status.Status, status.ErrorLog)
	}
	platform := status.PlatformResults[target]
	if platform == nil || platform.Status != build.PlatformBuildReady || strings.TrimSpace(platform.Artifact) == "" {
		return BuildResult{}, errors.New("S2D build owner completed without the requested AppImage")
	}
	return verifyBuiltSignature(platform.Artifact, "gpg:"+strings.TrimSpace(config.Linux.GPGKeyID))
}

type linuxSigningMetadata struct {
	Schema    string                         `json:"schema_version"`
	Platform  string                         `json:"platform"`
	Artifacts []linuxSigningMetadataArtifact `json:"artifacts"`
}
type linuxSigningMetadataArtifact struct {
	Artifact        string `json:"artifact"`
	Signature       string `json:"signature"`
	Platform        string `json:"platform"`
	Architecture    string `json:"architecture"`
	SHA512          string `json:"sha512"`
	SignatureSHA512 string `json:"signature_sha512"`
}

func verifyBuiltSignature(artifactPath, signerRef string) (BuildResult, error) {
	artifact, err := os.ReadFile(artifactPath)
	if err != nil {
		return BuildResult{}, err
	}
	signaturePath := artifactPath + ".asc"
	signature, err := os.ReadFile(signaturePath)
	if err != nil {
		return BuildResult{}, fmt.Errorf("signed candidate AppImage signature is unavailable: %w", err)
	}
	metadataPath := filepath.Join(filepath.Dir(artifactPath), "linux-update-metadata.json")
	metadataBytes, err := os.ReadFile(metadataPath)
	if err != nil {
		return BuildResult{}, fmt.Errorf("signed candidate AppImage metadata is unavailable: %w", err)
	}
	var metadata linuxSigningMetadata
	if err := json.Unmarshal(metadataBytes, &metadata); err != nil || metadata.Schema != "vrooli.linux-update-metadata.v1" || metadata.Platform != "linux" {
		return BuildResult{}, errors.New("signed candidate AppImage metadata is invalid")
	}
	artifactHash := sha512.Sum512(artifact)
	signatureHash := sha512.Sum512(signature)
	artifactSHA, signatureSHA := hex.EncodeToString(artifactHash[:]), hex.EncodeToString(signatureHash[:])
	matched := 0
	for _, row := range metadata.Artifacts {
		if row.Artifact == filepath.Base(artifactPath) {
			matched++
			if row.Signature != filepath.Base(signaturePath) || row.Platform != "linux" || row.Architecture != "x64" || row.SHA512 != artifactSHA || row.SignatureSHA512 != signatureSHA {
				return BuildResult{}, errors.New("signed candidate AppImage metadata does not match the exact bytes or target")
			}
		}
	}
	if matched != 1 || signerRef == "gpg:" {
		return BuildResult{}, errors.New("signed candidate AppImage requires one exact metadata row and signer identity")
	}
	return BuildResult{ArtifactPath: artifactPath, SignatureDigest: "sha512:" + signatureSHA, SignerRef: signerRef}, nil
}

var _ UIBuilder = PinnedUIBuilder{}
var _ Builder = ExistingBuildOwner{}
