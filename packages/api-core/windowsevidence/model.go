// Package windowsevidence verifies and imports private Windows-native desktop
// lifecycle recordings produced by the transferable kit under
// scenarios/scenario-to-desktop/windows-evidence.
//
// The pack is intentionally data-only: video bytes and an allowlisted JSON
// manifest with file hashes. Native Windows recording happens on the guest;
// this package is the controller-side contract and capture-store adapter.
// Verification proves file hashes and decodable media, not that the lifecycle
// passed validation. Imported evidence never creates a journey verdict, matrix
// result, release gate or communication proof.
package windowsevidence

// SchemaVersion identifies the portable manifest contract. Unknown manifest
// fields are rejected so a producer cannot attach paths, secrets or ad-hoc
// fields to an accepted pack.
const SchemaVersion = "windows-lifecycle/v1"

// MarkerTimeBasis records that phase offsets are operator markers measured
// from recorder process start, not frame-exact timestamps derived from video.
const MarkerTimeBasis = "operator_marker_from_recorder_start"

// OwnedWindowCaptureMode marks a recording produced only from explicitly
// approved application windows (never the desktop). Its phase markers are
// projected onto the final app-only clip timeline, and discontinuities record
// every gap or target switch honestly.
const OwnedWindowCaptureMode = "owned_window_only"

// OwnedWindowMarkerTimeBasis is the phase marker basis for owned-window
// recordings assembled from one or more app-only clips.
const OwnedWindowMarkerTimeBasis = "operator_marker_from_app_clip_timeline"

// Explicit host kinds bind a manifest to the approved host contract. They are
// optional only for backward-compatible legacy manifests; when present,
// owner_laptop requires every recorded phase to prove owned_window_only capture.
const (
	HostKindDisposableLab = "disposable_lab"
	HostKindOwnerLaptop   = "owner_laptop"
)

// RecorderToolID is the only producer accepted for this schema version.
const RecorderToolID = "vrooli-windows-lifecycle-recorder"

// ImportAuthority states that an imported pack is private operator-supplied
// capture evidence. ProofAuthority is always false: import never grants
// validation, release-gate or communication proof.
const ImportAuthority = "private_capture_only"

// Recording kinds. Install is the required continuous primary journey; the
// other kinds are optional additional lifecycle recordings in the same pack.
const (
	KindInstall   = "install"
	KindExpansion = "expansion"
	KindUpdate    = "update"
	KindRestore   = "restore"
	KindRemoval   = "removal"
)

// Pack is one Windows lifecycle evidence run. Every recording carries its own
// release, OS and target fields through the pack-level identity so a recording
// cannot silently claim a different machine or platform.
type Pack struct {
	SchemaVersion    string `json:"schema_version"`
	HostKind         string `json:"host_kind,omitempty"`
	RunID            string `json:"run_id"`
	Scenario         string `json:"scenario"`
	SyntheticProfile string `json:"synthetic_profile"`
	// Subject and CaseSHA256 bind an attended guest pack to the exact approved
	// per-user guest subject and immutable case bytes. They are optional for
	// standalone recordings but required by lifecycle qualification.
	Subject    string      `json:"subject,omitempty"`
	CaseSHA256 string      `json:"case_sha256,omitempty"`
	Consent    Consent     `json:"consent"`
	OS         OSInfo      `json:"os"`
	Target     string      `json:"target"`
	Producer   Producer    `json:"producer"`
	Recordings []Recording `json:"recordings"`
}

// Consent is the explicit opt-in and privacy attestation shown to the
// operator before recording starts. The verifier requires every field true;
// this is an attestation, not a technical proof about recorded pixels.
type Consent struct {
	OptIn                        bool `json:"opt_in"`
	SyntheticProfileAcknowledged bool `json:"synthetic_profile_acknowledged"`
	NoSecretsAttested            bool `json:"no_secrets_attested"`
	InteractiveSessionAttested   bool `json:"interactive_session_attested"`
	NoElevationAttested          bool `json:"no_elevation_attested"`
}

// OSInfo is the non-identifying OS fingerprint collected from the guest. It
// deliberately has no host name, user name or absolute path.
type OSInfo struct {
	Family         string `json:"family"`
	Version        string `json:"version"`
	DisplayVersion string `json:"display_version,omitempty"`
	Build          string `json:"build"`
	Architecture   string `json:"architecture"`
	Edition        string `json:"edition"`
}

