//go:build darwin

package collectors

import (
	"context"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func collectPlatformNetwork(_ context.Context, c *NetworkCollector) platformNetworkReading {
	interfaces, err := net.Interfaces()
	if err != nil {
		return platformNetworkReading{status: "failed", reason: fmt.Sprintf("enumerate interfaces: %v", err), provenance: "darwin getifaddrs"}
	}
	stats := emptyNetworkStats()
	seen := 0
	rows := make([]map[string]interface{}, 0, len(interfaces))
	for _, iface := range interfaces {
		if iface.Index <= 0 {
			continue
		}
		raw, err := unix.SysctlRaw(fmt.Sprintf("net.link.generic.system.ifdata.%d", iface.Index))
		if err != nil {
			return platformNetworkReading{status: "failed", reason: fmt.Sprintf("read counters for interface %q: %v", iface.Name, err), provenance: "darwin sysctl if_data"}
		}
		data, ok := darwinIfData64(raw)
		if !ok {
			return platformNetworkReading{status: "failed", reason: fmt.Sprintf("invalid counter record for interface %q", iface.Name), provenance: "darwin sysctl if_data"}
		}
		seen++
		observedAt := time.Now()
		row, rowErr := nativeNetworkInterfaceRow(iface.Name, iface.HardwareAddr.String(), iface.Flags&net.FlagUp != 0, map[string]uint64{
			"bytes_recv": data.Ibytes, "packets_recv": data.Ipackets, "errors_in": data.Ierrors,
			"bytes_sent": data.Obytes, "packets_sent": data.Opackets, "errors_out": data.Oerrors, "dropped_in": data.Iqdrops,
		}, c.rates, 2*c.GetInterval(), "darwin sysctl if_data interface row", observedAt)
		if rowErr != nil {
			return platformNetworkReading{status: "failed", reason: rowErr.Error(), provenance: "darwin sysctl if_data"}
		}
		rows = append(rows, row)
		for key, value := range map[string]uint64{
			"bytes_recv": data.Ibytes, "packets_recv": data.Ipackets, "errors_in": data.Ierrors,
			"bytes_sent": data.Obytes, "packets_sent": data.Opackets, "errors_out": data.Oerrors, "dropped_in": data.Iqdrops,
		} {
			sum, err := addNativeInterfaceCounter(stats[key].(int64), value)
			if err != nil {
				return platformNetworkReading{status: "failed", reason: fmt.Sprintf("sum %s: %v", key, err), provenance: "darwin sysctl if_data"}
			}
			stats[key] = sum
		}
	}
	if seen == 0 {
		return platformNetworkReading{status: "failed", reason: "darwin interface counters unavailable", provenance: "darwin sysctl if_data"}
	}
	stats["dropped_out"] = int64(0)
	bandwidth := c.bandwidthFromCounters(stats["bytes_recv"].(int64), stats["bytes_sent"].(int64), time.Now())
	values := map[string]interface{}{
		"network_stats":             stats,
		"bandwidth":                 bandwidth,
		"interfaces":                rows,
		"interface_counters_status": "measured",
		"tcp_states": map[string]string{
			"status": "unsupported",
			"reason": "Darwin TCP PCB state enumeration is not enabled in this build",
		},
	}
	for key, value := range c.bandwidthStateValues() {
		values[key] = value
	}
	return networkReading(values, "darwin sysctl if_data all enumerated interfaces")
}

func darwinIfData64(raw []byte) (unix.IfData64, bool) {
	var data unix.IfData64
	size := int(unsafe.Sizeof(data))
	if len(raw) < size {
		return data, false
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&data)), size), raw[:size])
	return data, true
}
