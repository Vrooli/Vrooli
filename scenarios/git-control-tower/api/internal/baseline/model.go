// Package baseline implements git-control-tower's durable regression baseline.
// A baseline owns no test artifacts: it pins exactly one comprehensive Test
// Genie run and records the immutable identities needed to compare that run
// with a later comprehensive run.
package baseline

import (
	"fmt"
	"strings"
	"time"

	lifecycleflow "git-control-tower/internal/baseline/lifecycleflow/flow"
	"git-control-tower/internal/git"
)

// SchemaVersion is the canonical on-disk manifest schema version.
const SchemaVersion = 2

// CaptureProfile is the Test Genie run shape used for every GCT baseline.
const CaptureProfile = "baseline"

// LifecycleStatus is the authoritative state of a baseline identity. Snapshot
// intents describe work; this record decides whether that work may publish a
// baseline.
type LifecycleStatus string

const (
	LifecycleCapturing LifecycleStatus = "capturing"
	LifecycleReady     LifecycleStatus = "ready"
	LifecycleFailed    LifecycleStatus = "failed"
	LifecycleDeleted   LifecycleStatus = "deleted"
)

// LifecycleRecord is stored separately from the immutable manifest so deletion
// remains durable evidence even after the manifest is gone. Generation is
// monotonic for one (scenario, branch, name) identity.
type LifecycleRecord struct {
	Scenario   string          `json:"scenario"`
	Branch     string          `json:"branch"`
	Name       string          `json:"name"`
	Generation int64           `json:"generation"`
	Status     LifecycleStatus `json:"status"`
	RunID      string          `json:"run_id,omitempty"`
	Error      string          `json:"error,omitempty"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// LifecycleEvent is a GCT-owned write to one durable baseline identity.
// Beginning another capture advances Generation; settlement never does.
type LifecycleEvent string

// LifecycleGenerationAny is used only by identity-wide actions such as a new
// capture admission or a delete against a legacy manifest. Capture settlement
// always names its exact generation.
const LifecycleGenerationAny int64 = -1

const (
	LifecycleBeginCapture      LifecycleEvent = "begin_capture"
	LifecycleReplaceCaptureRun LifecycleEvent = "replace_capture_run"
	LifecycleMarkReady         LifecycleEvent = "mark_ready"
	LifecycleMarkFailed        LifecycleEvent = "mark_failed"
	LifecycleMarkDeleted       LifecycleEvent = "mark_deleted"
)

// TransitionLifecycle is the pure owner for the durable baseline identity.
// A deleted row is a tombstone for its generation. A new capture may reopen
// the identity only by incrementing the generation; capture-run replacement
// stays within the generation and fences an older finalizer by RunID.
func TransitionLifecycle(current LifecycleRecord, event LifecycleEvent, expectedGeneration int64, expectedRunID, runID, message string, now time.Time) (LifecycleRecord, error) {
	if strings.TrimSpace(current.Scenario) == "" || strings.TrimSpace(current.Branch) == "" || strings.TrimSpace(current.Name) == "" {
		return current, fmt.Errorf("baseline lifecycle identity is required")
	}
	if expectedGeneration != LifecycleGenerationAny && current.Generation != expectedGeneration {
		return current, fmt.Errorf("baseline lifecycle generation changed from %d to %d", expectedGeneration, current.Generation)
	}
	if now.IsZero() {
		return current, fmt.Errorf("baseline lifecycle transition time is required")
	}
	flowState := lifecycleflow.State(current.Status)
	if current.Status == "" {
		flowState = lifecycleflow.StateAbsent
	}
	flowEvent, ok := map[LifecycleEvent]lifecycleflow.Event{
		LifecycleBeginCapture:      lifecycleflow.EventBeginCapture,
		LifecycleReplaceCaptureRun: lifecycleflow.EventReplaceRun,
		LifecycleMarkReady:         lifecycleflow.EventMarkReady,
		LifecycleMarkFailed:        lifecycleflow.EventMarkFailed,
		LifecycleMarkDeleted:       lifecycleflow.EventMarkDeleted,
	}[event]
	if !ok {
		return current, fmt.Errorf("unsupported baseline lifecycle event %q", event)
	}
	flowNext, err := lifecycleflow.TransitionBaselineIdentityLifecycle(flowState, flowEvent)
	if err != nil {
		return current, err
	}
	next := current
	switch event {
	case LifecycleBeginCapture:
		if strings.TrimSpace(runID) == "" {
			return current, fmt.Errorf("capture run id is required")
		}
		if current.Generation < 0 || current.Generation == int64(^uint64(0)>>1) {
			return current, fmt.Errorf("baseline lifecycle generation cannot advance")
		}
		if current.Status != LifecycleCapturing || current.RunID != strings.TrimSpace(runID) {
			next.Generation++
		}
		next.Status, next.RunID, next.Error = LifecycleStatus(flowNext), strings.TrimSpace(runID), ""
	case LifecycleReplaceCaptureRun:
		if current.Status != LifecycleCapturing {
			return current, fmt.Errorf("replace capture run requires capturing lifecycle, got %q", current.Status)
		}
		if expectedRunID == "" || (current.RunID != expectedRunID && current.RunID != runID) {
			return current, fmt.Errorf("capture lifecycle run changed from expected %q to %q", expectedRunID, current.RunID)
		}
		if strings.TrimSpace(runID) == "" {
			return current, fmt.Errorf("capture run id is required")
		}
		next.Status, next.RunID, next.Error = LifecycleStatus(flowNext), strings.TrimSpace(runID), strings.TrimSpace(message)
	case LifecycleMarkReady, LifecycleMarkFailed, LifecycleMarkDeleted:
		if current.Generation == 0 && event == LifecycleMarkDeleted {
			// A legacy manifest can be deleted before it has an owner record.
			next.Generation = 1
		}
		if next.Generation < 1 {
			return current, fmt.Errorf("baseline lifecycle must begin before %q", event)
		}
		if strings.TrimSpace(runID) != "" && current.Status != "" && strings.TrimSpace(current.RunID) != strings.TrimSpace(runID) {
			return current, fmt.Errorf("baseline lifecycle run changed from %q to %q", current.RunID, runID)
		}
		if strings.TrimSpace(runID) != "" {
			next.RunID = strings.TrimSpace(runID)
		}
		next.Status, next.Error = LifecycleStatus(flowNext), strings.TrimSpace(message)
	}
	next.UpdatedAt = now.UTC()
	if err := next.Validate(); err != nil {
		return current, err
	}
	return next, nil
}

// LifecycleAuditEntry records an operator-visible lifecycle repair decision.
// It is append-only evidence, separate from the current lifecycle state.
type LifecycleAuditEntry struct {
	Scenario   string    `json:"scenario"`
	Branch     string    `json:"branch"`
	Name       string    `json:"name"`
	Generation int64     `json:"generation"`
	Action     string    `json:"action"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

func (r LifecycleRecord) Validate() error {
	if strings.TrimSpace(r.Scenario) == "" || strings.TrimSpace(r.Branch) == "" || strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("baseline lifecycle identity is required")
	}
	if r.Generation < 1 {
		return fmt.Errorf("baseline lifecycle generation must be positive")
	}
	switch r.Status {
	case LifecycleCapturing, LifecycleReady, LifecycleFailed, LifecycleDeleted:
	default:
		return fmt.Errorf("invalid baseline lifecycle status %q", r.Status)
	}
	return nil
}

