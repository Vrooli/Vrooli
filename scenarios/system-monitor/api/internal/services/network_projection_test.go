package services

import (
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func zeroTCPStateInventory() map[string]int {
	return map[string]int{
		"established": 0, "time_wait": 0, "close_wait": 0,
		"fin_wait1": 0, "fin_wait2": 0, "syn_sent": 0, "syn_recv": 0,
		"closing": 0, "last_ack": 0, "new_syn_recv": 0, "listen": 0, "total": 0,
	}
}

func TestNetworkCounterProjectionRequiresAValidObservation(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  map[string]interface{}
		want string
	}{
		{"missing", map[string]interface{}{}, "not_yet_sampled"},
		{"measured zero", map[string]interface{}{"received_bytes": int64(0)}, "measured"},
		{"negative", map[string]interface{}{"received_bytes": int64(-1)}, "failed"},
		{"NaN", map[string]interface{}{"received_bytes": math.NaN()}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := networkCounterState(tc.row, "received_bytes", "bytes")
			if state.Status != tc.want {
				t.Fatalf("status = %q, want %q", state.Status, tc.want)
			}
			if tc.name == "measured zero" && state.Value != 0 {
				t.Fatalf("measured zero lost: %+v", state)
			}
		})
	}
}

func TestNetworkProjectionPreservesCollectorFailureAndUnsupportedStates(t *testing.T) {
	for _, status := range []string{"failed", "unsupported"} {
		details := &models.DetailedMetrics{}
		populateNetworkDetails(details, &collectors.MetricData{Timestamp: time.Now(), Values: map[string]interface{}{
			"status": status, "reason": "native probe unavailable", "tcp_states": map[string]int{"total": 0},
			"interfaces":                []map[string]interface{}{{"name": "eth0", "received_bytes": int64(0)}},
			"interface_counters_status": status,
		}})
		if got := details.NetworkDetails.Capabilities.TCPStates.Status; got != status {
			t.Errorf("TCP capability = %q, want %q", got, status)
		}
		if got := details.NetworkDetails.Capabilities.InterfaceCounters.Status; got != status {
			t.Errorf("interface capability = %q, want %q", got, status)
		}
		if status == "unsupported" && details.NetworkDetails.Interfaces[0].ReceivedBytes.Status != "measured" {
			t.Errorf("valid interface counter should retain its observation even when another capability is unsupported: %+v", details.NetworkDetails.Interfaces[0].ReceivedBytes)
		}
	}
}

func TestNetworkProjectionReadsPlatformEmbeddedCapabilityStatus(t *testing.T) {
	details := &models.DetailedMetrics{}
	populateNetworkDetails(details, &collectors.MetricData{
		Timestamp: time.Now(),
		Tags:      map[string]string{"source": "darwin sysctl if_data"},
		Values: map[string]interface{}{
			"status":                    "measured",
			"tcp_states":                map[string]string{"status": "unsupported", "reason": "PCB enumeration is not enabled"},
			"interface_counters_status": "unsupported",
			"interface_counters_reason": "per-interface counters are not projected",
		},
	})
	if got := details.NetworkDetails.Capabilities.TCPStates; got.Status != "unsupported" || got.Reason != "PCB enumeration is not enabled" || got.Provenance != "darwin sysctl if_data" {
		t.Errorf("embedded TCP capability evidence lost: %+v", got)
	}
	if got := details.NetworkDetails.Capabilities.InterfaceCounters; got.Status != "unsupported" || got.Reason != "per-interface counters are not projected" {
		t.Errorf("interface capability evidence lost: %+v", got)
	}
}

