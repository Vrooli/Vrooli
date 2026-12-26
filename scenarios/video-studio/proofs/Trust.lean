-- Lean 4.37.1. Immutable revision IDs, provenance and selection are upstream assumptions.
namespace Video
inductive Lane where | application | sample | unresolved deriving DecidableEq
inductive Source where | operator | agent | importRecord deriving DecidableEq
structure Key where
  work : Nat
  cut : Nat
  packageId : Nat
  snapshot : Nat
  lane : Lane
  source : Source
  reviewer : Nat
  rubric : Nat
  dimension : Nat
  resourceRevision : Nat
  deriving DecidableEq
-- IDs stand for interned immutable records. Scores are tenths out of ten.
abbrev Score := Fin 101
abbrev Votes := Key → Option Score
inductive Edit where | keep | clear | rate (n : Score)
def applyEdit (v : Votes) (k : Key) (e : Edit) : Votes :=
  match e with
  | .keep => v
  | .clear => fun q => if q = k then none else v q
  | .rate n => fun q => if q = k then some n else v q
theorem replay (v : Votes) (k : Key) (e : Edit) :
    applyEdit (applyEdit v k e) k e = applyEdit v k e := by
  funext q
  cases e <;> by_cases h : q = k <;> simp [applyEdit,h]
theorem isolated (v : Votes) (q k : Key) (e : Edit) (h : q ≠ k) :
    applyEdit v k e q = v q := by cases e <;> simp [applyEdit,h]
theorem comment (v : Votes) (k : Key) : applyEdit v k .keep = v := rfl
structure Evidence where
  confirmedUse : Bool
  authenticated : Bool
  selected : Bool
  blocked : Bool
def observed (v : Votes) (k : Key) (a : Evidence) : Option Score :=
  if k.source = .operator ∧ k.lane = .application ∧
     a.confirmedUse ∧ a.authenticated ∧ a.selected then v k else none
def supports (v : Votes) (k : Key) (a : Evidence) : Prop :=
  a.blocked = false ∧ ∃ n, observed v k a = some n ∧ 95 ≤ n.val
theorem excluded (v : Votes) (k : Key) (a : Evidence)
    (bad : k.source ≠ .operator ∨ k.lane ≠ .application ∨
      a.confirmedUse = false ∨ a.authenticated = false ∨ a.selected = false) :
    observed v k a = none := by
  rcases bad with h|h|h|h|h <;> simp [observed,h]
theorem cleared (v : Votes) (k : Key) (a : Evidence) :
    observed (applyEdit v k .clear) k a = none := by simp [observed,applyEdit]
theorem blocked (v : Votes) (k : Key) (a : Evidence) (h : a.blocked = true) :
    ¬ supports v k a := by simp [supports,h]
-- For one predeclared comparison, each canonical work maps to one pair.
structure Arm where
  cohort : Nat
  treatment : Nat
  score : Option Score
def delta (x y : Arm) : Option Int := do
  if x.cohort ≠ y.cohort ∨ x.treatment = y.treatment then none
  else
    let u ← x.score
    let v ← y.score
    return (Int.ofNat v.val - Int.ofNat u.val)
theorem confounded (x y : Arm) (h : x.cohort ≠ y.cohort) :
    delta x y = none := by simp [delta,h]
theorem incomplete (x y : Arm) (h : x.score = none ∨ y.score = none) :
    delta x y = none := by
  unfold delta
  split
  · rfl
  · rcases h with h|h
    · simp [h]
    · rw [h]; cases x.score <;> rfl
abbrev Pairs := Nat → Option Int
def replicated (p : Pairs) : Prop :=
  ∃ a b i j, a ≠ b ∧ p a = some i ∧ p b = some j ∧ i > 0 ∧ j > 0
theorem oneWork (p : Pairs) (w : Nat) (only : ∀ x, x ≠ w → p x = none) :
    ¬ replicated p := by
  rintro ⟨a,b,i,j,ne,u,v,_,_⟩
  by_cases h : a = w
  · rw [only b (by omega)] at v
    contradiction
  · rw [only a h] at u
    contradiction
