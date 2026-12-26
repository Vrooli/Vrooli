# Browser architecture

## Scenario details

[Home](../../ui/src/app/Home.tsx) checks access before mounting the library. It provides navigation, the current owner mode, imports, notifications and Send out. The viewer and Studio take the whole window. Other pages share the rail or bottom bar.

[Photos](../../ui/src/photos) owns date grouping, the mounted row window, viewer zoom, review and file selection. [Studio](../../ui/src/studio) reads the tool manifest and edits one revision at a time. [House](../../ui/src/house) owns model choices, activity, local preferences and capacity. The two larger bundles load on demand.

## Shared contract

- Use the API base resolver for every URL, including media. Keep direct links under the proxy basename.
- React Query owns cached reads. Include the library and access mode in keys. Drop private state on an owner change.
- Use [the controls](../../ui/src/app/controls.tsx) for icon buttons, errors and sheets. Preserve keyboard return and an accessible name.
- Add labels to all three catalogs. Run `pnpm strings:gen` from `ui`. [useWords](../../ui/src/app/words.ts) maps labels shared with the generated catalog.
- The [selector registry](../../ui/src/consts/selectors.ts) represents mounted controls. Run `pnpm selector:manifest` after editing it and `test-genie registry build` in the scenario after changing a workflow.

[Design](../../DESIGN.md) defines the visual contract. [Testing](../internal/TESTING.md) exercises the compiled app against a disposable server.
