package collectors

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NetworkCollector collects network metrics
type NetworkCollector struct {
	BaseCollector
	mu                         sync.Mutex
	lastBytesRecv              int64
	lastBytesSent              int64
	lastCheck                  time.Time
	bandwidthBaseline          bool
	bandwidthStatus            string
	bandwidthReason            string
	rates                      *counterRateTracker
	socketAttributionThreshold int
}

// NewNetworkCollector creates a new network collector
func NewNetworkCollector(threshold ...int) *NetworkCollector {
	socketThreshold := defaultSocketAttributionThreshold
	if len(threshold) > 0 && threshold[0] >= 0 {
		socketThreshold = threshold[0]
	}
	return &NetworkCollector{
		BaseCollector:              NewBaseCollector("network", 10*time.Second),
		lastCheck:                  time.Now(),
		rates:                      newCounterRateTracker(),
		socketAttributionThreshold: socketThreshold,
	}
}

// Collect gathers network metrics
func (c *NetworkCollector) Collect(ctx context.Context) (*MetricData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if collectorOS != runtime.GOOS {
		return unsupportedMetricData(c.GetName(), "network"), nil
	}
	reading := collectPlatformNetwork(ctx, c)
	values := networkReadingValues(reading)

	return &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     time.Now(),
		Type:          "network",
		Values:        values,
		Tags: map[string]string{
			"os":     collectorOS,
			"source": reading.provenance,
		},
	}, nil
}

// networkReadingValues annotates a platform result without assuming that a
// failed native probe allocated its values map. Some Darwin/Windows probe
// failures intentionally return only status and reason.
func networkReadingValues(reading platformNetworkReading) map[string]interface{} {
	values := reading.values
	if values == nil {
		values = make(map[string]interface{})
	}
	if reading.status != "" {
		values["status"] = reading.status
	}
	if reading.reason != "" {
		values["reason"] = reading.reason
	}
	if reading.provenance != "" {
		values["source"] = reading.provenance
	}
	return values
}

func (c *NetworkCollector) bandwidthStateValues() map[string]interface{} {
	status := c.bandwidthStatus
	reason := c.bandwidthReason
	if status == "" {
		status, reason = "not_yet_sampled", "waiting for a second valid interface sample"
	}
	values := map[string]interface{}{"bandwidth_in_status": status, "bandwidth_out_status": status}
	if reason != "" {
		values["bandwidth_in_reason"], values["bandwidth_out_reason"] = reason, reason
	}
	return values
}

func networkStatsValues(stats netDevStats) map[string]interface{} {
	return map[string]interface{}{
		"bytes_recv": stats.bytesRecv, "packets_recv": stats.packetsRecv,
		"errors_in": stats.errorsIn, "dropped_in": stats.droppedIn,
		"bytes_sent": stats.bytesSent, "packets_sent": stats.packetsSent,
		"errors_out": stats.errorsOut, "dropped_out": stats.droppedOut,
	}
}

// nativeNetworkInterfaceRow gives each platform's native counters the same
// stable per-interface shape used by Linux, including a baseline state for
// rate fields. Counter values are unsigned in the native APIs, so reject any
// value that cannot be represented by the persisted signed integer model.
func nativeNetworkInterfaceRow(name, hardwareAddr string, up bool, counters map[string]uint64, tracker *counterRateTracker, maxRateInterval time.Duration, provenance string, observedAt time.Time) (map[string]interface{}, error) {
	row := map[string]interface{}{
		"name": name, "hardware_address": hardwareAddr, "up": up,
		"provenance": provenance, "observed_at": observedAt,
	}
	keys := map[string]string{
		"received_bytes": "bytes_recv", "transmitted_bytes": "bytes_sent",
		"received_packets": "packets_recv", "transmitted_packets": "packets_sent",
		"receive_errors": "errors_in", "transmit_errors": "errors_out",
		"receive_drops": "dropped_in", "transmit_drops": "dropped_out",
	}
	for field, counter := range keys {
		total, exists := counters[counter]
		if !exists {
			row[field+"_status"] = "unsupported"
			row[field+"_reason"] = "native interface backend does not expose this counter"
			continue
		}
		if total > uint64(^uint64(0)>>1) {
			return nil, fmt.Errorf("interface %q %s counter exceeds int64", name, field)
		}
		row[field] = int64(total)
	}
	for _, field := range []string{"received_bytes", "transmitted_bytes", "received_packets", "transmitted_packets"} {
		total := uint64(row[field].(int64))
		if rate, measured := tracker.observeWithin(name+":"+field, total, observedAt, maxRateInterval); measured {
			row[field+"_per_second"] = rate
			row[field+"_rate_status"] = "measured"
		} else {
			row[field+"_rate_status"] = "not_yet_sampled"
		}
	}
	return row, nil
}

