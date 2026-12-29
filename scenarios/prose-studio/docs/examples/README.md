# Evidence-backed writing

Open **Library** and choose the audience and task before reusing a draft. The writer’s installation owns its examples. A new installation starts empty. Test data in scripts and versioned mockups exists for layout, load and recovery checks only. Keep private outreach, contact details, applications and source receipts out of the public bundle.

## Start with a real question

The December editorial collection includes these assignments. Use the project title to find work on the originating installation. Elsewhere, start with an equivalent question that your own records can answer.

| Reader | Assignment | What to check |
| --- | --- | --- |
| A developer considering the business suite | Which app would you open first? | Walk the three public previews. Check the distinction between viewing and installing. |
| Someone finishing sign-in on a second device | Finish signing in to Vrooli on the computer where you started | Open the current sign-in flow. Check the exact screen that accepts the code and what happens after expiry. |
| A maintainer fixing an incorrect text selection | The first edit starts at three | Run the Go and JavaScript examples. Compare offsets in bytes, code points and UTF-16. |
| A researcher deciding which service to inspect | Which service deserves the next review? | Reproduce the census, change the threshold and check how the ranking changes. |
| A viewer reviewing a coding agent’s answer | The question to ask before you approve a homepage | Compare the component, call site and actual phone rendering. Time the narration against the available shots. |

Read the piece without its brief. If a first-time reader needs the internal campaign name to understand it, rewrite the opening. Use the [editorial procedure](../../skills/prose-studio/references/editorial.md) for a second approach, evidence checks and editorial review. Compare the two finished versions. Carry forward only facts that apply to this reader and edition.

## Find and verify a source

Open the brief and choose **Find public sources**. Only the question or up to four URLs entered there go to Web Search. Leave internal names and private facts out. Inspect the returned passage, date, address and any limits. Attach useful excerpts deliberately. Keep private notes in the brief. Add citations needed by the reader to the text itself. For revisions that change evidence, select the current brief and sources for a fresh local run.

On the writing desk, open **Sources** to compare the saved material and original research record. In Proof, a matching number only locates a possible reference. Confirm the actor, units, timing and claim. A reader-facing download omits private review notes.

## Check a model with a counterexample

Give the writer a merge record alone. Ask for a shipping date and check that the response identifies the missing release evidence. Add a release record with a different date. Reject a second refusal or a substitution of the merge date.

From the API directory, with a configured local writer, run the opt-in paired test.

```sh
AI_GATEWAY_URL="http://127.0.0.1:$(vrooli scenario port ai-gateway API_PORT)" \
PROSE_STUDIO_EDITORIAL_TEST=1 go test -timeout 18m -count=1 -v \
  -run 'TestLocalReleaseEvidence|TestLocalLongForm|TestLocalResearchEssay' ./internal/prose
```

This loads a local model. Read the complete results even when the counts pass. A model can write a full article and still get a code example wrong. For Technical article, place tested examples and their outputs in fenced blocks in the draft to keep their content fixed. Never execute a generated program as a side effect of reading it. See [manuscript production](../operations/MANUSCRIPT.md) for a checkpointed book.

Keep AI-written drafts in editorial reference sets with **Exclude** selected. Human voice training requires its own source and rights review. Never infer permission from a successful download.

## Review an essay against the saved evidence

For a research essay with private evidence, put each source on a separate line in the original context. Begin with `[1]`, then `[2]`, in order. Include the passage itself. An address alone supplies no wording to compare. Up to 64 numbered lines can be checked locally. The checker uses retrieved excerpts when a research record exists. A locally supplied text receives no retrieval receipt.

In **Sources → Original evidence**, expand the draft number to inspect passages that need review. Compare each actor, condition, unit and date with the source. The lexical check considers wording, quantities and negation within a single source sentence. A comparison can flag valid paraphrases and miss errors. It does not settle meaning, direction or causality. A silent panel gives no assurance. These checks apply to the saved run. Use [Checks → Facts](../guides/studio-v5.md#recheck-a-citation-after-editing) to recheck the working copy against the current numbered excerpts. Compare any new conclusion with the source before handing back the piece.
