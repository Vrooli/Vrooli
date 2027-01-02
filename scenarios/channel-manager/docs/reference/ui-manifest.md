# UI ownership

## Shared contract

See the [shared UI manifest reference](../../../template-manager/docs/reference/ui-manifest.md) for reusable component metadata.

## Scenario details

The [UI manifest](../../ui/manifest.json) declares the [workspace shell](component-library-gaps.md). The [v7 design](../../DESIGN.md) and [workspace source map](../concepts/UI-ARCHITECTURE.md) describe the running product. The [experience index](../../experience/index.json) owns route identity and operator intent. Validate changes with `experience-manager spec validate channel-manager --json`.
