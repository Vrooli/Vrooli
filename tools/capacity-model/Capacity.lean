import Kernel

/-
The capacity model (tools/capacity-model/README.md): what Vrooli means by host capacity, stated once.

It describes intent, not any one implementation. The Go broker (`internal/capacity`) and the deferred-work scheduler
(`packages/capacity/schedule`) are held to it by replaying the vectors `Vectors.lean` prints. Amounts are natural
numbers in the pool's own unit: bytes for memory and disk, millicores for CPU. Times are seconds.
-/
namespace Capacity

open PlanKernel (Basis)

/-! ## Pools and demands -/

/-- One independently exhaustible quantity of a host. A GPU is named by its device UUID and a filesystem by its
identity, never by an index or a path that can come to mean another device. -/
inductive Pool where
  | ram
  | cpu
  | vram (gpu : String)
  | disk (filesystem : String)
  deriving DecidableEq, Repr

/-- A pool whose use is shared in time rather than held: CPU. A short burst to full is normal there and takes
nothing away for good, so what the usage record keeps for such a pool is the mean over the sampling hour. Memory and
disk are held: what counts for them is the peak. -/
def Pool.compressible : Pool → Bool
  | .cpu => true
  | _ => false

/-- What one unit of work needs, over every pool it touches. A pool it does not name is not needed. -/
abbrev Demand := List (Pool × Nat)

/-- The amount a demand asks of one pool. -/
def need (d : Demand) (p : Pool) : Nat :=
  match d with
  | [] => 0
  | (q, n) :: rest => (if q = p then n else 0) + need rest p

/-- The pools a demand names. -/
def pools (d : Demand) : List Pool := d.map (·.1)

theorem needOutside (d : Demand) (p : Pool) (h : p ∉ pools d) : need d p = 0 := by
  induction d with
  | nil => rfl
  | cons head rest ih =>
    obtain ⟨q, n⟩ := head
    simp only [pools, List.map_cons, List.mem_cons, not_or] at h
    have hq : q ≠ p := fun e => h.1 e.symm
    simp only [need, hq, if_false, Nat.zero_add]
    exact ih h.2

/-! ## Leases: one liveness rule

A lease is a heartbeat promise. It holds capacity only until its deadline; a lapsed lease holds nothing and is never
revived, because the capacity it held may already be spent. Claims, disk jobs and queued-job leases are this one rule. -/

/-- Who wins contention, lowest first. -/
inductive Tier where
  | batch
  | service
  | interactive
  deriving DecidableEq, Repr

def Tier.rank : Tier → Nat
  | .batch => 1
  | .service => 2
  | .interactive => 3

structure Lease where
  id : String
  tier : Tier
  /-- The amounts granted. -/
  held : Demand
  /-- What the lease keeps when it is reclaimed: its lowest rung. Empty means it gives everything back. -/
  floor : Demand
  /-- The part of this lease's use that host sensing already shows and attributes to it. Unknown attribution is
  zero, which counts the whole grant on top of what sensing shows: the conservative reading. -/
  seen : Demand
  deadline : Nat
  released : Bool
  /-- Reported by the owner of the work; never inferred from age or utilisation. -/
  active : Bool
  idleSince : Nat
  grace : Nat
  /-- An idle lease with this set yields to work at or above the yield floor, not only to a higher tier. -/
  yields : Bool
  /-- Never reclaimed, whatever its tier or activity. -/
  pinned : Bool
  deriving Repr

def Lease.live (l : Lease) (now : Nat) : Bool := !l.released && decide (now ≤ l.deadline)

/-- Renew a lease. Only a live lease renews. -/
def Lease.renew (l : Lease) (now ttl : Nat) : Option Lease :=
  if l.live now then some { l with deadline := now + ttl } else none

theorem lapsedNeverRenews (l : Lease) (now ttl : Nat) (h : l.deadline < now) : l.renew now ttl = none := by
  have : l.live now = false := by simp [Lease.live]; omega
  simp [Lease.renew, this]

theorem releasedNeverRenews (l : Lease) (now ttl : Nat) (h : l.released = true) : l.renew now ttl = none := by
  simp [Lease.renew, Lease.live, h]

theorem renewKeepsGrant (l m : Lease) (now ttl : Nat) (h : l.renew now ttl = some m) :
    m.held = l.held ∧ m.tier = l.tier ∧ m.id = l.id := by
  unfold Lease.renew at h
  split at h
  · cases h; exact ⟨rfl, rfl, rfl⟩
  · cases h

/-! ## Accounting: what is occupied

Host sensing shows what is in use now. A lease that has not loaded yet is invisible to it, and a lease that has
loaded is already inside it. So occupied capacity is what sensing shows plus what live leases hold that it does not
show. One rule covers a resident model server (most of its grant is seen), a short operation with no attribution
(none of it is seen, so it counts in full) and a foreign process nobody claimed (inside the observation, held by no
lease). -/

/-- A sum over the live leases of a ledger. A lapsed or released lease contributes nothing to any of them. -/
def sumLive (f : Lease → Nat) (ledger : List Lease) (now : Nat) : Nat :=
  match ledger with
  | [] => 0
  | l :: rest => (if l.live now then f l else 0) + sumLive f rest now

/-- What live leases hold of a pool. -/
def heldBy (ledger : List Lease) (now : Nat) (p : Pool) : Nat := sumLive (fun l => need l.held p) ledger now

/-- The part of the observation that sensing attributes to live leases, never more than each one's grant. -/
def attributed (ledger : List Lease) (now : Nat) (p : Pool) : Nat :=
  sumLive (fun l => min (need l.seen p) (need l.held p)) ledger now

/-- Occupied: what sensing shows, plus what live leases hold that it does not show. Attribution is part of the
observation, so a reading that attributes more than is observed is stale and is trusted only up to the observation. -/
def occupied (observed : Nat) (ledger : List Lease) (now : Nat) (p : Pool) : Nat :=
  observed + (heldBy ledger now p - min (attributed ledger now p) observed)

/-- A lease that lapsed or was released occupies nothing. -/
theorem deadLeaseOccupiesNothing (observed : Nat) (l : Lease) (rest : List Lease) (now : Nat) (p : Pool)
    (h : l.live now = false) : occupied observed (l :: rest) now p = occupied observed rest now p := by
  simp [occupied, heldBy, attributed, sumLive, h]

/-- One pool as sensed. `observed` is unknown when the pool could not be sensed; unknown is never read as zero. -/
structure PoolState where
  pool : Pool
  total : Nat
  /-- Headroom that is never granted: the disk floor, the transient reserve. -/
  reserve : Nat
  observed : Option Nat
  /-- The pool is under pressure: the host is already stalling for it (memory reclaim, swap), so whatever it shows
  as free is not usable. Nothing more is granted from it until the pressure clears. -/
  pressured : Bool
  deriving Repr

