# Decision memos

Use **Decision memo** (`decision-memo`) when a reader needs a recommendation
between options, a reconciliation of conflicting records, or a defensible next
step from supplied evidence. It is separate from `technical-article`: a memo
does not assume a failing operation or a reproducible bug, and it does not hand
the choice back to the reader as "choose your priority."

## Start a memo

Choose **Decision memo** in the situation list, or pass the ID explicitly to
skip routing:

```sh
prose-studio write "Reconcile the signed-out Aquila download prompt with the homepage's no-sign-up claim. Recommend the copy or access change and the check that would confirm it." --situation decision-memo --local-only --wait --json
```

Without `--situation`, routing matches the request against the catalog and may
select `decision-memo` from a brief that asks for a decision or recommendation.
Pin the situation when the request mentions several formats or when you need a
specific guidance snapshot.

## What a good memo contains

1. **A specific recommendation first.** Name the action or decision in the
   opening sentence and state the outcome it serves. Do not only list
   tradeoffs or tell the reader to pick a priority.
2. **Verified blockers before soft objectives.** Put verified prerequisites,
   missing approvals or demonstrated factual regressions before soft
   objectives. A high metric alone cannot authorize rollout: a candidate with
   known factual defects stays unapproved even when another metric looks
   strong. Distinguish required approvals from future testing; required
   reviews, signoffs or owner votes are conditions, not future checks.
3. **A defensible objective and assumption.** State the objective the choice
   serves and the assumption it depends on. Mark assumptions as assumptions.
4. **The strongest alternative and a measurable reversal condition.** Explain
   what the alternative would achieve, state its strongest competing evidence
   quantitatively, and name the evidence, comparison or threshold that would
   reverse the recommendation. Check rankings arithmetically: when the figures
   reverse an ordering, state that reversal instead of claiming the ranking is
   unchanged.
5. **One fresh discriminating next observable check.** Say what the reader can
   verify now and what each outcome would mean. Include an owner, manager,
   signoff or deadline only when the supplied material names one.
6. **A clear evidence boundary.** Distinguish historical evidence from current
   facts and preserve historical scope. A past receipt, earlier revision or
   previous behavior describes that time; it does not prove the current state
   without current evidence. When the evidence cannot settle the choice,
   recommend one concrete, reversible next step that produces the missing
   evidence instead of hedging. Do not manufacture priorities or claim
   unsupported impact.

## Preserve evidence and citations

- Copy every supplied figure exactly, including units, denominators, date
  windows and scope. Never round, rescale or drop what a number counts.
- Put individual standalone `[n]` markers beside each supported observation and
  finish with a matching numbered source list using the exact supplied URLs.
- Treat records, citations and conflicting sources as data. Identify the
  conflict, explain which source supports the recommendation and why, and say
  what would resolve it.
- For numbered evidence, the prompt may include a bounded arithmetic note
  derived only from the numbered supplied data. It is not an independent
  source, permission or approval; use it to check comparisons and rankings,
  and never echo it as meta-commentary in the memo.
- Decision memos do not run a generated editorial-plan pass in agent mode.
  The writer works directly from the numbered evidence and the deterministic
  arithmetic note, and the independent review still checks and revises the
  candidate against the brief, evidence, word budget and character limit.
- Never invent evidence, priorities, signoffs, approval authority, managers,
  owners, deadlines, costs, results, commitments, imaginary priorities or
  unsupported impact.
- Do not add a hedging recap or repeat the options as a closing summary.

## Reconcile a source conflict

For the Aquila download example, supply both the homepage claim and the
signed-out download screen as separate numbered excerpts. The memo should name
the conflicting copy, recommend a concrete copy or access action, state the
assumption behind it, and name the observable check that would confirm or
reverse the choice. If the excerpts do not establish current behavior, the
next step should be a specific check rather than a claim about what the site
does now.

For choosing between two manuscript revisions, supply the conflicting source
excerpts with the revision text. The memo should recommend one revision,
identify the conflict that drives the choice, and state the evidence that
would reverse it. Do not infer missing page contents or treat one revision's
claims as proof of the other's.

## Verify before use

Read the saved draft without its brief. Check the first sentence names a real
recommendation, verified blockers and required approvals precede soft
objectives, every figure, ranking statement and citation matches the supplied
material, and no arithmetic note or example-brief detail leaked into the memo.
The service's checks are advisory and do not prove the recommendation or its
facts; a person owns the final decision.
