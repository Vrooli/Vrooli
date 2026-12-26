package agentaccess

import "testing"

func TestTabInputOnlyAtomicBoundedActions(t *testing.T) {
	e := &tabViewport{tabInputURL: "https://example.test/", tabInputSource: "frame", tabViewportWidth: 100, tabViewportHeight: 80}
	x, y := int32(99), int32(79)
	for _, tc := range []struct {
		in   TabInput
		want string
	}{
		{TabInput{Type: "keyboard", Text: "hello"}, "insert_text"},
		{TabInput{Type: "keyboard", Key: "Enter"}, "press_key"},
		{TabInput{Type: "keyboard", Key: "F5"}, ""},
		{TabInput{Type: "keyboard", Key: "Tab", Modifiers: []string{"Alt"}}, ""},
		{TabInput{Type: "pointer", Button: "left", Action: "down", X: &x, Y: &y}, ""},
		{TabInput{Type: "pointer", Button: "left", Action: "click", X: &x}, ""},
		{TabInput{Type: "pointer", Button: "left", Action: "click", X: &x, Y: &x}, ""},
		{TabInput{Type: "wheel", X: &x, Y: &y, DY: 10001}, ""},
		{TabInput{Type: "wheel", X: &x, Y: &y, DY: -12}, "scroll"},
	} {
		tc.in.Source, tc.in.Width, tc.in.Height = "frame", 100, 80
		a, err := tc.in.action(e, nil)
		if (err == nil) != (tc.want != "") || a.Type != tc.want {
			t.Errorf("input %+v yielded %+v, %v", tc.in, a, err)
		}
	}
}
