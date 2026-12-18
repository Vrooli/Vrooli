import Generated

/-! Closure (SPEC §7, lane L7): going → proving → asking → the operator decides. Entry is re-derived per row in
`Workstream.lean` (`entryHolds`); this module owns the packet, freshness, ask and decision rules over the facts
`closure.py` extracts. Times are Unix seconds. The policy (`askDays`, `pushShare`) is part of the facts, so every
theorem holds for any policy. -/
namespace ResearchModel

/-- A proof packet: its hash, when it was built, how many events the workstream had then, and whether it was asked. -/
structure PacketFact where
  hash : String
  builtAt : Nat
  eventsAtBuild : Nat
  complete : Bool
  gatesPass : Bool
  askedAt : Option Nat := none
  deriving Repr

/-- The operator's applied decide: the packet it names and the workstream's events up to the decide. -/
structure DecisionFact where
  hash : String
  choice : DecideChoice
  decidedAt : Nat
  eventsAtDecide : Nat
  newestAtDecide : Nat
  hasTarget : Bool := false
  packet : PacketFact
  superseded : Bool := false
  deriving Repr

/-- A workstream's closure facts as closure.py summarises them. -/
structure ClosureFacts where
  targetMet : Bool := false
  ceiling : Bool := false
  routeExhausted : Bool := false
  capReached : Bool := false
  beforeUntil : Bool := false
  packet : Option PacketFact := none
  eventsNow : Nat := 0
  newestAt : Nat := 0
  decision : Option DecisionFact := none
  wasTerminal : Bool := false
  now : Nat := 0
  askDays : Nat := askDefaultDays
  pushShare : Rat := askPushShare
  claimed : Option Closure := some .going
  claimedShare : Option Rat := none
  claimedDefaulted : Bool := false
  deriving Repr

/-- Fresh: no event of the workstream after the packet, and none added with an older time. -/
def fresh (c : ClosureFacts) (p : PacketFact) : Bool :=
  c.eventsNow == p.eventsAtBuild && decide (c.newestAt ≤ p.builtAt)

/-- The state when the workstream is live: entry false is going; a missing or stale packet is proving; a fresh
packet with a failing gate is going; a fresh, complete, asked packet is asking. -/
def closureOf (entry : Bool) (c : ClosureFacts) : Closure :=
  if !entry then .going else
  match c.packet with
  | none => .proving
  | some p =>
    if !fresh c p then .proving
    else if !p.gatesPass then .going
    else if p.complete && p.askedAt.isSome then .asking
    else .proving

/-- The ask's default (continue at the share) applies `askDays` after it was asked. It is never terminal. -/
def defaultedOf (c : ClosureFacts) : Bool :=
  match c.packet with
  | some { askedAt := some a, .. } => decide (a + c.askDays * 86400 ≤ c.now)
  | _ => false

/-- A decide counts only on the packet it names, while that packet was the newest and fresh; landing or handing
over also needs a complete packet whose gates pass. -/
def decisionFresh (d : DecisionFact) : Bool :=
  d.hash == d.packet.hash && !d.superseded && decide (d.packet.builtAt ≤ d.decidedAt) &&
    d.eventsAtDecide == d.packet.eventsAtBuild && decide (d.newestAtDecide ≤ d.packet.builtAt) &&
    (d.choice == .abandon || d.choice == .continue || (d.packet.complete && d.packet.gatesPass))

/-- The Decided state a decide makes: its choice's, or declined when a proposal is abandoned. -/
def decidedFor (d : DecisionFact) (x : Decided) : Bool :=
  x == d.choice.decided || (d.choice == .abandon && x == .declined)

/-- A terminal Decided state was already terminal before closure, or is what a fresh decide made. -/
def terminalJustified (decided : Decided) (c : ClosureFacts) : Bool :=
  !decided.terminal || c.wasTerminal ||
    match c.decision with
    | some d => decisionFresh d && d.choice != .continue && decidedFor d decided
    | none => false

/-- Internal consistency of the facts, checked by the certificate for every row. -/
def closureValid (c : ClosureFacts) : Bool :=
  match c.decision with
  | some d => decisionFresh d && (d.choice != .continue || d.hasTarget)
  | none => true

/-- What `terminalJustified` guarantees: terminal only when terminal before closure, or by a fresh decide on the
packet whose hash it names. -/
theorem terminalJustifiedSound (decided : Decided) (c : ClosureFacts) (j : terminalJustified decided c = true)
    (term : decided.terminal = true) :
    c.wasTerminal = true ∨ ∃ d, c.decision = some d ∧ decisionFresh d = true ∧ d.hash = d.packet.hash ∧
      d.choice ≠ .continue ∧ decidedFor d decided = true := by
  unfold terminalJustified at j
  cases w : c.wasTerminal
  · right
    cases hd : c.decision with
    | none => simp [hd, w, term] at j
    | some d =>
      rw [hd] at j
      simp only [w, term, Bool.not_true, Bool.false_or, Bool.and_eq_true] at j
      obtain ⟨⟨f, nc⟩, df⟩ := j
      have hh : d.hash = d.packet.hash := by
        have f' := f
        unfold decisionFresh at f'
        simp only [Bool.and_eq_true, beq_iff_eq] at f'
        exact f'.1.1.1.1.1
      exact ⟨d, rfl, f, hh, by simpa [bne_iff_ne] using nc, df⟩
  · exact Or.inl rfl

theorem freshAsking (entry : Bool) (c : ClosureFacts) (h : closureOf entry c = .asking) :
    ∃ p, c.packet = some p ∧ fresh c p = true ∧ p.complete = true ∧ p.gatesPass = true ∧ p.askedAt.isSome = true := by
  unfold closureOf at h
  cases entry <;> simp at h
  cases hp : c.packet with
  | none => simp [hp] at h
  | some p =>
    simp only [hp] at h
    cases hf : fresh c p <;> cases hg : p.gatesPass <;> cases hc : p.complete <;> cases ha : p.askedAt.isSome <;>
      simp_all

/-- A stale packet re-enters proving while the entry holds. -/
theorem staleReentersProving (c : ClosureFacts) (p : PacketFact) (hp : c.packet = some p)
    (stale : fresh c p = false) : closureOf true c = .proving := by
  simp [closureOf, hp, stale]

/-- Not entered is going, whatever the packet says. -/
theorem noEntryGoing (c : ClosureFacts) : closureOf false c = .going := by
  simp [closureOf]

end ResearchModel
