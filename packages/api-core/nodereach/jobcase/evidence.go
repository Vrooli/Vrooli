package jobcase

import "time"

// QualificationRecording is one bounded, path-free recording fact returned by
// worker-side verification of a locally recorded Windows lifecycle pack.
type QualificationRecording struct {
	RecordingID string `json:"recording_id"`
	Kind        string `json:"kind"`
	Checksum    string `json:"checksum"`
	Bytes       int64  `json:"bytes"`
	DurationMs  int64  `json:"duration_ms"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
}

// QualificationResult is the bounded typed result of reviewing an existing
// Windows lifecycle pack. It never carries pixels, paths, logs or proof of a
// release gate, journey verdict or communication.
type QualificationResult struct {
	SchemaVersion    string                   `json:"schema_version"`
	Scenario         string                   `json:"scenario"`
	RunID            string                   `json:"run_id"`
	PackSHA256       string                   `json:"pack_sha256"`
	ManifestSHA256   string                   `json:"manifest_sha256"`
	Status           string                   `json:"status"`
	ExitCode         int32                    `json:"exit_code"`
	OS               string                   `json:"os"`
	Arch             string                   `json:"arch"`
	SyntheticProfile string                   `json:"synthetic_profile"`
	Target           string                   `json:"target"`
	Authority        string                   `json:"authority"`
	ProofAuthority   bool                     `json:"proof_authority"`
	Recordings       []QualificationRecording `json:"recordings"`
}

// MachineAssertion binds a qualification result digest to the worker platform.
type MachineAssertion struct {
	SchemaVersion string    `json:"schema_version"`
	Status        string    `json:"status"`
	OS            string    `json:"os"`
	Architecture  string    `json:"architecture"`
	TargetOwned   bool      `json:"target_owned"`
	ObservedAt    time.Time `json:"observed_at"`
	ResultDigest  string    `json:"result_digest"`
}

// LifecyclePhase is one ordered attended lifecycle phase attested by the
// disposable lab worker's read-only qualification. It carries no path, log,
// pixels or user data.
type LifecyclePhase struct {
	Phase      string `json:"phase"`
	Status     string `json:"status"`
	ExitCode   int32  `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
}

// LifecycleResult is the bounded typed result of reading and validating a
// completed attended Windows lifecycle qualification on an explicitly approved
// disposable lab worker. It never carries capture, paths, logs or
// release/journey/communication proof.
type LifecycleResult struct {
	SchemaVersion    string           `json:"schema_version"`
	Scenario         string           `json:"scenario"`
	RunID            string           `json:"run_id"`
	InstallerSHA256  string           `json:"installer_sha256"`
	Status           string           `json:"status"`
	ExitCode         int32            `json:"exit_code"`
	OS               string           `json:"os"`
	Arch             string           `json:"arch"`
	SyntheticProfile string           `json:"synthetic_profile"`
	Target           string           `json:"target"`
	Authority        string           `json:"authority"`
	ProofAuthority   bool             `json:"proof_authority"`
	Phases           []LifecyclePhase `json:"phases"`
}

// LifecycleMachineAssertion binds a lifecycle result digest to the disposable
// worker platform that observed it.
type LifecycleMachineAssertion struct {
	SchemaVersion    string    `json:"schema_version"`
	Status           string    `json:"status"`
	OS               string    `json:"os"`
	Architecture     string    `json:"architecture"`
	TargetOwned      bool      `json:"target_owned"`
	DisposableWorker bool      `json:"disposable_worker"`
	ObservedAt       time.Time `json:"observed_at"`
	ResultDigest     string    `json:"result_digest"`
}

// Evidence is the allowlisted JSON view returned under Receipt. SourceDigest
// identifies the complete inventory log or validator/qualification archive
// held by Bridge. A launch receipt asserts only the launch the target performed;
// a qualification result asserts only what the worker checked on an existing
// local pack; a lifecycle result asserts only that the disposable worker
// validated the completed attended guest case and evidence.
type Evidence struct {
	Scope                  string               `json:"scope"`
	RunID                  string               `json:"run_id"`
	NodeID                 string               `json:"node_id"`
	RequestID              string               `json:"request_id"`
	OS                     string               `json:"os"`
	Arch                   string               `json:"arch"`
	Verb                   string               `json:"verb"`
	Status                 string               `json:"status"`
	ExitCode               int32                `json:"exit_code"`
	FinishedAt             time.Time            `json:"finished_at"`
	SourceDigest           string               `json:"source_digest"`
	Launch                 *Validation          `json:"launch,omitempty"`
	Qualification          *QualificationResult `json:"qualification,omitempty"`
	LifecycleQualification *LifecycleResult     `json:"lifecycle_qualification,omitempty"`
}

