/-
The plan kernel's shared rules (tools/plan-kernel/README.md), proved once.

`plan_kernel.py` implements the same rules and its tests pin them. Checkers import this file
(`import Kernel`); `tools/lean-runner` compiles it from its source on every run. Dates are day numbers.
-/
namespace PlanKernel

/-! ## Quantities: unknowns propagate, currencies stay apart, stale is unknown -/

/-- A sum in which any unknown term makes the total unknown. -/
def total : List (Option Rat) → Option Rat
  | [] => some 0
  | x :: rest => do let a ← x; let b ← total rest; pure (a + b)

theorem unknownPropagates (xs : List (Option Rat)) (h : none ∈ xs) : total xs = none := by
  induction xs with
  | nil => cases h
  | cons x rest ih =>
    cases x with
    | none => simp [total]
    | some a =>
      have : none ∈ rest := by
        cases h with
        | tail _ t => exact t
      simp [total, ih this]

structure Money where
  currency : String
  amount : Option Rat

/-- Two amounts add only in the same currency; there is no conversion. -/
def Money.add (a b : Money) : Option Money :=
  if a.currency == b.currency then some ⟨a.currency, total [a.amount, b.amount]⟩ else none

theorem currenciesNeverAdd (a b : Money) (h : a.currency ≠ b.currency) : a.add b = none := by
  simp [Money.add, h]

inductive RState | known | unknown | stale
  deriving DecidableEq, Repr

/-- A missing value is unknown; one read before its recheck moment has passed is known, after it stale. -/
def state (hasValue : Bool) (recheckBy now : Nat) : RState :=
  if !hasValue then .unknown else if recheckBy < now then .stale else .known

theorem staleIsUnknown (recheckBy now : Nat) (h : recheckBy < now) : state true recheckBy now ≠ .known := by
  simp [state, h]

def distinct : List String → Bool
  | [] => true
  | x :: rest => !rest.contains x && distinct rest

/-- How a value is known, best first. -/
inductive Basis | measured | sourced | assumed | unknown
  deriving DecidableEq, Repr

/-- Measured or sourced: firm enough to act on. -/
def Basis.firm : Basis → Bool
  | .measured | .sourced => true
  | _ => false

/-! ## Days -/

/-- A value that is known, unknown, or known to lie past the horizon (`plan_kernel.BEYOND`): work that does not finish
within a century at its pace is a known fact, not an unknown. An `Option` reads as known or unknown. -/
inductive Estimate (α : Type) | unknown | beyond | known (a : α)
  deriving DecidableEq, Repr

instance {α : Type} : Coe (Option α) (Estimate α) := ⟨fun | some a => .known a | none => .unknown⟩

def Estimate.map {α β : Type} (f : α → β) : Estimate α → Estimate β
  | .unknown => .unknown
  | .beyond => .beyond
  | .known a => .known (f a)

structure DayRange where
  earliest : Nat
  expected : Nat
  latest : Nat
  deriving DecidableEq, Repr

def DayRange.valid (r : DayRange) : Bool := decide (r.earliest ≤ r.expected) && decide (r.expected ≤ r.latest)

/-- Whole days `hours` take at `perWeek` hours a week: ceil(hours × 7 / perWeek), the steward scheduler's agent-hour
duration; unknown unless the rate is positive. -/
def durationDays (hours perWeek : Rat) : Option Nat :=
  if 0 < perWeek then some (hours * 7 / perWeek).ceil.toNat else none

/-- A measured expectation: the measure has nothing left, or a positive rate (gain per 10 hours) was measured. -/
def measuredExpectation (rate remaining : Option Rat) : Bool :=
  match remaining, rate with
  | some m, some k => m == 0 || decide (0 < k)
  | some m, none => m == 0
  | none, _ => false

/-- Days to the expected finish: none when the measure has nothing left; floor(70 × remaining / (rate × perWeek)) at
a measured rate; otherwise the hours range's midpoint. -/
def expectedDays (low high perWeek : Rat) (rate remaining : Option Rat) : Nat :=
  match remaining, rate with
  | some m, some k => if m == 0 then 0 else if 0 < k then (70 * m / (k * perWeek)).floor.toNat
      else ((low + high) / 2 * 7 / perWeek).ceil.toNat
  | some m, none => if m == 0 then 0 else ((low + high) / 2 * 7 / perWeek).ceil.toNat
  | none, _ => ((low + high) / 2 * 7 / perWeek).ceil.toNat

