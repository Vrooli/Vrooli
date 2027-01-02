package cliinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/shell"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"

	"github.com/vrooli/vrooli/internal/artifactledger"

	"github.com/vrooli/api-core/cleanupplan"
	"github.com/vrooli/api-core/trustposture"
)

const (
	installRecordVersion = 2
	planVersion          = 2
	breakGlassAudience   = trustposture.BreakGlassUninstallAudience
	breakGlassScope      = trustposture.BreakGlassUninstallScope
)

// UninstallBreakGlassAudience and UninstallBreakGlassScope are the stable
// claims used by the project-level destructive command. The verifier lives in
// cmd/vrooli so this package remains testable without key material.
const (
	UninstallBreakGlassAudience = breakGlassAudience
	UninstallBreakGlassScope    = breakGlassScope
)

type InstallScope string

const (
	ScopeAgent   InstallScope = "agent"
	ScopeRuntime InstallScope = "runtime"
	ScopeAll     InstallScope = "all"
)

type InstallEntryKind string

const (
	EntryFile      InstallEntryKind = "file"
	EntryDirectory InstallEntryKind = "directory"
	EntryBinary    InstallEntryKind = "binary"
	EntryService   InstallEntryKind = "service"
	EntryPackage   InstallEntryKind = "package"
	EntryImage     InstallEntryKind = "image"
	EntryContainer InstallEntryKind = "container"
	EntryVolume    InstallEntryKind = "volume"
	EntryNetwork   InstallEntryKind = "network"
)

// ObservedBefore is the package or artifact state measured immediately before
// Vrooli attempted to install it. Unknown is deliberately conservative: it
// can never authorize removal.
type ObservedBefore string

const (
	ObservedPresent ObservedBefore = "present"
	ObservedAbsent  ObservedBefore = "absent"
	ObservedUnknown ObservedBefore = "unknown"
)

// InstallAction records what the control plane did after the before-state
// probe. Only installed-on-absent is eligible for automatic removal.
type InstallAction string

const (
	ActionInstalled InstallAction = "installed"
	ActionAdopted   InstallAction = "adopted"
	ActionUpgraded  InstallAction = "upgraded"
	ActionNoOp      InstallAction = "no_op"
)

// InstallProvenance is the ownership evidence for host packages and
// container artifacts. It is nested so the artifact identity and the
// ownership decision cannot be confused with one another.
type InstallProvenance struct {
	PackageManager string         `json:"package_manager,omitempty"`
	PackageName    string         `json:"package_name,omitempty"`
	ObservedBefore ObservedBefore `json:"observed_before"`
	Action         InstallAction  `json:"action"`
	VersionBefore  string         `json:"version_before,omitempty"`
	VersionAfter   string         `json:"version_after,omitempty"`
	OwningNode     string         `json:"owning_node,omitempty"`
	Shared         bool           `json:"shared,omitempty"`
	Attributable   bool           `json:"attributable"`
}

// InstallEntry is an explicit artifact created by Vrooli. Prefix is recorded
// per entry because the runtime checkout, operator runtime home, and native
// service-manager directories are different safe roots on some platforms.
type InstallEntry struct {
	Scope  InstallScope     `json:"scope"`
	Kind   InstallEntryKind `json:"kind"`
	Path   string           `json:"path"`
	Prefix string           `json:"prefix"`
	// Volatile marks an explicitly owned runtime surface whose contents are
	// expected to change while its service is alive (for example an agent
	// heartbeat/state directory). It remains an exact removal target; only the
	// content-hash TOCTOU check is skipped for this ledger-declared surface.
	Volatile       bool              `json:"volatile,omitempty"`
	Resource       string            `json:"resource,omitempty"`
	ServiceManager string            `json:"service_manager,omitempty"`
	ServiceName    string            `json:"service_name,omitempty"`
	ServiceDomain  string            `json:"service_domain,omitempty"`
	Provenance     InstallProvenance `json:"provenance,omitempty"`
}

