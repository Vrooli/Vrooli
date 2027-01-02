package surfaces

import (
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *service) extensionAction(_ http.ResponseWriter, q request) (any, error) {
	if !q.browser() {
		return nil, errUnsupported
	}
	var action browser.ExtensionActionRequest
	if decode(q, &action) != nil {
		return nil, errInvalid
	}
	return s.browsers.ExtensionAction(q.Context(), q.owner, q.browserID, q.token, action)
}

func (s *service) navigationHistory(_ http.ResponseWriter, q request) (any, error) {
	if q.token == "" {
		return nil, browser.ErrLease
	}
	switch {
	case q.agentTab:
		return s.agentTabs.OperatorNavigationHistory(q.Context(), q.owner, q.id, q.token)
	case q.tab != nil:
		return q.tab.NavigationHistory(q.Context(), q.token)
	case q.browser():
		return s.browsers.NavigationHistory(q.Context(), q.owner, q.browserID, q.token)
	default:
		return nil, errUnsupported
	}
}

func (s *service) navigate(w http.ResponseWriter, q request) (any, error) {
	var in struct {
		URL       string                   `json:"url"`
		Operation driver.HistoryNavigation `json:"operation"`
		EntryID   string                   `json:"entryId"`
	}
	if decode(q, &in) != nil || (in.URL == "") == (in.Operation == "") || len(in.URL) > 8192 || (in.Operation == driver.HistoryTraverse) != (in.EntryID != "") || len(in.EntryID) > 128 {
		return nil, errInvalid
	}
	if q.agentTab {
		return s.agentTabNavigate(q, in.URL, in.Operation, in.EntryID)
	}
	if q.tab != nil {
		if q.token == "" {
			return nil, browser.ErrLease
		}
		command := agentaccess.TabInput{Type: "navigate", URL: in.URL, EntryID: in.EntryID}
		if in.Operation != "" {
			command.Type, command.Operation = "history", string(in.Operation)
		}
		address, err := q.tab.Command(q.Context(), q.token, command)
		if err != nil {
			return nil, err
		}
		return map[string]string{"url": address}, nil
	}
	if !q.browser() && !s.native.IsIOSSimulator(q.id) {
		return nil, errUnsupported
	}
	return s.recordings.perform(w, q, recordings.Event{Action: "navigate"}, func(step *recordings.Event, _ *cursor) (any, error) {
		var address string
		var err error
		if !q.browser() {
			if in.Operation != "" {
				return nil, errUnsupported
			}
			address = in.URL
			err = s.native.NavigateIOSSimulator(q.Context(), q.id, q.owner, q.token, address)
		} else if in.Operation == driver.HistoryTraverse {
			address, err = s.browsers.TraverseHistory(q.Context(), q.owner, q.browserID, q.token, in.EntryID)
		} else if in.Operation != "" {
			address, err = s.browsers.NavigateHistory(q.Context(), q.owner, q.browserID, q.token, in.Operation)
		} else {
			address, err = s.browsers.Navigate(q.Context(), q.owner, q.browserID, q.token, in.URL)
		}
		if err == nil && step != nil {
			*step = recordings.NavigationEvent(address)
		}
		return map[string]string{"url": address}, err
	})
}

func (s *service) viewport(_ http.ResponseWriter, q request) (any, error) {
	if !q.browser() {
		return nil, errUnsupported
	}
	var size browser.ViewportSize
	if decode(q, &size) != nil {
		return nil, errInvalid
	}
	return s.browsers.UpdateViewport(q.Context(), q.owner, q.browserID, q.token, size)
}

