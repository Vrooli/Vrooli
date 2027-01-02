package resourcecli

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/resources"
)

func TestStatusAsksNowOnlyWhenToldHowOrWhom(t *testing.T) {
	for _, tc := range []struct {
		args               []string
		live, health, fast bool
	}{
		{nil, false, false, true},
		{[]string{"--live"}, true, false, true},
		{[]string{"--fast"}, true, false, true},
		{[]string{"--no-fast"}, true, false, false},
		{[]string{"--health-only"}, true, true, true},
		{[]string{"ollama"}, false, false, false},
		{[]string{"ollama", "--health-only", "--no-fast"}, true, true, false},
	} {
		req, err := ParseStatusRequest(tc.args)
		if err != nil || req.Live != tc.live || req.HealthOnly != tc.health || req.Fast != tc.fast {
			t.Fatalf("args=%v request=%+v err=%v", tc.args, req, err)
		}
	}
}

func TestSeenSaysHowOldAnObservationIs(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for want, at := range map[string]time.Time{
		"never":          {},
		"now":            now.Add(-time.Second),
		"1m30s ago":      now.Add(-90 * time.Second),
		"20m1s ago, old": now.Add(-resources.StatusStaleAfter - time.Second),
	} {
		if got := seenLabel(at, now); got != want {
			t.Errorf("seen at %v = %q, want %q", at, got, want)
		}
	}
}
