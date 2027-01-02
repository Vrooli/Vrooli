# UI manifest

## Shared contract

The component adoption resolver reads [the UI manifest](../../ui/manifest.json). Slots describe supported paths for tooling. The active entry is [index.html](../../ui/index.html).

## Scenario details

The Manual uses the library as its home screen. See [UI architecture](../concepts/UI-ARCHITECTURE.md) for the runtime owners and [design](../../DESIGN.md) for the responsive layout. Selector names come from [the selector registry](../../ui/src/consts/selectors.ts). Regenerate the machine-readable manifest with `pnpm selector:manifest` from the UI directory.
