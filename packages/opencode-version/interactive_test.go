package opencodeversion

import (
	"strings"
	"testing"
)

func TestMergeInteractiveModel(t *testing.T) {
	const existing = `{"provider":{"counter":9007199254740993},"model":"old"}`
	got, err := MergeInteractiveModel(existing, "fixture/local")
	if err != nil || got != `{"model":"fixture/local","provider":{"counter":9007199254740993}}` {
		t.Fatalf("model merge: %s %v", got, err)
	}
	for _, invalid := range []string{"null", "[]", `{"secret":private}`} {
		if got, err := MergeInteractiveModel(invalid, "fixture/local"); err == nil || got != "" || strings.Contains(err.Error(), "private") {
			t.Error("expected a redacted configuration error")
		}
	}
}
