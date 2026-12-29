# Mathematical claims (Lean)

Shared data and starter files for the math-video kit.

- `claims-example.lean` — a starter claims ledger in Lean 4 (core, no Mathlib) for the
  claims a mathematical film states: `even_plus_even`, `double_is_even`,
  `consecutive_parity`, `parity_of_sum`. Run `lean claims-example.lean` (or `lake build`
  in a project) before a film states a claim.
- The `lean-proof` adapter (`templates/video/adapters/lean-proof.json`) owns the route;
  the `math-video` production kit (`templates/video/kits/math-video.json`) bundles it;
  the `math-visual-essay` format is the film it serves.

Rule: every mathematical claim in a proof-based film is either a checked lemma, an
explicitly labelled intuition, or an approximation — never an unmarked assertion.
Proof of the route: `~/.vrooli/evidence/video-lean-proof-2026-12-22/`.
