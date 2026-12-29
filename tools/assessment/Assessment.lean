/-
The assessment model (tools/assessment/README.md): how Vrooli turns judgements of a deliverable version into one
number, and when that number may be trusted to close work.

The judgements are owned by `tools/deliverable-records`; this is the derived view over them. A version's number for one
aspect comes from three kinds of sensor, strongest first: the operator (final say), a calibrated critic, and a
mechanical check (a cap). The Python engine (`assessment.py`) is held to this model by replaying the vectors
`Vectors.lean` prints, so a rule changed in one place without the other fails a test.

The model is deliberately small: scores are 0..10, "calibrated" and "passed" are the `ok` flag each observation
carries, and the rules below are what the engine must obey. Whether a judgement is true is outside the proof; the
records carry that.
-/

namespace Assessment

/-- Who judged a version. The operator has final say; a critic scores; a check measures conformance and caps a critic
that contradicts it. -/
inductive Sensor where
  | operator
  | critic
  | check
  deriving DecidableEq, Repr, BEq

/-- One recorded judgement of a deliverable version, for one aspect.
`score` is 0..10 (for a check, the conformance it measured). `ok` is what the sensor says about itself: for a critic
that it is calibrated above the trust floor; for a check that it passed. `frozen` is whether the judge was frozen
before the attempt it scores — a judge rewritten after seeing the result is not evidence. The operator always counts. -/
structure Observation where
  sensor : Sensor
  score : Nat
  ok : Bool
  frozen : Bool
  deriving Repr, BEq

/-- The number synthesized for one aspect, with how it was decided.
`confident` is the authority to close work or raise a bar: true only for the operator's number or a calibrated
critic's uncapped number. A provisional number (a low-trust critic, or a failed check's cap) may steer the next
attempt but can never close. -/
inductive Outcome where
  | number (n : Nat) (basis : Sensor) (confident : Bool)
  | unknown
  deriving DecidableEq, Repr

/-- The latest operator number, later observations winning. -/
def latestOperator : Option Nat → List Observation → Option Nat
  | acc, [] => acc
  | acc, o :: rest => latestOperator (if o.sensor = .operator then some o.score else acc) rest

/-- The latest critic number, whatever its calibration (its `ok` is read separately). -/
def latestCritic : Option Observation → List Observation → Option Observation
  | acc, [] => acc
  | acc, o :: rest => latestCritic (if o.sensor = .critic then some o else acc) rest

/-- The operator's number for a list of observations, if any. -/
def operatorScore (obs : List Observation) : Option Nat := latestOperator none obs

/-- The latest critic's observation, if any. -/
def critic (obs : List Observation) : Option Observation := latestCritic none obs

/-- The scores of the checks that did not pass. -/
def failedChecks : List Observation → List Nat
  | [] => []
  | o :: rest => if o.sensor = .check then (if o.ok = false then o.score :: failedChecks rest else failedChecks rest)
                 else failedChecks rest

/-- The scores of every check, passed or not. -/
def checkScores : List Observation → List Nat
  | [] => []
  | o :: rest => if o.sensor = .check then o.score :: checkScores rest else checkScores rest

/-- The lowest failed-check score in a list, if any. -/
def lowest : List Nat → Option Nat
  | [] => none
  | [x] => some x
  | x :: y :: rest => lowest (min x y :: rest)

/-- The cap a failed check puts on a critic's number. -/
def cap (obs : List Observation) : Option Nat := lowest (failedChecks obs)

/-- The weakest conformance any check measured: the floor a check-only number carries. -/
def floor (obs : List Observation) : Option Nat := lowest (checkScores obs)

/-- The number for one aspect, strongest sensor first: the operator's; else a critic's, capped by any failed check;
else, when only checks ran, the weakest conformance they measured. Unknown only when no sensor ran at all.
A number is `confident` only when the operator gave it or a calibrated, *frozen* critic gave it with no failed cap,
so a check-only number steers the next attempt and can never close work. -/
def assess (obs : List Observation) : Outcome :=
  match operatorScore obs with
  | some n => .number n .operator true
  | none =>
    match critic obs with
    | some c =>
      match cap obs with
      | some k => .number (min c.score k) .check false
      | none => .number c.score .critic (c.ok && c.frozen)
    | none =>
      match floor obs with
      | some m => .number m .check false
      | none => .unknown

