package substrate

// Observation is one execution substrate a host probe found present or absent.
// A missing observation is never treated as present: the resolver and Bridge
// only consume an explicit present observation, so an unproven hypervisor or
// compatibility layer is left off rather than assumed.
type Observation struct {
	ID        string
	Name      string
	Available bool
}

// Detect reports every execution substrate this machine currently offers, in a
// stable order. It is a presence check over facts (a device node, an installed
// runtime, a hypervisor API), never an inference from the operating-system name
// alone. Native is always present; every other substrate comes from the
// platform probe in appendPlatform and is absent when unproven.
func Detect() []Observation {
	observations := []Observation{{string(Native), "Native host operation", true}}
	return appendPlatform(observations)
}
