//go:build darwin

package collectors

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"time"
)

func collectPlatformNetwork(ctx context.Context, c *NetworkCollector) platformNetworkReading {
	linkOutput, err := exec.CommandContext(ctx, "/usr/sbin/netstat", "-ibn").Output()
	if err != nil {
		return platformNetworkReading{status: "failed", reason: fmt.Sprintf("netstat -ibn: %v", err), provenance: "darwin netstat -ibn interface counters"}
	}
	counters, err := parseDarwinNetstatInterfaces(string(linkOutput))
	if err != nil {
		return platformNetworkReading{status: "failed", reason: err.Error(), provenance: "darwin netstat -ibn interface counters"}
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return platformNetworkReading{status: "failed", reason: fmt.Sprintf("enumerate interfaces: %v", err), provenance: "darwin netstat -ibn interface counters"}
	}
	stats := emptyNetworkStats()
	now := time.Now()
	rows := make([]map[string]interface{}, 0, len(interfaces))
	seen := 0
	for _, iface := range interfaces {
		counter, ok := counters[iface.Name]
		if !ok {
			// macOS exposes synthetic interfaces without link counters; skip
			// those rows instead of failing the whole host observation.
			continue
		}
		seen++
		row, rowErr := nativeNetworkInterfaceRow(iface.Name, iface.HardwareAddr.String(), iface.Flags&net.FlagUp != 0, map[string]uint64{
			"bytes_recv":   counter.bytesRecv,
			"packets_recv": counter.packetsRecv,
			"errors_in":    counter.errorsIn,
			"bytes_sent":   counter.bytesSent,
			"packets_sent": counter.packetsSent,
			"errors_out":   counter.errorsOut,
			"dropped_in":   0,
			"dropped_out":  0,
		}, c.rates, 2*c.GetInterval(), "darwin netstat -ibn interface row", now)
		if rowErr != nil {
			return platformNetworkReading{status: "failed", reason: rowErr.Error(), provenance: "darwin netstat -ibn interface counters"}
		}
		rows = append(rows, row)
		for key, value := range map[string]uint64{
			"bytes_recv": counter.bytesRecv, "packets_recv": counter.packetsRecv, "errors_in": counter.errorsIn,
			"bytes_sent": counter.bytesSent, "packets_sent": counter.packetsSent, "errors_out": counter.errorsOut,
		} {
			sum, addErr := addNativeInterfaceCounter(stats[key].(int64), value)
			if addErr != nil {
				return platformNetworkReading{status: "failed", reason: fmt.Sprintf("sum %s: %v", key, addErr), provenance: "darwin netstat -ibn interface counters"}
			}
			stats[key] = sum
		}
	}
	if seen == 0 {
		return platformNetworkReading{status: "failed", reason: "darwin link counters matched no enumerated interface", provenance: "darwin netstat -ibn interface counters"}
	}
	stats["dropped_out"] = int64(0)
	bandwidth := c.bandwidthFromCounters(stats["bytes_recv"].(int64), stats["bytes_sent"].(int64), now)
	values := map[string]interface{}{
		"network_stats":              stats,
		"network_stats_status":       "measured",
		"bandwidth":                  map[string]interface{}{"in_mbps": bandwidth["in_mbps"], "out_mbps": bandwidth["out_mbps"]},
		"interfaces":                 rows,
		"interface_counters_status":  "measured",
		"tcp_connections_provenance": "darwin netstat -anv -p tcp established state",
		"tcp_states_provenance":      "darwin netstat -anv -p tcp",
		"tcp_rate_provenance":        "darwin netstat -anv -p tcp state delta",
	}
	if tcpOutput, tcpErr := exec.CommandContext(ctx, "/usr/sbin/netstat", "-anv", "-p", "tcp").Output(); tcpErr == nil {
		if states, parseErr := parseDarwinTCPStates(string(tcpOutput)); parseErr == nil {
			values["tcp_connections"] = states["established"]
			values["tcp_states"] = states
			for _, state := range []string{"established", "time_wait", "close_wait"} {
				if rate, measured := c.rates.observeGaugeWithin("tcp:"+state, uint64(darwinMaxInt(states[state], 0)), now, 2*c.GetInterval()); measured {
					values[state+"_rate_per_second"] = rate
					values[state+"_rate_status"] = "measured"
				} else {
					values[state+"_rate_status"] = "not_yet_sampled"
				}
			}
		} else {
			values["tcp_states"] = map[string]string{"status": "failed", "reason": parseErr.Error()}
		}
	} else {
		values["tcp_states"] = map[string]string{"status": "failed", "reason": fmt.Sprintf("netstat tcp table: %v", tcpErr)}
	}
	for key, value := range c.bandwidthStateValues() {
		values[key] = value
	}
	return networkReading(values, "darwin netstat -ibn + -anv -p tcp")
}

func darwinMaxInt(value, minimum int) int {
	if value < minimum {
		return minimum
	}
	return value
}
