package focus

import (
	"encoding/json"
	"testing"
	"time"
)

func TestReviewEvidenceJSONUsesUIFieldNames(t *testing.T) {
	updatedAt := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	for name, value := range map[string]any{
		"session note": SessionNote{SessionID: "session-1", LocalDate: "2026-10-02", Note: "saved note", UpdatedAt: updatedAt},
		"pause event":  PauseEvent{ID: "pause-1", SessionID: "session-1", LocalDate: "2026-10-02", Reason: PauseInterrupted, RecordedAt: updatedAt},
	} {
		t.Run(name, func(t *testing.T) {
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"session_id", "local_date"} {
				if _, ok := fields[key]; !ok {
					t.Errorf("JSON is missing %q: %s", key, encoded)
				}
			}
			if _, wrong := fields["SessionID"]; wrong {
				t.Errorf("JSON exposes Go field name instead of snake_case: %s", encoded)
			}
			if name == "session note" {
				for _, key := range []string{"note", "updated_at"} {
					if _, ok := fields[key]; !ok {
						t.Errorf("JSON is missing %q: %s", key, encoded)
					}
				}
			} else {
				for _, key := range []string{"id", "reason", "recorded_at"} {
					if _, ok := fields[key]; !ok {
						t.Errorf("JSON is missing %q: %s", key, encoded)
					}
				}
			}
		})
	}
}
