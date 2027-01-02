# Component Library Integration

## Purpose Of This Document

Personal Planner's product UI is the Observatory (`ui/src/observatory`), a
rule-for-rule port of the approved v4 redesign. This record tracks the library
assets Planner uses and the verified cases where a current Planner requirement
cannot be met by a `react-component-library` asset. Do not list speculative
gaps, and do not treat product-owned scheduling or planning logic as library
debt.

## Current adoption baseline

| Area | Current implementation |
|---|---|
| Application shell | Ejected: `ui/src/observatory/shell/Shell.tsx` and `Chrome.tsx` draw the Observatory frame (see below). |
| Crash fallback | `ErrorBoundary/1` from the library catches render failures; `ui/src/components/AppErrorBoundary.tsx` supplies the Observatory-styled fallback. |
| Library strings | `useLocale/1` (`LibraryStringsProvider`) is mounted in `ui/src/main.tsx` inside the library-owned markers. |
| Controls | Observatory pieces in `ui/src/observatory/ui` (segmented control with a sliding thumb, slider, chips, item rows, drawer shell, popover, toast) carry the v4 DOM and class names the Observatory stylesheet is written against. |

The library's adoption records for Planner match this table as of 2026-12-19:
the stale `BaseStyles@1.3.0`, `ResponsiveDialog@1.3.1` and `IconButton@3.1.6`
records (from the retired UI) were deleted. `ErrorBoundary` and `useLocale`
are used through the package import but have no adoption record, because
linking is blocked (see Missing Assets).

## Ejections

```shell-ejection
{"archetype": "navigated-console", "reason": "The approved v4 Observatory design (operator commission 2026-12-18: match it exactly) moves the frame with the page: a scenery world behind a scroll camera, a collapsible rail with a sliding indicator, a top bar holding the capture bar and the Auto/Day/Night sky control, and a phone tab bar with a You sheet. AppShell renders a fixed sidebar of links over a plain content pane and has no slot for a world layer, a top-bar control strip or a phone sheet, so the Observatory draws its own frame.", "files": ["ui/src/observatory/shell/Shell.tsx", "ui/src/observatory/shell/Chrome.tsx"]}
```

Revisit when AppShell offers a background-world slot behind a transparent
content pane, a top-bar slot for scenario controls, and a phone sheet; the
Observatory frame could then mount AppShell and keep only its content.

## Missing Assets

| Need | Nearest library asset | Why it did not fit |
|---|---|---|
| An application frame whose background is a scenery layer that scrolls with the page, with a top-bar slot for scenario controls and a phone sheet | `AppShell@2` | AppShell's sidebar and content pane are opaque and fixed; it has no background, top-bar or sheet slot. |
| A linkable crash boundary for a scenario that styles from its own stylesheet | `ErrorBoundary@1.0.11` | Used, but `adoptions preflight` blocks linking: 34 library tokens (`--border-hairline`, `--color-*`, `--space-*`, …) are unsatisfied because Planner has no library token ramp, and the asset's i18n and selector coverage are unmeasured (`catalog record-gate i18n` and `selector-coverage --asset-id feedback.error-boundary`). It also imports `ErrorState` statically even when the caller supplies its fallback, which puts `ErrorState`, `AsyncBoundary` and `tailwind-merge` (about 100 KB unminified) in Planner's first-load bundle. |
| A linkable library strings provider | `useLocale@1.1.3` | Used, but `adoptions preflight` blocks linking until its i18n and selector coverage are measured (`catalog record-gate i18n` and `selector-coverage --asset-id hooks.use-locale`). |

Link both with `react-component-library adoptions link` once their preflight
passes.

## Cross-References

- [`../concepts/UI-ARCHITECTURE.md`](../concepts/UI-ARCHITECTURE.md) — Planner shell and navigation mapping
- [`../guides/choosing-ui.md`](../guides/choosing-ui.md) — when to use or eject a shared asset
- [`../internal/PERFORMANCE.md`](../internal/PERFORMANCE.md) — first-load bundle sizes
