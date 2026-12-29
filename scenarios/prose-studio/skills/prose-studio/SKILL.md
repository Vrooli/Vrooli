---
name: prose-studio
description: "Choose the right Prose Studio route to draft, edit, compare and inspect email, proposals, résumés, scripts and other writing from a brief."
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: ["tools"]
  tags: ["writing", "prose", "drafts", "scripts", "proposals"]
  icon: fileedit
  status: active
  revision: 5
  createdAt: "2026-12-14"
  updatedAt: "2026-12-29"
  requires:
    scenarios: ["prose-studio", "ai-gateway", "prompt-manager"]
    commands: ["prose-studio write"]
  origin:
    kind: authored
---
## Tools focus: Prose Studio

For finished work follow the [editorial procedure](references/editorial.md). Verify audience, claim support and the complete saved deliverable. Treat previous work as unverified. Exclude synthetic fixtures from editorial examples and personal training.

For a saved piece, use Library or `prose-studio write desk list --json`. Check the current generation, save feedback, compare the proposed changes and apply only the edits the writer accepts. See the [desk walkthrough](../../docs/guides/studio-v5.md).

Choose the smallest writing request that lets a reader decide or act. Keep the evidence behind each claim available for review. Prose Studio stops at draft and document preparation. The channel owner handles delivery and publication.

Research before drafting. For public topics use a public question or exact pages. For private work inspect supplied evidence locally. Record gaps and how the evidence changed the draft. In `--request-json`, choose `creativeFreedom` as `strict` for close edits, `adaptive` (default) for reader-led decisions or `open` for a fresh angle. For online research include `research: true` and either `researchQuery` or `sourceUrls`.

### Choose an audience format

- [S1] Pass `--situation social-post` for X posts and threads, `hooks` for opening tests, `directory-page` for find-and-compare pages, `ai-ugc` for creator-style scripts or `launch-video` for product films. Give a reader, decision, proof, constraint and destination. Use `--count 2` to compare. Reuse the strongest opening as the next brief's first line with its supporting evidence.
- [S0] For a film, pass the chosen treatment, verified screen path, assets and missing shots to the launch-video destination skill and its capability chain (capture, edit, review) for composition and export review. For a directory, give the site builder a source list, stable listing IDs, coverage gaps and a refresh owner. Keep sponsorship separate from ordering. Check one live listing against its primary record before scaling.
- [S0] Test an expansion against a self-contained answer. Compare detail opens per impression where reported and check whether saves or qualified clicks improve too. Never infer a ranking boost from an open alone. Compare equal exposure windows using saves per impression for reference posts, qualified clicks for directories and retention through the proof beat for video. Keep the denominator and traffic source. With no observations, describe the test as a prediction.
- [S1] The default `--model write.human` lane is local-first: on a host with capacity it prefers the measured stronger local writer (Gemma 4 12B through `write.default`), then the specialized AMKemma 3.3 Write local fallback, then Prose or hosted general prose. Check the run receipt for the actual provider/model before claiming which writer served it; see `docs/guides/local-writing-models.md` and `prose-studio write models --json`.
- [S1] For personal noncommercial experiments only, choose `--model write.cadence --local-only` for Cadence-9B by abhisheke203 (CC BY-NC 4.0). Keep monetized writing on an eligible model. Verify the model in the receipt.

### Opening and payoff

Check the audience and the reason for writing against the current brief. Treat older copy as unverified. Remove implied customer results, testimonial language, fake dates, missing-name tokens and claims of availability without evidence. For research, verify both citation coverage and the support behind each citation. For fiction, preserve viewpoint, chronology and character knowledge across the whole manuscript.

For a standalone post, read the actual post with the brief, previous posts and private review notes hidden. Can its intended reader tell what the subject is, what happened or is being proposed, why it matters and what useful idea or action follows? Supply those answers in the post or its explicitly attached asset, not only in the handoff. Explain unfamiliar names when needed. Repair dangling references and vague questions; if the essential facts are unavailable, leave the item open instead of inventing them. This is a judgment, not an automatic guarantee. See the [format contract](../../docs/guides/marketing-format-contract.md).

