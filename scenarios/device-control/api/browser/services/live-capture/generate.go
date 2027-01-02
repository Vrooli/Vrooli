package livecapture

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	recording "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/recording"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	workflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/proto"
)

type GenerateWorkflowResult struct {
	FlowDefinition *workflows.WorkflowDefinitionV2
	EntryCount     int
}

// ReviewRequired names the specific entries that need an operator decision.
// The client resubmits the reviewed entries with needs_confirmation=false.
type ReviewRequired struct {
	Entries []ReviewField `json:"entries"`
}

type ReviewField struct {
	ID         string `json:"id"`
	Input      string `json:"input,omitempty"`
	ReplaceURL bool   `json:"replace_url,omitempty"`
}

func (r *ReviewRequired) Error() string {
	return "Review the listed entries. Replace private URLs with public destinations and confirm the named inputs. Send the reviewed entries with needs_confirmation set to false. Supply test values only at run time."
}

func inputName(index int) string {
	// Driver sequence numbers start at zero, journal sequences at one
	// and page events also consume journal sequences. Number only by the
	// reviewed list so two distinct inputs cannot silently share a value.
	return fmt.Sprintf("value_%d", index+1)
}

func inputReference(index int) string { return "{{" + inputName(index) + "}}" }

func safeRecordingURL(url string) bool {
	event := recordings.NavigationEvent(url)
	return !event.Redacted && event.URL == url && len(url) <= 4096 && !strings.Contains(url, "\\")
}

// GenerateWorkflow always reads through the current lease, even for edits.
// An acknowledged entry can be selected again by its committed ID, never by
// scanning another session or guessing which previous capture to include.
func (s *Service) GenerateWorkflow(ctx context.Context, req *recording.GenerateWorkflowRequest) (*GenerateWorkflowResult, error) {
	sessionID := req.GetSessionId()
	owned, err := s.ownedSession(sessionID)
	if err != nil {
		return nil, err
	}
	receipt, err := owned.GetRecordedActions(ctx)
	if err != nil {
		return nil, fmt.Errorf("get recording: %w", err)
	}
	entries := receipt.GetEntries()
	edited := len(req.Entries) > 0
	if edited {
		entries = req.Entries
	}
	if r := req.EntryRange; r != nil {
		if r.Start < 0 || r.End <= r.Start || int(r.End) > len(entries) {
			return nil, errors.New("entry_range must select a non-empty range with an exclusive end")
		}
		entries = entries[r.Start:r.End]
	}
	if len(entries) == 0 {
		return nil, errors.New("no recorded entries selected")
	}
	if edited {
		entries, err = s.reviewedEntries(ctx, sessionID, receipt.Entries, entries)
		if err != nil {
			return nil, err
		}
	}
	var review ReviewRequired
	count := 0
	for i, e := range entries {
		if e.GetContext().GetSource() == base.RecordingSource_RECORDING_SOURCE_OBSERVATION {
			continue
		}
		count++
		if e.GetAction().GetInput().GetIsSensitive() {
			return nil, fmt.Errorf("entry %d requires a human-controlled field. Remove it before saving this recording", i+1)
		}
		if !e.GetContext().GetNeedsConfirmation() {
			continue
		}
		field := ReviewField{ID: e.Id}
		switch {
		case e.GetAction().GetInput() != nil:
			field.Input = inputName(i)
		case e.GetAction().GetNavigate() != nil:
			field.ReplaceURL = true
		}
		review.Entries = append(review.Entries, field)
	}
	if len(review.Entries) > 0 {
		return nil, &review
	}
	var pages []*domain.Page
	if tracker := owned.Pages(); tracker != nil {
		pages, _ = tracker.Snapshot(false)
	}
	flow, err := generateWorkflowFromTimelineEntries(entries, pages)
	if err != nil {
		return nil, err
	}
	// Use the actual launch dimensions, including a profile-selected mobile
	// viewport. Replaying a drag or touch in the desktop default can miss
	// the recorded target even when its selector is stable.
	if v := owned.ActualViewport(); v != nil && v.Width > 0 && v.Height > 0 && v.Width <= 8192 && v.Height <= 8192 {
		flow.Settings = &workflows.WorkflowSettingsV2{ViewportWidth: proto.Int32(int32(v.Width)), ViewportHeight: proto.Int32(int32(v.Height))}
	}
	return &GenerateWorkflowResult{FlowDefinition: flow, EntryCount: count}, nil
}

