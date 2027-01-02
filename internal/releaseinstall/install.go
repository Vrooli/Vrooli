// Package releaseinstall installs a signed Vrooli release bundle. The tiny
// POSIX/PowerShell installer shims authenticate the release manifest and the
// downloaded CLI binary, then hand the verified manifest and binary to
// `vrooli node install-release`. Everything after that checkpoint — source,
// managed-service artifacts, node bundle, optional setup handoff — is shared Go
// code across every host OS instead of duplicated shell and PowerShell logic.
package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// Options describes one authenticated release installation.
type Options struct {
	ReleaseBaseURL string
	ManifestPath   string
	SignaturePath  string
	PublicKeyPath  string
	BinaryPath     string
	SidecarPath    string

	InstallDir          string
	Home                string
	SourceDir           string
	InstallSource       bool
	CLIOnly             bool
	RunSetup            bool
	Profile             string
	NoResources         bool
	ResourceArtifactDir string
	NoPathUpdate        bool

	// reviewedAccountSetup limits the optional setup command to the effects
	// covered by a FullSetupPlan. Ordinary CLI installs retain profile defaults.
	reviewedAccountSetup bool
	// Runtime selects a fixed, source-independent connection. A nil selection
	// keeps the ordinary source or CLI installation contract.
	Runtime *RuntimeSelection

	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader

	// TEST SEAMS — production leaves these empty.
	GOOS            string
	GOARCH          string
	Download        DownloadFunc
	RunSetupCommand func(ctx context.Context, path string, args, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, error)
}

// Result reports the installed paths after a successful release install.
// SetupRan and SetupExitCode report the setup process only when it was
// actually dispatched, never from the requested RunSetup option alone.
type Result struct {
	InstallDir    string
	BinaryPath    string
	SourceRoot    string
	ReceiptPath   string
	Release       *ReleaseInfo
	Plan          *RuntimePlan
	SetupRan      bool
	SetupExitCode int
}

// installStageError classifies where an install stopped without changing the
// underlying error text or losing errors.Is/As matching.
type installStageError struct {
	stage string
	err   error
}

func (e *installStageError) Error() string { return e.err.Error() }
func (e *installStageError) Unwrap() error { return e.err }

func wrapInstallStage(err error, stage string) error {
	if err == nil {
		return nil
	}
	return &installStageError{stage: stage, err: err}
}

const (
	installStageCLI               = "cli"
	installStageNodeBundle        = "node-bundle"
	installStageResourceArtifacts = "resource-artifacts"
	installStageSource            = "source"
	installStageReceipt           = "receipt"
	installStageSetupDispatch     = "setup-dispatch"
)

// SetupExitError preserves the setup process exit code without reprinting its
// diagnostics.
type SetupExitError struct {
	Code int
}

func (e *SetupExitError) Error() string {
	return fmt.Sprintf("vrooli setup exited %d", e.Code)
}

