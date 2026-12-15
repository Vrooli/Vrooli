import Kernel
import Generated
import Readings
import Climb
import Shapes
import Pace
import Items
import Operator
import Closure

/-! One workstream's verdicts: its bar, finish state, rung and move, re-derived from its summarised facts. -/
namespace ResearchModel

/-- The move rule's facts: recent failures, debt interest over hours, (value, limit) pairs and flat attempts. -/
structure Rungs where
  failures : List Nat := []
  failMax : Nat := DefaultRule.failMax
  interest : Option Rat := none
  hours : Option Rat := none
  share : Rat := DefaultRule.interestShare
  limits : List (Rat × Rat) := []
  ratio : Rat := DefaultRule.costRatio
  flat : List Bool := []
  flatTries : Nat := DefaultRule.flatTries
  selfBlocked : Bool := false
  deriving Repr

/-- The frozen summary of one workstream. It has no operator-pending field: no rule reads one. Each W2 module adds
its facts as one field, marked below. -/
structure WsRow where
  id : String
  shape : Shape
  decided : Decided
  staleDays : Nat
  readings : List ReadingRow
  isCritic : Bool := false
  calib : Calib := {}
  works : List Work := []
  target : Rat := barDefault
  tier : Option Nat := none        -- Climb (L6): the lane's current frozen tier
  targetTier : Option Nat := none  -- Climb (L6): the tier good enough for its purpose
  cells : List Cell := []
  wasFinished : Bool := false
  answers : List Answer := []
  run : Run := {}
  rungs : Rungs := {}
  pace : Pace := {}
  items : ItemFacts := {}        -- Items (L5)
  operator : OperatorFacts := {} -- Operator (L6)
  closure : ClosureFacts := {}   -- Closure (L7)
  checklist : List ChecklistPhaseRow := [] -- Checklist shape
  claimedCalibrated : Bool
  claimedBasis : Option CalibrationBasis := none -- Climb (L6)
  claimedBarMet : Bool
  claimedFinish : Finish
  claimedRung : Option Nat
  claimedMove : Option Move
  deriving Repr

/-- The bar is met when any of a climb's works is ready. -/
def barMet (r : WsRow) : Bool := r.shape == .climb && r.works.any (workReady r.isCritic r.calib r.target)

/-- A climb's closure entry (L7): the bar is met at its target tier or above. -/
def wsTargetMet (r : WsRow) : Bool := targetMet (barMet r) r.tier r.targetTier

def cond1 (r : WsRow) : Bool :=
  r.readings.any (fun x => required r.shape x && readingState x.hasValue x.ageSeconds r.staleDays != .known) ||
    (r.isCritic && !calibrated r.calib)

/-- Fix what fails: too many failed runs, a regression, a failing guard check, or a blocker the workstream owns.
Outside reach the checks are guards, so any failing one counts. -/
def cond2 (r : WsRow) : Bool :=
  decide (r.rungs.failMax ≤ r.rungs.failures.sum) || regression r.cells ||
    (r.shape != .reach && r.cells.any (·.now == some false)) || r.rungs.selfBlocked

def cond3 (r : WsRow) : Bool :=
  match r.rungs.interest, r.rungs.hours with
  | some i, some h => decide (0 < h) && decide (r.rungs.share * h < i)
  | _, _ => false

def cond4 (r : WsRow) : Bool := r.rungs.limits.any (fun p => decide (p.2 * r.rungs.ratio < p.1))

def cond5 (r : WsRow) : Bool := decide (r.rungs.flatTries ≤ r.rungs.flat.length) && r.rungs.flat.all id

/-- The first rung whose condition holds; rung 6 always holds. -/
def rungOf (b1 b2 b3 b4 b5 : Bool) : Nat :=
  if b1 then 1 else if b2 then 2 else if b3 then 3 else if b4 then 4 else if b5 then 5 else 6

def rung (r : WsRow) : Nat := rungOf (cond1 r) (cond2 r) (cond3 r) (cond4 r) (cond5 r)

/-- Finish by decided state, then by shape. A terminal decided state is the operator's. -/
def finishOf (r : WsRow) : Finish :=
  match r.decided with
  | .landed => .finished
  | .handedOver => .handedOver
  | .retired | .declined => .na
  | _ =>
    match r.shape with
    | .climb => .going
    | .reach =>
      if regression r.cells then .going
      else if allFinishPass r.cells then (if r.wasFinished then .watching else .finished)
      else .going
    | .answer => if answerDone r.answers then .finished else .going
    | .run => if runDone r.run then .finished else .going  -- handed over only by the operator (Closure)
    | .checklist => if checklistDone r.checklist then .finished else .going

