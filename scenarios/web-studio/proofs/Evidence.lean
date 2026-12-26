-- Abstract specification of resource_evidence and the confirmed-use join.
namespace WebStudio
inductive Context where | work | showcase deriving DecidableEq
inductive Source where | ai | operator deriving DecidableEq
structure Target where
  context : Context
  version : String
  snapshot : String
  kind : String
  resource : String
  revision : String
  deriving DecidableEq
structure Key where
  target : Target
  source : Source
  deriving DecidableEq
structure Ratings where
  fidelity : Option (Fin 5)
  execution : Option (Fin 5)
  effectiveness : Option (Fin 5)
  reliability : Option (Fin 5)
abbrev Ledger := Key → Option Ratings
def put (l : Ledger) (k : Key) (r : Ratings) : Ledger :=
  fun q => if q = k then some r else l q
def visible (confirmed : Target → Bool) (l : Ledger) (k : Key) :=
  if confirmed k.target then l k else none

theorem retry (l : Ledger) (k : Key) (r s : Ratings) :
    put (put l k r) k s = put l k s := by
  funext q
  by_cases h : q = k <;> simp [put,h]
theorem isolated (l : Ledger) (k q : Key) (r : Ratings)
    (h : q.target.revision ≠ k.target.revision ∨ q.source ≠ k.source ∨
         q.target.context ≠ k.target.context ∨ q.target.snapshot ≠ k.target.snapshot ∨
         q.target.version ≠ k.target.version ∨ q.target.resource ≠ k.target.resource ∨
         q.target.kind ≠ k.target.kind) : put l k r q = l q := by
  have ne : q ≠ k := by intro e; subst q; simp at h
  simp [put, ne]
theorem withdrawn (c : Target → Bool) (l : Ledger) (k : Key)
    (h : c k.target = false) : visible c l k = none := by simp [visible,h]
theorem absent (l : Ledger) (k : Key) (r : Ratings) (h : r.fidelity = none) :
    (put l k r k).bind Ratings.fidelity = none := by simp [put,h]
end WebStudio

namespace WebStudio
-- One fixed kind, resource revision, dimension and source. Keys in this map
-- are distinct work identifiers, with the latest observation for each work.
abbrev WorkVotes := String → Option (Fin 5)
def supports (v : WorkVotes) (w : String) : Prop :=
  ∃ n, v w = some n ∧ n.val ≥ 3
def repeated (v : WorkVotes) : Prop :=
  (∃ a b, a ≠ b ∧ supports v a ∧ supports v b) ∧
  (∀ w n, v w = some n → n.val ≥ 3)
theorem noSupportForMissing (v : WorkVotes) (w : String) (h : v w = none) :
    ¬ supports v w := by simp [supports,h]
theorem oneWorkInsufficient (v : WorkVotes) (x : String)
    (only : ∀ w, w ≠ x → v w = none) : ¬ repeated v := by
  rintro ⟨⟨a,b,ne,ha,hb⟩,_⟩
  have eq : a = x := by
    apply Classical.byContradiction
    intro bad
    exact noSupportForMissing v a (only a bad) ha
  exact noSupportForMissing v b (only b (by rw [← eq]; exact Ne.symm ne)) hb
theorem contraryObservation (v : WorkVotes) (w : String) (n : Fin 5)
    (h : v w = some n) (low : n.val < 3) : ¬ repeated v :=
  fun r => Nat.not_le_of_lt low (r.2 w n h)
end WebStudio
