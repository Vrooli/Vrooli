/- A preliminary specification for one outbound command. This model is not a
   provider adapter, authorization service, or proof about the implementation. -/
namespace MailSend

structure Snapshot where
  account : String
  digest : String
  deriving DecidableEq, Repr

inductive State where
  | draft (content : Snapshot)
  | approved (content : Snapshot)
  | submitting (content : Snapshot)
  | uncertain (content : Snapshot)
  | sent (content : Snapshot)
  deriving DecidableEq, Repr

/-- The approval owner must authenticate `approve`; this model only describes
    the resulting transitions. An edit always drops the prior approval. -/
inductive Step : State → State → Prop where
  | editDraft (old new : Snapshot) : Step (.draft old) (.draft new)
  | editApproved (old new : Snapshot) : Step (.approved old) (.draft new)
  | approve (s : Snapshot) : Step (.draft s) (.approved s)
  | submit (s : Snapshot) : Step (.approved s) (.submitting s)
  | acknowledged (s : Snapshot) : Step (.submitting s) (.sent s)
  | timeout (s : Snapshot) : Step (.submitting s) (.uncertain s)
  | foundSent (s : Snapshot) : Step (.uncertain s) (.sent s)
  /- Only conclusive provider evidence of non-delivery permits another submit.
     Ambiguous search results must not instantiate this transition. -/
  | confirmedAbsent (s : Snapshot) : Step (.uncertain s) (.approved s)

theorem submit_requires_exact_approval {before : State} {s : Snapshot}
    (h : Step before (.submitting s)) : before = .approved s := by
  cases h
  rfl

theorem uncertain_cannot_submit {s t : Snapshot} :
    ¬ Step (.uncertain s) (.submitting t) := by
  intro h
  cases h

theorem edit_invalidates_approval {s t : Snapshot} :
    Step (.approved s) (.draft t) := Step.editApproved s t

theorem sent_is_terminal {s : Snapshot} {next : State} :
    ¬ Step (.sent s) next := by
  intro h
  cases h

end MailSend
