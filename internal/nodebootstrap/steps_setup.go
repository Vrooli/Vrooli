package nodebootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func (e *Engine) setupFlags(ctx context.Context, bootstrapOnly bool) []string {
	var flags []string
	if bootstrapOnly {
		flags = append(flags, "--bootstrap-only")
	}
	if e.opts.SetupProfile != "" {
		flags = append(flags, "--profile", e.opts.SetupProfile)
	}
	if e.opts.SetupEnvironment != "" {
		flags = append(flags, "--environment", e.opts.SetupEnvironment)
	}
	if e.opts.SetupResources != "" {
		flags = append(flags, "--resources", e.opts.SetupResources)
	}
	if e.opts.SetupScenarios != "" {
		flags = append(flags, "--scenarios", e.opts.SetupScenarios)
	}
	if e.opts.IncludeOptional {
		flags = append(flags, "--include-optional")
	}
	if e.goos == "darwin" && e.canSudo(ctx) {
		flags = append(flags, "--sudo-mode", "ask")
	}
	return flags
}

func (e *Engine) copyProtoSnapshot() {
	target := filepath.Join(e.stateDir, ".bootstrap", "source-proto-go")
	_ = os.RemoveAll(target)
	source := filepath.Join(e.opts.CheckoutDir, "packages", "proto", "gen", "go")
	if info, err := os.Stat(source); err == nil && info.IsDir() {
		_ = copyDir(source, target)
	}
}

// setupSourceIdentity names the exact source tree and revision that node-side
// setup must converge for. Release-installed source trees live under
// ~/.vrooli/src/<digest>/Vrooli; working-tree ships carry --source-digest;
// pinned clones carry the resolved commit; a prebuilt bundle fingerprint and
// explicit source path complete the fallback identities.
func (e *Engine) setupSourceIdentity() (string, string) {
	if digest := strings.TrimSpace(e.setupDigest); digest != "" {
		return "digest:" + digest, "working-tree " + shortDisplay(digest)
	}
	if digest := releaseSourceDigest(e.home, e.opts.SourceDir); digest != "" {
		return "release:" + digest, "release source " + shortDisplay(digest)
	}
	if revision := strings.TrimSpace(e.revisionSHA); revision != "" && revision != "working-tree" && !strings.HasSuffix(revision, "+dirty") {
		return "revision:" + revision, revision
	}
	if fingerprint := strings.TrimSpace(e.prebuiltFingerprint); fingerprint != "" {
		return "prebuilt:" + fingerprint, "prebuilt " + shortDisplay(fingerprint)
	}
	path := filepath.Clean(strings.TrimSpace(e.opts.CheckoutDir))
	return "path:" + shortHash(path, 24), "source " + path
}

func releaseSourceDigest(home, sourceDir string) string {
	sourceDir = strings.TrimSpace(sourceDir)
	if home == "" || sourceDir == "" {
		return ""
	}
	srcBase := filepath.Join(home, ".vrooli", "src")
	rel, err := filepath.Rel(srcBase, filepath.Clean(sourceDir))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 2 && parts[1] == "Vrooli" && strings.TrimSpace(parts[0]) != "" {
		return parts[0]
	}
	return ""
}

func shortDisplay(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 12 {
		return value[:12]
	}
	return value
}

