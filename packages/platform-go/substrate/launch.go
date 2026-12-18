package substrate

// AccelMode is how a hardware-accelerated guest should use virtualisation.
type AccelMode string

const (
	// AccelOn requires hardware virtualisation. A launch fails closed without
	// the matching hypervisor rather than silently running at a fraction of the
	// speed.
	AccelOn AccelMode = "on"
	// AccelOff runs without hardware virtualisation (software execution).
	AccelOff AccelMode = "off"
)

// GPUMode is how a guest renders.
type GPUMode string

const (
	// GPUSoftware uses the portable software renderer. It is the honest default
	// for a headless guest, where a host GPU context is usually unavailable even
	// when an adapter is present.
	GPUSoftware GPUMode = "swiftshader_indirect"
	// GPUHost requires a host GPU context. It is faster but only valid when the
	// guest has a GPU surface and the adapter is present.
	GPUHost GPUMode = "host"
	// GPUGuest uses the guest-side driver.
	GPUGuest GPUMode = "guest"
)

// LaunchOptions are explicit caller overrides. A zero value means "derive from
// the machine"; an operator sets only the fields they intend to force.
type LaunchOptions struct {
	Headless bool
	Accel    AccelMode
	GPU      GPUMode
	Cores    int
	MemoryMB int
}

// LaunchPlan is the machine-derived, provider-neutral decision for a guest
// launch. A provider maps the plan onto its own flags; the plan is data, so two
// providers for the same substrate make the same resource decision and a test
// can prove it without launching anything.
type LaunchPlan struct {
	Kind     SubstrateKind `json:"kind"`
	Accel    AccelMode     `json:"accel"`
	GPU      GPUMode       `json:"gpu"`
	Cores    int           `json:"cores"`
	MemoryMB int           `json:"memory_mb"`
	Headless bool          `json:"headless"`
	Reasons  []string      `json:"reasons,omitempty"`
}

// HypervisorFor maps a guest substrate kind to the host hypervisor it needs. An
// empty result means the kind is not a hardware-accelerated guest substrate.
func HypervisorFor(kind SubstrateKind) SubstrateKind {
	switch kind {
	case LinuxKVM, WindowsWHPX, MacOSHVF:
		return kind
	default:
		return ""
	}
}

// PlanLaunch derives the launch plan for a guest on this machine. It never
// invents a capability: when the requested kind needs a hypervisor the machine
// does not offer, Accel is Off and a reason names the gap, so the provider (and
// ultimately the operator) sees the honest constraint instead of a slow, silent
// fallback. A headless guest defaults to the portable software renderer, which
// is what actually works without a host GPU surface.
func PlanLaunch(kind SubstrateKind, machine Machine, opts LaunchOptions) LaunchPlan {
	plan := LaunchPlan{Kind: kind, Headless: opts.Headless}
	if hyper := HypervisorFor(kind); hyper != "" {
		if machine.HasHypervisor(hyper) {
			plan.Accel = AccelOn
			plan.Reasons = append(plan.Reasons, "hardware virtualisation available ("+string(hyper)+")")
		} else {
			plan.Accel = AccelOff
			plan.Reasons = append(plan.Reasons, "no "+string(hyper)+" on this machine; software execution only")
		}
	}
	if opts.Accel != "" {
		plan.Accel = opts.Accel
		plan.Reasons = append(plan.Reasons, "accel overridden to "+string(opts.Accel))
	}

	switch {
	case opts.GPU != "":
		plan.GPU = opts.GPU
		plan.Reasons = append(plan.Reasons, "gpu overridden to "+string(opts.GPU))
	case opts.Headless:
		plan.GPU = GPUSoftware
		plan.Reasons = append(plan.Reasons, "headless guest uses the software renderer")
	case machine.GPU.Present:
		plan.GPU = GPUHost
		if machine.GPU.Vendor != "" {
			plan.Reasons = append(plan.Reasons, "host gpu present ("+machine.GPU.Vendor+")")
		} else {
			plan.Reasons = append(plan.Reasons, "host gpu present")
		}
	default:
		plan.GPU = GPUSoftware
		plan.Reasons = append(plan.Reasons, "no host gpu; software renderer")
	}

	switch {
	case opts.Cores > 0:
		plan.Cores = opts.Cores
	case machine.Cores > 4:
		plan.Cores = 4
	case machine.Cores > 0:
		plan.Cores = machine.Cores
	default:
		plan.Cores = 1
	}
	if opts.Cores > 0 {
		plan.Reasons = append(plan.Reasons, "cores overridden")
	}

	if opts.MemoryMB > 0 {
		plan.MemoryMB = opts.MemoryMB
		plan.Reasons = append(plan.Reasons, "memory overridden")
	} else {
		plan.MemoryMB = defaultGuestMemoryMB(machine.Memory)
	}
	return plan
}

// defaultGuestMemoryMB picks a guest memory budget from the host's measured
// memory: roughly a quarter, clamped to a sane floor and ceiling. An unmeasured
// host gets the portable default.
func defaultGuestMemoryMB(total uint64) int {
	const (
		defaultMB = 2048
		minMB     = 1536
		maxMB     = 8192
	)
	if total == 0 {
		return defaultMB
	}
	quarter := int(total / (1 << 20) / 4)
	if quarter < minMB {
		return minMB
	}
	if quarter > maxMB {
		return maxMB
	}
	return quarter
}
