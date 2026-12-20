# Scenario to Plugin

Package a scenario for an agent host. The Go [pipeline](api/handlers/pipeline/)
reads the scenario's `.vrooli/service.json`, composes an Agent Plugin with
its selected skills, validates commands against the scenario CLI manifest,
and rehearses the installation. SQLite records package identity and gate
results. Deployment Manager owns the release decision.

## Inspect and compose

With Scenario to Plugin running, use the [CLI](cli/manifest.json) to find
the first missing prerequisite. For a service client, build the declared
executable before composition.

```sh
make -C scenarios/device-control verification-package
scenario-to-plugin readiness list
scenario-to-plugin package compose device-control
scenario-to-plugin package show "$package_id"
scenario-to-plugin distribution report device-control scenarios/device-control/cli/manifest.json
```

The package record contains the source revision, artifact root and SHA-256
of `.agent-plugin.tar.gz`. Composition writes local files. The distribution
report checks skill command groups against the target manifest. Publishing
requires the separately governed release and channel checks.

## Distribute a service client

The [Device Control declaration](../device-control/.vrooli/service.json)
packages website verification for agents that already have service access.
A client declaration has these properties.

- MCP uses `user_config` and launches the one declared executable through a
  plugin-relative `./` command. The executable lives in `bin/` beside the
  installer. The standalone resource list is empty.
- The scenario supplies a user-scoped shell installer, a sibling
  `INSTALL.md`, and one or more skills under `skills/<name>/SKILL.md`.
  Their source files must be regular files inside the scenario.
- Composition includes `plugin.json`, `mcp.json`, the selected skill files,
  the executable and installer, instructions and a generated `SHA256SUMS`.
  The client receives its connection settings at launch. Browser assets,
  server programs, local data and service credentials stay with their owners.

The [client rehearsal](api/handlers/pipeline/client.go) verifies that the
saved archive matches the composed files. Linux Bubblewrap creates a fresh
home with no network or workspace access. The installer must verify its
bundled bytes offline, install twice, then expose the declared tool through
MCP initialization and discovery. A missing sandbox or failed discovery
leaves the gate closed. Full applications use their own runtime rehearsal.

For an end-to-end local example, run this from the repository root on a
[provisioned Linux worker](../device-control/verification/README.md).

```sh
make -C scenarios/device-control verification-qualify OUT="$PWD/tmp/verification-qualification"
```

Use a fresh output directory. This produces a private archive, exercises
a detached rehearsal signature with a synthetic in-memory key and runs the
installed client against a disposable HTTPS browser fixture.
[Release qualification](../device-control/verification/RELEASE.md) covers
full hosted delivery and the remaining release gates. See
[standalone installation](../device-control/verification/INSTALL.md) for
checksum validation, client configuration, exit codes and evidence review.

## Release evidence

Conformance checks the skill files, CLI references, installer privileges
and checksums. A local rehearsal can run independently of publication.
Managed attestation and publication also depend on digest-bound scan,
signature, provenance, SBOM and release evidence. A package hash alone
cannot authenticate its producer. Obtain it from a trusted release channel
before installing.

- [Scenario quickstart](docs/QUICKSTART.md)
- [Architecture and ownership](docs/concepts/ARCHITECTURE.md)
- [Deployment and operations](docs/operations/DEPLOYMENT.md)
- [Security](docs/internal/SECURITY.md)
- [Open issues](docs/internal/PROBLEMS.md)
