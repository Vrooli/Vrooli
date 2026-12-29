// Package windowsevidence binds the controller's private Windows evidence
// import to the shared schema and verification owner in api-core/windowsevidence.
package windowsevidence

import shared "github.com/vrooli/api-core/windowsevidence"

const (
	SchemaVersion              = shared.SchemaVersion
	MarkerTimeBasis            = shared.MarkerTimeBasis
	OwnedWindowCaptureMode     = shared.OwnedWindowCaptureMode
	OwnedWindowMarkerTimeBasis = shared.OwnedWindowMarkerTimeBasis
	HostKindDisposableLab      = shared.HostKindDisposableLab
	HostKindOwnerLaptop        = shared.HostKindOwnerLaptop
	RecorderToolID             = shared.RecorderToolID
	ImportAuthority            = shared.ImportAuthority
	KindInstall                = shared.KindInstall
	KindExpansion              = shared.KindExpansion
	KindUpdate                 = shared.KindUpdate
	KindRestore                = shared.KindRestore
	KindRemoval                = shared.KindRemoval
)

type Pack = shared.Pack
type Consent = shared.Consent
type OSInfo = shared.OSInfo
type Producer = shared.Producer
type Release = shared.Release
type Recording = shared.Recording
type Discontinuity = shared.Discontinuity
type Phase = shared.Phase
type Artifact = shared.Artifact

// RequiredPhases returns the exact ordered phase IDs for a recording kind.
func RequiredPhases(kind string) []string { return shared.RequiredPhases(kind) }

// ImportedRecording is the path-free projection persisted in the capture
// store's journey JSON. It links original metadata to a stored recording.
type ImportedRecording struct {
	RecordingID string     `json:"recording_id"`
	Kind        string     `json:"kind"`
	Release     Release    `json:"release"`
	CaptureID   string     `json:"capture_id"`
	Checksum    string     `json:"checksum"`
	Bytes       int64      `json:"bytes"`
	DurationMs  int64      `json:"duration_ms"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	Phases      []Phase    `json:"phases"`
	Artifacts   []Artifact `json:"artifacts"`
}

// ImportSummary is the path-free capture summary stored beside the imported
// recordings. Operators query it through the existing evidence CLI and capture
// routes; it is a windows_evidence capture, never a validation journey.
type ImportSummary struct {
	SchemaVersion    string              `json:"schema_version"`
	RunID            string              `json:"run_id"`
	Scenario         string              `json:"scenario"`
	SyntheticProfile string              `json:"synthetic_profile"`
	OS               OSInfo              `json:"os"`
	Target           string              `json:"target"`
	PackSHA256       string              `json:"pack_sha256"`
	SummaryCaptureID string              `json:"summary_capture_id,omitempty"`
	ImportedAt       string              `json:"imported_at"`
	Authority        string              `json:"authority"`
	ProofAuthority   bool                `json:"proof_authority"`
	Recordings       []ImportedRecording `json:"recordings"`
}

// ImportResult is returned by the API importer and CLI upload command.
type ImportResult struct {
	RunID            string              `json:"run_id"`
	Scenario         string              `json:"scenario"`
	PackSHA256       string              `json:"pack_sha256"`
	SummaryCaptureID string              `json:"summary_capture_id"`
	Authority        string              `json:"authority"`
	ProofAuthority   bool                `json:"proof_authority"`
	Recordings       []ImportedRecording `json:"recordings"`
}
