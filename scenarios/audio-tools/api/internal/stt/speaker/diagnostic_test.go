package speaker

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"audio-tools/internal/stt/pipeline"
)

func TestUnavailableSpeakerDiagnosticDoesNotExposeEnrollment(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		var buf bytes.Buffer
		cfg := pipeline.SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .4, ProfileIDs: []string{"private-name"}, FallbackWithoutVerification: fallback}
		verifier, _ := NewStreamStages(t.Context(), cfg, nil, log.New(&buf, "", 0))
		v := verifier.Evaluate(t.Context(), []byte{0, 0})
		if v.Allowed != fallback || v.Matched || v.Applied {
			t.Fatalf("unexpected verdict: %+v", v)
		}
		entry := buf.String()
		if !strings.Contains(entry, "phase=unavailable matched=false") || strings.Contains(entry, "private-name") || strings.Contains(entry, "not configured") {
			t.Fatalf("unexpected diagnostic %q", entry)
		}
	}
}