abbrev Host := List PoolState

def Host.find (h : Host) (p : Pool) : Option PoolState := List.find? (fun s => decide (s.pool = p)) h

/-- Preserve both sides of a pool's balance. If 29 is occupied against a budget of 22,
returning 11 leaves 4 available. Discarding the deficit would offer all 11. -/
structure Balance where
  free : Nat
  deficit : Nat
  deriving Repr

def balance (total reserve used : Nat) : Balance :=
  ⟨total - (reserve + used), reserve + used - total⟩

def Balance.availableAfter (b : Balance) (back : Nat) : Nat := b.free + (back - b.deficit)

def Balance.requiredReclaim (b : Balance) (amount : Nat) : Nat := b.deficit + (amount - b.free)

/-- A named zero demand must also leave the reserve intact. -/
def Balance.fits (b : Balance) (amount back : Nat) : Bool :=
  decide (b.deficit ≤ back) && decide (amount ≤ b.availableAfter back)

theorem requiredReclaimExact (b : Balance) (amount back : Nat) :
    b.fits amount back = true ↔ b.requiredReclaim amount ≤ back := by
  simp only [Balance.fits, Bool.and_eq_true, decide_eq_true_eq]
  unfold Balance.requiredReclaim Balance.availableAfter
  omega

/-- The implemented comparison is equivalent in both directions to charging the full
obligation against the budget plus returns, including when the budget is already exceeded. -/
theorem fitBudgetIff (total reserve used amount back : Nat) :
    (balance total reserve used).fits amount back = true ↔ reserve + used + amount ≤ total + back := by
  rw [requiredReclaimExact]
  simp only [balance, Balance.requiredReclaim]
  omega

def headroom (h : Host) (ledger : List Lease) (now : Nat) (p : Pool) : Option Balance :=
  match h.find p with
  | some s => s.observed.map fun used => balance s.total s.reserve (occupied used ledger now p)
  | none => none

/-- Free capacity of a pool, unknown when the pool is absent or was not sensed. -/
def free (h : Host) (ledger : List Lease) (now : Nat) (p : Pool) : Option Nat :=
  (headroom h ledger now p).map (·.free)

/-! ### The accounting rule is sound, and never less cautious than the rule it replaces

Take any real state of the host: `foreign` use that no lease owns, and each live lease really using `uses l`, of which
sensing attributes `seen l` to it. If owners stay inside their grants, real use never exceeds what the rule counts as
occupied, whichever leases have loaded and whichever have not. -/

theorem sumLiveMono (f g : Lease → Nat) (ledger : List Lease) (now : Nat) (h : ∀ l ∈ ledger, f l ≤ g l) :
    sumLive f ledger now ≤ sumLive g ledger now := by
  induction ledger with
  | nil => simp [sumLive]
  | cons l rest ih =>
    have hl := h l (List.mem_cons_self ..)
    have ih' := ih fun m hm => h m (List.mem_cons_of_mem _ hm)
    simp only [sumLive]
    split <;> omega

theorem sumLiveCongr (f g : Lease → Nat) (ledger : List Lease) (now : Nat) (h : ∀ l ∈ ledger, f l = g l) :
    sumLive f ledger now = sumLive g ledger now :=
  Nat.le_antisymm (sumLiveMono f g ledger now fun l hl => Nat.le_of_eq (h l hl))
    (sumLiveMono g f ledger now fun l hl => Nat.le_of_eq (h l hl).symm)

theorem occupiedCoversRealUse (ledger : List Lease) (now : Nat) (p : Pool) (foreign : Nat) (uses : Lease → Nat)
    (inside : ∀ l ∈ ledger, uses l ≤ need l.held p) (honest : ∀ l ∈ ledger, need l.seen p ≤ uses l) :
    foreign + sumLive uses ledger now ≤
      occupied (foreign + sumLive (fun l => need l.seen p) ledger now) ledger now p := by
  have hseen : attributed ledger now p = sumLive (fun l => need l.seen p) ledger now :=
    sumLiveCongr _ _ ledger now fun l hl => Nat.min_eq_left (Nat.le_trans (honest l hl) (inside l hl))
  have h1 : sumLive (fun l => need l.seen p) ledger now ≤ sumLive uses ledger now := sumLiveMono _ _ ledger now honest
  have h2 : sumLive uses ledger now ≤ heldBy ledger now p := sumLiveMono _ _ ledger now inside
  simp only [occupied, hseen]
  omega

/-- Occupied is never below what sensing shows. -/
theorem occupiedAtLeastObserved (observed : Nat) (ledger : List Lease) (now : Nat) (p : Pool) :
    observed ≤ occupied observed ledger now p := Nat.le_add_right ..

/-- Occupied is never below what live leases hold. With the line above, it is never below
`max(observed, committed)`, the rule it replaces, so nothing that rule refused is admitted now. -/
theorem occupiedAtLeastHeld (observed : Nat) (ledger : List Lease) (now : Nat) (p : Pool) :
    heldBy ledger now p ≤ occupied observed ledger now p := by
  simp only [occupied]
  omega

/-- Occupied never counts more than the observation and every grant together. -/
theorem occupiedAtMostSum (observed : Nat) (ledger : List Lease) (now : Nat) (p : Pool) :
    occupied observed ledger now p ≤ observed + heldBy ledger now p := by
  simp only [occupied]
  omega

/-- The Go accumulation order. The unattributed remainder is charged in addition
to every grant, so a return never spends the remainder. -/
theorem occupiedIsHeldPlusUnattributed (observed : Nat) (ledger : List Lease) (now : Nat) (p : Pool) :
    occupied observed ledger now p = heldBy ledger now p + (observed - attributed ledger now p) := by
  have bound : attributed ledger now p ≤ heldBy ledger now p :=
    sumLiveMono _ _ ledger now fun _ _ => Nat.min_le_right ..
  unfold occupied
  omega

/-- Why the old rule was replaced: `max(observed, committed)` admits work that cannot fit. With 6 units of unclaimed
use and a 4-unit grant that has not loaded it reads 6 occupied of 12, grants a 6-unit request, and the host is asked
for 16. -/
example : max 6 4 + 6 ≤ 12 ∧ 6 + 4 + 6 > 12 := by decide

/-! ## Admission -/

structure Policy where
  /-- The lowest tier an idle yielding lease gives way to. -/
  yieldFloor : Tier
  deriving Repr

/-- A request: the rungs it can run at, preferred first, and whether it may displace anyone. -/
structure Request where
  tier : Tier
  rungs : List Demand
  /-- Take only capacity that is already free. -/
  noReclaim : Bool
  deriving Repr

