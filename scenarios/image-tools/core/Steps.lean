/-
The rules of a picture, stated once.

A picture is a photo nobody ever writes to, and a list of steps played over it. This file says what a step's result is
true for, what must be made again after a change, which model may make it, what may be spent, and what may be cleaned up.
The studio (in the browser) and the engine (on the server) both replay `vectors.json`, which Lean prints from these rules.
-/
namespace Steps

/-! ## Recipes: what a result is true for -/

/-- Something a step uses besides the picture so far: a stored picture or file, or what an earlier step gave. -/
inductive Src | blob (id : Nat) | step (i : Nat)
  deriving DecidableEq, Repr

structure Step where
  tool  : Nat            -- the tool and its version
  conf  : Nat            -- words, settings and area, as one digest
  maker : Nat            -- the model file that makes it; 0 when it is plain arithmetic
  uses  : List Src
  off   : Bool
  slow  : Bool           -- needs a model and a wait. Quick steps are simply played again
  made  : Option Nat     -- the recipe its kept result was made from
  deriving Repr

def look (prev : List Nat) : Src → List Nat
  | .blob n => [0, n]
  | .step i => [1, prev.getD i 0]

/-- The recipe after a step: everything that went into the picture so far. `H` is the content hash. -/
def recipe (H : List Nat → Nat) (base : Nat) (prev : List Nat) (s : Step) : Nat :=
  if s.off then base else H (s.tool :: s.conf :: s.maker :: base :: s.uses.flatMap (look prev))

def recipesFrom (H : List Nat → Nat) : Nat → List Nat → List Step → List Nat
  | _, _, [] => []
  | base, prev, s :: rest => let k := recipe H base prev s; k :: recipesFrom H k (prev ++ [k]) rest

def recipes (H : List Nat → Nat) (photo : Nat) (l : List Step) : List Nat := recipesFrom H photo [] l

inductive State | off | quick | waiting | good | old
  deriving DecidableEq, Repr

def stateOf (k : Nat) (s : Step) : State :=
  if s.off then .off else if !s.slow then .quick else
    match s.made with
    | none => .waiting
    | some m => if m = k then .good else .old

def states (H : List Nat → Nat) (photo : Nat) (l : List Step) : List State :=
  (recipes H photo l).zipWith stateOf l

theorem recipesFrom_length (H) (l : List Step) : ∀ base prev, (recipesFrom H base prev l).length = l.length := by
  induction l with
  | nil => intros; rfl
  | cons s r ih => intro b p; simp [recipesFrom, ih]

theorem recipesFrom_append (H) (a b : List Step) : ∀ base prev,
    (recipesFrom H base prev (a ++ b)).take a.length = recipesFrom H base prev a := by
  induction a with
  | nil => intros; simp [recipesFrom]
  | cons s r ih => intro base prev; simp [recipesFrom, ih]

/-- Changing, adding or removing a step never disturbs the steps before it. -/
theorem earlierStepsUntouched (H) (photo : Nat) (a b c : List Step) :
    (recipes H photo (a ++ b)).take a.length = (recipes H photo (a ++ c)).take a.length := by
  simp [recipes, recipesFrom_append]

/-- A step that is off changes nothing: the picture after it is the picture before it. -/
theorem offIsNothing (H) (base : Nat) (prev : List Nat) (s : Step) (h : s.off = true) :
    recipe H base prev s = base := by simp [recipe, h]

