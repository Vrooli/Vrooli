// Package sourcebuild owns the developer source-build path: inspect an exact
// Git source without executing it, require an explicit execution review, build
// a scenario package through the existing supported builder owner inside
// workspace-sandbox protected isolation, and verify/sign it through the existing
// desktop-component and release authority owners. It never executes downloaded
// source on the host and never treats a repository's own metadata as
// authorization or as proof of readiness.
package sourcebuild

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	SchemaVersion = "1"

	CandidateDesktopContract = "deployment-manager.sourcebuild.desktop-candidate/v2"

	TargetPackage = "package"
	TargetDesktop = "desktop"

	SourceSnapshotPinned = "pinned-git-commit"

	StatusInspected                 = "inspected"
	StatusArtifactVerified          = "artifact_verified"
	StatusStagedNeedsReleaseSigning = "staged_needs_release_signing"
	StatusCandidateValidated        = "candidate_validated"
	CandidateStatusValidated        = "validated"
	CandidateStatusVerified         = "verified"
	OutstandingReleaseSigning       = "release_signing"
	OutstandingNativeStartupProof   = "native_startup_proof"
	RequirementGit                  = "git"
	RequirementWorkspaceSandbox     = "workspace-sandbox"
	RequirementBuilderToolchain     = "builder-toolchain"
	RequirementReleaseSigning       = "release-signing"
	RequirementTrustAnchor          = "trust-anchor"
	RequirementNativeStartupProof   = "native-startup-proof"
)

const (
	CodeInvalidRequest          = "invalid_request"
	CodeUnauthorized            = "unauthorized"
	CodeUnsupportedLocation     = "unsupported_location"
	CodeUnsafeSource            = "unsafe_source"
	CodeReferenceChanged        = "reference_changed"
	CodePrerequisitesMissing    = "prerequisites_missing"
	CodeAcquisitionFailed       = "acquisition_failed"
	CodeBuildFailed             = "build_failed"
	CodeExecutionReviewRequired = "execution_review_required"
	CodeExecutionReviewMismatch = "execution_review_mismatch"
	CodeSigningFailed           = "signing_failed"
	CodeVerificationFailed      = "verification_failed"
)

// Request is the exact operator request. Scenario and Repository (with a
// supported location) are required. Version is optional: when omitted,
// inspection resolves the exact version from the pinned scenario manifest;
// when supplied it must be an exact semantic version matching that manifest.
// Branch, Tag or Commit optionally choose exactly one reference, and none means
// the repository default. Commit must be a full 40- or 64-character lowercase
// Git object ID; it is always checked out as that exact commit rather than a
// moving ref. ExecutionReviewSHA256 is required for Build and must equal the
// review digest returned by Inspect; it is omitted from normalized requests
// and review digests.
type Request struct {
	Scenario              string `json:"scenario"`
	Version               string `json:"version"`
	Repository            string `json:"repository"`
	Branch                string `json:"branch,omitempty"`
	Tag                   string `json:"tag,omitempty"`
	Commit                string `json:"commit,omitempty"`
	Target                string `json:"target,omitempty"`
	Platform              string `json:"platform,omitempty"`
	ExecutionReviewSHA256 string `json:"execution_review_sha256,omitempty"`
}

// Inspection is the non-executing source inspection and the explicit execution
// review that a Build must echo. The digest binds the normalized request, the
// validated location, the resolved reference/commit, the pinned tree digests and
// the build plan.
type Inspection struct {
	SchemaVersion   string            `json:"schema_version"`
	Status          string            `json:"status"`
	ReviewSHA256    string            `json:"review_sha256"`
	Request         Request           `json:"request"`
	Repository      RepositoryReceipt `json:"repository"`
	Source          SourceReceipt     `json:"source"`
	Plan            BuildPlan         `json:"plan"`
	Requirements    []Requirement     `json:"requirements"`
	ExecutionReview bool              `json:"execution_reviewed"`
}

// BuildPlan is the deterministic plan shown during inspection and executed only
// after the review digest is echoed. It names the existing owners used; it never
// embeds host paths or credentials.
type BuildPlan struct {
	Target               string `json:"target"`
	Platform             string `json:"platform,omitempty"`
	OS                   string `json:"os"`
	Arch                 string `json:"arch"`
	Builder              string `json:"builder"`
	Packaging            string `json:"packaging"`
	Signing              string `json:"signing"`
	RequiresStartupProof bool   `json:"requires_startup_proof"`
}