func TestNetworkProjectionKeepsSignalSpecificProvenance(t *testing.T) {
	at := time.Now().UTC()
	details := &models.DetailedMetrics{}
	populateNetworkDetails(details, &collectors.MetricData{
		Timestamp: at,
		Tags:      map[string]string{"source": "linux /proc/net/dev all enumerated interfaces"},
		Values: map[string]interface{}{
			"tcp_states":              map[string]int{"established": 1, "time_wait": 2, "close_wait": 3, "fin_wait1": 0, "fin_wait2": 0, "syn_sent": 0, "syn_recv": 0, "closing": 0, "last_ack": 0, "new_syn_recv": 0, "listen": 4, "total": 10},
			"tcp_states_provenance":   "linux /proc/net/tcp + /proc/net/tcp6",
			"established_rate_status": "measured", "established_rate_per_second": float64(-1),
			"tcp_rate_provenance":       "linux /proc/net/tcp + /proc/net/tcp6 state delta",
			"interfaces":                []map[string]interface{}{{"name": "eth0", "received_bytes": int64(12), "received_packets_per_second": 4.5, "received_packets_rate_status": "measured", "transmitted_packets_rate_status": "not_yet_sampled", "provenance": "linux /proc/net/dev interface row", "observed_at": at}},
			"interface_counters_status": "measured",
		},
	})
	if got := details.NetworkDetails.Capabilities.TCPStates.Provenance; got != "linux /proc/net/tcp + /proc/net/tcp6" {
		t.Errorf("TCP source = %q", got)
	}
	if got := details.NetworkDetails.TCPStates; got.Established != 1 || got.TimeWait != 2 || got.CloseWait != 3 || got.Listen != 4 || got.Total != 10 {
		t.Errorf("TCP state inventory = %+v", got)
	}
	if got := details.NetworkDetails.EstablishedRate; got.Provenance != "linux /proc/net/tcp + /proc/net/tcp6 state delta" || got.Status != "measured" || got.Value != -1 {
		t.Errorf("TCP rate evidence = %+v", got)
	}
	if got := details.NetworkDetails.Interfaces[0].ReceivedBytes; got.Provenance != "linux /proc/net/dev interface row" || !got.ObservedAt.Equal(at) {
		t.Errorf("interface counter evidence = %+v", got)
	}
	iface := details.NetworkDetails.Interfaces[0]
	if iface.ReceivePacketsPerSecond.Status != "measured" || iface.ReceivePacketsPerSecond.Value != 4.5 || iface.ReceivePacketsPerSecond.Units != "packets/second" || iface.ReceivePacketsPerSecond.Provenance != "linux /proc/net/dev interface row" {
		t.Errorf("received packet rate evidence = %+v", iface.ReceivePacketsPerSecond)
	}
	if iface.TransmitPacketsPerSecond.Status != "not_yet_sampled" || iface.TransmitPacketsPerSecond.Units != "packets/second" {
		t.Errorf("missing transmit baseline was not preserved as pending: %+v", iface.TransmitPacketsPerSecond)
	}
}

func TestNetworkProjectionPreservesEveryMeasuredTCPState(t *testing.T) {
	states := map[string]int{
		"established": 1, "time_wait": 2, "close_wait": 3, "fin_wait1": 4,
		"fin_wait2": 5, "syn_sent": 6, "syn_recv": 7, "closing": 8,
		"last_ack": 9, "new_syn_recv": 10, "listen": 11, "total": 66,
	}
	details := &models.DetailedMetrics{}
	populateNetworkDetails(details, &collectors.MetricData{
		Timestamp: time.Now(),
		Values:    map[string]interface{}{"tcp_states": states},
	})

	if got := details.NetworkDetails.Capabilities.TCPStates.Status; got != "measured" {
		t.Fatalf("TCP capability = %q, want measured (%s)", got, details.NetworkDetails.Capabilities.TCPStates.Reason)
	}
	if got := details.NetworkDetails.TCPStates; got.Established != 1 || got.TimeWait != 2 || got.CloseWait != 3 || got.FinWait1 != 4 || got.FinWait2 != 5 || got.SynSent != 6 || got.SynRecv != 7 || got.Closing != 8 || got.LastAck != 9 || got.NewSynRecv != 10 || got.Listen != 11 || got.Total != 66 {
		t.Fatalf("projected TCP state inventory = %+v", got)
	}
}

