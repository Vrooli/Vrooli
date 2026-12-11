// Package kernel is the capacity model in Go: what occupies a host, who may be
// admitted, how a reservation is sized from evidence, and when deferred work
// starts.
//
// tools/capacity-model/Capacity.lean states these rules and proves what they
// guarantee. This package is the same rules, function for function, and its
// tests replay every vector the model prints (tools/capacity-model/vectors.json),
// so a rule cannot change here without changing there. It is pure: no clock, no
// host sensing, no storage. Callers project their own records into these types.
package kernel

import (
	"sort"
	"strings"
	"time"
)

// Pool is one independently exhaustible quantity of a host. A GPU is named by
// its device UUID and a filesystem by its identity, never by an index or a path.
// Amounts are in the pool's own unit: bytes for memory and disk, millicores for CPU.
type Pool string

const (
	RAM Pool = "ram"
	CPU Pool = "cpu"

	vramPrefix = "vram:"
	diskPrefix = "disk:"
)

// VRAM names the memory of one GPU.
func VRAM(gpuUUID string) Pool { return Pool(vramPrefix + gpuUUID) }

// Disk names the space of one filesystem.
func Disk(filesystemID string) Pool { return Pool(diskPrefix + filesystemID) }

// Compressible reports whether the pool's use is shared in time rather than
// held: CPU. A short burst to full is normal there, so the usage record keeps
// the hour's mean for such a pool and the hour's peak for a held one.
func (p Pool) Compressible() bool { return p == CPU }

// GPU returns the device a VRAM pool names.
func (p Pool) GPU() (string, bool) { return strings.CutPrefix(string(p), vramPrefix) }

// Filesystem returns the filesystem a disk pool names.
func (p Pool) Filesystem() (string, bool) { return strings.CutPrefix(string(p), diskPrefix) }

// Demand is what one unit of work needs, over every pool it touches. A pool it
// does not name is not needed; a pool it names with zero must still be sensed.
type Demand map[Pool]int64

