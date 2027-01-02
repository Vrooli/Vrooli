import Generated
import Tiers

/-! Climb judging (MODEL.md, Climb judging): what a critic is calibrated on, when a work is ready, which anchors and
tiers stay frozen, and that a raised bar is one the best kept version currently fails. Every rule takes the policy
record, so tuning a threshold never needs a re-proof. -/
namespace ResearchModel

/-- The thresholds climb judging reads. The certificate uses `climbPolicy`, the generated constants. -/
structure ClimbPolicy where
  tieWidth : Rat
  seededMin : Nat
  seededRate : Rat
  anchorsMin : Nat
  minComparisons : Nat
  z : Rat

def climbPolicy : ClimbPolicy :=
  { tieWidth := tieWidth, seededMin := seededMin, seededRate := seededRate, anchorsMin := anchorsMin,
    minComparisons := minComparisons, z := wilsonZ }

/-- Every score retains the version, value and scale stated by the judge. -/
abbrev Rating := String × Rat × String

def absoluteScores (ratings : List Rating) : List (String × Rat) :=
  ratings.filterMap fun (v, score, scale) => if scale == "absolute" then some (v, score) else none

def absoluteValues (ratings : List Rating) : List Rat := (absoluteScores ratings).map (·.2)

/-- One critic's scores beside the operator's: our versions, reference items, versions excused by a cited win,
unpublishable (vetoed) versions, versions it gave a win or tie, its wins against a reference that cite no page or
timestamp, seeded defects, whether it judges a `good` reading, and its scores of the lane's above- and
below-anchors. -/
structure Calib where
  operator : List Rating := []
  critic : List Rating := []
  refs : List Rating := []
  excepted : List String := []
  unpublishable : List String := []
  wonBy : List String := []
  uncitedWins : Nat := 0
  seeded : Nat := 0
  seededFound : Nat := 0
  good : Bool := true
  above : List Rating := []
  below : List Rating := []
  deriving Repr

def scoreOf (rows : List (String × Rat)) (v : String) : Option Rat := (rows.find? (·.1 == v)).map (·.2)

/-- Both judges scored both versions against real releases. The operator ordered them by more than a tie. -/
def strictPairs (p : ClimbPolicy) (c : Calib) : List (Rat × Rat) :=
  let op := absoluteScores c.operator
  let scores := absoluteScores c.critic
  op.flatMap fun a => op.filterMap fun b =>
    if p.tieWidth < a.2 - b.2 then
      match scoreOf scores a.1, scoreOf scores b.1 with
      | some x, some y => some (x, y)
      | _, _ => none
    else none

/-- The critic orders every strict operator pair as the operator did (true when there is none). -/
def operatorAgrees (p : ClimbPolicy) (c : Calib) : Bool := (strictPairs p c).all (fun x => decide (x.2 < x.1))

/-- Below-anchors: the scored anchors and every vetoed version the critic scored. -/
def belowAll (c : Calib) : List Rat :=
  absoluteValues c.below ++ c.unpublishable.filterMap (scoreOf (absoluteScores c.critic))

def anchorsEnough (p : ClimbPolicy) (c : Calib) : Bool :=
  decide (p.anchorsMin ≤ (absoluteValues c.above).length) && decide (p.anchorsMin ≤ (belowAll c).length)

/-- Every scored above-anchor scores above every scored below-anchor. -/
def anchorsOrdered (c : Calib) : Bool :=
  (absoluteValues c.above).all fun a => (belowAll c).all fun b => decide (b < a)

/-- Seeded defects: at least `seededMin` faced and at least `seededRate` of them found. -/
def seededOk (p : ClimbPolicy) (c : Calib) : Bool :=
  decide (p.seededMin ≤ c.seeded) && decide (p.seededRate * (c.seeded : Rat) ≤ (c.seededFound : Rat))

/-- The basis, in order: the operator's strict pairs, else enough anchors on each side, else seeded defects. -/
def basisOf (p : ClimbPolicy) (c : Calib) : Option CalibrationBasis :=
  if !(strictPairs p c).isEmpty then some .operator
  else if anchorsEnough p c then some .anchors
  else if 0 < c.seeded then some .seeded
  else none

/-- Seeded defects never calibrate a `good` judge on their own. -/
def basisSuffices (p : ClimbPolicy) (c : Calib) : Bool :=
  match basisOf p c with
  | some .operator | some .anchors => true
  | some .seeded => !c.good && seededOk p c
  | none => false

/-- References stay above ours: every win against a reference cites pages or timestamps, and when the critic
scored reference items, each of our versions scores below every one of them unless a cited win excuses it. -/
def refsAbove (c : Calib) : Bool :=
  let refs := absoluteValues c.refs
  c.uncitedWins == 0 && (absoluteScores c.critic).all fun v =>
    c.excepted.contains v.1 || refs.all (fun r => decide (v.2 < r))

