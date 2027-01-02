package releaseinstall

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/retention"
	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/shell"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"golang.org/x/mod/semver"
)

const (
	// FullSetupSchemaVersion is the version of the selective full/developer
	// setup review and execution contract.
	FullSetupSchemaVersion = 1

	fullSetupOperation        = "full_setup"
	fullSetupPendingName      = "pending.json"
	fullSetupQuarantinePrefix = ".quarantine-"
	fullSetupReserveBytes     = 50 << 20
	fullSetupMaxAssetBytes    = int64(4 << 30)

	fullSetupSetupStageExit     = "setup-exit"
	fullSetupSetupStageDispatch = "setup-dispatch"
	fullSetupOperationCheckID   = "operation-pending"

	// fullSetupLocalFinalizationMinimumBudget is the fixed local bookkeeping
	// floor for small accounts. The post-commit budget grows deterministically
	// with the authenticated source and installed release work measured during
	// review, as described by fullSetupLocalFinalizationBudget.
	fullSetupLocalFinalizationMinimumBudget = 2 * time.Minute
	// fullSetupLocalFinalizationMaximumBudget keeps every finalization wait
	// bounded even for implausibly large authenticated work measurements.
	fullSetupLocalFinalizationMaximumBudget = 4 * time.Hour
	// fullSetupLocalFinalizationMinimumThroughput assumes a slow, contended
	// local disk still sustains at least 4 MiB/s per content pass.
	fullSetupLocalFinalizationMinimumThroughput = 4 << 20
	// fullSetupLocalFinalizationEntryCost allows metadata and fsync latency
	// for each authenticated source entry on each source digest pass.
	fullSetupLocalFinalizationEntryCost = 2 * time.Millisecond
	// fullSetupLocalFinalizationSourcePasses covers the post-commit source
	// tree digests: evidence recording, readiness verification, retained
	// generation capture and final transition verification.
	fullSetupLocalFinalizationSourcePasses = 4
	// fullSetupLocalFinalizationInstalledPasses covers installed release
	// content: verification, generation capture, artifact recheck, retained
	// copy (read and write) and final transition verification.
	fullSetupLocalFinalizationInstalledPasses = 6
)

// fullSetupLocalFinalizationBudget derives the bounded local-only evidence,
// verification and pending-record bookkeeping budget that follows a signed
// file commit. Inputs are the authenticated source expansion and entry count
// already measured from the verified source archive plus the reviewed
// footprint. It never estimates work by walking or hashing the tree again.
func fullSetupLocalFinalizationBudget(plan FullSetupPlan, prepared *preparedFullSetup) time.Duration {
	sourceBytes := plan.Footprint.SourceExpandedBytes
	var entries uint64
	if prepared != nil {
		if prepared.sourceExpanded > sourceBytes {
			sourceBytes = prepared.sourceExpanded
		}
		entries = prepared.sourceEntries
	}
	installedBytes := plan.Footprint.InstalledBytes
	if installedBytes < sourceBytes {
		installedBytes = sourceBytes
	}
	work := fullSetupSaturatingMul(sourceBytes, fullSetupLocalFinalizationSourcePasses)
	work = fullSetupSaturatingAdd(work, fullSetupSaturatingMul(installedBytes, fullSetupLocalFinalizationInstalledPasses))
	rate := uint64(fullSetupLocalFinalizationMinimumThroughput)
	seconds := work / rate
	if work%rate != 0 {
		seconds++
	}
	entryNanos := fullSetupSaturatingMul(entries, fullSetupLocalFinalizationSourcePasses)
	entryNanos = fullSetupSaturatingMul(entryNanos, uint64(fullSetupLocalFinalizationEntryCost))
	maxNanos := uint64(fullSetupLocalFinalizationMaximumBudget)
	if seconds > uint64(fullSetupLocalFinalizationMaximumBudget/time.Second) {
		return fullSetupLocalFinalizationMaximumBudget
	}
	total := fullSetupSaturatingAdd(uint64(fullSetupLocalFinalizationMinimumBudget), seconds*uint64(time.Second))
	total = fullSetupSaturatingAdd(total, entryNanos)
	if total > maxNanos {
		return fullSetupLocalFinalizationMaximumBudget
	}
	return time.Duration(total)
}

func fullSetupSaturatingMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > ^uint64(0)/b {
		return ^uint64(0)
	}
	return a * b
}

func fullSetupSaturatingAdd(a, b uint64) uint64 {
	if a > ^uint64(0)-b {
		return ^uint64(0)
	}
	return a + b
}

// fullSetupLocalFinalizationContext detaches bounded local evidence,
// verification and pending-record cleanup from request cancellation. Callers
// must use it only after the reviewed signed files may already be committed;
// it must never perform external IO or start an installation or setup
// dispatcher. The original request cancellation stays observable to callers.
// The derived or explicit budget remains an absolute deadline so no IO is
// authorized after it is lost.
func fullSetupLocalFinalizationContext(ctx context.Context, budget time.Duration) (context.Context, context.CancelFunc) {
	if budget == 0 {
		budget = fullSetupLocalFinalizationMinimumBudget
	}
	if budget > fullSetupLocalFinalizationMaximumBudget {
		budget = fullSetupLocalFinalizationMaximumBudget
	}
	return context.WithTimeout(context.WithoutCancel(ctx), budget)
}

// FullSetupSource names one server-trusted signed release location. Either
// ReleaseURL names the credential-free HTTPS directory containing the exact
// fixed release assets, or Files names an absolute local media directory.
type FullSetupSource struct {
	ID         string `json:"id"`
	ReleaseURL string `json:"release_url,omitempty"`
	Files      string `json:"files,omitempty"`
}

// FullSetupRequest selects one full local developer/production setup. Trust is
// always the compiled release owner key; Revision and Publisher are optional
// pins checked against the authenticated release, never trust anchors.
type FullSetupRequest struct {
	Source      FullSetupSource `json:"source"`
	Version     string          `json:"version"`
	Revision    string          `json:"revision,omitempty"`
	Publisher   string          `json:"publisher,omitempty"`
	Profile     string          `json:"profile"`
	Home        string          `json:"home,omitempty"`
	InstallDir  string          `json:"install_dir,omitempty"`
	SourceDir   string          `json:"source_dir,omitempty"`
	NoResources bool            `json:"no_resources,omitempty"`
	RunSetup    bool            `json:"run_setup,omitempty"`

	Stdout io.Writer `json:"-"`
	Stderr io.Writer `json:"-"`
	Stdin  io.Reader `json:"-"`

	// TEST SEAMS — production leaves these empty.
	GOOS            string `json:"-"`
	GOARCH          string `json:"-"`
	Download        DownloadFunc
	RunSetupCommand func(ctx context.Context, path string, args, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, error)
	// testLocalFinalizationBudget replays a deterministic post-commit deadline
	// failure without changing the derived budget policy.
	testLocalFinalizationBudget time.Duration
}

