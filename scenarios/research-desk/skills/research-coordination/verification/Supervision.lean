/- A contract over observed selector results. Python supplies the results; Lean enumerates the inputs. -/
namespace Supervision

inductive Runtime | failed | healthy | unknown deriving DecidableEq, Repr
inductive Objective | met | below | unknown deriving DecidableEq, Repr
inductive Ambition | yes | no | unknown deriving DecidableEq, Repr
inductive Mode | recover | monitor | optimize | calibrate deriving DecidableEq, Repr
inductive Trigger
  | confirmed_execution_failure | verified_target | credible_proof_due
  | target_or_ambition_gap | bounded_ambition_probe | bounded_probe_already_used
  | resolve_decision_uncertainty
  deriving DecidableEq, Repr

structure Evidence where
  runtime : Runtime
  objective : Objective
  ambition : Ambition
  trustworthy : Bool
  proofDue : Bool
  canOptimize : Bool
  canCalibrate : Bool
  priorBoundedProbe : Bool
  deriving DecidableEq, Repr

structure Decision where
  mode : Mode
  trigger : Trigger
  canAct : Bool
  deriving Repr

def verifiedTarget (e : Evidence) : Prop := e.objective = .met ∧ e.ambition = .yes
def credibleProof (e : Evidence) : Prop := e.proofDue = true ∧ e.ambition ≠ .no
def monitorEligible (e : Evidence) : Prop :=
  e.runtime = .healthy ∧ e.trustworthy = true ∧ (verifiedTarget e ∨ credibleProof e)
def groundedGap (e : Evidence) : Prop :=
  e.runtime = .healthy ∧ e.trustworthy = true ∧ (e.objective = .below ∨ e.ambition = .no)
def ambitionProbe (e : Evidence) : Prop :=
  e.runtime = .healthy ∧ e.ambition = .unknown ∧ e.canOptimize = true
def repeatProbe (e : Evidence) : Prop :=
  e.priorBoundedProbe = true ∧ ambitionProbe e ∧ ¬ groundedGap e ∧
    ¬ (e.trustworthy = true ∧ credibleProof e)

def triggerValid (e : Evidence) (d : Decision) : Prop :=
  match d.trigger with
  | .confirmed_execution_failure => d.mode = .recover ∧ d.canAct = true
  | .verified_target => d.mode = .monitor ∧ verifiedTarget e ∧ d.canAct = true
  | .credible_proof_due => d.mode = .monitor ∧ credibleProof e ∧ ¬ verifiedTarget e ∧ d.canAct = true
  | .target_or_ambition_gap => d.mode = .optimize ∧ groundedGap e ∧ d.canAct = e.canOptimize
  | .bounded_ambition_probe =>
    d.mode = .optimize ∧ ambitionProbe e ∧ ¬ e.priorBoundedProbe ∧
      ¬ groundedGap e ∧ ¬ (e.trustworthy = true ∧ credibleProof e) ∧ d.canAct = true
  | .bounded_probe_already_used =>
    d.mode = .calibrate ∧ repeatProbe e ∧ d.canAct = e.canCalibrate
  | .resolve_decision_uncertainty =>
    d.mode = .calibrate ∧ ¬ (groundedGap e ∨ ambitionProbe e) ∧ d.canAct = e.canCalibrate

/-- Recovery and monitor classify all evidence. The trigger supplies the justification and actionability. -/
def conforms (e : Evidence) (d : Decision) : Prop :=
  (d.mode = .recover ↔ e.runtime = .failed) ∧
  (d.mode = .monitor ↔ monitorEligible e) ∧ triggerValid e d

instance (e : Evidence) (d : Decision) : Decidable (conforms e d) := by
  unfold conforms monitorEligible
  cases h : d.trigger <;>
    simp only [triggerValid, repeatProbe, h, verifiedTarget, credibleProof, groundedGap, ambitionProbe] <;>
    infer_instance

theorem recoverIffConfirmedFailure {e : Evidence} {d : Decision} (h : conforms e d) :
    d.mode = .recover ↔ e.runtime = .failed := h.1

theorem monitorRequiresCurrentSupport {e : Evidence} {d : Decision} (h : conforms e d)
    (monitor : d.mode = .monitor) :
    e.runtime = .healthy ∧ e.trustworthy = true ∧ (verifiedTarget e ∨ credibleProof e) :=
  h.2.1.mp monitor

theorem credibleDueProofPreservesMonitor {e : Evidence} {d : Decision} (h : conforms e d)
    (healthy : e.runtime = .healthy) (trusted : e.trustworthy = true) (due : credibleProof e) :
    d.mode = .monitor := h.2.1.mpr ⟨healthy, trusted, Or.inr due⟩