type InstallRecord struct {
	Version          int                         `json:"version"`
	Prefix           string                      `json:"prefix"`
	UpdatedAt        string                      `json:"updated_at"`
	Entries          []InstallEntry              `json:"entries"`
	RuntimeProviders []RuntimeProviderProvenance `json:"runtime_providers,omitempty"`
}

// RuntimeProviderProvenance is durable capability metadata rather than a
// removal candidate. It records which container-runtime provider satisfied
// setup and where its daemon was reached, while leaving provider cleanup to
// its own explicit lifecycle (never to uninstall-time inference).
type RuntimeProviderProvenance struct {
	Capability     string         `json:"capability"`
	Provider       string         `json:"provider"`
	Endpoint       string         `json:"endpoint"`
	ObservedBefore ObservedBefore `json:"observed_before"`
	Action         InstallAction  `json:"action"`
	OwningNode     string         `json:"owning_node,omitempty"`
	RecordedAt     string         `json:"recorded_at"`
	Attributable   bool           `json:"attributable"`
}

type UninstallMode string

const (
	UninstallPlanMode    UninstallMode = "plan"
	UninstallApplyMode   UninstallMode = "apply"
	UninstallVerifyMode  UninstallMode = "verify"
	UninstallRecheckMode UninstallMode = "recheck"
)

type UninstallRequest struct {
	Mode            UninstallMode
	PlanID          string
	Scope           InstallScope
	ConfirmTarget   string
	BreakGlass      string
	AuthorizingUser string
	MachineID       string
	NodeID          string
	OperationID     string
	PlanHash        string
	// KeepData preserves customer work, keys and backups under the runtime
	// home. It must match the reviewed plan on apply.
	KeepData bool
	// RunningHostPath is a running desktop host that must stay while it is
	// running. It is never persisted and never authorizes removal.
	RunningHostPath string
	// ReviewVersion binds an explicitly approved managed execution to the
	// exact frozen plan and observed state the person reviewed. It never
	// authorizes a terminal CLI apply, which still requires break-glass.
	ReviewVersion string
	// ExplicitlyApproved is required only by the managed owner path. It is
	// never accepted by the terminal Apply method.
	ExplicitlyApproved bool
}

