// Package destinationreadiness evaluates whether a local filesystem location is
// a safe backup destination and gates any drive-preparation action behind
// explicit identity and confirmation checks.
package destinationreadiness

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"data-backup-manager/internal/capacity"
	"data-backup-manager/internal/sysmounts"
)

// RelativePathUnderMount converts an operator-facing destination path into a
// path relative to the volume mount root. The relative form is the portable
// locator: mountpoints and drive letters may change after unplug/replug, while
// the path inside the volume remains stable. Both arguments must be absolute;
// a path that escapes the mount root is rejected rather than silently
// retargeting another volume.
func RelativePathUnderMount(location, mountpoint string) (string, error) {
	location = filepath.Clean(strings.TrimSpace(location))
	mountpoint = filepath.Clean(strings.TrimSpace(mountpoint))
	if !filepath.IsAbs(location) || !filepath.IsAbs(mountpoint) {
		return "", fmt.Errorf("location and mountpoint must be absolute")
	}
	rel, err := filepath.Rel(mountpoint, location)
	if err != nil {
		return "", fmt.Errorf("derive path relative to mountpoint: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("location %q is outside mountpoint %q", location, mountpoint)
	}
	if rel == "" {
		rel = "."
	}
	return filepath.Clean(rel), nil
}

// ResolveRelativePath joins a stored volume-relative destination path to the
// mountpoint observed on the current host. It refuses absolute or escaping
// paths so a stale or corrupt catalog entry cannot write outside the volume.
func ResolveRelativePath(mountpoint, relative string) (string, error) {
	mountpoint = filepath.Clean(strings.TrimSpace(mountpoint))
	relative = filepath.Clean(strings.TrimSpace(relative))
	if !filepath.IsAbs(mountpoint) || relative == "" || filepath.IsAbs(relative) {
		return "", fmt.Errorf("mountpoint must be absolute and relative path must be non-empty and relative")
	}
	joined := filepath.Clean(filepath.Join(mountpoint, relative))
	if joined != mountpoint && !strings.HasPrefix(joined, mountpoint+string(filepath.Separator)) {
		return "", fmt.Errorf("relative path %q escapes mountpoint %q", relative, mountpoint)
	}
	return joined, nil
}

// CheckSeverity is the machine-readable readiness outcome for one check.
type CheckSeverity string

const (
	SeverityPass    CheckSeverity = "pass"
	SeverityWarning CheckSeverity = "warning"
	SeverityFail    CheckSeverity = "fail"
	SeverityUnknown CheckSeverity = "unknown"
)

// PreparationAction is the controlled vocabulary for destination preparation.
type PreparationAction string

const (
	ActionCreateSubdir   PreparationAction = "create_subdir"
	ActionRelabel        PreparationAction = "relabel"
	ActionClearDirectory PreparationAction = "clear_directory"
	ActionFormat         PreparationAction = "format"

	// Remediation actions return a destination the kernel refuses to mount
	// read/write to a usable state. They are executed by the control plane,
	// which owns host state; this scenario plans, confirms, and reports them.
	//
	// They are separate actions rather than one "fix it" call so each step is
	// individually confirmed, individually auditable, and individually
	// refusable — and so a partially-completed sequence can be resumed instead
	// of restarted.
	ActionUnmount          PreparationAction = "unmount"
	ActionCheckFilesystem  PreparationAction = "check_filesystem"
	ActionRepairFilesystem PreparationAction = "repair_filesystem"
	ActionMountReadWrite   PreparationAction = "mount_read_write"
)

// IsRemediation reports whether an action targets host volume state rather than
// the destination directory. Remediation actions intentionally change mount
// state, so they are inspected and identity-checked by device rather than by
// path.
func (a PreparationAction) IsRemediation() bool {
	switch a {
	case ActionUnmount, ActionCheckFilesystem, ActionRepairFilesystem, ActionMountReadWrite:
		return true
	default:
		return false
	}
}

// DeviceIdentity binds a preparation plan to the observed device state. It is
// deliberately redundant so unplug/replug, relabeling, or device-path drift can
// be detected before executing a plan.
type DeviceIdentity struct {
	DevicePath string
	Mountpoint string
	Label      string
	Filesystem string
	TotalBytes int64
	Model      string
	Serial     string
	UUID       string
}

// StableString is a compact, human-readable identity used in confirmation
// phrases and equality checks. Empty optional fields are skipped.
func (i DeviceIdentity) StableString() string {
	out := fmt.Sprintf("device=%s mount=%s fs=%s size=%d", i.DevicePath, i.Mountpoint, i.Filesystem, i.TotalBytes)
	if i.Label != "" {
		out += " label=" + i.Label
	}
	if i.Model != "" {
		out += " model=" + i.Model
	}
	if i.Serial != "" {
		out += " serial=" + i.Serial
	}
	if i.UUID != "" {
		out += " uuid=" + i.UUID
	}
	return out
}

// Matches reports whether the safety-critical identity fields still match.
func (i DeviceIdentity) Matches(other DeviceIdentity) bool {
	if normalizePath(i.DevicePath) != normalizePath(other.DevicePath) || normalizePath(i.Mountpoint) != normalizePath(other.Mountpoint) {
		return false
	}
	if !equalOptional(i.Filesystem, other.Filesystem, true) || !equalOptional(i.UUID, other.UUID, true) || !equalOptional(i.Serial, other.Serial, false) {
		return false
	}
	if i.TotalBytes != 0 && other.TotalBytes != 0 && i.TotalBytes != other.TotalBytes {
		return false
	}
	// Label and model are mutable/descriptive and are intentionally not identity
	// guards. A relabel operation must not make an unchanged disk look foreign.
	return true
}

// StrongIdentity reports whether this identity carries at least one field that
// survives a replug: a filesystem UUID or a device serial. Device paths and
// mountpoints are assignment-order artifacts, so a plan that mutates a volume
// must not rely on them alone.
func (i DeviceIdentity) StrongIdentity() bool {
	return strings.TrimSpace(i.UUID) != "" || strings.TrimSpace(i.Serial) != ""
}

// MatchesDevice reports whether the same physical volume is still present,
// deliberately ignoring the mountpoint. Remediation actions unmount the volume
// on purpose, so Matches — which guards the mountpoint — would reject a plan
// mid-flight for doing exactly what it was authorized to do.
//
// It is stricter than Matches where it matters: when both sides carry a strong
// identifier it must match, and when neither does the device path must match
// exactly rather than being waved through as "optional".
func (i DeviceIdentity) MatchesDevice(other DeviceIdentity) bool {
	if !sameFilesystemIdentity(i.Filesystem, other.Filesystem) {
		return false
	}
	if i.StrongIdentity() && other.StrongIdentity() {
		// Compare only the identifiers both sides actually published; a host
		// that exposes a UUID but no serial must still be able to match.
		return equalOptional(i.UUID, other.UUID, true) && equalOptional(i.Serial, other.Serial, false)
	}
	// Capacity is a useful guard only when no stable identifier is available.
	// Partition and filesystem observers can report slightly different usable
	// byte counts for the same volume.
	if i.TotalBytes != 0 && other.TotalBytes != 0 && i.TotalBytes != other.TotalBytes {
		return false
	}
	// Guard the raw values: normalizePath collapses an empty path to ".", so
	// comparing normalized forms would make two identity-free volumes match.
	if strings.TrimSpace(i.DevicePath) == "" || strings.TrimSpace(other.DevicePath) == "" {
		return false
	}
	return normalizePath(i.DevicePath) == normalizePath(other.DevicePath)
}

func sameFilesystemIdentity(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return true
	}
	normalize := func(value string) string {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "ntfs3" {
			return "ntfs"
		}
		return value
	}
	return normalize(a) == normalize(b)
}

