---
name: "creative-pairs"
description: "Apply anti-slop design research to operator-facing and public work. Compare two finished variants of proposals, videos, books, decks, visuals or copy against one audience question."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["anti-slop", "design", "writing", "video", "book", "proposal", "experimentation"]
  icon: "pen-line"
  status: "active"
  revision: 2
  createdAt: "2026-12-12T00:00:00Z"
  updatedAt: "2026-12-13T00:00:00Z"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Practice focus: Creative pairs

Give the operator two usable versions that test a real audience question. Apply this to review drafts and anything that could reach another person, including portfolio samples. Respect explicit single-version requests. Routine status messages and factual answers need no duplicate.

### Design the comparison

Read the brief and previous feedback. Name the viewer, the decision and what they should remember after one pass. Hold the facts, audience, format, length budget and intended action steady. Predict how one change will affect recall or action. Use the closest template below or derive one from the work.

| Work | A | B | Test after one pass |
|---|---|---|---|
| Client proposal | Demonstrate the result | Resolve the main risk | Can the buyer describe what they would receive and check? Read `prompt-manager skill read proposal-writing`. |
| Video | Open on the finished output, rewind to the decisive action, replay the change | Start with the obstacle, follow the action, reveal the same output | Can a viewer watching muted identify what changed and how? Use `launch-video` for launch production. |
| Picture book | Let the picture reveal a secret before the character discovers it | Conceal the same secret until the page turn | Where can a child predict the discovery? Read aloud and inspect the facing pages with `book-studio-book-design`. |
| Nonfiction chapter or article | Work through a case, then extract the rule | Teach the rule, then test it on the same case | Can the reader apply it to a fresh case? |
| Deck or visual | Lead with the decision and annotate the evidence | Lead with a close-up of the evidence and reveal the decision | Can the viewer point to the detail that supports the decision? |
| Email or landing page | Start with a recognizable incident | Start with the reader's desired outcome | Can the reader identify when to act and what happens next? |

### Review the actual work

Use the research in `~/.vrooli/research/library/design-intelligence/lists/08-ai-slop-tells-and-unslop.md` for worked redesigns. Apply these checks even when the library is offline.

1. Swap the subject or recipient. If the work still fits, rebuild the opening around a verified detail that changes the story or decision.
2. Inspect the whole piece at delivery size. Find defaults that repeat together, such as a slogan, identical cards and decorative badges. Replace that structure with the subject's own material. For example, show the disputed line of a receipt where the reader needs to check a total.
3. For video, inspect the poster, every shot and transitions in the export. Never add small top or bottom demo text or equivalent sample, draft, concept or production labels anywhere in frame. Remove baked-in labels at source and render again. Keep accessible captions legible. Place necessary context in accompanying copy.
4. Run the same test on both versions. If both fail, revisit the premise. If only one fails, repair it before comparison. If the difference disappears in a plain outline, check that the intended visual or audio change still affects the test.

### Handoff and learning

Keep feedback per dimension. A viewer can prefer B’s story and A’s art direction. Preserve both judgments, isolate the next variable and show the exact earlier work alongside the revision. Give a first-time reader the audience, intended outcome, production route, costs if known and the one unresolved question. Verify that the files open from the handoff itself. A repeated complaint stays open until the changed detail can be shown.

Show both complete artifacts at the requested stage. Put version names and the comparison outside the audience copy. Recommend one using a specific page, line or timecode. Distinguish your prediction from observed reader feedback. Keep external delivery separate from review.

Keep the comparison beside the work using this pattern.

> [Audience] needs to [decision]. Changing [variable] should [effect]. A [link] and B [link] share [controls]. At [location], I observed [difference]. I recommend [choice] because [reason]. Reconsider if [counterevidence].

On later feedback, record the preference and its context there. Add recurring comparisons here by medium with an observable test. Put specialized techniques in the owning skill.

### Troubleshooting & Edge Cases

If a source or budget blocks either version, state which deliverable remains incomplete. Preserve the comparison in the furthest usable form. Identify sketches as sketches.

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Two colorways for a story test | Neither changes the reveal | Move the reveal and compare comprehension |
| Calling an internal preference a conversion win | No audience response was measured | Name the prediction and show the evidence available |
