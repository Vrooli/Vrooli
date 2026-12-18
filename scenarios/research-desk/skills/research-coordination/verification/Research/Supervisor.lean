import ItemStates

/-! Supervisor contracts carried in a certificate. These facts keep checklist history,
independent verification, and dispatch authority explicit at the boundary. -/
namespace ResearchModel

structure ItemHistoryFact where
  id : String
  wasLive : Bool
  isPresent : Bool
  events : List ItemEvent
  reasonLength : Nat
  deriving Repr

def itemHistoryFailures (fact : ItemHistoryFact) : List String :=
  (if fact.wasLive && !fact.isPresent && !fact.events.contains .drop then
    ["item " ++ fact.id ++ " disappeared without a drop event"] else []) ++
  (if (fact.events.contains .drop || fact.events.contains .split) && fact.reasonLength < 8 then
    ["item " ++ fact.id ++ " drop or split reason is shorter than 8 characters"] else [])

def itemSetNeverShrinks (facts : List ItemHistoryFact) : Bool :=
  facts.all (fun fact => !(fact.wasLive && !fact.isPresent) || fact.events.contains .drop)

def dropAndSplitHaveReasons (facts : List ItemHistoryFact) : Bool :=
  facts.all (fun fact =>
    (!(fact.events.contains .drop || fact.events.contains .split)) || 8 ≤ fact.reasonLength)

theorem itemSetNeverShrinksSound (facts : List ItemHistoryFact)
    (valid : itemSetNeverShrinks facts = true) :
    facts.all (fun fact => !(fact.wasLive && !fact.isPresent) || fact.events.contains .drop) = true := by
  exact valid

theorem dropAndSplitHaveReasonsSound (facts : List ItemHistoryFact)
    (valid : dropAndSplitHaveReasons facts = true) :
    facts.all (fun fact =>
      (!(fact.events.contains .drop || fact.events.contains .split)) || 8 ≤ fact.reasonLength) = true := by
  exact valid

structure VerificationFact where
  id : String
  isDone : Bool
  claimer : String
  verifier : String
  evidenceHashPresent : Bool
  submittedAt : Option Nat
  verifiedAt : Option Nat
  proofRerunAt : Option Nat
  deriving Repr

def verificationFailures (fact : VerificationFact) : List String :=
  if !fact.isDone then [] else
    (if fact.claimer == fact.verifier then ["item " ++ fact.id ++ " was self-verified"] else []) ++
    (if !fact.evidenceHashPresent then ["item " ++ fact.id ++ " has no evidence hash"] else []) ++
    (match fact.submittedAt, fact.verifiedAt with
      | some submitted, some verified =>
        if submitted < verified then [] else ["item " ++ fact.id ++ " was verified before submit"]
      | _, _ => ["item " ++ fact.id ++ " lacks submit or verify time"]) ++
    (match fact.submittedAt, fact.proofRerunAt with
      | some submitted, some rerun =>
        if submitted < rerun then [] else ["item " ++ fact.id ++ " proof was not rerun after submit"]
      | _, _ => ["item " ++ fact.id ++ " lacks a post-submit proof rerun"])

def doneNeedsIndependentVerify (facts : List VerificationFact) : Bool :=
  facts.all (fun fact => verificationFailures fact == [])

theorem doneNeedsIndependentVerifySound (facts : List VerificationFact)
    (valid : doneNeedsIndependentVerify facts = true) :
    facts.all (fun fact => verificationFailures fact == []) = true := by
  exact valid

structure DispatchFact where
  id : String
  cap : Nat
  ready : Nat
  quotaSlots : Option Nat
  quotaKnown : Bool
  routeKnown : Bool
  ageKnown : Bool
  sharedScopePath : Bool
  dispatched : Nat
  deriving Repr

def dispatchLimit (fact : DispatchFact) : Nat :=
  min fact.cap (min fact.ready (fact.quotaSlots.getD 0))

def dispatchFailures (fact : DispatchFact) : List String :=
  (if fact.dispatched > 0 && !(fact.quotaKnown && fact.routeKnown && fact.ageKnown) then
    ["dispatch " ++ fact.id ++ " acts on an unknown or stale quota, route, or age"] else []) ++
  (if fact.dispatched > 0 && fact.sharedScopePath then
    ["dispatch " ++ fact.id ++ " uses a shared scope path"] else []) ++
  (if fact.dispatched > dispatchLimit fact then
    ["dispatch " ++ fact.id ++ " exceeds min(cap, ready, quota_slots)"] else [])

def dispatchBounded (facts : List DispatchFact) : Bool :=
  facts.all (fun fact => fact.dispatched ≤ dispatchLimit fact &&
    (fact.dispatched == 0 || !fact.sharedScopePath))

def unknownNeverActs (facts : List DispatchFact) : Bool :=
  facts.all (fun fact =>
    (fact.quotaKnown && fact.routeKnown && fact.ageKnown) || fact.dispatched == 0)

theorem dispatchBoundedSound (facts : List DispatchFact)
    (valid : dispatchBounded facts = true) :
    facts.all (fun fact => fact.dispatched ≤ dispatchLimit fact &&
      (fact.dispatched == 0 || !fact.sharedScopePath)) = true := by
  exact valid

theorem unknownNeverActsSound (facts : List DispatchFact)
    (valid : unknownNeverActs facts = true) :
    facts.all (fun fact =>
      (fact.quotaKnown && fact.routeKnown && fact.ageKnown) || fact.dispatched == 0) = true := by
  exact valid

def supervisorFailures (history : List ItemHistoryFact) (verification : List VerificationFact)
    (dispatches : List DispatchFact) : List String :=
  history.flatMap itemHistoryFailures ++
  verification.flatMap verificationFailures ++
  dispatches.flatMap dispatchFailures

end ResearchModel
