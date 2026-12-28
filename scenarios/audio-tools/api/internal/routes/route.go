// Package routes turns the single audio-tools catalog seed into operational
// model routes: declared capacity demand, cost, truthful platform enablement
// and the measured cold/warm/peak profile each enabled route must carry.
//
// It owns no scheduler, no weight store and no ledger. Capacity admission is
// delegated to packages/capacity, disk lifecycle to internal/modelstore, and
// measurements are retained in the single internal/evidence store.
package routes

import (
	"fmt"
	"sort"
	"strings"

	"audio-tools/internal/catalog"
	"audio-tools/internal/evidence"
)

const (
	MiB = int64(1 << 20)
	// LocalCPUMilli is the declared CPU reservation for a local model route.
	// It is intentionally conservative and identical across local runtimes:
	// the broker's CPU pool shapes concurrency while model facts size memory.
	LocalCPUMilli = int64(1000)
)

// Demand is the host capacity one model route needs for admission.
type Demand struct {
	RAMBytes  int64 `json:"ram_bytes"`
	VRAMBytes int64 `json:"vram_bytes"`
	CPUMilli  int64 `json:"cpu_milli"`
}

// Route is one catalog model row projected into routing facts.
type Route struct {
	Model               catalog.Model
	Capacity            Demand
	CostMicrosPerMinute int64
}

// ID is the stable route identity (the model row id).
func (r Route) ID() string { return r.Model.ID }

// DemandFor derives a deterministic capacity demand from declared model facts.
// Credential-gated remote runtimes carry no local host demand; local weights
// reserve the larger of their declared weight size and minimum RAM envelope.
func DemandFor(m catalog.Model) Demand {
	if !catalog.UsesLocalWeights(m.Runtime) {
		return Demand{}
	}
	ramMB := m.SizeMBApprox
	if declared := float64(m.Hardware.MinRAMGB) * 1024; declared > ramMB {
		ramMB = declared
	}
	if ramMB < 64 {
		ramMB = 64
	}
	d := Demand{RAMBytes: int64(ramMB * float64(MiB)), CPUMilli: LocalCPUMilli}
	if m.Hardware.GPURequired {
		vramMB := m.SizeMBApprox
		if declared := m.Hardware.MinVRAMGB * 1024; declared > vramMB {
			vramMB = declared
		}
		d.VRAMBytes = int64(vramMB * float64(MiB))
	}
	return d
}

// CostFor derives the published local currency rate from the catalog pricing
// facts. Local weights and unpriced routes are zero; shared cost owners use
// this value rather than a private estimate.
func CostFor(m catalog.Model) int64 {
	if m.Pricing == nil {
		return 0
	}
	if m.Pricing.ActiveMicrosPerMinute != nil {
		return *m.Pricing.ActiveMicrosPerMinute
	}
	if m.Pricing.StandbyMicrosPerMinute != nil {
		return *m.Pricing.StandbyMicrosPerMinute
	}
	return 0
}

// New projects one catalog record.
func New(m catalog.Model) Route {
	return Route{Model: m, Capacity: DemandFor(m), CostMicrosPerMinute: CostFor(m)}
}

// ForCondition includes accelerator demand for an explicitly accelerated
// Whisper trial. Reserve model storage plus 1 GiB of decoder workspace.
// This is an admission estimate, not a measured high-water mark.
func (r Route) ForCondition(condition string) Route {
	if condition == "gpu" && r.Model.Runtime == "whisper.cpp" {
		r.Capacity.VRAMBytes = max(r.Capacity.VRAMBytes, int64(r.Model.SizeMBApprox*float64(MiB))+(1<<30))
	}
	return r
}

