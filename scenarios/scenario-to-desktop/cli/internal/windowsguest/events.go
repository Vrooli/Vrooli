package windowsguest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
)

const (
	EventPreflight       = "preflight"
	EventConsent         = "consent"
	EventActionStarted   = "action_started"
	EventActionCompleted = "action_completed"
	EventActionFailed    = "action_failed"
	EventActionRefused   = "action_refused"
	EventComplete        = "complete"
	EventRefused         = "refused"
)

type Receipt struct {
	Kind                    string                `json:"kind"`
	HostKind                string                `json:"host_kind,omitempty"`
	RecordingID             string                `json:"recording_id,omitempty"`
	Action                  string                `json:"action,omitempty"`
	Scope                   string                `json:"scope,omitempty"`
	CaseSHA256              string                `json:"case_sha256,omitempty"`
	SHA256                  string                `json:"sha256,omitempty"`
	Bytes                   int64                 `json:"bytes,omitempty"`
	DurationMs              int64                 `json:"duration_ms,omitempty"`
	Width                   int                   `json:"width,omitempty"`
	Height                  int                   `json:"height,omitempty"`
	AssociationsDigest      string                `json:"associations_digest,omitempty"`
	PreservedDigest         string                `json:"preserved_digest,omitempty"`
	OwnedTargetsDigest      string                `json:"owned_targets_digest,omitempty"`
	OwnedRegistrationDigest string                `json:"owned_registration_digest,omitempty"`
	SourceAppSHA256         string                `json:"source_app_sha256,omitempty"`
	BaselineSHA256          string                `json:"baseline_sha256,omitempty"`
	PriorInstallerSHA256    string                `json:"prior_installer_sha256,omitempty"`
	DiskFreeBeforeBytes     int64                 `json:"disk_free_before_bytes,omitempty"`
	DiskFreeAfterBytes      int64                 `json:"disk_free_after_bytes,omitempty"`
	StorageDrives           []StorageDriveReceipt `json:"storage_drives,omitempty"`
	FootprintBeforeBytes    int64                 `json:"footprint_before_bytes,omitempty"`
	FootprintAfterBytes     int64                 `json:"footprint_after_bytes,omitempty"`
}

type Event struct {
	SchemaVersion string    `json:"schema_version"`
	Seq           int64     `json:"seq"`
	RunID         string    `json:"run_id"`
	CaseSHA256    string    `json:"case_sha256"`
	At            time.Time `json:"at"`
	Type          string    `json:"type"`
	Action        string    `json:"action,omitempty"`
	Scope         string    `json:"scope,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	Receipt       *Receipt  `json:"receipt,omitempty"`
}

type State struct {
	SchemaVersion  string    `json:"schema_version"`
	RunID          string    `json:"run_id"`
	CaseSHA256     string    `json:"case_sha256"`
	Status         string    `json:"status"` // in_progress, complete, refused, failed
	Completed      []string  `json:"completed"`
	NextAction     string    `json:"next_action,omitempty"`
	LastEventSeq   int64     `json:"last_event_seq"`
	EventLogSHA256 string    `json:"event_log_sha256"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func decodeEventLine(raw []byte) (Event, error) {
	var event Event
	if err := windowsevidence.DecodeStrictJSONLimit(raw, 64<<10, &event); err != nil {
		return Event{}, err
	}
	if event.SchemaVersion != EventSchema {
		return Event{}, fmt.Errorf("unsupported event schema")
	}
	return event, nil
}

// ReadEvents strictly validates the append-only JSONL chain.
func ReadEvents(path string, c ApprovedCase, caseSHA string) ([]Event, []byte, error) {
	raw, err := readBoundedRegular(path, MaxEventBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("read event log: %w", err)
	}
	var events []Event
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64<<10), 64<<10)
	var seq int64
	terminal := false
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(line) == 0 {
			return nil, nil, fmt.Errorf("event log contains blank line")
		}
		event, err := decodeEventLine(line)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid event line: %w", err)
		}
		seq++
		if event.Seq != seq || event.RunID != c.RunID || event.CaseSHA256 != caseSHA || event.At.IsZero() {
			return nil, nil, fmt.Errorf("event %d identity or sequence mismatch", seq)
		}
		if terminal {
			return nil, nil, fmt.Errorf("event log continues after a terminal event")
		}
		switch event.Type {
		case EventPreflight, EventConsent, EventActionStarted, EventActionCompleted:
		case EventComplete, EventRefused, EventActionFailed, EventActionRefused:
			terminal = true
		default:
			return nil, nil, fmt.Errorf("event %d has unsupported type", seq)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, fmt.Errorf("scan event log: %w", err)
	}
	if len(events) == 0 {
		return nil, nil, fmt.Errorf("event log is empty")
	}
	if err := verifyEventReceipts(events, c, caseSHA, filepath.Join(filepath.Dir(path), "evidence")); err != nil {
		return nil, nil, err
	}
	return events, raw, nil
}

