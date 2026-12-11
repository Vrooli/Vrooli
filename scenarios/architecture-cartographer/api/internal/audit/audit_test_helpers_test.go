package audit_test

import (
	"context"
	"testing"
	"time"

	"architecture-cartographer/internal/audit"
	"architecture-cartographer/internal/conflicts"
	"architecture-cartographer/internal/domains"
	"architecture-cartographer/internal/graph"

	"github.com/vrooli/api-core/scheduletest"
)

func newAuditServiceForTest(g graph.Service, d domains.Service, c conflicts.Service, scenarios audit.ScenarioLister, opts ...audit.Option) audit.Service {
	return audit.NewService(g, d, c, nil, nil, scenarios, scheduletest.New(time.Time{}), opts...)
}

func runAudit(t *testing.T, svc audit.Service, input audit.RunInput) audit.Report {
	t.Helper()
	report, err := svc.Run(context.Background(), input)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return report
}

func runAuditAll(t *testing.T, svc audit.Service, input audit.RunAllInput) audit.SweepReport {
	t.Helper()
	report, err := svc.RunAll(context.Background(), input)
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	return report
}
