// Package gitsource owns the app-facing Git flow into the library. It keeps
// repository locators private, asks deployment-manager to inspect and build an
// explicitly reviewed pinned commit, and only hands a verified signed package
// to the existing shared package planner.
package gitsource

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const (
	RepositoryOfficial = "official"
	RepositoryPersonal = "personal"

	ReferenceDefault = "default"
	ReferenceBranch  = "branch"
	ReferenceTag     = "tag"
	ReferenceCommit  = "commit"

	TargetPackage = "package"
	TargetDesktop = "desktop"

	StatusInspected                 = "inspected"
	StatusArtifactVerified          = "artifact_verified"
	StatusStagedNeedsReleaseSigning = "staged_needs_release_signing"
	StatusCandidateValidated        = "candidate_validated"

	OfficialRepository = "https://github.com/Vrooli/Vrooli.git"
)

// Error is a typed refusal with an optional machine code. Messages never carry
// repository locators, URL credentials or host paths.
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
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func refuse(code, message string) *Error { return &Error{Code: code, Message: message} }

func prerequisites(missing ...string) *Error {
	clean := make([]string, 0, len(missing))
	for _, item := range missing {
		if item = strings.TrimSpace(item); item != "" {
			clean = append(clean, item)
		}
	}
	message := "Source builds are not available on this computer yet."
	if len(clean) > 0 {
		message = "Source builds need tools this computer does not have yet: " + strings.Join(clean, "; ") + ". Nothing was installed."
	}
	return &Error{Code: "prerequisites_missing", Message: message, Prerequisites: clean}
}

// ProducerRequest is the exact wire shape accepted by deployment-manager's
// source-build owner. Branch, Tag and Commit are mutually exclusive; Commit is
// always a full lowercase 40- or 64-character object ID.
type ProducerRequest struct {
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

// BindRequest imports an already-signed matching release as content only. It
// never accepts or returns server-local paths and never signs anything.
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
	Startup               json.RawMessage `json:"startup,omitempty"`
}

type Location struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type Reference struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Commit string `json:"-"`
}

type Repository struct {
	Location  Location  `json:"location"`
	Reference Reference `json:"reference"`
	Commit    string    `json:"commit"`
}

type Source struct {
	Snapshot              string `json:"snapshot"`
	ContentManifestSHA256 string `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string `json:"scenario_tree_sha256"`
	ScenarioRoot          string `json:"scenario_root"`
	FileCount             int    `json:"file_count"`
	ScenarioVersion       string `json:"scenario_version"`
}

type Plan struct {
	Target               string `json:"target"`
	Platform             string `json:"platform,omitempty"`
	OS                   string `json:"os"`
	Arch                 string `json:"arch"`
	Builder              string `json:"builder"`
	Packaging            string `json:"packaging"`
	Signing              string `json:"signing"`
	RequiresStartupProof bool   `json:"requires_startup_proof"`
}

type Requirement struct {
	ID        string `json:"id"`
	Satisfied bool   `json:"satisfied"`
	Detail    string `json:"detail,omitempty"`
}

type Inspection struct {
	SchemaVersion   string          `json:"schema_version"`
	Status          string          `json:"status"`
	ReviewSHA256    string          `json:"review_sha256"`
	Request         ProducerRequest `json:"request"`
	Repository      Repository      `json:"repository"`
	Source          Source          `json:"source"`
	Plan            Plan            `json:"plan"`
	Requirements    []Requirement   `json:"requirements"`
	ExecutionReview bool            `json:"execution_reviewed"`
}

type ArtifactApp struct {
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

type Artifact struct {
	Kind        string      `json:"kind"`
	Name        string      `json:"name"`
	SHA256      string      `json:"sha256"`
	SizeBytes   int64       `json:"size_bytes"`
	EntryName   string      `json:"entry_name"`
	EntrySHA256 string      `json:"entry_sha256"`
	Signed      bool        `json:"signed"`
	App         ArtifactApp `json:"app"`
}

type Isolation struct {
	Kind         string   `json:"kind"`
	SandboxID    string   `json:"sandbox_id,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	Level        string   `json:"level,omitempty"`
	Enforcements []string `json:"enforcements,omitempty"`
}