// Check binds a redacted result to the saved approval and attempt. The
// public scope identifies the reviewed input and enrollment. It never
// authenticates a caller. Verification is safe after the approval expires.
func (e Evidence) Check(job Job, subject, scope, runID string) error {
	if until, err := job.Check(subject, scope); err != nil || scope != e.Scope || !e.FinishedAt.Before(until) ||
		runID == "" || runID != e.RunID || job.RequestID != e.RequestID ||
		job.NodeID != e.NodeID || job.OS != e.OS || job.Arch != e.Arch || job.Verb != e.Verb ||
		e.FinishedAt.IsZero() || !digest.MatchString(e.SourceDigest) ||
		(e.Status != "passed" && e.Status != "failed") || (e.Status == "passed") != (e.ExitCode == 0) {
		return ErrInvalid
	}
	switch job.Verb {
	case Inventory:
		if e.Launch != nil || e.Qualification != nil || e.LifecycleQualification != nil || e.Status != "passed" {
			return ErrInvalid
		}
	case Validate:
		if target, err := job.Desktop(); err != nil || e.Launch == nil || *e.Launch != target || e.Qualification != nil || e.LifecycleQualification != nil {
			return ErrInvalid
		}
	case QualifyWindows:
		if _, err := job.Qualification(); err != nil || e.Launch != nil || e.LifecycleQualification != nil || e.Qualification == nil ||
			!e.Qualification.Matches(job, e.Status, e.ExitCode, e.OS, e.Arch) {
			return ErrInvalid
		}
	case LifecycleQualify:
		if _, err := job.LifecycleCase(); err != nil || e.Launch != nil || e.Qualification != nil || e.LifecycleQualification == nil ||
			!e.LifecycleQualification.Matches(job, e.Status, e.ExitCode, e.OS, e.Arch) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Matches binds a typed qualification result to the reviewed job, terminal
// status and platform observed by the worker.
func (r QualificationResult) Matches(job Job, status string, exitCode int32, os, arch string) bool {
	target, err := job.Qualification()
	if err != nil {
		return false
	}
	if r.SchemaVersion != QualificationSchema || r.Scenario != target.Scenario || r.RunID != target.RunID ||
		r.PackSHA256 != target.PackDigest || !digest.MatchString(r.ManifestSHA256) ||
		r.Status != status || r.ExitCode != exitCode || r.OS != os || r.Arch != arch ||
		!scenarioID.MatchString(r.SyntheticProfile) || r.Target != "windows-x64" ||
		r.Authority != "private_capture_only" || r.ProofAuthority || len(r.Recordings) == 0 || len(r.Recordings) > 16 {
		return false
	}
	seenID, seenKind := map[string]bool{}, map[string]bool{}
	for _, recording := range r.Recordings {
		if !scenarioID.MatchString(recording.RecordingID) || seenID[recording.RecordingID] ||
			!validRecordingKind(recording.Kind) || seenKind[recording.Kind] ||
			!digest.MatchString(recording.Checksum) || recording.Bytes <= 0 || recording.DurationMs < 1000 ||
			recording.Width < 640 || recording.Height < 360 {
			return false
		}
		seenID[recording.RecordingID] = true
		seenKind[recording.Kind] = true
	}
	return seenKind["install"]
}

func validRecordingKind(kind string) bool {
	switch kind {
	case "install", "expansion", "update", "restore", "removal":
		return true
	default:
		return false
	}
}

var lifecyclePhases = []string{"install", "launch", "update", "restore", "removal"}

// LifecyclePhases returns the exact ordered lifecycle proof phases. The CLI
// and controller share this owner list instead of duplicating phase names.
func LifecyclePhases() []string { return append([]string(nil), lifecyclePhases...) }

// Valid reports whether the lifecycle result carries every required field and
// the complete passed phase sequence. It never grants proof authority.
func (r LifecycleResult) Valid() bool {
	if r.SchemaVersion != LifecycleSchema || !scenarioID.MatchString(r.Scenario) || !qualificationRun.MatchString(r.RunID) ||
		!digest.MatchString(r.InstallerSHA256) || r.Status != "passed" || r.ExitCode != 0 ||
		r.OS != "windows" || r.Arch != "amd64" || !validSyntheticProfile(r.SyntheticProfile) ||
		r.Target != "windows-x64" || r.Authority != LifecycleAuthority || r.ProofAuthority ||
		len(r.Phases) != len(lifecyclePhases) {
		return false
	}
	for i, phase := range r.Phases {
		if phase.Phase != lifecyclePhases[i] || phase.Status != "passed" || phase.ExitCode != 0 || phase.DurationMs < 0 {
			return false
		}
	}
	return true
}

// ValidFor binds a complete machine assertion to the exact result digest. It
// is the shared shape check used by the CLI decoder; Bridge still binds the
// assertion to the reviewed terminal status and worker platform.
func (a LifecycleMachineAssertion) ValidFor(resultDigest string) bool {
	return a.SchemaVersion == LifecycleSchema && a.Status == "passed" &&
		a.OS == "windows" && a.Architecture == "amd64" && a.TargetOwned && a.DisposableWorker &&
		!a.ObservedAt.IsZero() && a.ResultDigest == resultDigest && digest.MatchString(resultDigest)
}

// Matches binds a complete passed lifecycle qualification result to the reviewed
// attended proof case and terminal state. The final read-only Scenario-to-Desktop
// validator only emits a complete passed bundle; failed or partial bundles and
// any proof-authority or capture claim are refused.
func (r LifecycleResult) Matches(job Job, status string, exitCode int32, os, arch string) bool {
	target, err := job.LifecycleCase()
	if err != nil {
		return false
	}
	if !r.Valid() || r.Scenario != target.Scenario || r.RunID != target.RunID ||
		r.InstallerSHA256 != target.InstallerDigest || r.SyntheticProfile != target.SyntheticProfile ||
		status != "passed" || exitCode != 0 || os != "windows" || arch != "amd64" {
		return false
	}
	return true
}