// Install verifies the signed manifest and installs the release artifacts.
// InstallSource/CLIOnly and RunSetup incompatibilities are rejected before any
// file is written.
func Install(ctx context.Context, opts Options) (Result, error) {
	if err := opts.applyDefaults(); err != nil {
		return Result{}, err
	}
	if opts.RunSetup && (opts.CLIOnly || !opts.InstallSource) {
		return Result{}, errors.New("--run-setup requires source installation (do not combine it with --no-source or --cli-only)")
	}
	resolvedProfile, err := opts.resolveProfile()
	if err != nil {
		return Result{}, err
	}
	if opts.Runtime != nil {
		return installRuntime(ctx, opts, installtrust.ReleasePublicKey())
	}
	skipResources := opts.NoResources || resolvedProfile.SkipResourceArtifacts
	if err := VerifyManifestSignature(opts.ManifestPath, opts.SignaturePath, opts.PublicKeyPath); err != nil {
		return Result{}, err
	}
	// A source or CLI install cannot replace the activation record of
	// a managed installation.
	if receipt, found, err := ReadReceipt(opts.Home); err != nil {
		return Result{}, err
	} else if found && receipt.Runtime != nil {
		return Result{}, errors.New("this account has a managed connection. Use its release or recovery path")
	}
	manifest, err := LoadManifest(opts.ManifestPath)
	if err != nil {
		return Result{}, err
	}
	targetOS, targetArch := opts.GOOS, opts.GOARCH
	target := publicbundle.Target{OS: targetOS, Arch: targetArch}
	if !publicbundle.Supported(target) {
		return Result{}, fmt.Errorf("unsupported release target %s/%s", targetOS, targetArch)
	}
	asset := publicbundle.CLIAssetName(target)
	if err := manifest.VerifyFile(asset, opts.BinaryPath); err != nil {
		return Result{}, err
	}
	sidecar := opts.SidecarPath
	if sidecar == "" {
		sidecar = opts.BinaryPath + publicbundle.SidecarSuffix
	}
	if err := manifest.VerifyFile(asset+publicbundle.SidecarSuffix, sidecar); err != nil {
		return Result{}, err
	}
	if info, err := os.Stat(sidecar); err != nil || info.IsDir() || info.Size() == 0 {
		return Result{}, fmt.Errorf("release freshness sidecar %s is missing or empty", sidecar)
	}
	if !opts.CLIOnly && opts.InstallSource {
		if _, ok := manifest[SourceAsset]; !ok {
			return Result{}, errors.New("Vrooli release manifest has no valid source archive digest")
		}
	}
	if !opts.CLIOnly {
		if err := validateNodeBundleManifest(manifest, target); err != nil {
			return Result{}, err
		}
	}
	var releaseInfo *ReleaseInfo
	if _, ok := manifest[InfoAsset]; ok {
		infoPath, cleanup, infoErr := opts.downloadVerified(manifest, InfoAsset)
		if infoErr != nil {
			return Result{}, infoErr
		}
		data, readErr := os.ReadFile(infoPath)
		cleanup()
		if readErr != nil {
			return Result{}, fmt.Errorf("read release provenance: %w", readErr)
		}
		parsed, parseErr := loadReleaseInfo(data)
		if parseErr != nil {
			return Result{}, parseErr
		}
		if err := validateReleaseInfo(parsed, manifest, target); err != nil {
			return Result{}, fmt.Errorf("release provenance: %w", err)
		}
		releaseInfo = &parsed
		fmt.Fprintf(opts.Stdout, "Authenticated release %s (%s, revision %s)\n", parsed.Version, parsed.Channel, shortRevision(&parsed))
	}
	// The ownership ledger, source pointer and release receipt live under the
	// account runtime home. Create it owner-private before the first write so a
	// non-restrictive operator umask cannot publish account state, and fail
	// closed on an existing public or foreign-owned runtime home.
	if err := config.EnsurePrivateDirectory(filepath.Dir(ReceiptPath(opts.Home)), config.PrivatePathPolicy{}); err != nil {
		return Result{}, fmt.Errorf("prepare private runtime account directory: %w", err)
	}
	if err := os.MkdirAll(opts.InstallDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create install directory: %w", err)
	}
	cliName, _, _ := publicbundle.Paths(target, false)
	installedBinary := filepath.Join(opts.InstallDir, cliName)
	if err := installFile(opts.BinaryPath, installedBinary, 0o755); err != nil {
		return Result{}, wrapInstallStage(fmt.Errorf("install Vrooli CLI: %w", err), installStageCLI)
	}
	if err := installFile(sidecar, installedBinary+publicbundle.SidecarSuffix, 0o644); err != nil {
		return Result{}, wrapInstallStage(fmt.Errorf("install Vrooli CLI freshness sidecar: %w", err), installStageCLI)
	}
	result := Result{InstallDir: opts.InstallDir, BinaryPath: installedBinary}
	if err := opts.recordInstall(
		cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: installedBinary, Prefix: opts.InstallDir},
		cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: installedBinary + publicbundle.SidecarSuffix, Prefix: opts.InstallDir},
	); err != nil {
		return result, wrapInstallStage(err, installStageCLI)
	}
	fmt.Fprintf(opts.Stdout, "Installed authenticated Vrooli CLI to %s\n", installedBinary)
	if !opts.CLIOnly {
		if err := opts.installNodeBundle(manifest, target); err != nil {
			return result, wrapInstallStage(err, installStageNodeBundle)
		}
		if !skipResources {
			if err := opts.installResourceArtifacts(manifest, targetOS, targetArch); err != nil {
				return result, wrapInstallStage(err, installStageResourceArtifacts)
			}
		}
		if opts.InstallSource {
			root, err := opts.installSource(manifest)
			if err != nil {
				return result, wrapInstallStage(err, installStageSource)
			}
			result.SourceRoot = root
			sourceRecordPath := root
			sourceRecordPrefix := filepath.Dir(root)
			if strings.TrimSpace(opts.SourceDir) == "" {
				sourceRecordPath = filepath.Dir(root)
				sourceRecordPrefix = repocontract.SourceCacheRoot(opts.Home)
			}
			sourceRootPointer := repocontract.SourceRootPointerPath(opts.Home)
			if err := opts.recordInstall(
				cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: sourceRecordPath, Prefix: sourceRecordPrefix},
				cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: sourceRootPointer, Prefix: filepath.Dir(sourceRootPointer)},
			); err != nil {
				return result, wrapInstallStage(err, installStageSource)
			}
			fmt.Fprintf(opts.Stdout, "Installed authenticated Vrooli source to %s\n", root)
			fmt.Fprintf(opts.Stdout, "Recorded source root in %s\n", sourceRootPointer)
		}
		if opts.targetOS() != string(hostreqspec.PlatformWindows) && !opts.NoPathUpdate && !pathContainsDir(os.Getenv("PATH"), opts.InstallDir) {
			if opts.RunSetup {
				fmt.Fprintf(opts.Stdout, "%s is not on this shell PATH; setup is managing PATH for future shells\n", opts.InstallDir)
			} else {
				fmt.Fprintf(opts.Stdout, "Add %s to PATH, then run: vrooli setup\n", opts.InstallDir)
			}
		}
	}
	if releaseInfo != nil {
		receipt := Receipt{
			Version:      releaseInfo.Version,
			Channel:      releaseInfo.Channel,
			Revision:     releaseInfo.Revision,
			Dirty:        releaseInfo.Dirty,
			BuiltAt:      releaseInfo.BuiltAt,
			SourceDigest: sourceDigestForReceipt(result.SourceRoot != "", manifest),
			InstallDir:   opts.InstallDir,
			BinaryPath:   installedBinary,
			SourceRoot:   result.SourceRoot,
			SetupProfile: opts.Profile,
			CLIOnly:      opts.CLIOnly,
		}
		if err := receipt.follow(opts.Home); err != nil {
			return result, wrapInstallStage(err, installStageReceipt)
		}
		receiptPath, receiptErr := writeReceipt(opts.Home, receipt)
		if receiptErr != nil {
			return result, wrapInstallStage(receiptErr, installStageReceipt)
		}
		result.ReceiptPath = receiptPath
		result.Release = releaseInfo
		if err := opts.recordInstall(cliinstall.InstallEntry{
			Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: receiptPath, Prefix: filepath.Dir(receiptPath),
		}); err != nil {
			return result, wrapInstallStage(err, installStageReceipt)
		}
	}
	if opts.RunSetup {
		code, dispatched, err := opts.runSetup(ctx, installedBinary, result.SourceRoot)
		if dispatched {
			result.SetupRan = true
			result.SetupExitCode = code
		}
		if err != nil {
			return result, wrapInstallStage(err, installStageSetupDispatch)
		}
		if code != 0 {
			return result, &SetupExitError{Code: code}
		}
	}
	return result, nil
}