type DiskSnapshot struct {
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type UninstallPlan struct {
	Version      int          `json:"version"`
	ID           string       `json:"plan_id"`
	CreatedAt    string       `json:"created_at"`
	Target       string       `json:"target"`
	Scope        InstallScope `json:"scope"`
	RecordDigest string       `json:"record_digest"`
	// PlanHash covers the resolved artifact lists, not the request, id, or
	// timestamps. Bridge binds its cleanup capability to this stable value.
	PlanHash        string              `json:"plan_hash"`
	Remove          []InstallEntry      `json:"remove"`
	Keep            []UninstallDecision `json:"keep"`
	CannotAttribute []UninstallDecision `json:"cannot_attribute"`
	// Retained lists customer work that stays on the computer.
	Retained []UninstallDecision `json:"retained,omitempty"`
	Disk     []DiskSnapshot      `json:"disk"`
	// KeepData records the option the reviewed plan was frozen with.
	KeepData bool `json:"keep_data,omitempty"`
	// A running desktop host is a transient request input: it changes the
	// frozen decisions below (the host stays in Keep) and is never persisted.
	ReclaimableBytes uint64                `json:"reclaimable_bytes,omitempty"`
	RetainedBytes    uint64                `json:"retained_bytes,omitempty"`
	Applied          []RemovalReceiptEntry `json:"applied,omitempty"`
	Attempts         []RemovalAttempt      `json:"attempts,omitempty"`
}

type UninstallDecision struct {
	InstallEntry
	Reason string `json:"reason"`
	Bytes  uint64 `json:"bytes,omitempty"`
}

// ComputePlanHash returns the stable digest of the resolved artifact
// classification. It intentionally excludes the caller's request, plan id,
// record digest, and timestamps so retries and transport changes cannot alter
// the authorization subject.
func ComputePlanHash(plan UninstallPlan) string {
	return cleanupplan.HashResolvedArtifacts(plan.Remove, plan.Keep, plan.CannotAttribute)
}

type RemovalReceiptEntry struct {
	Scope InstallScope     `json:"scope"`
	Kind  InstallEntryKind `json:"kind"`
	Path  string           `json:"path"`
}

type RemovalReceipt struct {
	PlanID           string                `json:"plan_id"`
	PlanHash         string                `json:"plan_hash"`
	Target           string                `json:"target"`
	Scope            InstallScope          `json:"scope"`
	RemovedAt        string                `json:"removed_at"`
	AuthorizingUser  string                `json:"authorizing_user,omitempty"`
	Removed          []RemovalReceiptEntry `json:"removed"`
	Preserved        []UninstallDecision   `json:"preserved"`
	CannotAttribute  []UninstallDecision   `json:"cannot_attribute"`
	Retained         []UninstallDecision   `json:"retained,omitempty"`
	ReclaimableBytes uint64                `json:"reclaimable_bytes,omitempty"`
	RetainedBytes    uint64                `json:"retained_bytes,omitempty"`
	KeepData         bool                  `json:"keep_data,omitempty"`
	Attempts         []RemovalAttempt      `json:"attempts"`
}

// UninstallVerification is a read-only post-apply observation. Entries whose
// state cannot be checked without invoking a platform-specific package or
// container client are reported as not_checked rather than being claimed
// absent.
type UninstallVerification struct {
	PlanID          string                `json:"plan_id"`
	PlanHash        string                `json:"plan_hash"`
	Target          string                `json:"target"`
	Scope           InstallScope          `json:"scope"`
	VerifiedAt      string                `json:"verified_at"`
	Complete        bool                  `json:"complete"`
	Removed         []RemovalReceiptEntry `json:"removed"`
	Remaining       []RemovalReceiptEntry `json:"remaining"`
	NotChecked      []RemovalReceiptEntry `json:"not_checked"`
	Preserved       []UninstallDecision   `json:"preserved"`
	CannotAttribute []UninstallDecision   `json:"cannot_attribute"`
	// Retained lists customer work that stays after the observed removal.
	Retained         []UninstallDecision `json:"retained,omitempty"`
	ReclaimableBytes uint64              `json:"reclaimable_bytes,omitempty"`
	RetainedBytes    uint64              `json:"retained_bytes,omitempty"`
	KeepData         bool                `json:"keep_data,omitempty"`
}

// RemovalAttempt is durable progress evidence for a resumable apply. A failed
// attempt is not erased when a later retry succeeds.
type RemovalAttempt struct {
	StartedAt  string                `json:"started_at"`
	FinishedAt string                `json:"finished_at"`
	Applied    []RemovalReceiptEntry `json:"applied"`
	Error      string                `json:"error,omitempty"`
}

// Uninstaller is the command-facing seam. Production passes a real remover
// from cmd/vrooli; tests pass a recorder. There is no package-level deletion
// hook and no discovery operation on Apply.
type Uninstaller interface {
	Plan(UninstallRequest) (UninstallPlan, error)
	Apply(UninstallRequest) (RemovalReceipt, error)
	// Recheck verifies a frozen plan against the live ownership record, disk
	// fingerprints and options without removing anything.
	Recheck(UninstallRequest) (UninstallPlan, error)
}

// Remover has exactly one mutation operation. The entry carries enough typed
// context for the production implementation to stop a native service before
// removing its recorded unit file.
type Remover interface {
	Remove(InstallEntry) error
}

// verifiedRemover is the optional extension used by the approved apply path.
// Keeping Remove unchanged preserves existing injected test doubles.
type verifiedRemover interface {
	RemoveVerified(InstallEntry, func() error) error
}

// BoundBreakGlassVerifier is injected by the process entry point. It must
// verify the signed credential, audience, lifetime, destructive scope, and its
// binding to the frozen request and plan before any removal.
type BoundBreakGlassVerifier func(token string, request UninstallRequest, plan UninstallPlan, now time.Time) error

// NewFileRemover is intentionally the only production constructor for the
// unexported real remover. cmd/vrooli is the only caller; tests inject a
// recording Remover into NewUninstallService instead. The optional service
// names are deferred only for the paired helper's self-cleanup path; all other
// service entries are stopped before their unit files are removed.
func NewFileRemover(home string, deferredServiceNames ...string) Remover {
	deferred := make(map[string]struct{}, len(deferredServiceNames))
	for _, name := range deferredServiceNames {
		if name = normalizeServiceName(name); name != "" {
			deferred[name] = struct{}{}
		}
	}
	home = filepath.Clean(home)
	// A ledger failure here is not fatal to constructing the remover: it is
	// surfaced at removal time, where refusing to delete is meaningful. A nil
	// ledger makes Remove refuse rather than delete unrecorded.
	ledger, _ := artifactledger.New(home)
	return fileRemover{home: home, deferredServiceNames: deferred, ledger: ledger}
}

type fileRemover struct {
	home                 string
	deferredServiceNames map[string]struct{}
	ledger               *artifactledger.Ledger
}

func (r fileRemover) Remove(entry InstallEntry) error {
	return r.remove(entry, nil)
}

// RemoveVerified preserves the Remover contract for callers that have no
// frozen predicate while letting an approved apply re-validate its predicate
// under artifactledger.Guard's subject lock.
func (r fileRemover) RemoveVerified(entry InstallEntry, verify func() error) error {
	return r.remove(entry, verify)
}

func (r fileRemover) remove(entry InstallEntry, verify func() error) error {
	if err := validateEntry(entry, r.home); err != nil {
		return err
	}
	if isContainerEntry(entry.Kind) {
		return removeContainerArtifact(entry)
	}
	if entry.Kind == EntryPackage {
		return removeHostPackage(entry)
	}
	if entry.Kind == EntryService && !r.defersServiceStop(entry) {
		if err := stopRecordedService(entry); err != nil {
			return err
		}
	}
	if r.ledger == nil {
		// Refusing is the safe direction: an uninstall nothing recorded is the
		// fault class this ledger exists to end.
		return fmt.Errorf("remove %s: no removal ledger is configured", entry.Path)
	}
	subject, err := r.removalLockSubject(entry)
	if err != nil {
		return fmt.Errorf("resolve removal lock for %s: %w", entry.Path, err)
	}
	removal := artifactledger.Removal{
		Path:      entry.Path,
		Subject:   subject,
		Kind:      string(entry.Kind),
		Component: "cliinstall.fileRemover",
		Predicate: uninstallPlanPredicate,
	}
	var verifyErr error
	if verify != nil {
		removal.Verify = func() error {
			verifyErr = verify()
			return verifyErr
		}
	}
	if err := r.ledger.Guard(removal, func() error { return os.RemoveAll(entry.Path) }); err != nil {
		if verifyErr != nil && errors.Is(err, artifactledger.ErrAbandoned) {
			return fmt.Errorf("remove %s: %w", entry.Path, verifyErr)
		}
		return fmt.Errorf("remove %s: %w", entry.Path, err)
	}
	return nil
}

// removalLockSubject keeps the artifact lock on the installed binary's family
// so it excludes the installer's <binary>.lock. Sidecars use their owning
// binary's subject for the same reason. Directory and non-sidecar file entries
// have no installer-adjacent lock; placing their lock beside the target would
// leave an unowned *.lock entry in the directory being cleaned (for example
// inside the source cache, which would make a removed full setup look partially
// extracted). Those subjects live in the account state lock namespace instead.
func (r fileRemover) removalLockSubject(entry InstallEntry) (string, error) {
	if entry.Kind == EntryBinary {
		return entry.Path, nil
	}
	if owner, ok := installedBinarySidecarOwner(entry); ok {
		return owner, nil
	}
	recordPath, err := InstallRecordPath(r.home)
	if err != nil {
		return "", err
	}
	lockDir := filepath.Join(filepath.Dir(recordPath), "locks", "uninstall")
	if _, err := config.EnsureOwnedDir(lockDir); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(filepath.Clean(entry.Path)))
	return filepath.Join(lockDir, hex.EncodeToString(sum[:])), nil
}

