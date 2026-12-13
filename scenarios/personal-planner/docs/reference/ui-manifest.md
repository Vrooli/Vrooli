# UI Manifest Reference

## Shared contract

Read the [UI Manifest Reference shared guide](/scenarios/template-manager/docs/reference/ui-manifest.md). Template Manager owns
the common contract and its implementation references.

## Scenario details

Read the scenario's `.vrooli/ui-manifest.json` overlay when present, and
`ui/manifest.json` for the component-path slot map. Record local path
overrides here only when they need rationale beyond the declaration
itself.

**Shell archetype (implemented).** Personal Planner uses the
react-component-library **navigated console** archetype — a resizable
sidebar and menu-backed phone navigation — configured, never redrawn. The
`ui/manifest.json` shell declaration carries:

- `shell.archetype` = navigated console;
- `shell.asset` — the library shell asset the scenario mounts;
- `shell.entry` — the shell mount point (`ui/src/layout/AppShell.tsx`,
  which mounts the library AppShell with this scenario's nav items and
  router adapter and does not draw chrome);
- `shell.export` — the shell export the scenario adopts.

Today, Plan, Goals, Focus, Review, Search, and Settings are defined in
`ui/src/layout/navItems.tsx`; the "Planner / Observatory" wordmark is in
`BrandMark.tsx`. Today, Plan, Focus, and Review form the phone tab row. The
Auto/Day/Night control is in the Today header and updates the shared theme.
See
[`../concepts/EXPERIENCE.md`](../concepts/EXPERIENCE.md) for the full shell
configuration.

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