example : delta ⟨1,0,some 91⟩ ⟨1,1,some 86⟩ = some (-5) := by decide
example : delta ⟨1,0,some 91⟩ ⟨2,1,some 99⟩ = none := by decide
example : delta ⟨1,0,some 91⟩ ⟨1,1,some 95⟩ = some 4 := by decide
end Video

namespace Video
-- Duplicate request IDs are discarded before the projection. In particular a
-- delayed retry of a rating must not undo a more recent withdrawal.
structure Projection where
  seen : Nat → Bool
  votes : Votes
def submit (p : Projection) (id : Nat) (k : Key) (e : Edit) : Projection :=
  if p.seen id then p else
    ⟨fun i => if i = id then true else p.seen i, applyEdit p.votes k e⟩
theorem lateRetry (p : Projection) (id next : Nat) (k q : Key) (e f : Edit) :
    let p' := submit (submit p id k e) next q f
    submit p' id k e = p' := by
  have recorded : (submit p id k e).seen id = true := by
    unfold submit
    split <;> simp_all
  intro p'
  have retained : p'.seen id = true := by
    unfold p'
    rw [submit]
    split <;> simp_all
  simp [submit, retained]

theorem reversed (x y : Arm) :
    delta y x = (delta x y).map (fun n => -n) := by
  by_cases hc : x.cohort = y.cohort
  · by_cases ht : x.treatment = y.treatment
    · simp [delta, ht]
    · cases hx : x.score <;> cases hy : y.score <;>
        simp [delta, hc, ht, Ne.symm ht, hx, hy, Int.neg_sub]
  · simp [delta, hc, Ne.symm hc]
end Video

namespace Dashboard
-- Each entry is already scoped to one target and one aspect, newest first.
-- Comments omit a value. An explicit withdrawal requires the separate Edit
-- projection above and must never be encoded as a comment.
def latest : List (Option Video.Score) → Option Video.Score
  | [] => none
  | none :: xs => latest xs
  | some n :: _ => some n

theorem comments (xs : List (Option Video.Score)) (n : Nat) :
    latest (List.replicate n none ++ xs) = latest xs := by
  induction n with
  | zero => rfl
  | succ n ih => rw [List.replicate_succ]; exact ih

theorem newest (xs : List (Option Video.Score)) (s : Video.Score) :
    latest (some s :: xs) = some s := rfl

-- A true-peak warning requires a complete reading. Units are tenths.
def peakFlag (loudness peak : Option Int) : Bool :=
  match loudness, peak with
  | some _, some p => decide (0 ≤ p)
  | _, _ => false

theorem warning (l p : Option Int) :
    peakFlag l p = true ↔ l.isSome ∧ ∃ n, p = some n ∧ 0 ≤ n := by
  cases l <;> cases p <;> simp [peakFlag]

-- Execute with lean --run. Emit JSON Lines for the actual UI functions.
def points (n : Nat) : Option Video.Score :=
  if h : 1 ≤ n ∧ n ≤ 10 then some ⟨10*n, by omega⟩ else none

def display (s : Option Video.Score) : String :=
  match s with
  | none => "null"
  | some n => toString (n.val / 10)

def reading (n : Option Int) : String := (n.map toString).getD "null"
end Dashboard

open Dashboard in
def main (args : List String) : IO Unit := do
  for a in [:12] do
    for b in [:12] do
      let result := latest [points a, none, points b]
      IO.println s!"[\"latest\",{a},{b},{display result}]"
  for arg in args do
    let [a,b] := arg.splitOn "," | throw (IO.userError "Expected LUFS,dBTP in tenths")
    let l := a.toInt?
    let p := b.toInt?
    IO.println s!"[\"peakFlag\",{reading l},{reading p},{peakFlag l p}]"
  for l in [none, some (-145), some 0] do
    for p in [none, some (-12), some (-1), some 0, some 1, some 20] do
      IO.println s!"[\"peakFlag\",{reading l},{reading p},{peakFlag l p}]"