func addNativeInterfaceCounter(current int64, next uint64) (int64, error) {
	const maxInt64 = uint64(^uint64(0) >> 1)
	if current < 0 || next > maxInt64 || uint64(current) > maxInt64-next {
		return 0, fmt.Errorf("native interface counter sum overflows int64")
	}
	return current + int64(next), nil
}

func addNativePacketCounters(unicast, nonUnicast uint64) (uint64, error) {
	if unicast > ^uint64(0)-nonUnicast {
		return 0, fmt.Errorf("native packet counter sum overflows uint64")
	}
	return unicast + nonUnicast, nil
}

func (c *NetworkCollector) bandwidthFromCounters(bytesRecv, bytesSent int64, observedAt time.Time) map[string]float64 {
	bandwidth := map[string]float64{"in_mbps": 0, "out_mbps": 0}
	if c.bandwidthBaseline && bytesRecv >= c.lastBytesRecv && bytesSent >= c.lastBytesSent {
		interval := observedAt.Sub(c.lastCheck)
		elapsed := interval.Seconds()
		maxInterval := 2 * c.GetInterval()
		if elapsed > 0 && (maxInterval <= 0 || interval <= maxInterval) {
			bandwidth["in_mbps"] = float64(bytesRecv-c.lastBytesRecv) * 8 / elapsed / 1_000_000
			bandwidth["out_mbps"] = float64(bytesSent-c.lastBytesSent) * 8 / elapsed / 1_000_000
			c.bandwidthStatus, c.bandwidthReason = "measured", ""
		} else if elapsed > 0 {
			c.bandwidthStatus, c.bandwidthReason = "not_yet_sampled", "interface counter interval exceeded the freshness window; waiting for a new baseline"
		} else {
			c.bandwidthStatus, c.bandwidthReason = "not_yet_sampled", "counter interval is not positive"
		}
	} else if c.bandwidthBaseline {
		c.bandwidthStatus, c.bandwidthReason = "not_yet_sampled", "interface counter reset; waiting for a new baseline"
	} else {
		c.bandwidthStatus, c.bandwidthReason = "not_yet_sampled", "waiting for a second valid interface sample"
	}
	c.lastBytesRecv, c.lastBytesSent, c.lastCheck = bytesRecv, bytesSent, observedAt
	c.bandwidthBaseline = true
	return bandwidth
}

type netDevStats struct {
	bytesRecv   int64
	packetsRecv int64
	errorsIn    int64
	droppedIn   int64
	bytesSent   int64
	packetsSent int64
	errorsOut   int64
	droppedOut  int64
}

func aggregateNetDevStats(ctx context.Context, raw string) (netDevStats, error) {
	var total netDevStats
	seen := 0
	lines, err := netDevRows(raw)
	if err != nil {
		return netDevStats{}, err
	}
	for _, line := range lines {
		if ctx.Err() != nil {
			return netDevStats{}, ctx.Err()
		}
		name, stats, ok := parseNetDevLine(line)
		if !ok {
			if strings.Contains(line, ":") {
				return netDevStats{}, fmt.Errorf("invalid native network counter row %q", strings.TrimSpace(strings.SplitN(line, ":", 2)[0]))
			}
			continue
		}
		var addErr error
		if total, addErr = addNetDevStats(total, stats); addErr != nil {
			return netDevStats{}, fmt.Errorf("sum interface %q counters: %w", name, addErr)
		}
		seen++
	}
	if seen > 0 {
		return total, nil
	}
	return netDevStats{}, os.ErrNotExist
}

// netDevRows validates the two-line /proc/net/dev header before exposing rows.
// A partial read is unavailable evidence, not an empty healthy snapshot.
func netDevRows(raw string) ([]string, error) {
	lines := strings.Split(raw, "\n")
	if len(lines) < 3 || !strings.Contains(lines[0], "Receive") || !strings.Contains(lines[1], "bytes") {
		return nil, fmt.Errorf("incomplete /proc/net/dev snapshot")
	}
	return lines[2:], nil
}

