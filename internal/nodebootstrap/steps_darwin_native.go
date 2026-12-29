package nodebootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	projectsetup "github.com/vrooli/vrooli/internal/setup"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func (e *Engine) copyProtoSnapshot() {
	target := filepath.Join(e.bootstrapDir(), "source-proto-go")
	_ = os.RemoveAll(target)
	source := filepath.Join(e.opts.CheckoutDir, "packages", "proto", "gen", "go")
	if info, err := os.Stat(source); err == nil && info.IsDir() {
		_ = copyDir(source, target)
	}
}

func (e *Engine) desktopBundle() bool {
	return e.desktopEnabled() && e.opts.SkipSetup && e.opts.SetupProfile == projectsetup.ProfileMinimal && e.opts.SourceDigest != "" && e.opts.SourceDir != ""
}

func (e *Engine) stepRefreshProto(ctx context.Context) (stepResult, error) {
	if !e.prebuilt || e.goos != platformDarwin {
		return skip("proto refresh is only required before the Darwin native bootstrap build"), nil
	}
	// Desktop-only enrollment ships the generated Go files selected by the
	// compiler. There is no schema workspace to regenerate on this host.
	if e.desktopBundle() {
		return skip("using the exact generated Go contracts in the desktop source bundle"), nil
	}
	protoDir := filepath.Join(e.opts.CheckoutDir, "packages", "proto")
	result, err := e.runCombined(ctx, "buf", []string{"generate", "--template", "buf.gen.go.yaml"}, protoDir, nil, nil)
	e.writeLog(result)
	if err == nil && result.ExitCode == 0 {
		return ok("selected protobuf Go view refreshed from " + e.opts.CheckoutDir), nil
	}
	snapshotDir := filepath.Join(e.bootstrapDir(), "source-proto-go")
	if _, statErr := os.Stat(filepath.Join(snapshotDir, "cli", "v1", "runtime.pb.go")); statErr != nil {
		return stepResult{}, failf(1, "protobuf refresh failed and the shipped Go contract snapshot is unavailable")
	}
	targetDir := filepath.Join(e.opts.CheckoutDir, "packages", "proto", "gen", "go")
	if err := os.RemoveAll(targetDir); err != nil {
		return stepResult{}, failf(1, "reset Go contract view: %v", err)
	}
	if err := copyDir(snapshotDir, targetDir); err != nil {
		return stepResult{}, failf(1, "restore Go contract view: %v", err)
	}
	runtimeFile := filepath.Join(targetDir, "cli", "v1", "runtime.pb.go")
	channelFile := filepath.Join(targetDir, "vrooli-bridge", "v1", "channel", "channel.pb.go")
	if !strings.Contains(readFileString(runtimeFile), "DesktopSession") || !strings.Contains(readFileString(channelFile), "DeviceSyncUrl") {
		return stepResult{}, failf(1, "shipped Go contract snapshot does not contain the required native CLI contracts")
	}
	snapshotHash := fileSHA256(filepath.Join(snapshotDir, "cli", "v1", "runtime.pb.go"))
	targetHash := fileSHA256(runtimeFile)
	return ok(fmt.Sprintf("restored checked-in Go contracts from the shipped tree; optional proto plugins unavailable (runtime.pb.go snapshot=%s target=%s)", snapshotHash[:16], targetHash[:16])), nil
}

