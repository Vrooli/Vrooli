# Choose a starting point

## Initialization Protocol

**For a first photo**, use the [quickstart](QUICKSTART.md). Open an existing picture to change it. Use Make to start from a description, pose, sketch or several pictures.

**For a large collection**, decide where your originals should live before importing. [The library guide](reference/library.md) covers copied and linked files, Google Photos, Immich, phone pairing and recovery.

**For a shared computer**, read [Access and Guest view](reference/api-endpoints.md#access-and-guest-view). Guest view is a temporary restriction for the current owner. Separate accounts require a shared deployment with verified identity.

## Architecture Rules

**For automation**, start with [the tools](reference/tools.md). Use the [CLI](reference/cli-commands.md) or [service](reference/api-endpoints.md). Store the returned job or revision ID. Consult [permissions](reference/permissions.md) when a caller changes the audience or intended use.

**For maintainers**, read the [architecture](concepts/ARCHITECTURE.md), [data model](concepts/DATA.md) and [integration contracts](concepts/INTEGRATIONS.md). The [requirements registry](../requirements/README.md) points at the tests. [Testing](internal/TESTING.md) distinguishes reproducible checks from evidence that requires actual people, devices or providers.

## Adding a tool

Define the inputs and settings in the [tool list source](../api/internal/capability/manifests.seed.json). Register its runner and keep the existing permission and export checks. From the scenario root, run `make capability-gen capability-check capability-e2e`. Confirm the new tool appears in discovery, the CLI and Studio. The temporary tool test exercises these paths without changing the live registry.

**For operators**, use the [runbook](operations/RUNBOOK.md) and [capacity guide](reference/house.md). [Release gates](internal/PROGRESS.md) describe what still needs evidence. A working local build carries no right to redistribute a model or publish a store listing.