type Candidate struct {
	Contract       string   `json:"contract"`
	Status         string   `json:"status"`
	Scenario       string   `json:"scenario"`
	Version        string   `json:"version"`
	Platform       string   `json:"platform"`
	SourceCommit   string   `json:"source_commit"`
	EntryName      string   `json:"entry_name"`
	EntrySHA256    string   `json:"entry_sha256"`
	PackageSHA256  string   `json:"package_sha256"`
	PackageBytes   int64    `json:"package_bytes"`
	Signed         bool     `json:"signed"`
	SignedVerified bool     `json:"signed_verified"`
	StartupProof   bool     `json:"startup_proof"`
	Outstanding    []string `json:"outstanding,omitempty"`
}

type Receipt struct {
	SchemaVersion         string     `json:"schema_version"`
	Status                string     `json:"status"`
	ExecutionReviewSHA256 string     `json:"execution_review_sha256"`
	Scenario              string     `json:"scenario"`
	Version               string     `json:"version"`
	Target                string     `json:"target"`
	Platform              string     `json:"platform,omitempty"`
	Repository            Repository `json:"repository"`
	Source                Source     `json:"source"`
	Artifact              Artifact   `json:"artifact"`
	Isolation             Isolation  `json:"isolation"`
	Outstanding           []string   `json:"outstanding,omitempty"`
	Candidate             *Candidate `json:"candidate,omitempty"`
	StageHandle           string     `json:"stage_handle,omitempty"`
}

// StageRequest asks deployment-manager for one verified signed stage by its
// opaque, single-use handle. It carries no path and no arbitrary digest.
type StageRequest struct {
	StageHandle           string `json:"stage_handle"`
	ExecutionReviewSHA256 string `json:"execution_review_sha256"`
	ArtifactSHA256        string `json:"artifact_sha256"`
	ArtifactSizeBytes     int64  `json:"artifact_size_bytes"`
	EntryName             string `json:"entry_name"`
	EntrySHA256           string `json:"entry_sha256"`
	StartupProof          bool   `json:"startup_proof"`
}

// StageContent is the content-only verified signed stage returned by the
// producer. It never contains server paths.
type StageContent struct {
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

// Client is the narrow producer contract owned by deployment-manager.
type Client interface {
	Inspect(ctx context.Context, request ProducerRequest) (Inspection, error)
	Build(ctx context.Context, request ProducerRequest) (Receipt, error)
	Bind(ctx context.Context, request BindRequest) (Receipt, error)
	Stage(ctx context.Context, request StageRequest) (StageContent, error)
}

// Planner is the existing shared library plan flow. It receives the private
// locator only on the server side and returns an opaque review handle.
type Planner interface {
	PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error)
}

// StagePackage is one verified signed package handed to the onboarding-owned
// package store. The store rechecks publisher, identity, digest, size and
// startup attestation before writing an internal stage path.
type StagePackage struct {
	StageHandle           string
	ExecutionReviewSHA256 string
	Scenario              string
	Version               string
	Target                string
	Platform              string
	Digest                string
	SizeBytes             int64
	EntryName             string
	EntrySHA256           string
	Signed                bool
	StartupProof          bool
	App                   ArtifactApp
	EntrySigned           []byte
	Archive               []byte
	Startup               []byte
}

// PackageStore prepares a bounded onboarding-owned package stage from the
// verified source build. It must refuse unsigned or digest-mismatched stages.
type PackageStore interface {
	Prepare(ctx context.Context, stage StagePackage) (string, error)
}

type InspectRequest struct {
	Target         string
	RepositoryKind string
	Repository     string
	Branch         string
	Tag            string
	Commit         string
	Scenario       string
	Version        string
	BuildTarget    string
	Platform       string
}

type InspectionView struct {
	RepositoryKind string
	Reference      Reference
	Source         Source
	Plan           Plan
	Requirements   []Requirement
	Trust          string
	Isolation      string
}

type InspectResult struct {
	ReviewHandle string
	Inspection   InspectionView
}

type ExecuteResult struct {
	Status        string
	PackageHandle string
	AppID         string
	AppName       string
	Version       string
	Reference     Reference
	Artifact      Artifact
	Isolation     string
	Outstanding   []string
	Trust         string
	Guidance      string
	Requirements  []Requirement
}

type PlanResult struct {
	PlanID            string
	AppID             string
	AppName           string
	Version           string
	SourceFingerprint string
}

type Config struct {
	Client     Client
	Planner    Planner
	Packages   PackageStore
	StateDir   func(context.Context) (string, error)
	Now        func() time.Time
	ReviewTTL  time.Duration
	PackageTTL time.Duration
}
