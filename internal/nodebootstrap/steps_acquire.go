package nodebootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/storage"
	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func (e *Engine) stepDetectOS(_ context.Context) (stepResult, error) {
	if !nodebundle.Supported(nodebundle.Target{OS: e.goos, Arch: e.goarch}) {
		if e.goos == platformWindows {
			return stepResult{}, failf(ExitUnsupported, "unsupported Windows architecture %s", e.goarch)
		}
		return stepResult{}, failf(ExitUnsupported, "unsupported OS %s: this bootstrap supports linux, darwin, and windows", e.goos)
	}
	if e.goos == platformWindows {
		elevated, err := e.rt.ProcessElevated()
		if err != nil {
			return stepResult{}, failf(1, "could not determine Windows elevation state: %v", err)
		}
		if !elevated && e.managed != nil {
			return stepResult{}, failf(1, "Windows needs Administrator approval from the same account to register the protected S4U auto-start task. Run node plan to inspect the connection before an attended join")
		}
		if !elevated {
			return stepResult{}, failf(1, "vrooli node join on Windows requires an elevated Administrator PowerShell token: run install\\bridge-node.ps1 (it self-elevates through UAC), or open PowerShell as Administrator and re-run this command. Non-elevated setup cannot install required host tools or register the protected S4U auto-start task")
		}
	}
	if e.goos == platformDarwin {
		e.logf("    note: macOS nodes need Remote Login enabled (and auto-login if headless); Docker is only for container workloads later, not to onboard (see README).")
	}
	if e.managed == nil && e.opts.ProvisionSocket == "" {
		switch e.goos {
		case platformLinux:
			e.opts.ProvisionSocket = "/run/vrooli-bridge/provision.sock"
		case platformDarwin:
			e.opts.ProvisionSocket = filepath.Join(e.stateDir, "provision.sock")
		case platformWindows:
			e.opts.ProvisionSocket = `\\.\pipe\vrooli-bridge-provision`
		}
	}
	return ok(fmt.Sprintf("os=%s arch=%s", e.goos, e.goarch)), nil
}

func (e *Engine) stepControlPlane(ctx context.Context) (stepResult, error) {
	probe := e.rt.ProbeControlPlane
	if probe == nil {
		probe = probeControlPlaneHealth
	}
	if err := probe(ctx, e.opts.ControlPlaneURL); err != nil {
		return stepResult{}, failf(1, "control plane at %s is unreachable from this node: %v — verify --control-plane-url/BRIDGE_CONTROL_PLANE_URL, outbound access to the Bridge port (18767), and that the control plane is running", e.opts.ControlPlaneURL, err)
	}
	// A bare retry can reuse the endpoint as soon as this step succeeds.
	// Keep any tighter local limit before saving that resumable intent.
	if e.managed != nil {
		if err := storage.EnsurePrivateDirectory(e.stateDir); err != nil {
			return stepResult{}, fmt.Errorf("prepare private connection state: %w", err)
		}
	}
	if err := e.applyLocalLimit(false); err != nil {
		return stepResult{}, err
	}
	return ok("reachable at " + e.opts.ControlPlaneURL), nil
}

