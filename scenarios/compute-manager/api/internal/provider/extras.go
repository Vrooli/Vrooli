package provider

import "slices"

// Extra is a disk, address or image an account holds, and the servers using it.
type Extra struct {
	Leftover
	On []string
}

// Loose are the extras no server uses.
func Loose(all []Extra) []Leftover {
	var out []Leftover
	for _, x := range all {
		if len(x.On) == 0 {
			out = append(out, x.Leftover)
		}
	}
	return out
}

// OnServer are the extras this server uses, without the ones that are the
// rental's own.
func OnServer(all []Extra, serverID string, own []Resource) []Leftover {
	var out []Leftover
	for _, x := range all {
		if slices.Contains(x.On, serverID) && !slices.Contains(own, x.Resource) {
			out = append(out, x.Leftover)
		}
	}
	return out
}
