import Kernel

/-
The supervision ladder (`ladder.py`), proved once and checked on every window ranking. Class and need are the
kernel's (`Kernel.lean` `planClass`, `need`), imported through the Lean runner.

`steward_runtime/planning_verification/supervision.py` appends one window's jobs and the ranking the plan used to this
file. `certValid` re-derives each job's class and fit from its step's projected and expected-by days and its basis,
and checks that the ranking holds exactly the eligible jobs in the ladder's order; the kernel decides it. The theorems
below are what a checked ranking then guarantees.
-/
namespace SupervisionLadder

open PlanKernel (Basis Need planClass need)

/-! ## The ladder -/

/-- One job in a window: whether it moves anything and has stalled, the step it is ranked by (projected and expected-by
day numbers, basis grade), its action (the need it serves; none when it acts on no step directly), the class and fit the plan
claimed, its sized effect (unit 0 days or 1 dollars a month, amount over one denominator), the operator's weight (over
one denominator) and the rank of its id among the window's ids. -/
structure Job where
  id : String
  moves : Bool
  stalled : Bool
  projected : Option Nat
  needed : Option Nat
  basis : Basis
  action : Option Need
  cls : Nat
  fits : Bool
  effect : Option (Nat × Nat)
  weight : Nat
  idRank : Nat
  deriving DecidableEq, Repr

def eligible (j : Job) : Bool := j.moves && !j.stalled

/-- The claimed class and fit are the ones the step's days and basis give. -/
def rowValid (today : Nat) (j : Job) : Bool :=
  j.cls == planClass today j.projected j.needed && j.fits == (j.action == some (need j.projected j.needed j.basis))

/-- Class, then fit, then sized effect (largest first; unsized last), then expected-by (soonest; undated last), then
the operator's weight (highest first), then id. -/
def key (j : Job) : List Int :=
  [(j.cls : Int), if j.fits then 0 else 1] ++
    (match j.effect with
     | some (u, a) => [0, (u : Int), -(a : Int)]
     | none => [1, 0, 0]) ++
    (match j.needed with
     | some d => [0, (d : Int)]
     | none => [1, 0]) ++
    [-(j.weight : Int), (j.idRank : Int)]

def lexLe : List Int → List Int → Bool
  | [], _ => true
  | _ :: _, [] => false
  | a :: as, b :: bs => decide (a < b) || (a == b && lexLe as bs)

def before (a b : Job) : Bool := lexLe (key a) (key b)

/-- Every job is in ladder order against every job after it. -/
def sortedAll : List Job → Bool
  | [] => true
  | a :: rest => rest.all (before a) && sortedAll rest

/-- A window's ranking: every job's class and fit derived, and the ranking is the eligible jobs in ladder order. -/
def certValid (today : Nat) (jobs ranked : List Job) : Bool :=
  jobs.all (rowValid today) && ranked.isPerm (jobs.filter eligible) && sortedAll ranked

/-! ## What a checked ranking guarantees -/

theorem lexLeHead {a b : Int} {as bs : List Int} (h : lexLe (a :: as) (b :: bs) = true) : a ≤ b := by
  simp only [lexLe, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  omega

theorem beforeClass {a b : Job} (h : before a b = true) : a.cls ≤ b.cls := by
  unfold before key at h
  have := lexLeHead h
  omega

theorem rankedPerm {today : Nat} {jobs ranked : List Job} (h : certValid today jobs ranked = true) :
    ranked.Perm (jobs.filter eligible) := by
  simp only [certValid, Bool.and_eq_true] at h
  exact List.isPerm_iff.mp h.1.2

/-- The ranking is exactly the eligible jobs, each once. -/
theorem rankIsPermutationOfEligible {today : Nat} {jobs ranked : List Job} (h : certValid today jobs ranked = true) :
    ∀ j, j ∈ ranked ↔ (j ∈ jobs ∧ eligible j = true) := by
  intro j
  rw [(rankedPerm h).mem_iff, List.mem_filter]

/-- A stalled job, or one that moves nothing, is never ranked. -/
theorem stalledNeverRanked {today : Nat} {jobs ranked : List Job} (h : certValid today jobs ranked = true)
    (j : Job) (mem : j ∈ ranked) : j.stalled = false ∧ j.moves = true := by
  have := ((rankIsPermutationOfEligible h j).mp mem).2
  simp only [eligible, Bool.and_eq_true, Bool.not_eq_true'] at this
  exact ⟨this.2, this.1⟩

theorem sortedHead : ∀ {a : Job} {rest : List Job}, sortedAll (a :: rest) = true → ∀ b, b ∈ rest → before a b = true
  | _, _, h, b, mem => by
    simp only [sortedAll, Bool.and_eq_true, List.all_eq_true] at h
    exact h.1 b mem

theorem sortedAppend : ∀ (pre : List Job) {rest : List Job}, sortedAll (pre ++ rest) = true → sortedAll rest = true
  | [], _, h => h
  | _ :: pre, _, h => by
    simp only [List.cons_append, sortedAll, Bool.and_eq_true] at h
    exact sortedAppend pre h.2

/-- No job ranked after another has a smaller class: behind, then at risk, then the rest. -/
theorem classOrdered {today : Nat} {jobs ranked : List Job} (h : certValid today jobs ranked = true)
    (pre post : List Job) (a : Job) (split : ranked = pre ++ a :: post) : ∀ b, b ∈ post → a.cls ≤ b.cls := by
  simp only [certValid, Bool.and_eq_true] at h
  rw [split] at h
  intro b mem
  exact beforeClass (sortedHead (sortedAppend pre h.2) b mem)

/-- An eligible behind job is never passed over: it ranks ahead of every job that is not behind. -/
theorem behindNeverPassedOver {today : Nat} {jobs ranked : List Job} (h : certValid today jobs ranked = true)
    (b : Job) (hb : b ∈ jobs) (eb : eligible b = true) (behind : b.cls = 0)
    (pre post : List Job) (a : Job) (split : ranked = pre ++ a :: post) (notBehind : 0 < a.cls) : b ∈ pre := by
  have inRanked := (rankIsPermutationOfEligible h b).mpr ⟨hb, eb⟩
  rw [split, List.mem_append, List.mem_cons] at inRanked
  rcases inRanked with inPre | rfl | inPost
  · exact inPre
  · omega
  · have := classOrdered h pre post a split b inPost
    omega

end SupervisionLadder
