package buildinfo

import (
	"context"
	gobuildinfo "debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"

	"github.com/vrooli/vrooli/internal/shell"
)

const (
	buildTargetWindows = string(hostreqspec.PlatformWindows)
	buildTargetUnknown = "unknown"
)

// distributionTargetDarwinOS is the external release-artifact spelling. It
// remains the Darwin GOOS token because Go toolchains, release assets, and the keychain
// cross-build contract use GOOS names rather than deployment manifest names.
const distributionTargetDarwinOS = string(hostreqspec.PlatformDarwin)

// DistributionTarget is one supported prebuilt Vrooli CLI platform. This list
// is the single source of truth consumed by the release workflow and bridge.
type DistributionTarget struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

var distributionTargets = []DistributionTarget{
	{OS: string(hostreqspec.PlatformLinux), Arch: "amd64"},
	{OS: string(hostreqspec.PlatformLinux), Arch: "arm64"},
	{OS: distributionTargetDarwinOS, Arch: "amd64"},
	{OS: distributionTargetDarwinOS, Arch: "arm64"},
	{OS: string(hostreqspec.PlatformWindows), Arch: "amd64"},
	{OS: string(hostreqspec.PlatformWindows), Arch: "arm64"},
}

// DistributionTargets returns a copy of the supported release matrix.
func DistributionTargets() []DistributionTarget {
	return append([]DistributionTarget(nil), distributionTargets...)
}

// DistributionAssetName returns the canonical release asset name.
func DistributionAssetName(target DistributionTarget) string {
	suffix := ""
	if target.OS == buildTargetWindows {
		suffix = ".exe"
	}
	return fmt.Sprintf("vrooli_%s_%s%s", target.OS, target.Arch, suffix)
}

// DistributionBuildOptions describes one cross-compiled CLI artifact.
type DistributionBuildOptions struct {
	Root      string
	Output    string
	Target    DistributionTarget
	Version   string
	GitCommit string
	BuildTime time.Time
	Stdout    *os.File
	Stderr    *os.File
	// AllowMissingDarwinKeychain permits building a darwin target from a
	// non-darwin host, which produces a CLI with no macOS credential backend.
	// It exists for local convenience only; a release must never set it.
	AllowMissingDarwinKeychain bool
}

// DistributionArtifact is the binary and freshness metadata emitted by a build.
type DistributionArtifact struct {
	BinaryPath         string
	SidecarPath        string
	BuildReceiptPath   string
	Fingerprint        string
	ContextFingerprint string
	Target             DistributionTarget
}

var distributionRun = shell.Run
var distributionPublishFile = replaceManagedFile