func sourceDigestForReceipt(sourceInstalled bool, manifest Manifest) string {
	if !sourceInstalled {
		return ""
	}
	return manifest[SourceAsset]
}

func shortRevision(info *ReleaseInfo) string {
	if info == nil {
		return ""
	}
	revision := strings.TrimSpace(info.Revision)
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if info.Dirty {
		revision += "+dirty"
	}
	return revision
}

// resolveProfile resolves the canonical setup profile, if named. The profile
// controls both the setup handoff and the release artifact footprint: a
// profile that selects no resources must not download and install managed
// resource artifacts on a low-resource node.
func (o *Options) resolveProfile() (setupcontract.Profile, error) {
	if strings.TrimSpace(o.Profile) == "" {
		return setupcontract.Profile{}, nil
	}
	profile, err := setupcontract.Resolve(o.Profile)
	if err != nil {
		return setupcontract.Profile{}, fmt.Errorf("--profile: %w", err)
	}
	o.Profile = profile.Name
	return profile, nil
}

func (o *Options) applyDefaults() error {
	if strings.TrimSpace(o.ReleaseBaseURL) == "" && (o.Runtime == nil || o.Runtime.Files == "") {
		return errors.New("release base URL is required")
	}
	if strings.TrimSpace(o.ManifestPath) == "" || strings.TrimSpace(o.SignaturePath) == "" || strings.TrimSpace(o.PublicKeyPath) == "" {
		return errors.New("manifest, signature, and public key paths are required")
	}
	if strings.TrimSpace(o.BinaryPath) == "" {
		return errors.New("verified binary path is required")
	}
	if o.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home directory: %w", err)
		}
		o.Home = home
	}
	if o.InstallDir == "" {
		o.InstallDir = publicbundle.RuntimeBinDir(o.Home)
	}
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.GOARCH == "" {
		o.GOARCH = runtime.GOARCH
	}
	if o.Download == nil && o.Runtime == nil {
		o.Download = defaultDownload
	}
	if o.Stdout == nil {
		o.Stdout = io.Discard
	}
	if o.Stderr == nil {
		o.Stderr = io.Discard
	}
	return nil
}

