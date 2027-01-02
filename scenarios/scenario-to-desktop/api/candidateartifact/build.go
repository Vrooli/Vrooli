package candidateartifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/targetmodel"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	signedconfig "scenario-to-desktop-api/signing/generation"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/envkit-go"
	"github.com/vrooli/repo-contract-go/uibuild"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/desktopicon"
	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/signing"
	"scenario-to-desktop-api/signing/validation"
)

type CommandRunner interface {
	Run(context.Context, string, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, sourceRoot, dir string, args ...string) ([]byte, error) {
	rel, err := filepath.Rel(sourceRoot, dir)
	if err != nil || !filepath.IsLocal(rel) || len(args) == 0 || args[0] != "pnpm" && args[0] != "node" {
		return nil, errors.New("invalid package command or directory outside the pinned source")
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = envkit.WithOverlay(cmd.Environ(), envkit.ForeignScenario, envkit.Env{
		"VROOLI_ROOT=" + sourceRoot, "VROOLI_SOURCE_ROOT=" + sourceRoot,
		"VROOLI_RCL_ARTIFACT_ROOT=" + filepath.Join(sourceRoot, ".vrooli", "artifacts", "react-component-library"),
	})
	return cmd.CombinedOutput()
}

type PinnedUIBuilder struct{ Runner CommandRunner }

func (b PinnedUIBuilder) Build(ctx context.Context, scenarioRoot string) error {
	if b.Runner == nil {
		return errors.New("desktop UI command runner unavailable")
	}
	// The desktop owner validates this before packaging, but doing it here
	// also prevents a long dependency build for a known-invalid project.
	icon := filepath.Join(scenarioRoot, "platforms", "electron", "assets", "icon.png")
	if filepath.Base(scenarioRoot) == WebConsoleScenario {
		icon = filepath.Join(scenarioRoot, "ui", "public", "public", "icon-512.png")
	}
	if _, err := desktopicon.Read(icon, 512); err != nil {
		return fmt.Errorf("select a commit containing desktop artwork: %w", err)
	}
	sourceRoot := filepath.Dir(filepath.Dir(scenarioRoot))
	uiRoot := filepath.Join(scenarioRoot, "ui")
	var pkg struct {
		PackageManager  string            `json:"packageManager"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	raw, err := os.ReadFile(filepath.Join(uiRoot, "package.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return err
	}
	if !strings.HasPrefix(pkg.PackageManager, "pnpm@10.34.9+") || !strings.Contains(pkg.PackageManager, "sha512.") {
		return fmt.Errorf("pinned desktop UI package manager is not the expected integrity-pinned pnpm 10.34.9: %q", pkg.PackageManager)
	}
	version, err := b.Runner.Run(ctx, sourceRoot, uiRoot, "pnpm", "--version")
	if err != nil {
		return fmt.Errorf("check pnpm version: %w: %s", err, strings.TrimSpace(string(version)))
	}
	if strings.TrimSpace(string(version)) != "10.34.9" {
		return fmt.Errorf("pnpm version %q does not match source lock metadata", strings.TrimSpace(string(version)))
	}
	packages, err := uibuild.Requirements(sourceRoot, pkg.Dependencies, pkg.DevDependencies)
	if err != nil {
		return err
	}
	// Run the package-owned lifecycle from this source snapshot. Keep
	// generated outputs entirely inside the candidate workspace.
	for _, dependency := range packages {
		dir := filepath.Join(sourceRoot, "packages", dependency.Name)
		for _, command := range dependency.Build {
			if output, err := b.Runner.Run(ctx, sourceRoot, dir, command...); err != nil {
				return fmt.Errorf("build pinned shared package %s: %w: %s", dependency.Name, err, strings.TrimSpace(string(output)))
			}
		}
	}
	if output, err := b.Runner.Run(ctx, sourceRoot, uiRoot, "pnpm", "install", "--frozen-lockfile"); err != nil {
		return fmt.Errorf("install pinned UI dependencies: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if output, err := b.Runner.Run(ctx, sourceRoot, uiRoot, "pnpm", "run", "build"); err != nil {
		return fmt.Errorf("build pinned desktop UI: %w: %s", err, strings.TrimSpace(string(output)))
	}
	info, err := os.Stat(filepath.Join(uiRoot, "dist"))
	if err != nil || !info.IsDir() {
		return errors.New("pinned desktop UI build did not produce ui/dist")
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

func candidateSigner(ctx context.Context, scenario, expected string) (*signing.SigningConfig, error) {
	windows := strings.HasPrefix(expected, "authenticode:")
	if windows && runtime.GOOS != "windows" {
		return nil, errors.New("a native Windows publisher with the reviewed certificate store is required")
	}
	config, err := signing.NewFileRepository().Get(ctx, scenario)
	if err != nil {
		return nil, fmt.Errorf("read %s signing configuration: %w", scenario, err)
	}
	if windows {
		if config == nil || !config.Enabled {
			return nil, errors.New("enable the reviewed Windows store signer before preparing a candidate")
		}
		if _, err := signedconfig.WindowsCandidateSettings(config.Windows, expected); err != nil {
			return nil, err
		}
		return &signing.SigningConfig{Enabled: true, Windows: config.Windows}, nil
	}
	if config == nil || !config.Enabled || config.Linux == nil || config.Linux.ManagedKey == nil || strings.TrimSpace(config.Linux.ManagedKey.LogicalID) == "" {
		return nil, fmt.Errorf("configure managed Linux signing for %s before preparing a candidate", scenario)
	}
	key := strings.TrimSpace(config.Linux.GPGKeyID)
	if (len(key) != 40 && len(key) != 64) || strings.Trim(key, "0123456789abcdefABCDEF") != "" {
		return nil, fmt.Errorf("configure the full managed Linux signing fingerprint for %s", scenario)
	}
	if "gpg:"+key != expected {
		return nil, fmt.Errorf("the managed Linux signer for %s differs from the reviewed identity", scenario)
	}
	return config, nil
}

func (b ExistingBuildOwner) CheckSigner(ctx context.Context, scenario, expected string) error {
	cfg, err := candidateSigner(ctx, scenario, expected)
	if err != nil {
		return err
	}
	platform := "linux"
	if strings.HasPrefix(expected, "authenticode:") {
		platform = "windows"
		for _, name := range []string{"signtool.exe", "powershell.exe", "7z.exe"} {
			if _, err := exec.LookPath(name); err != nil {
				return fmt.Errorf("Windows release verification requires %s", name)
			}
		}
	}
	result := validation.NewValidator().ValidateForPlatform(cfg, platform)
	if result.Valid {
		// This checks the signing tool and key custody status without
		// materializing the private key or passphrase.
		result = validation.NewPrerequisiteChecker().CheckPlatformPrerequisites(ctx, cfg, platform)
	}
	if !result.Valid {
		if len(result.Errors) > 0 {
			problem := result.Errors[0]
			return fmt.Errorf("%s signing is unavailable: %s. %s", scenario, problem.Message, problem.Remediation)
		}
		return fmt.Errorf("%s signing prerequisites are unavailable", scenario)
	}
	return nil
}

func (b ExistingBuildOwner) Sign(ctx context.Context, scenario, expected, path string) ([]byte, error) {
	config, err := candidateSigner(ctx, scenario, expected)
	if err != nil {
		return nil, err
	}
	return build.SignLinuxCandidate(ctx, config, path)
}

func (b ExistingBuildOwner) Build(ctx context.Context, scenarioName, desktopPath, target string) (string, error) {
	if b.Service == nil || b.Store == nil {
		return "", errors.New("S2D build owner unavailable")
	}
	osName, arch, err := targetmodel.ProjectDesktopPlatform(target)
	if err != nil || arch != targetmodel.DesktopArchAMD64 || installerExtension(osName) == "" {
		return "", fmt.Errorf("unsupported candidate target %q", target)
	}
	id := uuid.NewString()
	status := build.NewBuildStatus(id, scenarioName, desktopPath, []string{target}, time.Now().UTC())
	status.Framework, status.TemplateType = "electron", build.CandidateSource
	b.Store.Save(status)
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Minute
	}
	buildCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, err = build.ExecuteScenarioBuild(buildCtx, b.Service, b.Store, id, build.ScenarioBuildRequest{ScenarioName: scenarioName, DesktopPath: desktopPath, Platforms: []string{target}, Clean: true, Unsigned: osName != "windows"})
	if err != nil {
		if errors.Is(buildCtx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("S2D candidate build timed out: %w", context.DeadlineExceeded)
		}
		return "", err
	}
	if err := buildCtx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("S2D candidate build timed out: %w", context.DeadlineExceeded)
		}
		return "", err
	}
	if status.Status != "ready" {
		return "", fmt.Errorf("S2D candidate build status %s: %v", status.Status, status.ErrorLog)
	}
	platform := status.PlatformResults[target]
	if platform == nil || platform.Status != build.PlatformBuildReady || strings.TrimSpace(platform.Artifact) == "" {
		return "", errors.New("S2D build owner completed without the requested installer")
	}
	if filepath.Dir(platform.Artifact) != filepath.Join(desktopPath, "dist-electron") || filepath.Ext(platform.Artifact) != installerExtension(osName) {
		return "", errors.New("the installer is outside the isolated candidate build")
	}
	return platform.Artifact, nil
}

var _ UIBuilder = PinnedUIBuilder{}
var _ Builder = ExistingBuildOwner{}

func installerExtension(osName string) string {
	switch osName {
	case "windows":
		return ".exe"
	case "linux":
		return ".AppImage"
	default:
		return ""
	}
}