func TestCurrentTCPConnectionStateUsesTCPTableProvenance(t *testing.T) {
	at := time.Now().UTC()
	state := metricState(&collectors.MetricData{
		CollectorName: "network", Timestamp: at,
		Tags: map[string]string{"source": "linux /proc/net/dev aggregate"},
		Values: map[string]interface{}{
			"status": "measured", "tcp_connections": 4,
			"tcp_connections_provenance": "linux /proc/net/tcp + /proc/net/tcp6 established state",
		},
	}, "tcp_connections", "TCP inventory unavailable")
	if state.Status != "measured" || state.Value != 4 || state.Provenance != "linux /proc/net/tcp + /proc/net/tcp6 established state" || !state.ObservedAt.Equal(at) {
		t.Fatalf("current TCP connection evidence = %+v", state)
	}
}

func TestCurrentTCPRateUsesTCPDeltaProvenance(t *testing.T) {
	at := time.Now().UTC()
	state := metricState(&collectors.MetricData{
		CollectorName: "network", Timestamp: at,
		Tags: map[string]string{"source": "linux /proc/net/dev aggregate"},
		Values: map[string]interface{}{
			"established_rate_status": "measured", "established_rate_per_second": float64(-2),
			"tcp_rate_provenance": "linux /proc/net/tcp + /proc/net/tcp6 state delta",
		},
	}, "established_rate_per_second", "not sampled")
	if state.Status != "measured" || state.Value != -2 || state.Provenance != "linux /proc/net/tcp + /proc/net/tcp6 state delta" || state.Units != "connections/second" || !state.ObservedAt.Equal(at) {
		t.Fatalf("current TCP rate evidence = %+v", state)
	}
}

func TestNetworkProjectionFailsIncompleteOrNegativeTCPInventory(t *testing.T) {
	for _, states := range []map[string]int{
		{"established": 0, "time_wait": 0, "close_wait": 0, "listen": 0},
		{"established": 0, "time_wait": 0, "close_wait": 0, "listen": 0, "total": -1},
		{"established": 1, "time_wait": 0, "close_wait": 0, "fin_wait1": 0, "fin_wait2": 0, "syn_sent": 0, "syn_recv": 0, "closing": 0, "last_ack": 0, "new_syn_recv": 0, "listen": 0, "total": 0},
	} {
		details := &models.DetailedMetrics{}
		populateNetworkDetails(details, &collectors.MetricData{Values: map[string]interface{}{"tcp_states": states}})
		if got := details.NetworkDetails.Capabilities.TCPStates.Status; got != "failed" {
			t.Errorf("TCP capability = %q for invalid inventory %v", got, states)
		}
	}
}

func TestNetworkProjectionDoesNotInventPortUsage(t *testing.T) {
	at := time.Now().UTC()
	for _, tc := range []struct {
		name string
		data map[string]interface{}
		want string
	}{
		{name: "missing capability", data: map[string]interface{}{}, want: "unsupported"},
		{name: "explicit failure", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "failed", "reason": "proc table unreadable"}}, want: "failed"},
		{name: "valid measured counts", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "measured", "used": int64(2), "total": int64(100)}}, want: "measured"},
		{name: "invalid measured counts", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "measured", "used": int64(-1), "total": int64(100)}}, want: "failed"},
		{name: "wrong type", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "measured", "used": "0", "total": int64(100)}}, want: "failed"},
		{name: "fractional count", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "measured", "used": float64(1.5), "total": int64(100)}}, want: "failed"},
		{name: "nonfinite count", data: map[string]interface{}{"port_usage": map[string]interface{}{"status": "measured", "used": math.NaN(), "total": int64(100)}}, want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			details := &models.DetailedMetrics{}
			populateNetworkDetails(details, &collectors.MetricData{Timestamp: at, Tags: map[string]string{"source": "fixture network backend"}, Values: tc.data})
			got := details.NetworkDetails.PortUsage
			if got.Status != tc.want || got.Provenance != "fixture network backend" || !got.ObservedAt.Equal(at) {
				t.Fatalf("port usage evidence = %+v, want status %q and source time", got, tc.want)
			}
			if tc.want != "measured" && (got.Used != 0 || got.Total != 0) {
				t.Fatalf("unmeasured port usage retained numeric values: %+v", got)
			}
			if tc.name == "explicit failure" && got.Reason != "proc table unreadable" {
				t.Fatalf("failure reason = %q", got.Reason)
			}
		})
	}
}

