package windowsguest

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/vrooli/api-core/windowsevidence"
)

// AttendedProof is the verified immutable case plus durable attended guest
// receipts, events and validated media. It never implies live execution.
type AttendedProof struct {
	Case       ApprovedCase
	CaseSHA256 string
	State      State
	Events     []Event
	Media      *windowsevidence.Verification
}

// VerifyAttended validates a completed attended guest qualification against
// the explicit approved case digest and subject. It never runs an installer,
// recorder, prompt, action or command and never creates or mutates evidence.
func VerifyAttended(ctx context.Context, casePath, caseDigest, stateDir, subject string, verifier windowsevidence.Verifier) (*AttendedProof, error) {
	if casePath == "" || caseDigest == "" || stateDir == "" || subject == "" {
		return nil, fmt.Errorf("approved guest case, case digest, subject and evidence state are all required")
	}
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		return nil, err
	}
	if caseDigest != caseSHA || !digestPattern.MatchString(caseDigest) {
		return nil, fmt.Errorf("approved guest case digest does not match the exact case bytes")
	}
	if c.Subject != subject {
		return nil, fmt.Errorf("guest subject does not match the approved case subject")
	}
	if err := validateStateDir(c, stateDir); err != nil {
		return nil, err
	}
	writer, state, err := OpenWriter(stateDir, c, caseSHA, nil, true)
	if err != nil {
		return nil, err
	}
	if state.Status != "complete" {
		return nil, fmt.Errorf("attended guest qualification is %s, not complete", state.Status)
	}
	wantOrder := make([]string, 0, len(c.Actions))
	for _, action := range c.Actions {
		wantOrder = append(wantOrder, action.Kind)
	}
	if len(state.Completed) != len(wantOrder) {
		return nil, fmt.Errorf("completed actions do not cover the approved case")
	}
	for i, kind := range wantOrder {
		if state.Completed[i] != kind {
			return nil, fmt.Errorf("completed actions do not match approved order")
		}
	}
	preflight, complete := false, false
	for _, event := range writer.events {
		if event.Type == EventPreflight && event.Receipt != nil && event.Receipt.Kind == "preflight" {
			preflight = true
		}
		if event.Type == EventComplete {
			complete = true
		}
	}
	if !preflight || !complete {
		return nil, fmt.Errorf("pre/post qualification receipts are required")
	}
	evidenceDir := filepath.Join(stateDir, "evidence")
	if err := verifyManifestReceipts(c, caseSHA, evidenceDir, wantOrder, writer.events); err != nil {
		return nil, err
	}
	if verifier.Inspect == nil {
		verifier = windowsevidence.DefaultVerifier()
	}
	media, err := verifier.VerifyDir(ctx, evidenceDir)
	if err != nil {
		return nil, fmt.Errorf("validated media rejected the attended evidence: %w", err)
	}
	if err := verifyPackIdentity(c, media.Pack, caseSHA); err != nil {
		return nil, fmt.Errorf("validated media pack identity does not match the approved case")
	}
	if err := verifyAttendedEvidence(c, writer.events, media); err != nil {
		return nil, err
	}
	return &AttendedProof{Case: c, CaseSHA256: caseSHA, State: state, Events: writer.events, Media: media}, nil
}

// verifyAttendedEvidence cross-binds every completed action receipt to the
// exact verified manifest recording identity and measured media. A shifted
// recording id, digest, size or dimension cannot be substituted inside a
// completed pack.
func verifyAttendedEvidence(c ApprovedCase, events []Event, media *windowsevidence.Verification) error {
	if c.HostKind == HostKindOwnerLaptop {
		if err := ownerCaptureExpectation(c).ValidatePack(media.Pack); err != nil {
			return fmt.Errorf("owner_laptop capture proof rejected: %w", err)
		}
	}
	recordings := map[string]windowsevidence.VerifiedRecording{}
	for _, item := range media.Recordings {
		recordings[item.Recording.Kind] = item
	}
	if len(recordings) != len(c.Actions) || len(recordings) != len(media.Recordings) {
		return fmt.Errorf("validated recordings do not exactly cover the approved case actions")
	}
	receipts := map[string]*Receipt{}
	for _, event := range events {
		if event.Type == EventActionCompleted && event.Receipt != nil {
			if _, duplicate := receipts[event.Action]; duplicate {
				return fmt.Errorf("duplicate completed action receipt for %q", event.Action)
			}
			receipts[event.Action] = event.Receipt
		}
	}
	for _, action := range c.Actions {
		item, ok := recordings[action.Kind]
		if !ok {
			return fmt.Errorf("approved action %q has no validated recording", action.Kind)
		}
		if err := verifyRecordingAgainstCase(c, action.Kind, &item.Recording); err != nil {
			return err
		}
		receipt, ok := receipts[action.Kind]
		if !ok {
			return fmt.Errorf("approved action %q has no completion receipt", action.Kind)
		}
		rec := item.Recording
		if receipt.RecordingID != rec.ID || receipt.Action != rec.Kind || receipt.SHA256 != rec.SHA256 ||
			receipt.Bytes != rec.Bytes || receipt.DurationMs != rec.DurationMs ||
			receipt.Width != rec.Width || receipt.Height != rec.Height {
			return fmt.Errorf("completion receipt for %q does not match the verified recording identity", action.Kind)
		}
		if item.Media.Width != rec.Width || item.Media.Height != rec.Height || item.Media.DurationMs <= 0 {
			return fmt.Errorf("verified media for %q does not match its recording identity", action.Kind)
		}
	}
	return nil
}
