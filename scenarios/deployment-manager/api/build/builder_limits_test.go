package build

import (
	"strings"
	"testing"
)

func TestBuildInputsStayWithinTheirOwner(t *testing.T) {
	b := NewBuilder(t.TempDir(), func(string, map[string]interface{}) {})
	for _, spec := range []BuildConfig{
		{Type: "custom", Args: []string{"./local-helper"}},
		{Type: "go", Args: []string{"-toolexec=other"}},
		{Type: "custom", OutputPattern: "../outside", Args: []string{"unknown"}},
	} {
		r, err := b.BuildAll(t.Context(), "app", &spec, []string{"linux-x64"})
		if err != nil || r == nil || len(r.Results) != 1 || r.Results[0].Success {
			t.Fatalf("%+v %v", r, err)
		}
		msg := r.Results[0].Error
		if !strings.Contains(msg, "installed tool") && !strings.Contains(msg, "unsupported build option") && !strings.Contains(msg, "inside the work directory") {
			t.Error(msg)
		}
	}
}