/-- A century: a projection past it is `beyond`. -/
def horizonDays : Nat := 36525

/-- The projection of remaining work (`plan_kernel.project`): the hours range at the weekly rate, widened to hold a
measured expectation. Unknown hours or a rate that is unknown or not positive leave it unknown; a finish past the
horizon is `beyond`. -/
def project (low high perWeek : Option Rat) (today : Nat) (rate remaining : Option Rat) : Estimate DayRange :=
  match low, high, perWeek with
  | some l, some h, some w =>
    match durationDays l w, durationDays h w with
    | some a, some b =>
      let e := expectedDays l h w rate remaining
      if horizonDays < max b e then .beyond else .known ⟨today + min a e, today + e, today + max b e⟩
    | _, _ => .unknown
  | _, _, _ => .unknown

/-- Every projection within the horizon is a valid range that ends within it; `beyond` means it would not. -/
theorem projectValid (low high perWeek : Option Rat) (today : Nat) (rate remaining : Option Rat) (r : DayRange)
    (h : project low high perWeek today rate remaining = .known r) : r.valid = true ∧ r.latest ≤ today + horizonDays := by
  unfold project at h
  split at h
  · split at h
    · simp only at h
      split at h
      · cases h
      · cases h
        simp only [DayRange.valid, Bool.and_eq_true, decide_eq_true_eq]
        omega
    · cases h
  · cases h

/-! ## Behind, at risk, and the order of work -/

/-- Behind when the projected day falls after the needed-by day, or the projection is beyond the horizon; unknown
without a needed-by day or a projection. -/
def behind (projected : Estimate Nat) (needed : Option Nat) : Option Bool :=
  match projected, needed with
  | .known d, some n => some (decide (n < d))
  | .beyond, some _ => some true
  | _, _ => none

/-- A level is never called behind or on time without a needed-by day and a projection: a projected day after the
needed-by day, or a projection beyond the horizon, which is behind. -/
theorem behindNeedsBothDays (projected : Estimate Nat) (needed : Option Nat) (b : Bool)
    (h : behind projected needed = some b) :
    ∃ n, needed = some n ∧ ((projected = .beyond ∧ b = true) ∨ ∃ d, projected = .known d ∧ b = decide (n < d)) := by
  unfold behind at h
  split at h
  · rename_i d n
    exact ⟨n, rfl, .inr ⟨d, rfl, by cases h; rfl⟩⟩
  · rename_i n
    exact ⟨n, rfl, .inl ⟨rfl, by cases h; rfl⟩⟩
  · cases h

def riskDaysUnknown : Nat := 21
def riskDaysKnown : Nat := 7

/-- At risk: a needed-by day within 21 days of today while the projection is unknown, or a projected day within 7
days of the needed-by day. -/
def atRisk (today : Nat) (projected : Estimate Nat) (needed : Option Nat) : Bool :=
  match needed, projected with
  | some n, .unknown => decide (n ≤ today + riskDaysUnknown)
  | some n, .known d => decide (n ≤ d + riskDaysKnown)
  | _, _ => false

/-- 0 behind, 1 at risk, 2 the rest. -/
def planClass (today : Nat) (projected : Estimate Nat) (needed : Option Nat) : Nat :=
  if behind projected needed == some true then 0 else if atRisk today projected needed then 1 else 2

/-- Beyond the horizon is behind any needed-by day; without one it ranks as an unknown projection does. -/
theorem beyondClass (today : Nat) (needed : Option Nat) :
    planClass today .beyond needed = if needed.isSome then 0 else planClass today .unknown needed := by
  cases needed <;> rfl

/-- A day before no day: a row without a needed-by day sorts after one with. -/
def dayKey : Option Nat → List Nat
  | some n => [0, n]
  | none => [1, 0]

/-- Behind, then at risk, each by needed-by day, soonest first; then the rest by position, a needed-by day breaking a
tie, then the topic's place. -/
def planKey (today : Nat) (projected : Estimate Nat) (needed : Option Nat) (position topic : Nat) : List Nat :=
  planClass today projected needed :: (if planClass today projected needed < 2 then dayKey needed ++ [position, topic]
    else position :: dayKey needed ++ [topic])

