# Studio UI parity and progressive disclosure

Feedback, new-piece intake and Settings Writing keep primary actions at the reference V5 positions. Secondary choices stay available without crowding the first view.

## Disclosed options

- **Give feedback:** `More options` contains the technical documentation rewrite route, two-take request and new-brief run. The message field, quick prompts, local-inference note and `Suggest changes` / `Save feedback` actions stay visible. Empty-message and ambiguous-selection validation is unchanged.
- **Start a piece:** Situation and Voice share one two-column row; at 359px and narrower they stack. The cover preview shows the format and title as quiet text instead of a duplicate heading. Both selects still submit the same situation and voice values.
- **Settings Writing:** Appearance, manuscript size, review schedule, `Save preferences` and the three Writing tools links stay visible. New draft defaults, interface language and classic tools live under `More writing options` and save through the same endpoints.

All disclosures use native `<details>` / `<summary>` controls with a 44px minimum summary target, keyboard operation and screen-reader names. No preference values, validation rules or API contracts changed.

## Checks

From `scenarios/prose-studio/ui`:

```sh
pnpm exec vitest run \
  src/v5/editor/FeedbackOptions.test.tsx \
  src/v5/editor/RevisionJourney.test.tsx \
  src/v5/library/NewPiece.test.tsx \
  src/v5/settings/Writing.test.tsx \
  src/v5/settings/Settings.test.tsx \
  src/i18n/locales/locales.test.ts
pnpm type-check
```

`pnpm type-check` may report errors in `src/v5/training/*` owned by another workstream; the changed feedback, intake, settings and locale files have no TypeScript errors.

The production editor check opens `.rvMore summary` before checking `Use the current brief`, matching the disclosed control. Paired reference/implementation captures are produced by the external parity suite after rebuilding `ui/dist`; do not edit its harness or recorded output from this scenario.
