package driver

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/proto"
)

// PrepareRecordedEntry is the common ingress for callbacks, buffered receipts
// and journal writes. Only typed observations for this recording may enter.
func PrepareRecordedEntry(entry *timeline.TimelineEntry, sessionID string) error {
	if sessionID == "" || entry.GetSequenceNum() < 0 || !entry.GetTimestamp().IsValid() {
		return errors.New("recording requires a session, timestamp and sequence")
	}
	if id, err := uuid.Parse(entry.GetId()); err != nil || id == uuid.Nil || id.String() != entry.GetId() {
		return errors.New("invalid recording entry ID")
	}
	primary, secondary, err := actions.RecordingTargets(entry.GetAction())
	if err != nil {
		return err
	}
	ctx := entry.GetContext()
	if ctx == nil {
		ctx = &base.EventContext{}
	}
	if origin := ctx.GetOrigin(); origin != nil && ctx.GetSessionId() != sessionID {
		return errors.New("recording entry origin does not match session")
	}
	if ctx.GetSource() == base.RecordingSource_RECORDING_SOURCE_OBSERVATION && entry.GetAction().GetNavigate() == nil {
		return errors.New("only committed navigation can be observation-only")
	}
	// Never forward execution state, extracted data or driver diagnostics.
	entry.Context = &base.EventContext{
		Origin: &base.EventContext_SessionId{SessionId: sessionID},
		Source: ctx.GetSource().Enum(), Success: ctx.Success,
		NeedsConfirmation: ctx.NeedsConfirmation,
	}
	entry.TraceId, entry.CorrelationId, entry.NodeId, entry.StepIndex, entry.Aggregates = nil, nil, nil, nil, nil
	action := entry.GetAction()
	if primary != nil {
		*primary = captureSelector(*primary)
	}
	if secondary != nil {
		*secondary = captureSelector(*secondary)
	}
	if g := action.GetGesture(); g != nil {
		g.TraceLabel = nil
	}
	if input := action.GetInput(); input != nil {
		if actions.PrivateRecordedInput(action) {
			input.IsSensitive = proto.Bool(true)
		}
		if input.Value != "" || !input.GetClearFirst() || entry.Context.GetSource() != base.RecordingSource_RECORDING_SOURCE_MANUAL {
			entry.Context.NeedsConfirmation = proto.Bool(true)
		}
	}
	RedactSensitiveTimelineEntry(entry)
	if nav := action.GetNavigate(); nav != nil {
		if nav.GetScenario() != "" || nav.GetScenarioPath() != "" || nav.GetDestinationType() == a.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO {
			return errors.New("recorded navigation requires a public URL")
		}
		event := recordings.NavigationEvent(nav.Url)
		nav.Url = event.URL
		if event.Redacted {
			entry.Context.NeedsConfirmation = proto.Bool(true)
		}
	}
	if m := action.Metadata; m != nil {
		m.Label = nil
		m.SelectorCandidates = slices.DeleteFunc(m.SelectorCandidates, func(s *domain.SelectorCandidate) bool {
			return !recordings.SafeSelector(s.GetValue())
		})
		if e := m.ElementSnapshot; e != nil {
			e.InnerText, e.AriaLabel, e.ClassName = "", "", ""
			if !recordings.SafeSelector("#" + e.Id) {
				e.Id = ""
			}
			e.Attributes = nil
		}
	}
	if t := entry.Telemetry; t != nil {
		t.Url = recordings.NavigationEvent(t.Url).URL
		t.HighlightRegions, t.MaskRegions = nil, nil
		t.Screenshot, t.DomSnapshot, t.ConsoleLogArtifact, t.NetworkEventArtifact = nil, nil, nil, nil
		for i, frame := range t.FramePath {
			t.FramePath[i] = captureSelector(frame)
		}
	}
	return nil
}

// Attribute and text locators can contain the very field or URL being
// removed. Keep structural CSS and the recorder's bounded stable anchors.
var structuralCSS = regexp.MustCompile(`^[a-zA-Z0-9_#.*>:() -]+$`)

func captureSelector(s string) string {
	if recordings.SafeSelector(s) || len(s) <= 384 && structuralCSS.MatchString(s) {
		return s
	}
	return ""
}

// RedactSensitiveTimelineEntry also runs on execution receipts. Keep their
// evidence and outcome intact while omitting typed values and page data fields.
func RedactSensitiveTimelineEntry(entry *timeline.TimelineEntry) bool {
	action := entry.GetAction()
	changed := false
	if input := action.GetInput(); input != nil {
		input.Value = ""
		changed = true
	}
	if meta := action.GetMetadata().GetElementSnapshot(); meta != nil {
		if strings.EqualFold(meta.TagName, "input") || strings.EqualFold(meta.TagName, "textarea") {
			meta.InnerText = ""
			changed = true
		}
		for name := range meta.Attributes {
			if strings.EqualFold(name, "value") || strings.HasPrefix(strings.ToLower(name), "data-") {
				delete(meta.Attributes, name)
				changed = true
			}
		}
	}
	return changed
}
