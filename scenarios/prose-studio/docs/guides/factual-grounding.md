# Check claims against citations

For a research run, Studio records the passages returned by Web Search. Use the saved run to review the generated drafts and the current brief to review later edits.

## Request a research draft

```sh
# a research question (web-search finds and pins passages)
prose-studio write "Explain the Riemann hypothesis for a general technical reader."  --situation article --research-query "Riemann hypothesis statement and significance"  --count 1 --wait --json

# or exact sources (up to four). Use this when a broad query cannot be established.
prose-studio write "Explain what the Riemann hypothesis says and distinguish the statement from a proof." --situation article  --source-url "https://en.wikipedia.org/wiki/Riemann_hypothesis" --count 1 --wait --json
```

If the search service returns `evidence_requirements_unmet`, read `evidence.recovery`. Supply an exact address or revise the question. Studio stops that research request when it cannot retrieve the required evidence.

## Read a saved finding

Open **Sources → Original evidence** and expand the draft number. In the run response, `evidence.citations` holds retrieved sources. The outer list in `grounding` follows draft order. Citation numbers start at one.

Consider a controlled example. The excerpt says “Checkout recovered 12% of interrupted orders. Billing recovered 72% of pending charges.” A draft swaps the rates.

```json
{
  "grounding": [[{
    "text": "Checkout recovered 72% of interrupted orders [1]",
    "citations": [1],
    "supported": false,
    "reason": "Check wording, figures and negation against source [1]"
  }]]
}
```

For the lexical check, each cited excerpt needs a sentence with at least three shared distinctive terms, the claim’s figures and a matching first negation. The billing sentence has the number but describes different transactions. A title, URL or reference number alone cannot supply the missing evidence. When a saved claim lacks a marker, the check looks for matching wording in any supplied excerpt. With no sources the saved grounding review is absent.

Before accepting a lexical match, Studio also checks the wording against that matching sentence for explicit `from … to …` comparisons (including arrow forms), nearby English or symbolic units and direction words such as rose or fell. A reversed order, changed unit or opposite direction returns the claim for manual review with a reason naming the comparison order, unit or direction and the source citation. The reason asks you to check the passage; it does not assert that the claim is false or rewrite it. Accurate copies, straightforward subsets and independently reordered unambiguous facts can still pass.

One observed case does not prove a general outcome. If the source says “One retry recovered an interrupted order,” the draft “Checkout recovers interrupted orders” repeats the wording yet widens a single result into general behavior. A passing example, test run or local review note cannot establish a rate, guarantee or universal case. Check the claim’s scope against what the evidence actually shows.

## Recheck the current text

Attach the relevant passage under **Brief** and put its number in the draft. Open **Checks → Facts**. Follow the [numbering and revision procedure](studio-v5.md#recheck-a-citation-after-editing). The inspection endpoint accepts optional `source` text alongside `text` and returns `citationChecks` for flagged numbered claims. A check identifies the sentence and its zero-based UTF-16 offset in the submitted text. External detectors receive only the draft when explicitly selected.

Read the excerpt in context and check the actor, event, date, denominator and units. The local semantic review can still miss a reversed relationship, unit or other change that it cannot parse, and accurate paraphrases may trigger warnings. Some English sentences inferring equivalence from a nonsignificant difference trigger an additional reminder to inspect the study design. A quiet panel, a detector score or a `supported` value cannot establish accuracy. Include the reader’s citations in the manuscript before exporting.

## Automatic rewrite regression guard

When Studio automatically accepts a review, length repair, character repair or technical expansion for a non-fiction draft, it compares the new text with the earlier draft before replacing it. The guard reuses the local citation checks against real research evidence or numbered brief context, including numbered context for technical articles. It keeps the earlier draft when the rewrite newly conflicts with a cited source (for example, reversing a rate, changing a unit, swapping subjects or trading one cited source for another with the same issue count), drops a citation marker while retaining the cited claim, or adds an unsupported blanket absence claim to a technical article. It also keeps the earlier clean draft over one that introduces a known redaction or leaked placeholder, and never prefers an earlier draft that already contains a known redaction or leak. Rejections appear in the repair log with a generic reason and no quoted draft or source text.

The guard is deliberately narrow. It applies only to full non-fiction drafts, not scoped passage edits or fiction. It checks explicit numbered citations and supplied evidence; edits to uncited prose, removal of redundant or unsupported claims, supported rewrites and changes to non-source syntax such as array indexes, links or code markers are not treated as regressions. Fenced and inline code are ignored. Like the lexical checks above, it is fallible: it can miss a regression it cannot parse and a passing guard does not prove the surviving text is accurate.

## Timed scripts and privacy

Timed scripts keep every requested caveat, technical term, condition, privacy boundary, consent statement and identity disclosure in speech or in on-screen text and captions. A tight spoken budget is not a reason to drop them. Every visual direction, action, caption and spoken line must describe only behavior, UI and states present in the supplied brief or material. Never invent a screen recording, click, prompt, system response or timestamp. When the brief gives an explicit list of items, controls or exclusions, keep every item with its exact wording and scope across the beats instead of merging or dropping it.

Give each spoken line one plain `Speech:` or `Host:` label, not a bracketed form such as `[Speech]:` or a nested label. Only the words after the label count toward spoken limits. Beat ranges must be contiguous, start at `0:00` and cover the requested runtime. Final spoken limits use the 2.7 words per second ceiling. If the brief asks for a closing action or CTA, put that single requested action alone on the final text line as `Closing action: ...` and add no unrequested CTA.

## Technical article repair

For a local technical article in agent mode, claim review compares totals, operands, units and boundary positions against the original source. It returns fallible questions rather than facts. Check each objection against the source and correct or remove anything the source cannot establish.

A short local technical article can be lengthened by appending small prose passages of up to 80 words each to existing non-closing sections or paragraphs, up to eight increments. The repair requires supplied context, evidence or material, not just the brief. It leaves code, tables, lists and closing sections alone and preserves surrounding text. If the target length still cannot be met, the run saves the attempt and returns a length error.

## Local review boundaries

Extra review and cold-read calls run only when the request is explicitly local. Technical claim review also requires agent mode and an unedited technical article request. Source-editor review applies to grounded local social posts and timed scripts. A standalone social post local run without source uses a blind reader whose observations are never evidence. Targeted passage edits do not get the standalone post or source-editor review. Feedback from the source editor and cold reader is fallible observation, never source evidence. Repair only from the brief or supplied material, or narrow the claim.

Some revisions are rejected at the review step. If a replacement breaks the requested length or character limit, or shortens an already short draft without a safety or fidelity improvement, Studio keeps the earlier candidate. Other validation passes may still stop the run or save a draft for revision. None of these local repairs proves that the surviving text is accurate or publication-ready.