func verifyEventReceipts(events []Event, c ApprovedCase, caseSHA, evidenceDir string) error {
	actionIndex := map[string]int{}
	for i, action := range c.Actions {
		actionIndex[action.Kind] = i
	}
	consents := map[string]map[string]bool{}
	started := map[string]bool{}
	completed := map[string]bool{}
	actionOrder := -1
	preflightSeen, completeSeen := false, false
	failedOrRefused := false
	var baselinePreserved, baselineAssociations string
	for _, event := range events {
		if event.Scope != "" && event.Type != EventConsent {
			return fmt.Errorf("event %d scope is only allowed on consent", event.Seq)
		}
		if event.Type != EventPreflight && !preflightSeen {
			return fmt.Errorf("event %d precedes the required preflight receipt", event.Seq)
		}
		switch event.Type {
		case EventPreflight:
			r := event.Receipt
			if preflightSeen || event.Action != "" || event.Scope != "" || event.Reason == "" || r == nil ||
				r.Kind != "preflight" || r.CaseSHA256 != caseSHA || r.HostKind != c.HostKind ||
				!digestPattern.MatchString(r.AssociationsDigest) ||
				r.DiskFreeBeforeBytes < 0 || r.FootprintBeforeBytes < 0 ||
				r.Action != "" || r.Scope != "" || r.RecordingID != "" ||
				r.SHA256 != "" || r.Bytes != 0 || r.DurationMs != 0 ||
				r.Width != 0 || r.Height != 0 || r.StorageDrives != nil ||
				r.DiskFreeAfterBytes != 0 || r.FootprintAfterBytes != 0 {
				return fmt.Errorf("preflight event lacks a precise bound receipt")
			}
			if c.HostKind == HostKindOwnerLaptop {
				m := c.ExistingMachine
				if m == nil || r.SourceAppSHA256 != m.SourceApp.SHA256 || r.BaselineSHA256 != m.RecoverableBaseline.SHA256 ||
					r.PriorInstallerSHA256 != m.PriorInstallerDigest || !digestPattern.MatchString(r.PreservedDigest) ||
					!digestPattern.MatchString(r.OwnedTargetsDigest) || !digestPattern.MatchString(r.OwnedRegistrationDigest) {
					return fmt.Errorf("preflight event lacks owner-host baseline identities")
				}
				baselinePreserved, baselineAssociations = r.PreservedDigest, r.AssociationsDigest
			} else if r.SourceAppSHA256 != "" || r.BaselineSHA256 != "" || r.PriorInstallerSHA256 != "" ||
				r.PreservedDigest != "" || r.OwnedTargetsDigest != "" || r.OwnedRegistrationDigest != "" {
				return fmt.Errorf("disposable lab preflight cannot carry owner-host fields")
			}
			preflightSeen = true
		case EventConsent:
			idx, ok := actionIndex[event.Action]
			if !ok || idx <= actionOrder {
				return fmt.Errorf("consent event names an out-of-order or unknown action")
			}
			if !contains(RequiredConsents[event.Action], event.Scope) {
				return fmt.Errorf("consent event names an unapproved scope")
			}
			if event.Reason != "" || event.Receipt == nil || event.Receipt.Kind != "consent" || event.Receipt.Action != event.Action ||
				event.Receipt.Scope != event.Scope || event.Receipt.CaseSHA256 != caseSHA || event.Receipt.HostKind != c.HostKind ||
				event.Receipt.RecordingID != "" || event.Receipt.SHA256 != "" || event.Receipt.Bytes != 0 ||
				event.Receipt.PreservedDigest != "" || event.Receipt.OwnedTargetsDigest != "" ||
				event.Receipt.OwnedRegistrationDigest != "" || event.Receipt.StorageDrives != nil {
				return fmt.Errorf("consent event lacks a precise bound receipt")
			}
			if consents[event.Action] == nil {
				consents[event.Action] = map[string]bool{}
			}
			if consents[event.Action][event.Scope] {
				return fmt.Errorf("duplicate consent receipt")
			}
			consents[event.Action][event.Scope] = true
		case EventActionStarted:
			idx, ok := actionIndex[event.Action]
			if !ok || idx != actionOrder+1 || started[event.Action] || completed[event.Action] ||
				(actionOrder >= 0 && !completed[c.Actions[actionOrder].Kind]) || event.Receipt != nil {
				return fmt.Errorf("action_started is out of order")
			}
			for _, scope := range RequiredConsents[event.Action] {
				if !consents[event.Action][scope] {
					return fmt.Errorf("action %q started without %s consent", event.Action, scope)
				}
			}
			started[event.Action] = true
			actionOrder = idx
		case EventActionCompleted:
			idx, ok := actionIndex[event.Action]
			if !ok || idx != actionOrder || !started[event.Action] || completed[event.Action] ||
				event.Reason != "" || event.Receipt == nil {
				return fmt.Errorf("action_completed is out of order")
			}
			receipt := event.Receipt
			if receipt.Kind != "recording" || receipt.Action != event.Action || receipt.Scope != "" || receipt.CaseSHA256 != "" ||
				receipt.HostKind != c.HostKind ||
				!idPattern.MatchString(receipt.RecordingID) || !digestPattern.MatchString(receipt.SHA256) || receipt.Bytes <= 0 ||
				receipt.DurationMs < 1000 || receipt.Width < 640 || receipt.Height < 360 ||
				!digestPattern.MatchString(receipt.AssociationsDigest) || receipt.DiskFreeBeforeBytes < 0 || receipt.DiskFreeAfterBytes < 0 ||
				receipt.FootprintBeforeBytes < 0 || receipt.FootprintAfterBytes < 0 ||
				receipt.SourceAppSHA256 != "" || receipt.BaselineSHA256 != "" || receipt.PriorInstallerSHA256 != "" {
				return fmt.Errorf("action_completed lacks a precise recording/footprint receipt")
			}
			if c.HostKind == HostKindOwnerLaptop {
				if !digestPattern.MatchString(receipt.PreservedDigest) || receipt.PreservedDigest != baselinePreserved ||
					receipt.AssociationsDigest != baselineAssociations ||
					!digestPattern.MatchString(receipt.OwnedTargetsDigest) || !digestPattern.MatchString(receipt.OwnedRegistrationDigest) {
					return fmt.Errorf("owner action receipt did not preserve outside-scope baseline or record outcomes")
				}
			} else if receipt.PreservedDigest != "" || receipt.OwnedTargetsDigest != "" || receipt.OwnedRegistrationDigest != "" {
				return fmt.Errorf("disposable lab action receipt cannot carry owner-host fields")
			}
			if receipt.StorageDrives != nil {
				if err := validateStorageDrives(receipt, c, evidenceDir); err != nil {
					return fmt.Errorf("action_completed storage receipt rejected: %w", err)
				}
			}
			completed[event.Action] = true
		case EventRefused:
			if event.Action != "" || event.Reason == "" || event.Receipt != nil {
				return fmt.Errorf("refused event requires an explicit reason and no receipt")
			}
			failedOrRefused = true
		case EventActionRefused, EventActionFailed:
			if _, ok := actionIndex[event.Action]; !ok || event.Reason == "" || event.Receipt != nil {
				return fmt.Errorf("terminal action event requires an approved action and explicit reason")
			}
			failedOrRefused = true
		case EventComplete:
			r := event.Receipt
			if completeSeen || event.Action != "" || event.Reason == "" || r == nil ||
				r.Kind != "case" || r.CaseSHA256 != caseSHA || r.HostKind != c.HostKind ||
				r.RecordingID != "" || r.Action != "" || r.Scope != "" || r.StorageDrives != nil ||
				r.SHA256 != "" || r.Bytes != 0 || !preflightSeen || failedOrRefused ||
				len(completed) != len(c.Actions) {
				return fmt.Errorf("complete event lacks a precise bound receipt or complete action coverage")
			}
			if r.PreservedDigest != "" || r.OwnedTargetsDigest != "" || r.OwnedRegistrationDigest != "" ||
				r.SourceAppSHA256 != "" || r.BaselineSHA256 != "" || r.PriorInstallerSHA256 != "" {
				return fmt.Errorf("complete event receipt carries unexpected owner-host fields")
			}
			for _, action := range c.Actions {
				if !completed[action.Kind] {
					return fmt.Errorf("complete event precedes approved action %q", action.Kind)
				}
			}
			completeSeen = true
		default:
			return fmt.Errorf("event %d has unsupported type", event.Seq)
		}
	}
	if completeSeen && len(completed) != len(c.Actions) {
		return fmt.Errorf("complete event does not cover the approved case")
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// EventWriter appends one event and atomically persists derived state.
type EventWriter struct {
	FilePath, StatePath string
	Case                ApprovedCase
	CaseSHA             string
	Now                 func() time.Time
	seq                 int64
	events              []Event
}

func OpenWriter(stateDir string, c ApprovedCase, caseSHA string, now func() time.Time, resume bool) (*EventWriter, State, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, State{}, fmt.Errorf("prepare state directory: %w", err)
	}
	writer := &EventWriter{
		FilePath:  filepath.Join(stateDir, "events.jsonl"),
		StatePath: filepath.Join(stateDir, "state.json"),
		Case:      c, CaseSHA: caseSHA, Now: now,
	}
	statePathInfo, stateErr := os.Lstat(writer.StatePath)
	_, eventsErr := os.Lstat(writer.FilePath)
	hasState, hasEvents := stateErr == nil, eventsErr == nil
	if stateErr != nil && !os.IsNotExist(stateErr) {
		return nil, State{}, fmt.Errorf("inspect state: %w", stateErr)
	}
	if eventsErr != nil && !os.IsNotExist(eventsErr) {
		return nil, State{}, fmt.Errorf("inspect event log: %w", eventsErr)
	}
	if !hasState && !hasEvents {
		if resume {
			return nil, State{}, fmt.Errorf("nothing to resume: no durable state exists")
		}
		return writer, State{SchemaVersion: StateSchema, RunID: c.RunID, CaseSHA256: caseSHA, Status: "in_progress"}, nil
	}
	if hasState {
		if !statePathInfo.Mode().IsRegular() {
			return nil, State{}, fmt.Errorf("state file must be regular")
		}
		raw, err := readBoundedRegular(writer.StatePath, MaxCaseBytes)
		if err != nil {
			return nil, State{}, err
		}
		var state State
		if err := windowsevidence.DecodeStrictJSONLimit(raw, MaxCaseBytes, &state); err != nil {
			return nil, State{}, fmt.Errorf("decode state: %w", err)
		}
		if state.SchemaVersion != StateSchema || state.RunID != c.RunID || state.CaseSHA256 != caseSHA || state.UpdatedAt.IsZero() {
			return nil, State{}, fmt.Errorf("state belongs to a different case or schema")
		}
		if !hasEvents {
			return nil, State{}, fmt.Errorf("state exists without its event log")
		}
		events, rawEvents, err := ReadEvents(writer.FilePath, c, caseSHA)
		if err != nil {
			return nil, State{}, err
		}
		if state.LastEventSeq != int64(len(events)) || state.EventLogSHA256 != digestBytes(rawEvents) {
			return nil, State{}, fmt.Errorf("state does not match the durable event log")
		}
		derivedStatus, derivedCompleted, derivedNext := deriveState(events, c)
		if state.Status != derivedStatus || !sameStrings(state.Completed, derivedCompleted) || state.NextAction != derivedNext {
			return nil, State{}, fmt.Errorf("state fields do not match the durable event log")
		}
		writer.seq = int64(len(events))
		writer.events = events
		return writer, state, nil
	}
	return nil, State{}, fmt.Errorf("event log exists without durable state")
}

func (w *EventWriter) Append(eventType, action, scope, reason string, receipt *Receipt) error {
	w.seq++
	event := Event{
		SchemaVersion: EventSchema, Seq: w.seq, RunID: w.Case.RunID, CaseSHA256: w.CaseSHA,
		At: w.Now().UTC().Truncate(time.Millisecond), Type: eventType, Action: action, Scope: scope,
		Reason: reason, Receipt: receipt,
	}
	line, err := json.Marshal(event)
	if err != nil {
		return err
	}
	writer, err := os.OpenFile(w.FilePath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open event log: %w", err)
	}
	_, writeErr := writer.Write(append(line, '\n'))
	syncErr := writer.Sync()
	closeErr := writer.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return fmt.Errorf("append event log: %v %v %v", writeErr, syncErr, closeErr)
	}
	w.events = append(w.events, event)
	return w.persistState(nil, "")
}

