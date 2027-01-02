# Decision review — v6 outreach

A working prototype of the decision experience for the Research Desk / SCRYR v6 packet.
Open [`index.html`](index.html) directly in a browser. It is self-contained: no build step, no
network requests, and the Plus Jakarta Sans font is bundled.

![Desktop compare](preview-desktop-compare.png)

## The problem

The current packet reader creates a **wall of form controls**: 24 independent answers, a long
prose cover, inline "why this came back" text, and one Send bar that covers the page. Nothing
shows the shape of the task, X and Y are read twice with no comparison aid, and the 20 message
samples arrive as one more long list.

This prototype makes the same 24 answers feel finite and legible.

## The design moves

1. **A review deck, not a form.** The decision becomes two short sequences: four blind pairs,
   then twenty final messages. A sticky dock keeps `n of 24`, saved state, and the one
   commitment (`Review & submit`) in view.
2. **A blue focus card per step.** The current pair or message owns the saturated block. It
   says where you are (`Pair A of 4`, `Message 4 of 20`), what to do, and how far the whole
   review has moved. Daylight's one-colour-block rule keeps the page calm.
3. **Neutral comparison before the vote.** Each pair gets a "What differs" card with three
   factual notes, then two full-text options. The choice is attached to the option itself
   (`Choose X` / `Choose Y`), with `About equal` and `Neither is ready` as honest alternatives.
   Word-level highlighting is available but **off by default**, because for genuinely different
   drafts a diff is noise. The optional rubric (truth, clarity, relevance, pressure) sits below.
4. **A message field, not a list.** The 20 samples are a 4×5 status grid on desktop and a
   filmstrip on mobile, with one focused message. Approve / edit / reject are one tap; edits keep
   merge fields visible and validate them; rejects take an optional reason; flags stay additive.
   `Auto-next` makes the twenty-item pass fast; the dock's inline `Undo` replaces a toast that
   would otherwise cover the next action.
5. **Sample-data preview.** One toggle fills `{{first_name}}`, `{{company}}`, `{{town}}` with a
   realistic recipient, so copy can be judged as a contractor would read it. The stored merge
   fields never change.
6. **A truthful close.** The submit sheet shows exactly what is answered, what is open, the
   locked approval rule, and an optional note. A partial review is allowed but labelled as
   partial; the approval rate stays open. The receipt shows the summary, the copy-only boundary,
   and a copyable review summary. Deferring leaves everything open and returns it at a chosen time.
7. **The return is explained up front.** "Returned for v6" is a peach callout in the hero; the
   Brief tab holds the original question, the four v6 fixes, the rules, the facts, and what
   happens after recording.

The visual language is the approved **Daylight** system from Research Desk: light canvas, white
cards, soft radii, electric blue focus blocks, a single lime signal, black pill actions, big
tabular numbers, and Plus Jakarta Sans. Dark mode is a lower-glare translation of the same roles,
not an inverted screenshot. The rejected dark editorial/serif language is deliberately not used.

## Interactions

- Tabs: **Compare**, **Messages**, **Brief**.
- Compare: `1` X, `2` Y, `3` equal, `4` neither, `←/→` move pairs.
- Messages: `A` approve, `E` edit, `R` reject, `F` flag, `←/→` move, `Esc` closes the editor.
- `?` opens the shortcut sheet.
- The overflow menu has **Defer review**, appearance, shortcuts, **Fill demo answers**, and
  **Reset prototype**. Demo fill produces a complete 24/24 review so the summary states can be
  inspected without clicking all 24.
- State saves to `localStorage` under `scryr-decision-review-v6-v1`; reset clears it.
- Any change after recording reopens the review as a draft (the dock says so, and the menu hides
  Defer while a review is recorded).

## What is real, and what is representative

- Pair A's two messages are copied from the supplied screenshot.
- Pairs B–D and all 20 message samples are **representative copy**, written to exercise the
  design. The names, claims, dates, decision reference, and recipient values are invented.
  The 20/20 approval rule and the copy-only boundary follow the screenshot; flags, reject
  reasons, and ratings are design additions.
- The page is **not wired to notification-hub**. It does not submit anywhere; "Record review" is
  a local demo state. The packet contract this should eventually render is
  `docs/concepts/DECISION_PACKETS.md` (cover, attachments, answer form): the cover maps to the
  hero + Brief, the form's single/variant questions map to the pair choices, and the section
  review verdicts map to approve/edit/reject.

## Files

- `index.html` — the prototype.
- `preview-*.png` — reference captures at 1440px and 390px, light and dark.
- `plus-jakarta-sans-*.woff2` — bundled font (OFL, see `OFL.txt`).

To serve it instead of opening the file directly:

```bash
python3 -m http.server 8080
# http://localhost:8080/
```
