package nodebootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func (e *Engine) stepDetectOS(_ context.Context) (stepResult, error) {
	switch e.goos {
	case "linux", "darwin", "windows":
	default:
		return stepResult{}, failf(ExitUnsupported, "unsupported OS %s: this bootstrap supports linux, darwin, and windows", e.goos)
	}
	if e.goos == "windows" && e.goarch != "amd64" && e.goarch != "arm64" {
		return stepResult{}, failf(ExitUnsupported, "unsupported Windows architecture %s", e.goarch)
	}
	if e.goos == "windows" {
		elevated, err := e.rt.ProcessElevated()
		if err != nil {
			return stepResult{}, failf(1, "could not determine Windows elevation state: %v", err)
		}
		if !elevated {
			return stepResult{}, failf(1, "vrooli node join on Windows requires an elevated Administrator PowerShell token: run install\\bridge-node.ps1 (it self-elevates through UAC), or open PowerShell as Administrator and re-run this command. Non-elevated setup cannot install required host tools or register the protected S4U auto-start task")
		}
	}
	if e.goos == "darwin" {
		e.logf("    note: macOS nodes need Remote Login enabled (and auto-login if headless); Docker is only for container workloads later, not to onboard (see README).")
	}
	if e.opts.ProvisionSocket == "" {
		switch e.goos {
		case "linux":
			e.opts.ProvisionSocket = "/run/vrooli-bridge/provision.sock"
		case "darwin":
			e.opts.ProvisionSocket = filepath.Join(e.stateDir, "provision.sock")
		case "windows":
			e.opts.ProvisionSocket = `\\.\pipe\vrooli-bridge-provision`
		}
	}
	return ok(fmt.Sprintf("os=%s arch=%s", e.goos, e.goarch)), nil
}

func (e *Engine) stepPrebuiltArtifacts(_ context.Context) (stepResult, error) {
	if !e.prebuilt {
		return skip("complete prebuilt bundle not supplied; legacy source-build path remains available"), nil
	}
	fingerprint := ""
	for _, bin := range []string{e.opts.VrooliBin, e.opts.BridgeCLI, e.opts.AgentBin} {
		if _, err := os.Stat(bin); err != nil {
			return stepResult{}, failf(1, "received prebuilt binary is missing: %s", bin)
		}
		if !isExecutable(bin, e.goos) {
			return stepResult{}, failf(1, "received prebuilt binary is not executable: %s", bin)
		}
		sidecar := bin + ".fp"
		value := strings.TrimSpace(readFileString(sidecar))
		if _, err := os.Stat(sidecar); err != nil {
			return stepResult{}, failf(1, "received prebuilt binary has no freshness sidecar: %s", sidecar)
		}
		if value == "" {
			return stepResult{}, failf(1, "received prebuilt freshness sidecar is empty: %s", sidecar)
		}
		if fingerprint == "" {
			fingerprint = value
		} else if fingerprint != value {
			return stepResult{}, failf(1, "received prebuilt binaries do not share one source fingerprint")
		}
	}
	validatePrebuiltSupport(e)
	if err := e.missingPrebuiltSupport(); err != nil {
		return stepResult{}, err
	}
	if err := e.installPrebuiltRuntimeCLI(); err != nil {
		return stepResult{}, failf(1, "%v", err)
	}
	e.prebuiltFingerprint = fingerprint
	display := fingerprint
	if len(display) > 12 {
		display = display[:12]
	}
	return ok(fmt.Sprintf("received prebuilt binaries for %s/%s (fingerprint %s)", e.goos, e.goarch, display)), nil
}

func (e *Engine) prebuiltSupportPaths(dir string) (string, string, string) {
	watchdog := filepath.Join(dir, executableName("vrooli-watchdog", e.goos))
	loop := filepath.Join(dir, executableName("vrooli-autoheal-loop", e.goos))
	return watchdog, loop, loop + ".freshness.json"
}

