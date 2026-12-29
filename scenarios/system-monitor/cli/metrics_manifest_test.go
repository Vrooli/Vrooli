package main

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	taskspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

func TestMetricsManifestCoverage(t *testing.T) {
	raw, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	cliapp.RequireProtoServiceCoverage(t, raw, metricspb.File_system_monitor_v1_metrics_metrics_proto, "MetricsService")
}

func TestTasksManifestCoverage(t *testing.T) {
	raw, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	cliapp.RequireProtoServiceCoverage(t, raw, taskspb.File_system_monitor_v1_tasks_tasks_proto, "TaskService")
}