def unpublishableBelow (c : Calib) : Bool :=
  c.unpublishable.all fun u => !c.wonBy.contains u &&
    match scoreOf (absoluteScores c.critic) u with
    | some s => (absoluteValues c.refs).all (fun r => decide (s < r))
    | none => true

/-- Calibrated: a basis that suffices, and no evidence of any kind contradicts the critic. -/
def calibratedBy (p : ClimbPolicy) (c : Calib) : Bool :=
  basisSuffices p c && operatorAgrees p c && anchorsOrdered c && refsAbove c && unpublishableBelow c

def calibrated (c : Calib) : Bool := calibratedBy climbPolicy c

/-- A judge's verdicts count when it is not a critic or its critic is calibrated. -/
def judgeOk (isCritic : Bool) (c : Calib) : Bool := !isCritic || calibrated c

/-- One work (deliverable) of a climb: its newest kept version and that version's blind comparisons against
the current tier; a tie counts as half a win. -/
structure Work where
  candidate : Option String
  wins : Rat
  comparisons : Nat
  critical : Nat
  deriving Repr

/-- The Wilson lower bound of `wins / n` at `z` is at least `bar`, decided by the squared rational inequality:
with Z = z², a = wins + Z/2 − bar·(n + Z), the bound holds iff a ≥ 0 and Z·(wins·(n − wins)/n + Z/4) ≤ a². -/
def lowerBoundMeets (z bar wins : Rat) (n : Nat) : Bool :=
  let zz := z * z
  let a := wins + zz / 2 - bar * ((n : Rat) + zz)
  decide (0 ≤ a) && decide (zz * (wins * ((n : Rat) - wins) / (n : Rat) + zz / 4) ≤ a * a)

/-- A work is ready: a trusted judge, at least `minComparisons` comparisons, no critical defect, a Wilson lower
bound at the bar, and a candidate the operator did not call unpublishable. -/
def workReadyBy (p : ClimbPolicy) (isCritic : Bool) (c : Calib) (target : Rat) (w : Work) : Bool :=
  match w.candidate with
  | none => false
  | some v => (!isCritic || calibratedBy p c) && !c.unpublishable.contains v &&
      decide (p.minComparisons ≤ w.comparisons) && w.critical == 0 && lowerBoundMeets p.z target w.wins w.comparisons

def workReady (isCritic : Bool) (c : Calib) (target : Rat) (w : Work) : Bool :=
  workReadyBy climbPolicy isCritic c target w

/-- The climb reached its target tier: the bar is met at the target tier or above it. -/
def targetMet (barMet : Bool) (tier target : Option Nat) : Bool :=
  match tier, target with
  | some t, some g => barMet && decide (g ≤ t)
  | _, _ => false

/-- A frozen anchor: its lane, side and whether its local copy exists. -/
structure AnchorRow where
  id : String
  lane : String
  above : Bool
  acquired : Bool
  deriving DecidableEq, Repr

/-- Every anchor of the previous status is still there with its lane and side. -/
def anchorsKept (previous current : List AnchorRow) : Bool :=
  previous.all fun a => current.any fun c => c.id == a.id && c.lane == a.lane && c.above == a.above

def anchorsAcquired (anchors : List AnchorRow) : Bool := anchors.all (·.acquired)

/-- The evidence for one newly frozen tier: the best kept version's recorded blind wins against it, out of its
comparisons, and the workstream's bar. -/
structure RaiseRow where
  lane : String
  tier : Nat
  wins : Rat
  comparisons : Nat
  bar : Rat
  deriving Repr

/-- We currently fail it: enough comparisons and a win rate below the bar. -/
def harder (p : ClimbPolicy) (r : RaiseRow) : Bool :=
  decide (p.minComparisons ≤ r.comparisons) && decide (r.wins < r.bar * (r.comparisons : Rat))

/-- A tier frozen since the previous status raises a lane's bar only with evidence that we fail it; a lane's first
tier sets the bar and needs none. -/
def raiseValid (p : ClimbPolicy) (previous : List TierRow) (raises : List RaiseRow) (t : TierRow) : Bool :=
  previous.any (sameTier t) || level previous t.lane == 0 ||
    (!(raises.filter fun r => r.lane == t.lane && r.tier == t.tier).isEmpty &&
      (raises.filter fun r => r.lane == t.lane && r.tier == t.tier).all (harder p))

def raisesValid (p : ClimbPolicy) (previous current : List TierRow) (raises : List RaiseRow) : Bool :=
  current.all (raiseValid p previous raises)

