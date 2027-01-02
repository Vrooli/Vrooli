package plans

import (
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
	"strings"
	"testing"
)

func TestRetentionWarnings(t *testing.T) {
	a := &plansv1.Plan{Name: "daily", Enabled: true, Schedule: "24h", TargetIds: []string{"x", "y", "x"}, DestinationIds: []string{"a"}}
	b := &plansv1.Plan{Name: "weekly", Enabled: true, Schedule: "168h", TargetIds: []string{"x", "x"}, DestinationIds: []string{"a", "b"}, Retention: &plansv1.RetentionPolicy{KeepWeekly: 4}}
	check := func(n int) {
		t.Helper()
		w := retentionWarnings([]*plansv1.Plan{nil, a, b})
		if len(w) != n || n > 0 && !strings.Contains(w[0], "1 shared") {
			t.Fatal(w)
		}
	}
	check(1)
	b.Enabled = false
	check(0)
	b.Enabled = true
	b.Schedule = ""
	check(0)
	b.Schedule = "24h"
	a.DestinationIds = []string{"c"}
	check(0)
	a.DestinationIds = []string{"a"}
	a.Retention = b.Retention
	check(0)
	a.Retention = nil
	b.TargetIds = []string{"z"}
	check(0)
}
