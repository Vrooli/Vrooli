package collectors

import (
	"fmt"
	"strconv"
	"strings"
)

type darwinLinkCounters struct {
	packetsRecv uint64
	packetsSent uint64
	bytesRecv   uint64
	bytesSent   uint64
	errorsIn    uint64
	errorsOut   uint64
}

// parseDarwinNetstatInterfaces reads only the <Link#N> rows from
// `netstat -ibn`. Address rows repeat the same counters for each address and
// must not be summed a second time.
func parseDarwinNetstatInterfaces(data string) (map[string]darwinLinkCounters, error) {
	counters := map[string]darwinLinkCounters{}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || !strings.HasPrefix(fields[2], "<Link#") {
			continue
		}
		// Some interfaces advertise an address on the link row itself, so the
		// seven trailing numeric columns are the stable counter layout.
		start := len(fields) - 7
		parse := func(index int) (uint64, error) {
			value, err := strconv.ParseUint(fields[index], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("interface %q counter %d: %w", fields[0], index, err)
			}
			return value, nil
		}
		packetsRecv, err := parse(start)
		if err != nil {
			return nil, err
		}
		errorsIn, err := parse(start + 1)
		if err != nil {
			return nil, err
		}
		bytesRecv, err := parse(start + 2)
		if err != nil {
			return nil, err
		}
		packetsSent, err := parse(start + 3)
		if err != nil {
			return nil, err
		}
		errorsOut, err := parse(start + 4)
		if err != nil {
			return nil, err
		}
		bytesSent, err := parse(start + 5)
		if err != nil {
			return nil, err
		}
		counters[fields[0]] = darwinLinkCounters{
			packetsRecv: packetsRecv,
			packetsSent: packetsSent,
			bytesRecv:   bytesRecv,
			bytesSent:   bytesSent,
			errorsIn:    errorsIn,
			errorsOut:   errorsOut,
		}
	}
	if len(counters) == 0 {
		return nil, fmt.Errorf("netstat returned no interface link counters")
	}
	return counters, nil
}

var darwinTCPStateNames = []string{
	"established", "time_wait", "close_wait", "fin_wait1", "fin_wait2",
	"syn_sent", "syn_recv", "closing", "last_ack", "new_syn_recv", "listen",
}

func emptyDarwinTCPStates() map[string]int {
	states := make(map[string]int, len(darwinTCPStateNames)+1)
	for _, name := range darwinTCPStateNames {
		states[name] = 0
	}
	states["total"] = 0
	return states
}

// parseDarwinTCPStates summarizes `netstat -anv -p tcp`. macOS exposes the
// socket state in the fifth column for both tcp4 and tcp6 rows.
func parseDarwinTCPStates(data string) (map[string]int, error) {
	states := emptyDarwinTCPStates()
	seenHeader := false
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if strings.HasPrefix(line, "Proto ") || strings.Contains(line, "Active Internet connections") {
			seenHeader = true
			continue
		}
		if fields[0] != "tcp4" && fields[0] != "tcp6" {
			continue
		}
		if len(fields) < 6 {
			return nil, fmt.Errorf("malformed tcp row %q", line)
		}
		name := darwinTCPStateKey(fields[5])
		if name == "" {
			continue
		}
		states[name]++
		states["total"]++
	}
	if !seenHeader {
		return nil, fmt.Errorf("netstat returned no TCP state table")
	}
	return states, nil
}

func darwinTCPStateKey(raw string) string {
	switch strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(raw)), "_", "") {
	case "ESTABLISHED":
		return "established"
	case "TIMEWAIT":
		return "time_wait"
	case "CLOSEWAIT":
		return "close_wait"
	case "FINWAIT1":
		return "fin_wait1"
	case "FINWAIT2":
		return "fin_wait2"
	case "SYNSENT":
		return "syn_sent"
	case "SYNRECV":
		return "syn_recv"
	case "CLOSING":
		return "closing"
	case "LASTACK":
		return "last_ack"
	case "NEWSYNRECV":
		return "new_syn_recv"
	case "LISTEN":
		return "listen"
	default:
		return ""
	}
}
