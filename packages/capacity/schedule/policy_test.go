package schedule

import (
	"testing"
	"time"
)

func TestPolicyNormalizedDefaults(t *testing.T) {
	policy, err := Policy{}.Normalized()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if policy.Mode != ModeOn {
		t.Fatalf("mode = %q, want on", policy.Mode)
	}
	if policy.ModelDwell != DefaultModelDwell {
		t.Fatalf("model dwell = %s, want %s", policy.ModelDwell, DefaultModelDwell)
	}
	if policy.DefaultMaxBatch != DefaultMaxBatch {
		t.Fatalf("max batch = %d, want %d", policy.DefaultMaxBatch, DefaultMaxBatch)
	}
	if policy.DeferBase != DefaultDeferBase || policy.DeferCap != DefaultDeferCap {
		t.Fatalf("backoff = %s/%s, want %s/%s", policy.DeferBase, policy.DeferCap, DefaultDeferBase, DefaultDeferCap)
	}
	if policy.LeaseTTL != DefaultLeaseTTL {
		t.Fatalf("lease ttl = %s, want %s", policy.LeaseTTL, DefaultLeaseTTL)
	}
}

func TestPolicyNormalizedRejectsInvalidValues(t *testing.T) {
	cases := map[string]Policy{
		"unknown mode":     {Mode: Mode("turbo")},
		"negative dwell":   {ModelDwell: -time.Second},
		"negative seconds": {MaxSecondsPerHour: -1},
		"negative jobs":    {MaxJobsPerHour: -1},
		"share above one":  {MaxSharePerOwner: 1.5},
		"negative share":   {MaxSharePerOwner: -0.1},
	}
	for name, policy := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := policy.Normalized(); err == nil {
				t.Fatal("expected policy to be rejected")
			}
		})
	}
}

func TestPolicyBackoffGrowsAndCaps(t *testing.T) {
	policy, err := Policy{DeferBase: 30 * time.Second, DeferCap: 5 * time.Minute}.Normalized()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	cases := []struct {
		deferrals int
		want      time.Duration
	}{
		{1, 30 * time.Second},
		{2, 60 * time.Second},
		{3, 120 * time.Second},
		{4, 240 * time.Second},
		{5, 5 * time.Minute},
		{9, 5 * time.Minute},
	}
	for _, test := range cases {
		if got := policy.backoff(test.deferrals); got != test.want {
			t.Fatalf("backoff(%d) = %s, want %s", test.deferrals, got, test.want)
		}
	}
}

func TestParseMode(t *testing.T) {
	cases := map[string]Mode{
		"":         ModeOn,
		"off":      ModeOff,
		" passive": ModePassive,
		"ON":       ModeOn,
	}
	for raw, want := range cases {
		got, err := ParseMode(raw)
		if err != nil {
			t.Fatalf("ParseMode(%q): %v", raw, err)
		}
		if got != want {
			t.Fatalf("ParseMode(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, removed := range []string{"turbo", "idle", "balanced", "eager"} {
		if _, err := ParseMode(removed); err == nil {
			t.Fatalf("ParseMode(%q) was accepted", removed)
		}
	}
}

func TestPolicyMaxBatchClamps(t *testing.T) {
	policy, err := Policy{DefaultMaxBatch: 8}.Normalized()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	jobs := []Job{{MaxBatch: 3}, {MaxBatch: 20}, {MaxBatch: 0}}
	if got := policy.maxBatchFor(jobs); got != 3 {
		t.Fatalf("maxBatchFor = %d, want 3", got)
	}
	if got := policy.maxBatchFor([]Job{{MaxBatch: 20}}); got != 8 {
		t.Fatalf("maxBatchFor = %d, want the policy cap 8", got)
	}
	if got := policy.maxBatchFor(nil); got != 8 {
		t.Fatalf("maxBatchFor(nil) = %d, want 8", got)
	}
}
