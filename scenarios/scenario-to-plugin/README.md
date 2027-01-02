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

For a local [Vega snapshot](../system-monitor/plugin/INSTALL.md), run
`make -C scenarios/system-monitor plugin-client` from the repository root on
Linux. Open **Agent plugin** in [Deployment Manager](../deployment-manager/docs/guides/shops.md#ai-directories)
for a private package, isolated installation, discovery and download.
The client reads aggregate metrics from a local Vega installation only.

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

For stable service clients, configure these values on the packaging
service. The preparation API returns configuration status, the public
coordinate and normalized blocker codes. Keep credentials out of profiles.

- `PLUGIN_DEPLOYMENT_PROFILES` maps each scenario ID to its exact Deployment
  Manager profile ID as a JSON object. Set `DEPLOYMENT_MANAGER_API_BASE`
  to that service’s base URL. Provision the two declared
  [service principals](.vrooli/service-principals.json) through the
  credential authority. The writer reports only its own ramp evidence.
  The reader checks the release decision.
- `PLUGIN_REGISTRY` identifies the HTTPS repository. Use a repository
  dedicated to this package. The stable tag can identify only one build.
- `SCENARIO_TO_PLUGIN_SCANNER_FINDINGS` contains the scanner’s JSON array
  for the archive. `SCENARIO_TO_PLUGIN_SCANNER_DIGEST` must equal its
  `sha256:` digest. High, critical or unknown severities stop release.
- `SCENARIO_TO_PLUGIN_ATTESTATION_DIR` contains the signing pipeline’s
  `cosign.signature.json`, `provenance.intoto.json`,
  `provenance.intoto.json.sig` and `bom.json`. The owner checks the
  Cosign bundle structure and digest and the CycloneDX format. The
  pipeline remains responsible for validating the Cosign certificate chain.
- `SCENARIO_TO_PLUGIN_PROVENANCE_PUBLIC_KEY` pins the build pipeline’s raw
  Ed25519 public key, encoded in standard base64. Configure it independently
  of the evidence directory. Keep the private key on the trusted builder.

### Signed source record

The builder must derive the scenario, revision and archive digest from its
own checkout and output. It signs the exact bytes of
`provenance.intoto.json` with Ed25519 and writes the detached signature
as standard base64 in `provenance.intoto.json.sig`. The supported in-toto
statement contains these fields. Replace placeholders with the actual build
values and include the builder’s remaining SLSA fields.

```json
{
  "_type": "https://in-toto.io/Statement/v1",
  "predicateType": "https://slsa.dev/provenance/v1",
  "subject": [
    {"name": "agent-plugin.tar.gz", "digest": {"sha256": "<archive SHA-256 hex>"}}
  ],
  "predicate": {
    "buildDefinition": {
      "externalParameters": {"scenario": "system-monitor"},
      "resolvedDependencies": [
        {"name": "source", "digest": {"gitCommit": "<full lowercase Git commit>"}}
      ]
    }
  }
}
```

The verifier requires a single archive subject and exactly one dependency
named `source`. It checks the signature, app, commit and digest before a
passing release verdict and again for stable publication. It refuses
unsigned or mismatched records, even when a human already approved the
commit. A private working-copy package needs no signing setup and cannot
supply a release verdict.

Use `GET /api/v1/preparation/{scenario}?profile=…` for prerequisites.
`POST` to the same path with `compose`, `verify` or `qualify` in `action`.
Nashira adds profile version checks, stores the last private report and
requires an operator to select a release. Qualification reports the package
ID as the evidence run, on platform `tool` and a Linux host. The release
gate requires this same run and human decision before stable publication.
Verify the registry manifest after publication. To withdraw, remove the
package at the registry and check access there.

- [Scenario quickstart](docs/QUICKSTART.md)
- [Architecture and ownership](docs/concepts/ARCHITECTURE.md)
- [Deployment and operations](docs/operations/DEPLOYMENT.md)
- [Security](docs/internal/SECURITY.md)
- [Open issues](docs/internal/PROBLEMS.md)
