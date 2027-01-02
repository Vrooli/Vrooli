package collectors

import (
	"context"
	"fmt"
	"os"
	"strings"
)

var tcpStateCodes = map[string]string{
	"01": "established",
	"02": "syn_sent",
	"03": "syn_recv",
	"04": "fin_wait1",
	"05": "fin_wait2",
	"06": "time_wait",
	"08": "close_wait",
	"09": "last_ack",
	"0A": "listen",
	"0B": "closing",
	"0C": "new_syn_recv",
}

func readTCPStates(ctx context.Context) (map[string]int, error) {
	return readTCPStatesFrom(ctx, []string{"/proc/net/tcp", "/proc/net/tcp6"}, os.ReadFile)
}

func readTCPStatesFrom(ctx context.Context, paths []string, readFile func(string) ([]byte, error)) (map[string]int, error) {
	states := map[string]int{
		"established":  0,
		"time_wait":    0,
		"close_wait":   0,
		"fin_wait1":    0,
		"fin_wait2":    0,
		"syn_sent":     0,
		"syn_recv":     0,
		"closing":      0,
		"last_ack":     0,
		"new_syn_recv": 0,
		"listen":       0,
		"total":        0,
	}
	readableTables := 0
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return states, err
		}
		raw, err := readFile(path)
		if err != nil {
			// IPv6 may be disabled, in which case tcp6 is absent. Other read
			// failures mean the inventory is incomplete and cannot be zero.
			if os.IsNotExist(err) && strings.HasSuffix(path, "tcp6") {
				continue
			}
			return states, fmt.Errorf("read TCP state table %s: %w", path, err)
		}
		readableTables++
		if strings.TrimSpace(string(raw)) == "" {
			return states, fmt.Errorf("TCP state table %s is empty", path)
		}
		lines := strings.Split(string(raw), "\n")
		header := strings.Fields(lines[0])
		if len(header) < 4 || header[0] != "sl" || header[3] != "st" {
			return states, fmt.Errorf("TCP state table %s has an invalid header", path)
		}
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				if strings.TrimSpace(line) != "" {
					return states, fmt.Errorf("malformed TCP state row in %s", path)
				}
				continue
			}
			state, ok := tcpStateCodes[strings.ToUpper(fields[3])]
			if !ok {
				return states, fmt.Errorf("unknown TCP state %q in %s", fields[3], path)
			}
			states[state]++
			states["total"]++
		}
	}
	if readableTables == 0 {
		return states, fmt.Errorf("no TCP state tables were readable")
	}
	return states, nil
}
