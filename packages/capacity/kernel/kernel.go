// Package kernel is the capacity model in Go: what occupies a host, who may be
// admitted, how a reservation is sized from evidence, and when deferred work
// starts.
//
// tools/capacity-model/Capacity.lean states these rules and proves what they
// guarantee. Tests replay every vector the model prints in
// tools/capacity-model/vectors.json and check Go's integer boundaries separately.
// Callers supply time, host readings and records. The kernel has no side effects.
package kernel

import (
	"math"
	"math/bits"
	"slices"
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

// Amounts are natural numbers in the model. Reporting saturates at MaxInt64.
// Admission checks the sums it needs exactly and rejects unrepresentable data.
func less(a, b int64) int64 { return max(max(a, 0)-max(b, 0), 0) }

func saturatingAdd(a, b int64) int64 {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

func commitments(ledger []Lease, now time.Time, p Pool) (held, attributed int64, ok bool) {
	ok = true
	for _, l := range ledger {
		if !l.Live(now) {
			continue
		}
		grant, seen := l.Held[p], l.Seen[p]
		if grant < 0 || grant > math.MaxInt64-held {
			return math.MaxInt64, 0, false
		}
		if seen < 0 || l.Floor[p] < 0 {
			ok = false
		}
		held += grant
		attributed += min(max(seen, 0), grant) // bounded by held
	}
	return
}

// HeldBy is what live leases hold of a pool.
func HeldBy(ledger []Lease, now time.Time, p Pool) int64 {
	held, _, _ := commitments(ledger, now, p)
	return held
}

// Attributed is the part of the observation that sensing attributes to live
// leases, never more than each one's grant.
func Attributed(ledger []Lease, now time.Time, p Pool) int64 {
	_, attributed, _ := commitments(ledger, now, p)
	return attributed
}

func occupied(observed int64, ledger []Lease, now time.Time, p Pool) (int64, bool) {
	held, attributed, ok := commitments(ledger, now, p)
	foreign := less(observed, attributed)
	if !ok || observed < 0 || foreign > math.MaxInt64-held {
		return math.MaxInt64, false
	}
	return held + foreign, true
}

// Occupied is what sensing shows plus what live leases hold that it does not
// show. Attribution is part of the observation, so a reading that attributes
// more than is observed is stale and is trusted only up to the observation.
// Equivalently, hold every grant plus the unattributed observation. Invalid
// inputs or a sum outside int64 report MaxInt64 and fail Headroom.
func Occupied(observed int64, ledger []Lease, now time.Time, p Pool) int64 {
	amount, _ := occupied(observed, ledger, now, p)
	return amount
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

// Balance retains both sides of the budget. At most one side is positive.
type Balance struct {
	Free    int64
	Deficit int64
}

// Headroom reports a pool's balance after protecting its reserve. Unknown,
// negative, or unrepresentable accounting cannot establish capacity.
func Headroom(h Host, ledger []Lease, now time.Time, p Pool) (Balance, bool) {
	s, found := h[p]
	if !found || !s.Sensed || s.Total < 0 || s.Reserve < 0 {
		return Balance{}, false
	}
	used, ok := occupied(s.Observed, ledger, now, p)
	if !ok {
		return Balance{}, false
	}
	if s.Reserve > s.Total {
		excess := s.Reserve - s.Total
		if excess > math.MaxInt64-used {
			return Balance{}, false
		}
		return Balance{Deficit: used + excess}, true
	}
	budget := s.Total - s.Reserve
	return Balance{Free: less(budget, used), Deficit: less(used, budget)}, true
}

// AvailableAfter is the room left after returned capacity first pays down
// existing overcommit. Passing a forecast of returns does not authorize them.
func (b Balance) AvailableAfter(returned int64) int64 {
	return saturatingAdd(b.Free, less(returned, b.Deficit))
}

// RequiredReclaim is the minimum return needed for this demand. It is exact
// for every grant and saturates on a shortfall greater than MaxInt64.
func (b Balance) RequiredReclaim(need int64) int64 {
	return saturatingAdd(b.Deficit, less(need, b.Free))
}

func (b Balance) fits(need, returned int64) bool {
	// Even a named zero demand must leave the reserve intact. Do not use
	// RequiredReclaim here: a saturated shortfall can equal a real return.
	return need >= 0 && b.Deficit <= returned && need <= b.AvailableAfter(returned)
}

// Free is a pool's free capacity. Use Headroom to account for any return.
func Free(h Host, ledger []Lease, now time.Time, p Pool) (int64, bool) {
	room, ok := Headroom(h, ledger, now, p)
	return room.Free, ok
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
		if floor := l.Floor[p]; floor >= 0 {
			sum = saturatingAdd(sum, less(l.Held[p], floor))
		}
	}
	return sum
}

func fits(room map[Pool]Balance, reclaimed []Lease, d Demand) bool {
	for p, need := range d {
		if !room[p].fits(need, Returned(reclaimed, p)) {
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
	room := make(map[Pool]Balance)
	for _, rung := range r.Rungs {
		for p := range rung {
			if _, known := room[p]; known {
				continue
			}
			b, ok := Headroom(h, ledger, now, p)
			if !ok {
				return Verdict{Kind: Deny, Why: Unsensed}
			}
			room[p] = b
		}
	}
	for p := range room {
		if h[p].Pressured {
			return Verdict{Kind: Deny, Why: Pressured}
		}
	}
	idle := Reclaimable(pol, ledger, now, r)
	for i, rung := range r.Rungs {
		if fits(room, nil, rung) {
			return Verdict{Kind: Grant, Rung: i}
		}
		if fits(room, idle, rung) {
			return Verdict{Kind: Grant, Rung: i, Reclaim: ids(idle)}
		}
	}
	if fits(room, Yielding(pol, ledger, now, r), r.Rungs[len(r.Rungs)-1]) {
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

// WithHeadroom adds pct percent, rounded up. The product may need 128
// bits even when the final answer fits. Saturate only the final amount.
func WithHeadroom(pct, n int64) int64 {
	if pct < 0 || n < 0 {
		return math.MaxInt64
	}
	hi, lo := bits.Mul64(uint64(n), uint64(pct))
	if hi >= 100 { // the quotient would exceed uint64
		return math.MaxInt64
	}
	q, rem := bits.Div64(hi, lo, 100)
	if q >= uint64(math.MaxInt64-n) {
		return math.MaxInt64
	}
	amount := n + int64(q)
	if rem != 0 {
		amount++
	}
	return amount
}

// IdleTarget may reduce a grant only when the owner has fenced its next
// wake behind admission and supplied a current attributed idle measurement.
// Zero requires affirmative proof of zero residency. Missing evidence must
// use Absent, which keeps the whole grant as an unfenced owner does.
func IdleTarget(pct, current, attributed int64, fenced bool) int64 {
	if !fenced || pct < 0 || current < 0 || attributed < 0 {
		return current
	}
	return min(current, WithHeadroom(pct, attributed))
}

// BurstDelta is the additional demand to admit before waking an idle owner.
// Keep its live current grant in the ledger and request this amount with
// NoReclaim. A negative input returns an invalid demand that Decide rejects.
func BurstDelta(current, target int64) int64 {
	if current < 0 || target < 0 {
		return Absent
	}
	return less(target, current)
}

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
	// Prompt means a person chose when it starts: now, or at NotBefore. It does
	// not wait for a quiet spell. It still needs an admission grant.
	Prompt bool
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
		budget := less(s.Total, s.Reserve)
		if expected < 0 || need < 0 || expected > budget || need > budget-expected {
			room = false
		}
	}
	return room
}

// Start decides whether deferred work starts now. It starts when it is due,
// the host is not in planned downtime, the hours ahead are quiet (or its
// deadline is near, or a person chose the moment), and admission grants it.
func Start(pol Policy, h Host, ledger []Lease, now time.Time, o Outlook, j Job) StartDecision {
	if now.Before(j.NotBefore) {
		return StartDecision{Hold: NotDue}
	}
	if o.Downtime {
		return StartDecision{Hold: Downtime}
	}
	if !j.Prompt && !Urgent(j, now) && !Quiet(h, o, j) {
		return StartDecision{Hold: BusyAhead}
	}
	verdict := Decide(pol, h, ledger, now, Request{Tier: j.Tier, Rungs: []Demand{j.Demand}, NoReclaim: j.NoReclaim})
	if !verdict.Granted() {
		return StartDecision{Hold: NoRoom, Verdict: verdict}
	}
	return StartDecision{Run: true, Reclaim: verdict.Reclaim, Verdict: verdict}
}

// WaitsFor lists the pools a job is short of now and would have once queued
// work ends. It is empty when the job is short of nothing, or when some pool
// would stay short even then: a job kept out by a resident service or a foreign
// process does not wait for the queue.
func WaitsFor(h Host, ledger []Lease, queued func(Lease) bool, now time.Time, d Demand) []Pool {
	var held []Lease
	for _, l := range ledger {
		if queued(l) {
			held = append(held, l)
		}
	}
	var short []Pool
	for p, need := range d {
		room, ok := Headroom(h, ledger, now, p)
		if !ok || !room.fits(need, HeldBy(held, now, p)) {
			return nil
		}
		if !room.fits(need, 0) {
			short = append(short, p)
		}
	}
	slices.Sort(short)
	return short
}

// Waiting is a job that waits for queued work: since when, and for which pools.
type Waiting struct {
	Tier  Tier
	Since time.Time
	Short []Pool
}

// MayPass reports whether a job may start in front of a waiting one: it is of a
// higher tier, needs nothing the waiting job is short of, or should end within
// the waiting job's patience.
func MayPass(patience time.Duration, w Waiting, now time.Time, j Job) bool {
	if j.Tier > w.Tier || !now.Add(j.Run).After(w.Since.Add(patience)) {
		return true
	}
	for _, p := range w.Short {
		if j.Demand[p] > 0 {
			return false
		}
	}
	return true
}