Write for one recognizable moment. Privately try a direct answer, a tension the reader has lived and a visual demonstration. Pick the shortest honest line that makes the next beat necessary. A plain sentence can win. Never print the exercise unless requested.

Match the opening to a real behavior. For an X post worth expanding, put the result and the unresolved mechanism together in the visible lines. Pay off that question immediately after the break, then give readers something worth keeping. Preview width varies. Never pad a short answer or assume one account limit. For a carousel, make each swipe resolve a specific prediction and set up the next. For video, show a clue in the opening frame that takes on a different meaning when it returns at the end. For a directory, reveal the deciding field before asking for a click. Choose one tactic the evidence earns.

Choose by available proof. These are starting points, never mandatory formulas.

| Evidence | Possible openings | Debt to the viewer |
| --- | --- | --- |
| An observed situation | Put me in the scene, give advice at the point of need, question a habit, name a paradox | Name the tell and the next move |
| A recorded change | Matched before and after, experiment and consequence, a dated progress entry, mistake and visible symptom | Show the same object under comparable conditions |
| A repeatable process | Build alongside me, reverse a finished result, teach one step, show the overlooked follow-up | Give the usable step early enough to try |
| A visible clue | Locate a nearby detail, inspect a missed spot, explain a clip, reveal a hidden constraint | Point to the exact frame or line that resolves it |
| Comparable choices | Rank by one criterion, meet a price ceiling, show a local opening, break down the cost of a finished item | State scope, currency, date and exceptions when relevant |
| A real objection | Answer a supplied comment, open on a failed attempt, run a side-by-side test | Resolve it on screen or in the copy without inventing a customer |

Example with a given fact that PDF export drops a column. “Where did the dates go?” only works beside the broken page. “Copy your résumé out of the PDF. Are the dates still beside the right jobs?” also works without an image. Replace every borrowed detail. Reject invented numbers, fake exclusivity, assumed experiences and requests to save a post in place of a useful payoff.

### Choose the next step

- [S0] For a proposal or application, separate the buyer's need from the applicant's verified evidence. Use proposal-writing to choose the proof that fits. Leave unsupported results out.
- [S1] For a new brief, use `prose-studio write "Draft a follow-up email asking the client to review the sample by Friday" --local-only --json`. Capture the returned ID.
- [S1] To find a run ID, use `prose-studio write history --summary --json`. The short brief can still be private. Fetch full text only for the selected run.
- [S1] To pair a résumé with a cover letter or proposal, use `prose-studio write "Connect one verified result to the role" --situation cover-letter --material-from "$id" --count 1 --wait`. This starts a fresh local document with the saved job and facts only. Check them before reuse. Supply any desired voice explicitly.
- [S1] For an existing run, use `prose-studio write "Shorten the opening" --revision-of "$id" --version 2 --wait --json`. This reuses the selected draft, pinned voice and evidence locally. For a small change, add `--passage "exact unique phrase"` to preserve everything around it and reduce generation cost. Select plain text on one line inside any formatting markers. If the phrase is ambiguous, extend it or edit manually. Browser observations remain unverified. Use a new request for refreshed sources. Save manual changes with `prose-studio write save --revision-of "$id" --draft "$draft"`.
- [S1] For a draft from outside the studio, use `prose-studio write "Shorten the opening and preserve the request" --draft "$draft" --situation email --local-only --json`. Include only the material the writer may use.
- [S1] For a recurring format, check `prose-studio write situations list --json` before adding a situation. Reuse its ID when updating the playbook.
- [S1] For a queued run, use `prose-studio write status "$id" --wait --json`. Keep the ID through a timeout. Inspect the resolved situation, actual model, drafts, and sources before selecting.
- [S0] For a résumé, compare the rendered PDF with the text extracted from it in Reader view. Check dates, names and links against the evidence bank. Treat keyword overlap and detector output as review signals. For scanned English PDFs, use Read scanned PDF in PDF & Word. Correct recognition errors before replacing a draft. Check the exported file separately. Never report OCR output as text extracted by a reader from the original.

