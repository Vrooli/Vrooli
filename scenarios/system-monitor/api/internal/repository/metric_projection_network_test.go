package repository

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestHydrateNetworkHistoryPreservesRateStateAndZero(t *testing.T) {
	at := time.Now().UTC()
	for _, tc := range []struct {
		name, status string
		value        interface{}
		want         string
		wantValue    float64
	}{
		{"first sample", "not_yet_sampled", float64(0), "not_yet_sampled", 0},
		{"failed observation", "failed", float64(12), "failed", 0},
		{"genuine zero", "measured", float64(0), "measured", 0},
		{"unsupported", "unsupported", nil, "unsupported", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]interface{}{"tcp_connections": 0, "established_rate_status": tc.status, "source": "linux interface counters", "tcp_rate_provenance": "linux TCP state delta"}
			if tc.value != nil {
				values["established_rate_per_second"] = tc.value
			}
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "cycle-1", at, "network", values)
			got := response.NetworkEstablishedRate
			if got.Status != tc.want {
				t.Fatalf("rate status = %q, want %q (%+v)", got.Status, tc.want, got)
			}
			if got.Value != tc.wantValue {
				t.Fatalf("rate value = %v, want %v", got.Value, tc.wantValue)
			}
			wantObservedAt := at
			if tc.want != "measured" {
				wantObservedAt = time.Time{}
			}
			if got.Units != "connections/second" || got.ObservedAt != wantObservedAt || got.CycleID != "cycle-1" {
				t.Fatalf("rate witness was lost: %+v", got)
			}
			if got.Provenance != "linux TCP state delta" {
				t.Fatalf("signal-specific source was replaced by aggregate source: %+v", got)
			}
		})
	}
}

func TestHydrateNetworkConnectionCountKeepsTCPTableSource(t *testing.T) {
	at := time.Now().UTC()
	response := &models.MetricsResponse{}
	HydrateMetricObservation(response, "tcp-cycle", at, "network", map[string]interface{}{
		"status": "measured", "tcp_connections": 12,
		"source":                     "linux /proc/net/dev aggregate",
		"tcp_connections_provenance": "linux /proc/net/tcp + /proc/net/tcp6 established state",
	})
	if got := response.ConnectionsState; got.Status != "measured" || got.Value != 12 || got.Provenance != "linux /proc/net/tcp + /proc/net/tcp6 established state" || got.Units != "count" || !got.ObservedAt.Equal(at) {
		t.Fatalf("TCP connection history evidence = %+v", got)
	}
}

func TestHydrateNetworkHistoryFailsMeasuredRateWithoutValidValue(t *testing.T) {
	response := &models.MetricsResponse{}
	HydrateMetricObservation(response, "cycle-2", time.Now(), "network", map[string]interface{}{
		"established_rate_status": "measured", "established_rate_per_second": "not-a-number",
	})
	if response.NetworkEstablishedRate.Status != "failed" {
		t.Fatalf("state = %+v, want failed", response.NetworkEstablishedRate)
	}
}

func TestHydrateNetworkBandwidthPreservesExplicitStateAndSource(t *testing.T) {
	at := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, status string
		value        interface{}
		want         string
	}{
		{"pending zero", "not_yet_sampled", float64(0), "not_yet_sampled"},
		{"failed placeholder", "failed", float64(0), "failed"},
		{"measured zero", "measured", float64(0), "measured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]interface{}{
				"status": "measured", "source": "linux procfs",
				"bandwidth":           map[string]interface{}{"in_mbps": tc.value},
				"bandwidth_in_status": tc.status,
			}
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "cycle-bandwidth", at, "network", values)
			got := response.NetworkBandwidthIn
			wantObservedAt := at
			if tc.want != "measured" {
				wantObservedAt = time.Time{}
			}
			if got.Status != tc.want || got.Units != "Mbps" || got.Provenance != "linux procfs" || got.CycleID != "cycle-bandwidth" || got.ObservedAt != wantObservedAt {
				t.Fatalf("bandwidth evidence = %+v", got)
			}
		})
	}
}

func TestHydratePerInterfaceHistoryPreservesIdentityAndRateStates(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	response := &models.MetricsResponse{}
	HydrateMetricObservation(response, "interface-cycle", at, "network", map[string]interface{}{
		"source": "linux /proc/net/dev all interfaces",
		"interfaces": []interface{}{map[string]interface{}{
			"name": "eth0", "up": true, "provenance": "linux /proc/net/dev interface row", "observed_at": at.Format(time.RFC3339Nano),
			"received_bytes": float64(1000), "received_packets": float64(20),
			"received_packets_per_second": float64(4.5), "received_packets_rate_status": "measured",
			"transmitted_packets_rate_status": "not_yet_sampled", "transmitted_packets_rate_reason": "waiting for baseline",
		}},
	})
	if len(response.NetworkInterfaces) != 1 {
		t.Fatalf("interfaces = %+v, want one persisted interface", response.NetworkInterfaces)
	}
	iface := response.NetworkInterfaces[0]
	if iface.Name != "eth0" || iface.ReceivedBytes.Status != "measured" || iface.ReceivedBytes.Value != 1000 || iface.ReceivedBytes.Units != "bytes" {
		t.Fatalf("counter identity or units lost: %+v", iface)
	}
	if got := iface.ReceivePacketsPerSecond; got.Status != "measured" || got.Value != 4.5 || got.Units != "packets/second" || got.Provenance != "linux /proc/net/dev interface row" || got.CycleID != "interface-cycle" || !got.ObservedAt.Equal(at) {
		t.Fatalf("measured per-interface rate evidence lost: %+v", got)
	}
	if got := iface.TransmitPacketsPerSecond; got.Status != "not_yet_sampled" || got.Value != 0 || got.Reason != "waiting for baseline" || got.Units != "packets/second" {
		t.Fatalf("pending rate was promoted or lost its reason: %+v", got)
	}
}

func TestHydratePerInterfaceHistoryFailsMeasuredRateWithInvalidObservationTime(t *testing.T) {
	response := &models.MetricsResponse{}
	HydrateMetricObservation(response, "invalid-interface-cycle", time.Now().UTC(), "network", map[string]interface{}{
		"interfaces": []interface{}{map[string]interface{}{
			"name": "eth0", "observed_at": "not-a-timestamp", "received_packets_per_second": float64(10), "received_packets_rate_status": "measured",
		}},
	})
	if got := response.NetworkInterfaces[0].ReceivePacketsPerSecond; got.Status != "failed" || got.Value != 0 || got.Reason == "" {
		t.Fatalf("invalid interface timestamp appears healthy: %+v", got)
	}
}
