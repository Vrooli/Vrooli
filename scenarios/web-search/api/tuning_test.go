package main

import (
	"testing"
	"time"
)

// The control surface must never stop boot: malformed or out-of-range values
// fall back to zero ("use the compiled default"), valid values pass through.
func TestTuningFromEnv(t *testing.T) {
	t.Run("unset means compiled defaults", func(t *testing.T) {
		got := tuningFromEnv(func(string) string { return "" })
		if got != (Tuning{}) {
			t.Fatalf("expected zero Tuning with no env set, got %+v", got)
		}
	})

	t.Run("valid overrides pass through", func(t *testing.T) {
		env := map[string]string{
			"WEB_SEARCH_HIGH_CONFIDENCE_THRESHOLD": "0.9",
			"WEB_SEARCH_DECAY_HALF_LIFE":           "2160h",
			"WEB_SEARCH_MAX_GATHER_FINDINGS":       "10",
			"WEB_SEARCH_L3_MAX_LOOPS":              "6",
			"WEB_SEARCH_GOVERNOR_CAPACITY":         "120",
			"WEB_SEARCH_CACHE_TTL":                 "30s",
		}
		got := tuningFromEnv(func(k string) string { return env[k] })
		want := Tuning{
			ConfidenceGate:   0.9,
			DecayHalfLife:    2160 * time.Hour,
			GatherCap:        10,
			MaxResearchLoops: 6,
			GovernorCapacity: 120,
			CacheTTL:         30 * time.Second,
		}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("malformed and non-positive values are ignored", func(t *testing.T) {
		env := map[string]string{
			"WEB_SEARCH_HIGH_CONFIDENCE_THRESHOLD": "not-a-number",
			"WEB_SEARCH_DECAY_HALF_LIFE":           "-24h",
			"WEB_SEARCH_MAX_GATHER_FINDINGS":       "0",
			"WEB_SEARCH_GOVERNOR_CAPACITY":         "-1",
			"WEB_SEARCH_CACHE_TTL":                 "five minutes",
		}
		got := tuningFromEnv(func(k string) string { return env[k] })
		if got != (Tuning{}) {
			t.Fatalf("expected zero Tuning for malformed env, got %+v", got)
		}
	})
}

func TestInvalidConfidenceGate(t *testing.T) {
	for _, bad := range []string{"NaN", "Inf", "1.01", "0", "-0.1"} {
		if got := confidenceThreshold(bad); got != 0 {
			t.Errorf("%s produced %v", bad, got)
		}
	}
}