func deriveState(events []Event, c ApprovedCase) (string, []string, string) {
	status := "in_progress"
	completed := []string{}
	for _, event := range events {
		switch event.Type {
		case EventActionCompleted:
			completed = append(completed, event.Action)
		case EventComplete:
			status = "complete"
		case EventRefused, EventActionRefused:
			status = "refused"
		case EventActionFailed:
			status = "failed"
		}
	}
	next := ""
	if status == "in_progress" {
		for _, action := range c.Actions {
			if !contains(completed, action.Kind) {
				next = action.Kind
				break
			}
		}
	}
	return status, completed, next
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (w *EventWriter) persistState(completed []string, next string) error {
	status, derivedCompleted, derivedNext := deriveState(w.events, w.Case)
	if completed == nil {
		completed = derivedCompleted
	}
	if next == "" {
		next = derivedNext
	}
	rawEvents, err := os.ReadFile(w.FilePath)
	if err != nil {
		return fmt.Errorf("read event log for state: %w", err)
	}
	state := State{
		SchemaVersion: StateSchema, RunID: w.Case.RunID, CaseSHA256: w.CaseSHA, Status: status,
		Completed: completed, NextAction: next, LastEventSeq: w.seq,
		EventLogSHA256: digestBytes(rawEvents), UpdatedAt: w.Now().UTC().Truncate(time.Millisecond),
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(w.StatePath, append(data, '\n'))
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-state-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, writeErr := tmp.Write(data)
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(name)
		return fmt.Errorf("write state: %v %v %v", writeErr, syncErr, closeErr)
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
