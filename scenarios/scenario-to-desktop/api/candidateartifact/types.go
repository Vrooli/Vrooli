package candidateartifact

import (
	"context"
	"io"
	"time"

	"scenario-to-desktop-api/artifactcustody"
)

// CandidateIntent is the immutable pre-build identity issued by Deployment
// Manager. It deliberately has no artifact manifest digest: those bytes do
// not exist until S2D finishes materialization.
type CandidateIntent struct {
	CandidateIntentID      string                                 `json:"candidate_intent_id"`
	Scenario               string                                 `json:"scenario"`
	ProfileID              string                                 `json:"profile_id"`
	CandidateCommit        string                                 `json:"candidate_commit"`
	Targets                []TargetIdentity                       `json:"targets"`
	Channel                string                                 `json:"channel"`
	PolicyVersion          int32                                  `json:"policy_version"`
	DestinationRevisionID  string                                 `json:"destination_revision_id"`
	AuthorizationEpoch     uint64                                 `json:"authorization_epoch"`
	SourceReleaseDigest    string                                 `json:"source_release_digest"`
	ProfileRevision        string                                 `json:"profile_revision"`
	PolicyDigest           string                                 `json:"policy_digest"`
	ExpectedLinuxSignerRef string                                 `json:"expected_linux_signer_ref,omitempty"`
	ExpectedSignerRef      string                                 `json:"expected_signer_ref,omitempty"`
	InstallationScopes     []string                               `json:"installation_scopes,omitempty"`
	CapabilityDeclaration  *artifactcustody.CapabilityDeclaration `json:"capability_declaration,omitempty"`
}

func (i CandidateIntent) SignerRef() string {
	if i.ExpectedSignerRef != "" {
		return i.ExpectedSignerRef
	}
	return i.ExpectedLinuxSignerRef
}

type TargetIdentity = artifactcustody.TargetIdentity

type ReleaseMetadata struct {
	Scenario                 string
	GOOS                     string
	GOARCH                   string
	ClosureDigest            string
	ReleaseDigest            string
	Complete                 bool
	SourceCommit             string
	SourceSnapshot           string
	SourceDirty              bool
	SourceContentManifestSHA string
	BundleSHA256             string
	BundleSize               int64
}

type SourceProvider interface {
	GetRelease(context.Context, string) (ReleaseMetadata, error)
	DownloadBundle(context.Context, string, ReleaseMetadata, string) error
}

type Builder interface {
	CheckSigner(ctx context.Context, scenario, expected string) error
	Build(ctx context.Context, scenario, desktopPath, target string) (string, error)
	Sign(ctx context.Context, scenario, expected, path string) ([]byte, error)
}

// Authenticode signs before packaging and attests final bytes after packaging.
// A detached Linux signer cannot fill either role.
type WindowsInstallerBuilder interface {
	PrepareWindows(context.Context, string, string, string) error
	VerifyWindows(context.Context, string, string, string) (*artifactcustody.WindowsInventory, error)
}

type UIBuilder interface {
	Build(context.Context, string) error // extracted scenario root
}

type Custody interface {
	Open(string) (io.ReadCloser, artifactcustody.ArtifactRef, error)
	ImportPrebuild(context.Context, artifactcustody.PrebuildIdentity, artifactcustody.SourceProvenance, string, io.Reader, string, string, string) (artifactcustody.ArtifactRef, error)
	BindQualification(string, string, artifactcustody.QualificationIdentity) (artifactcustody.ArtifactRef, error)
	LookupIntent(string, string) (artifactcustody.ArtifactRef, error)
}

type Artifact struct {
	Target          TargetIdentity `json:"target_identity"`
	ObjectID        string         `json:"object_id"`
	SHA256          string         `json:"sha256"`
	Size            int64          `json:"size"`
	SignatureDigest string         `json:"signature_digest"`
	SignerRef       string         `json:"signer_ref"`
	CreatedAt       time.Time      `json:"created_at"`
}

type Result struct {
	Intent              CandidateIntent                  `json:"intent"`
	Source              artifactcustody.SourceProvenance `json:"source"`
	SourceBuildIdentity artifactcustody.BuildIdentity    `json:"source_build_identity"`
	Artifacts           []Artifact                       `json:"artifacts"`
}