func (e *Engine) stepBuildNativeVrooli(ctx context.Context) (stepResult, error) {
	if !e.prebuilt || e.goos != platformDarwin {
		return skip("native Vrooli build is only required for Darwin bootstrap artifacts"), nil
	}
	installDir := nodebundle.RuntimeBinDir(e.home)
	vrooliName, _, _ := e.bundlePaths()
	e.runtimeCLI = filepath.Join(installDir, vrooliName)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return stepResult{}, failf(1, "create CLI install directory: %v", err)
	}
	goFlags := envValue(e.rt.Environ, "GOFLAGS")
	if !strings.Contains(" "+goFlags+" ", " -p=") {
		if goFlags != "" {
			goFlags += " "
		}
		goFlags += "-p=1"
	}
	if !strings.Contains(" "+goFlags+" ", " -mod=") {
		if goFlags != "" {
			goFlags += " "
		}
		goFlags += "-mod=mod"
	}
	gmp := envValue(e.rt.Environ, "GOMAXPROCS")
	if gmp == "" {
		gmp = "1"
	}
	env := []string{"GOMAXPROCS=" + gmp, "GOFLAGS=" + goFlags, "CGO_ENABLED=1", "GOWORK=off"}
	result, err := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-o", e.runtimeCLI, "./cmd/vrooli"}, e.opts.CheckoutDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 {
		return stepResult{}, failf(1, "native macOS Vrooli build failed; the final CLI must link the Keychain backend")
	}
	if !isExecutable(e.runtimeCLI, e.goos) {
		return stepResult{}, failf(1, "native macOS Vrooli build produced no executable at %s", e.runtimeCLI)
	}
	sourceKey := e.setupIdentity
	if sourceKey == "" {
		sourceKey = e.opts.SourceDigest
	}
	if sourceKey == "" {
		sourceKey = e.revisionSHA
	}
	if err := writeFile(e.runtimeCLI+nodebundle.SidecarSuffix, sourceKey+"\n", 0o600); err != nil {
		return stepResult{}, failf(1, "record native CLI freshness: %v", err)
	}
	if err := e.installPrebuiltSupportBinaries(installDir); err != nil {
		return stepResult{}, failf(1, "%v", err)
	}
	return ok("native CGO-enabled Vrooli CLI installed at " + e.runtimeCLI), nil
}

func (e *Engine) stepBuildNativeCompanion(ctx context.Context) (stepResult, error) {
	if e.goos != platformDarwin && e.goos != platformWindows {
		return skip("desktop companion is installed by the Linux login"), nil
	}
	if e.opts.SetupProfile == projectsetup.ProfileMinimal && !e.desktopEnabled() {
		return skip("low-resource setup profile does not build the native desktop companion"), nil
	}
	if e.goos == platformWindows {
		return e.installWindowsCompanion(ctx)
	}
	companionDir := filepath.Join(e.opts.CheckoutDir, "scenarios", "device-control", "api")
	installDir := nodebundle.RuntimeBinDir(e.home)
	destination := filepath.Join(installDir, "device-control-companion")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return stepResult{}, failf(1, "create companion install directory: %v", err)
	}
	tempFile, err := os.CreateTemp(installDir, ".device-control-companion-*")
	if err != nil {
		return stepResult{}, failf(1, "could not create a temporary native companion path")
	}
	tempPath := tempFile.Name()
	_ = tempFile.Close()
	defer os.Remove(tempPath)
	gmp := envValue(e.rt.Environ, "GOMAXPROCS")
	if gmp == "" {
		gmp = "1"
	}
	env := []string{"GOMAXPROCS=" + gmp, "GOFLAGS=" + envValue(e.rt.Environ, "GOFLAGS"), "CGO_ENABLED=1", "GOWORK=off"}
	// The companion owns its version. Never stamp an old release number
	// onto a new build from the paired source bundle.
	result, buildErr := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-ldflags", "-s -w", "-o", tempPath, "./cmd/desktop-companion"}, companionDir, env, nil)
	e.writeLog(result)
	if buildErr != nil || result.ExitCode != 0 || !isExecutable(tempPath, e.goos) {
		return stepResult{}, failf(1, "native macOS Device Control companion build failed; the final companion must link ScreenCaptureKit/CoreGraphics")
	}
	fileInfo, fileErr := e.runCapture(ctx, "file", []string{tempPath})
	if fileErr != nil || fileInfo.ExitCode != 0 || !strings.Contains(fileInfo.Stdout, "Mach-O") {
		return stepResult{}, failf(1, "native macOS Device Control companion is not a Mach-O executable")
	}
	linkage, otoolErr := e.runCapture(ctx, "otool", []string{"-L", tempPath})
	if otoolErr != nil || linkage.ExitCode != 0 {
		return stepResult{}, failf(1, "failed to inspect native companion framework linkage")
	}
	for _, framework := range []string{"ScreenCaptureKit", "CoreGraphics", "CoreVideo"} {
		if !strings.Contains(linkage.Stdout, "/"+framework+".framework/") {
			return stepResult{}, failf(1, "native companion is missing the %s framework linkage", framework)
		}
	}
	if err := os.Chmod(tempPath, 0o700); err != nil {
		return stepResult{}, failf(1, "set companion permissions: %v", err)
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return stepResult{}, failf(1, "install companion: %v", err)
	}
	e.companionBin = destination
	return ok(fmt.Sprintf("native CGO-enabled Device Control companion installed at %s (Mach-O with ScreenCaptureKit, CoreGraphics and CoreVideo)", destination)), nil
}

