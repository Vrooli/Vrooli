// Package browserinteraction defines requests for one leased browser turn.
// Device Control owns the session, action implementation and authorization.
package browserinteraction

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Task intentionally has no identity, script, driver or executable fields.
type Task struct {
	Operation string   `json:"operation"`
	Field     string   `json:"field,omitempty"`
	Origin    string   `json:"origin,omitempty"`
	TestID    string   `json:"test_id,omitempty"`
	WaitUntil string   `json:"wait_until,omitempty"`
	SettleMs  int      `json:"settle_ms,omitempty"`
	Selector  string   `json:"selector,omitempty"`
	Ref       string   `json:"ref,omitempty"`
	Value     string   `json:"value,omitempty"`
	URL       string   `json:"url,omitempty"`
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	X         int32    `json:"x,omitempty"`
	Y         int32    `json:"y,omitempty"`
	DeltaX    int32    `json:"delta_x,omitempty"`
	DeltaY    int32    `json:"delta_y,omitempty"`
}

// Actions is the subset of direct controls available to agent tools.
// Observation, evidence access and private field dictation have separate tools.
func Actions() []string {
	return []string{"navigate", "click", "hover", "focus", "fill", "type", "scroll", "keyboard"}
}

var (
	session   = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,511}$`)
	reference = regexp.MustCompile(`^e[0-9]{1,90}$`)
	testID    = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,100}$`)
)

func ValidSessionID(id string) bool  { return session.MatchString(id) }
func ValidReference(ref string) bool { return reference.MatchString(ref) }
func ValidTestID(id string) bool     { return testID.MatchString(id) }

// Validate checks structure only. Origin, consent and the selected target are
// revalidated on the active lease before any action reaches a browser.
func (t Task) Validate() error {
	point := t.X != 0 || t.Y != 0 || t.DeltaX != 0 || t.DeltaY != 0
	key := t.Key != "" || len(t.Modifiers) != 0
	image := t.TestID != "" || t.WaitUntil != "" || t.SettleMs != 0
	target := t.Selector != "" || t.Ref != ""
	if t.Operation == "" {
		return errors.New("browser task requires operation")
	}
	if t.Ref != "" && (t.Selector != "" || !ValidReference(t.Ref)) {
		return errors.New("ref must be an opaque accessibility reference used without a selector")
	}
	if strings.HasPrefix(strings.TrimSpace(t.Selector), "@bas-") {
		return errors.New("use a reference in the ref field")
	}
	if t.Operation != "focus_field" && t.Operation != "dictate" && (t.Field != "" || t.Origin != "") {
		return errors.New("field targeting requires focus_field or dictate")
	}
	switch t.Operation {
	case "receipt", "observe", "read", "locate":
		if target || image || key || point || t.Value != "" || t.URL != "" {
			return errors.New("observation and receipt queries do not accept action parameters")
		}
	case "screenshot":
		if !ValidTestID(t.TestID) || target || key || point || t.URL != "" || t.Value != "" || (t.WaitUntil != "" && t.WaitUntil != "networkidle") || t.SettleMs < 0 || t.SettleMs > 5000 {
			return errors.New("screenshot requires a stable test_id and at most 5000 ms to settle")
		}
	case "focus_field", "dictate":
		if target || image || key || point || t.URL != "" || t.Origin == "" || strings.TrimSpace(t.Field) == "" || (t.Operation == "focus_field" && t.Value != "") {
			return errors.New("field targeting requires field and origin")
		}
	case "navigate":
		if strings.TrimSpace(t.URL) == "" || target || image || key || point || t.Value != "" {
			return errors.New("navigate requires only url")
		}
	case "click", "hover", "focus", "type", "fill":
		if (strings.TrimSpace(t.Selector) == "" && t.Ref == "") || image || key || point || t.URL != "" {
			return errors.New(t.Operation + " requires a selector or ref")
		}
		if t.Operation != "type" && t.Operation != "fill" && t.Value != "" {
			return errors.New(t.Operation + " does not accept a value")
		}
	case "scroll":
		if image || key || target || t.URL != "" || t.Value != "" || !ValidScroll(t.X, t.Y, t.DeltaX, t.DeltaY) {
			return errors.New("scroll requires bounded coordinates and a nonzero bounded delta")
		}
	case "keyboard":
		if image || point || target || t.URL != "" || t.Value != "" || t.Key == "" || len(t.Key) > 32 || strings.ContainsAny(t.Key, "+\x00\r\n") || len(t.Modifiers) > 1 {
			return errors.New("keyboard requires one key and at most one modifier")
		}
		if len(t.Modifiers) == 1 && t.Modifiers[0] != "ctrl" && t.Modifiers[0] != "meta" {
			return errors.New("keyboard modifier must be ctrl or meta")
		}
	default:
		return errors.New("unsupported browser operation")
	}
	return nil
}

func ValidScroll(x, y, dx, dy int32) bool {
	return x >= 0 && x <= 10000 && y >= 0 && y <= 10000 && dx >= -10000 && dx <= 10000 && dy >= -10000 && dy <= 10000 && (dx != 0 || dy != 0)
}

// Sequence runs a bounded list of known actions with no intervening model calls.
type Sequence struct {
	Steps []Task `json:"steps"`
}

func (s Sequence) Validate() error {
	if len(s.Steps) < 1 || len(s.Steps) > 25 {
		return errors.New("supply 1 to 25 browser actions")
	}
	for i, t := range s.Steps {
		if !slices.Contains(Actions(), t.Operation) {
			return fmt.Errorf("step %d requires a browser action", i+1)
		}
		if err := t.Validate(); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return nil
}
