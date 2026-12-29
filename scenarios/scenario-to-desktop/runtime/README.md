# Desktop Bundle Runtime

The `bundleruntime` package provides the supervisor component for Vrooli desktop bundles. It orchestrates service lifecycles, manages secrets, handles health monitoring, and exposes a control API for Electron shell integration.

## Architecture Overview

```mermaid
flowchart TB
    subgraph Electron["Electron Shell"]
        UI[User Interface]
        IPC[IPC Bridge]
    end

    subgraph Runtime["Bundle Runtime Supervisor"]
        direction TB

        subgraph Core["Core Components"]
            SUP[Supervisor]
            API[Control API]
        end

        subgraph Lifecycle["Service Lifecycle"]
            LAUNCH[Service Launcher]
            HEALTH[Health Checker]
            DEPS[Dependency Resolver]
        end

        subgraph Resources["Resource Management"]
            PORTS[Port Allocator]
            SECRETS[Secret Manager]
            MIG[Migration Runner]
            ENV[Environment Renderer]
        end

        subgraph Platform["Platform Integration"]
            GPU[GPU Detector]
            PW[Playwright Setup]
            ASSETS[Asset Verifier]
            TEL[Telemetry Recorder]
        end
    end

    subgraph Services["Managed Services"]
        SVC1[API Service]
        SVC2[Worker Service]
        SVC3[Database]
    end

    subgraph Storage["Persistent Storage"]
        SSTORE[Native OS credential store]
        MFILE[migrations.json]
        TFILE[telemetry.jsonl]
        LOGS[Service Logs]
    end

    UI --> IPC
    IPC <-->|HTTP + Bearer Token| API

    SUP --> LAUNCH
    SUP --> HEALTH
    SUP --> PORTS
    SUP --> SECRETS
    SUP --> MIG
    SUP --> GPU
    SUP --> TEL

    LAUNCH --> DEPS
    LAUNCH --> ENV
    LAUNCH --> PW
    LAUNCH --> ASSETS
    LAUNCH --> SVC1 & SVC2 & SVC3

    HEALTH --> SVC1 & SVC2 & SVC3

    SECRETS --> SSTORE
    MIG --> MFILE
    TEL --> TFILE
    SVC1 & SVC2 & SVC3 --> LOGS

    classDef core fill:#4a90d9,stroke:#2c5282,color:#fff
    classDef lifecycle fill:#48bb78,stroke:#276749,color:#fff
    classDef resources fill:#ed8936,stroke:#c05621,color:#fff
    classDef platform fill:#9f7aea,stroke:#6b46c1,color:#fff
    classDef external fill:#718096,stroke:#4a5568,color:#fff

    class SUP,API core
    class LAUNCH,HEALTH,DEPS lifecycle
    class PORTS,SECRETS,MIG,ENV resources
    class GPU,PW,ASSETS,TEL platform
    class UI,IPC,SVC1,SVC2,SVC3,SFILE,MFILE,TFILE,LOGS external
```

## Startup Sequence

```mermaid
sequenceDiagram
    participant E as Electron
    participant S as Supervisor
    participant C as Control API
    participant SVC as Services

    E->>S: NewSupervisor(opts)
    E->>S: Start(ctx)

    activate S
    S->>S: Create app data directory
    S->>S: Resolve declared credentials from the native authority
    S->>S: Load migration state
    S->>S: Generate/load auth token
    S->>S: Allocate ports
    S->>S: Detect GPU
    S->>C: Start HTTP server

    alt Secrets Available
        S->>SVC: Launch services (dependency order)
        loop For each service
            S->>S: Wait for dependencies
            S->>S: Render environment
            S->>S: Apply secrets
            S->>S: Run migrations
            S->>S: Verify assets
            S->>SVC: Start process
            S->>SVC: Monitor health
        end
    else Secrets Missing
        S->>S: Wait for secrets via API
    end
    deactivate S

    E->>C: GET /healthz (poll)
    C-->>E: {"status": "ok"}

    E->>C: GET /readyz
    C-->>E: {"ready": true/false, "details": {...}}
```

## Provider and footprint invariants

The runtime is a Tier-2 application, but it must cooperate with other Vrooli
tiers on the same host. For a resource that can be shared, the embedding shell
may provide a `PrioritySharedServiceResolver`. Its candidates are attempted in
this fixed order:

