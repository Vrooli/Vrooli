import Kernel

/-! Pace: the plan kernel's projection, behind, basis and need for one workstream, re-derived from its facts. -/
namespace ResearchModel

/-- Pace, with dates as day numbers: the remaining hours range, the hours per week, the measure gained per 10 hours
and the measure still to gain, today, and as claimed the projection, the needed-by day, behind, the basis and the
need. -/
structure Pace where
  low : Option Rat := none
  high : Option Rat := none
  perWeek : Option Rat := none
  rate : Option Rat := none
  remaining : Option Rat := none
  nowDay : Nat := 0
  range : PlanKernel.Estimate PlanKernel.DayRange := .unknown
  needed : Option Nat := none
  behind : Option Bool := none
  basis : PlanKernel.Basis := .unknown
  need : PlanKernel.Need := .measure
  deriving Repr

/-- A projection (one beyond the horizon too) rests on a measurement, on the size estimate alone, or on nothing. -/
def paceBasis (p : Pace) : PlanKernel.Basis :=
  if p.range == .unknown then .unknown else if PlanKernel.measuredExpectation p.rate p.remaining then .measured
  else .assumed

/-- The kernel's projection, behind, basis and need, re-derived from the facts. -/
def paceValid (p : Pace) : Bool :=
  p.range == PlanKernel.project p.low p.high p.perWeek p.nowDay p.rate p.remaining &&
  p.behind == PlanKernel.behind (p.range.map (·.expected)) p.needed &&
  p.basis == paceBasis p &&
  p.need == PlanKernel.need (p.range.map (·.expected)) p.needed p.basis

end ResearchModel