/-- Closure (L7) entry, computed never chosen: a live workstream whose finish line holds (a climb: bar met at its
target tier or the top tier), or exhausted (rung 5 with every route tried, or the topic's spend cap reached). -/
def entryHolds (r : WsRow) : Bool :=
  r.decided == .live && !r.closure.beforeUntil &&
    ((match r.shape with
      | .reach => allFinishPass r.cells && !regression r.cells
      | .answer => answerDone r.answers
      | .run => runDone r.run
      | .climb => barMet r && (r.closure.targetMet || r.closure.ceiling)
      | .checklist => false) ||
     (rung r == 5 && r.closure.routeExhausted) || r.closure.capReached)

/-- The closure state; none once Decided is terminal. -/
def closureState (r : WsRow) : Option Closure :=
  if r.decided.terminal then none else some (closureOf (entryHolds r) r.closure)

def moveAt (r : WsRow) : Nat → Move
  | 1 => .measure
  | 2 => .fix
  | 3 => .clean
  | 4 => .cheapen
  | 5 => .route
  | _ => if barMet r then .raiseBar else .push

/-- A finished workstream has no rung. -/
def wsRung (r : WsRow) : Option Nat := if finishOf r != .going then none else some (rung r)

/-- Proving builds the packet; asking watches (a climb pushes at the share); otherwise the rung's move, and a live
workstream past its finish line watches. -/
def wsMove (r : WsRow) : Option Move :=
  match closureState r with
  | some .proving => some .prove
  | some .asking => some (if r.shape == .climb then .push else .watch)
  | _ =>
    if finishOf r == .watching || (finishOf r == .finished && !r.decided.terminal) then some .watch
    else (wsRung r).map (moveAt r)

/-- The share a climb keeps pushing at while it asks. -/
def shareOf (r : WsRow) : Option Rat :=
  if closureState r == some .asking && r.shape == .climb then some r.closure.pushShare else none

/-- A continue with a new target counts only if, with nothing changed since, the entry no longer holds. -/
def continueResetsCheck (r : WsRow) : Bool :=
  match r.closure.decision with
  | some d => d.choice != .continue || r.closure.eventsNow != d.eventsAtDecide || !entryHolds r
  | none => true

/-- Each verdict the evaluator claimed, re-derived; a failing check is named in a refusal. -/
def verdictChecks (r : WsRow) : List (String × Bool) :=
  [("readings", readingsValid r.shape r.staleDays r.readings),
   ("calibrated", r.claimedCalibrated == calibrated r.calib),
   ("bar_met", r.claimedBarMet == barMet r),
   ("finish", r.claimedFinish == finishOf r),
   ("rung", r.claimedRung == wsRung r),
   ("move", r.claimedMove == wsMove r),
   ("decided", terminalJustified r.decided r.closure),                                         -- Closure (L7)
   ("closure_state", r.closure.claimed == closureState r),                                     -- Closure (L7)
   ("closure_share", r.closure.claimedShare == shareOf r),                                     -- Closure (L7)
   ("closure_default", r.closure.claimedDefaulted == (closureState r == some .asking && defaultedOf r.closure)),
   ("continue_resets", continueResetsCheck r),                                                 -- Closure (L7)
   ("run_never_lands", !(r.shape == .run && r.decided == .landed && !r.closure.wasTerminal)),  -- Closure (L7)
   ("calibration_basis", r.claimedBasis == basisOf climbPolicy r.calib)]                       -- Climb (L6)

theorem firstRung : ∀ b1 b2 b3 b4 b5 : Bool,
    let k := rungOf b1 b2 b3 b4 b5
    let c := [b1, b2, b3, b4, b5, true]
    1 ≤ k ∧ k ≤ 6 ∧ c.getD (k - 1) false = true ∧ ∀ j, j < k - 1 → c.getD j false = false := by
  decide

/-- The move rule is total and stops at the first rung whose condition holds. -/
theorem ruleTotalFirstRung (r : WsRow) :
    let k := rung r
    let c := [cond1 r, cond2 r, cond3 r, cond4 r, cond5 r, true]
    1 ≤ k ∧ k ≤ 6 ∧ c.getD (k - 1) false = true ∧ ∀ j, j < k - 1 → c.getD j false = false :=
  firstRung (cond1 r) (cond2 r) (cond3 r) (cond4 r) (cond5 r)

/-- The move the rule names at each rung is a move of that rung: the rule and the generated rung order agree. -/
theorem moveAtRung (r : WsRow) (k : Nat) (lo : 1 ≤ k) (hi : k ≤ 6) : (moveAt r k).rung = some k := by
  match k, lo, hi with
  | 1, _, _ => rfl
  | 2, _, _ => rfl
  | 3, _, _ => rfl
  | 4, _, _ => rfl
  | 5, _, _ => rfl
  | 6, _, _ => show (if barMet r then Move.raiseBar else Move.push).rung = some 6; cases barMet r <;> rfl

/-- A required reading that is unknown or stale yields `measure` (outside closure: no entry holds). -/
theorem unknownRequiredMeansMeasure (r : WsRow) (going : finishOf r = .going) (noEntry : entryHolds r = false)
    (x : ReadingRow) (mem : x ∈ r.readings) (req : required r.shape x = true)
    (unk : readingState x.hasValue x.ageSeconds r.staleDays ≠ .known) :
    wsMove r = some .measure := by
  have c1 : cond1 r = true := by
    unfold cond1
    simp only [Bool.or_eq_true]
    left
    exact List.any_eq_true.mpr ⟨x, mem, by simp [req, unk]⟩
  have cs : closureState r = none ∨ closureState r = some .going := by
    unfold closureState
    split
    · exact Or.inl rfl
    · exact Or.inr (by rw [noEntry, noEntryGoing])
  unfold wsMove
  rcases cs with h | h <;> rw [h] <;> simp [wsRung, going, rung, c1, rungOf, moveAt]

/-- Every open workstream has a move now. The summary has no operator-pending field, so no rule
can wait on one. -/
theorem noRuleWaitsOnOperator (r : WsRow) (going : finishOf r = .going) : ∃ m, wsMove r = some m := by
  unfold wsMove
  split
  · exact ⟨_, rfl⟩
  · exact ⟨_, rfl⟩
  · simp [wsRung, going]

/-- Closure (L7): while asking, a workstream always has a move: watch, or a climb pushes at the share. -/
theorem askingNeverIdles (r : WsRow) (h : closureState r = some .asking) :
    ∃ m, wsMove r = some m ∧ (m = .watch ∨ (m = .push ∧ shareOf r = some r.closure.pushShare)) := by
  by_cases hc : r.shape = .climb
  · exact ⟨.push, by simp [wsMove, h, hc], Or.inr ⟨rfl, by simp [shareOf, h, hc]⟩⟩
  · exact ⟨.watch, by simp [wsMove, h, hc], Or.inl rfl⟩

/-- Closure (L7): a terminal Decided state in a checked row was terminal before closure, or a decide (not continue)
on the packet whose hash it names made it, while that packet was the newest and fresh. -/
theorem terminalNeedsOperator (r : WsRow) (valid : (verdictChecks r).all (·.2) = true)
    (term : r.decided.terminal = true) :
    r.closure.wasTerminal = true ∨ ∃ d, r.closure.decision = some d ∧ decisionFresh d = true ∧
      d.hash = d.packet.hash ∧ d.choice ≠ .continue ∧ decidedFor d r.decided = true := by
  have j : terminalJustified r.decided r.closure = true := by
    simp [verdictChecks] at valid
    exact valid.2.2.2.2.2.2.1
  exact terminalJustifiedSound r.decided r.closure j term

/-- Closure (L7): after a continue with a new target, and with nothing changed since, the entry does not hold. -/
theorem continueResets (r : WsRow) (valid : continueResetsCheck r = true) (d : DecisionFact)
    (hd : r.closure.decision = some d) (cont : d.choice = .continue) (same : r.closure.eventsNow = d.eventsAtDecide) :
    entryHolds r = false := by
  simp [continueResetsCheck, hd, cont, same] at valid
  exact valid

theorem reachAllPassFinishes (r : WsRow) (shape : r.shape = .reach) (live : r.decided = .live)
    (all : r.cells.all (·.now == some true) = true) (some : (r.cells.filter (·.inFinish)).isEmpty = false) :
    finishOf r = .finished ∨ finishOf r = .watching := by
  have each := List.all_eq_true.mp all
  have noReg : regression r.cells = false := by
    unfold regression
    rw [List.any_eq_false]
    intro c mem
    have := each c mem
    simp at this
    simp [this]
  have pass : allFinishPass r.cells = true := by
    unfold allFinishPass
    simp only [some, Bool.not_false, Bool.true_and]
    apply List.all_eq_true.mpr
    intro c mem
    exact each c (List.mem_filter.mp mem).1
  cases fin : r.wasFinished <;> simp [finishOf, live, shape, noReg, pass, fin]

theorem answerSeparatedFinishes (r : WsRow) (shape : r.shape = .answer) (live : r.decided = .live)
    (some : r.answers.isEmpty = false) (sep : r.answers.all separated = true) : finishOf r = .finished := by
  have done : answerDone r.answers = true := by
    simp only [answerDone, some, Bool.not_false, Bool.true_and]
    apply List.all_eq_true.mpr
    intro a mem
    simp [blockDone, List.all_eq_true.mp sep a mem]
  simp [finishOf, live, shape, done]

end ResearchModel