theorem planKeyClass (today : Nat) (projected : Estimate Nat) (needed : Option Nat) (position topic : Nat) :
    ∃ rest, planKey today projected needed position topic = planClass today projected needed :: rest :=
  ⟨_, rfl⟩

def lexLe : List Nat → List Nat → Bool
  | [], _ => true
  | _ :: _, [] => false
  | a :: as, b :: bs => decide (a < b) || (a == b && lexLe as bs)

/-- A list in the order a key gives. -/
def sortedBy {α : Type} (key : α → List Nat) : List α → Bool
  | a :: b :: rest => lexLe (key a) (key b) && sortedBy key (b :: rest)
  | _ => true

theorem lexLeHead {a b : Nat} {as bs : List Nat} (h : lexLe (a :: as) (b :: bs) = true) : a ≤ b := by
  simp only [lexLe, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  omega

theorem sortedTail {α : Type} {key : α → List Nat} {r : α} :
    ∀ {rs : List α}, sortedBy key (r :: rs) = true → sortedBy key rs = true
  | [], _ => rfl
  | _ :: _, h => by
    simp only [sortedBy, Bool.and_eq_true] at h
    exact h.2

/-- In a list sorted by a key that starts with a class, no later row has a smaller class. -/
theorem sortedHead {α : Type} (key : α → List Nat) (cls : α → Nat) (hk : ∀ a, ∃ rest, key a = cls a :: rest) :
    ∀ (rs : List α) (r : α), sortedBy key (r :: rs) = true → ∀ x, x ∈ rs → cls r ≤ cls x
  | [], _, _, _, mem => by cases mem
  | y :: ys, r, h, x, mem => by
    simp only [sortedBy, Bool.and_eq_true] at h
    obtain ⟨rr, hr⟩ := hk r
    obtain ⟨ry, hy⟩ := hk y
    have first : cls r ≤ cls y := by
      have := h.1
      rw [hr, hy] at this
      exact lexLeHead this
    cases mem with
    | head => exact first
    | tail _ m => exact Nat.le_trans first (sortedHead key cls hk ys y h.2 x m)

/-! ## What a level needs next -/

inductive Need | measure | unblock | respond | push
  deriving DecidableEq, Repr

/-- Unknown projection or expected-by day: measure. Behind (a projection beyond the horizon is behind) or at risk on
a basis that is not firm: measure. Otherwise behind: unblock; at risk: respond; the rest: push. -/
def need (projected : Estimate Nat) (expectedBy : Option Nat) (b : Basis) : Need :=
  match projected, expectedBy with
  | .unknown, _ | _, none => .measure
  | p, some n =>
    let c := planClass 0 p (some n)
    if decide (c < 2) && !b.firm then .measure else if c == 0 then .unblock else if c == 1 then .respond else .push

/-- `need` is total: every projection, expected-by day and basis has exactly one of the four needs. -/
theorem needTotal (p : Estimate Nat) (e : Option Nat) (b : Basis) :
    need p e b = .measure ∨ need p e b = .unblock ∨ need p e b = .respond ∨ need p e b = .push := by
  cases h : need p e b <;> simp

theorem unknownNeedsMeasure (p : Estimate Nat) (e : Option Nat) (b : Basis) (h : p = .unknown ∨ e = none) :
    need p e b = .measure := by
  rcases h with h | h <;> subst h
  · rfl
  · cases p <;> rfl

/-- A behind or at-risk level on a guess is measured first, never acted on. -/
theorem guessNeverActs (p : Estimate Nat) (e : Option Nat) (b : Basis) (weak : b.firm = false) :
    need p e b ≠ .unblock ∧ need p e b ≠ .respond := by
  unfold need
  split
  · simp
  · simp
  · simp only [weak, Bool.not_false, Bool.and_true]
    split
    · simp
    · rename_i big
      generalize planClass _ _ _ = c at big ⊢
      have h0 : c ≠ 0 := by simp at big; omega
      have h1 : c ≠ 1 := by simp at big; omega
      simp [h0, h1]

/-- Work that does not finish within the horizon, against a needed-by day, is unblocked on a firm basis and measured
on a guess: never pushed as if on pace. -/
theorem beyondNeverPushed (n : Nat) (b : Basis) : need .beyond (some n) b ≠ .push := by
  cases b <;> simp [need, planClass, behind, Basis.firm]

end PlanKernel