// Requirement is one prerequisite or trust component with current availability.
// Availability is part of the explicit execution review digest.
type Requirement struct {
	ID        string `json:"id"`
	Satisfied bool   `json:"satisfied"`
	Detail    string `json:"detail,omitempty"`
}

// BindRequest imports an already-signed release as content, never as a server
// path. The signed entry and archive are validated against the exact pinned
// source artifact and the configured publisher anchor before binding.
type BindRequest struct {
	Scenario              string          `json:"scenario"`
	Version               string          `json:"version"`
	Repository            string          `json:"repository"`
	Branch                string          `json:"branch,omitempty"`
	Tag                   string          `json:"tag,omitempty"`
	Commit                string          `json:"commit,omitempty"`
	Target                string          `json:"target,omitempty"`
	Platform              string          `json:"platform,omitempty"`
	ExecutionReviewSHA256 string          `json:"execution_review_sha256"`
	EntrySigned           json.RawMessage `json:"entry_signed"`
	ComponentArchiveB64   string          `json:"component_archive_base64"`
	// Startup is the content of a qualified started.json produced by the
	// trusted desktop startup checker for this exact staged package. It is
	// verified against the exact pinned source stage before attachment.
	Startup json.RawMessage `json:"startup,omitempty"`
}

// StageTransferRequest asks for the exact content of one verified signed stage
// through an opaque handle issued by Bind. It accepts no path or arbitrary
// digest: every expected field is rechecked against the stored grant, binding
// and on-disk proof before any bytes are returned.
type StageTransferRequest struct {
	StageHandle           string `json:"stage_handle"`
	ExecutionReviewSHA256 string `json:"execution_review_sha256"`
	ArtifactSHA256        string `json:"artifact_sha256"`
	ArtifactSizeBytes     int64  `json:"artifact_size_bytes"`
	EntryName             string `json:"entry_name"`
	EntrySHA256           string `json:"entry_sha256"`
	StartupProof          bool   `json:"startup_proof"`
}

// StageTransferResponse carries only verified signed package content and its
// exact identity. No server paths are present.
type StageTransferResponse struct {
	SchemaVersion          string          `json:"schema_version"`
	StageHandle            string          `json:"stage_handle"`
	ExecutionReviewSHA256  string          `json:"execution_review_sha256"`
	Scenario               string          `json:"scenario"`
	Version                string          `json:"version"`
	Target                 string          `json:"target"`
	Platform               string          `json:"platform,omitempty"`
	ArtifactSHA256         string          `json:"artifact_sha256"`
	ArtifactSizeBytes      int64           `json:"artifact_size_bytes"`
	EntryName              string          `json:"entry_name"`
	EntrySHA256            string          `json:"entry_sha256"`
	StartupProof           bool            `json:"startup_proof"`
	EntrySigned            json.RawMessage `json:"entry_signed"`
	ComponentArchiveBase64 string          `json:"component_archive_base64"`
	Startup                json.RawMessage `json:"startup,omitempty"`
}

func (r BindRequest) sourceRequest() Request {
	return Request{
		Scenario: r.Scenario, Version: r.Version, Repository: r.Repository,
		Branch: r.Branch, Tag: r.Tag, Commit: r.Commit, Target: r.Target, Platform: r.Platform,
		ExecutionReviewSHA256: r.ExecutionReviewSHA256,
	}
}

// Receipt is the durable, self-describing result of one source build or bound
// signed release. It never carries server-local paths.
type Receipt struct {
	SchemaVersion         string            `json:"schema_version"`
	Status                string            `json:"status"`
	ExecutionReviewSHA256 string            `json:"execution_review_sha256"`
	Scenario              string            `json:"scenario"`
	Version               string            `json:"version"`
	Target                string            `json:"target"`
	Platform              string            `json:"platform,omitempty"`
	Repository            RepositoryReceipt `json:"repository"`
	Source                SourceReceipt     `json:"source"`
	Artifact              ArtifactReceipt   `json:"artifact"`
	Isolation             IsolationReceipt  `json:"isolation"`
	Outstanding           []string          `json:"outstanding,omitempty"`
	Candidate             *CandidateSource  `json:"candidate,omitempty"`
	StageHandle           string            `json:"stage_handle,omitempty"`
}