func addNetDevStats(total, next netDevStats) (netDevStats, error) {
	add := func(current, value int64) (int64, error) {
		if value > 0 && current > int64(^uint64(0)>>1)-value {
			return 0, fmt.Errorf("counter sum overflows int64")
		}
		return current + value, nil
	}
	fields := [][2]*int64{
		{&total.bytesRecv, &next.bytesRecv}, {&total.packetsRecv, &next.packetsRecv},
		{&total.errorsIn, &next.errorsIn}, {&total.droppedIn, &next.droppedIn},
		{&total.bytesSent, &next.bytesSent}, {&total.packetsSent, &next.packetsSent},
		{&total.errorsOut, &next.errorsOut}, {&total.droppedOut, &next.droppedOut},
	}
	for _, pair := range fields {
		value, err := add(*pair[0], *pair[1])
		if err != nil {
			return netDevStats{}, err
		}
		*pair[0] = value
	}
	return total, nil
}

func parseNetDevLine(line string) (string, netDevStats, bool) {
	parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
	if len(parts) != 2 {
		return "", netDevStats{}, false
	}
	fields := strings.Fields(parts[1])
	if len(fields) < 16 {
		return "", netDevStats{}, false
	}
	// /proc/net/dev counters are native unsigned totals. A parse failure or
	// negative value must invalidate the row; turning either into zero would
	// manufacture a healthy observation and poison subsequent rate deltas.
	parsed := make([]int64, 8)
	for i, fieldIndex := range []int{0, 1, 2, 3, 8, 9, 10, 11} {
		value, err := strconv.ParseInt(fields[fieldIndex], 10, 64)
		if err != nil || value < 0 {
			return "", netDevStats{}, false
		}
		parsed[i] = value
	}
	return strings.TrimSpace(parts[0]), netDevStats{
		bytesRecv:   parsed[0],
		packetsRecv: parsed[1],
		errorsIn:    parsed[2],
		droppedIn:   parsed[3],
		bytesSent:   parsed[4],
		packetsSent: parsed[5],
		errorsOut:   parsed[6],
		droppedOut:  parsed[7],
	}, true
}

func netDevInterfacesFromRaw(ctx context.Context, raw string, tracker *counterRateTracker, maxRateInterval time.Duration) ([]map[string]interface{}, error) {
	rows := make([]map[string]interface{}, 0)
	lines, err := netDevRows(raw)
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		if ctx.Err() != nil {
			return rows, ctx.Err()
		}
		name, stats, ok := parseNetDevLine(line)
		if !ok {
			if strings.Contains(line, ":") {
				return nil, fmt.Errorf("invalid native network counter row %q", strings.TrimSpace(strings.SplitN(line, ":", 2)[0]))
			}
			continue
		}
		now := time.Now()
		row := map[string]interface{}{
			"name": name, "up": true,
			"provenance": "linux /proc/net/dev interface row", "observed_at": now,
			"received_bytes": stats.bytesRecv, "transmitted_bytes": stats.bytesSent,
			"received_packets": stats.packetsRecv, "transmitted_packets": stats.packetsSent,
			"receive_errors": stats.errorsIn, "transmit_errors": stats.errorsOut,
			"receive_drops": stats.droppedIn, "transmit_drops": stats.droppedOut,
		}
		for key, total := range map[string]int64{
			"received_bytes": stats.bytesRecv, "transmitted_bytes": stats.bytesSent,
			"received_packets": stats.packetsRecv, "transmitted_packets": stats.packetsSent,
		} {
			if total < 0 {
				continue
			}
			if rate, measured := tracker.observeWithin(name+":"+key, uint64(total), now, maxRateInterval); measured {
				row[key+"_per_second"] = rate
				row[key+"_rate_status"] = "measured"
			} else {
				row[key+"_rate_status"] = "not_yet_sampled"
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// GetConnectionPools returns connection pool information
func GetConnectionPools() []map[string]interface{} {
	// This would require integration with application metrics
	// For now, return mock data
	return []map[string]interface{}{
		{
			"name":      "postgres-main",
			"active":    8,
			"idle":      2,
			"max_size":  10,
			"waiting":   0,
			"healthy":   true,
			"leak_risk": "low",
		},
		{
			"name":      "redis-main",
			"active":    45,
			"idle":      55,
			"max_size":  100,
			"waiting":   0,
			"healthy":   true,
			"leak_risk": "low",
		},
	}
}
