package destinationreadiness

import (
	"data-backup-manager/internal/capacity"
	"strings"
	"testing"
)

func TestWriteShortfallAndRetentionAdvice(t *testing.T) {
	e := capacity.Estimate{Policy: capacity.PolicyStrict, Confidence: capacity.Estimated, AdmissionBytes: 3 << 30, ForecastBytes: 6 << 30, Basis: "first_copy=2 GiB"}
	now := checkCapacity(2<<30, e)
	if now.Severity != SeverityFail || !strings.Contains(now.Message, "first_copy=") || !strings.Contains(now.NextAction, capacity.HumanBytes(1<<30)) {
		t.Fatalf("write shortfall: %+v", now)
	}
	later := checkCapacity(4<<30, e)
	if later.Severity != SeverityFail || !strings.Contains(later.NextAction, "retention forecast") || strings.Contains(later.NextAction, "first copies") {
		t.Fatalf("forecast: %+v", later)
	}
}
