package config

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

func TestEvidencePolicyUsesFolderLimits(t *testing.T) {
	cfg := read(environment.MapReader{
		prefix + "OWNER_RETENTION_ENABLED":       "false",
		prefix + "OWNER_RETENTION_INTERVAL":      "20m",
		prefix + "OWNER_RETENTION_KEEP_COUNT":    "8",
		prefix + "OWNER_RETENTION_MAX_AGE":       "10d",
		prefix + "CAPTURES_RETENTION_MAX_BYTES":  "1GiB",
		prefix + "RECORDINGS_RETENTION_MAX_AGE":  "24h",
		prefix + "EVIDENCE_RETENTION_BATCH_SIZE": "100000",
	})
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	p := cfg.Retention
	if p.Enabled || p.Interval != 20*time.Minute || p.KeepLatest != 8 || p.BatchSize != 100000 ||
		p.Captures.MaxAge != 240*time.Hour || p.Captures.MaxBytes != 1<<30 ||
		p.Recordings.MaxAge != 24*time.Hour || p.Recordings.MaxBytes != 0 {
		t.Fatalf("bad policy: %+v", p)
	}
	def := read(environment.MapReader{}).Retention
	if !def.Enabled || def.Interval != 15*time.Minute || def.BatchSize != 2000 || def.KeepLatest != 0 ||
		def.Recordings.HasAgeBound() || def.Recordings.HasByteBound() || def.Captures.HasAgeBound() || def.Captures.HasByteBound() {
		t.Fatal("unexpected override of the manifest defaults")
	}
}

func TestEvidencePolicyRejectsInvalidLimitsBeforeCleanup(t *testing.T) {
	for name, examples := range map[string][]string{
		"OWNER_RETENTION_ENABLED":       {"maybe"},
		"OWNER_RETENTION_INTERVAL":      {"0h", "-1s", "never"},
		"OWNER_RETENTION_KEEP_COUNT":    {"-1", "always"},
		"OWNER_RETENTION_MAX_AGE":       {"0d", "0s", "-1d", "-1h", "1second"},
		"RECORDINGS_RETENTION_MAX_AGE":  {"0h", "0d", "-100s"},
		"CAPTURES_RETENTION_MAX_BYTES":  {"0", "0GiB", "-1MiB", "invalid"},
		"EVIDENCE_RETENTION_BATCH_SIZE": {"0", "-1", "100001", "invalid"},
	} {
		for _, raw := range examples {
			cfg := read(environment.MapReader{prefix + name: raw})
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), prefix) {
				t.Errorf("accepted %s=%s", name, raw)
			}
		}
	}
}