// Verdict is Test Genie's comparison classification. Changed is retained for
// advisory visual evidence; it never raises the process exit code.
type Verdict string

const (
	VerdictClean         Verdict = "clean"
	VerdictChanged       Verdict = "changed"
	VerdictRegression    Verdict = "regression"
	VerdictNewFailure    Verdict = "new-failure"
	VerdictPreexisting   Verdict = "preexisting"
	VerdictNotComparable Verdict = "not-comparable"
)

// RunAnchor is the single immutable Test Genie run referenced by a baseline.
// DescriptorSnapshotRef is deliberately opaque to GCT: it identifies the
// snapshot inside the owning run and is never a filesystem path.
type RunAnchor struct {
	RunID                           string    `json:"run_id"`
	CapturedAt                      time.Time `json:"captured_at"`
	CaptureProfile                  string    `json:"capture_profile"`
	TreeDigest                      string    `json:"tree_digest,omitempty"`
	PhaseSetDigest                  string    `json:"phase_set_digest,omitempty"`
	DescriptorSnapshotRef           string    `json:"descriptor_snapshot_ref,omitempty"`
	DescriptorSnapshotDigest        string    `json:"descriptor_snapshot_digest,omitempty"`
	DescriptorSnapshotSchemaVersion int       `json:"descriptor_snapshot_schema_version,omitempty"`
	EvidenceTier                    string    `json:"evidence_tier,omitempty"`
	SourceScope                     string    `json:"source_scope,omitempty"`
	SourceStable                    bool      `json:"source_stable"`
}