/-- A version the operator called unpublishable is never ready. -/
theorem unpublishableNeverReady (isCritic : Bool) (c : Calib) (target : Rat) (w : Work) (v : String)
    (cand : w.candidate = some v) (unpub : c.unpublishable.contains v = true) :
    workReady isCritic c target w = false := by
  have mem : v ∈ c.unpublishable := by simpa using unpub
  simp [workReady, workReadyBy, cand, mem]

/-- Without the operator's strict pairs, a `good` critic is calibrated only on at least `anchorsMin` scored anchors
on each side, every above-anchor scored over every below-anchor. -/
theorem anchorsGateGood (p : ClimbPolicy) (c : Calib) (good : c.good = true)
    (noPairs : (strictPairs p c).isEmpty = true) (cal : calibratedBy p c = true) :
    p.anchorsMin ≤ (absoluteValues c.above).length ∧ p.anchorsMin ≤ (belowAll c).length ∧ anchorsOrdered c = true := by
  simp only [calibratedBy, Bool.and_eq_true] at cal
  obtain ⟨⟨⟨⟨suff, _⟩, ordered⟩, _⟩, _⟩ := cal
  unfold basisSuffices basisOf at suff
  simp only [noPairs, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at suff
  cases enough : anchorsEnough p c
  · simp only [enough, Bool.false_eq_true, ↓reduceIte] at suff
    split at suff <;> simp_all
  · simp only [anchorsEnough, Bool.and_eq_true, decide_eq_true_eq] at enough
    exact ⟨enough.1, enough.2, ordered⟩

/-- The operator outranks everything: a strict pair the critic contradicts leaves it uncalibrated, whatever the
anchors or seeded defects say. -/
theorem operatorOutranks (p : ClimbPolicy) (c : Calib) (x : Rat × Rat) (mem : x ∈ strictPairs p c)
    (contradicts : ¬ x.2 < x.1) : calibratedBy p c = false := by
  have : operatorAgrees p c = false := by
    simp only [operatorAgrees, List.all_eq_false]
    exact ⟨x, mem, by simp [contradicts]⟩
  simp [calibratedBy, this]

/-- A critic that gave any win or tie to a vetoed version is uncalibrated. -/
theorem vetoUncalibrates (p : ClimbPolicy) (c : Calib) (v : String) (vetoed : v ∈ c.unpublishable)
    (won : c.wonBy.contains v = true) : calibratedBy p c = false := by
  have : unpublishableBelow c = false := by
    simp only [unpublishableBelow, List.all_eq_false]
    have w : v ∈ c.wonBy := by simpa using won
    exact ⟨v, vetoed, by simp [w]⟩
  simp [calibratedBy, this]

/-- Ready implies the Wilson lower bound of the blind win rate is at the bar. -/
theorem readyImpliesLowerBound (p : ClimbPolicy) (isCritic : Bool) (c : Calib) (target : Rat) (w : Work)
    (ready : workReadyBy p isCritic c target w = true) : lowerBoundMeets p.z target w.wins w.comparisons = true := by
  unfold workReadyBy at ready
  split at ready
  · simp at ready
  · simp only [Bool.and_eq_true] at ready
    exact ready.2

/-- A raised bar is harder: every tier frozen since the previous status in a lane that already had a bar comes
with the best kept version's recorded blind comparisons against it, enough of them, at a win rate below the bar. -/
theorem raiseIsHarder (p : ClimbPolicy) (previous current : List TierRow) (raises : List RaiseRow)
    (valid : raisesValid p previous current raises = true) (t : TierRow) (mem : t ∈ current)
    (new : previous.any (sameTier t) = false) (raised : level previous t.lane ≠ 0) :
    ∃ r ∈ raises, r.lane = t.lane ∧ r.tier = t.tier ∧ p.minComparisons ≤ r.comparisons ∧
      r.wins < r.bar * (r.comparisons : Rat) := by
  have h := List.all_eq_true.mp valid t mem
  have hl : (level previous t.lane == 0) = false := by simpa using raised
  simp only [raiseValid, new, hl, Bool.false_or, Bool.and_eq_true] at h
  obtain ⟨nonempty, all⟩ := h
  cases hf : raises.filter (fun r => r.lane == t.lane && r.tier == t.tier) with
  | nil => rw [hf] at nonempty; simp at nonempty
  | cons r rest =>
    have rmem : r ∈ raises.filter (fun r => r.lane == t.lane && r.tier == t.tier) := by
      rw [hf]; exact List.mem_cons_self
    have hr := List.all_eq_true.mp all r rmem
    obtain ⟨rin, same⟩ := List.mem_filter.mp rmem
    simp only [Bool.and_eq_true, beq_iff_eq] at same
    simp only [harder, Bool.and_eq_true, decide_eq_true_eq] at hr
    exact ⟨r, rin, same.1, same.2, hr.1, hr.2⟩

end ResearchModel
