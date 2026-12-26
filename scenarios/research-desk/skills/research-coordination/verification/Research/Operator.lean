import Generated
import Climb

/-! Operator events (MODEL.md, The operator's words): his verbatim words in `model/operator.jsonl` join the climb
judging they bear on. No rule waits on one (`noRuleWaitsOnOperator`). -/
namespace ResearchModel

/-- A workstream's standing operator events as model.py summarises them: versions he vetoed and versions he rated
(each the latest word on that version). -/
structure OperatorFacts where
  vetoed : List String := []
  rated : List String := []
  deriving Repr

/-- His words join calibration: every vetoed version is unpublishable and every rated version is among the
operator's ratings the critic is checked against. -/
def operatorValid (f : OperatorFacts) (c : Calib) : Bool :=
  f.vetoed.all (c.unpublishable.contains ·) && f.rated.all (fun v => c.operator.any (·.1 == v))

/-- A version the operator vetoed is never ready. -/
theorem vetoNeverReady (f : OperatorFacts) (c : Calib) (valid : operatorValid f c = true) (v : String)
    (vetoed : v ∈ f.vetoed) (isCritic : Bool) (target : Rat) (w : Work) (cand : w.candidate = some v) :
    workReady isCritic c target w = false := by
  simp only [operatorValid, Bool.and_eq_true, List.all_eq_true] at valid
  exact unpublishableNeverReady isCritic c target w v cand (valid.1 v vetoed)

end ResearchModel
