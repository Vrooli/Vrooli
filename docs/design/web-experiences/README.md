# Public Web Experience Design

This folder is the durable reference for public websites: landing pages, service offers, portfolios, product showcases, and capability pages. The practice is stack-neutral. It does not require React, TypeScript, RCL, a mockup tool, animation, or generated imagery.

## Start here

- [Website workflow](workflow.md) — staged build and refinement loop with exit evidence.
- [Visual direction catalog](directions.md) — choose an art direction, layout, and proof treatment.
- [Color selection](color.md) — build a palette from the page's job and visual idea.
- [Motion catalog](motion.md) — choose an interaction or movement pattern and its fallback.
- [Sources and maintenance](sources.md) — provenance, constraints, and curation policy.

The reusable skill sources live in [web-experience-design](../../../scenarios/prompt-manager/store/skills/packs/core/web-experience-design/SKILL.md) and [web-motion-design](../../../scenarios/prompt-manager/store/skills/packs/core/web-motion-design/SKILL.md), under Prompt Manager's maintained core skill pack. Read them with `prompt-manager skill read web-experience-design`; for a page whose signature depends on expressive motion or interaction, add `prompt-manager skill read web-motion-design`. Use `experiential-ui-design` for substantial in-product scenario UI, `ux` for task research and usability evidence, `polish` after direction and structure are sound, and `performance` when an existing interaction or page needs deeper performance work.

## Common rules and optional specializations

The common practice owns the buyer decision, honest proof, direction selection, implementation fit, responsive behavior, and iteration loop. Catalogs hold selectable options and their constraints. Optional skills own specialist judgment, such as motion. Do not create one skill for every aesthetic. Promote a specialist skill only when its decisions recur and cannot be expressed as a short catalog entry.

Use catalogs to generate hypotheses, not to force a style. The brief and the delivered evidence decide whether an option fits. The catalog is deliberately finite and representative; it is not a complete list of every art movement or effect.

## Source of truth

These repository docs and Prompt Manager skill sources are the durable source of truth. The initial material was informed by a temporary design-intelligence research collection built on 2026-12-09; that collection is provenance only, not a reading or runtime dependency. External standards and source notes that materially affect the guidance are linked in [sources.md](sources.md). Keep later additions small, named, dated, and evidence-linked; move any reusable finding into these maintained locations before relying on it as shared practice.
