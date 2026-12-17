// Package nodebundle is the single authority for the cross-platform Bridge
// node bundle: the Vrooli CLI, Bridge CLI, and node agent for one target, their
// release/local filenames, and their shared freshness sidecar. Release
// packaging, Bridge onboarding prebuilds, and the release installer all consume
// this contract instead of re-declaring module paths or asset names.
package nodebundle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

// Target is one supported node bundle target, shared with the release matrix.
type Target = buildinfo.DistributionTarget

// Targets returns the supported node bundle targets in stable order.
func Targets() []Target { return buildinfo.DistributionTargets() }

// Supported reports whether target is in the supported release/node matrix.
func Supported(target Target) bool {
	for _, candidate := range Targets() {
		if candidate == target {
			return true
		}
	}
	return false
}

func extension(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

// CLIAssetName returns the release asset name of the Vrooli CLI for target.
func CLIAssetName(target Target) string {
	return buildinfo.DistributionAssetName(target)
}

// BridgeCLIAssetName returns the release asset name of the Bridge CLI for target.
func BridgeCLIAssetName(target Target) string {
	return fmt.Sprintf("vrooli-bridge-cli_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AgentAssetName returns the release asset name of the node agent for target.
func AgentAssetName(target Target) string {
	return fmt.Sprintf("vrooli-bridge-agent_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// WatchdogAssetName returns the release asset name of the emergency watchdog
// binary that the host safeguard publishes for target.
func WatchdogAssetName(target Target) string {
	return fmt.Sprintf("vrooli-watchdog_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AutohealLoopAssetName returns the release asset name of the autoheal loop
// binary for target.
func AutohealLoopAssetName(target Target) string {
	return fmt.Sprintf("vrooli-autoheal-loop_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AutohealLoopManifestAssetName returns the release asset name of the autoheal
// loop freshness manifest that accompanies its prebuilt binary.
func AutohealLoopManifestAssetName(target Target) string {
	return AutohealLoopAssetName(target) + cliutil.FreshnessManifestSuffix
}

// Paths returns the CLI, Bridge CLI, and agent binary paths for one layout.
// Release layout uses versioned release asset names; local layout uses the
// installed executable names the node bootstrap and Bridge transport expect.
func Paths(target Target, releaseLayout bool) (string, string, string) {
	if releaseLayout {
		return CLIAssetName(target), BridgeCLIAssetName(target), AgentAssetName(target)
	}
	suffix := extension(target.OS)
	return "vrooli" + suffix, "vrooli-bridge" + suffix, "vrooli-bridge-agent" + suffix
}

// SupportPaths returns the watchdog, autoheal loop, and autoheal loop freshness
// manifest names for one layout.
func SupportPaths(target Target, releaseLayout bool) (string, string, string) {
	if releaseLayout {
		return WatchdogAssetName(target), AutohealLoopAssetName(target), AutohealLoopManifestAssetName(target)
	}
	suffix := extension(target.OS)
	loop := "vrooli-autoheal-loop" + suffix
	return "vrooli-watchdog" + suffix, loop, loop + cliutil.FreshnessManifestSuffix
}

// BuildOptions describes one node bundle build.
type BuildOptions struct {
	Root                       string
	OutDir                     string
	Target                     Target
	Version                    string
	ReleaseLayout              bool
	SkipExisting               bool
	AllowMissingDarwinKeychain bool

	// TEST SEAMS — production leaves these nil.
	BuildDistribution     func(context.Context, buildinfo.DistributionBuildOptions) (buildinfo.DistributionArtifact, error)
	RunCommand            func(ctx context.Context, dir, name string, args, env []string) error
	WatchdogFingerprint   func(root string) (string, error)
	RuntimeHomeFlag       func(root string) (string, error)
	LoopFreshnessManifest func(root, loopBaseName string) (cliutil.FreshnessManifest, error)
}

// BuildResult reports the three executables and their shared fingerprint.
type BuildResult struct {
	Target               Target
	Vrooli               string
	VrooliSidecar        string
	BridgeCLI            string
	BridgeSidecar        string
	Agent                string
	AgentSidecar         string
	Watchdog             string
	AutohealLoop         string
	AutohealLoopManifest string
	Fingerprint          string
	VrooliBootstrapOnly  bool
}

// Build builds one target's node bundle into OutDir. The Bridge CLI and agent
// are cgo-free cross-builds that inherit the Vrooli CLI freshness fingerprint,
// so a node never needs Go or a source build when a complete bundle is present.
func Build(ctx context.Context, options BuildOptions) (BuildResult, error) {
	target := options.Target
	if !Supported(target) {
		return BuildResult{}, fmt.Errorf("unsupported bridge node target %s/%s", target.OS, target.Arch)
	}
	root := strings.TrimSpace(options.Root)
	if root == "" {
		return BuildResult{}, errors.New("node bundle repository root is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return BuildResult{}, fmt.Errorf("resolve node bundle repository root: %w", err)
	}
	outDir := strings.TrimSpace(options.OutDir)
	if outDir == "" {
		return BuildResult{}, errors.New("node bundle output directory is required")
	}
	outDir, err = filepath.Abs(outDir)
	if err != nil {
		return BuildResult{}, fmt.Errorf("resolve node bundle output directory: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return BuildResult{}, fmt.Errorf("create node bundle output directory: %w", err)
	}
	cliName, bridgeName, agentName := Paths(target, options.ReleaseLayout)
	cliPath := filepath.Join(outDir, cliName)
	bridgePath := filepath.Join(outDir, bridgeName)
	agentPath := filepath.Join(outDir, agentName)
	cliSidecar := cliPath + ".fp"
	bridgeSidecar := bridgePath + ".fp"
	agentSidecar := agentPath + ".fp"
	watchdogName, loopName, loopManifestName := SupportPaths(target, options.ReleaseLayout)
	watchdogPath := filepath.Join(outDir, watchdogName)
	loopPath := filepath.Join(outDir, loopName)
	loopManifestPath := filepath.Join(outDir, loopManifestName)

	distFn := options.BuildDistribution
	if distFn == nil {
		distFn = buildinfo.BuildDistribution
	}
	runFn := options.RunCommand
	if runFn == nil {
		runFn = defaultRunCommand
	}
	watchdogFingerprint := options.WatchdogFingerprint
	if watchdogFingerprint == nil {
		watchdogFingerprint = func(root string) (string, error) {
			return buildinfo.ComputeSourceFingerprintForPaths(root, buildinfo.FingerprintTargetsForExecutable("vrooli-watchdog")...)
		}
	}
	runtimeHomeFlag := options.RuntimeHomeFlag
	if runtimeHomeFlag == nil {
		runtimeHomeFlag = buildinfo.RuntimeHomeBuildFlag
	}
	loopManifestFn := options.LoopFreshnessManifest
	if loopManifestFn == nil {
		loopManifestFn = defaultLoopFreshnessManifest
	}

	type job struct {
		label string
		fn    func(context.Context) error
	}
	cliJob := func(jobCtx context.Context) error {
		if options.SkipExisting && fileExists(cliPath) {
			if !fileNonEmpty(cliSidecar) {
				return fmt.Errorf("existing %s has no usable freshness sidecar %s", cliPath, cliSidecar)
			}
			return nil
		}
		artifact, buildErr := distFn(jobCtx, buildinfo.DistributionBuildOptions{
			Root:                       root,
			Output:                     cliPath,
			Target:                     target,
			Version:                    options.Version,
			AllowMissingDarwinKeychain: options.AllowMissingDarwinKeychain && target.OS == "darwin",
		})
		if buildErr != nil {
			return fmt.Errorf("build %s: %w", cliName, buildErr)
		}
		if artifact.SidecarPath != "" && filepath.Clean(artifact.SidecarPath) != filepath.Clean(cliSidecar) {
			return fmt.Errorf("Vrooli CLI freshness sidecar landed at %s instead of %s", artifact.SidecarPath, cliSidecar)
		}
		return nil
	}
	moduleJob := func(label, moduleDir, output string) func(context.Context) error {
		return func(jobCtx context.Context) error {
			if options.SkipExisting && fileExists(output) {
				return nil
			}
			args := []string{"build", "-trimpath", "-o", output, "."}
			env := moduleBuildEnv(target)
			if err := runFn(jobCtx, filepath.Join(root, moduleDir), "go", args, env); err != nil {
				return fmt.Errorf("build %s: %w", label, err)
			}
			return nil
		}
	}
	watchdogJob := func(jobCtx context.Context) error {
		if options.SkipExisting && fileExists(watchdogPath) {
			return nil
		}
		fingerprint, fingerprintErr := watchdogFingerprint(root)
		if fingerprintErr != nil {
			return fmt.Errorf("fingerprint %s: %w", watchdogName, fingerprintErr)
		}
		homeFlag, flagErr := runtimeHomeFlag(root)
		if flagErr != nil {
			return fmt.Errorf("resolve runtime-home authority for %s: %w", watchdogName, flagErr)
		}
		ldflags := fmt.Sprintf("-s -w -X github.com/vrooli/vrooli/internal/buildinfo.Fingerprint=%s %s -X main.buildVersion=%s",
			fingerprint, homeFlag, buildinfo.ManagedWatchdogVersion(fingerprint))
		args := []string{"build", "-trimpath", "-buildvcs=false", "-ldflags", ldflags, "-o", watchdogPath, "./cmd/vrooli-watchdog"}
		if runErr := runFn(jobCtx, root, "go", args, moduleBuildEnv(target)); runErr != nil {
			return fmt.Errorf("build %s: %w", watchdogName, runErr)
		}
		return nil
	}
	loopJob := func(jobCtx context.Context) error {
		if options.SkipExisting && fileExists(loopPath) {
			if fileNonEmpty(loopManifestPath) {
				return nil
			}
		} else {
			args := []string{"build", "-trimpath", "-buildvcs=false", "-o", loopPath, "."}
			moduleDir := filepath.Join(root, "scenarios", "vrooli-autoheal", "cli", "loop")
			if runErr := runFn(jobCtx, moduleDir, "go", args, moduleBuildEnv(target)); runErr != nil {
				return fmt.Errorf("build %s: %w", loopName, runErr)
			}
		}
		manifest, manifestErr := loopManifestFn(root, filepath.Base(loopPath))
		if manifestErr != nil {
			return fmt.Errorf("compute %s freshness: %w", loopName, manifestErr)
		}
		if writeErr := cliutil.WriteFreshnessManifest(loopManifestPath, manifest); writeErr != nil {
			return fmt.Errorf("write %s freshness manifest: %w", loopName, writeErr)
		}
		return nil
	}
	jobs := []job{
		{label: "Vrooli CLI", fn: cliJob},
		{label: "Bridge CLI", fn: moduleJob("Bridge CLI", filepath.Join("scenarios", "vrooli-bridge", "cli"), bridgePath)},
		{label: "node agent", fn: moduleJob("node agent", filepath.Join("scenarios", "vrooli-bridge", "agent"), agentPath)},
		{label: "watchdog", fn: watchdogJob},
		{label: "autoheal loop", fn: loopJob},
	}

	buildCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for index, item := range jobs {
		index, item := index, item
		wg.Add(1)
		go func() {
			defer wg.Done()
			if jobErr := item.fn(buildCtx); jobErr != nil {
				errs[index] = jobErr
				cancel()
			}
		}()
	}
	wg.Wait()
	for _, jobErr := range errs {
		if jobErr != nil {
			return BuildResult{}, jobErr
		}
	}
	for _, path := range []string{cliPath, bridgePath, agentPath, watchdogPath, loopPath, loopManifestPath} {
		if !fileNonEmpty(path) {
			return BuildResult{}, fmt.Errorf("node bundle artifact %s is missing or empty", filepath.Base(path))
		}
	}
	fingerprintBytes, readErr := os.ReadFile(cliSidecar)
	if readErr != nil {
		return BuildResult{}, fmt.Errorf("read shared Vrooli freshness sidecar: %w", readErr)
	}
	fingerprint := strings.TrimSpace(string(fingerprintBytes))
	if fingerprint == "" {
		return BuildResult{}, errors.New("shared Vrooli freshness sidecar is empty")
	}
	for _, sidecar := range []string{bridgeSidecar, agentSidecar} {
		if writeErr := os.WriteFile(sidecar, []byte(fingerprint+"\n"), 0o644); writeErr != nil {
			return BuildResult{}, fmt.Errorf("write node bundle sidecar %s: %w", filepath.Base(sidecar), writeErr)
		}
	}
	return BuildResult{
		Target: target, Vrooli: cliPath, VrooliSidecar: cliSidecar,
		BridgeCLI: bridgePath, BridgeSidecar: bridgeSidecar,
		Agent: agentPath, AgentSidecar: agentSidecar,
		Watchdog: watchdogPath, AutohealLoop: loopPath, AutohealLoopManifest: loopManifestPath,
		Fingerprint: fingerprint, VrooliBootstrapOnly: options.AllowMissingDarwinKeychain && target.OS == "darwin",
	}, nil
}

func defaultLoopFreshnessManifest(root, loopBaseName string) (cliutil.FreshnessManifest, error) {
	loopDir := filepath.Join(root, "scenarios", "vrooli-autoheal", "cli", "loop")
	spec := cliutil.FreshnessSpec{
		SourceRoot:  loopDir,
		ContextRoot: root,
		Inputs: []string{
			"scenarios/vrooli-autoheal/cli/loop",
			"scenarios/vrooli-autoheal/langrecover",
			"packages/repo-contract-go",
			"packages/envkit-go",
		},
		SkipFiles:    []string{loopBaseName},
		SkipSuffixes: []string{"_test.go", cliutil.FreshnessManifestSuffix},
	}
	return cliutil.ComputeFreshnessManifest(spec, "go_module", map[string]string{"cgo_enabled": "0"}, time.Now().UnixNano())
}

func defaultRunCommand(ctx context.Context, dir, name string, args, env []string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var output strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(output.String())
		if detail != "" {
			return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func moduleBuildEnv(target Target) []string {
	env := append([]string(nil), os.Environ()...)
	env = setEnv(env, "CGO_ENABLED", "0")
	env = setEnv(env, "GOOS", target.OS)
	env = setEnv(env, "GOARCH", target.Arch)
	env = setEnv(env, "GOWORK", "off")
	return env
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	for index := range env {
		if strings.HasPrefix(env[index], prefix) {
			env[index] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func fileNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}
