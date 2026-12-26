# Prose Studio in two media

Review files locally; nothing here has been published. Audience: someone in Vrooli who needs to write a short, purposeful note. Decision: whether Prose Studio is worth opening for the next brief. Desired recall: start with a brief, compare drafts, and retain control of the final words.

## Directory pages

Open [directory A](directory-a.html) and [directory B](directory-b.html) in a browser, including at phone width. Both are complete, self-contained HTML examples with an in-page action; the action deliberately does not imply a public product URL. A opens with a deadline; B opens with the outcome. The facts, example, layout and action are held constant. The example note is illustrative copy written for this review, not a recorded Prose Studio output.

**Recommendation:** B. “Start with the brief. Keep the choice.” states both the input and the reader's control immediately; A may resonate more with a deadline-driven reader. This is a prediction, not audience feedback. Test whether a first-time reader can say what they enter and what they can do with the result after one pass.

## Launch video writing

Play [video A](launch-video-a.mp4) and [video B](launch-video-b.mp4). These are 25-second, silent text animatics, with the words in the frame and no external assets or audio. A opens on the draft and rewinds to the brief; B opens on the unwritten note and moves forward. The remaining beats are identical. Review on mute at phone size: can a viewer identify the input, alternatives and result?

**Recommendation:** A. Its opening shows the output before asking the viewer to follow the process. B's obstacle is more relatable, but it delays the result. Neither has been tested with viewers. A repeat of the selected note at the end, an actual recorded interaction and a verified destination would make the change easier to follow.

| Time | A | B |
|---|---|---|
| 0–5 | Finished note: “Hi Ada, could you review the design by Friday?” | Deadline: “The design needs a review. The note is still unwritten.” |
| 5–10 | Brief: “Ask Ada to review the design by Friday.” | Same |
| 10–15 | Two directions: “Start with alternatives. Choose the words that fit.” | Same |
| 15–20 | “Revise with context. Return to History.” | Same |
| 20–25 | “Start with a brief. Make the next draft yours.” | Same |

**Production limitation:** These are copy and pacing studies, not finished launch films. No genuine product footage, product interaction, narration, soundtrack, or verified launch URL is included. They do not prove a live workflow and are not publication-ready. Capture a safely isolated, populated instance and show the connected brief → alternatives → revision/history before calling either a launch video. Test the recording and claims against the current build, verify the destination and rights for any audio, and review the finished exports. The Prose Studio generation service was not invoked for these examples; the text is authored for this review and should not be represented as a model output or a measured product result.

## Evidence and editorial choices

- [Product README](../../README.md): the writing desk takes a brief; default generation returns two drafts with different angles; `--draft` and `--context` support revision; History and manual saves retain work. Local-only pins inference to the host and rejects web research. These are documented capabilities, not a live acceptance test performed for these examples.
- [Writing desk guide](../guides/writing-desk.md): situations carry audience and constraints, selected facts require review, and inspection cannot establish claim truth. The page asks the reader to check facts and attachment rather than implying automatic verification.
- Practitioner example, [Basecamp's quarterly board meeting page](https://basecamp.com/projects/quarterly-board-meeting), accessed 2026-12-15: it explains a product through a specific job and the materials involved. The directory page similarly uses a single review request instead of a generic promise. The example is our own, not copied from Basecamp.
- Practitioner example, [Linear's project planning and tracking video](https://www.youtube.com/watch?v=JLpDL7x50hA), accessed 2026-12-15: its public description organizes the demonstration around a project lifecycle and names concrete steps. The video studies likewise follow a brief to a draft; the video itself was not acquired or inspected frame by frame, so no claim is made about its editing or visual craft.
- The existing local practitioner corpus `~/.vrooli/research/library/design-intelligence/lists/08-ai-slop-tells-and-unslop.md`, items “Swap-the-name test” and “Judge the render at its real size,” informed the specific review-request example and the phone-size check. No new corpus was commissioned.

The two directory openings differ in framing; the two video openings differ in order. No conversion, recall, voice quality, deployment readiness or audience preference was measured. Recheck product behavior and access before use outside review.

## Generated social post and instructional video

[Social preview](social-post-preview.html) adapts local `gemma4:12b` run `33c47aa6-8041-4883-b3c6-abc634337028`. The run introduced an unsupported diagnosis, so the final copy was edited to describe the scenario as a possibility and retain the three supplied checks. [Health check explainer](health-check-explainer.mp4) applies that edited copy in a 14-second silent vertical video. The sample uses graphic text, not real footage, and is an instructional clip rather than a product launch.

A second live social run `8205036b-0f21-4aa4-a50c-0fa9da64d8d2` produced code with an invented `has_status` field and parsed JSON before checking the content type. It also omitted a successful-status check. That draft was rejected. The social situation now asks writers to preserve supplied schema and validate response status and type before parsing. This instruction is a correction to the guidance, not a guarantee that the model will comply.

The noncommercial Cadence role is locally available. In a prior personal note trial, run `906d6a35-187b-43e3-8e4f-c85ea4a36d9e`, it omitted the fact that the neighbor watered the basil. Model outputs need factual review. Cadence's CC BY-NC 4.0 terms restrict commercial use, including the income-focused examples here.

[Generated directory listing](directory-generated.html) adapts local run `07a194cc-1586-41d9-9922-6c9ad61e2732` to a page. Editing replaced the model's `History_save` wording, removed unsubstantiated claims about stylistic variation, and made the optional draft count clear. The destination links to the private writing desk on this installation.
