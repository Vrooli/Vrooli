package network

import (
	"net/netip"
	"strconv"
	"strings"
)

// parseNetstatEstablished reads `netstat -an -p tcp` as the BSDs print it:
// "tcp4  0  0  127.0.0.1.8080  127.0.0.1.52114  ESTABLISHED".
func parseNetstatEstablished(output string) []Connection {
	var connections []Connection
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || !strings.HasPrefix(fields[0], "tcp") || fields[5] != "ESTABLISHED" {
			continue
		}
		local, okLocal := parseDottedAddress(fields[3])
		remote, okRemote := parseDottedAddress(fields[4])
		if okLocal && okRemote {
			connections = append(connections, Connection{Local: local, Remote: remote})
		}
	}
	return connections
}

func parseDottedAddress(value string) (netip.AddrPort, bool) {
	dot := strings.LastIndex(value, ".")
	if dot < 0 {
		return netip.AddrPort{}, false
	}
	host, _, _ := strings.Cut(value[:dot], "%") // fe80::1%lo0
	address, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}, false
	}
	port, err := strconv.ParseUint(value[dot+1:], 10, 16)
	if err != nil {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(address.Unmap(), uint16(port)), true
}

// parseLsofEstablished reads `lsof -Fpn`: a line "p<pid>", then for each of its
// connections "n127.0.0.1:52114->127.0.0.1:8080".
func parseLsofEstablished(output string) map[[2]string]int {
	owners := map[[2]string]int{}
	pid := 0
	for line := range strings.SplitSeq(output, "\n") {
		if value, ok := strings.CutPrefix(line, "p"); ok {
			pid, _ = strconv.Atoi(value)
			continue
		}
		value, ok := strings.CutPrefix(line, "n")
		if !ok || pid == 0 {
			continue
		}
		from, to, ok := strings.Cut(value, "->")
		if !ok {
			continue
		}
		local, errLocal := netip.ParseAddrPort(from)
		remote, errRemote := netip.ParseAddrPort(to)
		if errLocal == nil && errRemote == nil {
			owners[[2]string{unmapped(local).String(), unmapped(remote).String()}] = pid
		}
	}
	return owners
}
