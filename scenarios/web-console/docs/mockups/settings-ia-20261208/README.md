# Settings IA refinement — 2026-12-08

Status: agent-authored, reversible refinement within the operator-approved “A calmer place to work” settings direction in `docs/concepts/ARCHITECTURE.md`. Implemented in `ui/src/components/SettingsModal.tsx`; the comparison remains useful for review, and served-browser acceptance is still outstanding.

## Why this refinement

The existing settings concept is calm and legible, but its 14 destinations appear as one undifferentiated list. Group headings add orientation while keeping every destination, description, icon, selector, stored ID, and deep link. This proposal does not add collapsible groups or extra selection steps; the mobile list remains a single scroll with search and drill-in.

## Candidate groups

| Group | Existing setting IDs |
|---|---|
| Workspace | `sessions`, `workspace`, `new-pane-defaults` |
| Connections | `devices`, `integrations`, `deployments` |
| Workflows | `templates`, `snippets`, `handoff-rules` |
| Input & voice | `voice-input`, `voice-output`, `shortcuts` |
| Account & notifications | `account`, `notifications` |

Candidate order prioritizes workspace configuration, then connections/operations, then reusable workflows and input preferences. Account and notifications remain together at the end. Search remains the fastest route to any category.

## Review surface

Open `index.html` at 1440×900 and 390×844. Each viewport pairs the current approved capture with the grouped candidate. The phone frame remains scrollable so all 14 destinations are represented without shrinking the established 44 px interaction contract. Headings are localized for English, Arabic and Japanese in the candidate copy inventory embedded in the page.

## Verification before adoption

The implementation keeps all 14 `SETTINGS_TAB_IDS` unchanged; preserves local-storage locations and deep links; retains desktop icons and mobile row descriptions; filters headings to groups that contain search results; and keeps the existing search control and tab selectors. Focused tests verify grouping, category search, mobile filtering, and established settings navigation. String generation/check and production build pass.

Still required: browser verification of keyboard/focus, RTL, EN/AR/JA wrapping, 390/768/1440 and both themes. The local build has not been served through a fresh scenario lifecycle, so this artifact and the unit tests do not establish visual or runtime acceptance.

The operator has already ratified the settings concept and existing revised settings mockups on 2026-10-29. This is an agent-authored IA refinement of that target, not a new concept or claim of user validation. It remains a proposal until implemented, checked and recorded against the served result.
