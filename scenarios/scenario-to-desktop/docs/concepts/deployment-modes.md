# Deployment Modes & Server Types

Use this page to choose the desktop deployment shape before generating a build.
It is a mode reference, not a release approval. Resource target selection, host
requirements, degradation, and artifact delivery follow the [resource
deployment contract](../../../../docs/resources/deployment-contract.md). The
evidence status and communication claims follow the [canonical evidence and
tier contract](../../../../docs/reference/scenario-to-desktop-evidence-and-tier-contract.md).

## Deployment Modes
| Mode | Purpose | When to use | Bundling | Requires Proxy URL |
|------|---------|-------------|----------|--------------------|
| `bundled` | Desktop app with verified private scenario services and selected resources | Use when the dependency plan is eligible and native readiness is evidenced | Yes | No |
| `external-server` (thin client) | Desktop shell calls a running Tier 1 scenario API | Use when the server remains the source of truth | No | Yes |
| `cloud-api` | Reserved future mode for a cloud-friendly API | Do not use; no supported implementation | Planned | No |

## Server Types
| Server Type | What it does | Typical target | Notes |
|-------------|--------------|-----------------|-------|
| `bundled` | Runtime supervisor manages all services inside the app | **Recommended** - full offline capability | Most stable for end users |
| `external` | Points UI/API to an existing server URL (LAN or Cloudflare) | Thin clients | Requires running server |
| `static` | Ships only the built UI assets | Static-only scenarios | No API proxy; good for SPA utilities |
| `node` | Runs a bundled Node entrypoint | Node microservices | Ensure ports/env are configured |
| `executable` | Spawns a packaged binary | Go/Rust/other binaries | Health/port checks required |

## Evidence journey selection

| Mode | Journey baseline | Smoke target | Probes |
|---|---|---|---|
| `bundled` | `bundled.private.v1`, the selected scenario fixture, or a provider-owned browser journey | Private runtime ports reported by the bundle supervisor | Runtime readiness, bundled service identity, and provider semantic assertions |
| `external-server` (thin client) | `tier2.tier1.thin-client.v1`, the selected scenario fixture, or a provider-owned journey | A named isolated Tier 1 instance, never the operator's live port | Application identity, route class, and provider response |
| `static` | `desktop.launch.baseline` | The generated local UI | Window readiness and visual capture |

The selection order, sidecar/manifest recording, and refusal dispositions are
defined by the [canonical evidence and tier contract](../../../../docs/reference/scenario-to-desktop-evidence-and-tier-contract.md).

## Quick Decisions
- **Desktop app for end users?** Use `deployment_mode=bundled` only after the selected dependency matrix is ready; the resulting offline claim is evidence-gated.
- **Shared server backend?** Use `deployment_mode=external-server`, `server_type=external`, provide proxy URLs
- **UI-only utility?** `server_type=static` with a built `ui/dist`
- **Custom runtime?** `server_type=node|executable` with proper port and health configuration

## Bundled Mode (Recommended)

The bundled mode creates a private desktop application. It can support offline
operation only when every required dependency has a verified local artifact and
the journey evidence proves the resource-native operation.

The bundled UI serves bundle assets and the health path locally, and routes every
other request to the bundled API. This rule is structural: it does not list
scenario names, protocol-specific paths, or a path-prefix allowlist. Every
bundled child receives only the runtime environment allowlist and variables
declared by the bundle manifest. The runtime records resolved paths and adopted
host-session count before it makes a screen-content claim.

```bash
# Create deployment profile
deployment-manager profile create my-profile my-scenario --tier 2

# Build bundled desktop app
deployment-manager deploy-desktop --profile my-profile
```

This currently handles:
- Bundle manifest generation with dependency swaps
- Cross-compilation/staging of scenario service binaries for target platforms
- Signed checksum verification and staging of resource artifacts selected by
  `deployment.profiles.desktop` into `resource-deployment-plan.json`
- Electron wrapper generation with runtime supervisor
- Platform installers (Windows/macOS/Linux)

Before a bundled build can claim portability, the deployment pipeline must also
resolve every required resource for the requested OS/architecture. The target
result is `ready`, `warning`, or `error`: a Docker Desktop requirement is a
warning/conditional path, a declared fallback may permit degradation, and an
unsupported required resource is a build error. Supply a signed Vrooli release
directory through `resource_artifact_root` when a required profile uses a
`bundled-*` mode; the bundle stage rejects source builds and unsigned or altered
artifact inputs.

Embedded scenario peers are materialized with their declared source/build
inputs under `peers/<scenario>/...`. `embed` requires that local source and its
required active resources; `either` uses a local peer when present and otherwise
keeps the discovery route. `include_ui` controls only the peer UI. Peer API/UI
ports resolve at call time: an in-range full peer record takes precedence, and
an embedded fallback is used only when its recorded version satisfies the
declared `versionRange`. Bundle manifests contain no static peer environment
bindings.

## Thin Client Mode

Use thin client when users connect to the same server. Configure the external
server URL and deployment mode in the UI, then start the packaging pipeline:

```bash
scenario-to-desktop pipeline run "my-scenario"
```

## References
- Bundled desktop tutorial: `../deployment-manager/docs/tutorials/hello-desktop-walkthrough.md`
- Runtime supervisor: `runtime/README.md`
- [Tier 2 desktop overview](../../../../scenarios/deployment-manager/docs/tiers/tier-2-desktop.md)
