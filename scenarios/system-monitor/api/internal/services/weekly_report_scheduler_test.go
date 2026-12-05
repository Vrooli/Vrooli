package services

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

type recordingWeeklyReportGenerator struct {
	types []string
}

func (g *recordingWeeklyReportGenerator) GenerateReport(_ context.Context, reportType string) (*models.EnhancedSystemReport, error) {
	g.types = append(g.types, reportType)
	return &models.EnhancedSystemReport{ReportID: "weekly-test", OwnerResources: models.OwnerResourceReport{}}, nil
}

func TestNextWeeklyReportTimeFollowsConfiguredMondayNineSchedule(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		now  string
		want string
	}{
		{"before monday", "2026-12-04T09:00:00-05:00", "2026-12-07T09:00:00-05:00"},
		{"after monday schedule", "2026-12-07T09:00:01-05:00", "2026-12-14T09:00:00-05:00"},
		{"exact schedule instant", "2026-12-07T09:00:00-05:00", "2026-12-14T09:00:00-05:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			want, err := time.Parse(time.RFC3339, tc.want)
			if err != nil {
				t.Fatal(err)
			}
			if got := NextWeeklyReportTime(now, loc); !got.Equal(want) {
				t.Fatalf("NextWeeklyReportTime(%s) = %s, want %s", now, got, want)
			}
		})
	}
}

func TestWeeklyReportSchedulerUsesSystemMonitorWeeklyReportPath(t *testing.T) {
	generator := &recordingWeeklyReportGenerator{}
	scheduler := NewWeeklyReportScheduler(generator, nil)
	scheduler.runOnce(context.Background())
	if len(generator.types) != 1 || generator.types[0] != "weekly" {
		t.Fatalf("GenerateReport calls = %v, want [weekly]", generator.types)
	}
}