// BuildDistribution cross-compiles the project-level vrooli CLI and writes the
// exact freshness fingerprint consumed by CheckStaleness. CGO is disabled for
// every target except darwin, whose Keychain adapter requires it.
func BuildDistribution(ctx context.Context, options DistributionBuildOptions) (DistributionArtifact, error) {
	if !isDistributionTarget(options.Target) {
		return DistributionArtifact{}, fmt.Errorf("unsupported distribution target %s/%s", options.Target.OS, options.Target.Arch)
	}
	root := strings.TrimSpace(options.Root)
	if root == "" {
		var err error
		root, err = ResolveSourceRoot()
		if err != nil {
			return DistributionArtifact{}, err
		}
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve distribution root: %w", err)
	}
	output := strings.TrimSpace(options.Output)
	if output == "" {
		return DistributionArtifact{}, errors.New("distribution output path is required")
	}
	if !filepath.IsAbs(output) {
		output = filepath.Join(root, output)
	}
	if err := rejectCanonicalRootDistributionDestination(output); err != nil {
		return DistributionArtifact{}, err
	}
	if err := os.MkdirAll(filepath.Dir(output), tuning.PermDir); err != nil {
		return DistributionArtifact{}, fmt.Errorf("create distribution directory: %w", err)
	}
	// Compile beside the destination so only a complete artifact is published.
	staged, err := os.CreateTemp(filepath.Dir(output), ".vrooli-distribution-*")
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("stage distribution output: %w", err)
	}
	stagedOutput := staged.Name()
	if err := staged.Close(); err != nil {
		_ = os.Remove(stagedOutput)
		return DistributionArtifact{}, fmt.Errorf("close staged distribution output: %w", err)
	}
	_ = os.Remove(stagedOutput)
	defer os.Remove(stagedOutput)
	defer os.Remove(stagedOutput + ".fp")
	defer os.Remove(VersionedBuildReceiptPath(stagedOutput))

	version := strings.TrimPrefix(strings.TrimSpace(options.Version), "v")
	if version == "" {
		version = "dev"
	}
	gitCommit := strings.TrimSpace(options.GitCommit)
	if gitCommit == "" {
		gitCommit = resolveDistributionGitCommit(root)
	}
	buildTime := options.BuildTime.UTC()
	if buildTime.IsZero() {
		buildTime = clock.Real{}.Now()
	}
	cgoEnabled, err := distributionCgoSetting(options.Target, options.AllowMissingDarwinKeychain)
	if err != nil {
		return DistributionArtifact{}, err
	}
	env := append([]string(nil), os.Environ()...)
	env = values.SetEnv(env, "CGO_ENABLED", cgoEnabled)
	env = values.SetEnv(env, "GOOS", options.Target.OS)
	env = values.SetEnv(env, "GOARCH", options.Target.Arch)
	goCommand, err := exec.LookPath("go")
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve Go compiler command: %w", err)
	}
	invocation, err := ResolveGoToolchainInvocation(goCommand, env)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve Go launcher contract: %w", err)
	}
	goCommand, env = invocation.Command, invocation.Environment
	env = shell.ToolchainEnvironment(goCommand, env)
	goEnvDir, err := os.MkdirTemp("", "vrooli-distribution-goenv-*")
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("stage persistent Go configuration: %w", err)
	}
	defer os.RemoveAll(goEnvDir)
	env, err = PinGoEnvironmentConfig(ctx, root, goCommand, goEnvDir, env)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("pin persistent Go configuration: %w", err)
	}
	goRoot := invocation.GOROOT
	if goRoot == "" {
		settings, settingsErr := effectiveGoSettings(ctx, root, goCommand, env, true)
		if settingsErr != nil {
			return DistributionArtifact{}, fmt.Errorf("resolve selected GOROOT: %w", settingsErr)
		}
		goRoot = settings["GOROOT"]
	}
	goFlags := []string{"-trimpath"}
	policy, policyErr := buildflags.Load(root)
	if policyErr != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve distribution build-flag policy: %w", policyErr)
	}
	if len(policy.For("distribution")) > 0 {
		goFlags = policy.For("distribution")
	}
	_, plannedOverlays, cleanupOverlay, err := distributionOverlay(root, options.Target)
	if err != nil {
		return DistributionArtifact{}, err
	}
	defer cleanupOverlay()
	snapshot, err := CaptureExecutableCompilerInputSnapshot(ctx, root, "vrooli", GoCompilerInputOptions{
		Context:                     ctx,
		Root:                        root,
		GoCommand:                   goCommand,
		GoCommandAuthorityPath:      invocation.AuthorityPath,
		Environment:                 env,
		IncludeRuntimeHomeAuthority: true,
		Target:                      "./cmd/vrooli",
		BuildFlags:                  goFlags,
		Overlays:                    plannedOverlays,
	}, "")
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("capture distribution compiler inputs: %w", err)
	}
	defer snapshot.Remove(context.WithoutCancel(ctx))
	root = snapshot.Dir
	goCommand = CompilerSnapshotGoCommand(snapshot.Dir)
	env = values.SetEnv(env, "GOROOT", filepath.Join(snapshot.Dir, CapturedGoRootDir))
	env = values.SetEnv(env, "GOMODCACHE", filepath.Join(snapshot.Dir, CapturedModuleCacheDir))
	env = RebindGoToolchainEnvironment(env, goRoot, snapshot.Dir)
	goCommandAuthorityPath := ""
	if invocation.AuthorityPath != "" {
		goCommandAuthorityPath = CapturedGoLauncherPath(snapshot.Dir)
	}
	env = shell.ToolchainEnvironment(goCommand, env)
	// The same captured repo contract drives build flags, runtime-home linker
	// data, source fingerprint and the compiler invocation.
	snapshotPolicy, err := buildflags.Load(root)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve captured distribution build-flag policy: %w", err)
	}
	snapshotFlags := []string{"-trimpath"}
	if len(snapshotPolicy.For("distribution")) > 0 {
		snapshotFlags = snapshotPolicy.For("distribution")
	}
	if !slices.Equal(snapshotFlags, goFlags) {
		return DistributionArtifact{}, errors.New("distribution build-flag policy changed while compiler inputs were captured")
	}
	runtimeHomeFlag, err := RuntimeHomeBuildFlag(root)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("freeze distribution runtime-home authority: %w", err)
	}
	report, err := ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireGoFiles: true,
	}, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("compute captured vrooli fingerprint: %w", err)
	}
	overlayArgs, overlays, cleanupSnapshotOverlay, err := distributionOverlay(root, options.Target)
	if err != nil {
		return DistributionArtifact{}, err
	}
	defer cleanupSnapshotOverlay()
	buildContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Context: ctx,
		Root:    root, GoCommand: goCommand, GoCommandAuthorityPath: goCommandAuthorityPath, Environment: env, Target: "./cmd/vrooli",
		BuildFlags: goFlags, Overlays: overlays, IncludeRuntimeHomeAuthority: true,
	})
	if err != nil {
		return DistributionArtifact{}, fmt.Errorf("resolve captured distribution build context: %w", err)
	}
	sourceReceipt, err := NewExecutableFingerprintReceipt("vrooli", report.Fingerprint)
	if err != nil {
		return DistributionArtifact{}, err
	}
	buildReceipt, err := NewExecutableBuildReceipt(sourceReceipt, buildContext)
	if err != nil {
		return DistributionArtifact{}, err
	}
	ldflags := fmt.Sprintf(
		"-s -w -X github.com/vrooli/vrooli/internal/buildinfo.Fingerprint=%s -X github.com/vrooli/vrooli/internal/buildinfo.BuildContextFingerprint=%s -X github.com/vrooli/vrooli/internal/buildinfo.GitCommit=%s -X github.com/vrooli/vrooli/internal/buildinfo.BuildTime=%s -X main.vrooliVersion=%s",
		report.Fingerprint, buildReceipt.ContextFingerprint, gitCommit, buildTime.Format(time.RFC3339), version,
	)
	ldflags += " " + runtimeHomeFlag
	buildArgs := append([]string{"build"}, goFlags...)
	buildArgs = append(buildArgs, overlayArgs...)
	buildArgs = append(buildArgs, "-ldflags", ldflags, "-o", stagedOutput, "./cmd/vrooli")
	if err := distributionRun(shell.Spec{
		Context: ctx,
		Name:    goCommand,
		Args:    buildArgs,
		Dir:     root,
		Env:     env,
		Stdout:  options.Stdout,
		Stderr:  options.Stderr,
	}); err != nil {
		return DistributionArtifact{}, fmt.Errorf("cross-compile vrooli for %s/%s: %w", options.Target.OS, options.Target.Arch, err)
	}
	if err := verifyDarwinKeychainLinked(stagedOutput, options.Target, options.AllowMissingDarwinKeychain); err != nil {
		return DistributionArtifact{}, err
	}
	if err := WriteExecutableBuildReceipt(stagedOutput, buildReceipt); err != nil {
		return DistributionArtifact{}, fmt.Errorf("stage distribution fingerprint: %w", err)
	}
	if err := PublishExecutableBuildBundleContext(ctx, stagedOutput, output); err != nil {
		return DistributionArtifact{}, fmt.Errorf("publish distribution artifact bundle: %w", err)
	}
	return DistributionArtifact{
		BinaryPath:         output,
		SidecarPath:        output + ".fp",
		BuildReceiptPath:   VersionedBuildReceiptPath(output),
		Fingerprint:        report.Fingerprint,
		ContextFingerprint: buildReceipt.ContextFingerprint,
		Target:             options.Target,
	}, nil
}

