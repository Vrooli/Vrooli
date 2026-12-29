/-
Starter claims ledger for a mathematical film, in Lean 4 (core, no Mathlib).

Each theorem is a claim the film may state. Run `lean claims-example.lean` (or
`lake build` inside a project) before the film states the claim. A claim that
will not check stays an explicitly labelled intuition in the script, or is cut.

Verified: Lean 4.37.1, `lean claims-example.lean` exits 0.
Evidence: ~/.vrooli/evidence/video-lean-proof-2026-12-22/
-/

/-- An even integer plus itself is even: a doubled quantity has zero parity. -/
theorem even_plus_even (n : Nat) : (n + n) % 2 = 0 := by omega

/-- Twice any integer is even. -/
theorem double_is_even (n : Nat) : (2 * n) % 2 = 0 := by omega

/-- Consecutive integers always differ in parity. -/
theorem consecutive_parity (n : Nat) : (n + (n + 1)) % 2 = 1 := by omega

/-- Parity of a sum is the sum of the parities, reduced mod two. -/
theorem parity_of_sum (a b : Nat) : (a + b) % 2 = ((a % 2) + (b % 2)) % 2 := by omega
