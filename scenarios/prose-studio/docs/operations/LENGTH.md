# Length targets and bounded repair

Prose Studio enforces an unambiguous whole-piece word target for long-form
situations (`novel-chapter`, `research-essay`, `technical-article` and
`decision-memo`). Passage edits and timed narration are excluded because they
carry their own budgets.

## Supported targets

- Explicit ranges such as `900–1,200 words`, `500 to 600 words` or
  `roughly 900-1200 words` keep the exact stated band. The floor must be at
  least 500 words.
- Approximate counts such as `roughly 500 words`, `about 800 words`,
  `approximately 1,000-word article`, `~400 words` and `500 words or so` map
  to a band of ten percent either side of the stated number
  (`roughly 500 words` becomes 450–550). Counts below 100 words are ignored.
- Two or more separate length requests in one brief are ambiguous and are not
  enforced. A brief with an explicit range uses that range even when another
  approximate phrase appears.

## What happens on a miss

When a draft misses its band, a local-only run receives at most two complete
rewrite attempts. Each candidate must stay within the supplied examples and
novel contract. A candidate is kept only when it moves closer to the band (or
restores the novel contract at the same distance). Attempts and outcomes are
recorded in `Run.LengthRepair` with kind `length`. Remote routes never start a
length repair because it is extra generation with a cost.

If the draft is still outside the band after the bounded attempts, the saved
run keeps the closest candidate and returns an error naming the received and
requested word counts. A technical article's repair instruction asks for an
operational opening, practical explanations of each supplied distinction,
exact supplied commands and flags, the requested heading and checklist items,
and no generic preamble or filler.

A decision memo uses the same bounded local repair and keeps the citation guard:
a candidate that drops a source marker or introduces a new citation conflict is
rejected and the closest valid draft is retained. Its repair and failure advice
stay memo-specific: the recommendation, explicit objective and assumption,
strongest alternative, measurable reversal condition, next observable check,
supplied figures and `[n]` citations. Memo repairs never use essay or fiction
expansion instructions. When short, add decision-relevant detail the brief
supports; when long, trim repeated rationale and secondary background while
preserving the recommendation, figures, citations and reversal condition.

## Technical article guidance

The `technical-article` situation library guidance also tells the writer to
open with the concrete failure, decision or operation the reader faces rather
than a generic preamble. It requires supplied commands and flags to be copied
exactly in code formatting, every supplied point to be covered, and requested
checklists to list concrete evidence to verify.

## Related code and tests

- `api/internal/prose/length.go`: target parsing, repair loop and logging.
- `api/internal/prose/length_approx_test.go`: approximate target and repair
  regressions.
- `api/internal/prose/length_memo_test.go`: decision memo target, repair,
  advice and citation-guard regressions.
- `api/internal/prose/library/technical-article.json`: technical article
  guidance.

Run focused tests from `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/prose -run 'TestWordRange|TestRepairBounded|TestApproximate|TestTechnicalArticleGuidance|TestDecisionMemo'
```
