package capacity

import (
	"strings"
	"time"
)

const (
	policyBatch       = "batch"
	policyInteractive = "interactive"
)

const (
	policyService           = "service"
	policyKeyIdleYieldFloor = "idle_yield_floor"
)

const (
	bytesPerKiB = 1024
)

// Enforce modes: what a host does with a verdict. DefaultPolicy is advisory;
// the stored enforce lever (or VROOLI_CAPACITY_ENFORCE) says what a host runs.
const (
	// EnforceOff makes resource admission a no-op: no claim is recorded. An
	// explicit no-reclaim start is refused instead.
	EnforceOff = "off"
	// EnforceAdvisory records claims and reports the reclaim, idle-unload and
	// upshift it would do without running any of them.
	EnforceAdvisory = "advisory"
	// EnforceOn runs reclaim, idle-unload and upshift through the owners'
	// degrade verbs. Admission callers own whether a non-grant verdict blocks
	// execution.
	EnforceOn = "on"
)

// EnvEnforce is the environment override for the enforce mode. When set to a
// recognized value it takes precedence over the stored policy.
const EnvEnforce = "VROOLI_CAPACITY_ENFORCE"

// Policy holds the tunable levers.
// Every field is data-declared and editable via `vrooli capacity policy set`.
// No silent caps: each threshold is surfaced and tunable.
type Policy struct {
	// TrackingThreshold is the minimum observed VRAM (bytes) for a consumer to
	// be considered by reconciliation. Below this we don't track it.
	TrackingThreshold int64 `json:"tracking_threshold"`
	// IdleGrace is the dwell time a claim must remain idle (after the work-owner
	// reports idle) before it becomes reclaim-eligible.
	IdleGrace time.Duration `json:"idle_grace"`
	// ReconcileWarnThreshold is how many bytes over its granted amount an
	// observed consumer may drift before reconciliation flags OVER_CLAIM.
	ReconcileWarnThreshold int64 `json:"reconcile_warn_threshold"`
	// Enforce is the admission-hook mode (off|advisory|on).
	Enforce string `json:"enforce"`
	// SweepInterval is the cadence the opportunistic resident-claim sweep is
	// debounced to. The maintenance pass sweeps on every supervisor tick;
	// reads (admission/list/reconcile) re-sweep at most this often.
	SweepInterval time.Duration `json:"sweep_interval"`
	// DegradeDebounce is the minimum dwell between two degrade actuations of the
	// same target, so a flapping requester cannot thrash a resident.
	DegradeDebounce time.Duration `json:"degrade_debounce"`
	// UpshiftHeadroom is the free VRAM (bytes) required before the actuator may
	// upshift a degraded idle claim back toward preferred (hysteresis).
	UpshiftHeadroom int64 `json:"upshift_headroom"`
	// IdleYieldFloor is the LOWEST requester priority tier (rank) that may reclaim
	// an idle, yield_when_idle-opted claim. When such a claim has
	// dwelt idle beyond idle_grace, a requester whose priority is at or above this
	// floor may reclaim it even at equal priority — relaxing the strict
	// lower-priority rule, but only for claims that explicitly opted in. Default
	// batch (the lowest tier), so an idle yield-opted claim yields to any GPU work.
	IdleYieldFloor int `json:"idle_yield_floor"`
	// TerminalRetention is how long a terminal (released/expired) claim
	// survives before terminal-claim GC prunes it (ledger hygiene). Active claims
	// are never pruned.
	TerminalRetention time.Duration `json:"terminal_retention"`
	// ObservedPeakHalflife is the decay half-life of the per-claim observed
	// high-water mark. A larger value remembers peaks longer.
	ObservedPeakHalflife time.Duration `json:"observed_peak_halflife"`
	// DefaultIdleUnloadTTL is the fallback autonomous idle-unload dwell
	// applied to claims that do not declare their own idle_unload_ttl. 0 = off (the
	// safe default — autonomous unload is opt-in per resource).
	DefaultIdleUnloadTTL time.Duration `json:"default_idle_unload_ttl"`
	// SizingHeadroomPct is the margin (percent) sizing adds above a measured
	// footprint peak when it sets a resource rung's reservation. A measured
	// reservation is never below peak * (1 + pct/100).
	SizingHeadroomPct int `json:"sizing_headroom"`
	// SizingSettleSamples is how many measured samples a footprint needs before
	// it may lower a rung below its declared amount. Fewer samples can only
	// raise it.
	SizingSettleSamples int `json:"sizing_settle_samples"`
	// SwapPressureThresholdPct is the conservative occupancy fallback used for
	// RAM admission when fresh memory PSI is unavailable. Measured PSI uses the
	// canonical setpoint instead. 0 disables only this fallback.
	SwapPressureThresholdPct int `json:"swap_pressure_threshold"`
	// AccelReprobe decides what happens when host accelerator readiness
	// transitions from not-ready to ready. Resources that started before the
	// device appeared are, by then, running on the CPU with every status
	// surface green; without this they stay there until someone notices.
	//   off     — do nothing.
	//   report  — log the drifted resources and emit an event. The default:
	//             restarting is a lifecycle action, and turning one on by
	//             default would surprise an operator mid-request.
	//   restart — restart each drifted resource that is not actively working.
	AccelReprobe string `json:"accel_reprobe"`
	// UsageRetention is how long the hourly usage record is kept. The forecast
	// deferred work reads is built from every retained week.
	UsageRetention time.Duration `json:"usage_retention"`
	// QuietHours is the daily local-time window ("HH:MM-HH:MM") in which
	// deferred work may start when the usage record has no history for the
	// hours ahead. Once history exists the forecast decides instead.
	QuietHours string `json:"quiet_hours"`
	// AgentTasks says whether this computer runs queued work an agent asked
	// for: off or on. It is asked when the work is sent and when it starts, so
	// turning it off also holds what already waits.
	AgentTasks string `json:"agent_tasks"`
	// DiskFloorBytes is the free space every ordinary disk job must leave after
	// its peak and every other active reservation. Owners name no floor; the
	// ledger applies this one. It stays above the metadata-class floor.
	DiskFloorBytes int64 `json:"disk_floor"`
}

