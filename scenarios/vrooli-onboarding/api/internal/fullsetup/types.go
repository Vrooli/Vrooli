// Package fullsetup owns the current-account signed full/default/developer
// local installation review, confirmation and readiness. It accepts only
// server-configured source ids and closed selection fields; it never accepts a
// path, key, URL or flag from the browser. The releaseinstall owner owns the
// signed release verification, acquisition, install and file checks.
package fullsetup

import (
	"context"
	"fmt"
)

const (
	SchemaVersion = 1
	Operation     = "full_setup"

	RecoveryStateNone     = "none"
	RecoveryStateRetained = "retained"
	RecoveryStatePending  = "pending"
	RecoveryStateProblem  = "problem"

	RecoveryProblemTransitionRecordUnreadable  = "transition-record-unreadable"
	RecoveryProblemTransitionHistoryUnreadable = "transition-history-unreadable"
	RecoveryProblemRetainedUnavailable         = "retained-generation-unavailable"
	RecoveryProblemRetainedUnreadable          = "retained-generation-unreadable"

	ProfileDevelopment = "development"
	ProfileProduction  = "production"

	StateFresh      = "fresh"
	StateRecovering = "recovering"
	StateRepairing  = "repairing"
	StateBlocked    = "blocked"
)

// Source is a server-configured signed release location. Either ReleaseURL or
// Files is set, never both and never from browser input.
type Source struct {
	ID         string
	Name       string
	Detail     string
	ReleaseURL string
	Files      string
}

// Request is the closed review/confirm selection.
type Request struct {
	SourceID    string
	Version     string
	Revision    string
	Publisher   string
	Profile     string
	NoResources bool
	RunSetup    bool
}

type Target struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

