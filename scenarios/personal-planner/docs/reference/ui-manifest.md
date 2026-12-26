# UI Manifest Reference

## Shared contract

Read the [UI Manifest Reference shared guide](/scenarios/template-manager/docs/reference/ui-manifest.md). Template Manager owns
the common contract and its implementation references.

## Scenario details

Read the scenario's `.vrooli/ui-manifest.json` overlay when present, and
`ui/manifest.json` for the component-path slot map. Record local path
overrides here only when they need rationale beyond the declaration
itself.

**Shell (ejected).** The `ui/manifest.json` shell declaration names the
navigated-console archetype, its library asset `AppShell`, and the
Observatory frame that replaces it: `shell.entry` =
`ui/src/observatory/shell/Shell.tsx`, `shell.export` = `Shell`. The frame is a
recorded, file-scoped ejection (`Shell.tsx`, `Chrome.tsx`) in
[`component-library-gaps.md`](component-library-gaps.md), with its reason and
revisit condition.

Today, Inbox, Calendar, Goals and Review are the five destinations, plus
Settings (`ui/src/observatory/shell/nav.ts`); focus, capture, search and
what-if are modes over a page, not routes. Old addresses redirect to their
new homes and keep the query and fragment an app's handoff carries
(`ui/src/observatory/routes.tsx`). The Auto/Day/Night sky control sits in the
top bar.

**Observatory theme.** The operator-approved **Observatory** direction
(decision D08) styles the shell: a coordinated day/night landscape that
sits below the working area, expressive editorial serif headings paired
with a readable UI sans and tabular numerals, restrained radii, and no
neon/glass/baked-in text. WCAG 2.2 AA is a visual release gate; time
geometry is truthful (block width is proportional to real duration). If a
current shared shell asset cannot host a required behavior through its
documented configuration or slots, record the reproducible gap in
[`component-library-gaps.md`](component-library-gaps.md). Planner-owned
scene art and scheduling geometry do not by themselves require a shell
ejection.
