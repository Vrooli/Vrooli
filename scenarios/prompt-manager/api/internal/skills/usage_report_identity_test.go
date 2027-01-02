package skills

import (
	"context"
	"errors"
	"testing"
	"time"

	"prompt-manager/internal/skillreads"
	"prompt-manager/internal/store"
)

type identityReportRepository struct{ rows []skillreads.Read }

func (r identityReportRepository) Append(context.Context, skillreads.Read, time.Time, int, time.Duration) error {
	return nil
}
func (r identityReportRepository) ReadSince(context.Context, time.Duration, time.Time) ([]skillreads.Read, error) {
	return r.rows, nil
}
func (r identityReportRepository) RecordReceipt(context.Context, string, string, time.Time, time.Duration) error {
	return nil
}
func (r identityReportRepository) Receipt(context.Context, string, string) (skillreads.Receipt, bool, error) {
	return skillreads.Receipt{}, false, nil
}

type identityReportResolver map[string]store.SkillUsageIdentity

func (r identityReportResolver) UsageIdentityIndex(context.Context) (map[string]store.SkillUsageIdentity, error) {
	return r, nil
}

type unavailableIdentityResolver struct{}

func (unavailableIdentityResolver) UsageIdentityIndex(context.Context) (map[string]store.SkillUsageIdentity, error) {
	return nil, errors.New("catalog unavailable")
}

func TestSkillUsageReportJoinsCurrentCatalogIdentity(t *testing.T) {
	reads := skillreads.NewService(identityReportRepository{rows: []skillreads.Read{{SkillID: "retired-demo", At: time.Now().UTC().Format(time.RFC3339)}}})
	calls := store.NewDiscoveryCallStore(t.TempDir())
	if err := calls.Append(store.DiscoveryCall{Results: []store.DiscoveryCallResult{{ID: "retired-demo"}, {ID: "active-demo"}, {ID: "pending-demo"}}}); err != nil {
		t.Fatal(err)
	}
	reporter := NewUsageReporter(reads, calls)
	reporter.SetIdentityResolver(identityReportResolver{
		"retired-demo": {Status: "retired", Pack: "core", LifecycleAction: "retired", RetiredAt: "2026-12-13T00:00:00Z"},
		"active-demo":  {Status: "active", Pack: "core"},
		"pending-demo": {Status: "unresolved", Pack: "core", LifecycleAction: "retire_requested"},
	})

	report, err := reporter.Report(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if report.CatalogStatus != "available" || len(report.Rows) != 3 {
		t.Fatalf("report status/rows = %q/%d", report.CatalogStatus, len(report.Rows))
	}
	byID := map[string]SkillUsageRow{}
	for _, row := range report.Rows {
		byID[row.SkillID] = row
	}
	if row := byID["retired-demo"]; row.CatalogStatus != "retired" || row.CatalogPack != "core" || row.LifecycleAction != "retired" {
		t.Fatalf("catalog identity = %#v", row)
	}
	if len(report.Unread) != 1 || report.Unread[0] != "active-demo" {
		t.Fatalf("unread shortlist includes historical/unresolved IDs or omits active identity: %#v", report.Unread)
	}

	reporter.SetIdentityResolver(unavailableIdentityResolver{})
	report, err = reporter.Report(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if report.CatalogStatus != "unavailable" || len(report.Unread) != 0 || report.Rows[0].CatalogStatus != "unresolved" {
		t.Fatalf("unavailable catalog should suppress unread candidates and label rows unresolved: %#v", report)
	}
}
