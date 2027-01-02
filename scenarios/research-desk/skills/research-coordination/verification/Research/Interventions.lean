import Kernel
import Generated

/-! SUP-14: the Python selector supplies a complete boolean vector for each explicit scope.
The generated registry owns rule order and scope; this module proves the selected rule is the first match. -/
namespace ResearchModel

structure InterventionFact where
  id : String
  scope : Scope
  buckets : List (InterventionCondition × Bool)
  matchedRules : List InterventionRule
  selected : Option InterventionRule
  action : Option String
  deriving Repr

def conditionMatches (buckets : List (InterventionCondition × Bool)) (condition : InterventionCondition) : Bool :=
  match buckets.find? (fun entry => entry.1 == condition) with
  | some entry => entry.2
  | none => false

def matchingInterventions (scope : Scope) (buckets : List (InterventionCondition × Bool)) : List InterventionRule :=
  InterventionRule.all.filter (fun rule => rule.scope == scope && conditionMatches buckets rule.bucket)

def firstIntervention (scope : Scope) (buckets : List (InterventionCondition × Bool)) : Option InterventionRule :=
  (matchingInterventions scope buckets).head?

def acceptedInterventionScope (scope : Scope) : Bool := scope == .item || scope == .effort

def interventionFactFailures (fact : InterventionFact) : List String :=
  (if acceptedInterventionScope fact.scope then [] else ["intervention " ++ fact.id ++ " scope"]) ++
  (if fact.buckets.map Prod.fst == InterventionCondition.all then [] else
    ["intervention " ++ fact.id ++ " buckets"]) ++
  (if fact.matchedRules == matchingInterventions fact.scope fact.buckets then [] else
    ["intervention " ++ fact.id ++ " matches"]) ++
  (if fact.selected == firstIntervention fact.scope fact.buckets then [] else
    ["intervention " ++ fact.id ++ " selected"]) ++
  (if fact.action == fact.selected.map InterventionRule.action then [] else
    ["intervention " ++ fact.id ++ " action"])

def interventionFactValid (fact : InterventionFact) : Bool := interventionFactFailures fact == []

def interventionsValid (facts : List InterventionFact) : Bool :=
  PlanKernel.distinct (facts.map (·.id)) && facts.all interventionFactValid

def interventionFailures (facts : List InterventionFact) : List String :=
  (if PlanKernel.distinct (facts.map (·.id)) then [] else ["duplicate intervention scope ids"]) ++
  facts.flatMap interventionFactFailures

/-- The ordered registry is exactly the explicit priority sequence. -/
theorem interventionPriorityOrder :
    InterventionRule.all.map InterventionRule.priority =
      (List.range InterventionRule.all.length).map Nat.succ := by
  decide

/-- Every complete condition vector has one deterministic result: its first matching rule in this scope, or none. -/
theorem interventionTotal (facts : List InterventionFact)
    (valid : interventionsValid facts = true) :
    facts.all (fun fact => interventionFactFailures fact = []) = true := by
  unfold interventionsValid at valid
  have allValid : facts.all interventionFactValid = true := (Bool.and_eq_true_iff.mp valid).2
  apply List.all_eq_true.mpr
  intro fact member
  have rowValid := (List.all_eq_true.mp allValid) fact member
  simpa [interventionFactValid] using rowValid

end ResearchModel