func TestMeasuredNetworkEvidenceRequiresObservationTime(t *testing.T) {
	data := &collectors.MetricData{Tags: map[string]string{"source": "linux procfs"}, Values: map[string]interface{}{
		"tcp_states": zeroTCPStateInventory(),
		"bandwidth":  map[string]interface{}{"in_mbps": float64(0)}, "bandwidth_in_status": "measured",
	}}
	capability := networkCapabilityState(data, "tcp_states", "linux procfs")
	bandwidth := networkBandwidthState(data, "in_mbps", "bandwidth_in")
	rate := networkRateState(map[string]interface{}{"established_rate_status": "measured", "established_rate_per_second": float64(0)}, "established_rate_per_second")
	witnessNetworkState(&rate, data, "connections/second")
	for name, state := range map[string]models.MetricState{"TCP states": capability, "bandwidth": bandwidth, "rate": rate} {
		if state.Status != "failed" || state.Value != 0 || state.Reason == "" {
			t.Errorf("%s without an observation time = %+v, want failed without a value", name, state)
		}
	}
}

func TestNetworkBandwidthProjectionKeepsFirstSamplePendingAndMeasuredZero(t *testing.T) {
	at := time.Now().UTC()
	data := &collectors.MetricData{Timestamp: at, Tags: map[string]string{"source": "linux procfs"}, Values: map[string]interface{}{
		"bandwidth":           map[string]interface{}{"in_mbps": float64(0), "out_mbps": float64(0)},
		"bandwidth_in_status": "not_yet_sampled", "bandwidth_in_reason": "waiting for baseline",
		"bandwidth_out_status": "measured",
	}}
	details := &models.DetailedMetrics{}
	populateNetworkDetails(details, data)
	if got := details.NetworkDetails.BandwidthIn; got.Status != "not_yet_sampled" || got.Reason != "waiting for baseline" || got.Units != "Mbps" || got.Provenance != "linux procfs" {
		t.Errorf("pending bandwidth observation = %+v", got)
	}
	if got := details.NetworkDetails.BandwidthOut; got.Status != "measured" || got.Value != 0 || got.Units != "Mbps" || !got.ObservedAt.Equal(at) {
		t.Errorf("measured zero bandwidth observation = %+v", got)
	}
}

func TestNetworkBandwidthWithoutStatusCannotPromoteCompatibilityZero(t *testing.T) {
	state := networkBandwidthState(&collectors.MetricData{Values: map[string]interface{}{
		"bandwidth": map[string]interface{}{"in_mbps": float64(0)},
	}}, "in_mbps", "bandwidth_in")
	if state.Status != "not_yet_sampled" {
		t.Fatalf("statusless bandwidth = %+v, want pending", state)
	}
}

func TestNetworkRateHonorsExplicitPendingAndInvalidMeasurements(t *testing.T) {
	if got := networkRateState(map[string]interface{}{"established_rate_status": "not_yet_sampled", "established_rate_per_second": float64(0)}, "established_rate_per_second").Status; got != "not_yet_sampled" {
		t.Fatalf("explicit pending rate was promoted to %q", got)
	}
	if got := networkRateState(map[string]interface{}{"established_rate_status": "measured", "established_rate_per_second": math.Inf(1)}, "established_rate_per_second").Status; got != "failed" {
		t.Fatalf("invalid measured rate status = %q", got)
	}
}