// MigrationInfo preserves honest diagnostics for a V1 manifest whose run can
// be anchored but whose newer descriptor/digest identities are unknowable.
type MigrationInfo struct {
	FromSchemaVersion int       `json:"from_schema_version"`
	MigratedAt        time.Time `json:"migrated_at"`
	// PinReconciledAt is written only after Test Genie has accepted the
	// baseline's idempotent retention owner. Keeping this checkpoint beside the
	// migrated manifest makes a crash between rewrite and pin safe to resume.
	PinReconciledAt time.Time `json:"pin_reconciled_at,omitempty"`
	DegradedReasons []string  `json:"degraded_reasons,omitempty"`
}

// BaselineManifest is stored under
// data/<repoID>/baselines/<scenario>/<branch>/<name>.json.
type BaselineManifest struct {
	Name          string         `json:"name"`
	Scenario      string         `json:"scenario"`
	Branch        string         `json:"branch"`
	CreatedAt     time.Time      `json:"created_at"`
	CreatedBy     string         `json:"created_by,omitempty"`
	Git           git.State      `json:"git"`
	Run           RunAnchor      `json:"run"`
	Migration     *MigrationInfo `json:"migration,omitempty"`
	SchemaVersion int            `json:"schema_version"`
}

// RunID returns the baseline's sole Test Genie run identity.
func (m BaselineManifest) RunID() string { return m.Run.RunID }

// Validate enforces the single-run invariant before persistence. The scoped
// fields are additive: historical V2 manifests remain readable.
func (m BaselineManifest) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("baseline name is required")
	}
	if strings.TrimSpace(m.Scenario) == "" {
		return fmt.Errorf("scenario is required")
	}
	if strings.TrimSpace(m.Branch) == "" {
		return fmt.Errorf("branch is required")
	}
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported baseline schema version %d", m.SchemaVersion)
	}
	if strings.TrimSpace(m.Run.RunID) == "" {
		return fmt.Errorf("baseline run id is required")
	}
	if m.Run.CaptureProfile != CaptureProfile {
		return fmt.Errorf("baseline capture profile must be %q", CaptureProfile)
	}
	if m.Migration == nil {
		return m.Run.validateIdentity()
	}
	return nil
}

func (run RunAnchor) validateIdentity() error {
	if run.TreeDigest == "" || run.PhaseSetDigest == "" {
		return fmt.Errorf("new baseline requires tree and phase-set digests")
	}
	if run.DescriptorSnapshotRef == "" || run.DescriptorSnapshotDigest == "" || run.DescriptorSnapshotSchemaVersion == 0 {
		return fmt.Errorf("new baseline requires descriptor snapshot identity")
	}
	return nil
}