// installedBinarySidecarOwner maps a recorded installed-binary sidecar back to
// the binary whose install lock guards its publication. The path families come
// from the existing owner helpers so a new sidecar spelling cannot silently opt
// out of installer exclusion.
func installedBinarySidecarOwner(entry InstallEntry) (string, bool) {
	if entry.Kind != EntryFile {
		return "", false
	}
	clean := filepath.Clean(entry.Path)
	for _, suffix := range []string{".build.meta", ".manifest.json", cliutil.FreshnessManifestSuffix, publicbundle.SidecarSuffix} {
		owner := strings.TrimSuffix(clean, suffix)
		if owner == clean || owner == "" || filepath.Base(owner) == "." {
			continue
		}
		if installedManifestPath(owner) == clean ||
			installedBuildMetadataPath(owner) == clean ||
			cliutil.FreshnessManifestPath(owner) == clean ||
			owner+publicbundle.SidecarSuffix == clean {
			return owner, true
		}
	}
	return "", false
}

// uninstallPlanPredicate is the rule the uninstall remover enforces. Unlike a
// reclamation, this path never decides for itself what to delete: it applies an
// operator-authorized plan, and the receipt says so.
const uninstallPlanPredicate = "entry listed in an authorized uninstall plan"

// defersServiceStop is used by the paired privileged helper while it is
// applying its own frozen cleanup plan. Stopping either Bridge service before
// the terminal receipt is reported would tear down the reporting path (and, on
// some service managers, kill the helper that is doing the removal). The unit
// file is still removed in this call; the owning process is shut down by the
// transport after the receipt has crossed the control-plane boundary.
func (r fileRemover) defersServiceStop(entry InstallEntry) bool {
	if entry.Kind != EntryService || strings.TrimSpace(entry.ServiceName) == "" {
		return false
	}
	_, ok := r.deferredServiceNames[normalizeServiceName(entry.ServiceName)]
	return ok
}

