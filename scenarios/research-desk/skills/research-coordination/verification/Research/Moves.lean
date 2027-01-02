import Generated

/-! Recorded moves: a move line that overrides the rule carries a reason. -/
namespace ResearchModel

structure MoveRow where
  said : Move
  did : Move
  reasonLength : Nat
  deriving Repr

def moveLineValid (m : MoveRow) : Bool := m.said == m.did || decide (overrideReasonMin ≤ m.reasonLength)

theorem overrideHasReason (m : MoveRow) (valid : moveLineValid m = true) (override : m.said ≠ m.did) :
    overrideReasonMin ≤ m.reasonLength := by
  simp [moveLineValid, override] at valid
  exact valid

end ResearchModel
