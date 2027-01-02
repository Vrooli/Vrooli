# Choosing the UI

## Purpose Of This Document

The record of how Personal Planner went from the generated scaffold to its
product UI, in the template's four steps. The reasoning for each choice lives in
[`../concepts/EXPERIENCE.md`](../concepts/EXPERIENCE.md); the code map in
[`../concepts/UI-ARCHITECTURE.md`](../concepts/UI-ARCHITECTURE.md).

## 1. Decide

Compared to calm editorial planners (Sunsama, Amie, Structured, Fantastical).
The primary surface is Today. The approved design is the v4 Observatory
(operator commission 2026-12-18: match it exactly), which supersedes the
earlier D08 Observatory screens.

## 2. Configure

`ui/manifest.json` declares the navigated-console archetype with the
Observatory frame as its entry (`ui/src/observatory/shell/Shell.tsx`, export
`Shell`). Every slot points at a real folder.

## 3. Adopt

From react-component-library: `ErrorBoundary/1` (crash boundary; the fallback
is Planner's own) and `useLocale/1` (library strings provider). The application
shell is an ejection, recorded with its reason and revisit condition in
[`../reference/component-library-gaps.md`](../reference/component-library-gaps.md).
Controls are Observatory pieces because the v4 stylesheet is written against
their DOM.

## 4. Build

Pages, overlays, data hooks and pure models live in `ui/src/observatory`; one
stylesheet carries the look. New UI follows the conventions in
[`../concepts/UI-ARCHITECTURE.md`](../concepts/UI-ARCHITECTURE.md): view models
only in components, server figures never recomputed, strings through the
registry in en, ar and ja, a phone composition chosen by device.

## Cross-references

- [`../../DESIGN.md`](../../DESIGN.md)
- [`../reference/ui-manifest.md`](../reference/ui-manifest.md)
- [`../START-HERE.md`](../START-HERE.md)