1. the locally running Tier-1 Vrooli control plane;
2. another running desktop application's authenticated broker;
3. the verified private resource artifact inside this bundle.

The first two candidates must provide their own loopback endpoint, scoped
credential, expiry, and user-consent decision. The desktop runtime never scans
arbitrary ports, accepts a caller-supplied resource endpoint, or grants a
shared provider lifecycle authority. If an external candidate is unavailable
or expired, the private bundle remains usable and receives no stale external
credential. `ServiceStatus.Provider` records the winning provider tier without
exposing endpoint or credential material.

Bundle packaging is similarly explicit: UI payloads are staged only for UI
services explicitly listed in the selected bundle manifest. Supporting
scenarios/resources that are merely cataloged are represented by declarative
manifests and API/CLI artifacts only; their UI directories are not copied into
the bundle. This keeps the artifact small while preserving the runtime's
ability to communicate with those supporting components.

These are security and portability invariants, not optimizations. Changes to
provider selection or catalog staging require tests covering Tier-1 preference,
desktop-peer fallback, private fallback, and the absence of auxiliary UI
payloads.

## Human identity and application authentication

The runtime has two separate authentication concerns:

1. The supervisor's loopback bearer token authenticates the Electron shell to
   the supervisor control API.
2. The bundled scenario's selected authentication mode determines whether a
   human identity is required for scenario use.

The supervisor token is never a human principal, scenario capability, LPBS
entitlement, or subscription proof.

The bundle manifest declares one of these modes:

| Mode | Runtime behavior |
|---|---|
| `personal_local` | Current OS user operates a private bundle without human sign-in by default. |
| `local_multi_user` | A private local authenticator realm supplies human sessions and account selection; its declared provider service starts only in this mode. |
| `remote_vrooli` | The desktop app uses the configured Tier 1 identity and authorization boundary. |
| `shared_provider` | A broker supplies an expiring, scoped provider lease. |

The runtime must preserve the selected mode, keep provider credentials in the
native credential authority, and report provider absence or expiry as a typed
status. It must not silently expose a private service to other users or change
to a remote provider because the private artifact is unavailable.

Mode selection is persisted as non-secret state and takes effect on the next
managed restart. `personal_local` therefore remains offline-capable and does
not start an optional local authenticator; `local_multi_user` starts its
declared authenticator service so the operator can complete first-run
enrollment, sign-in, account switching, and revocation through that provider.
If the provider is not declared or a shared lease is unavailable or expired,
the runtime refuses the networked mode rather than falling back silently.

LPBS website authentication and commercial entitlement are separate. A
desktop app may redeem an explicit, one-time account-linking or entitlement
flow, but it must not copy a website session or admin JWT into the bundle.

## File Structure

### Top-Level (Orchestration Layer)

| File | Purpose |
|------|---------|
| `supervisor.go` | Core `Supervisor` struct with `Start()`, `Shutdown()`, and factory functions |
| `control_api.go` | HTTP handlers for `/healthz`, `/readyz`, `/status`, `/ports`, `/logs`, `/secrets`, `/shutdown` |
| `service_launcher.go` | Process lifecycle: start, stop, health monitoring |
| `migrations.go` | Migration orchestration and execution |
| `types.go` | Type aliases re-exported from domain packages |
| `utils.go` | Shared utility functions |

### Domain Packages

| Package | Purpose |
|---------|---------|
| `infra/` | Infrastructure abstractions (clock, filesystem, network, process) |
| `manifest/` | Bundle manifest schema and loading |
| `ports/` | Dynamic port allocation within configurable ranges |
| `secrets/` | Secret storage, loading, and injection |
| `health/` | Readiness and health checking (HTTP, TCP, command, log_match) |
| `gpu/` | Cross-platform GPU detection and requirements |
| `assets/` | Asset verification and Playwright environment setup |
| `env/` | Environment variable templating with `${data}`, `${bundle}`, `${svc.port}` |
| `migrations/` | Migration state tracking |
| `telemetry/` | JSONL event recording for debugging and analytics |
| `errors/` | Structured error types for better error handling |
| `deps/` | Dependency resolution (topological sort) |
| `testutil/` | Mock implementations for testing |
| `cmd/` | CLI entry points (`runtime` daemon, `runtimectl` CLI) |

## Usage

### Basic Usage