/-- Whether a lease would give way to this request once idle. Tier and consent only; activity is separate. -/
def yieldsTo (pol : Policy) (l : Lease) (r : Request) : Bool :=
  !r.noReclaim && !l.pinned &&
    (decide (l.tier.rank < r.tier.rank) || (l.yields && decide (pol.yieldFloor.rank ≤ r.tier.rank)))

/-- Idle long enough to reclaim. Only a report of idle counts. -/
def idleFor (l : Lease) (now : Nat) : Bool := !l.active && decide (l.idleSince + l.grace ≤ now)

/-- Reclaiming the lease would return something to a pool the request names. -/
def relieves (r : Request) (l : Lease) : Bool :=
  r.rungs.any fun d => (pools d).any fun p => decide (need l.floor p < need l.held p)

/-- Live, relevant and consenting: the lease gives way to this request once its owner reports idle. -/
def yielding (pol : Policy) (now : Nat) (r : Request) (l : Lease) : Bool :=
  l.live now && yieldsTo pol l r && relieves r l

def reclaimable (pol : Policy) (now : Nat) (r : Request) (l : Lease) : Bool :=
  yielding pol now r l && idleFor l now

def reclaimableLeases (pol : Policy) (ledger : List Lease) (now : Nat) (r : Request) : List Lease :=
  ledger.filter (reclaimable pol now r)

def sumBy (f : Lease → Nat) : List Lease → Nat
  | [] => 0
  | l :: rest => f l + sumBy f rest

/-- What reclaiming a set of leases returns to a pool: each steps down to its floor. Reclaim degrades before it stops. -/
def returned (ls : List Lease) (p : Pool) : Nat := sumBy (fun l => need l.held p - need l.floor p) ls

/-- Remaining commitments after the selected leases return exactly what they can. -/
def retained (ledger : List Lease) (now : Nat) (take : Lease → Bool) (p : Pool) : Nat :=
  sumLive (fun l => if take l then min (need l.floor p) (need l.held p) else need l.held p) ledger now

theorem returnsConserveGrants (ledger : List Lease) (now : Nat) (take : Lease → Bool) (p : Pool)
    (live : ∀ l, take l = true → l.live now = true) :
    returned (ledger.filter take) p + retained ledger now take p = heldBy ledger now p := by
  unfold returned retained heldBy
  induction ledger with
  | nil => rfl
  | cons l rest ih =>
    cases ht : take l with
    | false =>
      simp only [List.filter_cons, ht, Bool.false_eq_true, if_false, sumLive]
      omega
    | true =>
      simp only [List.filter_cons, ht, live l ht, if_true, sumBy, sumLive]
      omega

/-- On a representable snapshot, the reported room and the amount needed by
any grant fit the same width as total and occupied. This does not assume that
total plus returns or reserve plus occupancy fits that width. -/
theorem grantAmountsBounded (ledger : List Lease) (now : Nat) (p : Pool) (take : Lease → Bool)
    (live : ∀ l, take l = true → l.live now = true) (total reserve used amount : Nat)
    (hf : (balance total reserve (occupied used ledger now p)).fits amount (returned (ledger.filter take) p) = true) :
    (balance total reserve (occupied used ledger now p)).availableAfter (returned (ledger.filter take) p) ≤ total ∧
    (balance total reserve (occupied used ledger now p)).requiredReclaim amount ≤ occupied used ledger now p := by
  have := returnsConserveGrants ledger now take p live
  have held := occupiedAtLeastHeld used ledger now p
  rw [requiredReclaimExact] at hf
  constructor
  · simp only [Balance.availableAfter, balance]
    omega
  · omega

/-- A demand fits when every pool it names is sensed and has room, counting `extra` returned by reclaim. -/
def fits (h : Host) (ledger : List Lease) (now : Nat) (extra : Pool → Nat) (d : Demand) : Bool :=
  (pools d).all fun p =>
    match headroom h ledger now p with
    | some room => room.fits (need d p) (extra p)
    | none => false

/-- Every pool the demand names was sensed. -/
def sensed (h : Host) (d : Demand) : Bool :=
  (pools d).all fun p => match h.find p with
    | some s => s.observed.isSome
    | none => false

/-- A pool a demand names is under pressure. -/
def pressed (h : Host) (d : Demand) : Bool :=
  (pools d).any fun p => match h.find p with
    | some s => s.pressured
    | none => false

inductive Refusal where
  /-- The request names no rung, or a rung names no pool. Unknown size is never zero. -/
  | unsized
  /-- A pool the request needs is absent or could not be sensed. -/
  | unsensed
  /-- A pool the request needs is under pressure. -/
  | pressured
  /-- It would not fit even if every lease that yields to it went idle. -/
  | insufficient
  deriving DecidableEq, Repr

inductive Verdict where
  /-- Run at this rung (0 is the preferred one) after reclaiming these leases. -/
  | grant (rung : Nat) (reclaim : List String)
  /-- Nothing fits now; the last rung would once the leases that yield to this request go idle. -/
  | queue
  | deny (why : Refusal)
  deriving DecidableEq, Repr

def Verdict.granted : Verdict → Bool
  | .grant _ _ => true
  | _ => false

/-- In preference order, try each rung without reclaim before trying that rung with reclaim. -/
def firstFit (h : Host) (ledger : List Lease) (now : Nat) (idle : List Lease) : Nat → List Demand → Option Verdict
  | _, [] => none
  | i, d :: rest =>
    if fits h ledger now (fun _ => 0) d then some (.grant i [])
    else if fits h ledger now (returned idle) d then some (.grant i (idle.map (·.id)))
    else firstFit h ledger now idle (i + 1) rest

def decide' (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request) : Verdict :=
  if r.rungs.isEmpty || r.rungs.any (·.isEmpty) then .deny .unsized
  else if !r.rungs.all (sensed h) then .deny .unsensed
  else if r.rungs.any (pressed h) then .deny .pressured
  else
    match firstFit h ledger now (reclaimableLeases pol ledger now r) 0 r.rungs with
    | some v => v
    | none =>
      let eventually := ledger.filter (yielding pol now r)
      match r.rungs.getLast? with
      | some floor => if fits h ledger now (returned eventually) floor then .queue else .deny .insufficient
      | none => .deny .unsized

/-! ### What admission guarantees -/