theorem knownLowAmbitionNeverMonitors {e : Evidence} {d : Decision}
    (h : conforms e d) (low : e.ambition = .no) : d.mode ≠ .monitor := by
  intro monitor
  rcases (monitorRequiresCurrentSupport h monitor).2.2 with target | proof
  · have impossible := low.symm.trans target.2
    cases impossible
  · exact proof.2 low

theorem repeatedProbeCalibrates {e : Evidence} {d : Decision}
    (h : conforms e d) (alreadyUsed : repeatProbe e) :
    d.mode = .calibrate ∧ d.trigger = .bounded_probe_already_used ∧
      d.canAct = e.canCalibrate := by
  have runtimeHealthy := alreadyUsed.2.1.1
  simp only [conforms] at h
  rw [runtimeHealthy] at h
  cases d with
  | mk mode trigger canAct =>
    cases trigger with
    | confirmed_execution_failure =>
      simp [monitorEligible, triggerValid] at h
      exact False.elim (h.1 h.2.2.1)
    | verified_target =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]
    | credible_proof_due =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]
    | target_or_ambition_gap =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]
    | bounded_ambition_probe =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]
    | bounded_probe_already_used =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]
    | resolve_decision_uncertainty =>
      simp_all [monitorEligible, triggerValid, repeatProbe, verifiedTarget,
        credibleProof, groundedGap, ambitionProbe]

def inputs : List Evidence :=
  [Runtime.failed, .healthy, .unknown].flatMap fun runtime =>
  [Objective.met, .below, .unknown].flatMap fun objective =>
  [Ambition.yes, .no, .unknown].flatMap fun ambition =>
  [false, true].flatMap fun trustworthy =>
  [false, true].flatMap fun proofDue =>
  [false, true].flatMap fun canOptimize =>
  [false, true].flatMap fun canCalibrate =>
  [false, true].map fun priorBoundedProbe =>
    ⟨runtime, objective, ambition, trustworthy, proofDue, canOptimize, canCalibrate,
      priorBoundedProbe⟩

/-- The witness supplies the exact inputs to the executable selector alongside each result. -/
def certificateValid (results : List (Evidence × Decision)) : Bool :=
  decide (results.map Prod.fst = inputs) &&
    results.all (fun (e, d) => decide (conforms e d))

def failures (results : List (Evidence × Decision)) : List (Nat × Evidence × Decision) :=
  results.zipIdx.filterMap fun ((e, d), index) =>
    if conforms e d then none else some (index, e, d)

end Supervision

/-! A separate authorization contract for finite supervision windows.

The caller supplies manager-owned wake and allowance values, allocation values
and source hashes, verified evidence/pace/progress receipts, and imported history.
These are trusted inputs here: the checker proves only interval arithmetic,
goal/mode history selection, and eligibility. Runtime must verify the source
hashes/receipts and validate imported history before passing these inputs. -/
namespace Supervision.TimeAuthorization

inductive Pace | onPace | behind | unknown deriving DecidableEq, Repr

structure PriorWindow where
  goal : Nat
  mode : Mode
  cause : Nat
  startAt : Nat
  endAt : Nat
  fallback : Bool
  deriving DecidableEq, Repr

def priorDuration (w : PriorWindow) : Nat := w.endAt - w.startAt

def validHistory (history : List PriorWindow) : Bool :=
  history.all fun w => decide (w.startAt < w.endAt)

def cumulativeFor (goal : Nat) (mode : Mode) (history : List PriorWindow) : Nat :=
  (history.filter fun w => w.goal == goal && w.mode == mode).foldl
    (fun total w => total + priorDuration w) 0

def fallbackUsedFor (goal : Nat) (mode : Mode) (history : List PriorWindow) : Bool :=
  (history.filter fun w => w.goal == goal && w.mode == mode).any fun w => w.fallback

structure Window where
  goal : Nat
  mode : Mode
  cause : Nat
  startAt : Nat
  endAt : Nat
  allocation : Option Nat
  history : List PriorWindow
  measurement : Option Pace
  verifiedProgress : Bool
  decisionDiscriminator : Bool
  continuation : Bool
  observationUntil : Option Nat
  evidenceUntil : Option Nat
  parentDeadline : Option Nat
  parentAllowance : Option Nat
  deriving DecidableEq, Repr

def duration (w : Window) : Nat := w.endAt - w.startAt

def parentWithin (w : Window) : Bool :=
  match w.allocation with
  | none =>
      match w.parentAllowance with
      | none => false
      | some allowance =>
          w.endAt < w.startAt + allowance &&
            (match w.parentDeadline with
              | none => true
              | some deadline => w.endAt ≤ deadline)
  | some _ =>
      match w.parentDeadline, w.parentAllowance with
      | some deadline, some allowance => w.endAt ≤ min deadline (w.startAt + allowance)
      | some deadline, none => w.endAt ≤ deadline
      | none, some allowance => w.endAt ≤ w.startAt + allowance
      | none, none => false