```go
package main

import (
    "context"
    "log"
    "os/signal"
    "syscall"

    bundleruntime "scenario-to-desktop-runtime"
    "scenario-to-desktop-runtime/manifest"
)

func main() {
    // Load manifest
    m, err := manifest.LoadManifest("bundle.json")
    if err != nil {
        log.Fatal(err)
    }

    // Create supervisor
    supervisor, err := bundleruntime.NewSupervisor(bundleruntime.Options{
        Manifest:   m,
        BundlePath: "/path/to/bundle",
    })
    if err != nil {
        log.Fatal(err)
    }

    // Start with cancellation context
    ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer cancel()

    if err := supervisor.Start(ctx); err != nil {
        log.Fatal(err)
    }

    // Wait for shutdown signal
    <-ctx.Done()
    supervisor.Shutdown(context.Background())
}
```

`Supervisor.Done()` closes after shutdown returns. Command hosts must not exit
on the internal cancellation context: service/resource cleanup may still be
running. Shutdown requests native service stops before cancelling their process
contexts, allowing application cleanup hooks to complete. Deadline escalation
and harness containment remain distinct from a successful native shutdown.
If `Start` returns an error after publishing the control endpoint, it releases
the listener, IPC port, peer record and any bundled resources already started.
Callers can report the error directly; calling `Shutdown` afterward is safe.

### Command-Line Tools

**Runtime Daemon:**
```bash
# Start the runtime with a manifest
runtime --manifest bundle.json

# Override app data directory
runtime --manifest bundle.json --app-data /custom/data/dir

# Dry-run mode (no actual service launches)
runtime --manifest bundle.json --dry-run
```

**Runtime Control CLI:**
```bash
# Check runtime health
runtimectl health

# Check service readiness
runtimectl ready

# Get allocated ports
runtimectl ports

# Get specific service port
runtimectl port --service api --port-name http

# View service logs
runtimectl logs --service api --lines 100

# Trigger shutdown
runtimectl shutdown
```

### Catalog-enabled desktop bundles

The packager builds one supervisor binary and a native `bin/vrooli` entry point. Windows uses `bin\vrooli.exe`. Invoke the entry point from the app’s `resources/bundle` folder. The portable CLI uses the same command implementation as the standalone `runtimectl` tool.

```sh
bin/vrooli health
bin/vrooli ready
bin/vrooli ports
bin/vrooli scenario port vrooli-onboarding API_PORT --json
```

For the local app, [endpoint discovery](internal/desktopcli/command.go) requires a live record for this scenario and version with its current process identity. The token must be private and its relative location must match the bundled manifest. A stopped or outdated copy cannot target the replacement. The packaged command rejects endpoint and token overrides. The standalone tool supports explicit connections. Both allow flags for a command before or after its name. Renderer profile queries work without a running supervisor.

The [installed app controller](installed_apps.go) accepts authenticated start, status, window and stop requests for supported personal desktop profiles. It verifies the release against the pinned catalog and checks the active user’s installed files before starting the child. A private package with no startup evidence is available for inspection only. The child gets its own data directory and temporary proof file. Readiness requires rejection of a direct unauthenticated request as well as acceptance of a scoped one.

Electron opens the selected app in a separate in-memory session. Only the intended app origin reaches its [local UI service](installed_app_ui.go). Closing the app window stops that instance. A stale window cannot stop its replacement. Closing the launcher leaves open app windows usable. Closing the last window ends the session under the normal application lifecycle.

## Supervisor Validation Loop (Dry-Run)

Use the fixture bundle to validate the supervisor without packaging or installing:

```bash
runtime --manifest testdata/fixture-bundle/bundle.json \
  --app-data /tmp/vrooli-runtime-fixture \
  --dry-run
```

In another shell:

```bash
runtimectl --app-data /tmp/vrooli-runtime-fixture health
runtimectl --app-data /tmp/vrooli-runtime-fixture ready
curl -H "Authorization: Bearer $(cat /tmp/vrooli-runtime-fixture/runtime/auth-token)" \
  http://127.0.0.1:47710/validate
```

The fixture requires `API_KEY`, so readiness stays false until secrets are posted:

```bash
curl -H "Authorization: Bearer $(cat /tmp/vrooli-runtime-fixture/runtime/auth-token)" \
  -H "Content-Type: application/json" \
  -d '{"secrets":{"API_KEY":"fixture"}}' \
  http://127.0.0.1:47710/secrets
```