func rejectCanonicalRootDistributionDestination(output string) error {
	if filepath.Base(output) != "vrooli" && filepath.Base(output) != "vrooli.exe" {
		return nil
	}
	home, err := homeDirFn()
	if err != nil {
		return fmt.Errorf("verify distribution destination is not the serving root: %w", err)
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if filepath.Clean(filepath.Dir(output)) == filepath.Clean(bin) {
		return fmt.Errorf("distribution output cannot replace the canonical serving root %s; use the root activation owner", output)
	}
	outputParent, outputErr := filepath.EvalSymlinks(filepath.Dir(output))
	binParent, binErr := filepath.EvalSymlinks(bin)
	if outputErr == nil && binErr == nil && filepath.Clean(outputParent) == filepath.Clean(binParent) {
		return fmt.Errorf("distribution output cannot replace the canonical serving root %s through a parent alias; use the root activation owner", output)
	}
	return nil
}

// distributionOverlay substitutes a Windows-only unsupported handler for the
// Linux pstore collector. Native Windows lifecycle support is intentionally out
// of scope, but the release artifact must still compile and report this
// safeguard as unsupported. The replacement lives beneath internal/buildinfo,
// so the normal source fingerprint covers it along with every other build input.
func distributionOverlay(root string, target DistributionTarget) ([]string, []GoOverlayEntry, func(), error) {
	if target.OS != string(hostreqspec.PlatformWindows) {
		return nil, nil, func() {}, nil
	}
	replaceFrom := filepath.Join(root, "internal", "safeguards", "pstore-observability", "handler.go")
	replaceWith := filepath.Join(root, "internal", "buildinfo", "testdata", "pstore_observability_windows.go")
	for _, path := range []string{replaceFrom, replaceWith} {
		if _, err := os.Stat(path); err != nil {
			return nil, nil, func() {}, fmt.Errorf("prepare Windows distribution overlay: %w", err)
		}
	}
	overlay, err := os.CreateTemp("", "vrooli-windows-overlay-*.json")
	if err != nil {
		return nil, nil, func() {}, fmt.Errorf("create Windows distribution overlay: %w", err)
	}
	cleanup := func() { _ = os.Remove(overlay.Name()) }
	payload := struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: map[string]string{replaceFrom: replaceWith}}
	if err := json.NewEncoder(overlay).Encode(payload); err != nil {
		_ = overlay.Close()
		cleanup()
		return nil, nil, func() {}, fmt.Errorf("write Windows distribution overlay: %w", err)
	}
	if err := overlay.Close(); err != nil {
		cleanup()
		return nil, nil, func() {}, fmt.Errorf("close Windows distribution overlay: %w", err)
	}
	return []string{"-overlay", overlay.Name()}, []GoOverlayEntry{{
		ReplacedPath:    replaceFrom,
		ReplacementPath: replaceWith,
	}}, cleanup, nil
}

