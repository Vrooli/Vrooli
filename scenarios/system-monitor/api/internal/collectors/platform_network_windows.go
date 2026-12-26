//go:build windows

package collectors

import (
	"context"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func collectPlatformNetwork(_ context.Context, c *NetworkCollector) platformNetworkReading {
	var table *windows.MibIfTable2
	if errCode := windows.GetIfTable2Ex(windows.MibIfTableNormal, &table); errCode != nil {
		return platformNetworkReading{status: "failed", reason: fmt.Sprintf("GetIfTable2Ex: %v", errCode), provenance: "Windows GetIfTable2Ex"}
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table == nil || table.NumEntries == 0 {
		return platformNetworkReading{status: "failed", reason: "Windows returned no interface counters", provenance: "Windows GetIfTable2Ex"}
	}
	rows := unsafe.Slice(&table.Table[0], table.NumEntries)
	stats := emptyNetworkStats()
	interfaces := make([]map[string]interface{}, 0, len(rows))
	observedAt := time.Now()
	for _, row := range rows {
		receivedPackets, packetErr := addNativePacketCounters(row.InUcastPkts, row.InNUcastPkts)
		if packetErr != nil {
			return platformNetworkReading{status: "failed", reason: fmt.Sprintf("sum interface %q receive packets: %v", windows.UTF16ToString(row.Alias[:]), packetErr), provenance: "Windows GetIfTable2Ex"}
		}
		transmittedPackets, packetErr := addNativePacketCounters(row.OutUcastPkts, row.OutNUcastPkts)
		if packetErr != nil {
			return platformNetworkReading{status: "failed", reason: fmt.Sprintf("sum interface %q transmit packets: %v", windows.UTF16ToString(row.Alias[:]), packetErr), provenance: "Windows GetIfTable2Ex"}
		}
		name := windows.UTF16ToString(row.Alias[:])
		if name == "" {
			name = fmt.Sprintf("interface-%d", row.InterfaceIndex)
		}
		addressLength := min(int(row.PhysicalAddressLength), len(row.PhysicalAddress))
		address := fmt.Sprintf("%x", row.PhysicalAddress[:addressLength])
		interfaceRow, rowErr := nativeNetworkInterfaceRow(name, address, row.OperStatus == windows.IfOperStatusUp, map[string]uint64{
			"bytes_recv": row.InOctets, "packets_recv": receivedPackets, "errors_in": row.InErrors, "dropped_in": row.InDiscards,
			"bytes_sent": row.OutOctets, "packets_sent": transmittedPackets, "errors_out": row.OutErrors, "dropped_out": row.OutDiscards,
		}, c.rates, 2*c.GetInterval(), "Windows GetIfTable2Ex interface row", observedAt)
		if rowErr != nil {
			return platformNetworkReading{status: "failed", reason: rowErr.Error(), provenance: "Windows GetIfTable2Ex"}
		}
		interfaces = append(interfaces, interfaceRow)
		for key, value := range map[string]uint64{
			"bytes_recv": row.InOctets, "packets_recv": receivedPackets, "errors_in": row.InErrors, "dropped_in": row.InDiscards,
			"bytes_sent": row.OutOctets, "packets_sent": transmittedPackets, "errors_out": row.OutErrors, "dropped_out": row.OutDiscards,
		} {
			sum, err := addNativeInterfaceCounter(stats[key].(int64), value)
			if err != nil {
				return platformNetworkReading{status: "failed", reason: fmt.Sprintf("sum %s: %v", key, err), provenance: "Windows GetIfTable2Ex"}
			}
			stats[key] = sum
		}
	}
	bandwidth := c.bandwidthFromCounters(stats["bytes_recv"].(int64), stats["bytes_sent"].(int64), time.Now())
	values := map[string]interface{}{
		"network_stats":             stats,
		"bandwidth":                 bandwidth,
		"interfaces":                interfaces,
		"interface_counters_status": "measured",
		"tcp_states": map[string]string{
			"status": "unsupported",
			"reason": "Windows TCP table is not enabled in this build",
		},
	}
	for key, value := range c.bandwidthStateValues() {
		values[key] = value
	}
	return networkReading(values, "Windows GetIfTable2Ex all enumerated interfaces")
}
