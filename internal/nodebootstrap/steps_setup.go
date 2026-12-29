package nodebootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	platformgo "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

// An empty resource selector in project setup means every enabled engine.
// Joining an empty production host asks for the connection alone. Resolve it
// before both planning and execution so the saved intent stays user-owned.
func (o Options) joinResources() string {
	if o.SetupProfile == projectsetup.ProfileProduction && o.SetupResources == "" &&
		(o.SetupScenarios == "" || o.SetupScenarios == "none") && !o.IncludeOptional {
		return "none"
	}
	return o.SetupResources
}

// setupSelectionFlags is the single mapping from node join selection options to
// the shared setup CLI selectors. Both the initial setup step and Darwin's
// native finalization consume it so a new selector cannot drift between them.
func (e *Engine) setupSelectionFlags() []string {
	var flags []string
	if e.opts.SetupProfile != "" {
		flags = append(flags, "--profile", e.opts.SetupProfile)
	}
	if e.opts.SetupEnvironment != "" {
		flags = append(flags, "--environment", e.opts.SetupEnvironment)
	}
	if resources := e.opts.joinResources(); resources != "" {
		flags = append(flags, "--resources", resources)
	}
	if e.opts.SetupScenarios != "" {
		flags = append(flags, "--scenarios", e.opts.SetupScenarios)
	}
	if e.opts.IncludeOptional {
		flags = append(flags, "--include-optional")
	}
	return flags
}

func (e *Engine) setupFlags(ctx context.Context, bootstrapOnly bool) []string {
	var flags []string
	if bootstrapOnly {
		flags = append(flags, "--bootstrap-only")
	}
	flags = append(flags, e.setupSelectionFlags()...)
	// A fleet node bootstrap never opens a configuration UI on the node;
	// configuration is owned by the control plane or a later explicit setup run.
	flags = append(flags, "--onboarding", "none")
	flags = append(flags, e.setupSudoFlags(ctx)...)
	return flags
}

// setupSudoFlags selects the native sudo posture shared by the initial setup
// step and Darwin's native finalization. A one-command interactive join may use
// the operator's normal sudo password. Unattended joins use the setup privilege
// session only after a non-interactive sudo probe succeeds.
func (e *Engine) setupSudoFlags(ctx context.Context) []string {
	switch {
	case e.goos == platformDarwin && (e.canSudo(ctx) || e.rt.Interactive):
		return []string{"--sudo-mode", "ask"}
	case e.goos == platformLinux && e.rt.Uid != 0 && (e.rt.Interactive || e.canSudo(ctx)):
		return []string{"--sudo-mode", "ask"}
	}
	return nil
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
	if revision := strings.TrimSpace(e.revisionSHA); revision != "" && revision != revisionWorkingTree && !strings.HasSuffix(revision, "+dirty") {
		return "revision:" + revision, revision
	}
	if fingerprint := strings.TrimSpace(e.prebuiltFingerprint); fingerprint != "" {
		return "prebuilt:" + fingerprint, "prebuilt " + shortDisplay(fingerprint)
	}
	path := filepath.Clean(strings.TrimSpace(e.opts.CheckoutDir))
	return "path:" + shortHash(path, 24), "source " + path
}