// distributionCgoSetting decides CGO_ENABLED for one target.
//
// Every target but darwin builds cgo-free, which keeps the artifact static and
// portable. darwin is the exception on purpose: the macOS Keychain adapter in
// internal/securestore is guarded by `//go:build darwin && cgo`, so a
// CGO_ENABLED=0 darwin build silently selects the ErrProviderAbsent fallback and
// ships a CLI with no credential backend at all. Linking the Security framework
// needs the macOS SDK, so that build has to happen on a darwin host.
func distributionCgoSetting(target DistributionTarget, allowMissingDarwinKeychain bool) (string, error) {
	if target.OS != distributionTargetDarwinOS {
		return "0", nil
	}
	if runtime.GOOS == distributionTargetDarwinOS {
		return "1", nil
	}
	if allowMissingDarwinKeychain {
		return "0", nil
	}
	return "", fmt.Errorf(
		"refusing to build darwin/%s from a %s host: the macOS Keychain adapter requires cgo and the macOS SDK, "+
			"and a cgo-free darwin build ships with no credential backend. "+
			"Build darwin targets on a macOS runner, or pass --allow-missing-darwin-keychain for a local throwaway build",
		target.Arch, runtime.GOOS)
}

// verifyDarwinKeychainLinked reads the freshly built binary's own recorded build
// settings and fails when a darwin artifact was produced without cgo. A Go
// binary carries CGO_ENABLED in its build info, so this holds on any host and
// cannot be defeated by an environment that quietly disabled cgo mid-build.
func verifyDarwinKeychainLinked(output string, target DistributionTarget, allowMissingDarwinKeychain bool) error {
	if target.OS != distributionTargetDarwinOS || allowMissingDarwinKeychain {
		return nil
	}
	info, err := gobuildinfo.ReadFile(output)
	if err != nil {
		return fmt.Errorf("read build settings for darwin/%s: %w", target.Arch, err)
	}
	for _, setting := range info.Settings {
		if setting.Key != "CGO_ENABLED" {
			continue
		}
		if setting.Value == "1" {
			return nil
		}
		return fmt.Errorf(
			"darwin/%s was built with CGO_ENABLED=%s, so it has no macOS Keychain adapter and every credentialed resource would report an absent provider",
			target.Arch, setting.Value)
	}
	return fmt.Errorf("darwin/%s build info records no CGO_ENABLED setting; cannot prove the Keychain adapter is linked", target.Arch)
}

func isDistributionTarget(target DistributionTarget) bool {
	for _, supported := range distributionTargets {
		if target == supported {
			return true
		}
	}
	return false
}

func resolveDistributionGitCommit(root string) string {
	out, err := shell.Output(shell.Spec{Name: "git", Args: []string{"rev-parse", "HEAD"}, Dir: root})
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return buildTargetUnknown
	}
	return strings.TrimSpace(string(out))
}

// HostDistributionTarget returns the current runtime target when supported.
func HostDistributionTarget() (DistributionTarget, bool) {
	target := DistributionTarget{OS: runtime.GOOS, Arch: runtime.GOARCH}
	return target, isDistributionTarget(target)
}
