import Kernel
import Generated

/-! Readings: a reading's state and whether its workstream's shape requires it. -/
namespace ResearchModel

/-- A reading older than its stale limit counts as unknown (`PlanKernel.staleIsUnknown`); a missing value is unknown. -/
def readingState (hasValue : Bool) (ageSeconds staleDays : Nat) : PlanKernel.RState :=
  PlanKernel.state hasValue (staleDays * 86400) ageSeconds

/-- Whether a shape requires a reading of this kind: its role is required, and a limit of a shape whose limits need
naming only when the workstream names it. -/
def shapeRequires (s : Shape) (k : Kind) (named : Bool) : Bool :=
  (s.role k).required && (s.role k != .limit || !s.limitsNeedNaming || named)

structure ReadingRow where
  kind : Kind
  hasValue : Bool
  ageSeconds : Nat
  limitNamed : Bool := false
  requires : Option Bool := none
  required : Bool
  state : PlanKernel.RState
  deriving Repr

def required (s : Shape) (x : ReadingRow) : Bool := x.requires.getD (shapeRequires s x.kind x.limitNamed)

/-- Each reading's claimed requiredness and state are re-derived. -/
def readingsValid (s : Shape) (staleDays : Nat) (rows : List ReadingRow) : Bool :=
  rows.all fun x => x.required == required s x && x.state == readingState x.hasValue x.ageSeconds staleDays

end ResearchModel
