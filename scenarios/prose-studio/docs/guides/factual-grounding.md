# Check claims against citations

For a research run, Studio records the passages returned by Web Search. Use the saved run to review the generated drafts and the current brief to review later edits.

## Request a research draft

```sh
# a research question (web-search finds and pins passages)
prose-studio write "Explain the Riemann hypothesis for a general technical reader."  --situation article --research-query "Riemann hypothesis statement and significance"  --count 1 --wait --json

# or exact sources (up to four); use this when a broad query cannot be established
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

## Recheck the current text

Attach the relevant passage under **Brief** and put its number in the draft. Open **Checks → Facts**. Follow the [numbering and revision procedure](studio-v5.md#recheck-a-citation-after-editing). The inspection endpoint accepts optional `source` text alongside `text` and returns `citationChecks` for flagged numbered claims. A check identifies the sentence and its zero-based UTF-16 offset in the submitted text. External detectors receive only the draft when explicitly selected.

Read the excerpt in context and check the actor, event, date, denominator and units. Studio can miss a reversed relationship even when every word and number matches. Accurate paraphrases may trigger warnings. Some English sentences inferring equivalence from a nonsignificant difference trigger an additional reminder to inspect the study design. A quiet panel, a detector score or a `supported` value cannot establish accuracy. Include the reader’s citations in the manuscript before exporting.