theorem firstFitGrants (h : Host) (ledger : List Lease) (now : Nat) (idle : List Lease) (i : Nat) (rungs : List Demand)
    (v : Verdict) (hv : firstFit h ledger now idle i rungs = some v) :
    ∃ k reclaim d, v = .grant (i + k) reclaim ∧ rungs[k]? = some d ∧
      ((reclaim = [] ∧ fits h ledger now (fun _ => 0) d = true) ∨
       (reclaim = idle.map (·.id) ∧ fits h ledger now (returned idle) d = true)) := by
  induction rungs generalizing i with
  | nil => simp [firstFit] at hv
  | cons d rest ih =>
    unfold firstFit at hv
    split at hv
    · rename_i hfit
      cases hv
      exact ⟨0, [], d, rfl, rfl, .inl ⟨rfl, hfit⟩⟩
    · split at hv
      · rename_i hfit
        cases hv
        exact ⟨0, _, d, rfl, rfl, .inr ⟨rfl, hfit⟩⟩
      · obtain ⟨k, reclaim, e, hk, hmem, hcase⟩ := ih (i + 1) hv
        rw [show i + 1 + k = i + (k + 1) by omega] at hk
        exact ⟨k + 1, reclaim, e, hk, hmem, hcase⟩

/-- A grant names a rung of the request that fits, and reclaims either nobody or exactly the idle leases that yield. -/
theorem grantFits (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request) (k : Nat)
    (reclaim : List String) (hv : decide' pol h ledger now r = .grant k reclaim) :
    ∃ d, r.rungs[k]? = some d ∧
      ((reclaim = [] ∧ fits h ledger now (fun _ => 0) d = true) ∨
      (reclaim = (reclaimableLeases pol ledger now r).map (·.id) ∧
        fits h ledger now (returned (reclaimableLeases pol ledger now r)) d = true)) := by
  unfold decide' at hv
  split at hv
  · cases hv
  · split at hv
    · cases hv
    · split at hv
      · cases hv
      · split at hv
        · rename_i v hfirst
          obtain ⟨k', reclaim', d, hk, hmem, hcase⟩ := firstFitGrants _ _ _ _ _ _ _ hfirst
          rw [hk, Nat.zero_add] at hv
          cases hv
          exact ⟨d, hmem, hcase⟩
        · simp only at hv
          split at hv
          · split at hv <;> cases hv
          · cases hv

/-- A fit covers existing occupancy, demand and the reserve in each named pool.
This applies to every return, including no return, and every demand, including zero. -/
theorem fitKeepsReserve (h : Host) (ledger : List Lease) (now : Nat) (d : Demand) (p : Pool)
    (extra : Pool → Nat) (hp : p ∈ pools d) (hfit : fits h ledger now extra d = true) :
    ∃ s used, h.find p = some s ∧ s.observed = some used ∧
      s.reserve + occupied used ledger now p + need d p ≤ s.total + extra p := by
  simp only [fits, List.all_eq_true] at hfit
  have hf := hfit p hp
  cases hs : h.find p with
  | none => simp [headroom, hs] at hf
  | some s =>
    cases hobs : s.observed with
    | none => simp [headroom, hs, hobs] at hf
    | some used =>
      simp only [headroom, hs, hobs, Option.map_some, fitBudgetIff] at hf
      exact ⟨s, used, rfl, hobs, hf⟩

/-- After reclaim each other lease keeps its full grant, each selected lease
keeps its floor up to its grant, and unattributed use stays charged. -/
theorem fitProtectsRetained (h : Host) (ledger : List Lease) (now : Nat) (d : Demand) (p : Pool)
    (take : Lease → Bool) (live : ∀ l, take l = true → l.live now = true) (hp : p ∈ pools d)
    (hfit : fits h ledger now (returned (ledger.filter take)) d = true) :
    ∃ s used, h.find p = some s ∧ s.observed = some used ∧
      s.reserve + (used - attributed ledger now p) + retained ledger now take p + need d p ≤ s.total := by
  obtain ⟨s, used, hs, hobs, hbudget⟩ := fitKeepsReserve h ledger now d p _ hp hfit
  rw [occupiedIsHeldPlusUnattributed] at hbudget
  have := returnsConserveGrants ledger now take p live
  exact ⟨s, used, hs, hobs, by omega⟩

/-- The exact rung named by a grant fits alongside the remaining commitments.
Returns are conditional on those owners actually reaching their floors. -/
theorem grantProtectsRetained (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (k : Nat) (reclaim : List String) (hv : decide' pol h ledger now r = .grant k reclaim) :
    ∃ d take, r.rungs[k]? = some d ∧ reclaim = (ledger.filter take).map (·.id) ∧
      (∀ l, take l = true → reclaimable pol now r l = true) ∧
      ∀ p ∈ pools d, ∃ s used, h.find p = some s ∧ s.observed = some used ∧
        s.reserve + (used - attributed ledger now p) + retained ledger now take p + need d p ≤ s.total := by
  obtain ⟨d, hd, hcase⟩ := grantFits pol h ledger now r k reclaim hv
  rcases hcase with ⟨he, hf⟩ | ⟨he, hf⟩
  · refine ⟨d, fun _ => false, hd, by simp [he], by simp, ?_⟩
    intro p hp
    apply fitProtectsRetained h ledger now d p (fun _ => false) (by simp) hp
    rw [show ledger.filter (fun _ => false) = [] by simp]
    exact hf
  · refine ⟨d, reclaimable pol now r, hd, he, fun _ ht => ht, ?_⟩
    intro p hp
    refine fitProtectsRetained h ledger now d p (reclaimable pol now r) ?_ hp hf
    intro l ht
    simp only [reclaimable, yielding, Bool.and_eq_true] at ht
    exact ht.1.1.1

theorem noFitRejectsEveryRung (h : Host) (ledger : List Lease) (now : Nat) (idle : List Lease) (i : Nat)
    (rungs : List Demand) (hn : firstFit h ledger now idle i rungs = none) :
    ∀ d ∈ rungs, fits h ledger now (returned idle) d ≠ true := by
  induction rungs generalizing i with
  | nil => simp
  | cons d rest ih =>
    unfold firstFit at hn
    split at hn
    · cases hn
    split at hn
    · cases hn
    · rename_i hf
      intro e he
      rcases List.mem_cons.mp he with rfl | hrest
      · exact hf
      · exact ih (i + 1) hn e hrest

/-- A queue has a specific reason to wait. The last rung must become feasible
with future returns and must still be infeasible with current returns. -/
theorem queueNeedsFutureReturn (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (hv : decide' pol h ledger now r = .queue) :
    ∃ d, r.rungs.getLast? = some d ∧
      fits h ledger now (returned (ledger.filter (yielding pol now r))) d = true ∧
      fits h ledger now (returned (reclaimableLeases pol ledger now r)) d ≠ true := by
  unfold decide' at hv
  split at hv <;> try cases hv
  split at hv <;> try cases hv
  split at hv <;> try cases hv
  split at hv
  · rename_i v hfirst
    obtain ⟨_, _, _, he, _⟩ := firstFitGrants _ _ _ _ _ _ _ hfirst
    rw [he] at hv
    cases hv
  · rename_i hfirst
    simp only at hv
    split at hv
    · rename_i d hd
      split at hv
      · rename_i hf
        exact ⟨d, hd, hf, noFitRejectsEveryRung _ _ _ _ _ _ hfirst d (List.mem_of_getLast? hd)⟩
      · cases hv
    · cases hv

/-- Forecasting that every permitted owner goes idle still charges non-yielding
grants and all retained floors. -/
theorem queueProtectsRetained (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (hv : decide' pol h ledger now r = .queue) :
    ∃ d, r.rungs.getLast? = some d ∧
      ∀ p ∈ pools d, ∃ s used, h.find p = some s ∧ s.observed = some used ∧
        s.reserve + (used - attributed ledger now p) + retained ledger now (yielding pol now r) p + need d p ≤
          s.total := by
  obtain ⟨d, hd, hf, _⟩ := queueNeedsFutureReturn pol h ledger now r hv
  refine ⟨d, hd, fun p hp => fitProtectsRetained h ledger now d p (yielding pol now r) ?_ hp hf⟩
  intro l ht
  simp only [yielding, Bool.and_eq_true] at ht
  exact ht.1.1

/-- A no-reclaim caller cannot be queued on the prospect of another owner going idle. -/
theorem noReclaimNeverQueues (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (hr : r.noReclaim = true) : decide' pol h ledger now r ≠ .queue := by
  intro hv
  obtain ⟨_, _, hf, hn⟩ := queueNeedsFutureReturn pol h ledger now r hv
  have empty : ledger.filter (yielding pol now r) = [] := by simp [yielding, yieldsTo, hr]
  have none : reclaimableLeases pol ledger now r = [] := by
    simp [reclaimableLeases, reclaimable, yielding, yieldsTo, hr]
  rw [empty] at hf
  rw [none] at hn
  exact hn hf

/-- Reclaim only ever names a live lease whose owner reported idle for its full grace and that is not pinned. -/
theorem reclaimableIsIdle (pol : Policy) (ledger : List Lease) (now : Nat) (r : Request) (l : Lease)
    (h : l ∈ reclaimableLeases pol ledger now r) :
    l.active = false ∧ l.pinned = false ∧ l.live now = true ∧ l.idleSince + l.grace ≤ now := by
  simp only [reclaimableLeases, List.mem_filter, reclaimable, yielding, yieldsTo, idleFor, Bool.and_eq_true,
    Bool.not_eq_true', decide_eq_true_eq] at h
  obtain ⟨_, ⟨⟨hlive, ⟨_, hpin⟩, _⟩, _⟩, hactive, hidle⟩ := h
  exact ⟨hactive, hpin, hlive, hidle⟩

/-- Both immediate and forecast reclaim require permission. Even a lower-tier
lease is protected from a request with no reclaim authority. -/
theorem yieldingRequiresPermission (pol : Policy) (now : Nat) (r : Request) (l : Lease)
    (hy : yielding pol now r l = true) :
    r.noReclaim = false ∧ l.pinned = false ∧
    (l.tier.rank < r.tier.rank ∨ (l.yields = true ∧ pol.yieldFloor.rank ≤ r.tier.rank)) := by
  simp only [yielding, yieldsTo, Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true', decide_eq_true_eq] at hy
  exact ⟨hy.1.2.1.1, hy.1.2.1.2, hy.1.2.2⟩

theorem noReclaimFitsFree (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request) (k : Nat)
    (reclaim : List String) (hr : r.noReclaim = true) (hv : decide' pol h ledger now r = .grant k reclaim) :
    reclaim = [] ∧ ∃ d, r.rungs[k]? = some d ∧ fits h ledger now (fun _ => 0) d = true := by
  have hnone : reclaimableLeases pol ledger now r = [] := by
    simp [reclaimableLeases, reclaimable, yielding, yieldsTo, hr]
  obtain ⟨d, hd, hcase⟩ := grantFits pol h ledger now r k reclaim hv
  rw [hnone] at hcase
  rcases hcase with ⟨he, hf⟩ | ⟨he, hf⟩ <;> exact ⟨he, d, hd, hf⟩

/-- A request that may not reclaim is granted from free capacity alone: it displaces nobody. -/
theorem noReclaimDisplacesNobody (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request) (k : Nat)
    (reclaim : List String) (hr : r.noReclaim = true) (hv : decide' pol h ledger now r = .grant k reclaim) :
    reclaim = [] :=
  (noReclaimFitsFree pol h ledger now r k reclaim hr hv).1

/-- A request that needs a pool nobody could sense is never granted: unknown capacity is not free capacity. -/
theorem unsensedNeverGranted (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (hu : r.rungs.all (sensed h) = false) : (decide' pol h ledger now r).granted = false := by
  unfold decide'
  split
  · rfl
  · simp [hu, Verdict.granted]

/-- A request that needs a pool under pressure is never granted, whatever that pool shows as free. -/
theorem pressuredNeverGranted (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (r : Request)
    (hp : r.rungs.any (pressed h) = true) : (decide' pol h ledger now r).granted = false := by
  unfold decide'
  split
  · rfl
  · split
    · rfl
    · simp [Verdict.granted]

/-- A request with no size is never granted: unknown size is not zero. -/
theorem unsizedNeverGranted (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (tier : Tier) (noReclaim : Bool) :
    (decide' pol h ledger now ⟨tier, [], noReclaim⟩).granted = false := by
  simp [decide', Verdict.granted]

/-! ## Sizing: an amount and how it is known

A reservation is derived, not typed in. The owner declares what it expects; the host measures the high-water mark of
what it really used. Once the measurement has seen real work it sets the amount, in both directions. Until then it can
only raise the declared amount. No evidence at all is no size, and admission refuses it. -/

structure Evidence where
  /-- The owner's own figure: a manifest rung or a request estimate. -/
  declared : Option Nat
  /-- The measured high-water mark for this exact configuration. -/
  peak : Option Nat
  /-- The peak has been sampled under real work often enough to stand alone. -/
  settled : Bool
  deriving Repr

def withHeadroom (pct n : Nat) : Nat := n + (n * pct + 99) / 100

def sized (pct : Nat) (e : Evidence) : Option (Nat × Basis) :=
  match e.peak, e.declared with
  | some m, some d => if e.settled then some (withHeadroom pct m, .measured) else some (max d (withHeadroom pct m), .sourced)
  | some m, none => some (withHeadroom pct m, .measured)
  | none, some d => some (d, .sourced)
  | none, none => none

theorem headroomCovers (pct n : Nat) : n ≤ withHeadroom pct n := by
  unfold withHeadroom; omega

/-- Whatever the basis, a reservation is never below the measured peak. -/
theorem sizedCoversPeak (pct : Nat) (e : Evidence) (m n : Nat) (b : Basis) (hp : e.peak = some m)
    (hs : sized pct e = some (n, b)) : m ≤ n := by
  have hm := headroomCovers pct m
  unfold sized at hs
  rw [hp] at hs
  cases hd : e.declared with
  | none => simp [hd] at hs; omega
  | some d =>
    simp only [hd] at hs
    split at hs
    · simp at hs; omega
    · simp at hs; omega

/-- A measurement that has not settled never lowers what the owner declared. -/
theorem unsettledNeverShrinks (pct : Nat) (e : Evidence) (d n : Nat) (b : Basis) (hd : e.declared = some d)
    (hu : e.settled = false) (hs : sized pct e = some (n, b)) : d ≤ n := by
  unfold sized at hs
  rw [hd] at hs
  cases hp : e.peak with
  | none => simp [hp] at hs; omega
  | some m => simp [hp, hu] at hs; omega

theorem noEvidenceNoSize (pct : Nat) (settled : Bool) : sized pct ⟨none, none, settled⟩ = none := rfl

/-- A size is called measured only when a measurement set it. -/
theorem measuredNeedsPeak (pct : Nat) (e : Evidence) (n : Nat) (hs : sized pct e = some (n, .measured)) :
    ∃ m, e.peak = some m ∧ n = withHeadroom pct m := by
  unfold sized at hs
  cases hp : e.peak with
  | none => cases hd : e.declared <;> simp [hp, hd] at hs
  | some m =>
    cases hd : e.declared with
    | none => simp [hp, hd] at hs; exact ⟨m, rfl, hs.symm⟩
    | some d =>
      simp only [hp, hd] at hs
      split at hs
      · simp at hs; exact ⟨m, rfl, hs.symm⟩
      · simp at hs

/-! ## Resident transitions

An owner can lend out an unused commitment only when it has fenced its next wake
behind admission. The owner supplies both this guarantee and the current idle
measurement. The ledger must keep the current grant live through the wake check. -/

def idleTarget (pct current seen : Nat) (fenced : Bool) : Nat :=
  if fenced then min current (withHeadroom pct seen) else current

/-- Only the unseen part of the grant can be lent out. An owner above its grant
keeps the full grant and its excess remains in the host observation. -/
theorem idleTargetBounds (pct current seen : Nat) (fenced : Bool) :
    min current seen ≤ idleTarget pct current seen fenced ∧ idleTarget pct current seen fenced ≤ current := by
  have := headroomCovers pct seen
  unfold idleTarget
  split <;> omega

theorem reductionRequiresFence (pct current seen : Nat) (fenced : Bool)
    (shrank : idleTarget pct current seen fenced < current) :
    fenced = true ∧ idleTarget pct current seen fenced = withHeadroom pct seen := by
  cases fenced <;> simp [idleTarget] at * <;> omega

def burstDelta (current target : Nat) : Nat := target - current

def burstRequest (tier : Tier) (p : Pool) (current target : Nat) : Request :=
  ⟨tier, [[(p, burstDelta current target)]], true⟩

theorem sumLiveAppend (f : Lease → Nat) (left right : List Lease) (now : Nat) :
    sumLive f (left ++ right) now = sumLive f left now + sumLive f right now := by
  induction left with
  | nil => simp [sumLive]
  | cons l rest ih => simp only [List.cons_append, sumLive, ih, Nat.add_assoc]

/-- At a fixed observation, changing one live grant anywhere in the ledger can
raise occupancy by at most its positive increase. In particular this holds
when the old grant has only partly loaded or the reading exceeds that grant. -/
theorem resizeBound (left right : List Lease) (old next : Lease) (now used : Nat) (p : Pool)
    (ho : old.live now = true) (hn : next.live now = true) (hs : need next.seen p = need old.seen p) :
    occupied used (left ++ next :: right) now p ≤
      occupied used (left ++ old :: right) now p + burstDelta (need old.held p) (need next.held p) := by
  simp only [occupiedIsHeldPlusUnattributed, heldBy, attributed, sumLiveAppend, sumLive, ho, hn, if_true, hs,
    burstDelta]
  omega

/-- An idle reduction releases exactly the reservation difference at the same
observation. No observed use disappears in this transition. -/
theorem idleReturnsOnlyUnseen (left right : List Lease) (old next : Lease) (now used pct : Nat) (p : Pool)
    (fenced : Bool) (ho : old.live now = true) (hn : next.live now = true) (hs : need next.seen p = need old.seen p)
    (ht : need next.held p = idleTarget pct (need old.held p) (need old.seen p) fenced) :
    occupied used (left ++ next :: right) now p + (need old.held p - need next.held p) =
      occupied used (left ++ old :: right) now p := by
  have bounds := idleTargetBounds pct (need old.held p) (need old.seen p) fenced
  simp only [occupiedIsHeldPlusUnattributed, heldBy, attributed, sumLiveAppend, sumLive, ho, hn, if_true, hs]
  omega

/-- Normal no-reclaim admission for just the delta protects the whole resized
ledger, including all other live grants, observed use and the pool reserve. -/
theorem burstGrantKeepsReserve (pol : Policy) (h : Host) (left right : List Lease) (old next : Lease)
    (now : Nat) (p : Pool) (tier : Tier) (k : Nat) (reclaim : List String)
    (ho : old.live now = true) (hn : next.live now = true) (hs : need next.seen p = need old.seen p)
    (hv : decide' pol h (left ++ old :: right) now (burstRequest tier p (need old.held p) (need next.held p)) =
      .grant k reclaim) :
    reclaim = [] ∧ ∃ s used, h.find p = some s ∧ s.observed = some used ∧
      max used (heldBy (left ++ next :: right) now p) ≤ occupied used (left ++ next :: right) now p ∧
      s.reserve + occupied used (left ++ next :: right) now p ≤ s.total := by
  obtain ⟨he, d, hd, hf⟩ := noReclaimFitsFree pol h _ now _ k reclaim rfl hv
  have hmem := List.mem_of_getElem? hd
  simp only [burstRequest, List.mem_singleton] at hmem
  subst d
  obtain ⟨s, used, hfind, hobs, hbudget⟩ :=
    fitKeepsReserve h _ now _ p _ (by simp [pools]) hf
  simp only [need, if_true, Nat.add_zero] at hbudget
  have bound := resizeBound left right old next now used p ho hn hs
  have obs := occupiedAtLeastObserved used (left ++ next :: right) now p
  have held := occupiedAtLeastHeld used (left ++ next :: right) now p
  exact ⟨he, s, used, hfind, hobs, by omega, by omega⟩

/-! ## Usage: one record, read by people and by the scheduler

The host samples each pool on a fixed cadence. A sample separates the part of the use that gives way to deferred
work from everything else, so the forecast deferred work reads is of the demand it must stay out of the way of: not
of itself, and not of a model server that sits idle and would unload for it. A sample is one hour's firm use: its peak
for a held pool, its mean for a compressible one. The forecast for an hour of the week is the highest sample seen for
that hour; an hour with no history has no forecast. -/

structure Sample where
  time : Nat
  /-- Occupied, as admission counts it. -/
  used : Nat
  /-- The part that gives way to deferred work: held by deferred work itself, or returned by leases idle past
  their grace when batch work reclaims them. -/
  soft : Nat
  deriving Repr

def Sample.firm (s : Sample) : Nat := s.used - s.soft

def hoursPerWeek : Nat := 168

/-- The hour of the week an instant falls in. The week is fixed to the clock the samples use, so a learned weekly
pattern needs no timezone setting. -/
def slot (t : Nat) : Nat := (t / 3600) % hoursPerWeek

def slotPeak (samples : List Sample) (s : Nat) : Option Nat :=
  match samples with
  | [] => none
  | x :: rest =>
    if slot x.time = s then
      match slotPeak rest s with
      | some m => some (max x.firm m)
      | none => some x.firm
    else slotPeak rest s

theorem slotPeakCovers (samples : List Sample) (x : Sample) (hx : x ∈ samples) :
    ∃ m, slotPeak samples (slot x.time) = some m ∧ x.firm ≤ m := by
  induction samples with
  | nil => cases hx
  | cons y rest ih =>
    rcases List.mem_cons.mp hx with rfl | hrest
    · simp only [slotPeak, if_true]
      cases slotPeak rest (slot x.time) with
      | none => exact ⟨_, rfl, Nat.le_refl _⟩
      | some m => exact ⟨_, rfl, Nat.le_max_left ..⟩
    · obtain ⟨m, hm, hle⟩ := ih hrest
      simp only [slotPeak]
      split
      · simp only [hm]; exact ⟨_, rfl, Nat.le_trans hle (Nat.le_max_right ..)⟩
      · exact ⟨m, hm, hle⟩

theorem noHistoryNoForecast (s : Nat) : slotPeak [] s = none := rfl

/-- The hours of the week a run of `seconds` starting at `now` touches. A run of a week or longer touches them all. -/
def slotsOf (now seconds : Nat) : List Nat :=
  (List.range (min hoursPerWeek ((now % 3600 + seconds + 3599) / 3600))).map fun i => (slot now + i) % hoursPerWeek

/-- Expected firm use of one pool over a run: the highest slot peak it touches; unknown if any touched hour has no
history. -/
def expect (samples : List Sample) : List Nat → Option Nat
  | [] => some 0
  | s :: rest => do
    let a ← slotPeak samples s
    let b ← expect samples rest
    pure (max a b)

/-! ## Deferred work: submit once, start when there is room

Work that is heavy but not time-sensitive is queued with what it needs, how long it should take and, if it matters,
when it must be done. It starts when it is due, the host is not in planned downtime, the hours ahead are expected to
be quiet, and admission grants it. Near its deadline the forecast no longer holds it back. When a person chose the
moment, now or at a time, the forecast never holds it back: their choice replaces the wait for quiet and nothing else. -/

structure Job where
  tier : Tier
  demand : Demand
  /-- Expected run time. -/
  seconds : Nat
  notBefore : Nat
  deadline : Option Nat
  noReclaim : Bool
  /-- A person chose when it starts: now, or at its `notBefore`. It does not wait for a quiet spell. -/
  prompt : Bool
  deriving Repr

inductive Hold where
  | notDue
  | downtime
  /-- Other work is expected to need the room during the run. -/
  | busyAhead
  /-- Admission did not grant it now. -/
  | noRoom
  deriving DecidableEq, Repr

inductive Start where
  | run (reclaim : List String)
  | hold (why : Hold)
  deriving DecidableEq, Repr

/-- What the scheduler knows beyond the ledger. -/
structure Outlook where
  /-- Inside planned downtime. -/
  downtime : Bool
  /-- Expected firm use over the run, per pool the job names; a pool with no history is absent. -/
  expected : Pool → Option Nat
  /-- The configured quiet hours are open. Read only when history is missing. -/
  quietHours : Bool

/-- Starting any later would miss the deadline. -/
def urgent (j : Job) (now : Nat) : Bool :=
  match j.deadline with
  | some d => decide (d ≤ now + j.seconds)
  | none => false

/-- Whether the forecast leaves room for the whole run in one pool; unknown without a forecast or a sensed total. -/
def roomAhead (h : Host) (o : Outlook) (j : Job) (p : Pool) : Option Bool :=
  match h.find p, o.expected p with
  | some s, some e => some (decide (e + need j.demand p ≤ s.total - s.reserve))
  | _, _ => none

/-- Quiet for this job: every pool has room by forecast; where any forecast is missing, the configured hours decide. -/
def quiet (h : Host) (o : Outlook) (j : Job) : Bool :=
  if (pools j.demand).all (fun p => (roomAhead h o j p).isSome) then
    (pools j.demand).all fun p => roomAhead h o j p == some true
  else o.quietHours

def request (j : Job) : Request := ⟨j.tier, [j.demand], j.noReclaim⟩

def start (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o : Outlook) (j : Job) : Start :=
  if now < j.notBefore then .hold .notDue
  else if o.downtime then .hold .downtime
  else if !j.prompt && !urgent j now && !quiet h o j then .hold .busyAhead
  else
    match decide' pol h ledger now (request j) with
    | .grant _ reclaim => .run reclaim
    | _ => .hold .noRoom

/-- Nothing starts in planned downtime, however urgent. -/
theorem downtimeHolds (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o : Outlook) (j : Job)
    (hd : o.downtime = true) : ∀ reclaim, start pol h ledger now o j ≠ .run reclaim := by
  intro reclaim
  unfold start
  split
  · simp
  · simp

/-- A start is always an admission grant: deferred work has no second admission rule. -/
theorem runIsAdmitted (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o : Outlook) (j : Job)
    (reclaim : List String) (hs : start pol h ledger now o j = .run reclaim) :
    ∃ k, decide' pol h ledger now (request j) = .grant k reclaim := by
  unfold start at hs
  split at hs
  · cases hs
  · split at hs
    · cases hs
    · split at hs
      · cases hs
      · split at hs
        · rename_i k reclaim' hv
          cases hs
          exact ⟨k, hv⟩
        · cases hs

/-- A job that may not reclaim starts without displacing anyone. -/
theorem deferredNoReclaimDisplacesNobody (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o : Outlook)
    (j : Job) (reclaim : List String) (hn : j.noReclaim = true) (hs : start pol h ledger now o j = .run reclaim) :
    reclaim = [] := by
  obtain ⟨k, hv⟩ := runIsAdmitted pol h ledger now o j reclaim hs
  exact noReclaimDisplacesNobody pol h ledger now (request j) k reclaim hn hv

/-- Near its deadline a job no longer waits for a quiet forecast: only due time, downtime and admission decide. -/
theorem urgentIgnoresForecast (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o o' : Outlook) (j : Job)
    (hu : urgent j now = true) (hd : o.downtime = o'.downtime) :
    start pol h ledger now o j = start pol h ledger now o' j := by
  simp [start, hu, hd]

/-- When a person chose the moment, only due time, downtime and admission decide. With `runIsAdmitted`, choosing "now"
skips the wait for a quiet spell and never the check for room. -/
theorem promptIgnoresForecast (pol : Policy) (h : Host) (ledger : List Lease) (now : Nat) (o o' : Outlook) (j : Job)
    (hp : j.prompt = true) (hd : o.downtime = o'.downtime) :
    start pol h ledger now o j = start pol h ledger now o' j := by
  simp [start, hp, hd]

/-- Without history for a pool the job needs, the configured quiet hours decide; missing history is never "quiet". -/
theorem noHistoryUsesQuietHours (h : Host) (o : Outlook) (j : Job) (p : Pool) (hp : p ∈ pools j.demand)
    (hn : o.expected p = none) : quiet h o j = o.quietHours := by
  have hroom : roomAhead h o j p = none := by
    unfold roomAhead
    cases h.find p <;> simp [hn]
  have : (pools j.demand).all (fun p => (roomAhead h o j p).isSome) = false := by
    rw [List.all_eq_false]
    exact ⟨p, hp, by simp [hroom]⟩
  simp [quiet, this]

/-! ## Side by side: many queued jobs, one admission

Queued jobs run side by side whenever admission grants each of them; the queue adds no limit of its own. That alone
would let a stream of small jobs keep a large one waiting for ever, so a job that waits only for other queued work is
protected: another job may start in front of it only if it needs nothing the waiting job is short of, or should end
within the waiting job's patience. What the queue does not hold, it does not protect: a job kept out by a resident
service or a foreign process holds nobody back, because holding others back would not bring its room any closer. -/

/-- The pools a job is short of now and would have once queued work ends. Empty when it is short of nothing, or when
some pool would stay short even then. -/
def waitsFor (h : Host) (ledger : List Lease) (queued : Lease → Bool) (now : Nat) (d : Demand) : List Pool :=
  if fits h ledger now (heldBy (ledger.filter queued) now) d
  then (pools d).filter fun p => match headroom h ledger now p with
      | some room => !room.fits (need d p) 0
      | none => false
  else []

/-- Fairness cannot hold other jobs back for work that still would not fit once
the queued leases end. Every pool must cover the non-queue owners and reserve. -/
theorem waitRequiresRoom (h : Host) (ledger : List Lease) (queued : Lease → Bool) (now : Nat) (d : Demand)
    (hw : waitsFor h ledger queued now d ≠ []) (p : Pool) (hp : p ∈ pools d) :
    ∃ s used, h.find p = some s ∧ s.observed = some used ∧
      s.reserve + (used - attributed ledger now p) +
        heldBy (ledger.filter fun l => !queued l) now p + need d p ≤ s.total := by
  have partition : heldBy (ledger.filter queued) now p + heldBy (ledger.filter fun l => !queued l) now p =
      heldBy ledger now p := by
    clear hw
    unfold heldBy
    induction ledger with
    | nil => rfl
    | cons l rest ih =>
      cases hq : queued l <;> simp [hq, sumLive] <;> omega
  unfold waitsFor at hw
  split at hw
  · rename_i hf
    obtain ⟨s, used, hs, hobs, hbudget⟩ := fitKeepsReserve h ledger now d p _ hp hf
    rw [occupiedIsHeldPlusUnattributed] at hbudget
    exact ⟨s, used, hs, hobs, by omega⟩
  · contradiction

/-- A job that waits for queued work: since when, and for which pools. -/
structure Waiting where
  tier : Tier
  since : Nat
  short : List Pool
  deriving Repr

/-- Whether a job may start in front of a waiting one. -/
def mayPass (patience : Nat) (w : Waiting) (now : Nat) (j : Job) : Bool :=
  decide (w.tier.rank < j.tier.rank) || w.short.all (fun p => decide (need j.demand p = 0)) ||
    decide (now + j.seconds ≤ w.since + patience)

/-- Whatever starts in front of a waiting job, at its tier or below and in a pool it is short of, should end within its
patience. So passing delays it by no more than its patience. -/
theorem passEndsWithinPatience (patience : Nat) (w : Waiting) (now : Nat) (j : Job) (p : Pool)
    (hm : mayPass patience w now j = true) (ht : j.tier.rank ≤ w.tier.rank) (hp : p ∈ w.short)
    (hn : 0 < need j.demand p) : now + j.seconds ≤ w.since + patience := by
  simp only [mayPass, Bool.or_eq_true, decide_eq_true_eq, List.all_eq_true] at hm
  rcases hm with (h | h) | h
  · omega
  · have := h p hp; omega
  · exact h

/-- A job that needs nothing a waiting job is short of always passes: protection costs unrelated work nothing. -/
theorem unrelatedPasses (patience : Nat) (w : Waiting) (now : Nat) (j : Job)
    (h : ∀ p ∈ w.short, need j.demand p = 0) : mayPass patience w now j = true := by
  have : w.short.all (fun p => decide (need j.demand p = 0)) = true := by
    simp only [List.all_eq_true, decide_eq_true_eq]
    exact h
  simp [mayPass, this]

/-- With no queued work on the host a job waits for none: whatever keeps it out is not the queue's, and it protects
nothing. -/
theorem noQueuedWorkNoWait (h : Host) (ledger : List Lease) (now : Nat) (d : Demand) :
    waitsFor h ledger (fun _ => false) now d = [] := by
  have empty : ledger.filter (fun _ => false) = [] := by simp
  unfold waitsFor
  split
  · rename_i hall
    rw [List.filter_eq_nil_iff]
    intro p hp
    simp only [fits, List.all_eq_true] at hall
    have hr := hall p hp
    cases hf : headroom h ledger now p with
    | none => simp
    | some f =>
      simp [hf, empty, heldBy, sumLive] at hr
      simp [hr]
  · rfl

end Capacity
