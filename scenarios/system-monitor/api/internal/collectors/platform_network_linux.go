//go:build linux

package collectors

import (
	"context"
	"os"
	"time"
)

// readNetDevSnapshot sums every interface row exposed by /proc/net/dev and
// returns per-interface rows from that same read.
func readNetDevSnapshot(ctx context.Context, tracker *counterRateTracker, maxRateInterval time.Duration) (netDevStats, []map[string]interface{}, error) {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return netDevStats{}, nil, err
	}
	text := string(raw)
	total, err := aggregateNetDevStats(ctx, text)
	if err != nil {
		return netDevStats{}, nil, err
	}
	interfaces, err := netDevInterfacesFromRaw(ctx, text, tracker, maxRateInterval)
	if err != nil {
		return netDevStats{}, nil, err
	}
	return total, interfaces, nil
}

func collectPlatformNetwork(ctx context.Context, c *NetworkCollector) platformNetworkReading {
	stats, interfaces, err := readNetDevSnapshot(ctx, c.rates, 2*c.GetInterval())
	bandwidth := map[string]float64{"in_mbps": 0, "out_mbps": 0}
	statsStatus := "measured"
	statsReason := ""
	if err != nil {
		c.bandwidthStatus, c.bandwidthReason = "failed", "read aggregate interface counters: "+err.Error()
		statsStatus, statsReason = "failed", err.Error()
	} else {
		bandwidth = c.bandwidthFromCounters(stats.bytesRecv, stats.bytesSent, time.Now())
	}
	states, stateErr := readTCPStates(ctx)
	values := map[string]interface{}{
		"network_stats":              networkStatsValues(stats),
		"network_stats_status":       statsStatus,
		"bandwidth":                  bandwidth,
		"tcp_connections_provenance": "linux /proc/net/tcp + /proc/net/tcp6 established state",
		"tcp_states_provenance":      "linux /proc/net/tcp + /proc/net/tcp6",
		"tcp_rate_provenance":        "linux /proc/net/tcp + /proc/net/tcp6 state delta",
	}
	if statsReason != "" {
		values["network_stats_reason"] = statsReason
	}
	if stateErr != nil {
		values["tcp_states"] = map[string]string{"status": "failed", "reason": stateErr.Error()}
		for _, state := range []string{"established", "time_wait", "close_wait"} {
			values[state+"_rate_status"] = "failed"
			values[state+"_rate_reason"] = stateErr.Error()
		}
	} else {
		values["tcp_connections"] = states["established"]
		values["tcp_states"] = states
		now := time.Now()
		for _, state := range []string{"established", "time_wait", "close_wait"} {
			if rate, measured := c.rates.observeGaugeWithin("tcp:"+state, uint64(maxInt(states[state], 0)), now, 2*c.GetInterval()); measured {
				values[state+"_rate_per_second"] = rate
				values[state+"_rate_status"] = "measured"
			} else {
				values[state+"_rate_status"] = "not_yet_sampled"
			}
		}
	}
	for key, value := range c.bandwidthStateValues() {
		values[key] = value
	}
	if err == nil {
		values["interfaces"] = interfaces
		values["interface_counters_status"] = "measured"
	} else {
		values["interface_counters_status"] = "failed"
		values["interface_counters_reason"] = err.Error()
	}
	// An aggregate connection count says something is wrong but never what. The
	// /proc walk that names the owner is too expensive to run every cycle, so it
	// runs only once the count is already alarming.
	if stateErr == nil && shouldAttributeSockets(states["established"], c.socketAttributionThreshold) {
		values["socket_owners"] = attributeSocketOwners(ctx, states["established"], 10)
	}
	return networkReading(values, "linux /proc/net/dev all enumerated interfaces")
}

func maxInt(value, minimum int) int {
	if value < minimum {
		return minimum
	}
	return value
}
