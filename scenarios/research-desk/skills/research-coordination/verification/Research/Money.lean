import Kernel

/-! Money: recipe totals, where unknowns propagate and currencies stay apart (`PlanKernel.total`, `PlanKernel.Money.add`). -/
namespace ResearchModel

/-- One capability's share of a recipe total: units × cost per unit × tries per kept unit. -/
structure Part where
  units : Option Rat
  cost : Option Rat
  tries : Option Rat
  deriving Repr

/-- One currency (or `hours`) of one recipe card. -/
structure RecipeRow where
  deliverable : String
  currency : String
  base : Option Rat
  parts : List Part
  total : Option Rat
  deriving Repr

def recipeTotal (r : RecipeRow) : Option Rat :=
  PlanKernel.total (r.base :: r.parts.map (fun p => do let u ← p.units; let c ← p.cost; let t ← p.tries; pure (u * c * t)))

def recipeValid (r : RecipeRow) : Bool := decide (r.total = recipeTotal r)

/-- Every recipe row is one deliverable and currency, and every total is re-derived. -/
def recipesValid (recipes : List RecipeRow) : Bool :=
  PlanKernel.distinct (recipes.map (fun r => r.deliverable ++ "\n" ++ r.currency)) && recipes.all recipeValid

end ResearchModel
