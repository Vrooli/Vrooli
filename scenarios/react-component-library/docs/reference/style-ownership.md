# Style ownership

[`BaseStyles/1.3.5`](../../library/foundations/BaseStyles/versions/1.3.5/BaseStyles.ts) owns shared control defaults and accessibility policy. Each published asset owns its module stylesheet through `StyleSheet` with a `libraryId` and exact version; combine its rules into one CSS string per key. The legacy `name` prop warns and remains for compatibility. See the [StyleSheet source](../../library/foundations/StyleSheet/versions/1.0.2/StyleSheet.ts).

## Workbench chrome

Nocturne and workbench UI-role tokens belong to [`ui/src/theme-tokens/workbench.css`](../../ui/src/theme-tokens/workbench.css); scoped chrome rules belong to [`ui/src/workbench/nocturne.css`](../../ui/src/workbench/nocturne.css), under `.wb-root`. Device, illustration and effect values belong to the typed [`workbench-materials.json`](../../ui/src/workbench/workbench-materials.json) owner and are applied by [`workbenchMaterialStyle.ts`](../../ui/src/workbench/workbenchMaterialStyle.ts) on the shell and popout roots. Material keys preserve the CSS value as authored and identify the source role. Published assets must not import either workbench owner. A collision/leak check remains open; do not treat workbench values as a shared theme.

## Token fallbacks

The `catalog.token-fallback-literal` gate reads approved host/runtime exceptions from [`catalog/config.json`](../../catalog/config.json). Add an exception only for a named host contract with its reason.

## Utility classes

Published asset source must not emit library-owned utility classes. `catalog.utility-class` enforces this boundary; its shrink-only allowlist lives in `catalog/config.json`, and ingest uses the same detector.

## Stylesheet identity

Use `libraryId` plus exact `version` for stylesheet identity. The `catalog.stylesheet-key` gates check valid keys and duplicate registrations.
