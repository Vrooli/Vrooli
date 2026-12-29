package platform

import (
	"net/netip"
	"strconv"
	"strings"
)

// UFWAdmission describes an exact inbound TCP rule in a local UFW status report.
// A rule is evidence of host policy only. The peer must still check the path.
type UFWAdmission struct {
	Known, Active, Found bool
	Comment              string
}

// ObserveUFWAdmission accepts plain and numbered English status output. Ignore
// generic rules, other interfaces, comments containing addresses, and ranges.
// Ambiguous ownership cannot authorize removal.
func ObserveUFWAdmission(output, candidate string, port int) UFWAdmission {
	var state UFWAdmission
	ip, err := netip.ParseAddr(strings.TrimSpace(candidate))
	matchPeer := err == nil && port >= 1 && port <= 65535
	target := strconv.Itoa(port) + "/tcp"
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if strings.EqualFold(line, "Status: inactive") {
			return UFWAdmission{Known: true}
		}
		if strings.EqualFold(line, "Status: active") {
			state.Known, state.Active = true, true
			continue
		}
		if !state.Active || !matchPeer {
			continue
		}
		if strings.HasPrefix(line, "[") {
			_, rest, ok := strings.Cut(line, "]")
			if !ok {
				continue
			}
			line = rest
		}
		rule, note, _ := strings.Cut(line, "#")
		fields := strings.Fields(strings.ToLower(rule))
		if len(fields) == 0 || fields[0] != target {
			continue
		}
		fields = fields[1:]
		if len(fields) > 0 && fields[0] == "(v6)" {
			fields = fields[1:]
		}
		if len(fields) == 0 || fields[0] != "allow" {
			continue
		}
		fields = fields[1:]
		if len(fields) > 0 && fields[0] == "in" {
			fields = fields[1:]
		}
		if len(fields) != 1 {
			continue
		}
		peer, err := netip.ParseAddr(fields[0])
		if err != nil || peer.Unmap() != ip.Unmap() {
			continue
		}
		if state.Found {
			state.Comment = ""
		} else {
			state.Found = true
			state.Comment = strings.TrimSpace(note)
		}
	}
	return state
}