/-- Whether an outcome may close work or raise a bar. Only a confident number may. -/
def canClose : Outcome → Bool
  | .number _ _ confident => confident
  | .unknown => false

/-! ## The rules -/

/-- The operator's number is the number, whatever any critic or check says. -/
theorem operatorOutranks (obs : List Observation) (n : Nat) (h : operatorScore obs = some n) :
    assess obs = .number n .operator true := by
  simp [assess, h]

/-- With no operator number, a failed check caps the critic's number at that check's score. -/
theorem failedCheckCaps (obs : List Observation) (c : Observation) (k : Nat)
    (ho : operatorScore obs = none) (hc : critic obs = some c) (hk : cap obs = some k) :
    assess obs = .number (min c.score k) .check false := by
  simp [assess, ho, hc, hk]

/-- With no operator number, a failed cap means the aspect cannot close, whatever the critic said. -/
theorem cappedCannotClose (obs : List Observation) (k : Nat)
    (ho : operatorScore obs = none) (hk : cap obs = some k) : canClose (assess obs) = false := by
  cases hc : critic obs with
  | none =>
    cases hf : floor obs with
    | some m => simp [assess, canClose, ho, hc, hf]
    | none => simp [assess, canClose, ho, hc, hf]
  | some c => simp [assess, canClose, ho, hc, hk]

/-- A critic below the trust floor (`ok = false`), uncapped, cannot close. -/
theorem lowTrustCannotClose (obs : List Observation) (c : Observation)
    (ho : operatorScore obs = none) (hc : critic obs = some c) (hcap : cap obs = none)
    (hok : c.ok = false) : canClose (assess obs) = false := by
  simp [assess, canClose, ho, hc, hcap, hok]

/-- A critic not frozen before the attempt (`frozen = false`), uncapped, cannot close, whatever its calibration.
A judge rewritten after seeing the result is not evidence, so an unfrozen critic never carries closing authority. -/
theorem unfrozenCannotClose (obs : List Observation) (c : Observation)
    (ho : operatorScore obs = none) (hc : critic obs = some c) (hcap : cap obs = none)
    (hfr : c.frozen = false) : canClose (assess obs) = false := by
  simp [assess, canClose, ho, hc, hcap, hfr]

/-- When only checks ran, the number is their weakest conformance and it is never confident. -/
theorem checksAloneAreProvisional (obs : List Observation) (m : Nat)
    (ho : operatorScore obs = none) (hc : critic obs = none) (hf : floor obs = some m) :
    assess obs = .number m .check false := by
  simp [assess, ho, hc, hf]

/-- A confident number is either the operator's or a calibrated, frozen critic's uncapped number. -/
theorem confidentIsOperatorOrCalibrated (obs : List Observation) (m : Nat) (b : Sensor)
    (h : assess obs = .number m b true) :
    (b = .operator ∧ operatorScore obs = some m) ∨
    (b = .critic ∧ ∃ c, critic obs = some c ∧ cap obs = none ∧ (c.ok && c.frozen) = true) := by
  unfold assess at h
  split at h
  · rename_i n hn
    simp only [Outcome.number.injEq] at h
    exact .inl ⟨h.2.1.symm, hn.trans (congrArg some h.1)⟩
  · rename_i hn
    split at h
    · rename_i c hc
      split at h
      · rename_i k hk
        simp only [Outcome.number.injEq] at h
        exact absurd h.2.2 (by simp)
      · rename_i hcap
        simp only [Outcome.number.injEq] at h
        exact .inr ⟨h.2.1.symm, c, hc, hcap, h.2.2⟩
    · rename_i hc
      split at h
      · rename_i m' hm
        simp only [Outcome.number.injEq] at h
        exact absurd h.2.2 (by simp)
      · exact absurd h (by simp)

/-- With no operator, no critic and no check the aspect is unknown. -/
theorem noSensorIsUnknown (obs : List Observation) (ho : operatorScore obs = none) (hc : critic obs = none)
    (hf : floor obs = none) : assess obs = .unknown := by
  simp [assess, ho, hc, hf]

/-- An unknown outcome carries no closing authority. -/
theorem unknownCannotClose (obs : List Observation) (h : assess obs = .unknown) : canClose (assess obs) = false := by
  simp [canClose, h]