func (s *service) input(w http.ResponseWriter, q request) (any, error) {
	if q.token == "" {
		return nil, control.ErrDeviceTargetLease
	}
	if q.agentTab {
		var input agentaccess.TabInput
		if decode(q, &input) != nil {
			return nil, errInvalid
		}
		if err := s.agentTabs.OperatorTabInput(q.Context(), q.owner, q.id, q.token, input); err != nil {
			return nil, err
		}
		return map[string]string{"status": "ok"}, nil
	}
	if q.tab != nil {
		var input agentaccess.TabInput
		if decode(q, &input) != nil {
			return nil, errInvalid
		}
		if err := q.tab.Input(q.Context(), q.token, input); err != nil {
			return nil, err
		}
		return map[string]string{"status": "ok"}, nil
	}
	if q.browser() {
		var in browser.InputEvent
		if decode(q, &in) != nil || in.RecordingHint {
			return nil, errInvalid
		}
		return s.recordings.perform(w, q, browserEvent(in), func(step *recordings.Event, c *cursor) (any, error) {
			in.RecordingHint = step != nil && !step.Redacted && (in.Type == "touch" || in.Type == "pointer")
			receipt, err := s.browsers.Input(q.Context(), q.owner, q.browserID, q.token, in)
			if err != nil {
				return nil, err
			}
			if receipt == nil {
				return nil, errInactive
			}
			if step != nil {
				c.pointer.observe(step, in, receipt, c.count)
			}
			return receipt.Public(), nil
		})
	}
	if q.desktop == nil && s.native.IsIOSSimulator(q.id) {
		return nil, errUnsupported
	}
	var input nativeInput
	if decode(q, &input) != nil || !input.valid() {
		return nil, errInvalid
	}
	if q.desktop != nil {
		if !validID(input.FrameRevision) || input.Transport != "" || input.Repeat > 1 || input.Media != "" || input.Property != "" || input.Value != nil || input.Action != "" {
			return nil, errInvalid
		}
	} else if input.FrameRevision != "" || input.Button != "" || input.HorizontalTicks != 0 || input.VerticalTicks != 0 ||
		input.Type == "double_tap" || input.Type == "scroll" {
		return nil, errInvalid
	}
	return s.recordings.perform(w, q, input.event(), func(step *recordings.Event, _ *cursor) (any, error) {
		if q.desktop != nil {
			err := q.desktop.Event(q.Context(), q.token, input.FrameRevision, control.DesktopInput{
				Kind: input.Type, Key: input.Key, Text: input.Text, X: input.X, Y: input.Y, EndX: input.X2, EndY: input.Y2,
				Width: input.Width, Height: input.Height, DurationMS: input.DurationMS, Button: input.Button,
				HorizontalTicks: input.HorizontalTicks, VerticalTicks: input.VerticalTicks,
			})
			return map[string]string{"status": "ok"}, err
		}
		if input.Type == "controller" || input.Type == "clear" {
			result, err := s.native.SetNativeController(q.Context(), q.id, q.owner, q.token, input.ControllerState, time.Duration(input.DurationMS)*time.Millisecond)
			if held, ok := result.(control.ControllerStateResult); step != nil && err == nil && ok && held.ReleaseOK {
				step.ControllerState = held.State
			}
			return result, err
		}
		if input.Type == "tap" || input.Type == "swipe" {
			err := s.native.InputDeviceTarget(q.Context(), q.id, q.owner, q.token, control.DeviceTargetInput{Kind: input.Type,
				X: input.X, Y: input.Y, EndX: input.X2, EndY: input.Y2, Width: input.Width, Height: input.Height, DurationMS: input.DurationMS})
			return map[string]string{"status": "ok"}, err
		}
		audit, err := s.native.ActuateNativeSurface(q.Context(), q.id, q.owner, q.token, input.DirectActuation)
		return map[string]any{"status": "ok", "audit_id": audit.ID, "causation_id": audit.CausationID, "transport": audit.Transport}, err
	})
}

