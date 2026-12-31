package plans

import (
	"fmt"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
)

func sharedIDs(a, b []string) int {
	seen := make(map[string]bool, len(a))
	for _, v := range a {
		if v != "" {
			seen[v] = true
		}
	}
	n := 0
	for _, v := range b {
		if seen[v] {
			n++
			delete(seen, v)
		}
	}
	return n
}

func retentionBuckets(p *plansv1.RetentionPolicy) [6]int32 {
	return [6]int32{p.GetKeepLatest(), p.GetKeepHourly(), p.GetKeepDaily(), p.GetKeepWeekly(), p.GetKeepMonthly(), p.GetKeepAnnual()}
}

// Kopia expiration applies to a source in a repository. A plan ID alone
// does not isolate that source from another writer's retention policy.
func retentionWarnings(plans []*plansv1.Plan) []string {
	var out []string
	for i, a := range plans {
		if !a.GetEnabled() || a.GetSchedule() == "" {
			continue
		}
		for _, b := range plans[:i] {
			if !b.GetEnabled() || b.GetSchedule() == "" || retentionBuckets(a.Retention) == retentionBuckets(b.Retention) {
				continue
			}
			if sharedIDs(a.DestinationIds, b.DestinationIds) == 0 {
				continue
			}
			if n := sharedIDs(a.TargetIds, b.TargetIds); n > 0 {
				out = append(out, fmt.Sprintf("Review %q and %q. They schedule %d shared target(s) on a common destination with different retention settings. Verify source identity and restore coverage before expiring snapshots.", b.Name, a.Name, n))
			}
		}
	}
	return out
}