func (e *Engine) stepPrebuiltArtifacts(_ context.Context) (stepResult, error) {
	if !e.prebuilt {
		return skip("complete prebuilt bundle not supplied; source-build path remains available"), nil
	}
	fingerprint := ""
	for _, bin := range []string{e.opts.VrooliBin, e.opts.BridgeCLI, e.opts.AgentBin} {
		if _, err := os.Stat(bin); err != nil {
			return stepResult{}, failf(1, "received prebuilt binary is missing: %s", bin)
		}
		if !isExecutable(bin, e.goos) {
			return stepResult{}, failf(1, "received prebuilt binary is not executable: %s", bin)
		}
		sidecar := bin + nodebundle.SidecarSuffix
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
	return prebuiltSupportPathsFor(e.goos, dir)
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

// A same-build retry must preserve the running supervisor's executable.
// Replacing even an identical file invalidates its process identity. Check
// each artifact independently so a retry can still repair a partial install.
func installPrebuiltFile(source, destination string, mode os.FileMode) error {
	current, err := os.Lstat(destination)
	if err != nil || !current.Mode().IsRegular() {
		return copyFile(source, destination, mode)
	}
	mask := ^os.FileMode(0)
	if runtime.GOOS == platformWindows {
		mask = 0o200 // Windows chmod only controls the read-only attribute.
	}
	incoming, err := os.Stat(source)
	if err == nil && incoming.Mode().IsRegular() && incoming.Size() == current.Size() && current.Mode()&mask == mode&mask {
		if digest := fileDigest(source); digest != "" && digest == fileDigest(destination) {
			return nil
		}
	}
	return copyFile(source, destination, mode)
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
		if err := installPrebuiltFile(item.path, destination, item.mode); err != nil {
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
	if e.managed != nil || !e.prebuilt || e.goos == platformDarwin {
		return nil
	}
	source := strings.TrimSpace(e.opts.VrooliBin)
	if source == "" {
		return nil
	}
	installDir := nodebundle.RuntimeBinDir(e.home)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return fmt.Errorf("create CLI install directory: %w", err)
	}
	vrooliName, _, _ := e.bundlePaths()
	destination := filepath.Join(installDir, vrooliName)
	samePath := filepath.Clean(source) == filepath.Clean(destination)
	if e.goos == platformWindows {
		samePath = strings.EqualFold(filepath.Clean(source), filepath.Clean(destination))
	}
	if !samePath {
		if err := installPrebuiltFile(source, destination, 0o755); err != nil {
			return fmt.Errorf("install prebuilt Vrooli CLI at %s: %w", destination, err)
		}
		sidecar := source + nodebundle.SidecarSuffix
		destinationSidecar := destination + nodebundle.SidecarSuffix
		if err := installPrebuiltFile(sidecar, destinationSidecar, 0o600); err != nil {
			return fmt.Errorf("install prebuilt Vrooli CLI freshness sidecar at %s: %w", destinationSidecar, err)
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
	if e.goos == platformWindows {
		if _, found := e.lookPath("git"); found {
			return skip("git is available"), nil
		}
		e.logf("    installing missing prerequisite: git")
		manager := ""
		for _, candidate := range hostreqkit.WindowsHostPackageManagers() {
			if _, found := e.lookPath(candidate); found {
				manager = candidate
				break
			}
		}
		if manager == "" {
			return stepResult{}, failf(1, "git is required on Windows for pinned source onboarding and source-build bootstrap — install Git for Windows (winget install --id Git.Git) or use the machine-side bridge-node.ps1 release join, which needs no Git")
		}
		packageName := "git"
		if manager == "winget" {
			packageName = "Git.Git"
		}
		host := hostreqkit.Host{OS: platformWindows, PackageManager: manager}
		installCommand, installArgs, commandErr := hostreqkit.InstallCommandPreview(host, packageName)
		if commandErr != nil {
			return stepResult{}, failf(1, "resolve %s git install command: %v", manager, commandErr)
		}
		install, installErr := e.run(ctx, ExecSpec{Name: installCommand, Args: installArgs, Combined: true})
		e.writeLog(install)
		if installErr != nil || install.ExitCode != 0 {
			code := install.ExitCode
			if code == 0 {
				code = 1
			}
			return stepResult{}, failf(1, "%s git install failed (exit %d) — install Git for Windows and re-run", manager, code)
		}
		e.refreshProcessPath()
		if _, found := e.lookPath("git"); !found {
			return stepResult{}, failf(1, "git is still missing after %s install — open a new PowerShell or install Git for Windows and re-run", manager)
		}
		return ok("installed git via " + manager), nil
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
	case platformLinux:
		candidates := hostreqkit.LinuxPackageManagers()
		manager := ""
		for _, candidate := range candidates {
			if _, found := e.lookPath(candidate); found {
				manager = candidate
				break
			}
		}
		if manager == "" {
			return stepResult{}, failf(1, "no supported package manager (%s): install these manually and re-run: %s", strings.Join(candidates, ", "), strings.Join(missing, " "))
		}
		if !e.canSudo(ctx) && !e.canPromptSudo() {
			if e.rt.Interactive {
				return stepResult{}, failf(1, "installing prerequisites (%s) needs root, but sudo is unavailable on this node — install sudo or these packages manually and re-run with --skip-prereqs", strings.Join(missing, " "))
			}
			return stepResult{}, failf(1, "installing prerequisites (%s) needs root, but passwordless sudo is unavailable on this node — provision it (onboard --provision-sudo) or install these manually and re-run with --skip-prereqs", strings.Join(missing, " "))
		}
		host := hostreqkit.Host{OS: platformLinux, PackageManager: manager}
		if manager == "apt-get" {
			update, err := e.runAsRootInteractive(ctx, ExecSpec{Name: "apt-get", Args: []string{"update"}, Combined: true})
			e.writeLog(update)
			if err != nil || update.ExitCode != 0 {
				return stepResult{}, failf(1, "apt-get update failed (exit %d)", update.ExitCode)
			}
		}
		for _, command := range missing {
			installCommand, installArgs, commandErr := hostreqkit.InstallCommandPreview(host, command)
			if commandErr != nil {
				return stepResult{}, failf(1, "resolve %s package install command: %v", manager, commandErr)
			}
			install, installErr := e.runAsRootInteractive(ctx, ExecSpec{Name: installCommand, Args: installArgs, Combined: true})
			e.writeLog(install)
			if installErr != nil || install.ExitCode != 0 {
				return stepResult{}, failf(1, "%s %s failed (exit %d)", manager, command, install.ExitCode)
			}
		}
	case platformDarwin:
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
		if _, err := os.Stat(repocontract.ContractPath(sourceDir)); err != nil {
			return stepResult{}, failf(1, "--source-dir %s is missing .vrooli/repo-contract.json (the working-tree ship is not a complete Vrooli source closure)", sourceDir)
		}
		e.opts.CheckoutDir = sourceDir
		if e.opts.Revision != "" {
			e.revisionSHA = e.opts.Revision + "+dirty"
		} else {
			e.revisionSHA = revisionWorkingTree
		}
		e.setupDigest = e.opts.SourceDigest
		switch {
		case e.desktopBundle():
			e.gitBaseNote = "desktop-only build inputs"
		case releaseSourceDigest(e.home, sourceDir) != "":
			// Release source trees are content-addressed under ~/.vrooli/src
			// and replaced as a unit on upgrade. Initializing git metadata here
			// would mutate the authenticated tree without providing history.
			e.gitBaseNote = "release source tree (content-addressed)"
		default:
			e.ensureGitBase(ctx, sourceDir)
		}
		if e.opts.WorkDir == "" {
			e.opts.WorkDir = e.opts.CheckoutDir
		}
		detail := fmt.Sprintf("using pre-synced working tree at %s (%s", sourceDir, e.revisionSHA)
		if e.opts.SourceDigest != "" {
			detail += ", digest " + e.opts.SourceDigest
		}
		detail += "); " + e.gitBaseNote
		if !e.desktopBundle() {
			if err := e.rememberSource(sourceDir); err != nil {
				return stepResult{}, err
			}
		}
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
	if err := e.rememberSource(checkoutDir); err != nil {
		return stepResult{}, err
	}
	return ok("at " + e.revisionSHA), nil
}

// rememberSource notes where Vrooli's folder is, so the installed vrooli finds
// it from any folder.
func (e *Engine) rememberSource(dir string) error {
	root, err := filepath.Abs(dir)
	if err == nil {
		err = config.WriteOwnedFileDurable(repocontract.SourceRootPointerPath(e.home), []byte(root+"\n"), 0o600)
	}
	if err != nil {
		return failf(1, "note where Vrooli's folder is: %v", err)
	}
	return nil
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
	refs := make([]string, 0, 2)
	for _, ref := range []string{e.opts.Revision, e.opts.GitBaseBranch} {
		if ref = strings.TrimSpace(ref); ref != "" {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		e.gitBaseNote = "no git base: no revision or base branch supplied"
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
	for _, ref := range refs {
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
// privileged helper left root-owned files behind.
func (e *Engine) repairIdentityOwnership(ctx context.Context) {
	if e.goos == platformWindows {
		return
	}
	dir := nodestate.IdentityDir(e.home)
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
			e.logf("    returned %s to %s", dir, CurrentUserName())
		}
		return
	}
	e.logf("    warning: %s holds entries not owned by %s and no passwordless sudo is available to repair them", dir, CurrentUserName())
}

func (e *Engine) ensureStateDirAccess(ctx context.Context) error {
	if err := os.MkdirAll(e.stateDir, 0o700); err != nil {
		return fmt.Errorf("create agent state directory %s: %w", e.stateDir, err)
	}
	if e.goos == platformWindows {
		return nil
	}
	return e.repairAgentFiles(ctx)
}