type RepositoryReceipt struct {
	Location  LocationReceipt  `json:"location"`
	Reference ReferenceReceipt `json:"reference"`
	Commit    string           `json:"commit"`
}

type LocationReceipt struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type ReferenceReceipt struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type SourceReceipt struct {
	Snapshot              string `json:"snapshot"`
	ContentManifestSHA256 string `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string `json:"scenario_tree_sha256"`
	ScenarioRoot          string `json:"scenario_root"`
	FileCount             int    `json:"file_count"`
	ScenarioVersion       string `json:"scenario_version"`
}

type ArtifactReceipt struct {
	Kind        string        `json:"kind"`
	Name        string        `json:"name"`
	SHA256      string        `json:"sha256"`
	SizeBytes   int64         `json:"size_bytes"`
	EntryName   string        `json:"entry_name"`
	EntrySHA256 string        `json:"entry_sha256"`
	Signed      bool          `json:"signed"`
	App         ArtifactEntry `json:"app"`
}

type ArtifactEntry struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	SHA256       string `json:"sha256"`
	TreeSHA256   string `json:"tree_sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	Signed       bool   `json:"signed"`
	StartupProof bool   `json:"startup_proof"`
}

type IsolationReceipt struct {
	Kind         string   `json:"kind"`
	SandboxID    string   `json:"sandbox_id,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	Level        string   `json:"level,omitempty"`
	Enforcements []string `json:"enforcements,omitempty"`
}

// CandidateSource is the integration point for packaging candidate intake. It
// binds a validated desktop app package to the exact pinned source. A candidate
// is only "verified" when its signed entry and native startup proof are valid.
type CandidateSource struct {
	Contract              string   `json:"contract"`
	Status                string   `json:"status"`
	Scenario              string   `json:"scenario"`
	Version               string   `json:"version"`
	Platform              string   `json:"platform"`
	SourceSnapshot        string   `json:"source_snapshot"`
	SourceCommit          string   `json:"source_commit"`
	ContentManifestSHA256 string   `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string   `json:"scenario_tree_sha256"`
	EntryName             string   `json:"entry_name"`
	EntrySHA256           string   `json:"entry_sha256"`
	PackageSHA256         string   `json:"package_sha256"`
	PackageBytes          int64    `json:"package_bytes"`
	Signed                bool     `json:"signed"`
	SignedVerified        bool     `json:"signed_verified"`
	StartupProof          bool     `json:"startup_proof"`
	Outstanding           []string `json:"outstanding,omitempty"`
}

// Stage is one stored, verified app package directory. EntryPath is
// entry.signed.json when Signed is true and entry.json otherwise.
type Stage struct {
	Dir         string
	EntryPath   string
	ArchivePath string
	Signed      bool
}

// Error is a typed refusal or prerequisite result. Code lets HTTP and CLI
// callers discriminate without parsing prose.
type Error struct {
	Code          string
	Message       string
	Prerequisites []string
	Err           error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil && e.Message != "" {
		return e.Message + ": " + e.Err.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func newError(code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

func newPrerequisite(missing ...string) *Error {
	prereqs := make([]string, 0, len(missing))
	for _, item := range missing {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			prereqs = append(prereqs, trimmed)
		}
	}
	message := "source build prerequisites are missing"
	if len(prereqs) > 0 {
		message = "source build prerequisites are missing: " + strings.Join(prereqs, "; ")
	}
	return &Error{Code: CodePrerequisitesMissing, Message: message, Prerequisites: prereqs}
}

// CodeOf extracts the typed code of an error, or an empty string.
func CodeOf(err error) string {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	return ""
}

// PrerequisitesOf extracts prerequisite strings from a typed error.
func PrerequisitesOf(err error) []string {
	var typed *Error
	if errors.As(err, &typed) {
		return append([]string(nil), typed.Prerequisites...)
	}
	return nil
}

func validateCommit(value string) error {
	if len(value) != 40 && len(value) != 64 {
		return fmt.Errorf("expected a full Git commit ID, got %q", value)
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return fmt.Errorf("expected a lowercase hexadecimal commit ID")
		}
	}
	return nil
}