// FullSetupRelease pins the authenticated release identity and publisher key.
type FullSetupRelease struct {
	Version        string   `json:"version"`
	Revision       string   `json:"revision"`
	Channel        string   `json:"channel"`
	Dirty          bool     `json:"dirty,omitempty"`
	BuiltAt        string   `json:"built_at,omitempty"`
	SourceDigest   string   `json:"source_digest,omitempty"`
	Publisher      string   `json:"publisher"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	Targets        []string `json:"targets,omitempty"`
}

type FullSetupLocation struct {
	SourceID      string `json:"source_id"`
	ReleaseURL    string `json:"release_url,omitempty"`
	Files         string `json:"files,omitempty"`
	InstallDir    string `json:"install_dir"`
	SourceDir     string `json:"source_dir"`
	SourceIsCache bool   `json:"source_is_cache"`
}

type FullSetupSelection struct {
	Profile               string   `json:"profile"`
	Environment           string   `json:"environment"`
	InstallSource         bool     `json:"install_source"`
	InstallNodeBundle     bool     `json:"install_node_bundle"`
	ResourceArtifacts     bool     `json:"resource_artifacts"`
	RunSetup              bool     `json:"run_setup"`
	BootstrapTools        []string `json:"bootstrap_tools"`
	SkipGeneratedPackages bool     `json:"skip_generated_packages"`
	SkipScenarioCLIs      bool     `json:"skip_scenario_clis"`
}

type FullSetupAcquisition struct {
	AcquiredBytes uint64 `json:"acquired_bytes"`
	DownloadBytes uint64 `json:"download_bytes"`
	LocalBytes    uint64 `json:"local_bytes"`
	ReuseBytes    uint64 `json:"reuse_bytes"`
	TotalBytes    uint64 `json:"total_bytes"`
}

type FullSetupVolume struct {
	ID           string   `json:"id"`
	Uses         []string `json:"uses"`
	Drive        string   `json:"drive,omitempty"`
	FreeBytes    uint64   `json:"free_bytes"`
	PeakBytes    uint64   `json:"peak_bytes"`
	ReserveBytes uint64   `json:"reserve_bytes"`
}

type FullSetupUnknown struct {
	Item string `json:"item"`
	Why  string `json:"why"`
}

type FullSetupFootprint struct {
	SourceArchiveBytes  uint64             `json:"source_archive_bytes"`
	SourceExpandedBytes uint64             `json:"source_expanded_bytes"`
	InstalledBytes      uint64             `json:"installed_bytes"`
	ReserveBytes        uint64             `json:"reserve_bytes"`
	Volumes             []FullSetupVolume  `json:"volumes"`
	Unknowns            []FullSetupUnknown `json:"unknowns"`
}

type FullSetupBlocker struct {
	Code        string `json:"code"`
	Detail      string `json:"detail"`
	Owner       string `json:"owner,omitempty"`
	Recoverable bool   `json:"recoverable,omitempty"`
}

type FullSetupApprovalBoundary struct {
	Code                     string `json:"code"`
	Scope                    string `json:"scope"`
	Detail                   string `json:"detail"`
	Included                 bool   `json:"included"`
	RequiresSeparateApproval bool   `json:"requires_separate_approval"`
}

type FullSetupRemoval struct {
	Owner            string `json:"owner"`
	SeparateApproval bool   `json:"separate_approval"`
	KeepsAppData     bool   `json:"keeps_app_data"`
	Detail           string `json:"detail"`
}

type FullSetupDependency struct {
	Name            string `json:"name"`
	RequiredBy      string `json:"required_by"`
	Present         bool   `json:"present"`
	Detail          string `json:"detail,omitempty"`
	RequiredVersion string `json:"required_version,omitempty"`
}

// FullSetupPlan is the immutable review of one selective full/developer setup.
type FullSetupPlan struct {
	SchemaVersion      int                         `json:"schema_version"`
	Operation          string                      `json:"operation"`
	Supported          bool                        `json:"supported"`
	Release            FullSetupRelease            `json:"release"`
	Target             publicbundle.Target         `json:"target"`
	Account            string                      `json:"account"`
	Profile            setupcontract.Profile       `json:"profile"`
	Location           FullSetupLocation           `json:"location"`
	Selection          FullSetupSelection          `json:"selection"`
	Acquisition        FullSetupAcquisition        `json:"acquisition"`
	Footprint          FullSetupFootprint          `json:"footprint"`
	Dependencies       []FullSetupDependency       `json:"dependencies"`
	ApprovalBoundaries []FullSetupApprovalBoundary `json:"approval_boundaries"`
	Removal            FullSetupRemoval            `json:"removal"`
	State              string                      `json:"state"`
	Blockers           []FullSetupBlocker          `json:"blockers,omitempty"`
	ReviewSHA256       string                      `json:"review_sha256,omitempty"`
}

type FullSetupCheck struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	OK       bool   `json:"ok"`
	Detail   string `json:"detail,omitempty"`
}

type FullSetupRemovalReadiness struct {
	Owner            string   `json:"owner"`
	Compatible       bool     `json:"compatible"`
	MissingOwnership []string `json:"missing_ownership,omitempty"`
	Detail           string   `json:"detail,omitempty"`
}

type FullSetupReadiness struct {
	SchemaVersion       int                         `json:"schema_version"`
	State               string                      `json:"state"`
	FullHost            bool                        `json:"full_host"`
	Ready               bool                        `json:"ready"`
	Account             string                      `json:"account,omitempty"`
	Version             string                      `json:"version,omitempty"`
	Revision            string                      `json:"revision,omitempty"`
	Channel             string                      `json:"channel,omitempty"`
	SourceDigest        string                      `json:"source_digest,omitempty"`
	Profile             string                      `json:"profile,omitempty"`
	InstallDir          string                      `json:"install_dir,omitempty"`
	BinaryPath          string                      `json:"binary_path,omitempty"`
	SourceRoot          string                      `json:"source_root,omitempty"`
	ReceiptPath         string                      `json:"receipt_path"`
	Checks              []FullSetupCheck            `json:"checks"`
	Dependencies        []FullSetupDependency       `json:"dependencies"`
	MissingDependencies []string                    `json:"missing_dependencies,omitempty"`
	ApprovalBoundaries  []FullSetupApprovalBoundary `json:"approval_boundaries"`
	Removal             FullSetupRemovalReadiness   `json:"removal"`
	Blockers            []FullSetupBlocker          `json:"blockers,omitempty"`
	Message             string                      `json:"message"`
}

// FullSetupOutcome is the observed effect of one explicit confirmation.
type FullSetupOutcome struct {
	Plan          FullSetupPlan      `json:"plan"`
	Result        Result             `json:"result"`
	ReceiptPath   string             `json:"receipt_path,omitempty"`
	SetupRan      bool               `json:"setup_ran"`
	SetupExitCode int                `json:"setup_exit_code"`
	Verification  FullSetupReadiness `json:"verification"`
	Complete      bool               `json:"complete"`
	Message       string             `json:"message,omitempty"`
}

// ReviewFullSetup authenticates one fixed full/developer release and returns a
// read-only plan. It changes no account files. A private temporary copy of the
// verified release bytes is used only to measure and is removed before return.
func ReviewFullSetup(ctx context.Context, request FullSetupRequest) (FullSetupPlan, error) {
	plan, prepared, err := reviewPreparedFullSetup(ctx, request, installtrust.ReleasePublicKey(), fullSetupToolLookup(request.Home))
	if err != nil {
		return FullSetupPlan{}, err
	}
	prepared.close()
	return plan, nil
}

// ConfirmFullSetup requires an explicit review digest, takes the account
// installation lock, revalidates the identical plan, then runs the existing
// authenticated source installer and setup control plane once. It never
// elevates, registers a service/task, changes PATH or reboots.
func ConfirmFullSetup(ctx context.Context, request FullSetupRequest, reviewSHA256 string) (FullSetupOutcome, error) {
	return confirmFullSetup(ctx, request, reviewSHA256, installtrust.ReleasePublicKey(), fullSetupToolLookup(request.Home))
}

// VerifyFullSetup classifies the current account's full setup and reports
// typed readiness from real installed facts and dependency probes. It never
// infers a full host from the OS, a CLI alone or extracted source trees.
func VerifyFullSetup(ctx context.Context, home string) (FullSetupReadiness, error) {
	return verifyFullSetupWithAnchor(ctx, home, fullSetupToolLookup(home), installtrust.ReleasePublicKey(), false)
}

type preparedFullSetup struct {
	request          FullSetupRequest
	profile          setupcontract.Profile
	target           publicbundle.Target
	account          string
	home             string
	installDir       string
	sourceRoot       string
	sourceIsCache    bool
	supported        bool
	release          FullSetupRelease
	info             ReleaseInfo
	manifest         Manifest
	baseURL          string
	local            bool
	workDir          string
	files            map[string]string
	assetSizes       map[string]uint64
	selectedAssets   []string
	sourceExpanded   uint64
	goMinimum        string
	toolVersions     map[string]string
	sourceEntries    uint64
	resourceAssets   []resourceArtifact
	resourceBytes    uint64
	metadataBytes    uint64
	downloadBytes    uint64
	localBytes       uint64
	nodeBundleFiles  []publicbundle.RuntimeFile
	companionPresent bool
	anchor           []byte
}

func (p *preparedFullSetup) close() {
	if p != nil && p.workDir != "" {
		_ = os.RemoveAll(p.workDir)
	}
}

// installOptions is the single handoff from an approved review to the
// installer for initial setup, repairs and upgrades.
func (p *preparedFullSetup) installOptions(plan FullSetupPlan) Options {
	options := Options{
		ReleaseBaseURL: p.installBaseURL(), ManifestPath: p.files[ManifestAsset],
		SignaturePath: p.files[SignatureAsset], PublicKeyPath: p.files[PublicKeyAsset],
		BinaryPath:  p.files[publicbundle.CLIAssetName(p.target)],
		SidecarPath: p.files[publicbundle.CLIAssetName(p.target)+publicbundle.SidecarSuffix],
		InstallDir:  plan.Location.InstallDir, Home: p.home, SourceDir: p.request.SourceDir,
		InstallSource: true, CLIOnly: false, RunSetup: p.request.RunSetup, Profile: plan.Profile.Name,
		NoResources: p.request.NoResources || plan.Profile.SkipResourceArtifacts, NoPathUpdate: true, reviewedAccountSetup: true,
		GOOS: p.target.OS, GOARCH: p.target.Arch,
		Download: p.cachedDownload(),
		Stdout:   p.request.Stdout, Stderr: p.request.Stderr, Stdin: p.request.Stdin,
		RunSetupCommand: p.request.RunSetupCommand,
	}
	if options.Stdout == nil {
		options.Stdout = io.Discard
	}
	if options.Stderr == nil {
		options.Stderr = io.Discard
	}
	return options
}

func (p *preparedFullSetup) installBaseURL() string {
	if p.local {
		return "https://release.invalid/"
	}
	return strings.TrimSpace(p.request.Source.ReleaseURL)
}

func normalizeFullSetupRequest(request FullSetupRequest) (FullSetupRequest, setupcontract.Profile, publicbundle.Target, string, string, string, error) {
	var profile setupcontract.Profile
	var target publicbundle.Target
	request.Source.ID = strings.TrimSpace(request.Source.ID)
	request.Source.ReleaseURL = strings.TrimSpace(request.Source.ReleaseURL)
	request.Source.Files = strings.TrimSpace(request.Source.Files)
	request.Version = strings.TrimSpace(request.Version)
	request.Revision = strings.TrimSpace(request.Revision)
	request.Publisher = strings.TrimSpace(request.Publisher)
	request.Profile = strings.TrimSpace(request.Profile)
	request.Home = strings.TrimSpace(request.Home)
	request.InstallDir = strings.TrimSpace(request.InstallDir)
	request.SourceDir = strings.TrimSpace(request.SourceDir)
	if request.Source.ID == "" {
		return request, profile, target, "", "", "", errors.New("a server-configured release source id is required")
	}
	if (request.Source.ReleaseURL == "") == (request.Source.Files == "") {
		return request, profile, target, "", "", "", errors.New("choose either one release address or local signed release files")
	}
	if request.Source.Files != "" {
		if err := checkRuntimePath(request.Source.Files); err != nil {
			return request, profile, target, "", "", "", fmt.Errorf("local release files: %w", err)
		}
		info, err := os.Lstat(request.Source.Files)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return request, profile, target, "", "", "", errors.New("local release files must be a plain directory")
		}
	} else {
		u, err := url.Parse(request.Source.ReleaseURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return request, profile, target, "", "", "", errors.New("a full setup release needs a credential-free HTTPS release address")
		}
	}
	if !semver.IsValid(request.Version) || semver.Canonical(request.Version) != request.Version {
		return request, profile, target, "", "", "", errors.New("select an exact release tag, for example v1.2.3")
	}
	if request.Publisher != "" {
		normalized, err := normalizePublisherPin(request.Publisher)
		if err != nil {
			return request, profile, target, "", "", "", err
		}
		request.Publisher = normalized
	}
	resolved, err := setupcontract.ResolveAccount(request.Profile)
	if err != nil {
		return request, profile, target, "", "", "", fmt.Errorf("--profile: %w", err)
	}
	profile = resolved
	request.Profile = resolved.Name
	home := request.Home
	if home == "" {
		home, err = os.UserHomeDir()
		if err != nil {
			return request, profile, target, "", "", "", fmt.Errorf("resolve home directory: %w", err)
		}
	}
	if err := checkRuntimePath(home); err != nil {
		return request, profile, target, "", "", "", fmt.Errorf("account home: %w", err)
	}
	request.Home = home
	installDir := request.InstallDir
	if installDir == "" {
		installDir = publicbundle.RuntimeBinDir(home)
	}
	if err := checkRuntimePath(installDir); err != nil {
		return request, profile, target, "", "", "", fmt.Errorf("install location: %w", err)
	}
	request.InstallDir = installDir
	if request.SourceDir != "" {
		if !filepath.IsAbs(request.SourceDir) || filepath.Clean(request.SourceDir) != request.SourceDir || strings.HasPrefix(filepath.VolumeName(request.SourceDir), `\\`) {
			return request, profile, target, "", "", "", errors.New("source location requires a local, absolute path")
		}
		if info, err := os.Lstat(request.SourceDir); err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return request, profile, target, "", "", "", errors.New("source location is redirected or not a directory")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return request, profile, target, "", "", "", err
		}
		if err := checkRuntimePath(filepath.Dir(request.SourceDir)); err != nil {
			return request, profile, target, "", "", "", fmt.Errorf("source location parent: %w", err)
		}
	}
	goos, goarch := request.GOOS, request.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	target = publicbundle.Target{OS: goos, Arch: goarch}
	account, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return request, profile, target, "", "", "", fmt.Errorf("resolve current account: %w", err)
	}
	return request, profile, target, account, home, installDir, nil
}

func normalizePublisherPin(value string) (string, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "sha256:")
	if !isHexSHA256(value) {
		return "", errors.New("publisher pin must be sha256:<64 hex> of the compiled release key")
	}
	return "sha256:" + value, nil
}

func publisherFingerprint(anchor []byte) string {
	return "sha256:" + hashBytes(bytes.TrimSpace(anchor))
}

func prepareFullSetup(ctx context.Context, input FullSetupRequest, anchor []byte) (*preparedFullSetup, error) {
	request, profile, target, account, home, installDir, err := normalizeFullSetupRequest(input)
	if err != nil {
		return nil, err
	}
	p := &preparedFullSetup{
		request: request, profile: profile, target: target, account: account, home: home,
		installDir: installDir, files: map[string]string{}, assetSizes: map[string]uint64{},
		baseURL: strings.TrimSpace(request.Source.ReleaseURL), local: request.Source.Files != "",
		anchor: append([]byte(nil), anchor...),
	}
	if p.local {
		p.baseURL = "https://release.invalid/"
	}
	if len(bytes.TrimSpace(anchor)) == 0 {
		return nil, errors.New("release trust anchor is unavailable")
	}
	if !p.local {
		dir, err := os.MkdirTemp("", "vrooli-full-setup-*")
		if err != nil {
			return nil, err
		}
		p.workDir = dir
	}
	cleanupOnError := func(err error) (*preparedFullSetup, error) {
		p.close()
		return nil, err
	}

	metadataAsset := func(asset string, limit int64) (string, error) {
		if p.local {
			file := filepath.Join(request.Source.Files, asset)
			if _, err := readRegular(file, limit); err != nil {
				return "", fmt.Errorf("read signed release %s: %w", asset, err)
			}
			return file, nil
		}
		dest := filepath.Join(p.workDir, asset)
		if err := fetchFullSetupAsset(ctx, request, joinReleaseURL(p.baseURL, asset), dest, limit); err != nil {
			return "", err
		}
		return dest, nil
	}
	addMetadata := func(path string) {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			p.metadataBytes += uint64(info.Size())
		}
	}

	manifestPath, err := metadataAsset(ManifestAsset, manifestLimit)
	if err != nil {
		return cleanupOnError(err)
	}
	signaturePath, err := metadataAsset(SignatureAsset, signatureLimit)
	if err != nil {
		return cleanupOnError(err)
	}
	publicKeyPath, err := metadataAsset(PublicKeyAsset, signatureLimit)
	if err != nil {
		return cleanupOnError(err)
	}
	manifestRaw, err := readRegular(manifestPath, manifestLimit)
	if err != nil {
		return cleanupOnError(fmt.Errorf("read release manifest: %w", err))
	}
	signature, err := readRegular(signaturePath, signatureLimit)
	if err != nil {
		return cleanupOnError(fmt.Errorf("read release signature: %w", err))
	}
	publicKey, err := readRegular(publicKeyPath, signatureLimit)
	if err != nil {
		return cleanupOnError(fmt.Errorf("read release public key: %w", err))
	}
	if !bytes.Equal(bytes.TrimSpace(publicKey), bytes.TrimSpace(anchor)) {
		return cleanupOnError(errors.New("unexpected release public key; full setup uses only the compiled release owner key"))
	}
	if err := verifySignature(manifestRaw, signature, anchor); err != nil {
		return cleanupOnError(err)
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		return cleanupOnError(err)
	}
	p.manifest = manifest
	p.files[ManifestAsset], p.files[SignatureAsset], p.files[PublicKeyAsset] = manifestPath, signaturePath, publicKeyPath
	addMetadata(manifestPath)
	addMetadata(signaturePath)
	addMetadata(publicKeyPath)
	publisher := publisherFingerprint(anchor)
	if request.Publisher != "" && request.Publisher != publisher {
		return cleanupOnError(fmt.Errorf("release publisher %s does not match the approved publisher %s", publisher, request.Publisher))
	}
	sourceDigest, hasSource := manifest[SourceAsset]
	if !hasSource || !isHexSHA256(sourceDigest) {
		return cleanupOnError(errors.New("Vrooli release manifest has no valid source archive digest"))
	}
	p.release = FullSetupRelease{
		Version: request.Version, Publisher: publisher, ManifestSHA256: hashBytes(manifestRaw), SourceDigest: sourceDigest,
	}
	if request.SourceDir != "" {
		p.sourceRoot = request.SourceDir
	} else {
		p.sourceRoot = repocontract.SourceRootInCache(home, sourceDigest)
		p.sourceIsCache = true
	}
	if _, ok := manifest[InfoAsset]; !ok {
		return cleanupOnError(errors.New("this full release does not include the required release provenance"))
	}
	infoPath, err := metadataAsset(InfoAsset, provenanceLimit)
	if err != nil {
		return cleanupOnError(err)
	}
	if err := manifest.VerifyFile(InfoAsset, infoPath); err != nil {
		return cleanupOnError(err)
	}
	infoRaw, err := readRegular(infoPath, provenanceLimit)
	if err != nil {
		return cleanupOnError(fmt.Errorf("read release provenance: %w", err))
	}
	info, err := loadReleaseInfo(infoRaw)
	if err != nil {
		return cleanupOnError(err)
	}
	if info.SchemaVersion != 1 {
		return cleanupOnError(fmt.Errorf("unsupported release provenance schema %d", info.SchemaVersion))
	}
	if info.Version != request.Version || info.Channel != ChannelRelease || info.Dirty || !semver.IsValid(info.Version) || semver.Canonical(info.Version) != info.Version {
		return cleanupOnError(errors.New("full setup requires the exact clean fixed release"))
	}
	if !isHexRevision(info.Revision) {
		return cleanupOnError(fmt.Errorf("release provenance has invalid revision %q", info.Revision))
	}
	if request.Revision != "" && !strings.EqualFold(strings.TrimSpace(request.Revision), info.Revision) {
		return cleanupOnError(fmt.Errorf("release revision %s does not match the approved revision %s", info.Revision, request.Revision))
	}
	if !strings.EqualFold(info.SourceSHA256, sourceDigest) {
		return cleanupOnError(fmt.Errorf("release provenance source digest %q does not match authenticated source archive %q", info.SourceSHA256, sourceDigest))
	}
	p.info = info
	p.files[InfoAsset] = infoPath
	addMetadata(infoPath)
	p.release.Revision, p.release.Channel, p.release.Dirty, p.release.BuiltAt = info.Revision, info.Channel, info.Dirty, info.BuiltAt
	p.release.Targets = append([]string(nil), info.Targets...)
	p.supported = publicbundle.Supported(target)
	if p.supported {
		if err := validateReleaseInfo(info, manifest, target); err != nil {
			return cleanupOnError(fmt.Errorf("release provenance: %w", err))
		}
		files, published, err := nodeBundleSelectionForManifest(manifest, target)
		if err != nil {
			return cleanupOnError(err)
		}
		p.nodeBundleFiles, p.companionPresent = files, published
	} else if len(info.Targets) == 0 {
		return cleanupOnError(errors.New("release provenance has no target matrix"))
	}
	if !p.supported {
		return p, ctx.Err()
	}

	prepareSelected := func(asset string) error {
		if existing, ok := p.files[asset]; ok {
			if _, selected := p.assetSizes[asset]; selected {
				return nil
			}
			_ = existing
		}
		var file string
		if p.local {
			file = filepath.Join(request.Source.Files, asset)
			if err := requireRegular(file); err != nil {
				return fmt.Errorf("local release asset %s: %w", asset, err)
			}
		} else {
			file = filepath.Join(p.workDir, asset)
			if err := fetchFullSetupAsset(ctx, request, joinReleaseURL(p.baseURL, asset), file, fullSetupMaxAssetBytes); err != nil {
				return err
			}
		}
		if err := manifest.VerifyFile(asset, file); err != nil {
			return err
		}
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			return fmt.Errorf("release asset %s is not a regular file", asset)
		}
		p.files[asset] = file
		p.assetSizes[asset] = uint64(info.Size())
		p.selectedAssets = append(p.selectedAssets, asset)
		if p.local {
			p.localBytes += uint64(info.Size())
		} else {
			p.downloadBytes += uint64(info.Size())
		}
		return nil
	}

	selectedRuntimeAssets := []string{SourceAsset}
	for _, f := range p.nodeBundleFiles {
		selectedRuntimeAssets = append(selectedRuntimeAssets, f.Asset)
	}
	for _, asset := range selectedRuntimeAssets {
		if err := prepareSelected(asset); err != nil {
			return cleanupOnError(err)
		}
	}
	measurement, err := measureSourceArchive(p.files[SourceAsset], profile.BootstrapTools...)
	if err != nil {
		return cleanupOnError(err)
	}
	p.sourceExpanded, p.sourceEntries, p.goMinimum = measurement.expanded, measurement.entries, measurement.goMinimum
	p.toolVersions = measurement.toolVersions

	resourceSelected := !request.NoResources && !profile.SkipResourceArtifacts
	if resourceSelected {
		if _, ok := manifest[ResourceIndexAsset]; ok {
			indexPath, err := metadataAsset(ResourceIndexAsset, 16<<20)
			if err != nil {
				return cleanupOnError(err)
			}
			if err := manifest.VerifyFile(ResourceIndexAsset, indexPath); err != nil {
				return cleanupOnError(err)
			}
			indexRaw, err := readRegular(indexPath, 16<<20)
			if err != nil {
				return cleanupOnError(fmt.Errorf("read resource artifact index: %w", err))
			}
			p.files[ResourceIndexAsset] = indexPath
			addMetadata(indexPath)
			resources, err := parseResourceArtifacts(indexRaw, manifest, target.OS, target.Arch)
			if err != nil {
				return cleanupOnError(err)
			}
			p.resourceAssets = resources
			seen := map[string]bool{}
			for _, artifact := range resources {
				if seen[artifact.Asset] {
					continue
				}
				seen[artifact.Asset] = true
				if err := prepareSelected(artifact.Asset); err != nil {
					return cleanupOnError(err)
				}
				p.resourceBytes += p.assetSizes[artifact.Asset]
			}
		}
	}
	return p, ctx.Err()
}

func fetchFullSetupAsset(ctx context.Context, request FullSetupRequest, address, destination string, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.Download != nil {
		if err := request.Download(address, destination); err != nil {
			return err
		}
		info, err := os.Lstat(destination)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || (limit > 0 && info.Size() > limit) {
			return errors.New("download did not produce a regular release file")
		}
		return nil
	}
	return download(ctx, address, destination, limit)
}

type sourceArchiveMeasurement struct {
	expanded, entries uint64
	goMinimum         string
	toolVersions      map[string]string
}

// measureSourceArchive rejects escaping entries before extraction and reads
// only the root module and the selected bootstrap tool manifests in the same
// authenticated pass.
func measureSourceArchive(archivePath string, toolNames ...string) (sourceArchiveMeasurement, error) {
	var result sourceArchiveMeasurement
	relevant := make(map[string]bool, len(toolNames))
	for _, name := range toolNames {
		relevant[name] = true
	}
	if len(relevant) > 0 {
		result.toolVersions = make(map[string]string, len(relevant))
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return sourceArchiveMeasurement{}, fmt.Errorf("open source archive: %w", err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return sourceArchiveMeasurement{}, fmt.Errorf("read source archive: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	hasGoMod := false
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sourceArchiveMeasurement{}, fmt.Errorf("read source archive entry: %w", err)
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		clean := path.Clean(header.Name)
		if !filepath.IsLocal(filepath.FromSlash(clean)) || (clean != "Vrooli" && !strings.HasPrefix(clean, "Vrooli/")) {
			return sourceArchiveMeasurement{}, fmt.Errorf("source archive entry %q escapes the extraction root", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir, tar.TypeSymlink:
			result.entries++
		case tar.TypeReg, tar.TypeRegA:
			if header.Size < 0 {
				return sourceArchiveMeasurement{}, fmt.Errorf("source archive entry %q has an invalid size", header.Name)
			}
			result.expanded += uint64(header.Size)
			result.entries++
			if clean == "Vrooli/go.mod" {
				if hasGoMod {
					return sourceArchiveMeasurement{}, errors.New("authenticated Vrooli source archive contains duplicate Vrooli/go.mod")
				}
				hasGoMod = true
				result.goMinimum, err = sourceGoMinimum(reader)
				if err != nil {
					return sourceArchiveMeasurement{}, err
				}
			} else if toolName, ok := relevantToolManifest(clean, relevant); ok {
				if header.Size > sourceToolManifestLimit {
					return sourceArchiveMeasurement{}, fmt.Errorf("Vrooli/internal/tools/%s/tool.json exceeds %d bytes", toolName, sourceToolManifestLimit)
				}
				if _, seen := result.toolVersions[toolName]; seen {
					return sourceArchiveMeasurement{}, fmt.Errorf("authenticated Vrooli source archive contains duplicate Vrooli/internal/tools/%s/tool.json", toolName)
				}
				version, err := sourceToolVersion(reader, toolName)
				if err != nil {
					return sourceArchiveMeasurement{}, err
				}
				result.toolVersions[toolName] = version
			}
		default:
			return sourceArchiveMeasurement{}, fmt.Errorf("source archive entry %q has unsupported type %d", header.Name, header.Typeflag)
		}
	}
	if !hasGoMod {
		return sourceArchiveMeasurement{}, errors.New("authenticated Vrooli source archive has no Vrooli/go.mod root")
	}
	return result, nil
}

func baseFullSetupPlan(p *preparedFullSetup, lookPath func(string) (string, error)) (FullSetupPlan, error) {
	plan := FullSetupPlan{
		SchemaVersion: FullSetupSchemaVersion,
		Operation:     fullSetupOperation,
		Supported:     p.supported,
		Release:       p.release,
		Target:        p.target,
		Account:       p.account,
		Profile:       p.profile,
		Location: FullSetupLocation{
			SourceID: p.request.Source.ID, ReleaseURL: p.request.Source.ReleaseURL, Files: p.request.Source.Files,
			InstallDir: p.installDir, SourceDir: p.sourceRoot, SourceIsCache: p.sourceIsCache,
		},
		Selection: FullSetupSelection{
			Profile: p.profile.Name, Environment: p.profile.Environment, InstallSource: true, InstallNodeBundle: true,
			ResourceArtifacts: !p.request.NoResources && !p.profile.SkipResourceArtifacts, RunSetup: p.request.RunSetup,
			BootstrapTools:        append([]string(nil), p.profile.BootstrapTools...),
			SkipGeneratedPackages: p.profile.SkipGeneratedPackages, SkipScenarioCLIs: p.profile.SkipScenarioCLIs,
		},
		Acquisition: FullSetupAcquisition{
			AcquiredBytes: p.metadataBytes, DownloadBytes: p.downloadBytes, LocalBytes: p.localBytes,
			ReuseBytes: 0, TotalBytes: p.downloadBytes + p.localBytes,
		},
		Dependencies:       fullSetupDependencies(p.profile, lookPath, p.toolVersions),
		ApprovalBoundaries: fullSetupApprovalBoundaries(p.target),
		Removal: FullSetupRemoval{
			Owner: "cliinstall ownership ledger and CLI uninstall", SeparateApproval: true, KeepsAppData: true,
			Detail: "Removal is reviewed separately through the existing installation ownership ledger; this operation removes nothing and keeps app data. Minimal runtime removal stays on its own owner and refuses source installations.",
		},
		State: "fresh",
	}
	if !p.supported {
		plan.Footprint = FullSetupFootprint{
			Unknowns: []FullSetupUnknown{{Item: "full setup footprint", Why: "the selected target is not in the supported release matrix"}},
		}
		digest, err := fullSetupPlanDigest(plan)
		if err != nil {
			return FullSetupPlan{}, err
		}
		plan.ReviewSHA256 = digest
		return plan, nil
	}
	resourceSet := make(map[string]bool, len(p.resourceAssets))
	for _, artifact := range p.resourceAssets {
		resourceSet[artifact.Asset] = true
	}
	var programBytes uint64
	for _, asset := range p.selectedAssets {
		if asset == SourceAsset || resourceSet[asset] {
			continue
		}
		programBytes += p.assetSizes[asset]
	}
	installedBytes := programBytes + p.sourceExpanded + p.resourceBytes
	footprint := FullSetupFootprint{
		SourceArchiveBytes: p.assetSizes[SourceAsset], SourceExpandedBytes: p.sourceExpanded,
		InstalledBytes: installedBytes, ReserveBytes: fullSetupReserveBytes,
		Unknowns: []FullSetupUnknown{
			{Item: "temporary release download and staging", Why: "the existing installer streams verified release assets to the system temporary directory before installation; that volume and filesystem allocation overhead are not measured here"},
			{Item: "filesystem allocation overhead", Why: "per-file allocation, directory metadata and volume block alignment can differ from the measured byte totals"},
		},
	}
	if p.request.RunSetup {
		footprint.Unknowns = append(footprint.Unknowns, FullSetupUnknown{
			Item: "separate tool installation",
			Why:  "This check uses existing tools. Installing any missing tools separately may need extra disk space.",
		})
	}
	if err := addFullSetupVolume(&footprint, p.installDir, "Vrooli programs and support files", programBytes, uint64(len(p.nodeBundleFiles)+16)); err != nil {
		return FullSetupPlan{}, err
	}
	if err := addFullSetupVolume(&footprint, p.sourceRoot, "the authenticated Vrooli source", p.sourceExpanded, p.sourceEntries+16); err != nil {
		return FullSetupPlan{}, err
	}
	if p.resourceBytes > 0 {
		if err := addFullSetupVolume(&footprint, nodestate.RuntimeArtifactsDir(p.home), "prebuilt managed-service artifacts", p.resourceBytes, uint64(len(p.resourceAssets)+16)); err != nil {
			return FullSetupPlan{}, err
		}
	}
	if err := addFullSetupVolume(&footprint, filepath.Dir(ReceiptPath(p.home)), "installation records", 4<<20, 16); err != nil {
		return FullSetupPlan{}, err
	}
	plan.Footprint = footprint
	digest, err := fullSetupPlanDigest(plan)
	if err != nil {
		return FullSetupPlan{}, err
	}
	plan.ReviewSHA256 = digest
	return plan, nil
}

func fullSetupPlanDigest(plan FullSetupPlan) (string, error) {
	plan.ReviewSHA256 = ""
	plan.State = ""
	plan.Blockers = nil
	plan.Dependencies = fullSetupDependencyPins(plan.Dependencies)
	plan.Footprint.Volumes = append([]FullSetupVolume(nil), plan.Footprint.Volumes...)
	for i := range plan.Footprint.Volumes {
		plan.Footprint.Volumes[i].FreeBytes = 0
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return hashBytes(raw), nil
}

func addFullSetupVolume(footprint *FullSetupFootprint, targetPath, purpose string, bytes, names uint64) error {
	id, unit, err := retention.VolumeAt(targetPath)
	if err != nil {
		return err
	}
	cost := bytes + unit*names
	for i := range footprint.Volumes {
		if footprint.Volumes[i].ID == id {
			footprint.Volumes[i].PeakBytes += cost
			footprint.Volumes[i].Uses = append(footprint.Volumes[i].Uses, purpose)
			return nil
		}
	}
	free, err := retention.FreeSpace(targetPath)
	if err != nil || free < 0 {
		return errors.New("unable to confirm disk space for the full setup")
	}
	volume := FullSetupVolume{ID: id, Uses: []string{purpose}, FreeBytes: uint64(free), PeakBytes: cost, ReserveBytes: fullSetupReserveBytes}
	if name := filepath.VolumeName(targetPath); len(name) == 2 && name[1] == ':' {
		volume.Drive = strings.ToUpper(name)
	}
	footprint.Volumes = append(footprint.Volumes, volume)
	return nil
}

func fullSetupPlanFits(plan FullSetupPlan) error {
	for _, volume := range plan.Footprint.Volumes {
		required := volume.PeakBytes + volume.ReserveBytes
		if volume.FreeBytes < required {
			where := strings.Join(volume.Uses, " and ")
			if volume.Drive != "" {
				where += " on " + volume.Drive
			}
			return fmt.Errorf("free %d more bytes for %s. This needs %d bytes free including a %d-byte reserve. %d bytes are available", required-volume.FreeBytes, where, required, volume.ReserveBytes, volume.FreeBytes)
		}
	}
	return nil
}

// Match the tool search path that the installed CLI recovers before its
// freshness check. Review must not execute a candidate tool or mutate PATH.
func fullSetupToolLookup(home string) func(string) (string, error) {
	if strings.TrimSpace(home) == "" {
		home, _ = os.UserHomeDir()
	}
	path := hostreqkit.AugmentUserToolPath(home, os.Getenv("PATH"), os.Getenv("LOCALAPPDATA"))
	env := []string{"PATH=" + path}
	return func(name string) (string, error) { return shell.LookPathIn(name, env) }
}

func fullSetupDependencies(profile setupcontract.Profile, lookPath func(string) (string, error), requiredVersions map[string]string) []FullSetupDependency {
	deps := make([]FullSetupDependency, 0, len(profile.BootstrapTools))
	for _, name := range profile.BootstrapTools {
		dep := FullSetupDependency{Name: name, RequiredBy: "profile " + profile.Name + " bootstrap tools", RequiredVersion: requiredVersions[name]}
		if lookPath == nil {
			dep.Detail = "dependency check unavailable"
			deps = append(deps, dep)
			continue
		}
		if found, err := lookPath(name); err == nil && strings.TrimSpace(found) != "" {
			dep.Present, dep.Detail = true, found
		} else {
			dep.Detail = "not found on PATH"
		}
		deps = append(deps, dep)
	}
	return deps
}

// fullSetupDependencyPins keeps exact reviewed tool pins in the plan digest
// without making PATH lookup presence part of the approved digest.
func fullSetupDependencyPins(deps []FullSetupDependency) []FullSetupDependency {
	var pins []FullSetupDependency
	for _, dep := range deps {
		if dep.RequiredVersion == "" {
			continue
		}
		pins = append(pins, FullSetupDependency{Name: dep.Name, RequiredBy: dep.RequiredBy, RequiredVersion: dep.RequiredVersion})
	}
	return pins
}

func fullSetupApprovalBoundaries(target publicbundle.Target) []FullSetupApprovalBoundary {
	boundaries := []FullSetupApprovalBoundary{
		{Code: "host-setup", Scope: "current-account", Detail: "Checking the installed source and tools leaves shell settings, credentials and host configuration unchanged.", RequiresSeparateApproval: true},
		{Code: "optional-workloads", Scope: "current-account", Detail: "Optional apps, services and background automation stay off. Starting them requires separate approval.", RequiresSeparateApproval: true},
		{Code: "service-creation", Scope: "machine-or-user", Detail: "Creating or registering a background service or scheduled task is not part of this operation; it requires its own reviewed approval.", Included: false, RequiresSeparateApproval: true},
		{Code: "elevation", Scope: "machine", Detail: "No administrator or elevated privileges are requested or used; elevated effects require a separate approval boundary.", Included: false, RequiresSeparateApproval: true},
		{Code: "restart-or-reboot", Scope: "machine", Detail: "This operation does not restart, log out or reboot the computer.", Included: false, RequiresSeparateApproval: true},
		{Code: "network-and-pairing", Scope: "current-account", Detail: "No pairing, remote access, invitation or network trust changes happen.", Included: false, RequiresSeparateApproval: true},
		{Code: "path-change", Scope: "current-account", Detail: "PATH is not changed by this operation.", Included: false, RequiresSeparateApproval: true},
	}
	if target.OS == "windows" {
		boundaries = append(boundaries, FullSetupApprovalBoundary{
			Code: "windows-registration", Scope: "machine",
			Detail:   "Registering the Windows operator boot task or a Windows service requires a separate administrator approval; it is never automatic.",
			Included: false, RequiresSeparateApproval: true,
		})
	}
	return boundaries
}

type fullSetupPending struct {
	SchemaVersion int                    `json:"schema_version"`
	ReviewSHA256  string                 `json:"review_sha256"`
	Version       string                 `json:"version"`
	SourceDigest  string                 `json:"source_digest"`
	Profile       string                 `json:"profile"`
	InstallDir    string                 `json:"install_dir"`
	SourceRoot    string                 `json:"source_root"`
	Setup         *fullSetupPendingSetup `json:"setup,omitempty"`
}

// fullSetupPendingSetup durably distinguishes a setup command or launch
// failure after authenticated files were committed from an uncommitted
// interrupted install. It carries no free-form error text or paths.
type fullSetupPendingSetup struct {
	Stage    string `json:"stage"`
	Ran      bool   `json:"ran"`
	ExitCode int    `json:"exit_code,omitempty"`
}

func validateFullSetupPendingSetup(setup *fullSetupPendingSetup) error {
	if setup == nil {
		return nil
	}
	switch setup.Stage {
	case fullSetupSetupStageExit:
		if !setup.Ran || setup.ExitCode == 0 {
			return errors.New("invalid full setup pending record")
		}
	case fullSetupSetupStageDispatch:
		if setup.ExitCode < 0 || (setup.ExitCode > 0 && !setup.Ran) {
			return errors.New("invalid full setup pending record")
		}
	default:
		return errors.New("invalid full setup pending record")
	}
	return nil
}

func fullSetupPendingPath(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), "state", "full-setup", fullSetupPendingName)
}

func readFullSetupPending(home string) (*fullSetupPending, error) {
	path := fullSetupPendingPath(home)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return nil, fmt.Errorf("check full setup pending record: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pending fullSetupPending
	if err := json.Unmarshal(raw, &pending); err != nil {
		return nil, fmt.Errorf("decode full setup pending record: %w", err)
	}
	if pending.SchemaVersion != FullSetupSchemaVersion || !isHexSHA256(pending.ReviewSHA256) ||
		pending.InstallDir == "" || pending.SourceRoot == "" || !filepath.IsAbs(pending.InstallDir) || !filepath.IsAbs(pending.SourceRoot) {
		return nil, errors.New("invalid full setup pending record")
	}
	if err := validateFullSetupPendingSetup(pending.Setup); err != nil {
		return nil, err
	}
	return &pending, nil
}

func writeFullSetupPending(home string, pending fullSetupPending) error {
	path := fullSetupPendingPath(home)
	if err := checkRuntimePath(filepath.Dir(path)); err != nil {
		return err
	}
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return err
	}
	if err := config.WritePrivateFileDurable(path, append(raw, '\n'), 0600, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	return (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: path, Prefix: filepath.Dir(path),
	})
}

func clearFullSetupPending(home string) error {
	path := fullSetupPendingPath(home)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return fullSetupForgetExactOwnedPaths(home, path)
}

func reviewPreparedFullSetup(ctx context.Context, request FullSetupRequest, anchor []byte, lookPath func(string) (string, error)) (FullSetupPlan, *preparedFullSetup, error) {
	prepared, err := prepareFullSetup(ctx, request, anchor)
	if err != nil {
		return FullSetupPlan{}, nil, err
	}
	plan, err := baseFullSetupPlan(prepared, lookPath)
	if err != nil {
		prepared.close()
		return FullSetupPlan{}, nil, err
	}
	if !prepared.supported {
		plan.State = "blocked"
		plan.Blockers = []FullSetupBlocker{{
			Code: "unsupported-target", Owner: "releaseinstall", Recoverable: false,
			Detail: fmt.Sprintf("the target %s/%s is not in the supported release matrix; no files were changed", prepared.target.OS, prepared.target.Arch),
		}}
		return plan, prepared, nil
	}
	var blockers []FullSetupBlocker
	if blocker := fullSetupGoPrerequisite(prepared.goMinimum, plan); blocker != nil {
		blockers = append(blockers, *blocker)
	}
	if err := fullSetupPlanFits(plan); err != nil {
		blockers = append(blockers, FullSetupBlocker{Code: "insufficient-space", Owner: "releaseinstall", Recoverable: true, Detail: err.Error()})
	}
	state, accountBlockers, err := fullSetupAccountBlockers(ctx, prepared, plan)
	if err != nil {
		prepared.close()
		return FullSetupPlan{}, nil, err
	}
	blockers = append(blockers, accountBlockers...)
	plan.Blockers = blockers
	if len(blockers) > 0 {
		plan.State = "blocked"
	} else {
		plan.State = state
	}
	return plan, prepared, nil
}

func fullSetupAccountBlockers(ctx context.Context, p *preparedFullSetup, plan FullSetupPlan) (string, []FullSetupBlocker, error) {
	var blockers []FullSetupBlocker
	pending, err := readFullSetupPending(p.home)
	if err != nil {
		return "", nil, err
	}
	pendingMatches := pending != nil && pending.ReviewSHA256 == plan.ReviewSHA256
	if pending != nil && !pendingMatches {
		blockers = append(blockers, FullSetupBlocker{
			Code: "different-full-setup-in-progress", Owner: "releaseinstall", Recoverable: true,
			Detail: "an interrupted full setup exists for a different reviewed plan; review that exact plan again instead of replacing it",
		})
	}
	receipt, found, err := ReadReceipt(p.home)
	if err != nil {
		return "", nil, err
	}
	receiptMatch := false
	if found {
		switch {
		case receipt.Runtime != nil:
			blockers = append(blockers, FullSetupBlocker{
				Code: "managed-runtime-present", Owner: "releaseinstall", Recoverable: false,
				Detail: "this account has the minimal managed runtime; keep it separate. Full setup will not replace or mix with it.",
			})
		case receipt.CLIOnly:
			blockers = append(blockers, FullSetupBlocker{
				Code: "cli-only-installation", Owner: "releaseinstall", Recoverable: false,
				Detail: "this account has a CLI-only installation; full setup will not replace a different installation",
			})
		default:
			if p.receiptMatches(receipt, plan) {
				receiptMatch = true
				// A repair may replace damaged bytes of the same signed release,
				// but it must not mix a different signed manifest for the same
				// version/revision (for example a legacy v1 manifest over a v2
				// installation) or a different target.
				if proof, _, proofErr := readFullSetupProof(p.home, p.anchor); proofErr == nil && proof != nil &&
					(proof.Identity.ManifestSHA256 != plan.Release.ManifestSHA256 || proof.Identity.Target != p.target) {
					receiptMatch = false
					blockers = append(blockers, FullSetupBlocker{
						Code: "existing-installation", Owner: "releaseinstall", Recoverable: false,
						Detail: "this account already has a different signed installation for this release; full setup will not replace or mix it",
					})
				}
			} else {
				blockers = append(blockers, FullSetupBlocker{
					Code: "existing-installation", Owner: "releaseinstall", Recoverable: false,
					Detail: "this account already has a different or legacy installation; full setup will not replace or mix it",
				})
			}
		}
	}
	if _, err := os.Lstat(runtimeRemovalMarkerPath(p.home)); err == nil {
		blockers = append(blockers, FullSetupBlocker{Code: "runtime-removal-in-progress", Owner: "releaseinstall", Recoverable: true, Detail: "a managed runtime removal is in progress; finish that separate operation before reviewing full setup"})
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", nil, err
	}
	if marker, markerErr := readFullSetupTransitionMarker(p.home); markerErr != nil {
		blockers = append(blockers, FullSetupBlocker{Code: "full-setup-transition-in-progress", Owner: "releaseinstall", Recoverable: true, Detail: "an interrupted full setup transition record is unreadable; review rollback to the retained signed generation"})
	} else if marker != nil {
		blockers = append(blockers, FullSetupBlocker{Code: "full-setup-transition-in-progress", Owner: "releaseinstall", Recoverable: true, Detail: "a full setup upgrade or rollback is in progress; finish or roll back that reviewed transition separately"})
	}
	allowedExisting := receiptMatch || pendingMatches
	pointerPath := repocontract.SourceRootPointerPath(p.home)
	if raw, err := os.ReadFile(pointerPath); err == nil {
		if strings.TrimSpace(string(raw)) != plan.Location.SourceDir || !allowedExisting {
			blockers = append(blockers, FullSetupBlocker{
				Code: "existing-source", Owner: "releaseinstall", Recoverable: false,
				Detail: "this account already has a source pointer or extracted checkout; full setup will not replace or claim it",
			})
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", nil, err
	}
	if within(p.installDir, p.sourceRoot) || within(p.sourceRoot, p.installDir) {
		blockers = append(blockers, FullSetupBlocker{Code: "overlapping-locations", Owner: "releaseinstall", Recoverable: true, Detail: "choose separate install and source locations"})
	}
	if _, err := os.Lstat(p.sourceRoot); err == nil {
		if p.request.SourceDir != "" {
			if !allowedExisting {
				blockers = append(blockers, FullSetupBlocker{Code: "source-dir-occupied", Owner: "releaseinstall", Recoverable: true, Detail: "the chosen source folder already exists; choose a new empty location"})
			}
		} else if !allowedExisting {
			blockers = append(blockers, FullSetupBlocker{Code: "existing-source-tree", Owner: "releaseinstall", Recoverable: false, Detail: "an extracted source tree already exists without this full setup record; keep it separate"})
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", nil, err
	}
	if info, err := os.Lstat(p.installDir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			blockers = append(blockers, FullSetupBlocker{Code: "install-dir-occupied", Owner: "releaseinstall", Recoverable: true, Detail: "the install location is not a plain directory; choose an empty location"})
		} else if entries, readErr := os.ReadDir(p.installDir); readErr != nil {
			return "", nil, readErr
		} else if len(entries) > 0 && !allowedExisting {
			if ok, detail := fullSetupAcceptPreexistingBootstrapLaunchers(ctx, p, entries); !ok {
				blockers = append(blockers, FullSetupBlocker{Code: "install-dir-occupied", Owner: "releaseinstall", Recoverable: true, Detail: detail})
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", nil, err
	}
	if len(blockers) > 0 {
		return "blocked", blockers, nil
	}
	switch {
	case pendingMatches:
		return "recovering", nil, nil
	case receiptMatch:
		return "repairing", nil, nil
	default:
		return "fresh", nil, nil
	}
}

func (p *preparedFullSetup) receiptMatches(receipt Receipt, plan FullSetupPlan) bool {
	target := p.target
	cli, _, _ := publicbundle.Paths(target, false)
	plannedBinary := filepath.Join(plan.Location.InstallDir, cli)
	return receipt.Runtime == nil && !receipt.CLIOnly && receipt.Version == plan.Release.Version &&
		receipt.Revision == plan.Release.Revision && receipt.SetupProfile == plan.Profile.Name &&
		receipt.SourceDigest == plan.Release.SourceDigest && receipt.InstallDir == plan.Location.InstallDir &&
		receipt.BinaryPath == plannedBinary && receipt.SourceRoot == plan.Location.SourceDir
}

func confirmFullSetup(ctx context.Context, request FullSetupRequest, reviewSHA256 string, anchor []byte, lookPath func(string) (string, error)) (FullSetupOutcome, error) {
	reviewSHA256 = strings.TrimSpace(strings.ToLower(reviewSHA256))
	if !isHexSHA256(reviewSHA256) {
		return FullSetupOutcome{}, errors.New("a valid reviewed full setup digest is required")
	}
	normalized, _, _, _, home, _, err := normalizeFullSetupRequest(request)
	if err != nil {
		return FullSetupOutcome{}, err
	}
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return FullSetupOutcome{}, err
	}
	defer unlock()
	plan, prepared, err := reviewPreparedFullSetup(ctx, normalized, anchor, lookPath)
	if err != nil {
		return FullSetupOutcome{}, err
	}
	defer prepared.close()
	if plan.ReviewSHA256 != reviewSHA256 {
		return FullSetupOutcome{Plan: plan}, errors.New("the reviewed full setup, location, release or cost changed. Review the new plan")
	}
	if len(plan.Blockers) > 0 {
		details := make([]string, 0, len(plan.Blockers))
		for _, blocker := range plan.Blockers {
			details = append(details, blocker.Code+": "+blocker.Detail)
		}
		return FullSetupOutcome{Plan: plan}, errors.New("full setup is blocked: " + strings.Join(details, "; "))
	}
	pending := fullSetupPending{
		SchemaVersion: FullSetupSchemaVersion, ReviewSHA256: plan.ReviewSHA256, Version: plan.Release.Version,
		SourceDigest: plan.Release.SourceDigest, Profile: plan.Profile.Name,
		InstallDir: plan.Location.InstallDir, SourceRoot: plan.Location.SourceDir,
	}
	if err := writeFullSetupPending(home, pending); err != nil {
		return FullSetupOutcome{Plan: plan}, err
	}
	priorSetupCompleted := false
	if existingReceipt, found, receiptErr := ReadReceipt(home); receiptErr == nil && found {
		priorSetupCompleted = existingFullSetupCompleted(home, anchor, plan, existingReceipt)
	}
	var quarantine string
	if prepared.sourceIsCache {
		quarantine, err = quarantineFullSetupSourceCache(home, plan.Release.SourceDigest)
		if err != nil {
			return FullSetupOutcome{Plan: plan}, err
		}
	} else {
		quarantine, err = quarantineFullSetupSourcePath(plan.Location.SourceDir)
		if err != nil {
			return FullSetupOutcome{Plan: plan}, err
		}
	}
	options := prepared.installOptions(plan)
	result, installErr := Install(ctx, options)
	requestErr := ctx.Err()
	outcome := FullSetupOutcome{Plan: plan, Result: result, ReceiptPath: result.ReceiptPath}
	if result.SetupRan {
		outcome.SetupRan = true
		outcome.SetupExitCode = result.SetupExitCode
	}
	setupFailure, setupFailed := fullSetupSetupFailure(installErr, result)
	setupCompleted := (installErr == nil && result.SetupRan && result.SetupExitCode == 0) || priorSetupCompleted
	finalizationBudget := fullSetupLocalFinalizationBudget(plan, prepared)
	if request.testLocalFinalizationBudget != 0 {
		finalizationBudget = request.testLocalFinalizationBudget
	}
	finalizeCtx, cancelFinalize := fullSetupLocalFinalizationContext(ctx, finalizationBudget)
	defer cancelFinalize()
	var evidenceErr error
	if installErr == nil || setupFailed {
		evidenceErr = writeFullSetupEvidence(finalizeCtx, home, prepared, plan, anchor, setupCompleted)
	}
	var failureRecordErr error
	if setupFailed {
		failureRecordErr = recordFullSetupSetupFailure(home, pending, *setupFailure)
	}
	readiness, verifyErr := verifyFullSetupForTargetWithAnchor(finalizeCtx, home, lookPath, anchor, !setupFailed, prepared.target)
	if verifyErr == nil {
		outcome.Verification = readiness
	}
	if installErr != nil {
		var setupExit *SetupExitError
		if errors.As(installErr, &setupExit) {
			outcome.SetupRan = true
			outcome.SetupExitCode = setupExit.Code
		}
		outcome.Message = fullSetupInstallFailureMessage(result, installErr)
		if requestErr != nil {
			outcome.Message += " The setup request was interrupted after the signed files were committed; setup is not ready."
		}
		if setupFailed && evidenceErr != nil {
			outcome.Message += " The signed offline verification evidence could not be recorded; the installed files remain unverified."
		}
		if failureRecordErr != nil {
			outcome.Message += " The durable setup failure record could not be confirmed."
		}
		if quarantine != "" && !fullSetupInstallIntact(outcome.Verification) {
			restoreFullSetupQuarantine(plan.Location.SourceDir, quarantine)
		}
		returnErr := installErr
		if requestErr != nil && !errors.Is(installErr, requestErr) {
			returnErr = errors.Join(installErr, requestErr)
		}
		if evidenceErr != nil || failureRecordErr != nil {
			return outcome, errors.Join(returnErr, evidenceErr, failureRecordErr)
		}
		return outcome, returnErr
	}
	if evidenceErr != nil {
		outcome.Message = "The full setup files were installed but their signed offline verification evidence could not be recorded. Keep the same reviewed plan and retry."
		return outcome, evidenceErr
	}
	if verifyErr != nil {
		outcome.Message = "The full setup files were installed but readiness could not be verified. Review the verification failure before retrying."
		return outcome, verifyErr
	}
	if !fullSetupInstallIntact(readiness) {
		if quarantine != "" {
			// Keep a fresh source tree; only restore when nothing was published.
			if _, err := os.Lstat(plan.Location.SourceDir); errors.Is(err, os.ErrNotExist) {
				restoreFullSetupQuarantine(plan.Location.SourceDir, quarantine)
			}
		}
		outcome.Message = "The full setup was recorded but installed files could not be verified. Keep the same reviewed plan and retry."
		return outcome, errors.New("the full setup was recorded but could not be verified. " + readiness.Message)
	}
	if quarantine != "" {
		_ = os.RemoveAll(quarantine)
	}
	generation, genErr := persistFullSetupGeneration(finalizeCtx, home, anchor, prepared.target, lookPath)
	if genErr != nil {
		outcome.Verification = readiness
		outcome.Message = "The full setup files are installed but the retained signed generation could not be recorded. Keep the same reviewed plan and retry."
		return outcome, genErr
	}
	retainedManifest := ""
	if existing, recErr := readFullSetupTransitionRecord(home); recErr == nil && existing != nil &&
		existing.CurrentManifestSHA256 == generation.ManifestSHA256 {
		retainedManifest = existing.RetainedManifestSHA256
	}
	if err := finalizeCtx.Err(); err != nil {
		outcome.Verification = readiness
		outcome.Message = "The full setup files are installed but local finalization stopped after its deadline. Keep the same reviewed plan and retry."
		return outcome, err
	}
	if recErr := writeFullSetupTransitionRecord(home, fullSetupTransitionRecord{
		SchemaVersion: fullSetupTransitionSchemaVersion, CurrentManifestSHA256: generation.ManifestSHA256,
		RetainedManifestSHA256: retainedManifest,
	}); recErr != nil {
		outcome.Verification = readiness
		outcome.Message = "The full setup files are installed but the transition record could not be recorded. Keep the same reviewed plan and retry."
		return outcome, recErr
	}
	if err := finalizeCtx.Err(); err != nil {
		outcome.Verification = readiness
		outcome.Message = "The full setup files are installed but local finalization stopped after its deadline. Keep the same reviewed plan and retry."
		return outcome, err
	}
	if err := clearFullSetupPending(home); err != nil {
		outcome.Verification = readiness
		outcome.Message = "The full setup files are intact but the temporary operation record could not be cleared. Retry the same reviewed plan to clear it."
		return outcome, err
	}
	if len(retainedManifest) > 0 {
		pruneFullSetupGenerations(finalizeCtx, home, anchor, prepared.target, generation.ManifestSHA256, retainedManifest)
	} else {
		pruneFullSetupGenerations(finalizeCtx, home, anchor, prepared.target, generation.ManifestSHA256)
	}
	outcome.Complete = true
	outcome.SetupExitCode = 0
	if readiness.FullHost {
		outcome.Message = "Installed the reviewed full local Vrooli host with the recorded profile."
	} else if len(readiness.MissingDependencies) > 0 {
		outcome.Message = "Installed the reviewed full local files; required tools are still missing: " + strings.Join(readiness.MissingDependencies, ", ")
	} else {
		outcome.Message = "Installed the reviewed full local files; readiness remains incomplete. " + readiness.Message
	}
	if requestErr != nil {
		outcome.Message += " The request was interrupted after the signed files were committed; setup is not ready."
		return outcome, requestErr
	}
	return outcome, nil
}

func (p *preparedFullSetup) cachedDownload() DownloadFunc {
	base := strings.TrimRight(p.installBaseURL(), "/")
	return func(assetURL, destination string) error {
		prefix := base + "/"
		if !strings.HasPrefix(assetURL, prefix) {
			return errors.New("unexpected release asset address")
		}
		asset := strings.TrimPrefix(assetURL, prefix)
		if !SafeAssetName(asset) {
			return errors.New("unsafe release asset name")
		}
		source, ok := p.files[asset]
		if !ok {
			return fmt.Errorf("release asset %s was not prepared for this plan", asset)
		}
		info, err := os.Lstat(source)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("prepared release asset %s is missing or redirected", asset)
		}
		in, err := os.Open(source)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		return errors.Join(copyErr, out.Close())
	}
}

func quarantineFullSetupSourceCache(home, digest string) (string, error) {
	parent := repocontract.SourceCacheDir(home, digest)
	if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	cacheRoot := repocontract.SourceCacheRoot(home)
	if err := checkRuntimePath(cacheRoot); err != nil {
		return "", err
	}
	quarantine := filepath.Join(cacheRoot, fullSetupQuarantinePrefix+digest+"-"+rand.Text())
	if err := os.Rename(parent, quarantine); err != nil {
		return "", fmt.Errorf("quarantine existing source tree: %w", err)
	}
	return quarantine, nil
}

func quarantineFullSetupSourcePath(sourceRoot string) (string, error) {
	if strings.TrimSpace(sourceRoot) == "" {
		return "", errors.New("source location is required")
	}
	info, err := os.Lstat(sourceRoot)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("existing source location is not a plain directory")
	}
	parent := filepath.Dir(sourceRoot)
	quarantine := filepath.Join(parent, fullSetupQuarantinePrefix+filepath.Base(sourceRoot)+"-"+rand.Text())
	if err := os.Rename(sourceRoot, quarantine); err != nil {
		return "", fmt.Errorf("quarantine existing source tree: %w", err)
	}
	return quarantine, nil
}

func restoreFullSetupQuarantine(destination, quarantine string) {
	if quarantine == "" {
		return
	}
	if _, err := os.Lstat(destination); errors.Is(err, os.ErrNotExist) {
		_ = os.Rename(quarantine, destination)
	}
}

// fullSetupInstallFailureMessage classifies an install failure into a safe
// stage-specific explanation. It never includes raw errors or filesystem
// paths, and it only states recovery steps that the observed installation
// state supports.
func fullSetupInstallFailureMessage(result Result, installErr error) string {
	var setupExit *SetupExitError
	if errors.As(installErr, &setupExit) {
		return fmt.Sprintf("The reviewed files were installed, but the setup process exited with code %d. Correct the setup failure using the setup diagnostics, then run setup again; the full setup did not complete.", setupExit.Code)
	}
	if result.SetupRan {
		return "The setup process ran but the full setup stopped before completion could be confirmed. Review the setup result before retrying."
	}
	var staged *installStageError
	if errors.As(installErr, &staged) {
		switch staged.stage {
		case installStageSource:
			return "The full setup stopped while installing the authenticated source tree, before setup started. Correct the source installation failure before retrying; setup did not run."
		case installStageCLI, installStageNodeBundle, installStageResourceArtifacts:
			return "The full setup stopped while installing release files, before setup started. Correct the installation failure before retrying; setup did not run."
		case installStageReceipt:
			return "The release files were installed, but the installation receipt could not be recorded before setup started. Correct the receipt failure before retrying; setup did not run."
		case installStageSetupDispatch:
			return "The release files were installed, but the setup process could not be started. Correct the setup launch failure before retrying."
		}
	}
	if result.BinaryPath == "" {
		return "The full setup stopped during release validation or preparation before installing files. Setup did not run."
	}
	return "The full setup stopped before setup started. Correct the installation failure before retrying; setup did not run."
}

func fullSetupSetupFailure(installErr error, result Result) (*fullSetupPendingSetup, bool) {
	if installErr == nil {
		return nil, false
	}
	var setupExit *SetupExitError
	if errors.As(installErr, &setupExit) {
		return &fullSetupPendingSetup{Stage: fullSetupSetupStageExit, Ran: true, ExitCode: setupExit.Code}, true
	}
	var staged *installStageError
	if errors.As(installErr, &staged) && staged.stage == installStageSetupDispatch {
		if result.SetupRan && result.SetupExitCode != 0 {
			return &fullSetupPendingSetup{Stage: fullSetupSetupStageExit, Ran: true, ExitCode: result.SetupExitCode}, true
		}
		exitCode := result.SetupExitCode
		if exitCode < 0 {
			exitCode = 0
		}
		ran := result.SetupRan
		if exitCode > 0 {
			ran = true
		}
		return &fullSetupPendingSetup{Stage: fullSetupSetupStageDispatch, Ran: ran, ExitCode: exitCode}, true
	}
	return nil, false
}

func recordFullSetupSetupFailure(home string, pending fullSetupPending, failure fullSetupPendingSetup) error {
	pending.SchemaVersion = FullSetupSchemaVersion
	pending.Setup = &failure
	return writeFullSetupPending(home, pending)
}

func fullSetupSetupFailureMessage(setup fullSetupPendingSetup) string {
	switch setup.Stage {
	case fullSetupSetupStageExit:
		return fmt.Sprintf("The authenticated full setup files are installed, but the optional setup process exited with code %d. Retry the same reviewed plan or remove the owned installation.", setup.ExitCode)
	case fullSetupSetupStageDispatch:
		return "The authenticated full setup files are installed, but the optional setup process could not be started. Retry the same reviewed plan or remove the owned installation."
	default:
		return "The authenticated full setup files are installed, but the optional setup process did not complete. Retry the same reviewed plan or remove the owned installation."
	}
}

func fullSetupInstallIntact(readiness FullSetupReadiness) bool {
	if len(readiness.Checks) == 0 {
		return false
	}
	for _, check := range readiness.Checks {
		if check.ID == fullSetupOperationCheckID {
			continue
		}
		if check.Required && !check.OK {
			return false
		}
	}
	return true
}

func verifyFullSetup(ctx context.Context, home string, lookPath func(string) (string, error)) (FullSetupReadiness, error) {
	return verifyFullSetupWithAnchor(ctx, home, lookPath, nil, false)
}