## Control API Endpoints

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/healthz` | GET | No | Basic runtime health (for Electron startup gate) |
| `/readyz` | GET | Yes | Detailed service readiness status |
| `/status` | GET | Yes | Runtime instance metadata (instance id, start time, manifest hash) |
| `/ports` | GET | Yes | Current port allocation map |
| `/features` | GET | Yes | Resolve an explicit owner feature and optional version range at call time |
| `/components` | GET | Yes | Signed available releases and installed component state |
| `/components` | POST | Yes | Verify and stage a signed component; activate on restart |
| `/components` | DELETE | Yes | Stop and remove a component; requires explicit `keep_data` choice |
| `/logs/tail` | GET | Yes | Tail service log file (`?serviceId=X&lines=N`) |
| `/secrets` | GET | Yes | List secrets with has_value status |
| `/secrets` | POST | Yes | Submit secret values |
| `/telemetry` | GET | Yes | Get telemetry file path and upload URL |
| `/validate` | GET | Yes | Validate manifest, binaries, and assets (no launches) |
| `/shutdown` | GET | Yes | Initiate graceful shutdown |

**Authentication:** Bearer token from `{app_data}/runtime/auth-token`

Feature selection prefers a healthy compatible full application that explicitly
advertises the requested owner feature. It then uses an explicit embedded peer
binding or a verified installed component. Embedded and installed bindings stay
local to the host runtime; slices never satisfy bare scenario discovery or
advertise themselves as full applications. Selecting a full application stops
the local copy; a later call can restart it after the full application closes.
Owner declarations live in `.vrooli/desktop-features.json`; packaged slices carry
their feature declarations in signed catalog entries. Installed data lives
separately from immutable code generations and survives removal only when chosen.
Signed feature declarations must select a declared port in their own owner service
graph. An update retains its previous signed generation until the new services
pass readiness. Failed activation re-verifies and restores the previous compatible
generation, keeps user data, and preserves the host's existing port bindings.
If no healthy, trusted, compatible generation remains, the optional component
stays unavailable with a reason in Integrations while the host continues running.

```bash
curl -H "Authorization: Bearer $(cat ~/.config/myapp/runtime/auth-token)" \
     http://127.0.0.1:47710/readyz