func (o Options) targetOS() string { return o.GOOS }

func (o Options) runSetup(ctx context.Context, binary, sourceRoot string) (int, bool, error) {
	if sourceRoot == "" {
		return 0, false, errors.New("--run-setup requires an installed source tree")
	}
	args := []string{"setup"}
	if o.reviewedAccountSetup {
		args = setupcontract.AccountSetupArgs(o.Profile)
	} else if strings.TrimSpace(o.Profile) != "" {
		args = append(args, "--profile", strings.TrimSpace(o.Profile))
	}
	env := withEnv(os.Environ(), "VROOLI_SOURCE_ROOT", sourceRoot)
	if o.RunSetupCommand != nil {
		code, err := o.RunSetupCommand(ctx, binary, args, env, o.Stdin, o.Stdout, o.Stderr)
		if err != nil {
			return code, code != 0, err
		}
		return code, true, nil
	}
	return runSetupProcess(ctx, binary, args, env, o.Stdin, o.Stdout, o.Stderr)
}

func runSetupProcess(ctx context.Context, binary string, args, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool, error) {
	// #nosec G204 -- binary is the verified CLI installed by this process and
	// args are fixed setup flags.
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if sourceRoot := envValue(env, "VROOLI_SOURCE_ROOT"); sourceRoot != "" {
		cmd.Dir = sourceRoot
	}
	if err := cmd.Start(); err != nil {
		return 0, false, fmt.Errorf("run vrooli setup: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), true, nil
		}
		return 0, true, fmt.Errorf("run vrooli setup: %w", err)
	}
	return 0, true, nil
}

func withEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix)
		}
	}
	return ""
}

func pathContainsDir(pathValue, dir string) bool {
	cleanDir := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathValue) {
		if entry != "" && filepath.Clean(entry) == cleanDir {
			return true
		}
	}
	return false
}