func (e *Engine) stepSetup(ctx context.Context) (stepResult, error) {
	if e.opts.WorkDir == "" {
		e.opts.WorkDir = e.opts.CheckoutDir
	}
	if err := e.ensureStateDirAccess(ctx); err != nil {
		return stepResult{}, failf(1, "%v", err)
	}
	e.repairIdentityOwnership(ctx)
	e.copyProtoSnapshot()
	if e.opts.SkipSetup {
		return skip("--skip-setup (node cannot run jobs until setup is run later)"), nil
	}

	bootstrapState := filepath.Join(e.stateDir, ".bootstrap")
	if err := os.MkdirAll(bootstrapState, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap state directory: %v", err)
	}
	flags := e.setupFlags(ctx, e.goos == "darwin" && e.prebuilt)
	identity, label := e.setupSourceIdentity()
	e.setupIdentity = identity
	e.setupLabel = label
	// Setup policy belongs to one exact source revision and profile. Release
	// installs use distinct digest source roots, working-tree ships use their
	// content digest, and pinned clones use the resolved commit, so an upgrade
	// reruns setup while an identical re-run remains a no-op.
	profileToken := shortHash(identity+"|"+strings.Join(flags, " ")+"|"+e.goos+"/"+e.goarch, 16)
	sentinelName := "setup-" + shortHash(identity, 12) + "-" + profileToken + ".done"
	e.setupSentinel = filepath.Join(bootstrapState, sentinelName)
	if !e.opts.ForceSetup {
		if _, err := os.Stat(e.setupSentinel); err == nil {
			return skip(fmt.Sprintf("already set up at %s for this profile", label)), nil
		}
	}
	resultFile := filepath.Join(bootstrapState, "setup-result.json")
	_ = os.Remove(resultFile)
	args := []string{"setup"}
	args = append(args, flags...)
	args = append(args, "--result-file", resultFile)

	name := e.effectiveVrooliBin()
	if name == "" {
		return stepResult{}, failf(1, "no Vrooli CLI is available for setup")
	}
	elevated := false
	if e.goos != "darwin" && e.canSudo(ctx) {
		elevated = true
		if e.rt.Uid != 0 {
			name = "sudo"
			args = append([]string{"-n", e.effectiveVrooliBin()}, args...)
		}
	}
	env := []string{"VROOLI_SOURCE_ROOT=" + e.opts.CheckoutDir}
	result, err := e.runCombined(ctx, name, args, e.opts.CheckoutDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 {
		category := readSetupCategory(resultFile)
		_ = os.Remove(resultFile)
		if category == "unsupported_platform" {
			return stepResult{}, failf(ExitUnsupported, "vrooli setup reports this node's platform is unsupported. Use a supported host or update vrooli when support is available.")
		}
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return stepResult{}, failf(1, "vrooli setup failed (exit %d) — see output above", code)
	}
	_ = os.Remove(resultFile)
	skipped := parseNeedsSudo(result.Stdout)
	if err := writeFile(e.setupSentinel, "", 0o600); err != nil {
		return stepResult{}, failf(1, "record setup sentinel: %v", err)
	}
	mode := "unprivileged"
	if elevated {
		mode = "elevated"
	}
	detail := fmt.Sprintf("setup complete at %s (%s)", label, mode)
	if skipped != "" {
		detail += " — " + skipped
	}
	return ok(detail), nil
}

func readSetupCategory(path string) string {
	var result struct {
		Category string `json:"category"`
	}
	if err := json.Unmarshal([]byte(readFileString(path)), &result); err != nil {
		return ""
	}
	return strings.TrimSpace(result.Category)
}

// parseNeedsSudo extracts the root-required item names from setup's grouped
// "Needs sudo" report.
func parseNeedsSudo(output string) string {
	inSection := false
	var names []string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "Needs sudo") {
			inSection = true
			continue
		}
		if !inSection {
			continue
		}
		if len(line) > 0 && line[0] != ' ' {
			inSection = false
			continue
		}
		if strings.HasPrefix(line, "  ") && len(line) > 2 && line[2] != ' ' {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				names = append(names, strings.ReplaceAll(fields[1], `"`, ""))
			}
		}
	}
	if len(names) == 0 {
		// Distinguish a header with no parseable items from a clean run.
		if strings.Contains(output, "Needs sudo") {
			return "ran unprivileged; root-required requirements were skipped (see setup output above)"
		}
		return ""
	}
	return fmt.Sprintf("%d root-required requirement(s) skipped for privilege: %s", len(names), strings.Join(names, ","))
}