// validatePrebuiltSupport keeps the low-resource promise honest: a
// prebuilt minimal node must carry the watchdog and autoheal loop binaries so
// required host safeguards never invoke Go on the node. Development and
// production prebuilds may omit them and fall back to source builds.
func validatePrebuiltSupport(e *Engine) {
	if !e.prebuilt || e.opts.SetupProfile != projectsetup.ProfileMinimal {
		return
	}
	watchdog, loop, loopManifest := e.prebuiltSupportPaths(filepath.Dir(e.opts.VrooliBin))
	for _, path := range []string{watchdog, loop, loopManifest} {
		if fileNonEmpty(path) {
			continue
		}
		e.prebuiltSupportError = fmt.Sprintf(
			"low-resource prebuilt node bundle is missing %s; the minimal profile cannot build host safeguards without Go — use a release/onboarding bundle built by the current node-bundle contract or select development/production for a source build",
			path)
		return
	}
}

func (e *Engine) missingPrebuiltSupport() error {
	if e.prebuiltSupportError == "" {
		return nil
	}
	return failf(1, "%s", e.prebuiltSupportError)
}

func (e *Engine) installPrebuiltSupportBinaries(installDir string) error {
	sourceDir := filepath.Dir(e.opts.VrooliBin)
	if sourceDir == "" || filepath.Clean(sourceDir) == filepath.Clean(installDir) {
		return nil
	}
	watchdog, loop, loopManifest := e.prebuiltSupportPaths(sourceDir)
	for _, item := range []struct {
		path string
		mode os.FileMode
	}{
		{watchdog, 0o700},
		{loop, 0o700},
		{loopManifest, 0o644},
	} {
		if !fileNonEmpty(item.path) {
			continue
		}
		destination := filepath.Join(installDir, filepath.Base(item.path))
		if err := copyFile(item.path, destination, item.mode); err != nil {
			return fmt.Errorf("install prebuilt %s: %w", filepath.Base(item.path), err)
		}
	}
	return nil
}

// installPrebuiltRuntimeCLI materializes the transferred prebuilt CLI (and its
// host support binaries) at the canonical ~/.vrooli/bin path for Linux and
// Windows Bridge-onboarded nodes. Darwin rebuilds a native CGO CLI later, so its
// transferred bootstrap image is never installed as the final host CLI.
func (e *Engine) installPrebuiltRuntimeCLI() error {
	if !e.prebuilt || e.goos == "darwin" {
		return nil
	}
	source := strings.TrimSpace(e.opts.VrooliBin)
	if source == "" {
		return nil
	}
	installDir := filepath.Join(e.home, ".vrooli", "bin")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return fmt.Errorf("create CLI install directory: %w", err)
	}
	destination := filepath.Join(installDir, executableName("vrooli", e.goos))
	samePath := filepath.Clean(source) == filepath.Clean(destination)
	if e.goos == "windows" {
		samePath = strings.EqualFold(filepath.Clean(source), filepath.Clean(destination))
	}
	if !samePath {
		if err := copyFile(source, destination, 0o755); err != nil {
			return fmt.Errorf("install prebuilt Vrooli CLI at %s: %w", destination, err)
		}
		if err := copyFile(source+".fp", destination+".fp", 0o600); err != nil {
			return fmt.Errorf("install prebuilt Vrooli CLI freshness sidecar at %s: %w", destination+".fp", err)
		}
		e.installedCLI = destination
	}
	return e.installPrebuiltSupportBinaries(installDir)
}

