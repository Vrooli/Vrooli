import Kernel

/-!
Atlas planning rules. Reused with the companion Learning Systems fixture from the Compass design.
No live discovery, grant, payment, or implementation truth enters this module.
-/
namespace Compass

/-! A choice is a predicate over *canonical* market ids. A shared pool
can be reached from several apps, capabilities or paths. We combine predicates
before summing. Use one currency, interval and evidence snapshot per ledger. -/
abbrev Scope := String → Bool
def either (a b : Scope) : Scope := fun id => a id || b id
def both (a b : Scope) : Scope := fun id => a id && b id

def units (amount : String → Nat) (s : Scope) : List String → Nat
  | [] => 0
  | x :: xs => (if s x then amount x else 0) + units amount s xs

/-- A known subtotal exists only for distinct ids, complete readings and
valid bounds in the selected markets. Zero is a legitimate observed value. -/
def paid (budget : String → Nat) (posted : String → Option Nat) (s : Scope) (ids : List String) :
    Option Nat :=
  if PlanKernel.distinct ids && (ids.filter s).all (fun x =>
      (posted x).isSome && decide ((posted x).getD 0 ≤ budget x))
  then some (units (fun x => (posted x).getD 0) s ids) else none

private theorem bounded (amount budget : String → Nat) (s : Scope) (ids : List String)
    (fits : ∀ x ∈ ids.filter s, amount x ≤ budget x) :
    units amount s ids ≤ units budget s ids := by
  induction ids with
  | nil => exact Nat.le_refl 0
  | cons x xs ih =>
    apply Nat.add_le_add
    · cases h : s x with
      | false => simp
      | true => simpa only [h, if_true] using fits x (List.mem_filter.mpr ⟨.head _, h⟩)
    · apply ih
      intro y member
      obtain ⟨mem, includeY⟩ := List.mem_filter.mp member
      exact fits y (List.mem_filter.mpr ⟨.tail x mem, includeY⟩)