// DefaultUsageRetention keeps five weeks of the hourly usage record.
const DefaultUsageRetention = 5 * 7 * 24 * time.Hour

// Values of the agent_tasks lever.
const (
	policyKeyAgentTasks = "agent_tasks"
	AgentTasksOff       = "off"
	AgentTasksOn        = "on"
)

// DefaultQuietHours is 23:00 to 07:00 local time.
var DefaultQuietHours = QuietHours{Start: 23 * time.Hour, End: 7 * time.Hour}

// Accelerator re-probe modes.
const (
	AccelReprobeOff     = "off"
	AccelReprobeReport  = "report"
	AccelReprobeRestart = "restart"
)

// DefaultPolicy returns the default levers. Its enforcement mode is advisory.
func DefaultPolicy() Policy {
	return Policy{
		TrackingThreshold:      256 * 1024 * bytesPerKiB, // 256 MiB
		IdleGrace:              DefaultIdleGrace,
		ReconcileWarnThreshold: 512 * 1024 * bytesPerKiB, // 512 MiB drift
		Enforce:                EnforceAdvisory,
		SweepInterval:          DefaultSweepInterval,
		DegradeDebounce:        DefaultDegradeDebounce,
		UpshiftHeadroom:        DefaultUpshiftHeadroom,
		IdleYieldFloor:         PriorityBatch,
		TerminalRetention:      DefaultTerminalRetention,
		ObservedPeakHalflife:   DefaultObservedPeakHalflife,
		SizingHeadroomPct:      DefaultSizingHeadroomPct,
		SizingSettleSamples:    DefaultSizingSettleSamples,

		SwapPressureThresholdPct: DefaultSwapPressureThreshold,
		AccelReprobe:             AccelReprobeReport,
		UsageRetention:           DefaultUsageRetention,
		QuietHours:               DefaultQuietHours.String(),
		AgentTasks:               AgentTasksOff,
		DiskFloorBytes:           DiskJobFloorBytes,
	}
}

// EffectiveEnforce resolves the enforce mode honoring the env override.
func (p Policy) EffectiveEnforce(envValue string) string {
	v := strings.TrimSpace(envValue)
	switch v {
	case EnforceOff, EnforceAdvisory, EnforceOn:
		return v
	default:
		if strings.TrimSpace(p.Enforce) == "" {
			return EnforceAdvisory
		}
		return p.Enforce
	}
}
