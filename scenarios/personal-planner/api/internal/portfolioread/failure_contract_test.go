package portfolioread

import (
	"strings"
	"testing"
	"time"
)

func TestDecodeRejectsMalformedPayloadAndUnknownStatusEnum(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	valid := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-11T11:00:00Z","freshUntil":"2026-12-12T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Synthetic milestone","status":"active","uncertainty":"unknown"}]}`
	for name, input := range map[string]string{
		"malformed JSON":      strings.TrimSuffix(valid, `}`),
		"unknown status enum": strings.Replace(valid, `"status":"active"`, `"status":"future-status"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode([]byte(input), now); err == nil {
				t.Fatal("invalid payload accepted")
			}
		})
	}
}