type nativeInput struct {
	control.DirectActuation
	strategy.ControllerState
	FrameRevision   string `json:"frame_revision"`
	Type            string `json:"type"`
	X               *int   `json:"x"`
	Y               *int   `json:"y"`
	X2              *int   `json:"x2"`
	Y2              *int   `json:"y2"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	DurationMS      int    `json:"duration_ms"`
	Button          string `json:"button,omitempty"`
	HorizontalTicks int    `json:"horizontal_ticks,omitempty"`
	VerticalTicks   int    `json:"vertical_ticks,omitempty"`
}

func (in nativeInput) valid() bool {
	if len(in.Transport) > 128 || len(in.Text) > 8192 || len(in.Key) > 96 || len(in.Media) > 96 || len(in.Property) > 128 || in.Action != "" {
		return false
	}
	command := in.Key != "" || in.Text != "" || in.Media != "" || in.Property != ""
	if in.Type == "controller" || in.Type == "clear" {
		if command || in.Transport != "" || in.Value != nil || in.Repeat != 0 || in.X != nil || in.Y != nil || in.X2 != nil || in.Y2 != nil || in.Width != 0 || in.Height != 0 {
			return false
		}
		controls := len(in.Buttons) + len(in.Axes)
		if in.Type == "clear" {
			return controls == 0 && in.DurationMS == 0
		}
		return controls != 0 && in.DurationMS > 0 && in.DurationMS <= 10000
	}
	if len(in.Buttons) != 0 || len(in.Axes) != 0 {
		return false
	}
	if in.Type == "tap" || in.Type == "double_tap" || in.Type == "swipe" || in.Type == "scroll" {
		if command || in.Transport != "" || in.Value != nil || in.Repeat != 0 {
			return false
		}
		if in.Type == "scroll" {
			return in.Button == ""
		}
		return in.HorizontalTicks == 0 && in.VerticalTicks == 0
	}
	if in.X != nil || in.Y != nil || in.X2 != nil || in.Y2 != nil || in.Width != 0 || in.Height != 0 || in.DurationMS != 0 {
		return false
	}
	if !command || in.Repeat < 0 || in.Repeat > 10 || (in.Type != "key" && in.Repeat > 1) {
		return false
	}
	return (in.Key != "") == (in.Type == "key") && (in.Text != "") == (in.Type == "text") &&
		(in.Media != "") == (in.Type == "media") && (in.Property != "") == (in.Type == "property") &&
		(in.Value == nil || in.Type == "property" || in.Type == "media")
}

// Retain command semantics, never character keystrokes. Printable key events
// can reconstruct a password even when no text event was received.
var navigationKey = regexp.MustCompile(`^(?:Arrow(?:Left|Up|Right|Down)|Enter|Escape|Tab|Backspace|Home|End|Delete|PageUp|PageDown|KEYCODE_(?:DPAD_(?:UP|DOWN|LEFT|RIGHT|CENTER)|HOME|BACK|ENTER|APP_SWITCH|MENU|VOLUME_(?:UP|DOWN|MUTE)))$`)
var mediaVerb = regexp.MustCompile(`^(?:play|pause|play-pause|stop|next|previous|rewind|fast-forward|volume-up|volume-down|mute|unmute)$`)

func keyEvent(key string) recordings.Event {
	if navigationKey.MatchString(key) {
		return recordings.Event{Action: "key", Key: key}
	}
	return recordings.Event{Action: "type", Redacted: true}
}

func (in nativeInput) event() recordings.Event {
	switch in.Type {
	case "controller":
		return recordings.Event{Action: in.Type, DurationMS: in.DurationMS}
	case "clear":
		// Each successful hold already includes the neutral release.
		return recordings.Event{}
	case "tap", "double_tap", "swipe":
		return recordings.Event{Action: in.Type, X: in.X, Y: in.Y, X2: in.X2, Y2: in.Y2, Width: in.Width, Height: in.Height, DurationMS: in.DurationMS}
	case "scroll":
		return recordings.Event{Action: in.Type, X: in.X, Y: in.Y, Width: in.Width, Height: in.Height}
	case "key":
		return keyEvent(in.Key)
	case "media":
		if mediaVerb.MatchString(in.Media) && in.Value == nil {
			return recordings.Event{Action: "media", Media: in.Media}
		}
	case "text":
		return recordings.Event{Action: "type", Redacted: true}
	}
	return recordings.Event{Action: in.Type, Redacted: true}
}

func pixel(n *float64) *int {
	if n == nil {
		return nil
	}
	v := int(math.Floor(*n))
	return &v
}

func browserEvent(in browser.InputEvent) recordings.Event {
	step := recordings.Event{X: pixel(in.X), Y: pixel(in.Y)}
	if in.ExpectedViewportWidth != nil && in.ExpectedViewportHeight != nil {
		step.Width, step.Height = *in.ExpectedViewportWidth, *in.ExpectedViewportHeight
	}
	switch in.Type {
	case "pointer":
		if in.Action == "click" || in.Action == "down" || in.Action == "up" {
			step.Action = "drag"
			if in.Action == "click" {
				step.Action = "click"
			}
			step.Redacted = len(in.Modifiers) != 0 || (in.Button != "" && in.Button != "left")
		}
	case "touch":
		step.Action = in.Action
		step.X2, step.Y2 = pixel(in.X2), pixel(in.Y2)
		if in.DurationMS != nil {
			step.DurationMS = *in.DurationMS
		}
	case "keyboard":
		if len(in.Modifiers) > 0 || strings.TrimSpace(in.Key) == "" {
			return recordings.Event{Action: "type", Redacted: true}
		}
		return keyEvent(in.Key)
	case "wheel":
		step.Action, step.DeltaX, step.DeltaY = "scroll", in.DeltaX, in.DeltaY
	}
	return step
}
