// Package sourcebuild owns the developer source-build path: validate an exact
// request, acquire a Git repository at a pinned commit into an isolated
// workspace, inspect the pinned tree, and build a scenario source package
// through the platform's managed execution isolation. It never executes
// downloaded source on the host and never treats a repository's own metadata
// as authorization or as proof of readiness.
package sourcebuild

import (
	"errors"
	"fmt"
	"strings"
)

const (
	SchemaVersion           = "1"
	CandidateSourceContract = "deployment-manager.sourcebuild.candidate-source/v1"

	TargetPackage = "package"
	TargetDesktop = "desktop"

	SourceSnapshotPinned = "pinned-git-commit"

	StatusSourceBuilt       = "source_built"
	CandidatePreparedIntake = "prepared_for_intake"
)

const (
	CodeInvalidRequest       = "invalid_request"
	CodeUnauthorized         = "unauthorized"
	CodeUnsupportedLocation  = "unsupported_location"
	CodeUnsafeSource         = "unsafe_source"
	CodeReferenceChanged     = "reference_changed"
	CodePrerequisitesMissing = "prerequisites_missing"
	CodeAcquisitionFailed    = "acquisition_failed"
	CodeBuildFailed          = "build_failed"
)

// Request is the exact operator request. Version, Scenario, Repository and a
// supported repository location are always required; Branch or Tag optionally
// choose a reference, and neither means the repository default.
type Request struct {
	Scenario   string `json:"scenario"`
	Version    string `json:"version"`
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	Tag        string `json:"tag,omitempty"`
	Target     string `json:"target,omitempty"`
	Platform   string `json:"platform,omitempty"`
}

// Receipt is the durable, self-describing result of one source build. It is
// also the integration contract consumed by packaging candidate intake.
type Receipt struct {
	SchemaVersion string            `json:"schema_version"`
	Status        string            `json:"status"`
	Scenario      string            `json:"scenario"`
	Version       string            `json:"version"`
	Target        string            `json:"target"`
	Repository    RepositoryReceipt `json:"repository"`
	Source        SourceReceipt     `json:"source"`
	Artifact      ArtifactReceipt   `json:"artifact"`
	Isolation     IsolationReceipt  `json:"isolation"`
	Candidate     *CandidateSource  `json:"candidate,omitempty"`
	Prerequisites []string          `json:"prerequisites,omitempty"`

	// ArtifactPath is the owner-local path of the stored artifact. It is
	// intentionally never serialized across the API or CLI boundary.
	ArtifactPath string `json:"-"`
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
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

type IsolationReceipt struct {
	Kind         string   `json:"kind"`
	SandboxID    string   `json:"sandbox_id,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	Level        string   `json:"level,omitempty"`
	Enforcements []string `json:"enforcements,omitempty"`
}

// CandidateSource is the concise integration point for packaging candidate
// intake. It binds the built source package to the exact pinned commit and
// content manifests; it does not claim a candidate artifact exists yet.
type CandidateSource struct {
	Contract              string `json:"contract"`
	Status                string `json:"status"`
	Scenario              string `json:"scenario"`
	Version               string `json:"version"`
	SourceSnapshot        string `json:"source_snapshot"`
	SourceCommit          string `json:"source_commit"`
	ContentManifestSHA256 string `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string `json:"scenario_tree_sha256"`
	SourcePackageSHA256   string `json:"source_package_sha256"`
	SourcePackageBytes    int64  `json:"source_package_bytes"`
	Platform              string `json:"platform"`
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
