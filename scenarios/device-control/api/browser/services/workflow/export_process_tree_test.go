package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestExportPerformanceArtifactsPublishesOnlyBoundProcessProvenance(t *testing.T) {
	id, session := uuid.New(), uuid.New()
	root, dest := t.TempDir(), t.TempDir()
	writePerfArtifacts(t, root, id, true)
	path := filepath.Join(root, id.String(), "artifacts", "performance", processTreeFile)
	receipt := map[string]any{
		"contract": "bas.browser-process-tree.v2", "capture_id": id.String(), "session_id": session.String(), "lease_id_sha256": strings.Repeat("f", 64),
		"status": "unknown", "platform": "linux", "cpu_clock_ticks_per_second": nil, "cpu_clock_source": "unavailable-from-current-owner",
		"process_lifetime_accounting": "sampled-snapshot-only", "process_lifetime_coverage_complete": false, "process_lifetime_sample_interval_ms": 100,
		"cpu_time_ms": nil, "cpu_percent_avg": nil, "peak_rss_bytes": nil, "sample_count": 4,
		"argv": []string{"never-export"}, "username": "never-export", "uid": 42, "root_pid": 73, "host_boot_id": "never-export", "reason": "never-export",
	}
	write := func() {
		raw, err := json.Marshal(receipt)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, raw, 0600))
	}
	write()
	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(root)}
	require.NoError(t, svc.exportPerformanceArtifacts(t.Context(), id, dest))
	served, err := os.ReadFile(filepath.Join(dest, "performance", processTreeFile))
	require.NoError(t, err)
	require.NotContains(t, string(served), "never-export")
	var public map[string]any
	require.NoError(t, json.Unmarshal(served, &public))
	for _, key := range []string{"username", "argv", "uid", "root_pid", "host_boot_id", "reason"} {
		require.NotContains(t, public, key)
	}
	require.Equal(t, id.String(), public["capture_id"])
	require.Equal(t, session.String(), public["session_id"])
	require.Equal(t, "unknown", public["status"])
	require.Equal(t, float64(4), public["sample_count"])
	for _, key := range []string{"cpu_percent_avg", "cpu_time_ms", "peak_rss_bytes"} {
		require.Contains(t, public, key)
		require.Nil(t, public[key])
	}
	for key, bad := range map[string]any{"status": "measured", "cpu_time_ms": 11, "capture_id": uuid.NewString(), "session_id": "account", "lease_id_sha256": "raw-lease", "process_lifetime_coverage_complete": true} {
		before := receipt[key]
		receipt[key] = bad
		write()
		rejected := t.TempDir()
		require.Error(t, svc.exportPerformanceArtifacts(t.Context(), id, rejected))
		require.NoFileExists(t, filepath.Join(rejected, "performance", processTreeFile))
		receipt[key] = before
	}
}