func readFileString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func (e *Engine) stepPrereqs(ctx context.Context) (stepResult, error) {
	if e.prebuilt && e.opts.SourceDir != "" {
		return skip("pre-synced tree + prebuilt binaries require no clone prerequisites"), nil
	}
	if e.opts.SkipPrereqs {
		return skip("--skip-prereqs"), nil
	}
	if e.goos == "windows" {
		if _, found := e.lookPath("git"); !found {
			return stepResult{}, failf(1, "git is required on Windows for pinned source onboarding and source-build bootstrap")
		}
		return skip("git is available"), nil
	}
	required := []string{"git", "curl"}
	var missing []string
	for _, command := range required {
		if _, found := e.lookPath(command); !found {
			missing = append(missing, command)
		}
	}
	if len(missing) == 0 {
		return skip("all prerequisites present"), nil
	}
	e.logf("    installing missing prerequisites: %s", strings.Join(missing, " "))
	switch e.goos {
	case "linux":
		if _, found := e.lookPath("apt-get"); !found {
			return stepResult{}, failf(1, "no apt-get: install these manually and re-run: %s", strings.Join(missing, " "))
		}
		if !e.canSudo(ctx) {
			return stepResult{}, failf(1, "installing prerequisites (%s) needs root, but passwordless sudo is unavailable on this node — provision it (onboard --provision-sudo) or install these manually and re-run with --skip-prereqs", strings.Join(missing, " "))
		}
		update, err := e.runAsRoot(ctx, ExecSpec{Name: "apt-get", Args: []string{"update"}, Combined: true})
		e.writeLog(update)
		if err != nil || update.ExitCode != 0 {
			return stepResult{}, failf(1, "apt-get update failed (exit %d)", update.ExitCode)
		}
		for _, command := range missing {
			install, installErr := e.runAsRoot(ctx, ExecSpec{Name: "apt-get", Args: []string{"install", "-y", command}, Combined: true})
			e.writeLog(install)
			if installErr != nil || install.ExitCode != 0 {
				return stepResult{}, failf(1, "apt-get install %s failed (exit %d)", command, install.ExitCode)
			}
		}
	case "darwin":
		return stepResult{}, failf(1, "missing macOS clone prerequisite(s): %s — run 'xcode-select --install' (installs git; curl ships with macOS) then re-run. This bootstrap does not auto-install Homebrew; project 'vrooli setup' owns every other toolchain.", strings.Join(missing, " "))
	}
	for _, command := range missing {
		if _, found := e.lookPath(command); !found {
			return stepResult{}, failf(1, "prerequisite %s still missing after install attempt (install it manually and re-run)", command)
		}
	}
	return ok("installed " + strings.Join(missing, " ")), nil
}