func (e *Engine) setupFinalSentinelPath() string {
	if e.setupSentinel == "" {
		return ""
	}
	return strings.TrimSuffix(e.setupSentinel, ".done") + ".final.done"
}

func (e *Engine) stepFinalizeSetup(ctx context.Context) (stepResult, error) {
	if e.opts.SkipSetup {
		return skip("--skip-setup (native setup deferred)"), nil
	}
	if !e.prebuilt || e.goos != platformDarwin {
		return skip("setup completed with the received Vrooli CLI"), nil
	}
	finalSentinel := e.setupFinalSentinelPath()
	if !e.opts.ForceSetup && finalSentinel != "" {
		if _, err := os.Stat(finalSentinel); err == nil {
			return skip("native setup already complete for this profile"), nil
		}
	}
	bootstrapState := e.bootstrapDir()
	if err := os.MkdirAll(bootstrapState, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap state directory: %v", err)
	}
	resultFile := filepath.Join(bootstrapState, "setup-final-result.json")
	_ = os.Remove(resultFile)
	args := append([]string{"setup"}, e.setupSelectionFlags()...)
	if e.opts.joinResources() == "" {
		args = append(args, "--resources", "none")
	}
	if e.opts.SetupScenarios == "" {
		args = append(args, "--scenarios", "none")
	}
	args = append(args, e.setupSudoFlags(ctx)...)
	if e.opts.CredentialPassphraseStdin {
		args = append(args, "--credential-passphrase-stdin")
	}
	args = append(args, "--result-file", resultFile, "--onboarding", "none")
	budgetSeconds := 1800
	if raw := strings.TrimSpace(e.rt.getenv("BRIDGE_SETUP_FINALIZE_TIMEOUT")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			budgetSeconds = parsed
		}
	}
	heartbeatSeconds := 60
	if raw := strings.TrimSpace(e.rt.getenv("BRIDGE_SETUP_HEARTBEAT_SECONDS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			heartbeatSeconds = parsed
		}
	}
	env := []string{"VROOLI_SOURCE_ROOT=" + e.opts.CheckoutDir}
	rc, output, err := e.runBoundedSetup(ctx, e.runtimeCLI, args, e.opts.CheckoutDir, env, e.opts.CredentialPassphraseStdin, budgetSeconds, heartbeatSeconds)
	e.logf("%s", strings.TrimRight(output, "\n"))
	_ = os.Remove(resultFile)
	if err != nil || rc == 124 {
		if rc == 124 {
			last := lastOutputLine(output)
			return stepResult{}, failf(1, "native macOS vrooli setup did not finish within %ds (last output: %s); a package compiled from source (for example a Homebrew formula without a bottle) or a macOS permission dialog on this Mac's screen is the usual cause — let the build finish or approve the dialog, then re-run onboarding", budgetSeconds, last)
		}
		return stepResult{}, failf(1, "native macOS vrooli setup failed (exit %d) — see output above", rc)
	}
	if finalSentinel != "" {
		if err := writeFile(finalSentinel, "", 0o600); err != nil {
			return stepResult{}, failf(1, "record final setup sentinel: %v", err)
		}
	} else if e.setupSentinel != "" {
		if err := writeFile(e.setupSentinel, "", 0o600); err != nil {
			return stepResult{}, failf(1, "record setup sentinel: %v", err)
		}
	}
	return ok("complete setup applied with the native Keychain-enabled CLI"), nil
}
