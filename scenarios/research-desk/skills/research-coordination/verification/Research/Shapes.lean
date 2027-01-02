/-! Shape measures: reach check cells, answer decision blocks and run bands, and when each is done. -/
namespace ResearchModel

/-- A reach cell: `now` is the latest check result (none = unrun). -/
structure Cell where
  inFinish : Bool
  now : Option Bool
  everPassed : Bool
  deriving Repr

def regression (cells : List Cell) : Bool := cells.any (fun c => c.now == some false && c.everPassed)

def allFinishPass (cells : List Cell) : Bool :=
  !(cells.filter (·.inFinish)).isEmpty && (cells.filter (·.inFinish)).all (·.now == some true)

structure Answer where
  higherBetter : Bool := true
  options : List (Option (Rat × Rat)) := []
  swings : List Bool := []
  deriving Repr

/-- `o` beats `p` when o's worse bound is better than p's better bound. -/
def beats (higherBetter : Bool) (o p : Rat × Rat) : Bool :=
  if higherBetter then decide (p.2 < o.1) else decide (o.2 < p.1)

def separated (a : Answer) : Bool :=
  let rs := a.options.filterMap id
  a.options.all Option.isSome && decide (2 ≤ rs.length) &&
    (List.range rs.length).any fun i => (List.range rs.length).all fun j =>
      i == j || beats a.higherBetter (rs.getD i (0, 0)) (rs.getD j (0, 0))

/-- One decision block is done when its options are separated or every swing input is measured. -/
def blockDone (a : Answer) : Bool := separated a || (!a.swings.isEmpty && a.swings.all id)

/-- An answer workstream is done when every decision block it belongs to is done. -/
def answerDone (blocks : List Answer) : Bool := !blocks.isEmpty && blocks.all blockDone

structure Run where
  periods : List (Option Rat) := []
  low : Rat := 0
  high : Rat := 0
  hold : Nat := 1
  deriving Repr

def inBand (low high : Rat) : Option Rat → Bool
  | some v => decide (low ≤ v) && decide (v ≤ high)
  | none => false

def runDone (r : Run) : Bool := decide (r.hold ≤ ((r.periods.reverse.takeWhile (inBand r.low r.high)).length))

end ResearchModel