// normalizeServiceName lets the cleanup guard use one logical service name
// across native managers: systemd records commonly carry a .service suffix,
// while launchd records carry the Bridge reverse-DNS prefix.
func normalizeServiceName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".service")
	name = strings.TrimPrefix(name, "com.vrooli.bridge.")
	return name
}

func removeHostPackage(entry InstallEntry) error {
	manager := strings.ToLower(strings.TrimSpace(entry.Provenance.PackageManager))
	packageName := strings.TrimSpace(entry.Provenance.PackageName)
	if packageName == "" {
		packageName = strings.TrimSpace(entry.Path)
	}
	if manager == "" || packageName == "" {
		return fmt.Errorf("remove package: manager and package name are required")
	}
	command, args, err := hostreqkit.PackageRemovalCommand(manager, packageName)
	if err != nil {
		return fmt.Errorf("remove package %q: %w", packageName, err)
	}
	return runNativeRemovalCommand(command, args...)
}

func removeContainerArtifact(entry InstallEntry) error {
	artifact := strings.TrimSpace(entry.Path)
	if artifact == "" {
		return fmt.Errorf("remove container artifact: name is required")
	}
	var args []string
	switch entry.Kind {
	case EntryNetwork:
		args = []string{"network", "rm", artifact}
	case EntryContainer:
		args = []string{"rm", "-f", artifact}
	case EntryVolume:
		args = []string{"volume", "rm", artifact}
	case EntryImage:
		args = []string{"rmi", artifact}
	default:
		return fmt.Errorf("remove container artifact: unsupported kind %q", entry.Kind)
	}
	return runNativeRemovalCommand("docker", args...)
}

func runNativeRemovalCommand(name string, args ...string) error {
	cmd := shell.NewCommand(name, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

type uninstallService struct {
	root      string
	home      string
	planDir   string
	remover   Remover
	verify    BoundBreakGlassVerifier
	hostname  func() (string, error)
	now       func() time.Time
	protected []string
}