```

## Validation FAQ

- Why does `/readyz` show `ready=false` in dry-run? Required secrets (like `API_KEY`) are missing, so the supervisor waits.
- What does `/healthz` mean? The control API is up and the supervisor initialized.
- What does `/validate` check? Manifest shape plus bundle files (binaries/assets) on disk; it does not run services.
- Where are the auth token and IPC port? `{app_data}/runtime/auth-token` and `{app_data}/runtime/ipc_port`.
- How do I reset the loop? Stop the runtime and delete the app data directory.

## Manifest Schema

The runtime is driven by a `bundle.json` manifest:

```json
{
  "schema_version": "0.1",
  "target": "desktop",
  "app": {
    "name": "My App",
    "version": "1.0.0"
  },
  "ipc": {
    "mode": "http",
    "host": "127.0.0.1",
    "port": 47710,
    "auth_token_path": "runtime/auth-token"
  },
  "telemetry": {
    "file": "runtime/telemetry.jsonl",
    "upload_url": "https://api.example.com/telemetry"
  },
  "ports": {
    "default_range": {"min": 47000, "max": 48000},
    "reserved": [47710]
  },
  "secrets": [
    {
      "id": "API_KEY",
      "class": "user_prompt",
      "required": true,
      "prompt": {"label": "API Key", "hint": "Your API key from dashboard"},
      "target": {"type": "env", "name": "API_KEY"}
    }
  ],
  "services": [
    {
      "id": "api",
      "type": "backend",
      "binaries": {
        "linux-x64": {"path": "bin/api-linux", "args": ["--port", "${api.http}"]},
        "darwin-x64": {"path": "bin/api-darwin"},
        "win-x64": {"path": "bin/api.exe"}
      },
      "env": {
        "LOG_LEVEL": "info",
        "DATA_DIR": "${data}/api"
      },
      "ports": {
        "requested": [{"name": "http", "range": {"min": 47000, "max": 47100}}]
      },
      "health": {
        "type": "http",
        "path": "/health",
        "port_name": "http",
        "interval_ms": 1000,
        "timeout_ms": 5000,
        "retries": 3
      },
      "readiness": {
        "type": "health_success",
        "timeout_ms": 30000
      },
      "data_dirs": ["api/data", "api/cache"],
      "log_dir": "logs/api.log",
      "secrets": ["API_KEY"],
      "dependencies": ["database"],
      "migrations": [
        {
          "version": "v1",
          "command": ["bin/migrate", "up"],
          "run_on": "always"
        }
      ]
    }
  ]
}
```

## Health Check Types

| Type | Description | Configuration |
|------|-------------|---------------|
| `http` | HTTP GET to endpoint, expects 2xx | `path`, `port_name` |
| `tcp` | TCP connection attempt | `port_name` |
| `command` | Execute command, expect exit 0 | `command` |
| `log_match` | Regex match in log file | `path` (regex pattern) |

## Readiness Check Types

| Type | Description | Configuration |
|------|-------------|---------------|
| `health_success` | Poll health check until success | `timeout_ms` |
| `port_open` | Wait for TCP port to accept connections | `port_name`, `timeout_ms` |
| `log_match` | Wait for pattern in logs | `pattern`, `timeout_ms` |
| `dependencies_ready` | Wait for dependent services | (none) |

`health_success` probes immediately and waits 100 ms between failed probes.
The readiness `timeout_ms` (default 30 seconds) bounds the startup window;
`health.interval_ms` and `health.retries` do not shorten that window.
Cancellation and deadline expiry interrupt the wait between probes. HTTP,
TCP and command probes inherit the startup context and retain a 2 second ceiling.
Port readiness shares context-aware TCP dialing with a 500 ms probe limit and
cancellable 250 ms retry waits. `CheckOnce` keeps the configured health timeout
for an individual monitoring request.

## GPU Requirements

Services can declare GPU requirements:

| Requirement | Behavior |
|-------------|----------|
| `required` | Error if no GPU detected |
| `optional_with_cpu_fallback` | Use GPU if available, otherwise CPU (silent) |
| `optional_but_warn` | Use GPU if available, otherwise CPU (telemetry warning) |

Environment variables set:
- `BUNDLE_GPU_AVAILABLE`: "true" or "false"
- `BUNDLE_GPU_MODE`: "gpu" or "cpu"

## Telemetry Events

Events recorded to JSONL file:

| Event | Description |
|-------|-------------|
| `runtime_start` | Supervisor started |
| `runtime_shutdown` | Supervisor shutting down |
| `runtime_error` | Fatal runtime error |
| `service_start` | Service process launched |
| `service_ready` | Service passed readiness check |
| `service_not_ready` | Service failed readiness check |
| `service_exit` | Service process exited |
| `gpu_status` | GPU detection result |
| `secrets_missing` | Required secrets not provided |
| `secrets_updated` | Secrets submitted via API |
| `migration_start` | Migration execution started |
| `migration_applied` | Migration completed successfully |
| `migration_failed` | Migration failed |
| `asset_missing` | Required asset not found |
| `asset_checksum_mismatch` | Asset SHA256 mismatch |
| `asset_size_exceeded` | Asset larger than budget |

## Error Types

The package provides structured error types for better error handling:

```go
// Check if error is service-related
if bundleruntime.IsServiceError(err, "api") {
    // Handle API service error
}

// Check error category
if bundleruntime.IsSecretError(err) {
    // Prompt user for missing secrets
}

// Unwrap to get underlying cause
var svcErr *bundleruntime.ServiceError
if errors.As(err, &svcErr) {
    log.Printf("Service %s failed during %s: %v", svcErr.ServiceID, svcErr.Op, svcErr.Err)
}
```

## Testing

Run tests:
```bash
go test -v ./...
```

Run tests with coverage:
```bash
go test -cover -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## License

Part of the Vrooli project. See repository root for license information.

### Private connector lifecycle

The runtime stages cloudflared as an on-demand resource. The authenticated local `GET /managed-connector` reports a ready metrics port or zero when staged. A policy-checked Tunnel Manager grant uses `POST /managed-connector` with no parameters. Runtime IPC accepts no caller-selected executable, credentials or port. Only a promotable production plan can start the child. The resource supervisor checks the selected artifact, reads the installation-scoped credential, waits for HTTP 200 on the allocated readiness listener and retains process ownership through shutdown.

Run `go test -race ./resources ./api -run Connector` from this module. The process fixture tests private token delivery and deletion, reuse, startup rejection and shutdown without contacting a provider. Signed package qualification and live sign-in require separate release evidence.
