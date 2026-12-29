-- Specification of the join and promotion gates in QualityLedger.trust.
namespace BookStudio

structure Skill where
  id : String
  revision : String
  deriving DecidableEq

structure Review where
  edition : String
  facet : String
  score : Fin 11
  calibrated : Bool

-- Applied contains explicit use only, excluding launchpad suggestions.
def credit (applied : String → Skill → Bool) (supports : Skill → String → Bool)
    (skill : Skill) (r : Review) : Option (Fin 11) :=
  if applied r.edition skill && supports skill r.facet && r.calibrated
  then some r.score else none

theorem credit_requires_use_and_scope (a s k r n)
    (h : credit a s k r = some n) :
    a r.edition k = true ∧ s k r.facet = true ∧ r.calibrated = true := by
  simp [credit] at h
  exact ⟨h.1.1.1, h.1.1.2, h.1.2⟩

theorem cover_cannot_rate_interior (a s k r)
    (h : s k "cover" = false) (f : r.facet = "cover") :
    credit a s k r = none := by simp [credit, f, h]

structure Evidence where
  editions : Nat
  passed : Nat
  blockers : Nat
  ratedBriefs : Nat
  calibratedCount : Nat
  calibratedTotal : Nat

-- Whole-point ratings and shipped thresholds in config/quality.json.
def verified (e : Evidence) : Prop :=
  2 ≤ e.editions ∧ e.passed = e.editions ∧ e.blockers = 0 ∧
  2 ≤ e.ratedBriefs ∧ 1 ≤ e.calibratedCount ∧ 7 * e.calibratedCount ≤ e.calibratedTotal

theorem repeated_brief_insufficient (e : Evidence) (h : e.ratedBriefs ≤ 1) :
    ¬ verified e := by unfold verified; omega

theorem audit_or_blocker_veto (e : Evidence)
    (h : e.passed < e.editions ∨ e.blockers > 0) :
    ¬ verified e := by unfold verified; omega

theorem low_mean_veto (e : Evidence)
    (h : e.calibratedTotal < 7 * e.calibratedCount) :
    ¬ verified e := by unfold verified; omega
end BookStudio
