# Brand Manager requirements

The [PRD](../PRD.md) defines operational targets. [The registry](index.json) imports the requirements for each capability. A module’s `prd_ref` connects it to the relevant target. Keep each requirement ID stable when a test moves.

## Validation

Each validation entry identifies the phase and evidence for one behavior. Run Test Genie from the repository root with `test-genie execute brand-manager --wait`. Follow the reported wait command for a server-owned run. Test Genie synchronizes requirement evidence from the phase results. A passing phase can still leave an individual requirement without fresh evidence.

## Lifecycle

- Use package tests for the store, catalog, artwork, provider and delivery contracts. Reference the test file relative to this scenario and include the requirement ID when adding a test annotation.
- Use the [isolated browser and CLI rehearsals](../docs/QUICKSTART.md) for multi-step edits, approvals and app writes. Retain the browser log alongside the test result.
- Check the [library guide](../docs/guides/library.md) before adding a new intake path. Importing a brand must leave the source app unchanged until a delivery is confirmed.
- Keep planned framework extensions and portfolio adoption separate from tested operations. Add evidence when each extension ships.

See the [requirement schema](../../test-genie/docs/reference/requirement-schema.md) and [synchronization rules](../../test-genie/docs/phases/business/requirements-sync.md).