func normalizePath(p string) string {
	p = filepath.Clean(strings.TrimSpace(strings.ReplaceAll(p, "\\", string(filepath.Separator))))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func equalOptional(a, b string, fold bool) bool {
	if a == "" || b == "" {
		return true
	}
	if fold {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

// DiskKey names the disk a destination lies on. Destinations on one disk share
// it, and with it the disk's speed. One without a known device has a key alone.
func DiskKey(identity *DeviceIdentity, destinationID string) string {
	if identity != nil {
		if serial := strings.TrimSpace(identity.Serial); serial != "" {
			return "serial:" + serial
		}
		if uuid := strings.TrimSpace(identity.UUID); uuid != "" {
			return "volume:" + uuid
		}
	}
	return "destination:" + destinationID
}

// Inspection is a read-only snapshot of a mounted destination candidate.
type Inspection struct {
	// LocationExists and LocationIsDirectory describe the requested candidate,
	// not merely its nearest mounted parent. A missing child under a mounted
	// volume must never be presented as a ready destination.
	LocationExists      bool
	LocationIsDirectory bool
	LocationError       string
	Identity            DeviceIdentity
	MountEpisodeID      string
	FreeBytes           int64
	ReadOnly            bool
	Removable           bool
	DriveClass          string
	MountOptions        []string
	// MountDriver is the kernel-side driver serving the mount, empty when the
	// volume is not mounted. Suitability is a property of the driver, not only
	// the on-disk format: the same NTFS volume is a kernel-panic risk under
	// `ntfs3` and an ordinary I/O risk under `ntfs-3g`.
	MountDriver     string
	FilesystemState sysmounts.FilesystemState
	// ReadOnlyCause attributes a read-only mount so a report can name the one
	// remediation that applies instead of listing every possibility.
	ReadOnlyCause sysmounts.ReadOnlyCause
	// DeviceWriteProtected marks block-layer write protection, which no
	// filesystem repair can clear.
	DeviceWriteProtected bool
	// StateEvidence names the source behind the state verdict.
	StateEvidence string
	// Mounted reports whether the volume is mounted at all. A device-scoped
	// inspection of an intentionally unmounted volume is a valid observation,
	// not an error, because remediation passes through that state.
	Mounted         bool
	TopLevelEntries []string
	NonEmptyRoot    bool
	InstallerMedia  bool
	Platform        string
	ReadDirError    string
}

// CheckResult is one structured readiness rule result.
type CheckResult struct {
	Code       string
	Severity   CheckSeverity
	Message    string
	NextAction string
}

// Report is the readiness result returned by Analyze.
// WriteVerdict is the explicit write-safety state machine. It separates
// "the drive is mounted and writable" from "the filesystem was proven clean".
// The native filesystem state remains truthful alongside it.
type WriteVerdict string

const (
	// WriteReady means the destination is mounted writable and either the
	// native state is clean or an offline check is bound to the mount episode.
	WriteReady WriteVerdict = "ready"
	// WriteDegraded means the destination is mounted writable and a bounded
	// write probe passed, but the native filesystem state is unobservable and
	// another verified copy exists. It is not a clean verdict.
	WriteDegraded WriteVerdict = "degraded"
	// WriteBlocked means a known condition prevents a safe write.
	WriteBlocked WriteVerdict = "blocked"
	// WriteUnknown means the destination could not be proven safe or degraded.
	WriteUnknown WriteVerdict = "unknown"
)

// WriteProbeResult is the bounded write/read/fsync evidence behind a degraded
// verdict. Ran=false is distinct from Passed=false: not probing is not failure.
type WriteProbeResult struct {
	Ran     bool
	Passed  bool
	Bytes   int64
	Latency time.Duration
	Error   string
}

type Report struct {
	Location                       string
	OverallSeverity                CheckSeverity
	Identity                       DeviceIdentity
	Checks                         []CheckResult
	RecommendedDestinationLocation string
	RecommendedAction              string
	Platform                       string
	Confidence                     string
	EvidenceSource                 string
	ObservedAt                     time.Time
	RepairSteps                    []string
	// ReadOnlyCause, FilesystemState, DeviceWriteProtected and Mounted are the
	// machine-readable state facts behind the checks. Consumers map a
	// remediation from these instead of pattern-matching on check prose.
	ReadOnlyCause   sysmounts.ReadOnlyCause
	FilesystemState sysmounts.FilesystemState
	// OfflineCheckVerified is true only when a positive filesystem check is
	// persisted for the exact currently mounted recovery episode and identity.
	// FilesystemState remains the native observation, which may still be unknown.
	OfflineCheckVerified bool
	DeviceWriteProtected bool
	Mounted              bool
	// Capacity is the admission estimate behind the capacity check. It is
	// evidence, not a verdict: consumers should read OverallSeverity for the
	// gate and this field for the numbers and their confidence.
	Capacity capacity.Estimate
	// WriteVerdict and WriteVerdictReason make the write-safety decision
	// explicit instead of leaving it implicit in check severities.
	WriteVerdict       WriteVerdict
	WriteVerdictReason string
	// WriteProbe is the bounded write/read/fsync evidence, when a caller opted
	// into a probe. Read-only readiness leaves it unrun.
	WriteProbe WriteProbeResult
}

// CapacityObservation is a read-only, point-in-time capacity receipt bound to
// the resolved filesystem and stable device identity. Consumers must bind this
// observation to their exact destination, target set, and credential identity.
type CapacityObservation struct {
	DestinationID  string
	Location       string
	Identity       DeviceIdentity
	FreeBytes      int64
	MeasuredAt     time.Time
	MountEpisodeID string
}

// AnalyzeInput controls a read-only readiness analysis.
type AnalyzeInput struct {
	DestinationID         string
	ExpectedDevice        DeviceIdentity
	Location              string
	ProposedSubdir        string
	SelectedTargetBytes   int64
	RetentionCopies       int
	ProtectedPaths        []string
	ExistingDestinations  []string
	CrossPlatformRequired bool
	// Capacity carries the admission model. Internal callers set it directly.
	// When it is empty, SelectedTargetBytes and RetentionCopies are mapped as a
	// conservative first copy for the public readiness API.
	Capacity capacity.Input
	// AllowWriteProbe opts into the bounded write/read/fsync probe. Read-only
	// readiness callers leave it false so inspecting a destination never writes
	// to it.
	AllowWriteProbe bool
}

// PlanInput requests a non-mutating preparation plan.
type PlanInput struct {
	Location       string
	Action         PreparationAction
	DesiredSubdir  string
	DesiredLabel   string
	DesiredFS      string
	ExpectedDevice DeviceIdentity
	ProtectedPaths []string
}

// Plan is a preparation plan. It is data until Execute is called.
type Plan struct {
	ID         string
	Action     PreparationAction
	Location   string
	TargetPath string
	// RelativePath is the target path beneath the observed volume mount. It
	// lets a post-mount verification report the actual current absolute path.
	RelativePath       string
	Identity           DeviceIdentity
	DesiredLabel       string
	DesiredFS          string
	RequiresConfirm    bool
	Destructive        bool
	ConfirmationPhrase string
	Supported          bool
	UnsupportedReason  string
}

// ExecuteInput executes or dry-runs a preparation plan.
type ExecuteInput struct {
	Plan                Plan
	Confirmation        string
	DryRun              bool
	AcknowledgeDataLoss bool
}

// ExecuteResult reports whether an execution was dry-run and what action would
// or did run. The remediation fields carry the control plane's typed outcome so
// a refusal or an unsupported platform reaches the operator with its reason and
// its next command intact, rather than collapsing into a bare failure.
type ExecuteResult struct {
	DryRun   bool
	Action   PreparationAction
	Location string

	Status          string
	Changed         bool
	Backend         string
	Command         []string
	Detail          string
	OperatorCommand string
	RefusalReason   string
	// Consistent is a check-filesystem verdict: "unknown" | "yes" | "no".
	Consistent string
}

// RemediationOutcome is the control plane's typed answer for one remediation
// action.
type RemediationOutcome struct {
	Status          string
	Changed         bool
	Backend         string
	Command         []string
	Detail          string
	OperatorCommand string
	RefusalReason   string
	// Consistent is a check-filesystem verdict: "unknown" | "yes" | "no". It is
	// separate from Status because a check that ran and found an inconsistent
	// filesystem is a successful action with a bad answer.
	Consistent string
}

// Satisfied reports whether the requested end state holds, whether or not this
// call produced it.
func (o RemediationOutcome) Satisfied() bool {
	switch o.Status {
	case "verified", "changed", "already_satisfied":
		return true
	default:
		return false
	}
}

// ErrInvalidReadiness is a typed validation error.
type ErrInvalidReadiness struct {
	Field  string
	Reason string
}

func (e ErrInvalidReadiness) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

// ErrPreparationRefused is returned when safety checks reject execution.
type ErrPreparationRefused struct {
	Reason string
}

func (e ErrPreparationRefused) Error() string { return "preparation refused: " + e.Reason }
