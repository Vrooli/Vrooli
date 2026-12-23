# Decision entry page — chosen direction

The operator chose the **ledger** layout (sticky summary rail beside a scrolling evidence
column). It is now the registered `../ux-decision.html`.

- **`../ux-decision.html` — ledger (chosen).** Question, recommendation and fidelity on a
  sticky left rail; the today-vs-proposal comparison and the options as rows on the right.
  Best when evidence is long or there are several options.
- **`ux-decision-a.html` — option cards (kept for reference).** Decision-first page with a
  grid of option cards. Retained so the choice is reversible.

To revert to A: copy `ux-decision-a.html` over `../ux-decision.html`, keep the `studio-base`
block byte-identical, and re-run `cli` tests and `ui/scripts/test-entry-templates.py`.

Neither file is the real content; replace the sample pictures with matched captures and the
sample copy with the actual question, options and fidelity labels.
