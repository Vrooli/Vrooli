package androidadb

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestApplicationStatusOnlyAcceptsBoundedMetadataRows(t *testing.T) {
	got := parseApplicationStatus("Row: 0 key=home.connected, value=true\nRow: 1 key=home.pause_reason, value=start-SecurityException\n")
	require.Equal(t, "true", got["home.connected"])
	require.Nil(t, parseApplicationStatus("Row: 0 key=home.connected, value=true\nRow: 1 key=home.connected, value=false\n"))
	require.Nil(t, parseApplicationStatus("Error: permission denied"))
	require.Nil(t, parseApplicationStatus("Row: 0 key=note, value=private text with spaces\n"))
	require.Nil(t, parseApplicationStatus("Row: 0 key=home.connected, value=true\nRow: 1 key=note, value=private text with spaces\n"))
	require.Nil(t, parseApplicationStatus("Row: 0 key=home.connected, value=true\nError: incomplete provider response\n"))
}

func TestApplicationStatusAcceptsCompletePortalDiagnosticsResponse(t *testing.T) {
	keys := []string{
		"home.capability", "assistant.role", "home.requested", "home.allowed", "home.connected", "home.foreground",
		"home.pause_reason", "home.previous", "home.last_stock_class", "home.boot.current", "home.boot.route_attempted",
		"home.boot.broadcast_seen", "home.boot.service_connected", "home.boot.evidence_state", "home.broadcast_time_ms",
		"home.last_event", "home.last_event_time_ms", "home.default.state", "home.default.activity", "home.default.package",
		"home.default.build_version_code", "home.default.build_version_name", "home.default.observed_at_ms",
		"process.started_at_ms", "process.started_boot_count", "process.build_version_code", "process.build_version_name",
		"process.exit.state", "process.exit.reason", "process.exit.reason_code", "process.exit.status",
		"process.exit.importance", "process.exit.timestamp_ms", "process.exit.observed_at_ms",
		"ui.page", "ui.browser", "ui.loading", "ui.cache_hits", "ui.page_builds",
		"ui.switch.home", "ui.switch.tv_apps", "ui.switch.settings",
	}
	require.Greater(t, len(keys), 32, "fixture must exceed the old parser limit")
	lines := make([]string, 0, len(keys))
	for i, key := range keys {
		lines = append(lines, fmt.Sprintf("Row: %d key=%s, value=observed", i, key))
	}
	providerRows := strings.Join(lines, "\n")
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial shell am get-current-user": []byte("0\n"),
		"adb -s serial shell content query --user 0 --uri content://com.vrooli.portal.tv.home.vrooli.status/state": []byte(providerRows),
	}}
	result, err := NewWithRunner(runner, "serial").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{
		Operation: "app-status", Package: "com.vrooli.portal.tv.home",
	})
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, result.Status)
	require.Len(t, result.ApplicationStatus, len(keys))
	require.Equal(t, "observed", result.ApplicationStatus["home.boot.evidence_state"])
	require.Equal(t, "observed", result.ApplicationStatus["home.default.activity"])
	overflow := make([]string, maxApplicationStatusRows+1)
	for i := range overflow {
		overflow[i] = fmt.Sprintf("Row: %d key=overflow_%02d, value=value", i, i)
	}
	require.Nil(t, parseApplicationStatus(strings.Join(overflow, "\n")))
}
