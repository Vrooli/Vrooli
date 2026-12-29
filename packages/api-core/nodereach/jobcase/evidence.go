package jobcase

import "time"

// Evidence is the allowlisted JSON view returned under Receipt. SourceDigest
// identifies the complete inventory log or validator archive held by Bridge.
// A launch receipt asserts only the launch the target actually performed.
type Evidence struct {
	Scope        string      `json:"scope"`
	RunID        string      `json:"run_id"`
	NodeID       string      `json:"node_id"`
	RequestID    string      `json:"request_id"`
	OS           string      `json:"os"`
	Arch         string      `json:"arch"`
	Verb         string      `json:"verb"`
	Status       string      `json:"status"`
	ExitCode     int32       `json:"exit_code"`
	FinishedAt   time.Time   `json:"finished_at"`
	SourceDigest string      `json:"source_digest"`
	Launch       *Validation `json:"launch,omitempty"`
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
	if job.Verb == Inventory {
		if e.Launch != nil || e.Status != "passed" {
			return ErrInvalid
		}
	} else if target, err := job.Desktop(); err != nil || e.Launch == nil || *e.Launch != target {
		return ErrInvalid
	}
	return nil
}
