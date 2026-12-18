import Kernel
import Workstream
import Money
import Plan
import Tiers
import Moves
import Interventions
import Items
import Supervisor

/-! The certificate: one frozen summary of a `STATUS.json` (or of a window plan), and every check `model_verify.py`
has the kernel decide on it. Each module contributes one marked line to the snapshot, to a workstream's checks and to
`certificateValid`/`certificateFailures`; a module never edits another's line. -/
namespace ResearchModel

/-- Everything one certificate checks, as model.py summarises it. -/
structure Snapshot where
  previousTiers : List TierRow := []      -- Tiers
  tiers : List TierRow := []              -- Tiers
  previousAnchors : List AnchorRow := []  -- Climb (L6)
  anchors : List AnchorRow := []          -- Climb (L6)
  raises : List RaiseRow := []            -- Climb (L6)
  rows : List WsRow := []                 -- Workstream
  recipes : List RecipeRow := []          -- Money
  today : Nat := 0                        -- Plan
  window : Nat := 0                       -- Plan
  owners : Nat := 0                       -- Plan
  plan : List PlanRow := []               -- Plan
  moves : List MoveRow := []              -- Moves
  itemGraph : List ItemGraphRow := []      -- Items (L5)
  interventions : List InterventionFact := [] -- Interventions (L5)
  itemHistory : List ItemHistoryFact := [] -- Supervisor (SUP-17)
  verifications : List VerificationFact := [] -- Supervisor (SUP-18)
  dispatches : List DispatchFact := [] -- Supervisor (SUP-19)
  deriving Repr

/-- One workstream's checks, each named for a refusal. -/
def rowChecks (r : WsRow) : List (String × Bool) :=
  verdictChecks r ++                       -- Workstream
  [("pace", paceValid r.pace),             -- Pace
   ("items", itemsValid r.items),          -- Items (L5)
   ("checklist", r.shape != .checklist || checklistValid r.checklist), -- Checklist shape
   ("operator", operatorValid r.operator r.calib), -- Operator (L6)
   ("closure", closureValid r.closure)]    -- Closure (L7)

def rowValid (r : WsRow) : Bool := (rowChecks r).all (·.2)

def rowFailures (r : WsRow) : List String := (rowChecks r).filterMap fun c => if c.2 then none else some c.1

def certificateValid (s : Snapshot) : Bool :=
  tiersAcquired s.tiers && tiersKept s.previousTiers s.tiers &&               -- Tiers
  anchorsAcquired s.anchors && anchorsKept s.previousAnchors s.anchors &&     -- Climb (L6)
  raisesValid climbPolicy s.previousTiers s.tiers s.raises &&                -- Climb (L6)
  PlanKernel.distinct (s.rows.map (·.id)) && s.rows.all rowValid &&          -- Workstream (+ per-row modules)
  recipesValid s.recipes &&                                                  -- Money
  planValid s.today s.window s.owners s.plan &&                              -- Plan
  depsAcyclic s.itemGraph &&                                                 -- Items (L5)
  s.moves.all moveLineValid &&                                               -- Moves
  interventionsValid s.interventions &&
  s.itemHistory.all (fun fact => itemHistoryFailures fact == []) &&
  s.verifications.all (fun fact => verificationFailures fact == []) &&
  s.dispatches.all (fun fact => dispatchFailures fact == [])

/-- Each failing part of a certificate, named for the refusal. -/
def certificateFailures (s : Snapshot) : List String :=
  s.tiers.flatMap (fun t => t.unacquired.map (fun i => "frozen reference tier " ++ toString t.tier ++ " (lane " ++
    (if t.lane == "" then "none" else t.lane) ++ ") item " ++ i ++ " has no local copy")) ++               -- Tiers
  (if tiersKept s.previousTiers s.tiers then [] else ["a frozen reference tier was removed, unfrozen or changed"]) ++
  s.anchors.filterMap (fun a => if a.acquired then none else some ("anchor " ++ a.id ++ " has no local copy")) ++ -- Climb (L6)
  (if anchorsKept s.previousAnchors s.anchors then [] else ["a frozen anchor was removed or changed"]) ++
  s.tiers.filterMap (fun t => if raiseValid climbPolicy s.previousTiers s.raises t then none else
    some ("frozen reference tier " ++ toString t.tier ++ " (lane " ++ (if t.lane == "" then "none" else t.lane) ++
      ") raises the bar without evidence that the best kept version fails it")) ++
  (if PlanKernel.distinct (s.rows.map (·.id)) then [] else ["duplicate workstream ids"]) ++          -- Workstream
  s.rows.flatMap (fun r => (rowFailures r).map (fun f => "workstream " ++ r.id ++ " " ++ f)) ++
  (if PlanKernel.distinct (s.recipes.map (fun r => r.deliverable ++ "\n" ++ r.currency)) then []       -- Money
   else ["duplicate recipe rows"]) ++
  s.recipes.filterMap (fun r => if recipeValid r then none else some ("recipe " ++ r.deliverable ++ " " ++ r.currency)) ++
  (if planValid s.today s.window s.owners s.plan then [] else ["plan"]) ++                          -- Plan
  itemGraphFailures s.itemGraph ++                                                                   -- Items (L5)
  (if s.moves.all moveLineValid then [] else ["override without a reason"]) ++                       -- Moves
  interventionFailures s.interventions ++                                                           -- Interventions (L5)
  supervisorFailures s.itemHistory s.verifications s.dispatches

/-- A certified intervention vector replays the first matching rule for every explicit scope. -/
theorem interventionCertificateTotal (s : Snapshot)
    (valid : certificateValid s = true) :
    s.interventions.all (fun fact => interventionFactFailures fact = []) = true := by
  cases h : interventionsValid s.interventions
  · simp [certificateValid, h] at valid
  · exact interventionTotal s.interventions h

/-- A frozen tier is scored only against references that were acquired: a valid certificate has a local copy of every
item of every frozen tier. -/
theorem frozenTierAcquired (s : Snapshot) (valid : certificateValid s = true) (t : TierRow) (mem : t ∈ s.tiers) :
    t.unacquired = [] := by
  cases acq : tiersAcquired s.tiers
  · simp [certificateValid, acq] at valid
  · simpa using List.all_eq_true.mp acq t mem

end ResearchModel