| Symptom | Setting move |
| --- | --- |
| The angle is right and only wording needs work | Use one draft and completion mode. |
| The work needs a plan and revision | Choose agent mode and inspect the plan in guidance. |
| The topic depends on public evidence | Use `--research-query` for a public question, or repeat `--source-url` for exact pages. A bare `--research` sends the entire brief to search. Check retained passages and gaps before relying on facts. |
| A script needs a long timed read | Specify minutes in the brief and words per minute in the situation. Check the timing range with `write preview --local-only --wait --json` first. Verify aloud. |

Use `prose-studio write models` to see which local candidates the gateway
lists for each writing role. Verify actual calls with
`prose-studio write receipt "$id" --json`. This avoids loading draft text.
Roles can share a model. Missing usage is not evidence of zero cost.

### Match a personal voice

List the available keys with `prose-studio write voices --json`. Use
`--voice KEY` for an explicitly selected style. This uses the latest saved
preferences and samples locally and disables web research. Check the pinned
versions under `voiceVersions`. Check that sample-specific facts did not
transfer into the new draft. Preserve the writer’s examples as private material.

For a [private voice](../../docs/guides/training.md), open Training. Keep sets separate by purpose, check the source and rights of each sample, and exclude private details. Collection, accepting samples, submitting a reviewed plan and using the resulting voice require separate decisions. For an operator-requested run now, submit the reviewed plan with `startNow:true`. For background work leave that flag off. A `busyAhead` forecast describes a scheduling decision. Inspect current per-device use, active capacity claims and idle managed residents before declaring a GPU unavailable. Reconcile orphaned claims with their owner. Wait for actual job, evaluation and release receipts. Compare the candidate against the same prompt and check serving status.

### Continue a source lookup

For a failed lookup use `prose-studio write handoff RUN_ID --json`.
Give a researcher only the reviewed handoff. Full status can contain private
writing. Follow the indicated action. If `acceptsExcerpt` is true, the writing
agent can run `prose-studio write recover RUN_ID --browser-source - --json < observation.json`.
Track the returned new ID. Only add `--retry-remaining` when authorized to
fetch unread pages when `remainingPages` is positive. Pinned pages keep their original receipts and retrieval times. The writer stays local. Use `browser-agent-access` for permitted browser review. Replace an unreadable URL with `--browser-source` JSON containing `url`, `title`, `retrievedAt` (RFC3339) and `excerpt`. Supply only shareable text, omit account details and use `--local-only` when no web queries are needed. These observations are unverified. Preserve gaps and never claim a search succeeded when it abstained.

### Check what the recipient sees

Run `prose-studio write review RUN_ID --version 1 --wait --json` locally first,
or `prose-studio write review - --situation email --json < email.txt` for plain text.
Check `readerText`, line evidence and `providers`. For an approved scan, repeat
the same review without `--wait` and add `--detector NAME --consent-external` for this invocation.
Send the displayed text to a named external detector only after the operator
approves that provider for that scan. Keep Pangram segment percentages and
GPTZero document probabilities separate. Neither proves authorship.

Use `prose-studio write export RUN_ID --version 1 --wait --out letter.docx`
to render a selected draft and check its extracted text. With `--json`, check
`draftComparison.matches`. Review any difference against the draft at the
reported word position before delivery. A missing comparison is unverified.
Check links and appearance separately. For a résumé, run
`prose-studio write inspect resume.pdf --job-file posting.txt --json`.
Résumé exports compare against the saved opening description automatically.
Use `--job-file` to override it. Check `jobSource` and the opening summary
before reporting keyword overlap. Check `readingDifference` for dates or headings that moved between columns.
Keep extracted contact details and the full review private.

### Applications and proposals

Use `prose-studio write openings --json` and `prose-studio write facts --json` to find relevant records. Pass only selected IDs with `--opening ID` and repeated `--fact ID`. Choose `--local-only` for private work. Keep personal information out of research queries. Compare each draft’s `claims` with the saved `material`. Verify the action and what each number measures, even for a lexical match. Never use a role requirement as evidence about the applicant.

### Troubleshooting & Edge Cases

If routing chooses the wrong format, pin the situation and preview its guidance. A missing skill needs a valid Prompt Manager ID. A failed run can retain partial text. Review it before requesting another generation. Keep personal samples local and authorize training separately.
