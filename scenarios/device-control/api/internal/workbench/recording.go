package workbench

import (
	"crypto/sha256"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	recordactions "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	livecapture "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/live-capture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The Studio handoff names a stopped timeline, never a browser context,
// credential or lease. An imported file is an untrusted authoring input and
// cannot choose a recording ID or attach itself to a Studio recording.
type recordingDraft struct {
	Name        string             `json:"name"`
	RecordingID string             `json:"recording_id,omitempty"`
	Events      []recordings.Event `json:"events,omitempty"`
	Interrupted bool               `json:"interrupted,omitempty"`
}

func (s *service) browserRecording(r *http.Request, owner string) (any, error) {
	var req recordingDraft
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	if req.RecordingID != "" {
		if req.Events != nil || req.Interrupted {
			return nil, invalid("Choose one recording source.")
		}
		snapshot, err := recordings.ReadStopped(r.Context(), s.db, owner, req.RecordingID)
		if err != nil {
			return nil, err
		}
		if snapshot.Kind != "browser" || snapshot.State != "stopped" {
			return nil, invalid("Choose a stopped browser recording.")
		}
		req.Events = snapshot.Events
		req.Interrupted = snapshot.Interrupted
		// Opening the same timeline twice should resume the draft, never
		// overwrite a repair or create duplicate programs after a lost reply.
		id = uuid.NewHash(sha256.New(), uuid.NameSpaceOID, []byte(owner+"\x00recording:"+snapshot.ID), 8).String()
	} else if len(req.Events) > 1000 {
		return nil, invalid("Select an export with at most 1000 actions.")
	} else {
		// An import has no trusted browser observations. Every click stands alone.
		for i := range req.Events {
			req.Events[i].Document, req.Events[i].ClickCount = 0, 0
		}
	}
	def, err := recordedDefinition(req.Events, req.Interrupted)
	if err != nil {
		return nil, err
	}
	encoded, err := protojson.Marshal(def)
	if err != nil {
		return nil, err
	}
	if len(encoded) > 1900<<10 {
		return nil, invalid("Split the recording into shorter sections.")
	}
	candidate := program{ID: id, Name: req.Name, RecordingID: req.RecordingID, Kind: "browser", Definition: encoded}
	item, err := s.saveProgram(r.Context(), owner, candidate)
	var problemDetail problem
	if req.RecordingID != "" && errors.As(err, &problemDetail) && problemDetail.Status == http.StatusConflict {
		first, readErr := s.revision(r.Context(), owner, id, 1)
		if readErr == nil && first.RecordingID == req.RecordingID && first.Kind == "browser" {
			return map[string]string{"id": id}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": item.ID}, nil
}

func recordedDefinition(events []recordings.Event, interrupted bool) (*browser.WorkflowDefinitionV2, error) {
	if len(events) == 0 || len(events) > 4096 {
		return nil, invalid("Record at least one browser action.")
	}
	settings := &browser.WorkflowSettingsV2{ViewportWidth: proto.Int32(1440), ViewportHeight: proto.Int32(900)}
	def := &browser.WorkflowDefinitionV2{Settings: settings}
	appendNode := func(id string, action *actions.ActionDefinition) {
		node := &browser.WorkflowNodeV2{Id: id, Action: action}
		if n := len(def.Nodes); n > 0 {
			def.Edges = append(def.Edges, &browser.WorkflowEdgeV2{Id: "to-" + id, Source: def.Nodes[n-1].Id, Target: id})
		}
		def.Nodes = append(def.Nodes, node)
	}
	if events[0].Action != "navigate" {
		appendNode("open", recordedAction(recordings.Event{Action: "navigate"}))
	}
	previous, hasViewport := -1, false
	for _, event := range events {
		if event.Seq <= previous || event.At == nil || event.At.IsZero() {
			return nil, invalid("Recording actions must have a timestamp and increasing sequence.")
		}
		previous = event.Seq
		if len(event.FramePath) > 8 || slices.ContainsFunc(event.FramePath, func(s string) bool { return !recordings.SafeSelector(s) }) {
			return nil, invalid("Choose a recording with valid browser frame selectors.")
		}
		if !hasViewport && event.Width > 0 && event.Height > 0 && event.Width <= 8192 && event.Height <= 8192 {
			settings.ViewportWidth = proto.Int32(int32(event.Width))
			settings.ViewportHeight = proto.Int32(int32(event.Height))
			hasViewport = true
		}
	}
	var frame []string
	for i := 0; i < len(events); i++ {
		event := events[i]
		id := "recorded-" + strconv.Itoa(event.Seq)
		// Keys follow focus. Pointer and touch receipts name the active frame.
		// A fresh navigation resets the frame in the browser.
		if event.Action == "navigate" {
			frame = nil
		} else if event.Action != "type" && event.Action != "key" {
			transition := 0
			livecapture.AppendFramePathTransition(func(action *actions.ActionDefinition) {
				transition++
				appendNode(id+"-frame-"+strconv.Itoa(transition), action)
			}, frame, event.FramePath)
			frame = event.FramePath
		}
		action := recordedAction(event)
		if action.GetClick() != nil && event.ClickCount == 1 {
			start := i
			for i+1 < len(events) && nextRecordedClick(events[i], events[i+1]) {
				i++
			}
			if i > start {
				if event.Action == "tap" {
					event.Action = "double-tap"
					action = recordedAction(event)
				} else {
					action.GetClick().ClickCount = proto.Int32(int32(i - start + 1))
				}
			}
		}
		appendNode(id, action)
	}
	// Never turn a clipped ending into a silently complete program. A blank
	// step is visible in the editor and cannot pass the owner's validation.
	if interrupted {
		appendNode("interrupted", nil)
	}
	return def, nil
}

func nextRecordedClick(a, b recordings.Event) bool {
	if a.Redacted || b.Redacted || b.Seq != a.Seq+1 || a.Action != b.Action || a.Document <= 0 || a.Document != b.Document ||
		a.Width != b.Width || a.Height != b.Height || !slices.Equal(a.FramePath, b.FramePath) || !recordings.SafeSelector(a.Selector) ||
		(a.Action == "tap" && b.ClickCount != 2) || b.ClickCount < 2 || b.ClickCount > 3 {
		return false
	}
	asClick := func(e recordings.Event) *actions.ClickParams {
		return &actions.ClickParams{Selector: e.Selector, ClickCount: proto.Int32(int32(e.ClickCount))}
	}
	return recordactions.NextClickOrdinal(asClick(a), asClick(b), *a.At, *b.At)
}

var replayKey = regexp.MustCompile(`^(Enter|Tab|Backspace|Delete|Escape|ArrowUp|ArrowDown|ArrowLeft|ArrowRight|Home|End|PageUp|PageDown|Space)$`)

func recordedAction(event recordings.Event) *actions.ActionDefinition {
	action := &actions.ActionDefinition{}
	if !recordings.SafeSelector(event.Selector) {
		event.Selector = ""
	}
	switch event.Action {
	case "navigate":
		nav := &actions.NavigateParams{DestinationType: actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_URL.Enum()}
		safe := recordings.NavigationEvent(event.URL)
		if !event.Redacted && !safe.Redacted && len(safe.URL) <= 4096 && !strings.Contains(safe.URL, "\\") {
			nav.Url = safe.URL
		}
		action.Type = actions.ActionType_ACTION_TYPE_NAVIGATE
		action.Params = &actions.ActionDefinition_Navigate{Navigate: nav}
	case "type":
		action.Type = actions.ActionType_ACTION_TYPE_INPUT
		action.Params = &actions.ActionDefinition_Input{Input: &actions.InputParams{
			Selector: event.Selector, Value: "{{value_" + strconv.Itoa(event.Seq) + "}}",
		}}
	case "click", "tap":
		click := &actions.ClickParams{}
		if !event.Redacted {
			click.Selector = event.Selector
		}
		action.Type = actions.ActionType_ACTION_TYPE_CLICK
		action.Params = &actions.ActionDefinition_Click{Click: click}
	case "drag":
		drop := &actions.DragDropParams{}
		if !event.Redacted {
			drop.SourceSelector = event.Selector
			if recordings.SafeSelector(event.TargetSelector) {
				drop.TargetSelector = proto.String(event.TargetSelector)
				offset := func(n *int) *int32 {
					if n == nil || *n < -8192 || *n > 8192 {
						return nil
					}
					return proto.Int32(int32(*n))
				}
				drop.TargetOffsetX, drop.TargetOffsetY = offset(event.TargetOffsetX), offset(event.TargetOffsetY)
			}
		}
		action.Type = actions.ActionType_ACTION_TYPE_DRAG_DROP
		action.Params = &actions.ActionDefinition_DragDrop{DragDrop: drop}
	case "swipe", "long-press", "double-tap":
		gesture := recordedGesture(event)
		if gesture == nil {
			return nil // An untrusted or missing anchor cannot default to the page center.
		}
		recordactions.SetRecordedGestureTrace(gesture)
		action.Type = actions.ActionType_ACTION_TYPE_GESTURE
		action.Params = &actions.ActionDefinition_Gesture{Gesture: gesture}
	case "key":
		key := &actions.KeyboardParams{}
		if !event.Redacted && replayKey.MatchString(event.Key) {
			key.Key = proto.String(event.Key)
		}
		action.Type = actions.ActionType_ACTION_TYPE_KEYBOARD
		action.Params = &actions.ActionDefinition_Keyboard{Keyboard: key}
	case "scroll":
		delta := func(v *float64) *int32 {
			if v == nil || event.Redacted || math.Abs(*v) > 1e6 {
				return nil
			}
			return proto.Int32(int32(math.Round(*v)))
		}
		action.Type = actions.ActionType_ACTION_TYPE_SCROLL
		action.Params = &actions.ActionDefinition_Scroll{Scroll: &actions.ScrollParams{DeltaX: delta(event.DeltaX), DeltaY: delta(event.DeltaY)}}
	default:
		return nil
	}
	if (event.Action == "click" || event.Action == "type") && event.Selector == "" && event.X != nil && event.Y != nil {
		action.Metadata = &actions.ActionMetadata{Label: proto.String(event.Action + " (" + strconv.Itoa(*event.X) + ", " + strconv.Itoa(*event.Y) + ")")}
	}
	return action
}

func recordedGesture(e recordings.Event) *actions.GestureParams {
	if e.Redacted || e.Selector == "" {
		return nil
	}
	g := &actions.GestureParams{Selector: proto.String(e.Selector)}
	if e.Action == "double-tap" {
		g.GestureType = actions.GestureType_GESTURE_TYPE_DOUBLE_TAP
		return g
	}
	if e.DurationMS < 1 || e.DurationMS > 4000 {
		return nil
	}
	g.DurationMs = proto.Int32(int32(e.DurationMS))
	if e.Action == "long-press" {
		if e.DurationMS < 500 {
			return nil
		}
		g.GestureType = actions.GestureType_GESTURE_TYPE_LONG_PRESS
		return g
	}
	for _, p := range []*int{e.X, e.Y, e.X2, e.Y2} {
		if p == nil || *p < 0 || *p > 8192 {
			return nil
		}
	}
	dx, dy := *e.X2-*e.X, *e.Y2-*e.Y
	if dx == 0 && dy == 0 {
		return nil
	}
	g.GestureType = actions.GestureType_GESTURE_TYPE_SWIPE
	if math.Abs(float64(dx)) > math.Abs(float64(dy)) {
		g.Direction = actions.SwipeDirection_SWIPE_DIRECTION_RIGHT.Enum()
		if dx < 0 {
			g.Direction = actions.SwipeDirection_SWIPE_DIRECTION_LEFT.Enum()
		}
		g.Distance = proto.Int32(int32(math.Abs(float64(dx))))
	} else {
		g.Direction = actions.SwipeDirection_SWIPE_DIRECTION_DOWN.Enum()
		if dy < 0 {
			g.Direction = actions.SwipeDirection_SWIPE_DIRECTION_UP.Enum()
		}
		g.Distance = proto.Int32(int32(math.Abs(float64(dy))))
	}
	return g
}