func releaseSourceDigest(home, sourceDir string) string {
	return repocontract.SourceDigestFromRoot(home, sourceDir)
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
	if e.prebuilt && e.goos == platformDarwin {
		e.copyProtoSnapshot()
	}
	if e.opts.SkipSetup {
		return skip("--skip-setup (node cannot run jobs until setup is run later)"), nil
	}

	bootstrapState := e.bootstrapDir()
	if err := os.MkdirAll(bootstrapState, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap state directory: %v", err)
	}
	flags := e.setupFlags(ctx, e.goos == platformDarwin && e.prebuilt)
	identity, label := e.setupSourceIdentity()
	e.setupIdentity = identity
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
	// The enrolled account owns setup, its package builds and their snapshots.
	// Elevating the whole CLI sends child generators to /root while the parent
	// resolves artifacts under the invoking user's home.
	env := []string{"VROOLI_SOURCE_ROOT=" + e.opts.CheckoutDir}
	if !e.rt.Interactive {
		env = append(env, "VROOLI_NONINTERACTIVE=1")
	}
	// Stream setup diagnostics live to stderr while keeping stdout reserved for
	// the VBOOTSTRAP marker stream. Fake executors may still return captured
	// output, so write it when present.
	result, err := e.run(ctx, ExecSpec{
		Name: name, Args: args, Dir: e.opts.CheckoutDir, Env: env,
		Stdout: e.logOut, Stderr: e.logOut,
	})
	e.writeLog(result)
	setupResult, hasResult := readSetupResult(resultFile)
	_ = os.Remove(resultFile)
	if err != nil || result.ExitCode != 0 {
		if hasResult && setupResult.Category == projectsetup.SetupCategoryUnsupportedPlatform {
			return stepResult{}, failf(ExitUnsupported, "vrooli setup reports this node's platform is unsupported. Use a supported host or update vrooli when support is available.")
		}
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return stepResult{}, failf(1, "vrooli setup failed (exit %d) — see output above", code)
	}
	skipped := formatNeedsSudoRequirements(setupResult, hasResult)
	if err := writeFile(e.setupSentinel, "", 0o600); err != nil {
		return stepResult{}, failf(1, "record setup sentinel: %v", err)
	}
	mode := "enrolled user"
	if e.goos == platformWindows || e.rt.Uid == 0 {
		mode = "elevated"
	}
	detail := fmt.Sprintf("setup complete at %s (%s)", label, mode)
	if skipped != "" {
		detail += " — " + skipped
	}
	return ok(detail), nil
}

func readSetupResult(path string) (projectsetup.SetupResult, bool) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return projectsetup.SetupResult{}, false
	}
	var result projectsetup.SetupResult
	if err := json.Unmarshal(data, &result); err != nil || result.Version != projectsetup.SetupResultVersion {
		return projectsetup.SetupResult{}, false
	}
	return result, true
}

func formatNeedsSudoRequirements(result projectsetup.SetupResult, hasResult bool) string {
	if !hasResult || len(result.NeedsSudoRequirements) == 0 {
		return ""
	}
	return fmt.Sprintf("%d root-required requirement(s) skipped for privilege: %s", len(result.NeedsSudoRequirements), strings.Join(result.NeedsSudoRequirements, ","))
}

func (e *Engine) toolchainDirs() []string {
	localAppData := ""
	if e.goos == platformWindows {
		localAppData = strings.TrimSpace(e.rt.getenv("LOCALAPPDATA"))
		if localAppData == "" {
			localAppData = filepath.Join(e.home, "AppData", "Local")
		}
	}
	dirs := platformgo.DefaultPathEntries(e.goos, e.home, localAppData)
	if e.goos == platformWindows {
		if programFiles := strings.TrimSpace(e.rt.getenv("ProgramFiles")); programFiles != "" {
			dirs = append([]string{filepath.Join(programFiles, "Go", "bin")}, dirs...)
		}
	}
	return dirs
}

func (e *Engine) stepToolchain(ctx context.Context) (stepResult, error) {
	if e.prebuilt && e.goos != platformDarwin {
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
		return stepResult{}, failf(1, "build toolchain(s) missing after setup: %s — the node's 'vrooli setup' toolchain requirements did not deliver them (checked PATH and known install dirs: %s). Run 'vrooli setup status' on this node to see why (e.g. a group skipped for privilege) then re-run; use --skip-setup only if you provision these another way.", strings.Join(absent, " "), strings.Join(e.toolchainDirs(), ", "))
	}
	if len(recovered) > 0 {
		return ok("build toolchains resolve — recovered off-PATH and amended PATH: " + strings.Join(recovered, ", ")), nil
	}
	return ok("build toolchains resolve on PATH"), nil
}

func (e *Engine) runBoundedSetup(ctx context.Context, name string, args []string, dir string, env []string, pipeStdin bool, budgetSeconds, heartbeatSeconds int) (int, string, error) {
	if budgetSeconds <= 0 {
		budgetSeconds = 1800
	}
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
