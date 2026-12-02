import Std

/- The numeric projection of public-evidence-v12. Catalog and provenance
   validation supply eligibleFacts; this model does not attest those facts.
   The executable replay also models the final catalog ID tie-break. -/
namespace AudioShortlist

structure Key where
  quality : Nat
  disk : Nat

def eligible (eligibleFacts : Prop) (qualityCap diskCap : Nat) (key : Key) : Prop :=
  eligibleFacts ∧ key.quality ≤ qualityCap ∧ 0 < key.disk ∧ key.disk ≤ diskCap

instance (facts : Prop) [Decidable facts] (qualityCap diskCap : Nat) (key : Key) :
    Decidable (eligible facts qualityCap diskCap key) := by
  unfold eligible
  infer_instance

def precedes (a b : Key) : Prop :=
  a.quality < b.quality ∨ (a.quality = b.quality ∧ a.disk < b.disk)

theorem dominates_precedes {a b : Key}
    (quality : a.quality ≤ b.quality) (_disk : a.disk ≤ b.disk)
    (strict : a.quality < b.quality ∨ a.disk < b.disk) : precedes a b := by
  unfold precedes
  rcases strict with h | h
  · exact Or.inl h
  · by_cases equal : a.quality = b.quality
    · exact Or.inr ⟨equal, h⟩
    · exact Or.inl (by omega)

theorem precedes_asymmetric {a b : Key} (h : precedes a b) : ¬ precedes b a := by
  unfold precedes at *
  omega

theorem ranked_member_eligible {facts : Key → Prop} {keys : List Key}
    {qualityCap diskCap : Nat} {key : Key}
    [gate : DecidablePred (fun k => eligible (facts k) qualityCap diskCap k)]
    (h : key ∈ keys.filter (fun k => decide (eligible (facts k) qualityCap diskCap k))) :
    eligible (facts key) qualityCap diskCap key := by
  exact of_decide_eq_true (List.mem_filter.mp h).2

theorem owner_floor_le_effective (submitted ownerFloor : Nat) :
    ownerFloor ≤ max submitted ownerFloor := by omega

theorem below_owner_floor_excludes (submitted ownerFloor budget : Nat)
    (h : budget < ownerFloor) : ¬ max submitted ownerFloor ≤ budget := by omega

structure ReplayCandidate where
  id : String
  quality : Nat
  submitted : Nat
  ownerFloor : Nat
  guards : List (Option Nat × Nat)

def ReplayCandidate.key (row : ReplayCandidate) : Key :=
  ⟨row.quality, max row.submitted row.ownerFloor⟩

def rankLE (a b : ReplayCandidate) : Prop :=
  a.key.quality < b.key.quality ∨
    (a.key.quality = b.key.quality ∧ (a.key.disk < b.key.disk ∨
      (a.key.disk = b.key.disk ∧ a.id ≤ b.id)))

instance (a b : ReplayCandidate) : Decidable (rankLE a b) := by
  unfold rankLE
  infer_instance

theorem equal_keys_order_by_id {a b : ReplayCandidate}
    (quality : a.key.quality = b.key.quality) (disk : a.key.disk = b.key.disk) :
    rankLE a b ↔ a.id ≤ b.id := by
  simp [rankLE, quality, disk]

def guardsPass (row : ReplayCandidate) : Bool :=
  row.guards.all fun (cost, limit) =>
    match cost with
    | none => false
    | some value => decide (value ≤ limit)

def replayRank (qualityCap diskCap : Nat) (rows : List ReplayCandidate) :
    List ReplayCandidate :=
  (rows.filter fun row => decide (eligible (guardsPass row = true) qualityCap diskCap row.key)).mergeSort
    fun a b => decide (rankLE a b)

theorem replay_member_eligible {qualityCap diskCap : Nat} {rows : List ReplayCandidate}
    {row : ReplayCandidate} (h : row ∈ replayRank qualityCap diskCap rows) :
    eligible (guardsPass row = true) qualityCap diskCap row.key := by
  unfold replayRank at h
  exact of_decide_eq_true (List.mem_filter.mp (List.mem_mergeSort.mp h)).2

def parseGuard (token : String) : Except String (Option Nat × Nat) := do
  match token.splitOn "/" with
  | [cost, ceiling] =>
    let some limit := ceiling.toNat? | throw "invalid guard ceiling"
    if cost == "-" then
      return (none, limit)
    let some value := cost.toNat? | throw "invalid guard cost"
    return (some value, limit)
  | _ => throw "expected cost/ceiling or -/ceiling"

def parseCandidate (line : String) : Except String ReplayCandidate := do
  match line.splitOn ":" with
  | id :: quality :: submitted :: ownerFloor :: guards =>
    let some q := quality.toNat? | throw "invalid quality cost"
    let some disk := submitted.toNat? | throw "invalid submitted disk bound"
    let some owner := ownerFloor.toNat? | throw "invalid owner disk bound"
    if id.isEmpty then throw "empty model ID"
    return ⟨id, q, disk, owner, ← guards.mapM parseGuard⟩
  | _ => throw "expected model-id:quality:submitted:owner-floor"

end AudioShortlist

-- Replay inputs are the rows that passed Go's nonnumeric evidence checks.
-- The executable specification applies its own numeric gates and ordering.
def main (args : List String) : IO Unit := do
  match args with
  | qualityCap :: diskCap :: inputs =>
    let some quality := qualityCap.toNat? | throw (IO.userError "invalid quality ceiling")
    let some disk := diskCap.toNat? | throw (IO.userError "invalid disk ceiling")
    let rows ← match inputs.mapM AudioShortlist.parseCandidate with
      | .ok rows => pure rows
      | .error message => throw (IO.userError message)
    let ids := rows.map (·.id)
    if ids.eraseDups.length != ids.length then
      throw (IO.userError "duplicate model ID")
    for row in AudioShortlist.replayRank quality disk rows do
      IO.println s!"{row.id}:{row.key.disk}"
  | _ => throw (IO.userError "expected quality-ceiling disk-budget [model-id:quality:submitted:owner-floor ...]")
