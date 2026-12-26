package hostmaintenance

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/setpoint"
)

// Level is one ordered verdict about the unreclaimable slab. The order matters:
// unsupported is not a severity, while critical is worse than warn and
// maintenance_required is a different kind of answer (the number will not move
// without an owner or a reboot, so waiting is not recovery).
type Level string

const (
	LevelOK                  Level = "ok"
	LevelWarn                Level = "warn"
	LevelCritical            Level = "critical"
	LevelMaintenanceRequired Level = "maintenance_required"
	LevelUnsupported         Level = "unsupported"
)

// Fingerprint names the one condition this package observes. The boot id and
// generation are separate dimensions on purpose: they distinguish an episode of
// the same condition from the condition itself, so a stale grant from an earlier
// boot or a cleared episode cannot be replayed against a fresh one.
const Fingerprint = "kernel-slab-unreclaimable"

// MinGrowthWindow is the least elapsed time a growth rate is trusted over. A
// rate extrapolated from a few minutes of post-boot allocation is noise.
const MinGrowthWindow = time.Hour

// DefaultSustain is the fallback window for the two cells when the resolved
// setpoint cell does not author a duration. It matches the 10m the host-pressure
// cells use so an unauthored window never fires faster.
const DefaultSustain = 10 * time.Minute

// Bars are the numeric decisions this package grades against. Every value comes
// from internal/setpoint at the start of a run; nothing here is a second
// constant.
type Bars struct {
	// MaintenanceSharePercent is the share of used memory above which a flat
	// slab needs its owner or a reboot (substrate/SB22).
	MaintenanceSharePercent float64
	// CriticalGrowthBytesPerDay is the growth above which a leaking slab is
	// critical (substrate/SB23), because it will exhaust memory on its own.
	CriticalGrowthBytesPerDay int64
	// Sustain is the authored window a breach must hold before it is graded.
	Sustain time.Duration
	// Source is the setpoint path the bars came from, reported beside them.
	Source string
}

// ResolveBars reads the two slab cells for this process at call time, so an
// edited bar file is honoured on the next run without a restart.
func ResolveBars() (Bars, error) {
	cwd, _ := os.Getwd()
	sp, err := setpoint.Resolve(os.Environ(), cwd)
	if err != nil {
		return Bars{}, fmt.Errorf("resolve host maintenance setpoint: %w", err)
	}
	fallback := setpoint.Fallback()
	share := sp.Max(setpoint.CellUnreclaimableSlab, fallback.Max(setpoint.CellUnreclaimableSlab, 0))
	growthMB := sp.Max(setpoint.CellUnreclaimableSlabGrowth, fallback.Max(setpoint.CellUnreclaimableSlabGrowth, 0))
	if share <= 0 || growthMB <= 0 {
		return Bars{}, fmt.Errorf("host maintenance setpoint %s has no positive slab bar", sp.Path)
	}
	return Bars{
		MaintenanceSharePercent:   share,
		CriticalGrowthBytesPerDay: int64(math.Round(growthMB * 1024 * 1024)),
		Sustain:                   sp.Sustain(setpoint.CellUnreclaimableSlab, DefaultSustain),
		Source:                    sp.Path,
	}, nil
}

// Baseline is the first unreclaimable reading of one boot. Growth is measured
// from it, so it is written once and never refreshed within a boot: refreshing
// it would turn a slow leak into a flat line.
type Baseline struct {
	BootID      string
	Fingerprint string
	Bytes       uint64
	ObservedAt  time.Time
	Generation  int
}

// Input is one memory observation. The slab fields are optional because
// hostinventory reports nil when the platform does not expose them; nil is
// "unread", never a measured zero.
type Input struct {
	OS                     string
	TotalBytes             uint64
	AvailableBytes         uint64
	SlabBytes              *uint64
	SlabReclaimableBytes   *uint64
	SlabUnreclaimableBytes *uint64
	BootID                 string
	ObservedAt             time.Time
}

// InputFromSnapshot adapts a hostinventory memory snapshot to an Input. The
// boot id is passed separately because the portable Snapshot does not carry one.
func InputFromSnapshot(snapshot hostinventory.Snapshot, bootID string, observedAt time.Time) Input {
	return Input{
		OS:                     snapshot.OS,
		TotalBytes:             snapshot.Memory.TotalBytes,
		AvailableBytes:         snapshot.Memory.AvailableBytes,
		SlabBytes:              snapshot.Memory.SlabBytes,
		SlabReclaimableBytes:   snapshot.Memory.SlabReclaimableBytes,
		SlabUnreclaimableBytes: snapshot.Memory.SlabUnreclaimableBytes,
		BootID:                 bootID,
		ObservedAt:             observedAt,
	}
}

// Verdict is the classified reading. It carries the numbers the decision and the
// check result both need, so neither re-derives them.
type Verdict struct {
	Level         Level
	Reason        string
	Fingerprint   string
	Generation    int
	BootID        string
	ObservedAt    time.Time
	OS            string
	SlabBytes     uint64
	Reclaimable   uint64
	Unreclaimable uint64
	UsedBytes     uint64
	SharePercent  float64

	BaselineBytes      uint64
	BaselineObservedAt time.Time
	GrowthBytes        int64
	GrowthBytesPerDay  int64
	GrowthWindow       time.Duration
	GrowthRateKnown    bool

	// SetpointSource names the bar file behind the numbers.
	SetpointSource string
	// SuppressedUntil is set when an operator answer is still keeping the ask
	// closed; the check reports it so silence is visible rather than mistaken
	// for a healthy reading.
	SuppressedUntil time.Time
	SuppressionKind string
	// GrantID is set while an approved reboot authorisation is still live.
	GrantID string
}