func (e *Engine) stepClone(ctx context.Context) (stepResult, error) {
	if e.opts.SourceDir != "" {
		sourceDir := e.opts.SourceDir
		info, err := os.Stat(sourceDir)
		if err != nil || !info.IsDir() {
			return stepResult{}, failf(1, "--source-dir %s does not exist (the control-plane's working-tree ship did not land here)", sourceDir)
		}
		if !dirHasEntries(sourceDir) {
			return stepResult{}, failf(1, "--source-dir %s is empty (the working-tree ship is incomplete) — re-run onboarding", sourceDir)
		}
		if _, err := os.Stat(filepath.Join(sourceDir, ".vrooli", "repo-contract.json")); err != nil {
			return stepResult{}, failf(1, "--source-dir %s is missing .vrooli/repo-contract.json (the working-tree ship is not a complete Vrooli source closure)", sourceDir)
		}
		e.opts.CheckoutDir = sourceDir
		if e.opts.Revision != "" {
			e.revisionSHA = e.opts.Revision + "+dirty"
		} else {
			e.revisionSHA = "working-tree"
		}
		e.setupDigest = e.opts.SourceDigest
		e.ensureGitBase(ctx, sourceDir)
		if e.opts.WorkDir == "" {
			e.opts.WorkDir = e.opts.CheckoutDir
		}
		detail := fmt.Sprintf("using pre-synced working tree at %s (%s", sourceDir, e.revisionSHA)
		if e.opts.SourceDigest != "" {
			detail += ", digest " + e.opts.SourceDigest
		}
		detail += "); " + e.gitBaseNote
		return ok(detail), nil
	}

	checkoutDir := e.opts.CheckoutDir
	if err := os.MkdirAll(filepath.Dir(checkoutDir), 0o755); err != nil {
		return stepResult{}, failf(1, "create checkout parent: %v", err)
	}
	_, statErr := os.Stat(checkoutDir)
	existingDir := statErr == nil
	isGit := false
	if existingDir {
		probe, err := e.runCapture(ctx, "git", []string{"-C", checkoutDir, "rev-parse", "--git-dir"})
		isGit = err == nil && probe.ExitCode == 0
	}
	if isGit {
		head := ""
		if probe, err := e.runCapture(ctx, "git", []string{"-C", checkoutDir, "rev-parse", "HEAD"}); err == nil && probe.ExitCode == 0 {
			head = strings.TrimSpace(probe.Stdout)
		}
		skipSync := false
		if e.opts.Revision != "" {
			if probe, err := e.runCapture(ctx, "git", []string{"-C", checkoutDir, "rev-parse", "--verify", e.opts.Revision + "^{commit}"}); err == nil && probe.ExitCode == 0 {
				skipSync = strings.TrimSpace(probe.Stdout) == head && head != ""
			}
		}
		if !skipSync {
			e.logf("    existing checkout — fetching")
			if result, err := e.streamCommand(ctx, "git", []string{"-C", checkoutDir, "fetch", "--tags", "--prune", "origin"}); err != nil || result.ExitCode != 0 {
				return stepResult{}, failf(1, "git fetch failed (exit %d)", result.ExitCode)
			}
			if e.opts.Revision != "" {
				if result, err := e.streamCommand(ctx, "git", []string{"-C", checkoutDir, "checkout", "--quiet", e.opts.Revision}); err != nil || result.ExitCode != 0 {
					return stepResult{}, failf(1, "git checkout failed (exit %d)", result.ExitCode)
				}
				_, _ = e.streamCommand(ctx, "git", []string{"-C", checkoutDir, "merge", "--ff-only", "origin/" + e.opts.Revision})
			}
		}
	} else {
		if existingDir && dirHasEntries(checkoutDir) {
			return stepResult{}, failf(1, "checkout directory %s already exists and is not a Git checkout; use --source-dir for an intentional working-tree ship or choose an empty --checkout-dir", checkoutDir)
		}
		e.logf("    cloning fresh")
		args := []string{}
		if e.opts.Revision != "" {
			args = append(args, "clone", "--no-checkout", e.opts.RepoURL, checkoutDir)
		} else {
			args = append(args, "clone", e.opts.RepoURL, checkoutDir)
		}
		if result, err := e.streamCommand(ctx, "git", args); err != nil || result.ExitCode != 0 {
			return stepResult{}, failf(1, "git clone failed (exit %d)", result.ExitCode)
		}
		if e.opts.Revision != "" {
			if result, err := e.streamCommand(ctx, "git", []string{"-C", checkoutDir, "checkout", "--quiet", e.opts.Revision}); err != nil || result.ExitCode != 0 {
				return stepResult{}, failf(1, "git checkout failed (exit %d)", result.ExitCode)
			}
		}
	}
	shaRes, err := e.runCapture(ctx, "git", []string{"-C", checkoutDir, "rev-parse", "HEAD"})
	if err != nil || shaRes.ExitCode != 0 || strings.TrimSpace(shaRes.Stdout) == "" {
		return stepResult{}, failf(1, "could not resolve checkout revision")
	}
	e.revisionSHA = strings.TrimSpace(shaRes.Stdout)
	if e.opts.WorkDir == "" {
		e.opts.WorkDir = checkoutDir
	}
	return ok("at " + e.revisionSHA), nil
}