func (e *Engine) toolchainDirs() []string {
	return []string{
		filepath.Join(e.home, ".vrooli", "bin"),
		filepath.Join(e.home, ".local", "bin"),
		filepath.Join(e.home, "go", "bin"),
		"/usr/local/go/bin",
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
}

func (e *Engine) stepToolchain(ctx context.Context) (stepResult, error) {
	if e.prebuilt && e.goos != "darwin" {
		return skip("prebuilt binaries received; no node-side source build toolchain required"), nil
	}
	required := []string{"go"}
	var recovered, absent []string
	for _, tool := range required {
		if _, found := e.lookPath(tool); found {
			continue
		}
		foundDir := ""
		for _, dir := range e.toolchainDirs() {
			candidate := filepath.Join(dir, executableName(tool, e.goos))
			if !isExecutable(candidate, e.goos) {
				continue
			}
			probeArgs := []string{"version"}
			result, err := e.runCapture(ctx, candidate, probeArgs)
			if err == nil && result.ExitCode == 0 {
				foundDir = dir
				break
			}
		}
		if foundDir != "" {
			e.extraPathDirs = append([]string{foundDir}, e.extraPathDirs...)
			recovered = append(recovered, fmt.Sprintf("%s (%s)", tool, foundDir))
		} else {
			absent = append(absent, tool)
		}
	}
	if len(absent) > 0 {
		if e.opts.SetupProfile == projectsetup.ProfileMinimal && !e.prebuilt {
			return stepResult{}, failf(1, "build toolchain(s) missing after setup: %s — the low-resource setup profile does not install Go, and no complete prebuilt node bundle was transferred; use onboarding that ships prebuilt binaries (working-tree or signed release bundle) or select a development/production setup profile for a source build", strings.Join(absent, " "))
		}
		return stepResult{}, failf(1, "build toolchain(s) missing after setup: %s — the node's 'vrooli setup' toolchain requirements did not deliver them (checked PATH and known install dirs: $HOME/.vrooli/bin, $HOME/.local/bin, $HOME/go/bin, /usr/local/go/bin, /opt/homebrew/bin, /usr/local/bin). Run 'vrooli setup status' on this node to see why (e.g. a group skipped for privilege) then re-run; use --skip-setup only if you provision these another way.", strings.Join(absent, " "))
	}
	if len(recovered) > 0 {
		return ok("build toolchains resolve — recovered off-PATH and amended PATH: " + strings.Join(recovered, ", ")), nil
	}
	return ok("build toolchains resolve on PATH"), nil
}

func (e *Engine) stepRefreshProto(ctx context.Context) (stepResult, error) {
	if !e.prebuilt || e.goos != "darwin" {
		return skip("proto refresh is only required before the Darwin native bootstrap build"), nil
	}
	protoDir := filepath.Join(e.opts.CheckoutDir, "packages", "proto")
	result, err := e.runCombined(ctx, "buf", []string{"generate", "--template", "buf.gen.go.yaml"}, protoDir, nil, nil)
	e.writeLog(result)
	if err == nil && result.ExitCode == 0 {
		return ok("selected protobuf Go view refreshed from " + e.opts.CheckoutDir), nil
	}
	snapshotDir := filepath.Join(e.stateDir, ".bootstrap", "source-proto-go")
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
	if !e.prebuilt || e.goos != "darwin" {
		return skip("native Vrooli build is only required for Darwin bootstrap artifacts"), nil
	}
	installDir := filepath.Join(e.home, ".vrooli", "bin")
	e.runtimeCLI = filepath.Join(installDir, "vrooli")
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
	if err := writeFile(e.runtimeCLI+".fp", sourceKey+"\n", 0o600); err != nil {
		return stepResult{}, failf(1, "record native CLI freshness: %v", err)
	}
	if err := e.installPrebuiltSupportBinaries(installDir); err != nil {
		return stepResult{}, failf(1, "%v", err)
	}
	return ok("native CGO-enabled Vrooli CLI installed at " + e.runtimeCLI), nil
}

func (e *Engine) stepBuildNativeCompanion(ctx context.Context) (stepResult, error) {
	if e.goos != "darwin" {
		return skip("native companion build is only required on Darwin"), nil
	}
	companionDir := filepath.Join(e.opts.CheckoutDir, "scenarios", "device-control", "api")
	installDir := filepath.Join(e.home, ".vrooli", "bin")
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
	gmp := envValue(e.rt.Environ, "GOMAXPROCS")
	if gmp == "" {
		gmp = "1"
	}
	env := []string{"GOMAXPROCS=" + gmp, "GOFLAGS=" + envValue(e.rt.Environ, "GOFLAGS"), "CGO_ENABLED=1", "GOWORK=off"}
	result, buildErr := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-ldflags", "-s -w -X main.companionVersion=0.1.0", "-o", tempPath, "./cmd/desktop-companion"}, companionDir, env, nil)
	e.writeLog(result)
	if buildErr != nil || result.ExitCode != 0 || !isExecutable(tempPath, e.goos) {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "native macOS Device Control companion build failed; the final companion must link ScreenCaptureKit/CoreGraphics")
	}
	fileInfo, fileErr := e.runCapture(ctx, "file", []string{tempPath})
	if fileErr != nil || fileInfo.ExitCode != 0 || !strings.Contains(fileInfo.Stdout, "Mach-O") {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "native macOS Device Control companion is not a Mach-O executable")
	}
	linkage, otoolErr := e.runCapture(ctx, "otool", []string{"-L", tempPath})
	if otoolErr != nil || linkage.ExitCode != 0 || !strings.Contains(linkage.Stdout, "ScreenCaptureKit") {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "native companion is missing the ScreenCaptureKit framework linkage")
	}
	if !strings.Contains(linkage.Stdout, "CoreGraphics") {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "native companion is missing the CoreGraphics framework linkage")
	}
	if err := os.Chmod(tempPath, 0o700); err != nil {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "set companion permissions: %v", err)
	}
	if err := os.Rename(tempPath, destination); err != nil {
		_ = os.Remove(tempPath)
		return stepResult{}, failf(1, "install companion: %v", err)
	}
	e.companionBin = destination
	return ok(fmt.Sprintf("native CGO-enabled Device Control companion installed at %s (Mach-O; ScreenCaptureKit/CoreGraphics linked)", destination)), nil
}