def authorizationCheck (w : Window) : Bool :=
  (w.startAt < w.endAt) &&
    validHistory w.history &&
    (match w.observationUntil with
      | none => false
      | some deadline => w.endAt ≤ deadline) &&
    (match w.evidenceUntil with
      | none => true
      | some expiry => w.endAt ≤ expiry) &&
    parentWithin w &&
    (match w.allocation with
      | none => !(fallbackUsedFor w.goal w.mode w.history)
      | some cap => cumulativeFor w.goal w.mode w.history + duration w ≤ cap) &&
    (if w.continuation then
      w.measurement == some .onPace &&
        (if w.mode == .optimize then
          w.verifiedProgress != w.decisionDiscriminator
        else
          w.verifiedProgress && !w.decisionDiscriminator)
    else
      !w.decisionDiscriminator)

def authorizes (w : Window) : Prop := authorizationCheck w = true

instance (w : Window) : Decidable (authorizes w) := by
  change Decidable (authorizationCheck w = true)
  infer_instance

theorem authorizedFitsAllocation {w : Window} (h : authorizes w)
    (cap : Nat) (allocated : w.allocation = some cap) :
    cumulativeFor w.goal w.mode w.history + duration w ≤ cap := by
  simp_all [authorizes, authorizationCheck]

theorem continuationNeedsTrustedEvidenceAndOnPace {w : Window} (h : authorizes w)
    (continuing : w.continuation = true) :
    w.measurement = some .onPace ∧
      (if w.mode = .optimize then
        w.verifiedProgress ≠ w.decisionDiscriminator
      else
        w.verifiedProgress = true ∧ w.decisionDiscriminator = false) := by
  by_cases optimize : w.mode = .optimize
  · simp [authorizes, authorizationCheck, continuing, optimize] at h ⊢
    exact ⟨h.2.1, h.2.2⟩
  · simp [authorizes, authorizationCheck, continuing, optimize] at h ⊢
    exact ⟨h.2.1, h.2.2⟩

theorem continuationNeedsProgressAndOnPace {w : Window} (h : authorizes w)
    (continuing : w.continuation = true) (noDiscriminator : w.decisionDiscriminator = false) :
    w.verifiedProgress = true ∧ w.measurement = some .onPace := by
  have requirements := continuationNeedsTrustedEvidenceAndOnPace h continuing
  rcases requirements with ⟨pace, evidence⟩
  constructor
  · by_cases optimize : w.mode = .optimize
    · simp [optimize, noDiscriminator] at evidence
      exact evidence
    · simp [optimize] at evidence
      exact evidence.1
  · exact pace

theorem discriminatorRequiresOptimize {w : Window} (h : authorizes w)
    (discriminator : w.decisionDiscriminator = true) : w.mode = .optimize := by
  cases continuing : w.continuation with
  | false => simp [authorizes, authorizationCheck, discriminator, continuing] at h
  | true =>
    by_cases optimize : w.mode = .optimize
    · exact optimize
    · simp [authorizes, authorizationCheck, discriminator, continuing, optimize] at h

theorem absentAllocationAllowsOnlyUnusedFallback {w : Window} (h : authorizes w)
    (missing : w.allocation = none) : fallbackUsedFor w.goal w.mode w.history = false := by
  simp_all [authorizes, authorizationCheck]

theorem missingObservationDenies {w : Window} (missing : w.observationUntil = none) :
    ¬ authorizes w := by
  intro h
  simp [authorizes, authorizationCheck, missing] at h

theorem missingParentBoundDenies {w : Window}
    (deadline : w.parentDeadline = none) (allowance : w.parentAllowance = none) :
    ¬ authorizes w := by
  intro h
  cases alloc : w.allocation <;>
    simp_all [authorizes, authorizationCheck, parentWithin]

theorem missingFallbackAllowanceDenies {w : Window}
    (missingAllocation : w.allocation = none)
    (missingAllowance : w.parentAllowance = none) : ¬ authorizes w := by
  intro h
  simp [authorizes, authorizationCheck, parentWithin, missingAllocation,
    missingAllowance] at h

theorem causeDoesNotSplitAggregate (goal : Nat) (mode : Mode) (left right : PriorWindow)
    (sameKeys : left.goal = goal ∧ left.mode = mode ∧
      right.goal = goal ∧ right.mode = mode) :
    left ∈ ( [left, right].filter fun w => w.goal == goal && w.mode == mode) ∧
      right ∈ ( [left, right].filter fun w => w.goal == goal && w.mode == mode) := by
  rcases sameKeys with ⟨lg, lm, rg, rm⟩
  simp [lg, lm, rg, rm]