func (e *Engine) ensureGitBase(ctx context.Context, dir string) {
	if _, found := e.lookPath("git"); !found {
		e.gitBaseNote = "no git base: git is not usable on this node"
		return
	}
	if probe, err := e.runCapture(ctx, "git", []string{"-C", dir, "rev-parse", "--git-dir"}); err == nil && probe.ExitCode == 0 {
		if origin, originErr := e.runCapture(ctx, "git", []string{"-C", dir, "remote", "get-url", "origin"}); originErr != nil || origin.ExitCode != 0 {
			_, _ = e.runCapture(ctx, "git", []string{"-C", dir, "remote", "add", "origin", e.opts.RepoURL})
		}
		e.gitBaseNote = "git base present"
		return
	}
	if initRes, err := e.runCapture(ctx, "git", []string{"-C", dir, "init", "-q"}); err != nil || initRes.ExitCode != 0 {
		_ = os.RemoveAll(filepath.Join(dir, ".git"))
		e.gitBaseNote = "no git base: git init failed"
		return
	}
	if remoteRes, err := e.runCapture(ctx, "git", []string{"-C", dir, "remote", "add", "origin", e.opts.RepoURL}); err != nil || remoteRes.ExitCode != 0 {
		_ = os.RemoveAll(filepath.Join(dir, ".git"))
		e.gitBaseNote = "no git base: git init failed"
		return
	}
	for _, ref := range []string{e.opts.Revision, e.opts.GitBaseBranch} {
		if strings.TrimSpace(ref) == "" {
			continue
		}
		fetch, fetchErr := e.runCapture(ctx, "git", []string{"-C", dir, "fetch", "-q", "--depth=1", "--no-tags", "origin", ref})
		if fetchErr != nil || fetch.ExitCode != 0 {
			continue
		}
		reset, resetErr := e.runCapture(ctx, "git", []string{"-C", dir, "reset", "-q", "FETCH_HEAD"})
		if resetErr == nil && reset.ExitCode == 0 {
			e.gitBaseNote = fmt.Sprintf("git base %s from %s", ref, e.opts.RepoURL)
			return
		}
	}
	revisionNote := e.opts.Revision
	if revisionNote == "" {
		revisionNote = "the base revision"
	}
	branchNote := e.opts.GitBaseBranch
	if branchNote == "" {
		branchNote = "a branch"
	}
	e.gitBaseNote = fmt.Sprintf("git base has no history yet (neither %s nor %s could be fetched from %s)", revisionNote, branchNote, e.opts.RepoURL)
}

// repairIdentityOwnership returns the Bridge identity tree to the runner when a
// legacy privileged helper left root-owned files behind.
func (e *Engine) repairIdentityOwnership(ctx context.Context) {
	if e.goos == "windows" {
		return
	}
	dir := filepath.Join(e.home, ".vrooli", "identity")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return
	}
	if _, found := e.lookPath("find"); found {
		res, findErr := e.runCapture(ctx, "find", []string{dir, "!", "-user", fmt.Sprintf("%d", e.rt.Uid), "-print"})
		if findErr == nil && res.ExitCode == 0 && strings.TrimSpace(res.Stdout) == "" {
			return
		}
	} else {
		return
	}
	if e.canSudo(ctx) {
		chown := ExecSpec{Name: "chown", Args: []string{"-R", fmt.Sprintf("%d", e.rt.Uid), dir}, Combined: true}
		if result, err := e.runAsRoot(ctx, chown); err == nil && result.ExitCode == 0 {
			e.logf("    returned %s to %s", dir, currentUserName())
		}
		return
	}
	e.logf("    warning: %s holds entries not owned by %s and no passwordless sudo is available to repair them", dir, currentUserName())
}

func (e *Engine) ensureStateDirAccess(ctx context.Context) error {
	if err := os.MkdirAll(e.stateDir, 0o700); err != nil {
		return fmt.Errorf("create agent state directory %s: %w", e.stateDir, err)
	}
	runnerUser := e.opts.ServiceUser
	if runnerUser == "" {
		runnerUser = currentUserName()
	}
	keyPath := filepath.Join(e.stateDir, "node_credential.key")
	needsRepair := false
	if info, err := os.Stat(e.stateDir); err == nil {
		if _, openErr := os.Open(e.stateDir); openErr != nil {
			needsRepair = true
		} else if info.Mode().Perm()&0o700 != 0o700 {
			_ = os.Chmod(e.stateDir, 0o700)
		}
	}
	if _, err := os.Stat(keyPath); err == nil {
		if file, openErr := os.Open(keyPath); openErr != nil {
			needsRepair = true
		} else {
			_ = file.Close()
		}
	}
	if needsRepair && e.goos != "windows" {
		if !e.canSudo(ctx) {
			return fmt.Errorf("Bridge agent state directory %s is not readable by runner %s; non-interactive privilege is required to repair this exact managed path", e.stateDir, runnerUser)
		}
		chown := ExecSpec{Name: "chown", Args: []string{"-R", runnerUser, e.stateDir}, Combined: true}
		result, err := e.runAsRoot(ctx, chown)
		if err != nil || result.ExitCode != 0 {
			return fmt.Errorf("could not assign Bridge agent state directory %s to runner %s", e.stateDir, runnerUser)
		}
	}
	_ = os.Chmod(e.stateDir, 0o700)
	return nil
}
