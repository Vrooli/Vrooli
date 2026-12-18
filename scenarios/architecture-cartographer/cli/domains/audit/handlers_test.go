package audit

import (
	"testing"

	auditv1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture-cartographer/v1/audit"
)

func TestFreshnessName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value auditv1.SnapshotFreshness
		want  string
	}{
		{name: "metadata unavailable", value: auditv1.SnapshotFreshness_SNAPSHOT_FRESHNESS_UNSPECIFIED, want: "unspecified"},
		{name: "cached", value: auditv1.SnapshotFreshness_SNAPSHOT_FRESHNESS_CACHED, want: "cached"},
		{name: "re-extracted", value: auditv1.SnapshotFreshness_SNAPSHOT_FRESHNESS_RE_EXTRACTED, want: "re-extracted"},
		{name: "fresh", value: auditv1.SnapshotFreshness_SNAPSHOT_FRESHNESS_FRESH, want: "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := freshnessName(tc.value); got != tc.want {
				t.Fatalf("freshnessName(%v) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}
