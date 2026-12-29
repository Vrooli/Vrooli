# UI Architecture

Explain where the standalone manager gets its evidence and how another app can reuse the same access decisions.

## Source Layout

- `ui/src/remote/types.ts` defines the seven destinations, app model and flow actions. A saved route, exposure summary and lease can arrive separately.
- `ui/src/remote/AccessSetup.tsx` prepares a disabled address for review. `AccessFlow.tsx` handles changes to an existing grant and the handoff. Both use `useFlowDialog.tsx` for the active dialog and request feedback.
- `ui/src/remote/useChecks.tsx` combines the latest access audit with saved apps. `useConnection.ts` reads provider readiness.
- `ui/src/remote/Duration.tsx` turns the local choice into one request field. `accessActions.ts` coordinates address preparation, verification and withdrawal with the clients in `ui/src/api/`.
- `ui/src/remote/preferences.ts` owns browser preferences and phone confirmations. Those are local records. The broker owns access.
- `ui/src/remote/atlas.css` and the adjacent illustration, icons and font carry the standalone design. Web Console keeps its own settings layout and talks to the same broker.
- [Experience pages](../../experience/index.json) describe perceived outcomes and bind them to page regions. [UX direction](UX-DIRECTION.md) describes what each destination answers.

## Advanced operations

The main destinations use the Atlas layout. Operators can open the existing configuration controls from Settings and the ingress tools from Diagnostics. `ui/src/app/routeConfig.ts` routes those tools through the administrative shell. Its overview and settings use `/admin/overview` and `/admin/settings`. The routes `/exposure`, `/drift`, `/metrics`, `/audit` and `/recovery` retain their domain tools. They share API state with the app inventory.

## Slots Are A Contract

Reusable component destinations map to a named slot in `ui/manifest.json`. The manifest
declares the directory **and** a default path pattern (e.g.
`{dir}/{ComponentName}.tsx`), so external tools can compute the canonical
filesystem path for a new file given just the component's name and slot.

A component library that publishes `"slot": "layout-nav"` and ships
`SidebarShell` knows — without any per-scenario configuration — that the file
should land at `ui/src/layout/SidebarShell.tsx`. Override the slot's `dir` in
a scenario-level overlay if you've reorganized; the resolver will pick up the
new path automatically.

## Adoption Resolver Flow

1. Library declares the component's slot (e.g. `"slot": "layout-nav"`).
2. Resolver looks up the slot in the scenario UI manifest.
3. Resolver substitutes path-pattern tokens (`{dir}`, `{ComponentName}`,
   `{kebab-name}`, `{camelName}`, `{feature}`, `{locale}`) and returns the path.
4. Scenarios with no manifest fall through to a heuristic (scan for the slot's
   expected dir name) and then a final fallback
   (`ui/src/components/<ComponentName>.tsx`). Both flag warnings on the
   resulting adoption record.

## Extending The Manifest

- **Add a slot.** Add an entry to `ui/manifest.json`. Keep its `dir` inside
  `ui/src/` and pick a pattern that matches your file-naming convention. The
  schema (`scenario-ui-manifest/v1`) does not enum-restrict slot names — open
  set on purpose.
- **Override a slot in a single scenario.** Drop a partial manifest at
  `.vrooli/ui-manifest.json` in the scenario root; the resolver will read it
  as an overlay over the template manifest. (Overlay support tracked in
  scenarios/react-component-library's PRD.)
- **Add a `postApply` action** (auto barrel-export, route-register,
  i18n-merge). Reserved for a future schema bump (`scenario-ui-manifest/v2`).
  Document the intent in the consuming scenario's PRD until then.

## Cross-References

- Schema: `.vrooli/schemas/scenario-ui-manifest.schema.json` (`$id:
  scenario-ui-manifest/v1`)
- Manifest: `ui/manifest.json`
- Slot reference: [`ui-manifest.md`](../reference/ui-manifest.md)
- Adoption resolver: `scenarios/react-component-library/api/internal/adoptions/pathresolver.go`
