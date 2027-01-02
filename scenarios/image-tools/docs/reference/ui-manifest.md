# UI ownership

## Shared contract

The [scenario manifest](../../ui/manifest.json) points to the exported application shell and the directories used by the adoption resolver. Shared UI primitives keep their existing versions. See the [shared guide](../../../template-manager/docs/reference/ui-manifest.md) for slot semantics.

## Scenario details

[Home](../../ui/src/app/Home.tsx) establishes access before mounting the library, then selects a safe starting route. Only the pairing page can bypass the owner shell. It consumes a single-use token from the fragment.

Use [the UI architecture](../concepts/UI-ARCHITECTURE.md) to locate the photo, studio and house components. The application name is translated in the locale files. Browser selectors and generated tool IDs serve different consumers. Run `make requirements-check` for selectors and `make capability-check` for tools.