/-- An unknown outcome means no sensor ran at all, so the next move is to run one: the worklist never waits on the
operator. -/
theorem unknownMeansSensorWork (obs : List Observation) (h : assess obs = .unknown) :
    operatorScore obs = none ∧ critic obs = none ∧ floor obs = none := by
  unfold assess at h
  cases ho : operatorScore obs with
  | some n => simp_all
  | none =>
    cases hc : critic obs with
    | some c => cases hk : cap obs <;> simp_all
    | none => cases hf : floor obs <;> simp_all

/-! ## Calibration: a critic earns authority, and disagreement only lowers it

A critic's trust is a natural number that starts at its earned value and never rises. Each disagreement with a
confirmed operator order lowers it by one; a critic that falls far enough below the floor stops producing confident
numbers, which is what sends its owner back to calibration instead of to a claim. -/

/-- One calibration step. Agreement keeps the trust; disagreement lowers it by one. -/
def calibrate (trust : Nat) (agreed : Bool) : Nat := if agreed then trust else trust - 1

/-- Trust after a run of calibration steps. -/
def calibrateAll : Nat → List Bool → Nat
  | trust, [] => trust
  | trust, b :: rest => calibrateAll (calibrate trust b) rest

/-- No calibration run ever raises a critic's trust. -/
theorem disagreementNeverRaisesTrust (trust : Nat) (b : Bool) : calibrate trust b ≤ trust := by
  unfold calibrate
  split <;> omega

/-- Trust is non-increasing over any run of steps. -/
theorem trustNeverRises (trust : Nat) (steps : List Bool) : calibrateAll trust steps ≤ trust := by
  induction steps generalizing trust with
  | nil => simp [calibrateAll]
  | cons b rest ih => exact Nat.le_trans (ih (calibrate trust b)) (disagreementNeverRaisesTrust trust b)

/-- A run of `n` disagreements lowers trust by exactly `n`. -/
theorem calibrateAllDisagreements (trust n : Nat) :
    calibrateAll trust (List.replicate n false) = trust - n := by
  induction n generalizing trust with
  | zero => simp [calibrateAll]
  | succ k ih =>
    simp only [List.replicate_succ]
    rw [calibrateAll, ih, calibrate]
    simp
    omega

/-- Enough disagreements bring any start below the floor. -/
theorem enoughDisagreementsFallBelow (trust floor : Nat) (hf : 1 ≤ floor) :
    calibrateAll trust (List.replicate (trust + 1) false) < floor := by
  rw [calibrateAllDisagreements]
  omega

/-- A critic with no operator orderings calibrates on planted defects instead: it earns trust by finding at least 80%
of at least three seeded defects. This is how a sensor is built without asking the operator to rate anything. -/
def seededTrusted (planted found : Nat) : Bool :=
  decide (3 ≤ planted) && decide (found * 5 ≥ planted * 4)

