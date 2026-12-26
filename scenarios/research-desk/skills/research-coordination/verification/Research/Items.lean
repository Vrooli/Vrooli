import Generated
import Kernel

/-! Items (SPEC §3, lane L5): event-sourced work items and verified progress, per workstream. An extension point: empty until its lane fills it; `Certificate.lean` already checks it. -/
namespace ResearchModel

/-- One explicit checklist item and the topological position supplied by Python. -/
structure ItemGraphRow where
  id : String
  deps : List String
  topologicalIndex : Nat
  deriving Repr

def dependencyFailures (rows : List ItemGraphRow) : List String :=
  rows.flatMap fun row => row.deps.filterMap fun dependency =>
    match rows.find? (·.id == dependency) with
    | none => some ("item " ++ row.id ++ " depends on missing item " ++ dependency)
    | some prerequisite =>
      if prerequisite.topologicalIndex < row.topologicalIndex then none
      else some ("item " ++ row.id ++ " depends on " ++ dependency ++ " without an earlier topological index")

def duplicateIndexFailures (rows : List ItemGraphRow) : List String :=
  rows.flatMap fun row => rows.filterMap fun other =>
    if row.id != other.id && row.topologicalIndex == other.topologicalIndex then
      some ("items " ++ row.id ++ " and " ++ other.id ++ " share topological index " ++ toString row.topologicalIndex)
    else none

/-- A topological index is a permutation of 0..n-1 and places every dependency before its item. -/
def itemGraphFailures (rows : List ItemGraphRow) : List String :=
  (if PlanKernel.distinct (rows.map (·.id)) then [] else ["duplicate item ids"]) ++
  (rows.filterMap fun row =>
    if rows.length ≤ row.topologicalIndex then
      some ("item " ++ row.id ++ " has topological index outside the item set")
    else none) ++
  duplicateIndexFailures rows ++ dependencyFailures rows

def depsAcyclic (rows : List ItemGraphRow) : Bool := decide (itemGraphFailures rows = [])

theorem depsAcyclicSound (rows : List ItemGraphRow) (valid : depsAcyclic rows = true) :
    itemGraphFailures rows = [] := by
  simpa [depsAcyclic] using valid

/-- One checklist item and its schema-checked lifecycle state, carried into the STATUS certificate. -/
structure ChecklistItemRow where
  id : String
  state : ItemState
  deriving Repr

/-- A phase's gate result and its explicit item states. `none` means the gate has not run. -/
structure ChecklistPhaseRow where
  id : String
  gatePassed : Option Bool
  items : List ChecklistItemRow
  deriving Repr

def checklistFailures (phases : List ChecklistPhaseRow) : List String :=
  (if PlanKernel.distinct (phases.map (·.id)) then [] else ["duplicate checklist phase ids"]) ++
  phases.flatMap fun phase =>
    (if phase.items.isEmpty then ["checklist phase " ++ phase.id ++ " has no items"] else []) ++
    (if PlanKernel.distinct (phase.items.map (·.id)) then [] else ["checklist phase " ++ phase.id ++ " has duplicate item ids"])

def checklistValid (phases : List ChecklistPhaseRow) : Bool :=
  !phases.isEmpty && checklistFailures phases == []

def checklistDone (phases : List ChecklistPhaseRow) : Bool :=
  !phases.isEmpty && phases.all (fun phase => phase.gatePassed == some true &&
    phase.items.all (fun item => item.state.terminal))

/-- A workstream's item facts as model.py summarises them. -/
structure ItemFacts where
  deriving Repr

/-- The checks this module adds to a certificate. -/
def itemsValid (_ : ItemFacts) : Bool := true

end ResearchModel