def capExhaustionCanary : Window :=
  ⟨1, .optimize, 10, 0, 3, some 4, [⟨1, .optimize, 10, 0, 2, false⟩], some .onPace, true, false, false,
    some 10, some 10, some 10, none⟩
def renewalCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, none, [⟨1, .optimize, 10, 0, 1, true⟩], none, false, false, false,
    some 10, some 10, some 10, none⟩
def causeSwitchCanary : Window :=
  ⟨1, .optimize, 99, 0, 2, some 3, [⟨1, .optimize, 10, 0, 2, false⟩],
    some .onPace, true, false, false, some 10, some 10, some 10, none⟩
def earlierEvidenceExpiryCanary : Window :=
  ⟨1, .optimize, 10, 0, 6, some 9, [], some .onPace, true, false, false,
    some 9, some 5, some 9, none⟩
def fallbackRefusalCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, none, [⟨1, .optimize, 10, 0, 1, true⟩], none, false, false, false,
    some 10, some 10, some 10, none⟩
def unknownPaceCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, some 5, [], some .unknown, true, false, true,
    some 10, some 10, some 10, none⟩
def parentAllowanceFallbackCanary : Window :=
  ⟨1, .optimize, 10, 4, 5, some 5, [], some .onPace, true, false, false,
    some 10, some 10, none, some 2⟩
def invalidHistoryCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, some 5, [⟨1, .optimize, 99, 3, 3, false⟩],
    some .onPace, true, false, false, some 10, some 10, some 10, none⟩
def allowanceEndFallbackCanary : Window :=
  ⟨1, .optimize, 10, 4, 6, none, [], none, false, false, false,
    some 10, some 10, some 10, some 2⟩
def historyKeyCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, some 5,
    [⟨1, .optimize, 99, 0, 2, false⟩, ⟨7, .monitor, 10, 0, 100, false⟩],
    some .onPace, true, false, false, some 110, some 110, some 110, none⟩
def discriminatorOptimizeCanary : Window :=
  ⟨1, .optimize, 10, 0, 2, some 60, [], some .onPace, false, true, true,
    some 10, some 10, some 10, some 20⟩
def nonOptimizeDiscriminatorCanary : Window :=
  ⟨1, .monitor, 10, 0, 2, some 60, [], some .onPace, false, true, true,
    some 10, some 10, some 10, some 20⟩

def timeCanariesValid : Bool :=
  decide (¬ authorizes capExhaustionCanary) &&
  decide (¬ authorizes renewalCanary) &&
  decide (¬ authorizes causeSwitchCanary) &&
  decide (¬ authorizes earlierEvidenceExpiryCanary) &&
  decide (¬ authorizes fallbackRefusalCanary) &&
  decide (¬ authorizes unknownPaceCanary) &&
  decide (authorizes parentAllowanceFallbackCanary) &&
  decide (¬ authorizes invalidHistoryCanary) &&
  decide (¬ authorizes allowanceEndFallbackCanary) &&
  decide (authorizes historyKeyCanary) &&
  decide (authorizes discriminatorOptimizeCanary) &&
  decide (¬ authorizes nonOptimizeDiscriminatorCanary)

theorem capExhaustionIsRefused : ¬ authorizes capExhaustionCanary := by decide
theorem laterSameModeFallbackRenewalIsRefused : ¬ authorizes renewalCanary := by decide
theorem causeSwitchStillExhaustsGoalModeCap : ¬ authorizes causeSwitchCanary := by decide
theorem earlierEvidenceExpiryBoundsWindow : ¬ authorizes earlierEvidenceExpiryCanary := by decide
theorem fallbackCannotRenew : ¬ authorizes fallbackRefusalCanary := by decide
theorem unknownPaceCannotContinue : ¬ authorizes unknownPaceCanary := by decide
theorem parentAllowanceCanBoundWindow : authorizes parentAllowanceFallbackCanary := by decide
theorem invalidPriorHistoryIsRefused : ¬ authorizes invalidHistoryCanary := by decide
theorem fallbackMustEndBeforeAllowance : ¬ authorizes allowanceEndFallbackCanary := by decide
theorem historyAggregationBindsGoalAndMode : authorizes historyKeyCanary := by decide
theorem discriminatorBasedOptimizeContinuationIsAuthorized :
    authorizes discriminatorOptimizeCanary := by decide
theorem discriminatorForOtherModesIsRefused :
    ¬ authorizes nonOptimizeDiscriminatorCanary := by decide
theorem allTimeCanariesValid : timeCanariesValid = true := by decide

end Supervision.TimeAuthorization