/-- A seeded calibration needs at least three planted defects. -/
theorem seededNeedsThree (planted found : Nat) (h : seededTrusted planted found = true) : 3 ≤ planted := by
  simp only [seededTrusted, Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.1

/-- A seeded calibration needs at least four fifths of the planted defects found. -/
theorem seededNeedsMostFound (planted found : Nat) (h : seededTrusted planted found = true) :
    found * 5 ≥ planted * 4 := by
  simp only [seededTrusted, Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.2

/-! ## Maker and scorer are never the same

The engine is fed observations; the record's writer refuses a critic whose source is the maker. The model states the
abstract rule so a caller can name it. -/

/-- A judgement may count only from a judge that is not the maker. -/
def admissible (maker judge : String) : Bool := decide (judge ≠ maker)

/-- The maker's own judgement is never admissible. -/
theorem makerNeverJudges (maker : String) : admissible maker maker = false := by
  simp [admissible]

/-! ## The sensor reserve

While a critic is below the trust floor, a share of the owner's next moves belongs to sensor work, so the loop builds
its own ability to judge instead of idling on a number it cannot trust. `slots` is the moves a window allows, `share`
the reserved percent, `sensorsOpen` how many sensors need work. -/

/-- The moves reserved for sensor work: none when no sensor needs work, else a share of the slots, at least one. -/
def sensorReserve (slots share sensorsOpen : Nat) : Nat :=
  if sensorsOpen = 0 then 0 else max 1 (min slots (slots * share / 100))

/-- The moves left for deliverable work. -/
def deliverableMoves (slots share sensorsOpen : Nat) : Nat := slots - sensorReserve slots share sensorsOpen

/-- The reserve never exceeds the slots (a window always allows at least one move). -/
theorem reserveWithinSlots (slots share sensorsOpen : Nat) (h : 1 ≤ slots) :
    sensorReserve slots share sensorsOpen ≤ slots := by
  unfold sensorReserve
  split
  · exact Nat.zero_le _
  · exact Nat.max_le.mpr ⟨h, Nat.min_le_left _ _⟩

/-- The two allocations fill the slots exactly. -/
theorem allocationFits (slots share sensorsOpen : Nat) (h : 1 ≤ slots) :
    sensorReserve slots share sensorsOpen + deliverableMoves slots share sensorsOpen = slots := by
  unfold deliverableMoves
  exact Nat.add_sub_of_le (reserveWithinSlots slots share sensorsOpen h)

/-- While a sensor needs work, at least one move goes to sensor work: the loop never idles. -/
theorem sensorWorkNeverZero (slots share sensorsOpen : Nat) (h : 1 ≤ sensorsOpen) :
    1 ≤ sensorReserve slots share sensorsOpen := by
  unfold sensorReserve
  rw [if_neg (by omega)]
  exact Nat.le_max_left _ _

/-! ## The review path: a finding's scope, and closing only on an independent check

Feedback about a deliverable is a *finding*. It is about one *part*, one whole *version*, or a
*process* the owner controls (a skill, a tool, a style). It is fixed by someone and verified by
someone else before it closes — the maker never verifies its own fix — and a process finding must
name an owner, so the fix lands on a capability rather than on one page. This is the path from a
rating to an owner, a fix, an independent check and a close; it complements the scoring model above. -/

/-- What a finding is about. -/
inductive Scope where
  | part
  | version
  | process
  deriving DecidableEq, Repr, BEq

/-- Where a finding is in its life. -/
inductive Stage where
  | opened
  | fixed
  | verified
  deriving DecidableEq, Repr, BEq

/-- One finding: its scope, its stage, who fixed it and who verified it, and the owner it named. -/
structure Finding where
  scope : Scope
  stage : Stage
  fixer : String
  verifier : String
  owner : Option String
  deriving Repr, BEq

/-- Record a fix, naming who did it. -/
def fixFinding (f : Finding) (who : String) : Finding := { f with stage := .fixed, fixer := who }

/-- Verify a finding. Only a verifier who is not the fixer advances it; a self-verification is a no-op. -/
def verifyFinding (f : Finding) (who : String) : Finding :=
  if f.stage = Stage.fixed ∧ admissible f.fixer who then
    { f with stage := .verified, verifier := who }
  else f

/-- A finding closes only when verified; a process finding also names an owner. -/
def findingCloseable (f : Finding) : Bool :=
  decide (f.stage = Stage.verified) &&
    (match f.scope with | .process => f.owner.isSome | _ => true)

/-- Fixing a finding lands it in the fixed stage. -/
theorem fixIsFixed (f : Finding) (who : String) : (fixFinding f who).stage = Stage.fixed := rfl

/-- A finding cannot verify its own fix: the fixer's verification is a no-op. -/
theorem selfVerifyIsNoop (f : Finding) (who : String) :
    verifyFinding (fixFinding f who) who = fixFinding f who := by
  simp [verifyFinding, fixFinding, admissible]

/-- A verifier who is not the fixer advances a fixed finding to verified. -/
theorem verifyAdvances (f : Finding) (who : String) (h : f.stage = Stage.fixed)
    (h2 : admissible f.fixer who = true) :
    verifyFinding f who = { f with stage := .verified, verifier := who } := by
  simp [verifyFinding, h, h2]

/-- Only a verified finding is closeable. -/
theorem closedImpliesVerified (f : Finding) (h : findingCloseable f = true) :
    f.stage = Stage.verified := by
  simp only [findingCloseable, Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.1

/-- A process finding closes only if it named an owner, so the fix lands on a capability. -/
theorem processClosedNeedsOwner (f : Finding) (h : findingCloseable f = true)
    (hs : f.scope = Scope.process) : f.owner.isSome = true := by
  simp only [findingCloseable, Bool.and_eq_true, decide_eq_true_eq] at h
  simpa [hs] using h.2

/-- A part or version finding needs no owner to close. -/
theorem partNeedsNoOwner (f : Finding) (h : findingCloseable f = true) (_hs : f.scope = Scope.part) :
    f.stage = Stage.verified := by
  simp only [findingCloseable, Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.1

/-! ## Routing: every finding lands on an owner

A finding is only actionable when it reaches an owner that can change it. Each deliverable kind declares a default
owner; a kind that declares none falls to a declared fallback (the assessment tool itself), so routing never yields no
owner. "Unrouted" is therefore never a resting state: a finding about a kind with no sensor or owner is a registry gap
owned by the tool that holds the registry. -/

/-- The owner a finding routes to: the kind's declared default, else the declared fallback. -/
def routeOwner : Option String → Option String → Option String
  | some o, _ => some o
  | none, fallback => fallback

/-- A kind with a declared default routes to it. -/
theorem routingUsesDefault (o fallback : String) : routeOwner (some o) (some fallback) = some o := rfl

/-- A kind with no declared default routes to the fallback. -/
theorem routingUsesFallback (fallback : String) : routeOwner none (some fallback) = some fallback := rfl

/-- With a declared fallback, routing always yields an owner, whatever the kind declares: no finding is left unrouted. -/
theorem routedHasOwner (kindDefault : Option String) (fallback : String) :
    (routeOwner kindDefault (some fallback)).isSome = true := by
  cases kindDefault <;> rfl

/-! ## Related-work flags: a finding that opens work on another version

A finding on one version can concern another version that shares a feature. That is a *flag*: it opens work on the
target's aspect until the target is independently assessed for it (a confident number) or the owner dismisses it. A
flag carries no score, so it never enters `assess` — it points at work, it is not evidence about the work. -/

/-- Whether a related-work flag still opens work: not dismissed, and the target not yet independently assessed. -/
def flagOpen (dismissed targetConfident : Bool) : Bool := !dismissed && !targetConfident

/-- A flag with no dismissal and no confident target number is open. -/
theorem flagOpenByDefault : flagOpen false false = true := by decide

/-- A dismissal closes a flag whatever the target's number. -/
theorem dismissedFlagCloses (targetConfident : Bool) : flagOpen true targetConfident = false := by
  cases targetConfident <;> rfl

/-- A confident target number closes a flag. -/
theorem assessedFlagCloses (dismissed : Bool) : flagOpen dismissed true = false := by
  cases dismissed <;> rfl

/-- A flag closes only by a dismissal or the target's own confident number. -/
theorem flagClosesOnlyOnDismissalOrEvidence (dismissed targetConfident : Bool)
    (h : flagOpen dismissed targetConfident = false) : dismissed = true ∨ targetConfident = true := by
  cases dismissed <;> cases targetConfident <;> simp_all [flagOpen]

/-- An open flag means the target is neither dismissed nor independently assessed: a provisional number never closes it. -/
theorem openFlagIsUnassessed (dismissed targetConfident : Bool)
    (h : flagOpen dismissed targetConfident = true) : dismissed = false ∧ targetConfident = false := by
  cases dismissed <;> cases targetConfident <;> simp_all [flagOpen]

/-! ## The finding lifecycle: a finding stays open until the owner applies or declines it -/

/-- Where an operator finding stands after the owner answers it. -/
inductive Disposition where
  | opened
  | revising
  | applied
  | declined
  deriving DecidableEq, Repr, BEq

/-- Whether a finding still needs the owner's attention. `opened` and `revising` are open; `applied` and `declined`
close it, so a promise to revise keeps it open until the revision is registered. -/
def dispositionOpen : Disposition → Bool
  | .opened => true
  | .revising => true
  | .applied => false
  | .declined => false

/-- An applied finding is closed. -/
theorem appliedIsClosed : dispositionOpen .applied = false := rfl

/-- A declined finding is closed. -/
theorem declinedIsClosed : dispositionOpen .declined = false := rfl

/-- A promised revision keeps a finding open until the revision lands. -/
theorem revisingStaysOpen : dispositionOpen .revising = true := rfl

/-- A closed finding was applied or declined. -/
theorem closedIsAppliedOrDeclined (d : Disposition) (h : dispositionOpen d = false) :
    d = .applied ∨ d = .declined := by
  cases d <;> simp_all [dispositionOpen]

end Assessment
