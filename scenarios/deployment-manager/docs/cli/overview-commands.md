# Deployment Manager CLI

Use `deployment-manager help` for installed commands and the [CLI reference](../../cli/README.md) for installation. Start with the [lookup table](../CHEATSHEET.md).

## Migrating scripts

* Replace dependency analysis with Scenario Dependency Analyzer queries. Resolve incompatibilities in the app before building it. Existing profile substitutions remain readable by bundle export.
* Replace percentage scores with [target evidence](../guides/evidence-contract.md) tied to the candidate.
* Use [desktop preparation](deployment-commands.md) to preview a build. Use a release ID to inspect an existing release. The generic deploy command never dispatched a build.
* For an updated client, inspect its release receipt. Nashira no longer accepts arbitrary telemetry uploads.
