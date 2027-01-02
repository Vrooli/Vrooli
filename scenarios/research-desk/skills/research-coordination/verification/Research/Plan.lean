import Kernel

/-! Window plans (hours in hundredths, dates as day numbers): the rule's order, whole owner shares, and the proofs
that a plan fits its window, uses at most one workstream per owner and never passes over urgent work. -/
namespace ResearchModel

/-- One open workstream in a window plan: its projected day (or beyond the horizon) and needed-by day, its position in
its topic's MODEL order and the topic's position in the window, its remaining size and the hours it was given. -/
structure PlanRow where
  id : String
  projected : PlanKernel.Estimate Nat
  needed : Option Nat
  position : Nat
  topic : Nat
  remaining : Nat
  alloc : Nat
  deriving Repr

/-- 0 behind, 1 at risk, 2 the rest (`PlanKernel.planClass`). -/
def planClass (today : Nat) (r : PlanRow) : Nat := PlanKernel.planClass today r.projected r.needed

def urgent (today : Nat) (r : PlanRow) : Bool := decide (planClass today r < 2)

/-- The rule's order (`PlanKernel.planKey`): behind, then at risk, each by needed-by day, soonest first; then the rest
by MODEL position, a needed-by day breaking a tie in position. Rung and remaining size play no part. -/
def planKey (today : Nat) (r : PlanRow) : List Nat := PlanKernel.planKey today r.projected r.needed r.position r.topic

def ordered (today : Nat) (rows : List PlanRow) : Bool := PlanKernel.sortedBy (planKey today) rows

theorem keyClass (today : Nat) (r : PlanRow) : ∃ rest, planKey today r = planClass today r :: rest :=
  PlanKernel.planKeyClass today r.projected r.needed r.position r.topic

/-- In a plan in the rule's order, no later workstream has a smaller class. -/
theorem orderedHead (today : Nat) (rs : List PlanRow) (r : PlanRow) (h : ordered today (r :: rs) = true) :
    ∀ x, x ∈ rs → planClass today r ≤ planClass today x :=
  PlanKernel.sortedHead (planKey today) (planClass today) (keyClass today) rs r h

/-- Down the ranked list, while owners remain, a workstream with a positive allocation, min(remaining, share), is
chosen; every other workstream gets nothing this window. -/
def pick (share : Nat) : Nat → List Nat → List Nat
  | _, [] => []
  | k, r :: rs =>
    if 0 < k ∧ 0 < min r share then min r share :: pick share (k - 1) rs
    else 0 :: pick share k rs

/-- Whole owner shares: share = window / owners, at most `owners` workstreams chosen. -/
def allot (window owners : Nat) (remaining : List Nat) : List Nat :=
  pick (window / owners) owners remaining

def planValid (today window owners : Nat) (rows : List PlanRow) : Bool :=
  rows.map (·.alloc) == allot window owners (rows.map (·.remaining)) && ordered today rows &&
    decide ((rows.map (·.alloc)).sum ≤ window) && decide ((rows.filter (·.alloc != 0)).length ≤ owners)

theorem pickBounded (share : Nat) : ∀ (k : Nat) (rs : List Nat), (pick share k rs).sum ≤ k * share
  | _, [] => by simp [pick]
  | k, r :: rs => by
    unfold pick
    split
    · rename_i h
      have ih := pickBounded share (k - 1) rs
      obtain ⟨j, rfl⟩ : ∃ j, k = j + 1 := ⟨k - 1, by omega⟩
      have : min r share ≤ share := Nat.min_le_right r share
      simp only [List.sum_cons, Nat.succ_mul, Nat.add_sub_cancel] at ih ⊢
      omega
    · simpa using pickBounded share k rs

theorem pickCount (share : Nat) : ∀ (k : Nat) (rs : List Nat), ((pick share k rs).filter (· != 0)).length ≤ k
  | _, [] => by simp [pick]
  | k, r :: rs => by
    unfold pick
    split
    · rename_i h
      have ih := pickCount share (k - 1) rs
      simp only [List.filter_cons]
      split <;> simp <;> omega
    · simpa using pickCount share k rs