type Release struct {
	Version        string   `json:"version"`
	Revision       string   `json:"revision"`
	Channel        string   `json:"channel"`
	Dirty          bool     `json:"dirty"`
	BuiltAt        string   `json:"built_at"`
	SourceDigest   string   `json:"source_digest"`
	Publisher      string   `json:"publisher"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	Targets        []string `json:"targets"`
}

type Location struct {
	SourceID   string `json:"source_id"`
	ReleaseURL string `json:"release_url"`
	Files      string `json:"files"`
	InstallDir string `json:"install_dir"`
	SourceDir  string `json:"source_dir"`
}

type Selection struct {
	Profile               string   `json:"profile"`
	Environment           string   `json:"environment"`
	InstallSource         bool     `json:"install_source"`
	InstallNodeBundle     bool     `json:"install_node_bundle"`
	ResourceArtifacts     bool     `json:"resource_artifacts"`
	RunSetup              bool     `json:"run_setup"`
	BootstrapTools        []string `json:"bootstrap_tools"`
	SkipGeneratedPackages bool     `json:"skip_generated_packages"`
	SkipScenarioCLIs      bool     `json:"skip_scenario_clis"`
	SkipResourceArtifacts bool     `json:"skip_resource_artifacts"`
}

type Acquisition struct {
	AcquiredBytes uint64 `json:"acquired_bytes"`
	DownloadBytes uint64 `json:"download_bytes"`
	LocalBytes    uint64 `json:"local_bytes"`
	ReuseBytes    uint64 `json:"reuse_bytes"`
	TotalBytes    uint64 `json:"total_bytes"`
}

type Volume struct {
	ID           string   `json:"id"`
	Uses         []string `json:"uses"`
	Drive        string   `json:"drive"`
	FreeBytes    uint64   `json:"free_bytes"`
	PeakBytes    uint64   `json:"peak_bytes"`
	ReserveBytes uint64   `json:"reserve_bytes"`
}

type Unknown struct {
	Item string `json:"item"`
	Why  string `json:"why"`
}

type Footprint struct {
	SourceArchiveBytes  uint64    `json:"source_archive_bytes"`
	SourceExpandedBytes uint64    `json:"source_expanded_bytes"`
	InstalledBytes      uint64    `json:"installed_bytes"`
	ReserveBytes        uint64    `json:"reserve_bytes"`
	Volumes             []Volume  `json:"volumes"`
	Unknowns            []Unknown `json:"unknowns"`
}

type Dependency struct {
	Name            string `json:"name"`
	RequiredBy      string `json:"required_by"`
	Present         bool   `json:"present"`
	Detail          string `json:"detail"`
	RequiredVersion string `json:"required_version"`
}

type ApprovalBoundary struct {
	Code                     string `json:"code"`
	Scope                    string `json:"scope"`
	Detail                   string `json:"detail"`
	Included                 bool   `json:"included"`
	RequiresSeparateApproval bool   `json:"requires_separate_approval"`
}

type Removal struct {
	Owner            string   `json:"owner"`
	Compatible       bool     `json:"compatible"`
	MissingOwnership []string `json:"missing_ownership"`
	Detail           string   `json:"detail"`
	SeparateApproval bool     `json:"separate_approval"`
	KeepsAppData     bool     `json:"keeps_app_data"`
}

type Blocker struct {
	Code        string `json:"code"`
	Detail      string `json:"detail"`
	Owner       string `json:"owner"`
	Recoverable bool   `json:"recoverable"`
}

type Plan struct {
	SchemaVersion      int                `json:"schema_version"`
	Operation          string             `json:"operation"`
	Supported          bool               `json:"supported"`
	Release            Release            `json:"release"`
	Target             Target             `json:"target"`
	Account            string             `json:"account"`
	Profile            string             `json:"profile"`
	Location           Location           `json:"location"`
	Selection          Selection          `json:"selection"`
	Acquisition        Acquisition        `json:"acquisition"`
	Footprint          Footprint          `json:"footprint"`
	Dependencies       []Dependency       `json:"dependencies"`
	ApprovalBoundaries []ApprovalBoundary `json:"approval_boundaries"`
	Removal            Removal            `json:"removal"`
	State              string             `json:"state"`
	Blockers           []Blocker          `json:"blockers,omitempty"`
	ReviewSHA256       string             `json:"review_sha256,omitempty"`
}

type Result struct {
	InstallDir  string  `json:"install_dir"`
	BinaryPath  string  `json:"binary_path"`
	SourceRoot  string  `json:"source_root"`
	ReceiptPath string  `json:"receipt_path"`
	Release     Release `json:"release"`
}

type Outcome struct {
	Plan          Plan      `json:"plan"`
	Result        Result    `json:"result"`
	ReceiptPath   string    `json:"receipt_path"`
	SetupRan      bool      `json:"setup_ran"`
	SetupExitCode int       `json:"setup_exit_code"`
	Verification  Readiness `json:"verification"`
	Complete      bool      `json:"complete"`
	Message       string    `json:"message"`
}

type GenerationRef struct {
	ManifestSHA256   string `json:"manifest_sha256"`
	Version          string `json:"version"`
	Revision         string `json:"revision"`
	Channel          string `json:"channel"`
	SourceDigest     string `json:"source_digest"`
	Publisher        string `json:"publisher"`
	Profile          string `json:"profile"`
	Target           Target `json:"target"`
	SourceTreeDigest string `json:"source_tree_digest"`
	Bytes            uint64 `json:"bytes"`
	SnapshotSHA256   string `json:"snapshot_sha256"`
}

type TransitionPlan struct {
	SchemaVersion      int                `json:"schema_version"`
	Operation          string             `json:"operation"`
	Supported          bool               `json:"supported"`
	State              string             `json:"state"`
	From               Release            `json:"from"`
	Release            Release            `json:"release"`
	Target             Target             `json:"target"`
	Account            string             `json:"account"`
	Profile            string             `json:"profile"`
	Location           Location           `json:"location"`
	Selection          Selection          `json:"selection"`
	Acquisition        Acquisition        `json:"acquisition"`
	Footprint          Footprint          `json:"footprint"`
	Dependencies       []Dependency       `json:"dependencies"`
	ApprovalBoundaries []ApprovalBoundary `json:"approval_boundaries"`
	CurrentGeneration  GenerationRef      `json:"current_generation"`
	RetainedGeneration GenerationRef      `json:"retained_generation"`
	Blockers           []Blocker          `json:"blockers,omitempty"`
	ReviewSHA256       string             `json:"review_sha256,omitempty"`
}

type TransitionOutcome struct {
	Plan         TransitionPlan `json:"plan"`
	Result       Result         `json:"result"`
	ReceiptPath  string         `json:"receipt_path"`
	Verification Readiness      `json:"verification"`
	Complete     bool           `json:"complete"`
	Message      string         `json:"message"`
}

type Check struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	OK       bool   `json:"ok"`
	Detail   string `json:"detail"`
}

type Readiness struct {
	SchemaVersion       int                `json:"schema_version"`
	State               string             `json:"state"`
	FullHost            bool               `json:"full_host"`
	Ready               bool               `json:"ready"`
	Account             string             `json:"account"`
	Version             string             `json:"version"`
	Revision            string             `json:"revision"`
	Channel             string             `json:"channel"`
	SourceDigest        string             `json:"source_digest"`
	Profile             string             `json:"profile"`
	InstallDir          string             `json:"install_dir"`
	BinaryPath          string             `json:"binary_path"`
	SourceRoot          string             `json:"source_root"`
	ReceiptPath         string             `json:"receipt_path"`
	Checks              []Check            `json:"checks"`
	Dependencies        []Dependency       `json:"dependencies"`
	MissingDependencies []string           `json:"missing_dependencies"`
	ApprovalBoundaries  []ApprovalBoundary `json:"approval_boundaries"`
	Removal             Removal            `json:"removal"`
	Blockers            []Blocker          `json:"blockers"`
	Message             string             `json:"message"`
}

type RecoveryStatus struct {
	SchemaVersion     int    `json:"schema_version"`
	State             string `json:"state"`
	Pending           bool   `json:"pending"`
	PendingOperation  string `json:"pending_operation,omitempty"`
	RollbackAvailable bool   `json:"rollback_available"`
	Problem           string `json:"problem,omitempty"`
}

type Inspection struct {
	Supported bool
	Target    Target
	Detail    string
	Readiness Readiness
	Recovery  RecoveryStatus
}

// Driver is the local release authority. Production uses internal/releaseinstall.
type Driver interface {
	Sources() []Source
	Inspect(ctx context.Context) (Inspection, error)
	Review(ctx context.Context, request Request) (Plan, error)
	Confirm(ctx context.Context, request Request, reviewSHA256 string) (Outcome, error)
	Verify(ctx context.Context) (Readiness, error)
	ReviewUpgrade(ctx context.Context, request Request) (TransitionPlan, error)
	ConfirmUpgrade(ctx context.Context, request Request, reviewSHA256 string) (TransitionOutcome, error)
	ReviewRollback(ctx context.Context) (TransitionPlan, error)
	ConfirmRollback(ctx context.Context, reviewSHA256 string) (TransitionOutcome, error)
}

type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

type RefusedError struct {
	Message string
	Cause   error
}

func (e *RefusedError) Error() string { return e.Message }
func (e *RefusedError) Unwrap() error { return e.Cause }

// UnavailableError means the genuine compiled release authority is missing or
// cannot be used. There is no fallback authority.
type UnavailableError struct {
	Message string
	Cause   error
}

func (e *UnavailableError) Error() string { return e.Message }
func (e *UnavailableError) Unwrap() error { return e.Cause }

func invalid(format string, args ...any) error {
	return &InvalidError{Message: fmt.Sprintf(format, args...)}
}