// Producer records the recorder and media tool versions used on the guest.
type Producer struct {
	Tool    string `json:"tool"`
	Version string `json:"version"`
	FFmpeg  string `json:"ffmpeg_version"`
	FFprobe string `json:"ffprobe_version"`
}

// Release identifies the desktop release exercised by one recording.
// ArtifactSHA256 is required for install and update recordings so the release
// identity is bound to the exact installer bytes hashed on the guest.
type Release struct {
	ID             string  `json:"id"`
	Version        string  `json:"version"`
	PriorVersion   string  `json:"prior_version,omitempty"`
	ArtifactSHA256 *string `json:"artifact_sha256,omitempty"`
}

// Recording is one continuous MP4 and its checkable metadata. Path is
// relative to the pack root and may only name recordings/<safe>.mp4.
type Recording struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"`
	Path            string          `json:"path"`
	SHA256          string          `json:"sha256"`
	Bytes           int64           `json:"bytes"`
	DurationMs      int64           `json:"duration_ms"`
	Width           int             `json:"width"`
	Height          int             `json:"height"`
	FPS             int             `json:"fps"`
	Continuous      bool            `json:"continuous"`
	MarkerTimeBasis string          `json:"marker_time_basis"`
	CaptureMode     string          `json:"capture_mode,omitempty"`
	ClipCount       int             `json:"clip_count,omitempty"`
	Discontinuities []Discontinuity `json:"discontinuities,omitempty"`
	Release         Release         `json:"release"`
	Phases          []Phase         `json:"phases"`
	Artifacts       []Artifact      `json:"artifacts"`
}

// Discontinuity labels a gap or target switch in an owned-window recording.
// Times and gap durations are measured on the final app-only clip timeline;
// target hashes are required digests of the verified executable images, never
// paths or unbound metadata.
type Discontinuity struct {
	AtMs       int64  `json:"at_ms"`
	GapMs      int64  `json:"gap_ms"`
	Reason     string `json:"reason"`
	FromSHA256 string `json:"from_sha256"`
	ToSHA256   string `json:"to_sha256"`
}

// Phase is an operator phase marker offset from recorder process start.
type Phase struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	StartedMs int64  `json:"started_ms"`
}

// Artifact is a file witness hashed on the guest. Present witnesses require a
// SHA-256 digest and positive byte count; absent witnesses carry neither and
// are used to assert removal of the installed executable.
type Artifact struct {
	Role   string `json:"role"`
	State  string `json:"state"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

// RequiredPhases returns the exact ordered phase IDs for a recording kind.
func RequiredPhases(kind string) []string {
	switch kind {
	case KindInstall:
		return []string{"download", "installer", "startup", "first_saved_work"}
	case KindExpansion:
		return []string{"expansion_start", "expansion_ready", "saved_work_available"}
	case KindUpdate:
		return []string{"update_start", "update_applied", "saved_work_preserved"}
	case KindRestore:
		return []string{"restore_start", "restore_applied", "saved_work_preserved"}
	case KindRemoval:
		return []string{"removal_start", "app_removed", "unrelated_data_checked"}
	default:
		return nil
	}
}

type artifactRequirement struct {
	Role  string
	State string
}

func requiredArtifacts(kind string) []artifactRequirement {
	switch kind {
	case KindInstall:
		return []artifactRequirement{
			{Role: "installer", State: "present"},
			{Role: "application_executable", State: "present"},
			{Role: "saved_work", State: "present"},
		}
	case KindExpansion:
		return []artifactRequirement{
			{Role: "application_executable", State: "present"},
			{Role: "saved_work", State: "present"},
		}
	case KindUpdate:
		return []artifactRequirement{
			{Role: "update_artifact", State: "present"},
			{Role: "application_executable", State: "present"},
			{Role: "saved_work", State: "present"},
		}
	case KindRestore:
		return []artifactRequirement{
			{Role: "restore_source", State: "present"},
			{Role: "saved_work", State: "present"},
		}
	case KindRemoval:
		return []artifactRequirement{
			{Role: "application_executable", State: "absent"},
			{Role: "unrelated_data", State: "present"},
		}
	default:
		return nil
	}
}

func releaseArtifactRole(kind string) string {
	switch kind {
	case KindInstall:
		return "installer"
	case KindUpdate:
		return "update_artifact"
	default:
		return "release_artifact"
	}
}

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
