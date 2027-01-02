# UI Architecture

Where the UI's code is and why. The pages are in
[`EXPERIENCE.md`](EXPERIENCE.md#information-architecture).

## Two Homes

**[`packages/compute-ui`](../../../../packages/compute-ui/README.md)** draws a
computer, a task, a price, and every panel about them: planning, ending, parking,
receipts, connecting a computer. It holds the typed clients, the one place that
writes money and times, and the rule that a press is sent once. System Monitor
uses the same package, in its own colours.

**`ui/`** holds what only Compute Manager has: its pages, its look, and the
panels for accounts, the watcher, activity and names.

If System Monitor would need it too, it belongs in the package.

## One Address

The browser only calls this app. `ui/server.js` hands Compute Manager's own
services to the API, which passes tasks on to System Monitor and pairing on to
Vrooli Bridge.

System Monitor owns every task, also one planned on a computer's page here. The
API settles who asks before it passes a change on: at this computer a free task
needs no sign-in, and from anywhere else it takes the owner's. What costs money
always takes the owner's. An agent plans in System Monitor itself.

## Source Layout

```
ui/src/
├── account/     # when a provider counts as connected
├── api/         # the clients, all on this app's own address
├── app/         # routes, addresses, and what the pages are mounted in
├── components/  # error pages and the note for a stale answer
├── consts/      # strings and selectors registries
├── fonts/       # Plus Jakarta Sans and its licence
├── i18n/        # English, Japanese and Arabic
├── layout/      # the header, navigation and page title
├── lib/         # saved choices and the profiler
├── pages/       # one file for each page, loaded when it is opened
├── panels/      # panels only this app has
├── savings/     # a saving in words
├── test-utils/  # opens the whole app on an invented state
├── theme/       # light, dark or the computer's own
└── look.css     # this app's colours, type and page layout
```

The component library's error page is used as it is. The rest is drawn here or in
the package, because the agreed design isn't the library's shell.

## Signing In

Looking never asks for it. Money and the owner's settings do: the page then shows the
price as always, and its main button says "Sign in to rent". The sign-in is a panel in
`@vrooli/compute-ui` over whatever needed it, and it draws the states that
`/api/v1/auth/session` names. No page of this app is a sign-in page.

## An Invented World

`@vrooli/compute-ui/fixtures` answers the same services in the browser from
invented data. Tests and `/?scene=<name>` in development use it, and the shipped
app doesn't contain it.

```bash
node ui/scripts/shots.mjs     # pictures every state, and reports faults
node ui/scripts/stories.mjs   # walks whole stories by what is on the screen
```

## Slots Are A Contract

A tool that adds a file asks `ui/manifest.json` which named slot it belongs in. The manifest
declares the directory **and** a default path pattern (e.g.
`{dir}/{ComponentName}.tsx`), so external tools can compute the canonical
filesystem path for a new file given just the component's name and slot.

A component library that publishes `"slot": "layout-nav"` and ships
`SidebarShell` knows — without any per-scenario configuration — that the file
should land at `ui/src/layout/SidebarShell.tsx`. Override the slot's `dir` in
a scenario-level overlay if you've reorganized; the resolver merges that
overlay before computing the new path.

## Files Are Declared Too

Beside `slots`, the manifest's `files` section names the scenario files tooling
reads or writes: `designTokens` (with the `rcl:tokens` managed region markers),
`tailwindTheme`, `tokenMap`, `localeCatalogue` (a `{locale}` pattern with its
default), `selectorRegistry`, `librarySelectors`, `appEntry` and
`stringsRegistry`. `react-component-library adoptions link`, `tokens-sync` and
`obligations` resolve those paths from here, so moving a file is a manifest
edit rather than a library change. An overlay may change a declared path but
may not add keys.

## Adoption Resolver Flow

1. Library declares the component's slot (e.g. `"slot": "layout-nav"`).
2. Resolver looks up the slot in this scenario's UI manifest (this file's JSON
   sibling).
3. Resolver substitutes path-pattern tokens (`{dir}`, `{ComponentName}`,
   `{kebab-name}`, `{camelName}`, `{feature}`, `{locale}`) and returns the path.
4. Scenarios with no manifest fall through to a heuristic (scan for the slot's
   expected dir name) and then a final fallback
   (`ui/src/components/<ComponentName>.tsx`). Both flag warnings on the
   resulting adoption record.

## Experience Contract

[`experience/`](../../experience/README.md) follows the routes in
`ui/src/app/routes.tsx`. When a page is added or removed, change both, and keep
`data-testid` values the same as the bindings there. Then run
`experience-manager spec validate compute-manager --json`.

## Extending The Manifest

- **Add a slot.** Add an entry to `ui/manifest.json`. Keep its `dir` inside
  `ui/src/` and pick a pattern that matches your file-naming convention. The
  schema (`scenario-ui-manifest/v2`) does not enum-restrict slot names — open
  set on purpose.
- **Override a slot in a single scenario.** Drop a partial manifest at
  `.vrooli/ui-manifest.json` in the scenario root; the resolver merges it over
  the template manifest. The overlay may override existing slots, but it may
  not invent new slot names.
- **Add a `postApply` action** (auto barrel-export, route-register,
  i18n-merge). Reserve this for a future schema revision.
  Document the intent in the consuming scenario's PRD until then.

## Cross-References

- Schema: `.vrooli/schemas/scenario-ui-manifest.schema.json` (`$id:
  scenario-ui-manifest/v2`)
- Manifest: `ui/manifest.json` (`contract.schema` is `scenario-ui-manifest/v2`,
  `schemaVersion` is `2.0.0`)
- Adoption resolver: `scenarios/react-component-library/api/internal/adoptions/pathresolver.go`
