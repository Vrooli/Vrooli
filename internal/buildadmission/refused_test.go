package buildadmission

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

func TestRefusedTellsAPersonWhyAndTheLogTheRest(t *testing.T) {
	const detail = "host memory PSI some.avg10 12.50%"
	said := map[string]kernel.Refusal{}
	for _, refusal := range []kernel.Refusal{kernel.Pressured, kernel.Insufficient, kernel.Unsensed, kernel.Unsized, ""} {
		var log bytes.Buffer
		err := Refused(slog.New(slog.NewTextHandler(&log, nil)), "notes api", capacity.Verdict{Kind: "deny", Refusal: string(refusal), Reason: detail})
		text := err.Error()
		if strings.Contains(text, detail) || strings.ContainsAny(text, "\n%") || strings.Contains(text, "admission") {
			t.Errorf("%q isn't for a person: %q", refusal, text)
		}
		if about := strings.Contains(text, "too little free memory"); about != (refusal == kernel.Pressured || refusal == kernel.Insufficient) {
			t.Errorf("%q is told as %q", refusal, text)
		}
		for _, want := range []string{detail, "notes api", "build admission deny"} {
			if !strings.Contains(log.String(), want) {
				t.Errorf("%q: the log lacks %q: %s", refusal, want, log.String())
			}
		}
		said[text] = refusal
	}
	if len(said) != 3 {
		t.Errorf("%d different sentences, want one for memory, one for not seeing it and one for the rest", len(said))
	}
}