theorem paidWithinScope (budget : String → Nat) (posted : String → Option Nat) (s : Scope)
    (ids : List String) (n : Nat) (ok : paid budget posted s ids = some n) :
    n ≤ units budget s ids := by
  unfold paid at ok
  split at ok
  · rename_i gate
    cases ok
    simp only [Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at gate
    exact bounded _ _ _ _ fun x mem => (gate.2 x mem).2
  · cases ok

theorem missingSelected (budget : String → Nat) (posted : String → Option Nat) (s : Scope)
    (ids : List String) (x : String) (member : x ∈ ids) (selected : s x = true)
    (absent : posted x = none) : paid budget posted s ids = none := by
  unfold paid
  split
  · rename_i gate
    simp only [Bool.and_eq_true, List.all_eq_true] at gate
    have h := (gate.2 x (List.mem_filter.mpr ⟨member, selected⟩)).1
    simp [absent] at h
  · rfl

theorem scopeOverlap (amount : String → Nat) (a b : Scope) (ids : List String) :
    units amount (either a b) ids + units amount (both a b) ids =
      units amount a ids + units amount b ids := by
  induction ids with
  | nil => rfl
  | cons x xs ih =>
    simp only [units]
    have head : (if either a b x then amount x else 0) + (if both a b x then amount x else 0) =
        (if a x then amount x else 0) + (if b x then amount x else 0) := by
      cases hx : a x <;> cases hy : b x <;> simp [both, either, hx, hy]
    omega

theorem scopeIdempotent (amount : String → Nat) (a : Scope) (ids : List String) :
    units amount (either a a) ids = units amount a ids := by
  rw [show either a a = a from funext fun x => by simp [either]]

/-! Each entry is a required finish time in the same units. An empty list
permits a zero start. An unresolved dependency blocks even if every other date is known. -/
def ready : List (Option Nat) → Option Nat
  | [] => some 0
  | d :: ds => do
    let t ← d
    let rest ← ready ds
    pure (max t rest)

theorem prerequisiteGate (deps : List (Option Nat)) (start : Nat) (ok : ready deps = some start)
    (dependency : Option Nat) (member : dependency ∈ deps) :
    ∃ finish, dependency = some finish ∧ finish ≤ start := by
  induction deps generalizing start with
  | nil => cases member
  | cons x xs ih =>
    cases x with
    | none => simp [ready] at ok
    | some x =>
      cases tail : ready xs with
      | none => simp [ready, tail] at ok
      | some d =>
        simp [ready, tail] at ok
        cases member with
        | head => exact ⟨x, rfl, by omega⟩
        | tail _ m =>
          obtain ⟨t, same, le⟩ := ih d tail m
          exact ⟨t, same, by omega⟩

theorem unresolvedBlocks (deps : List (Option Nat)) (bad : none ∈ deps) :
    ready deps = none := by
  cases h : ready deps with
  | none => rfl
  | some start =>
    obtain ⟨_, impossible, _⟩ := prerequisiteGate deps start h none bad
    cases impossible

/-- Schedule certificate. Every job has positive length, and its prerequisite ids
must resolve within the same schedule. Partial graphs require explicit blockers. -/
structure Job where
  id : String
  requires : List String
  start : Nat
  duration : Nat
  deriving DecidableEq

def finish (j : Job) : Nat := j.start + j.duration
def valid (jobs : List Job) : Bool :=
  PlanKernel.distinct (jobs.map Job.id) && jobs.all fun j =>
    decide (0 < j.duration) && j.requires.all fun k =>
      jobs.any fun p => decide (p.id = k ∧ finish p ≤ j.start)

theorem directGate (jobs : List Job) (ok : valid jobs = true) (j : Job) (member : j ∈ jobs)
    (k : String) (needs : k ∈ j.requires) :
    ∃ p ∈ jobs, p.id = k ∧ finish p ≤ j.start ∧ finish p < finish j := by
  simp only [valid, Bool.and_eq_true, List.all_eq_true, List.any_eq_true, decide_eq_true_eq] at ok
  obtain ⟨pos, good⟩ := ok.2 j member
  obtain ⟨p, atP, id, h⟩ := good k needs
  exact ⟨p, atP, id, h, by unfold finish; unfold finish at h; omega⟩

/-- Any dependency ladder, including paths through a shared intermediate. -/
inductive Path (jobs : List Job) : String → String → Prop
  | edge (j : Job) (m : j ∈ jobs) (k : String) (link : k ∈ j.requires) : Path jobs k j.id
  | join {a b c : String} : Path jobs a b → Path jobs b c → Path jobs a c

def atDay (jobs : List Job) (id : String) : Nat :=
  ((jobs.find? fun j => j.id == id).map finish).getD 0

private theorem indexed (jobs : List Job) (ok : PlanKernel.distinct (jobs.map Job.id) = true)
    (j : Job) (member : j ∈ jobs) : atDay jobs j.id = finish j := by
  induction jobs with
  | nil => cases member
  | cons x xs ih =>
    simp [PlanKernel.distinct] at ok
    cases member with
    | head => simp [atDay]
    | tail _ m =>
      have diff : x.id ≠ j.id := by
        intro eq
        exact ok.1 j m eq.symm
      simpa [atDay, diff] using ih ok.2 m

theorem pathOrder (jobs : List Job) (ok : valid jobs = true)
    (a b : String) (path : Path jobs a b) : atDay jobs a < atDay jobs b := by
  have unique := (Bool.and_eq_true _ _ |>.mp ok).1
  induction path with
  | edge j m k link =>
    obtain ⟨p, atP, id, _, earlier⟩ := directGate jobs ok j m k link
    rw [← id, indexed jobs unique _ atP, indexed jobs unique _ m]
    exact earlier
  | join _ _ left right => exact Nat.lt_trans left right

theorem cycleBlocked (jobs : List Job) (a : String) (loop : Path jobs a a) : valid jobs ≠ true := by
  intro ok
  exact Nat.lt_irrefl _ (pathOrder jobs ok a a loop)

/-! A single market in a single week. Inputs are assumed contributions in
cents for available apps. Only improvement over the best existing offer counts.
The same fold works for reach, capacity or other substitutes on a shared pool. -/
def gains (best : Nat) : List Nat → Nat
  | [] => 0
  | rate :: rest => (max best rate - best) + gains (max best rate) rest

def peak (best : Nat) : List Nat → Nat
  | [] => best
  | rate :: rest => peak (max best rate) rest

theorem forecastConserves (best : Nat) (rates : List Nat) :
    best + gains best rates = peak best rates := by
  induction rates generalizing best with
  | nil => rfl
  | cons x xs ih =>
    simp only [gains, peak, ← ih (max best x)]
    omega

theorem forecastBound (cap best : Nat) (rates : List Nat) (base : best ≤ cap)
    (fits : ∀ r ∈ rates, r ≤ cap) : best + gains best rates ≤ cap := by
  rw [forecastConserves]
  induction rates generalizing best with
  | nil => exact base
  | cons x xs ih =>
    apply ih
    · exact Nat.max_le.mpr ⟨base, fits _ (.head _)⟩
    · exact fun y h => fits _ (.tail x h)

theorem forecastIdempotent (best rate : Nat) (rest : List Nat) :
    gains best (rate :: rate :: rest) = gains best (rate :: rest) := by
  simp only [gains]
  rw [show max (max best rate) rate = max best rate by omega]
  simp

/-- One list per market-week. The scenario supplies whole cents.
Use a signed score so expensive routes cannot floor their loss at zero. -/
def net (offers : List (List Nat)) (costUSD : Nat) : Int :=
  (((offers.map (gains 0)).sum : Nat) : Int) - 100 * (costUSD : Int)

theorem netAfterCost (offers : List (List Nat)) (costUSD : Nat) :
    net offers costUSD + 100 * (costUSD : Int) = ((offers.map (gains 0)).sum : Int) := by
  unfold net
  omega

/-! The proposed provider's two cases model any operation requiring evidence.
For Seat handoff the evidence is a receipt for A's revocation. A single
happy run says nothing about behavior when A's receipt is lost. -/
inductive Result | passed | held | counterexample deriving DecidableEq, Repr
def simulate (guard missing : Bool) : Result :=
  if missing then if guard then .held else .counterexample else .passed

structure Revision where
  world : String
  worldRevision : Nat
  app : String
  draftRevision : Nat
  contractRevision : Nat
  deriving DecidableEq

structure Run where
  subject : Revision
  recheckBy : Nat
  normal : Result
  lost : Result

def rehearse (subject : Revision) (recheckBy : Nat) (guard : Bool) : Run :=
  ⟨subject, recheckBy, simulate guard false, simulate guard true⟩

inductive Status | proposed | stale | incomplete | rejected | validatedMock deriving DecidableEq, Repr
def classify (current : Revision) (today : Nat) : Option Run → Status
  | none => .proposed
  | some r =>
    if current ≠ r.subject ∨ PlanKernel.state true r.recheckBy today ≠ .known then .stale
    else if r.normal = .counterexample ∨ r.lost = .counterexample then .rejected
    else if r.normal = .passed ∧ r.lost = .held then .validatedMock
    else .incomplete

theorem validationSound (current : Revision) (today : Nat) (evidence : Option Run)
    (ok : classify current today evidence = .validatedMock) :
    ∃ r, evidence = some r ∧ current = r.subject ∧ today ≤ r.recheckBy ∧
      r.normal = .passed ∧ r.lost = .held := by
  cases evidence with
  | none => cases ok
  | some r =>
    refine ⟨r, rfl, ?_⟩
    simp only [classify] at ok
    split at ok
    · cases ok
    · rename_i fresh
      have revision : current = r.subject := by
        apply Classical.byContradiction
        intro bad
        exact fresh (.inl bad)
      have timely : today ≤ r.recheckBy := by
        apply Classical.byContradiction
        intro bad
        exact fresh (.inr (PlanKernel.staleIsUnknown _ _ (by omega)))
      split at ok
      · cases ok
      · split at ok
        · exact ⟨revision, timely, by assumption⟩
        · cases ok

theorem staleCannotPass (current : Revision) (today : Nat) (r : Run)
    (old : current ≠ r.subject ∨ r.recheckBy < today) :
    classify current today (some r) = .stale := by
  have reason : current ≠ r.subject ∨ PlanKernel.state true r.recheckBy today ≠ .known :=
    old.imp id (PlanKernel.staleIsUnknown _ _)
  simp [classify, reason]

theorem validationNeedsGuard (current : Revision) (today due : Nat) (guard : Bool)
    (ok : classify current today (some (rehearse current due guard)) = .validatedMock) :
    guard = true := by
  obtain ⟨r, eq, _, _, _, lost⟩ := validationSound _ _ _ ok
  cases eq
  cases guard <;> simp [rehearse, simulate] at lost ⊢

end Compass

namespace Compass

/-- Check the single-crew lane, including the end of the horizon. -/
def serial (horizon : Nat) (t : Nat) : List Job → Bool
  | [] => true
  | j :: rest => decide (j.start = t ∧ finish j ≤ horizon) && serial horizon (finish j) rest

theorem withinHorizon (horizon t : Nat) (jobs : List Job) (ok : serial horizon t jobs = true)
    (j : Job) (member : j ∈ jobs) : t ≤ j.start ∧ finish j ≤ horizon := by
  induction jobs generalizing t with
  | nil => cases member
  | cons x xs ih =>
    simp only [serial, Bool.and_eq_true, decide_eq_true_eq] at ok
    cases member with
    | head => omega
    | tail _ m =>
      have later := ih _ ok.2 m
      have span : x.start ≤ finish x := Nat.le_add_right _ _
      omega

end Compass
