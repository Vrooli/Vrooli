# Decisions — Book Studio

This document records durable decisions and tradeoffs future agents
should not accidentally relitigate.


Use this document when a choice:

- affects multiple files or future agents,
- rejects a plausible alternative,
- changes architecture, deployment, data, security, monetization, or
  testing direction,
- needs a revisit trigger.

Routine implementation log entries belong in [`PROGRESS.md`](PROGRESS.md).
Known unresolved issues belong in [`PROBLEMS.md`](PROBLEMS.md).

## Decision Log

| Date | Decision | Context | Consequences | Revisit Trigger |
|---|---|---|---|---|
| 2026-12-15 | Template books package through the existing `package_book` contract (source detection on `template_id`+`spreads`, one HTML source reused for PDF/EPUB, composition checks on PDF). Generated covers use a new `style_id`+`art_path` branch in `cover_composer` rather than changing the 12 archived family recipes, preserving their fixture hashes. Book disk admission sends `floor_bytes: 0` so the shared capacity ledger applies the host `disk_floor` policy instead of a stale private 120 GiB floor. | Template source shape differs from flow/chapters, but duplicating packaging would split manifests/preflight. Archived family recipes have hash-bound fixtures. The host policy lever dropped below the old private floor and blocked legitimate cover jobs. | One package manifest/contract for both sources; archived cover family hashes stay stable; cover/template jobs follow the shared capacity policy. | Revisit if template books need separate trim/bleed profiles or archived family recipes are intentionally regenerated. |
| 2026-12-15 | Asset generation routes and role styles are shared data in `packages/asset-generation`: image-tools local AI (model auto-selected), programmatic vector/code, live-type composition, deterministic prep, existing asset, and Prose Studio routes have explicit justifications/fallbacks; 12 cover + 13 illustration styles reference `templates/design/aesthetics`; covers default to multiple distinct style directions. Template demo art is procedural placeholder only, never a quality comparison. | Prevents prose drift, makes model/route defaults understandable to agents, and ensures lower-powered agents use image-tools while capable agents can use deterministic vector routes. | Accepted (book asset-generation maturation). |
| 2026-12-15 | Book-type guidance is owned by `packages/book-interiors` (templates + critic checks + generated catalog/references); Book Studio renders template-driven picture-led books through a spread-first path with measured quiet-zone contrast; the project store is the canonical book library with imported exact verdicts. | Removes prose drift, connects design research to defaults/checks, and moves books/ratings out of research folders. | One source per fact; add a type by editing template data and regenerating; runtime never reads research library. | Revisit when another medium/type needs a different renderer or a package-level query UI is adopted. |
| 2026-12-15 | Prose Studio accepts optional `book_type`/`template_id` validated against the shared template ids and carries them in manuscript lineage. | Consumers need the selected book type to resolve page system, presets and critic applicability. | Backward compatible when omitted; matching Book Studio and Prose Studio ids. | Revisit if book types gain distinct chapter word-band gates. |
| 2026-12-11 | Research topic is evidence and provenance; Book Studio owns production contracts and runtime. Ratings bind to exact artifact hashes. | BK-63 research transfer; BK-24 pins exact versions. | Use `docs/guides/research-transfer.md` and the topic's `knowledge/INDEX.md`; do not copy research engines into a second production owner. | Revisit when BK-13/BK-23 renderer migration lands or the operator changes the product boundary. |

## Superseded Decisions

| Date | Superseded Decision | Replacement | Details |
|---|---|---|---|
| None yet. | n/a | n/a | Add when a durable decision is replaced. |

## Cross-References

- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system decisions
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved drift and debt
- [`PROGRESS.md`](PROGRESS.md) — completed work history
