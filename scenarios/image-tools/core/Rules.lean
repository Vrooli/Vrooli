/-
What may go ahead, stated once.

A rule is a row: the facts it looks at, the values that make it hold, and what follows. One function reads every row and
answers with the most limiting one. This file says what that function promises whatever the rows are, so rows can be added,
moved or edited as data without anybody having to reason about the code again. `core/rules.mjs` is the plain version, and
`rules-vectors.json`, printed from here, is replayed in every implementation.
-/
namespace Rules

abbrev Facts := Nat → Option Nat      -- which value a fact has, if anybody supplied it

structure Rule where
  floor : Bool                        -- nobody can switch it off
  reads : List (Nat × List Nat)       -- a fact and the values that make this row hold
  level : Nat                         -- 0 goes ahead, 1 asks, 2 refuses
  deriving Repr

/-- A value nobody listed for a fact is no value at all. -/
def read (known : Nat → List Nat) (f : Facts) (k : Nat) : Option Nat := (f k).filter (known k).contains

def holdsOn (known : Nat → List Nat) (f : Facts) (c : Nat × List Nat) : Bool :=
  match read known f c.1 with | none => true | some v => c.2.contains v

def holds (known : Nat → List Nat) (f : Facts) (r : Rule) : Bool := r.reads.all (holdsOn known f)
def sure (known : Nat → List Nat) (f : Facts) (r : Rule) : Bool := holds known f r && r.reads.all fun c => (read known f c.1).isSome
def says (known : Nat → List Nat) (f : Facts) (r : Rule) : Nat := if holds known f r then r.level else 0

def level (known : Nat → List Nat) (rules : List Rule) (f : Facts) : Nat := rules.foldr (fun r n => max (says known f r) n) 0

/-- A result may be thrown away only when a refusing row is certain. -/
def discards (known : Nat → List Nat) (rules : List Rule) (f : Facts) : Bool := rules.any fun r => r.level == 2 && sure known f r

theorem level_ge (known f) : ∀ (rules : List Rule) r, r ∈ rules → says known f r ≤ level known rules f := by
  intro rules; induction rules with
  | nil => intro r h; cases h
  | cons a t ih =>
    intro r h; simp only [level, List.foldr]; cases h with
    | head => exact Nat.le_max_left _ _
    | tail _ h => exact Nat.le_trans (ih r h) (Nat.le_max_right _ _)

theorem level_le (known f n) : ∀ (rules : List Rule), (∀ r ∈ rules, says known f r ≤ n) → level known rules f ≤ n := by
  intro rules; induction rules with
  | nil => intro _; exact Nat.zero_le _
  | cons a t ih =>
    intro h; simp only [level, List.foldr]
    exact Nat.max_le.2 ⟨h a (List.mem_cons_self ..), ih fun r m => h r (List.mem_cons_of_mem _ m)⟩

/-- More rows never make anything freer. -/
theorem more_rules_never_loosen (known f) (a b : List Rule) (h : ∀ r ∈ a, r ∈ b) : level known a f ≤ level known b f :=
  level_le known f _ a fun r m => level_ge known f b r (h r m)

/-- The order of the rows means nothing. -/
theorem order_means_nothing (known f) (a b : List Rule) (h : ∀ r, r ∈ a ↔ r ∈ b) : level known a f = level known b f :=
  Nat.le_antisymm (more_rules_never_loosen known f a b fun r m => (h r).1 m) (more_rules_never_loosen known f b a fun r m => (h r).2 m)

/-- Leaving facts out never makes anything freer. -/
theorem missing_facts_never_loosen (known : Nat → List Nat) (rules : List Rule) (f g : Facts) (h : ∀ k, g k = f k ∨ g k = none) :
    level known rules f ≤ level known rules g := by
  apply level_le; intro r m
  refine Nat.le_trans ?_ (level_ge known g rules r m)
  unfold says
  by_cases hf : holds known f r = true
  · have hg : holds known g r = true := by
      simp only [holds, List.all_eq_true] at hf ⊢
      intro c hc; have := hf c hc
      cases h c.1 with
      | inl e => simpa [holdsOn, read, e] using this
      | inr e => simp [holdsOn, read, e]
    simp [hf, hg]
  · simp [hf]

/-- A misspelled value counts the same as none at all. -/
theorem misspelled_is_missing (known : Nat → List Nat) (f : Facts) (k v : Nat) (h : f k = some v) (bad : (known k).contains v = false) :
    read known f k = none := by
  simp only [read, h, Option.filter, bad]; rfl

/-- Whatever a floor does not read (settings, what the caller says) cannot change its answer, and no other row can lift it. -/
theorem floors_hold (known : Nat → List Nat) (rules : List Rule) (r : Rule) (f g : Facts) (m : r ∈ rules) (two : r.level = 2)
    (hit : holds known f r = true) (same : ∀ c ∈ r.reads, g c.1 = f c.1) : 2 ≤ level known rules g := by
  have hg : holds known g r = true := by
    simp only [holds, List.all_eq_true] at hit ⊢
    intro c hc; have := hit c hc; simpa [holdsOn, read, same c hc] using this
  have := level_ge known g rules r m
  simpa [says, hg, two] using this

/-- Nothing is thrown away because of a fact nobody supplied. -/
theorem no_discard_on_a_guess (known : Nat → List Nat) (rules : List Rule) (f : Facts) (h : discards known rules f = true) :
    ∃ r ∈ rules, r.level = 2 ∧ ∀ c ∈ r.reads, (read known f c.1).isSome = true := by
  simp only [discards, List.any_eq_true, Bool.and_eq_true, beq_iff_eq, sure, List.all_eq_true] at h
  obtain ⟨r, m, l, _, s⟩ := h; exact ⟨r, m, l, s⟩

/-! ## What a result is, from what went into it -/

/-- Values run from the freest, 0, to the most limiting, `worst`. A part that does not say counts as the worst. -/
def derive (worst : Nat) (parts : List (Option Nat)) : Nat := parts.foldr (fun p n => max (p.getD worst) n) 0

/-- A result is never freer than any one thing that went into it. -/
theorem never_freer_than_a_part (worst) : ∀ (parts : List (Option Nat)) p, p ∈ parts → p.getD worst ≤ derive worst parts := by
  intro parts; induction parts with
  | nil => intro p h; cases h
  | cons a t ih =>
    intro p h; simp only [derive, List.foldr]; cases h with
    | head => exact Nat.le_max_left _ _
    | tail _ h => exact Nat.le_trans (ih p h) (Nat.le_max_right _ _)

/-- Using more never makes a result freer. -/
theorem more_parts_never_loosen (worst p) (parts : List (Option Nat)) : derive worst parts ≤ derive worst (p :: parts) :=
  Nat.le_max_right _ _

/-- (What a result shows is the exception: it is looked at again, so `rules.mjs` takes only the checked result for those facts.)
Working it out in two goes gives the same answer, so a picture's facts can be kept with it and used as one part later. -/
theorem in_two_goes (worst) (a b : List (Option Nat)) : derive worst (a ++ b) = derive worst (some (derive worst a) :: b) := by
  induction a with
  | nil => simp [derive]
  | cons x t ih => simp only [derive, List.cons_append, List.foldr, Option.getD_some] at ih ⊢; rw [ih, Nat.max_assoc]

end Rules
