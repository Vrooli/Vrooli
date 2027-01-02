/-! Reference tiers: a frozen tier never drops and has a local copy of every item. -/
namespace ResearchModel

/-- A frozen reference tier: its lane ("" when none), number and items, and the items with no local copy (extracted by
model.py: a `path` that is an existing file or folder). -/
structure TierRow where
  lane : String
  tier : Nat
  items : List String
  unacquired : List String := []
  deriving DecidableEq, Repr

/-- The same frozen tier: lane, number and items. Attaching a local copy to an item changes none of them. -/
def sameTier (t c : TierRow) : Bool := c.lane == t.lane && c.tier == t.tier && c.items == t.items

/-- Every tier frozen in the previous status is still frozen, with the same items. -/
def tiersKept (previous current : List TierRow) : Bool := previous.all (fun t => current.any (sameTier t))

/-- Every item of every frozen tier has a local copy a critic can cite by page or timestamp. -/
def tiersAcquired (tiers : List TierRow) : Bool := tiers.all (·.unacquired.isEmpty)

/-- A lane's bar: one more than its highest frozen tier, 0 when none is frozen. -/
def level (tiers : List TierRow) (lane : String) : Nat :=
  tiers.foldr (fun t m => if t.lane = lane then max (t.tier + 1) m else m) 0

theorem levelAtLeast (tiers : List TierRow) (t : TierRow) (mem : t ∈ tiers) (lane : String)
    (same : t.lane = lane) : t.tier + 1 ≤ level tiers lane := by
  induction tiers with
  | nil => cases mem
  | cons x rest ih =>
    cases mem with
    | head => simp [level, same]; omega
    | tail _ m =>
      have := ih m
      simp only [level, List.foldr_cons] at this ⊢
      split <;> omega

theorem levelAtMost (tiers : List TierRow) (lane : String) (bound : Nat)
    (h : ∀ t, t ∈ tiers → t.lane = lane → t.tier + 1 ≤ bound) : level tiers lane ≤ bound := by
  induction tiers with
  | nil => simp [level]
  | cons x rest ih =>
    have restOk := ih (fun t m l => h t (List.mem_cons_of_mem x m) l)
    simp only [level, List.foldr_cons] at restOk ⊢
    split
    · have := h x List.mem_cons_self (by assumption); omega
    · exact restOk

/-- The reference tier never drops: when every previously frozen tier is kept, no lane's bar falls. -/
theorem tierNeverDrops (previous current : List TierRow) (kept : tiersKept previous current = true)
    (lane : String) : level previous lane ≤ level current lane :=
  levelAtMost previous lane _ fun t mem same => by
    obtain ⟨c, cmem, h⟩ := List.any_eq_true.mp (List.all_eq_true.mp kept t mem)
    simp only [sameTier, Bool.and_eq_true, beq_iff_eq] at h
    have := levelAtLeast current c cmem lane (h.1.1.trans same)
    rw [h.1.2] at this
    exact this

end ResearchModel
