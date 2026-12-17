package agentaccess

import "testing"

func TestTabInputOnlyAtomicBoundedActions(t *testing.T) {
	e := &entry{tabInputURL: "https://example.test/", tabInputSource: "frame", tabViewportWidth: 100, tabViewportHeight: 80}
	x, y := int32(99), int32(79)
	for _, tc := range []struct {
		in   tabInput
		want string
	}{
		{tabInput{Type: "keyboard", Text: "hello"}, "insert_text"},
		{tabInput{Type: "keyboard", Key: "Enter"}, "press_key"},
		{tabInput{Type: "keyboard", Key: "F5"}, ""},
		{tabInput{Type: "keyboard", Key: "Tab", Modifiers: []string{"Alt"}}, ""},
		{tabInput{Type: "pointer", Button: "left", Action: "down", X: &x, Y: &y}, ""},
		{tabInput{Type: "pointer", Button: "left", Action: "click", X: &x}, ""},
		{tabInput{Type: "pointer", Button: "left", Action: "click", X: &x, Y: &x}, ""},
		{tabInput{Type: "wheel", X: &x, Y: &y, DY: 10001}, ""},
		{tabInput{Type: "wheel", X: &x, Y: &y, DY: -12}, "scroll"},
	} {
		tc.in.Source, tc.in.Width, tc.in.Height = "frame", 100, 80
		a, err := tc.in.action(e)
		if (err == nil) != (tc.want != "") || a.Type != tc.want {
			t.Errorf("input %+v yielded %+v, %v", tc.in, a, err)
		}
	}
}