func (d Demand) pools() []Pool {
	out := make([]Pool, 0, len(d))
	for p := range d {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Tier is who wins contention, lowest first.
type Tier int

const (
	Batch       Tier = 1
	Service     Tier = 2
	Interactive Tier = 3
)

var tierNames = map[Tier]string{Batch: "batch", Service: "service", Interactive: "interactive"}

func (t Tier) String() string { return tierNames[t] }

// ParseTier reads a tier name.
func ParseTier(name string) (Tier, bool) {
	for tier, text := range tierNames {
		if text == name {
			return tier, true
		}
	}
	return 0, false
}

// Lease is a heartbeat promise over a grant. It holds capacity only until its
// deadline; a lapsed lease holds nothing and is never revived.
type Lease struct {
	ID   string
	Tier Tier
	// Held is the amounts granted.
	Held Demand
	// Floor is what the lease keeps when reclaimed: its lowest rung. Empty
	// means it gives everything back.
	Floor Demand
	// Seen is the part of this lease's use that host sensing already shows and
	// attributes to it. Unknown attribution is empty, which charges the whole
	// grant on top of the observation.
	Seen     Demand
	Deadline time.Time
	Released bool
	// Active is reported by the owner of the work, never inferred.
	Active    bool
	IdleSince time.Time
	Grace     time.Duration
	// Yields lets an idle lease give way to work at or above the yield floor,
	// not only to a higher tier.
	Yields bool
	// Pinned leases are never reclaimed.
	Pinned bool
}

// Live reports whether the lease still holds its grant.
func (l Lease) Live(now time.Time) bool { return !l.Released && !now.After(l.Deadline) }

// Renew extends a live lease. A lapsed or released lease does not renew.
func (l Lease) Renew(now time.Time, ttl time.Duration) (Lease, bool) {
	if !l.Live(now) {
		return Lease{}, false
	}
	l.Deadline = now.Add(ttl)
	return l, true
}

func less(a, b int64) int64 {
	if a > b {
		return a - b
	}
	return 0
}

// HeldBy is what live leases hold of a pool.
func HeldBy(ledger []Lease, now time.Time, p Pool) int64 {
	var sum int64
	for _, l := range ledger {
		if l.Live(now) {
			sum += l.Held[p]
		}
	}
	return sum
}

// Attributed is the part of the observation that sensing attributes to live
// leases, never more than each one's grant.
func Attributed(ledger []Lease, now time.Time, p Pool) int64 {
	var sum int64
	for _, l := range ledger {
		if l.Live(now) {
			sum += min(l.Seen[p], l.Held[p])
		}
	}
	return sum
}

// Occupied is what sensing shows plus what live leases hold that it does not
// show. Attribution is part of the observation, so a reading that attributes
// more than is observed is stale and is trusted only up to the observation.
// The result is never below max(observed, held) and never above their sum.
func Occupied(observed int64, ledger []Lease, now time.Time, p Pool) int64 {
	return observed + less(HeldBy(ledger, now, p), min(Attributed(ledger, now, p), observed))
}

// PoolState is one pool as sensed.
type PoolState struct {
	Total int64
	// Reserve is headroom that is never granted.
	Reserve int64
	// Observed is the use sensing shows. Sensed is false when the pool could
	// not be read; unknown is never read as zero.
	Observed int64
	Sensed   bool
	// Pressured means the host is already stalling for this pool (memory
	// reclaim, swap), so whatever it shows as free is not usable. Nothing more
	// is granted from it until the pressure clears.
	Pressured bool
}

// Host is every pool that exists on the machine.
type Host map[Pool]PoolState

// Free is a pool's free capacity; ok is false when the pool is absent or unsensed.
func Free(h Host, ledger []Lease, now time.Time, p Pool) (free int64, ok bool) {
	s, found := h[p]
	if !found || !s.Sensed {
		return 0, false
	}
	return less(less(s.Total, s.Reserve), Occupied(s.Observed, ledger, now, p)), true
}

// Policy holds the admission levers.
type Policy struct {
	// YieldFloor is the lowest tier an idle yielding lease gives way to.
	YieldFloor Tier
}

// Request is the rungs a unit of work can run at, preferred first, and whether
// it may displace anyone.
type Request struct {
	Tier  Tier
	Rungs []Demand
	// NoReclaim takes only capacity that is already free.
	NoReclaim bool
}

// YieldsTo reports whether a lease would give way to this request once idle.
// It is tier and consent only; activity is separate.
func YieldsTo(pol Policy, l Lease, r Request) bool {
	return !r.NoReclaim && !l.Pinned && (l.Tier < r.Tier || (l.Yields && pol.YieldFloor <= r.Tier))
}

// IdleFor reports whether the owner has reported idle for the lease's full
// grace. Only a report of idle counts.
func IdleFor(l Lease, now time.Time) bool {
	return !l.Active && !now.Before(l.IdleSince.Add(l.Grace))
}

func relieves(r Request, l Lease) bool {
	for _, rung := range r.Rungs {
		for p := range rung {
			if l.Floor[p] < l.Held[p] {
				return true
			}
		}
	}
	return false
}

func yielding(pol Policy, now time.Time, r Request, l Lease) bool {
	return l.Live(now) && YieldsTo(pol, l, r) && relieves(r, l)
}

// Yielding lists the leases that give way to this request once their owners
// report idle, in ledger order.
func Yielding(pol Policy, ledger []Lease, now time.Time, r Request) []Lease {
	var out []Lease
	for _, l := range ledger {
		if yielding(pol, now, r, l) {
			out = append(out, l)
		}
	}
	return out
}

// Reclaimable lists the yielding leases that are idle past their grace now.
func Reclaimable(pol Policy, ledger []Lease, now time.Time, r Request) []Lease {
	var out []Lease
	for _, l := range Yielding(pol, ledger, now, r) {
		if IdleFor(l, now) {
			out = append(out, l)
		}
	}
	return out
}

// Returned is what reclaiming a set of leases gives back to a pool: each steps
// down to its floor.
func Returned(leases []Lease, p Pool) int64 {
	var sum int64
	for _, l := range leases {
		sum += less(l.Held[p], l.Floor[p])
	}
	return sum
}

func fits(h Host, ledger []Lease, now time.Time, reclaimed []Lease, d Demand) bool {
	for p, need := range d {
		free, ok := Free(h, ledger, now, p)
		if !ok || need > free+Returned(reclaimed, p) {
			return false
		}
	}
	return true
}

func sensed(h Host, d Demand) bool {
	for p := range d {
		if s, ok := h[p]; !ok || !s.Sensed {
			return false
		}
	}
	return true
}

// Refusal is why a request was denied.
type Refusal string

const (
	// Unsized: the request names no rung, or a rung names no pool.
	Unsized Refusal = "unsized"
	// Unsensed: a pool the request needs is absent or could not be sensed.
	Unsensed Refusal = "unsensed"
	// Pressured: a pool the request needs is under pressure.
	Pressured Refusal = "pressured"
	// Insufficient: it would not fit even if every yielding lease went idle.
	Insufficient Refusal = "insufficient"
)

// VerdictKind is the shape of an admission answer.
type VerdictKind string

const (
	Grant VerdictKind = "grant"
	Queue VerdictKind = "queue"
	Deny  VerdictKind = "deny"
)

// Verdict is the admission answer. A grant names the rung to run at (0 is the
// preferred one) and the leases to reclaim first. Queue means nothing fits now
// but the last rung would once the yielding leases go idle.
type Verdict struct {
	Kind    VerdictKind
	Rung    int
	Reclaim []string
	Why     Refusal
}

// Granted reports whether the work may run.
func (v Verdict) Granted() bool { return v.Kind == Grant }

func ids(leases []Lease) []string {
	out := make([]string, len(leases))
	for i, l := range leases {
		out[i] = l.ID
	}
	return out
}

// Decide answers one request against the sensed host and the ledger.
func Decide(pol Policy, h Host, ledger []Lease, now time.Time, r Request) Verdict {
	if len(r.Rungs) == 0 {
		return Verdict{Kind: Deny, Why: Unsized}
	}
	for _, rung := range r.Rungs {
		if len(rung) == 0 {
			return Verdict{Kind: Deny, Why: Unsized}
		}
		for _, amount := range rung {
			if amount < 0 {
				return Verdict{Kind: Deny, Why: Unsized}
			}
		}
	}
	for _, rung := range r.Rungs {
		if !sensed(h, rung) {
			return Verdict{Kind: Deny, Why: Unsensed}
		}
	}
	for _, rung := range r.Rungs {
		for p := range rung {
			if h[p].Pressured {
				return Verdict{Kind: Deny, Why: Pressured}
			}
		}
	}
	idle := Reclaimable(pol, ledger, now, r)
	for i, rung := range r.Rungs {
		if fits(h, ledger, now, nil, rung) {
			return Verdict{Kind: Grant, Rung: i}
		}
		if fits(h, ledger, now, idle, rung) {
			return Verdict{Kind: Grant, Rung: i, Reclaim: ids(idle)}
		}
	}
	if fits(h, ledger, now, Yielding(pol, ledger, now, r), r.Rungs[len(r.Rungs)-1]) {
		return Verdict{Kind: Queue}
	}
	return Verdict{Kind: Deny, Why: Insufficient}
}

// Basis is how an amount is known, best first.
type Basis string

const (
	Measured Basis = "measured"
	Sourced  Basis = "sourced"
	Assumed  Basis = "assumed"
	Unknown  Basis = "unknown"
)

// Evidence is what is known about one configuration's size. A negative value
// means that figure is absent.
type Evidence struct {
	// Declared is the owner's own figure: a manifest rung or a request estimate.
	Declared int64
	// Peak is the measured high-water mark for this exact configuration.
	Peak int64
	// Settled means the peak has been sampled under real work often enough to
	// stand alone.
	Settled bool
}

// Absent marks a missing figure in Evidence.
const Absent int64 = -1

// WithHeadroom adds pct percent, rounded up.
func WithHeadroom(pct, n int64) int64 { return n + (n*pct+99)/100 }

// Sized derives a reservation from evidence. A settled measurement sets the
// amount in both directions; an unsettled one can only raise what the owner
// declared; no evidence is no size.
func Sized(pct int64, e Evidence) (amount int64, basis Basis, ok bool) {
	switch {
	case e.Peak >= 0 && e.Declared >= 0:
		if e.Settled {
			return WithHeadroom(pct, e.Peak), Measured, true
		}
		return max(e.Declared, WithHeadroom(pct, e.Peak)), Sourced, true
	case e.Peak >= 0:
		return WithHeadroom(pct, e.Peak), Measured, true
	case e.Declared >= 0:
		return e.Declared, Sourced, true
	}
	return 0, Unknown, false
}

// Sample is one reading of a pool. Soft is the part of the use that gives way
// to deferred work: held by deferred work itself, or returned by leases idle
// past their grace when batch work reclaims them. The forecast deferred work
// reads is of the rest.
type Sample struct {
	Time time.Time
	Used int64
	Soft int64
}

// Firm is the use deferred work must stay clear of.
func (s Sample) Firm() int64 { return less(s.Used, s.Soft) }

// SlotsPerWeek is the number of hour-of-week slots.
const SlotsPerWeek = 168

// Slot is the hour of the week an instant falls in. The week is fixed to the
// clock the samples use, so a learned weekly pattern needs no timezone setting.
func Slot(t time.Time) int { return int((t.Unix() / 3600) % SlotsPerWeek) }

// Profile is the highest firm use seen in each hour of the week. A slot with
// no history is absent.
type Profile map[int]int64

// Add folds one sample into the profile.
func (p Profile) Add(s Sample) {
	slot := Slot(s.Time)
	if current, ok := p[slot]; !ok || s.Firm() > current {
		p[slot] = s.Firm()
	}
}

// ProfileOf builds a profile from samples.
func ProfileOf(samples []Sample) Profile {
	p := Profile{}
	for _, s := range samples {
		p.Add(s)
	}
	return p
}

// SlotsOf lists the hours of the week a run touches. A run of a week or longer
// touches them all.
func SlotsOf(now time.Time, run time.Duration) []int {
	seconds := int64(run / time.Second)
	count := min(SlotsPerWeek, (now.Unix()%3600+seconds+3599)/3600)
	out := make([]int, 0, count)
	for i := int64(0); i < count; i++ {
		out = append(out, int((int64(Slot(now))+i)%SlotsPerWeek))
	}
	return out
}

// Expect is the expected firm use over a set of slots: the highest slot peak.
// ok is false if any slot has no history.
func (p Profile) Expect(slots []int) (expected int64, ok bool) {
	for _, slot := range slots {
		peak, known := p[slot]
		if !known {
			return 0, false
		}
		expected = max(expected, peak)
	}
	return expected, true
}

// Job is deferred work: what it needs, how long it should take and, if it
// matters, when it must be done.
type Job struct {
	Tier      Tier
	Demand    Demand
	Run       time.Duration
	NotBefore time.Time
	// Deadline is zero when the job has none.
	Deadline  time.Time
	NoReclaim bool
}

// Outlook is what the scheduler knows beyond the ledger.
type Outlook struct {
	// Downtime is true inside planned downtime.
	Downtime bool
	// Expected is the forecast firm use over the run, per pool. A pool with no
	// history is absent.
	Expected map[Pool]int64
	// QuietHours is whether the configured quiet hours are open. It is read
	// only when history is missing.
	QuietHours bool
}

// Hold is why deferred work is waiting.
type Hold string

const (
	NotDue    Hold = "notDue"
	Downtime  Hold = "downtime"
	BusyAhead Hold = "busyAhead"
	NoRoom    Hold = "noRoom"
)

// StartDecision is run (after reclaiming the named leases) or hold.
type StartDecision struct {
	Run     bool
	Reclaim []string
	Hold    Hold
	// Verdict is the admission answer when admission was asked.
	Verdict Verdict
}

// Urgent reports that starting any later would miss the deadline.
func Urgent(j Job, now time.Time) bool {
	return !j.Deadline.IsZero() && !j.Deadline.After(now.Add(j.Run))
}

// Quiet reports whether the hours ahead leave room for the whole run. Where
// any forecast is missing, the configured quiet hours decide.
func Quiet(h Host, o Outlook, j Job) bool {
	room := true
	for p, need := range j.Demand {
		s, present := h[p]
		expected, known := o.Expected[p]
		if !present || !known {
			return o.QuietHours
		}
		if expected+need > less(s.Total, s.Reserve) {
			room = false
		}
	}
	return room
}

// Start decides whether deferred work starts now. It starts when it is due,
// the host is not in planned downtime, the hours ahead are quiet (or its
// deadline is near), and admission grants it.
func Start(pol Policy, h Host, ledger []Lease, now time.Time, o Outlook, j Job) StartDecision {
	if now.Before(j.NotBefore) {
		return StartDecision{Hold: NotDue}
	}
	if o.Downtime {
		return StartDecision{Hold: Downtime}
	}
	if !Urgent(j, now) && !Quiet(h, o, j) {
		return StartDecision{Hold: BusyAhead}
	}
	verdict := Decide(pol, h, ledger, now, Request{Tier: j.Tier, Rungs: []Demand{j.Demand}, NoReclaim: j.NoReclaim})
	if !verdict.Granted() {
		return StartDecision{Hold: NoRoom, Verdict: verdict}
	}
	return StartDecision{Run: true, Reclaim: verdict.Reclaim, Verdict: verdict}
}