// Use the recorded page, timing and origin, never those claimed by an edit.
// A fresh manual action may change its target, but cannot turn observation-only
// navigation into an extra replay or supply a literal for captured text.
func (s *Service) reviewedEntries(ctx context.Context, sessionID string, buffered, selected []*timeline.TimelineEntry) ([]*timeline.TimelineEntry, error) {
	byID := make(map[string]*timeline.TimelineEntry, len(buffered))
	for _, e := range buffered {
		byID[e.GetId()] = e
	}
	seen := make(map[string]bool, len(selected))
	out := make([]*timeline.TimelineEntry, len(selected))
	for i, edit := range selected {
		id, err := uuid.Parse(edit.GetId())
		if err != nil || id.String() != edit.GetId() || seen[edit.GetId()] || edit.GetContext().GetSessionId() != sessionID {
			return nil, fmt.Errorf("entry %d must identify a distinct observation in this session", i+1)
		}
		seen[edit.Id] = true
		original := byID[edit.Id]
		if original == nil && s.unifiedRecordingSvc != nil {
			original, err = s.unifiedRecordingSvc.CommittedEntry(ctx, sessionID, id)
			if err != nil {
				return nil, err
			}
		}
		if original == nil {
			return nil, fmt.Errorf("entry %d is unavailable in this recording", i+1)
		}
		// The journal sequences both pages and actions. A review made
		// before acknowledgement can have the driver's action-only sequence.
		// Always compile using the owner's sequence, never the submitted one.
		if edit.SequenceNum != original.SequenceNum {
			edit = proto.CloneOf(edit)
			edit.SequenceNum = original.SequenceNum
		}
		if proto.Equal(edit, original) {
			out[i] = original
			continue
		}
		if original.GetContext().GetSource() == base.RecordingSource_RECORDING_SOURCE_OBSERVATION {
			return nil, fmt.Errorf("entry %d is navigation evidence and cannot be edited", i+1)
		}
		current := proto.CloneOf(original)
		ack := edit.Context.NeedsConfirmation != nil && !edit.Context.GetNeedsConfirmation()
		if ack && current.Context.GetNeedsConfirmation() {
			current.Context.NeedsConfirmation = proto.Bool(false)
			switch {
			case current.Action.GetInput() != nil:
				if edit.GetAction().GetInput().GetValue() != "" {
					return nil, fmt.Errorf("entry %d requires a run-time value, leave the recorded text blank", i+1)
				}
				if edit.GetAction().GetInput() == nil {
					return nil, fmt.Errorf("entry %d is a recorded field", i+1)
				}
			case current.Action.GetNavigate() != nil:
				url := edit.GetAction().GetNavigate().GetUrl()
				if !safeRecordingURL(url) {
					return nil, fmt.Errorf("entry %d requires a public URL without credentials, tokens, query or fragment", i+1)
				}
				current.Action.GetNavigate().Url = url
			}
			if !proto.Equal(current, edit) {
				return nil, fmt.Errorf("entry %d changed during confirmation. Review the original entry", i+1)
			}
			// Preserve even a manual input's redaction after confirming it.
			if input := current.Action.GetInput(); input != nil {
				input.Value = inputReference(i)
				input.ClearFirst = proto.Bool(true)
			}
		} else if edit.GetContext().GetSource() == base.RecordingSource_RECORDING_SOURCE_MANUAL && !current.Context.GetNeedsConfirmation() {
			current.Action = proto.CloneOf(edit.GetAction())
			current.Context.Source = base.RecordingSource_RECORDING_SOURCE_MANUAL.Enum()
			if err := driver.PrepareRecordedEntry(current, sessionID); err != nil {
				return nil, err
			}
			if current.GetContext().GetNeedsConfirmation() {
				return nil, fmt.Errorf("entry %d requires a public destination or a reviewed input. Keep recorded text blank and supply test values at run time", i+1)
			}
		} else {
			return nil, fmt.Errorf("entry %d changed. Review the latest recording or mark the edited action as manual", i+1)
		}
		out[i] = current
	}
	return out, nil
}