/-- A window plan never allocates more hours than the window has. -/
theorem planFitsWindow (window owners : Nat) (remaining : List Nat) : (allot window owners remaining).sum ≤ window :=
  Nat.le_trans (pickBounded _ owners remaining) (Nat.mul_div_le window owners)

/-- A window plan chooses at most one workstream per owner. -/
theorem planAtMostOwners (window owners : Nat) (remaining : List Nat) :
    ((allot window owners remaining).filter (· != 0)).length ≤ owners :=
  pickCount _ owners remaining

theorem pickZeroAll (share : Nat) : ∀ (xs : List Nat), ∀ v, v ∈ pick share 0 xs → v = 0
  | [], _, mem => by cases mem
  | _ :: xs, v, mem => by
    simp only [pick, Nat.lt_irrefl, false_and, if_false, List.mem_cons] at mem
    cases mem with
    | inl h => exact h
    | inr m => exact pickZeroAll share xs v m

theorem urgentFirst (today share : Nat) : ∀ (k : Nat) (rows : List PlanRow), ordered today rows = true →
    rows.map (·.alloc) = pick share k (rows.map (·.remaining)) →
    ∀ a, a ∈ rows → ∀ b, b ∈ rows → urgent today a = true → urgent today b = false →
    0 < min a.remaining share → b.alloc ≠ 0 → a.alloc ≠ 0
  | _, [], _, _, _, ha, _, _, _, _, _, _ => by cases ha
  | k, r :: rs, ord, alloc, a, ha, b, hb, ua, ub, fits, chosen => by
    have tail : ordered today rs = true := PlanKernel.sortedTail ord
    simp only [List.map_cons, pick] at alloc
    by_cases c : 0 < k ∧ 0 < min r.remaining share
    · rw [if_pos c] at alloc
      have hr := (List.cons.inj alloc).1
      have hrs := (List.cons.inj alloc).2
      cases ha with
      | head => rw [hr]; omega
      | tail _ ma =>
        cases hb with
        | head =>
          have := orderedHead today rs _ ord a ma
          simp only [urgent, decide_eq_true_eq, decide_eq_false_iff_not] at ua ub
          omega
        | tail _ mb => exact urgentFirst today share (k - 1) rs tail hrs a ma b mb ua ub fits chosen
    · rw [if_neg c] at alloc
      have hrs := (List.cons.inj alloc).2
      cases ha with
      | head =>
        cases hb with
        | head => rw [ua] at ub; cases ub
        | tail _ mb =>
          have k0 : k = 0 := by omega
          rw [k0] at hrs
          have := pickZeroAll share _ b.alloc (hrs ▸ List.mem_map.mpr ⟨b, mb, rfl⟩)
          exact absurd this chosen
      | tail _ ma =>
        cases hb with
        | head =>
          have := orderedHead today rs _ ord a ma
          simp only [urgent, decide_eq_true_eq, decide_eq_false_iff_not] at ua ub
          omega
        | tail _ mb => exact urgentFirst today share k rs tail hrs a ma b mb ua ub fits chosen

/-- A behind or at-risk workstream that could take a share is never passed over in favour of one that is neither:
when a workstream that is neither is chosen, every urgent workstream with a positive allocation is chosen too. -/
theorem urgentNeverPassedOver (today window owners : Nat) (rows : List PlanRow)
    (valid : planValid today window owners rows = true) (a b : PlanRow) (ha : a ∈ rows) (hb : b ∈ rows)
    (ua : urgent today a = true) (ub : urgent today b = false) (fits : 0 < min a.remaining (window / owners))
    (chosen : b.alloc ≠ 0) : a.alloc ≠ 0 := by
  simp only [planValid, Bool.and_eq_true, beq_iff_eq] at valid
  exact urgentFirst today (window / owners) owners rows valid.1.1.2 valid.1.1.1 a ha b hb ua ub fits chosen
end ResearchModel