// Evaluate classifies one reading. It is pure: the caller supplies the persisted
// baseline and the bars, so the same inputs always produce the same verdict.
//
// The rules are deliberately different for size and growth. A slab that is large
// and flat is maintenance_required: nothing on the host frees it, and no amount
// of reclaiming will help. A slab that is growing fast is critical even while
// its share is below the maintenance bar, because it is on a path to exhausting
// memory. A large reading with an unknown trend stays a warning.
func Evaluate(in Input, baseline *Baseline, bars Bars) Verdict {
	verdict := Verdict{
		Fingerprint:    Fingerprint,
		BootID:         in.BootID,
		ObservedAt:     in.ObservedAt,
		OS:             in.OS,
		SetpointSource: bars.Source,
	}
	if !strings.EqualFold(strings.TrimSpace(in.OS), "linux") {
		verdict.Level = LevelUnsupported
		verdict.Reason = "kernel slab accounting is Linux-only; this platform exposes no unreclaimable slab reading"
		return verdict
	}
	if in.SlabUnreclaimableBytes == nil {
		verdict.Level = LevelUnsupported
		verdict.Reason = "the kernel did not expose SUnreclaim in /proc/meminfo; no slab reading is available"
		return verdict
	}
	if in.TotalBytes == 0 {
		verdict.Level = LevelUnsupported
		verdict.Reason = "total memory is unread, so the slab share cannot be computed"
		return verdict
	}
	verdict.Unreclaimable = *in.SlabUnreclaimableBytes
	if in.SlabBytes != nil {
		verdict.SlabBytes = *in.SlabBytes
	}
	if in.SlabReclaimableBytes != nil {
		verdict.Reclaimable = *in.SlabReclaimableBytes
	}
	if in.AvailableBytes <= in.TotalBytes {
		verdict.UsedBytes = in.TotalBytes - in.AvailableBytes
	} else {
		verdict.UsedBytes = in.TotalBytes
	}
	if verdict.UsedBytes > 0 {
		verdict.SharePercent = 100 * float64(verdict.Unreclaimable) / float64(verdict.UsedBytes)
	}
	if baseline != nil && in.BootID != "" && baseline.BootID == in.BootID {
		verdict.BaselineBytes = baseline.Bytes
		verdict.BaselineObservedAt = baseline.ObservedAt
		verdict.Generation = baseline.Generation
		if !in.ObservedAt.IsZero() && !baseline.ObservedAt.IsZero() {
			verdict.GrowthWindow = in.ObservedAt.Sub(baseline.ObservedAt)
			if verdict.GrowthWindow >= MinGrowthWindow {
				verdict.GrowthBytes = int64(verdict.Unreclaimable) - int64(baseline.Bytes)
				verdict.GrowthBytesPerDay = int64(math.Round(float64(verdict.GrowthBytes) / verdict.GrowthWindow.Hours() * 24))
				verdict.GrowthRateKnown = true
			}
		}
	}

	warnShare := bars.MaintenanceSharePercent / 2
	switch {
	case verdict.SharePercent < warnShare:
		verdict.Level = LevelOK
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is %.1f%% of used memory, below the %.1f%% observation bar",
			humanBytes(verdict.Unreclaimable), verdict.SharePercent, warnShare)
	case verdict.GrowthRateKnown && verdict.GrowthBytesPerDay >= bars.CriticalGrowthBytesPerDay && verdict.GrowthBytes > 0:
		verdict.Level = LevelCritical
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is growing by %s per day; at this rate it will exhaust the host",
			humanBytes(verdict.Unreclaimable), humanBytes(uint64(verdict.GrowthBytesPerDay)))
	case verdict.GrowthBytes < 0:
		verdict.Level = LevelWarn
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is %.1f%% of used memory but shrinking by %s since this boot started",
			humanBytes(verdict.Unreclaimable), verdict.SharePercent, humanBytes(uint64(-verdict.GrowthBytes)))
	case verdict.awaitingTrend(bars):
		verdict.Level = LevelWarn
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is %.1f%% of used memory, meeting the %.1f%% maintenance bar. Determining its trend requires %s of observations from this boot",
			humanBytes(verdict.Unreclaimable), verdict.SharePercent, bars.MaintenanceSharePercent, MinGrowthWindow)
	case verdict.SharePercent >= bars.MaintenanceSharePercent:
		verdict.Level = LevelMaintenanceRequired
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is %.1f%% of used memory and is not clearing; it needs its owner to release it or a reboot",
			humanBytes(verdict.Unreclaimable), verdict.SharePercent)
	default:
		verdict.Level = LevelWarn
		verdict.Reason = fmt.Sprintf("%s of unreclaimable kernel memory is %.1f%% of used memory, below the %.1f%% maintenance bar but above the %.1f%% observation bar",
			humanBytes(verdict.Unreclaimable), verdict.SharePercent, bars.MaintenanceSharePercent, warnShare)
	}
	return verdict
}

func (v Verdict) awaitingTrend(bars Bars) bool {
	return !v.GrowthRateKnown && v.SharePercent >= bars.MaintenanceSharePercent
}

// humanBytes renders a byte count the way the decision text and check message
// read it: whole MiB or GiB, never a raw byte count.
func humanBytes(bytes uint64) string {
	const (
		mib = 1024 * 1024
		gib = 1024 * mib
	)
	switch {
	case bytes >= gib:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/float64(gib))
	case bytes >= mib:
		return fmt.Sprintf("%.0f MiB", float64(bytes)/float64(mib))
	default:
		return fmt.Sprintf("%.0f KiB", float64(bytes)/1024)
	}
}
