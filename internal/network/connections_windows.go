//go:build windows

package network

import (
	"context"
	"fmt"

	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPidConnections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS
	mibTCPStateEstablished      = 5 // MIB_TCP_STATE_ESTAB
)

func captureConnections(context.Context) ([]Connection, error) {
	var connections []Connection
	for _, family := range []uint32{windows.AF_INET, windows.AF_INET6} {
		rows, count, err := readTCPTable(family, tcpTableOwnerPidConnections)
		if err != nil {
			return nil, fmt.Errorf("read connections: %w", err)
		}
		eachTCPRow(family, rows, count, func(row tcpRow) {
			if row.state == mibTCPStateEstablished {
				connections = append(connections, Connection{Local: row.local, Remote: row.remote, PID: row.pid})
			}
		})
	}
	return connections, nil
}