/-- A result is called good only if the very same tool, settings, model and picture made it.
`inj` is what a content hash promises. -/
theorem goodIsTrue (H) (inj : ∀ x y, H x = H y → x = y) (b b' : Nat) (p p' : List Nat) (s s' : Step)
    (on : s.off = false) (on' : s'.off = false) (made : s.made = some (recipe H b' p' s'))
    (good : stateOf (recipe H b p s) s = .good) :
    s.tool = s'.tool ∧ s.conf = s'.conf ∧ s.maker = s'.maker ∧ b = b' := by
  have e : recipe H b' p' s' = recipe H b p s := by
    unfold stateOf at good; simp [on, made] at good
    cases hs : s.slow <;> simp [hs] at good; exact good
  simp [recipe, on, on'] at e
  have := inj _ _ e; simp at this
  exact ⟨this.1.symm, this.2.1.symm, this.2.2.1.symm, this.2.2.2.1.symm⟩

/-- Putting a change back brings its result back. Nothing is made twice. -/
theorem changeBackIsFree (H) (photo : Nat) (l l' : List Step) (h : l' = l) :
    states H photo l' = states H photo l := by rw [h]

/-! ## Making again -/

def needs (st : State) : Bool := st == .waiting || st == .old

/-- The steps "make what is missing" would run, in order. -/
def todo (H : List Nat → Nat) (photo : Nat) (l : List Step) : List Bool := (states H photo l).map needs

def remake (H : List Nat → Nat) : Nat → List Nat → List Step → List Step
  | _, _, [] => []
  | base, prev, s :: rest =>
    let k := recipe H base prev s
    (if needs (stateOf k s) then { s with made := some k } else s) :: remake H k (prev ++ [k]) rest

theorem recipe_made (H) (b : Nat) (p : List Nat) (s : Step) (m) :
    recipe H b p { s with made := m } = recipe H b p s := rfl

theorem remakeSettles (H) (l : List Step) : ∀ base prev,
    ((recipesFrom H base prev (remake H base prev l)).zipWith stateOf (remake H base prev l)).all (fun x => !needs x) = true := by
  induction l with
  | nil => intros; rfl
  | cons s r ih =>
    intro b p
    by_cases h : needs (stateOf (recipe H b p s) s) = true
    · simp only [remake, h, if_true, recipesFrom, recipe_made, List.zipWith_cons_cons, List.all_cons, ih, Bool.and_true]
      simp only [stateOf]
      cases s.off <;> cases s.slow <;> simp [needs] <;> decide
    · have q := ih (recipe H b p s) (p ++ [recipe H b p s])
      simp only [Bool.not_eq_true] at h
      simp only [remake, h, recipesFrom, List.zipWith_cons_cons, List.all_cons, Bool.false_eq_true, if_false, q, Bool.not_false, Bool.and_self]

/-- Making what is missing leaves nothing missing and nothing old. -/
theorem makingFinishes (H) (photo : Nat) (l : List Step) :
    (todo H photo (remake H photo [] l)).all (!·) = true := by
  have t := remakeSettles H l photo []
  unfold todo states recipes
  rw [List.all_map]
  exact t

/-- A good result is never made again. -/
theorem goodIsKept (H) (b : Nat) (p : List Nat) (s : Step) (r : List Step)
    (h : stateOf (recipe H b p s) s = .good) : (remake H b p (s :: r)).head? = some s := by
  simp [remake, h, needs]

/-- Quick steps never wait and never cost. -/
theorem quickNeverWaits (k : Nat) (s : Step) (h : s.slow = false) : needs (stateOf k s) = false := by
  unfold stateOf; cases s.off <;> simp [h, needs] <;> decide

/-! ## Who makes it -/

structure Maker where
  id     : Nat
  can    : List Nat      -- the kinds of things it can take in (a pose, a taught dog, a photo's look ...)
  here   : Bool          -- its files are on a computer that may run it
  room   : Bool          -- it fits that computer's card
  online : Bool          -- the picture would leave the house
  cents  : Nat
  wins   : Nat           -- how often its result was the one kept, on this kind of step
  tries  : Nat
  deriving DecidableEq, Repr

/-- What the step brings, and what its owner allows. -/
structure Ask where
  brings  : List Nat
  priv    : Bool         -- something in it is marked private
  allowed : Bool         -- online makers may be used at all
  limit   : Nat          -- the most to spend without asking, in cents
  deriving Repr

inductive Why | ok | clash | tooBig | staysHome | notAllowed | askFirst | getIt
  deriving DecidableEq, Repr

/-- One answer for one maker: may it start now, and if not, the reason the person reads. -/
def may (a : Ask) (m : Maker) : Why :=
  if !a.brings.all (m.can.contains ·) then .clash
  else if m.online && a.priv then .staysHome
  else if m.online && !a.allowed then .notAllowed
  else if !m.room then .tooBig
  else if !m.here then .getIt
  else if a.limit < m.cents then .askFirst
  else .ok

/-- Evidence, smoothed so that one lucky pick is not a record: (wins + 1) / (tries + 2), compared without fractions. -/
def better (a b : Maker) : Bool := (b.wins + 1) * (a.tries + 2) < (a.wins + 1) * (b.tries + 2)

def bestOf : List Maker → Option Maker
  | [] => none
  | m :: r => match bestOf r with
    | none => some m
    | some b => if better b m then some b else some m

/-- Picked for you: the best record among those that may start now. -/
def choose (a : Ask) (l : List Maker) : Option Maker := bestOf (l.filter (fun m => may a m == .ok))

theorem bestOf_mem (l : List Maker) (m : Maker) (h : bestOf l = some m) : m ∈ l := by
  induction l generalizing m with
  | nil => simp [bestOf] at h
  | cons x r ih =>
    unfold bestOf at h
    cases hb : bestOf r with
    | none => simp [hb] at h; simp [h]
    | some b =>
      simp [hb] at h
      split at h
      · simp at h; subst h; exact List.mem_cons_of_mem _ (ih _ hb)
      · simp at h; simp [h]

theorem chosenMayStart (a : Ask) (l : List Maker) (m : Maker) (h : choose a l = some m) : may a m = .ok := by
  have := bestOf_mem _ _ h; simp at this; exact this.2

/-- A model that cannot use something you brought is never started. -/
theorem clashNeverStarts (a : Ask) (l : List Maker) (m : Maker) (h : choose a l = some m) :
    a.brings.all (m.can.contains ·) = true := by
  have := chosenMayStart a l m h; unfold may at this
  split at this <;> simp_all

/-- A private picture never leaves the house. -/
theorem privateStaysHome (a : Ask) (l : List Maker) (m : Maker) (h : choose a l = some m) (p : a.priv = true) :
    m.online = false := by
  have := chosenMayStart a l m h; unfold may at this
  cases ho : m.online
  · rfl
  · repeat' split at this
    all_goals simp_all

/-- Nothing is sent online unless that is switched on. -/
theorem onlineNeedsYes (a : Ask) (l : List Maker) (m : Maker) (h : choose a l = some m) (p : a.allowed = false) :
    m.online = false := by
  have := chosenMayStart a l m h; unfold may at this
  cases ho : m.online
  · rfl
  · repeat' split at this
    all_goals simp_all

/-- It never spends more than you said without asking. -/
theorem neverSpendsUnasked (a : Ask) (l : List Maker) (m : Maker) (h : choose a l = some m) : m.cents ≤ a.limit := by
  have := chosenMayStart a l m h; unfold may at this
  repeat' split at this
  all_goals simp_all

/-! ## Space -/

structure Result where
  id     : Nat
  size   : Nat
  picked : Bool          -- it is the one shown, in a picture that still exists
  kept   : Bool          -- someone said keep
  deriving DecidableEq, Repr

/-- Oldest first, drop spare results until enough is free. Photos are not results, so they are not in this list. -/
def sweep : Nat → List Result → List Result
  | _, [] => []
  | 0, l => l
  | n + 1, r :: rest => if r.picked || r.kept then r :: sweep (n + 1) rest else sweep (n + 1 - r.size) rest

theorem sweepKeeps (l : List Result) : ∀ n, ∀ r ∈ l, (r.picked || r.kept) = true → r ∈ sweep n l := by
  induction l with
  | nil => intro n r h; cases h
  | cons x rest ih =>
    intro n r h k
    cases n with
    | zero => simpa [sweep] using h
    | succ n =>
      simp only [sweep]
      cases List.mem_cons.mp h with
      | inl e => subst e; simp [k]
      | inr t =>
        split
        · exact List.mem_cons_of_mem _ (ih _ r t k)
        · exact ih _ r t k

/-- Tidying never invents a result. -/
theorem sweepOnlyRemoves (l : List Result) : ∀ n, ∀ r ∈ sweep n l, r ∈ l := by
  induction l with
  | nil => intro n r h; cases n <;> simp [sweep] at h
  | cons x rest ih =>
    intro n r h
    cases n with
    | zero => simpa [sweep] using h
    | succ n =>
      simp only [sweep] at h; split at h
      · cases List.mem_cons.mp h with
        | inl e => simp [e]
        | inr t => exact List.mem_cons_of_mem _ (ih _ r t)
      · exact List.mem_cons_of_mem _ (ih _ r h)

end Steps