// All projects every catalog model row in deterministic id order.
func All(mc *catalog.ModelCatalog) []Route {
	if mc == nil {
		return nil
	}
	models := mc.All()
	out := make([]Route, 0, len(models))
	for _, m := range models {
		out = append(out, New(m))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// Probe answers host facts a static catalog cannot own: whether the provider
// resource is serviceable and whether the declared artifact is present (or
// reacquirable) on this host.
type Probe interface {
	Serviceable(Route) (bool, string)
	ArtifactPresent(Route) (bool, string)
}

// Disabled explains why a catalog route is not enabled on this host.
type Disabled struct {
	RouteID string `json:"route_id"`
	Reason  string `json:"reason"`
	Detail  string `json:"detail,omitempty"`
}

// Evaluation is the fail-closed enablement view for one platform.
type Evaluation struct {
	Platform   string              `json:"platform"`
	Condition  string              `json:"condition"`
	Total      int                 `json:"total"`
	Enabled    []string            `json:"enabled"`
	Disabled   []Disabled          `json:"disabled"`
	Profiles   map[string][]string `json:"profiles,omitempty"`
	Violations []string            `json:"violations"`
	Routes     map[string][]string `json:"-"`
	ByID       map[string]Route    `json:"-"`
}

// PlatformKey formats os/arch as the evidence platform key.
func PlatformKey(goos, goarch string) string {
	return strings.TrimSpace(goos) + "/" + strings.TrimSpace(goarch)
}

// PlatformSupported reports whether a model's declared hardware envelope
// includes the host platform. Empty os_arch means no declared constraint.
func PlatformSupported(h catalog.Hardware, platform string) bool {
	if len(h.OSArch) == 0 {
		return true
	}
	for _, candidate := range h.OSArch {
		if candidate == platform || candidate == "any/"+prefixArch(platform) || candidate == "any/any" {
			return true
		}
	}
	return false
}

func prefixArch(platform string) string {
	if i := strings.IndexByte(platform, '/'); i >= 0 {
		return platform[i+1:]
	}
	return platform
}

// Evaluate derives enabled routes. A route is enabled only when it is an
// available, locally-weighted, platform-supported route whose provider and
// artifact are present AND whose cold, warm and peak profile rows are all
// measured for this platform. Everything else carries an explicit reason.
func Evaluate(mc *catalog.ModelCatalog, profiles []evidence.RouteProfile, platform, condition string, probe Probe) Evaluation {
	ev := Evaluation{Platform: platform, Condition: condition, Profiles: map[string][]string{}, Routes: map[string][]string{}, ByID: map[string]Route{}}
	if mc == nil {
		ev.Violations = append(ev.Violations, "catalog is nil")
		return ev
	}
	coverage := map[string]evidence.ProfileCoverage{}
	invalid := map[string]error{}
	for _, p := range profiles {
		if p.Platform != platform {
			continue
		}
		if strings.TrimSpace(condition) == "" || p.Condition != condition {
			continue
		}
		c := coverage[p.RouteID]
		if err := c.Add(p); err != nil {
			invalid[p.RouteID] = err
		}
		coverage[p.RouteID] = c
	}
	all := All(mc)
	ev.Total = len(all)
	for _, route := range all {
		route = route.ForCondition(condition)
		m := route.Model
		ev.ByID[route.ID()] = route
		phases := coverage[route.ID()].Phases()
		if invalid[route.ID()] != nil {
			phases = nil
		}
		ev.Routes[route.ID()] = phases
		if len(phases) > 0 {
			ev.Profiles[route.ID()] = phases
		}
		disable := func(reason, detail string) {
			ev.Disabled = append(ev.Disabled, Disabled{RouteID: route.ID(), Reason: reason, Detail: detail})
		}
		if m.Readiness != catalog.ReadinessAvailable {
			disable("readiness", string(m.Readiness))
			continue
		}
		if !catalog.UsesLocalWeights(m.Runtime) {
			disable("requires_credentials", "runtime="+m.Runtime)
			continue
		}
		if !PlatformSupported(m.Hardware, platform) {
			disable("platform_unsupported", "declared="+strings.Join(m.Hardware.OSArch, ","))
			continue
		}
		if probe == nil {
			disable("no_host_probe", "")
			continue
		}
		if ok, detail := probe.Serviceable(route); !ok {
			disable("provider_unavailable", detail)
			continue
		}
		if ok, detail := probe.ArtifactPresent(route); !ok {
			disable("artifact_unavailable", detail)
			continue
		}
		if err := invalid[route.ID()]; err != nil {
			disable("profile_invalid", err.Error())
			continue
		}
		if len(phases) < len(evidence.ProfilePhases()) {
			reason := "profile_missing"
			if len(phases) > 0 {
				reason = "profile_incomplete"
			}
			disable(reason, fmt.Sprintf("measured=%s", strings.Join(phases, ",")))
			continue
		}
		ev.Enabled = append(ev.Enabled, route.ID())
	}
	for _, id := range ev.Enabled {
		if len(ev.Routes[id]) != len(evidence.ProfilePhases()) {
			ev.Violations = append(ev.Violations, "enabled route lacks cold/warm/peak profile: "+id)
		}
	}
	sort.Strings(ev.Enabled)
	sort.SliceStable(ev.Disabled, func(i, j int) bool { return ev.Disabled[i].RouteID < ev.Disabled[j].RouteID })
	return ev
}
