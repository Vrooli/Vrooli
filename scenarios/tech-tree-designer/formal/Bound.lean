/-! A state has a signed allowance (the upper bound on remaining reward).
A release requirement can force a loss. Only states satisfying all pins
are allowed to stop, and those must allow at least the zero-cost stop.
This proof concerns all walks in the supplied graph. -/
namespace Bound

structure Vertex where
  mask : Nat
  allowance : Int
  stop : Bool
  deriving DecidableEq

abbrev Edge := Vertex × Vertex × Int

def terminal (v : Vertex) : Bool := !v.stop || decide (0 ≤ v.allowance)

def check (e : Edge) : Bool :=
  terminal e.2.1 && decide (e.2.2 + e.2.1.allowance ≤ e.1.allowance)

def follow (edges : List Edge) (v : Vertex) : List Edge → Option Int
  | [] => if v.stop then some 0 else none
  | e :: rest => if e ∈ edges ∧ e.1 = v then do
                    let s ← follow edges e.2.1 rest
                    pure (e.2.2 + s)
                 else none

theorem upper (edges : List Edge) (checked : edges.all check = true)
    (start : Vertex) (accept : terminal start = true) (path : List Edge) (score : Int)
    (ok : follow edges start path = some score) :
    score ≤ start.allowance := by
  induction path generalizing start score with
  | nil =>
    cases h : start.stop <;> simp [follow, terminal, h] at ok accept
    omega
  | cons e rest ih =>
    simp only [follow] at ok
    split at ok
    · rename_i step
      have law := List.all_eq_true.mp checked e step.1
      simp only [check, Bool.and_eq_true, decide_eq_true_eq, step.2] at law
      cases h : follow edges e.2.1 rest with
      | none => simp [h] at ok
      | some s =>
        have bound := ih e.2.1 law.1 s h
        simp [h] at ok
        omega
    · cases ok

theorem optimal (edges : List Edge) (checked : edges.all check = true)
    (start : Vertex) (accept : terminal start = true) (winner : List Edge)
    (attained : follow edges start winner = some start.allowance) :
    (follow edges start winner = some start.allowance) ∧
    ∀ (path : List Edge) (score : Int), follow edges start path = some score → score ≤ start.allowance :=
  ⟨attained, upper edges checked start accept⟩
end Bound
