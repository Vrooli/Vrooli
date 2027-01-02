package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func TestNetworkRateEvidenceSurvivesSQLiteReopenAndHistoryRead(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "network.db")
	at := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	repo, err := NewRepository(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	err = repo.SaveMetricCycle(context.Background(), "network-cycle", at, []repository.MetricObservation{{
		CollectorName: "network",
		Values: map[string]interface{}{
			"status": "measured", "tcp_connections": 4,
			"tcp_connections_provenance": "linux TCP state inventory",
			"established_rate_status":    "measured", "established_rate_per_second": float64(-1),
			"time_wait_rate_status": "not_yet_sampled", "time_wait_rate_reason": "first interval", "time_wait_rate_per_second": float64(0),
			"close_wait_rate_status": "failed", "close_wait_rate_reason": "counter reset", "close_wait_rate_per_second": float64(0),
			"source": "linux interface counters", "tcp_rate_provenance": "linux TCP state delta", "bandwidth": map[string]interface{}{"in_mbps": float64(0), "out_mbps": float64(0)},
			"bandwidth_in_status": "measured", "bandwidth_out_status": "failed", "bandwidth_out_reason": "counter reset",
			"interfaces": []map[string]interface{}{{
				"name": "eth0", "up": true, "provenance": "linux /proc/net/dev interface row", "observed_at": at,
				"received_bytes": int64(1200), "received_packets": int64(30),
				"received_packets_per_second": float64(7.5), "received_packets_rate_status": "measured",
				"transmitted_packets_rate_status": "not_yet_sampled", "transmitted_packets_rate_reason": "first sample",
			}},
		},
	}})
	if err != nil {
		repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewRepository(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, err := reopened.GetMetrics(context.Background(), repository.MetricsFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("history rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if state := row.ConnectionsState; state.Status != "measured" || state.Value != 4 || state.Provenance != "linux TCP state inventory" || state.Units != "count" || !state.ObservedAt.Equal(at) {
		t.Errorf("TCP connection count evidence lost: %+v", state)
	}
	if state := row.NetworkEstablishedRate; state.Status != "measured" || state.Value != -1 || state.Units != "connections/second" || state.Provenance != "linux TCP state delta" || state.CycleID != "network-cycle" || !state.ObservedAt.Equal(at) {
		t.Errorf("signed measured rate evidence lost: %+v", state)
	}
	if state := row.NetworkTimeWaitRate; state.Status != "not_yet_sampled" || state.Value != 0 || state.Reason != "first interval" {
		t.Errorf("pending rate promoted or metadata lost: %+v", state)
	}
	if state := row.NetworkCloseWaitRate; state.Status != "failed" || state.Value != 0 || state.Reason != "counter reset" {
		t.Errorf("failed rate promoted or metadata lost: %+v", state)
	}
	if state := row.NetworkBandwidthIn; state.Status != "measured" || state.Value != 0 || state.Units != "Mbps" || state.Provenance != "linux interface counters" || state.CycleID != "network-cycle" || !state.ObservedAt.Equal(at) {
		t.Errorf("measured-zero persisted bandwidth evidence lost: %+v", state)
	}
	if state := row.NetworkBandwidthOut; state.Status != "failed" || state.Value != 0 || state.Reason != "counter reset" || state.Provenance != "linux interface counters" {
		t.Errorf("failed persisted bandwidth evidence lost: %+v", state)
	}
	if len(row.NetworkInterfaces) != 1 {
		t.Fatalf("historical interfaces = %+v, want one", row.NetworkInterfaces)
	}
	iface := row.NetworkInterfaces[0]
	if iface.Name != "eth0" || iface.ReceivedBytes.Status != "measured" || iface.ReceivedBytes.Value != 1200 {
		t.Errorf("interface identity/counter lost after SQLite reopen: %+v", iface)
	}
	if state := iface.ReceivePacketsPerSecond; state.Status != "measured" || state.Value != 7.5 || state.Units != "packets/second" || state.Provenance != "linux /proc/net/dev interface row" || state.CycleID != "network-cycle" || !state.ObservedAt.Equal(at) {
		t.Errorf("packet rate evidence lost after SQLite reopen: %+v", state)
	}
	if state := iface.TransmitPacketsPerSecond; state.Status != "not_yet_sampled" || state.Reason != "first sample" || state.Value != 0 {
		t.Errorf("pending packet rate was promoted after SQLite reopen: %+v", state)
	}
}