func (e *Engine) stepFinalizeSetup(ctx context.Context) (stepResult, error) {
	if e.opts.SkipSetup {
		return skip("--skip-setup (native setup deferred)"), nil
	}
	if !e.prebuilt || e.goos != "darwin" {
		return skip("setup completed with the received Vrooli CLI"), nil
	}
	bootstrapState := filepath.Join(e.stateDir, ".bootstrap")
	if err := os.MkdirAll(bootstrapState, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap state directory: %v", err)
	}
	resultFile := filepath.Join(bootstrapState, "setup-final-result.json")
	_ = os.Remove(resultFile)
	args := []string{"setup"}
	if e.opts.SetupProfile != "" {
		args = append(args, "--profile", e.opts.SetupProfile)
	}
	if e.opts.SetupEnvironment != "" {
		args = append(args, "--environment", e.opts.SetupEnvironment)
	}
	if e.opts.SetupResources != "" {
		args = append(args, "--resources", e.opts.SetupResources)
	} else {
		args = append(args, "--resources", "none")
	}
	if e.opts.SetupScenarios != "" {
		args = append(args, "--scenarios", e.opts.SetupScenarios)
	} else {
		args = append(args, "--scenarios", "none")
	}
	if e.opts.IncludeOptional {
		args = append(args, "--include-optional")
	}
	if e.canSudo(ctx) {
		args = append(args, "--sudo-mode", "ask")
	}
	if e.opts.CredentialPassphraseStdin {
		args = append(args, "--credential-passphrase-stdin")
	}
	args = append(args, "--result-file", resultFile, "--onboarding", "none")
	budgetSeconds := 1800
	if raw := strings.TrimSpace(e.rt.getenv("BRIDGE_SETUP_FINALIZE_TIMEOUT")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			budgetSeconds = parsed
		}
	}
	heartbeatSeconds := 60
	if raw := strings.TrimSpace(e.rt.getenv("BRIDGE_SETUP_HEARTBEAT_SECONDS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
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
	if e.setupSentinel != "" {
		if err := writeFile(e.setupSentinel, "", 0o600); err != nil {
			return stepResult{}, failf(1, "record setup sentinel: %v", err)
		}
	}
	return ok("complete setup applied with the native Keychain-enabled CLI"), nil
}

func (e *Engine) runBoundedSetup(ctx context.Context, name string, args []string, dir string, env []string, pipeStdin bool, budgetSeconds, heartbeatSeconds int) (int, string, error) {
	if heartbeatSeconds <= 0 {
		heartbeatSeconds = 60
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(budgetSeconds)*time.Second)
	defer cancel()
	buffer := &lockedBuffer{}
	spec := ExecSpec{Name: name, Args: append([]string(nil), args...), Dir: dir, Env: append([]string(nil), env...), Stdout: buffer, Stderr: buffer}
	if pipeStdin {
		spec.Stdin = e.rt.Stdin
	}
	type outcome struct {
		result ExecResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := e.run(runCtx, spec)
		done <- outcome{result: result, err: err}
	}()
	ticker := time.NewTicker(time.Duration(heartbeatSeconds) * time.Second)
	defer ticker.Stop()
	waited := 0
	for {
		select {
		case out := <-done:
			output := buffer.String()
			if runCtx.Err() == context.DeadlineExceeded {
				return 124, output, nil
			}
			if out.err != nil {
				return 1, output, out.err
			}
			return out.result.ExitCode, output, nil
		case <-ticker.C:
			waited += heartbeatSeconds
			last := lastOutputLine(buffer.String())
			e.marker("step-start", e.currentStep, fmt.Sprintf("still running after %ds: %s", waited, last))
		}
	}
}

func lastOutputLine(output string) string {
	lines := strings.Split(strings.TrimRight(output, "\r\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(strings.Trim(lines[i], "\r\""))
		if line != "" {
			if len(line) > 160 {
				line = line[:160]
			}
			return line
		}
	}
	return "no output yet"
}

func copyDir(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
