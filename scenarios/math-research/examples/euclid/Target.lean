import Mathlib.Data.Nat.Prime.Infinite

def MathResearchTarget.Goal : Prop :=
  ∀ n : ℕ, ∃ p, n < p ∧ Nat.Prime p
