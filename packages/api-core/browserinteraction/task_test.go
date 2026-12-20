package browserinteraction

import "testing"

func TestLiveInputVocabulary(t *testing.T) {
	valid := []Task{
		{Operation: "navigate", URL: "https://example.test"},
		{Operation: "click", Ref: "e1"},
		{Operation: "focus", Ref: "e9"},
		{Operation: "hover", Selector: "button"},
		{Operation: "fill", Ref: "e9", Value: ""},
		{Operation: "type", Selector: "input", Value: "a"},
		{Operation: "scroll", DeltaY: 30},
		{Operation: "keyboard", Key: "Tab"},
	}
	admitted := make(map[string]bool)
	for _, task := range valid {
		if err := task.Validate(); err != nil {
			t.Errorf("%s: %v", task.Operation, err)
		}
		admitted[task.Operation] = true
	}
	for _, name := range Actions() {
		if !admitted[name] {
			t.Errorf("missing working example for %s", name)
		}
		delete(admitted, name)
	}
	if len(admitted) > 0 {
		t.Errorf("actions missing from catalog: %v", admitted)
	}
}

func TestMismatchedParametersAndUnsafeSegments(t *testing.T) {
	for _, task := range []Task{
		{Operation: "navigate", URL: "https://example.test", Key: "x"},
		{Operation: "click", Selector: "@bas-ref:e1"},
		{Operation: "click", Selector: "button", Ref: "e1"},
		{Operation: "type", Selector: "textarea", X: 10},
		{Operation: "scroll", X: -1, DeltaX: 5},
		{Operation: "keyboard", Key: "Control+o"},
		{Operation: "keyboard", Key: "Enter", Modifiers: []string{"alt"}},
		{Operation: "read", URL: "https://example.test"},
		{Operation: "receipt", TestID: "foreign"},
		{Operation: "screenshot", TestID: "ok", DeltaY: -100},
		{Operation: "launch"},
	} {
		if task.Validate() == nil {
			t.Errorf("accepted invalid %s parameters", task.Operation)
		}
	}
	for _, name := range []string{".", "..", "../id", "%2f", "host/session", "id?user"} {
		if ValidSessionID(name) {
			t.Errorf("accepted session %q", name)
		}
	}
}
