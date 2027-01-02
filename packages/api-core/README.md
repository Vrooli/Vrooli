# api-core

Shared Go utilities for Vrooli scenario APIs. Provides:

- **Preflight checks** - Staleness detection, auto-rebuild, lifecycle management
- **Database connections** - Auto-configured from environment with retry and backoff
- **Scenario discovery** - Runtime port resolution for inter-scenario communication
- **Secrets access** - Contract-backed local plaintext secret loading with trust validation
- **Storage path resolution** - Profile-aware runtime directories with safe joins and atomic writes
- **Marked references** - Shared parser for typed inline references such as `path:...` and `topic:...`
- **Relationship references** - Shared parser for `[CODE:]`, `[DOC:]`, and `[REQ:]` documentation edges
- **Code Facts graph projection** - Shared, path-safe index for per-file language, symbol and import evidence used by scanners and graph consumers
- **Go graph extraction** - Shared deterministic Go module parser, graph normalization, cache and wire projection used directly by Code Facts and by Go Code Graph's RPC/rewrite surface
- **Retry utilities** - Exponential backoff with jitter for reliable connections
- **Vrooli Events transport** - `eventbus.Client` publishes domain events; `eventbus.SubscriptionClient` provides typed durable-subscription CRUD and delivery reconciliation over an explicit Events base URL. `EnsureNamedSubscription(s)` shares the common owner/name reconciliation rule, including full desired-projection repair, deterministic duplicate disabling, and exact unnamed-legacy adoption. `EnsureNamedSubscriptionWithExactRouteAdoption` is an explicit seam for owners with a documented legacy route tuple. The batch form reads inventory once and returns refreshed rows for callers that retire old routes. Resolve a fresh base before construction; callers keep target discovery and desired-route policy. `RunSubscriptionReconciler` is the shared opt-in lifecycle scheduler: owners supply the reconcile callback (including fresh endpoint resolution), interval, per-attempt timeout, retry count, and reporting policy, and own the context that cancels it. Requests carry a ten-second deadline, capped by the caller's earlier deadline.
- **Runtime CPU diagnostics** - Bounded CPU profiles through an owner-only Unix
  socket, collected by `vrooli scenario profile`; see [the contract](runtimediagnostics/README.md)
- **Verified request identity** - Provider-neutral human, agent, service, and
  conflict states with passive standard-server middleware
- **Service principals** - `servicetoken`: the one client a scenario uses to act as an
  operator-issued scenario-authenticator service principal: it reads the credential from the
  credential authority on every exchange, caches the short-lived token, and presents it only if
  its subject, audience and scopes are exactly the expected identity.
- **Notification Hub ask reading** - `askreader`: the principal naming, audience and scope a
  scenario presents to read back the decisions it raised as events, and the one token client
  (`askreader.Tokens`, a `servicetoken` configuration) every reading scenario uses; the Hub verifies with the same constants
- **Operator decisions** - `operatordecision`: raise a decision as an event and apply the operator's answer. Its
  resolution `Webhook` reads each ask back from the Hub as the scenario's own ask-reader before any effect
  runs and applies the Hub's record, not the event body; see [the README](operatordecision/README.md)
- **Service-principal roles** - `principalrole` holds what the Hub's service-principal roles share
  (the `<source><suffix>` name rule, credential address, exclusive-audience verifier, `Source` with a
  named refusal, token client); `askreader` (`<source>-ask-reader`, reads back asks), `hubsender`
  (`<source>-notification-hub`, sends notices and asks as that source) and `eventpublisher`
  (`<source>-event-publisher`, proves the source of an event published to vrooli-events; `eventbus.Client`
  presents it once a scenario registers `credential-authority-go/eventpublishing`) are one `Role` each

### Shared authentication

Gated APIs declare an `authn.Config` on `server.Config`. `server.Run` installs
the middleware for both ordinary HTTP handlers and Connect handlers because
Connect is served over the same `net/http` request context. A nil config keeps
the service passive. The middleware never trusts caller headers, never emits
raw credentials, and never turns agent provenance into human authority.

Cloudflare Access is configured with `cloudflareaccess.Config` using the
non-secret team domain and application audience. Scenario-specific providers
adapt to `authn.Provider`; domain packages still enforce authorization and
single-use mutation intents.

Explicit local operator clients can call
`authn.ExchangeLocalMachinePrincipal(ctx) (*accounts.LoginResponse, error)`.
This additive helper shares the exchange used by Vrooli Bridge's `ExchangeLocal`
and Scenario Authenticator's `exchangeLocal`, preserving their return contracts.
It sends the hostname to Scenario Authenticator over a Unix socket only, with a
five-second HTTP timeout and caller cancellation. The server still owns peer
credential verification and all account/grant decisions. Calling this helper is
not authorization to elevate an agent: operator CLIs must gate it behind explicit
operator intent, never an automatic fallback from agent identity.

The trimmed `VROOLI_AUTH_SOCKET` override takes precedence. Otherwise,
`authn.DefaultLocalAuthenticatorSocket()` returns
`filepath.Join(os.TempDir(), "vrooli-scenario-authenticator-scenario-authenticator.sock")`.
Ambient `VROOLI_STORAGE_NAMESPACE` does not select the authenticator namespace.
An unavailable socket, server refusal, canceled request, or missing/blank access
token returns an error; there is no TCP or token-file fallback. Successful account
and token fields are preserved (refresh tokens may be empty). The helper neither
persists nor prints credentials. Callers must not log returned tokens or responses.
For connection failures, check the explicit socket override and listener ownership;
do not reinterpret refusal as permission to use a different identity.

A scenario web UI signs its owner in through `browsersession`, never by holding
a bearer in page script. `browsersession.New(resource)` forwards email, password
and any second factor to Scenario Authenticator for the
`scenario-authenticator:<resource>` audience. It keeps the session in the HttpOnly
`vrooli_access_token` / `vrooli_refresh_token` cookies, which are the names the
`authn` scenario-authenticator provider already reads. `Renew` rotates an expired
session from the refresh cookie. `SignOut` clears the cookies even when revocation
cannot be confirmed. The edge is transport-neutral: it reads request headers and
writes response headers, so a Connect handler and a plain HTTP handler use it
alike. It grants nothing. The scenario still decides what the verified person may
do; Money Ledger, for example, also requires an owner binding. Notification Hub,
Device Sync Hub, Git Control Tower and Lighting Control predate it and still carry
their own copies.

Compatibility checks use isolated Unix-socket fixtures in `authn` and scoped Go
tests for `vrooli-bridge/cli/internal/session` and
`scenario-authenticator/cli/domains/auth`; no live credentials or service startup
are required.

## Quick Start

Add to your scenario's `api/go.mod`:

```go
require github.com/vrooli/api-core v0.0.0

replace github.com/vrooli/api-core => ../../../packages/api-core

replace github.com/vrooli/repo-contract-go => ../../../packages/repo-contract-go

replace github.com/vrooli/vrooli => ../../..
```

Add preflight checks to your `main()`:

```go
package main

import "github.com/vrooli/api-core/preflight"

func main() {
    // Must be first - before any initialization
if preflight.Run(preflight.Config{
    ScenarioName: "my-scenario",
}) {
    return // Process was re-exec'd after rebuild
}

    // Safe to initialize server, DB connections, etc.
    server := NewServer()
server.Start()
}
```

## Package Governance

`api-core` is a governed shared package.

- Scenario-adoptable: yes
- Allowed consumer classes: `scenario_api`, `scenario_cli`, `scenario_test`, `template_api`, `template_cli`
- Supported adoption mode: `go_module_replace`
- Refresh strategy: restart/rebuild assistance for affected running consumers rather than JS-style scenario setup propagation

Use the native package-governance surface:

```bash
vrooli package info api-core
vrooli package dependents api-core
vrooli package refresh api-core all --no-restart
```

Scenarios adopting `api-core` must keep local `replace` directives explicit and must not rely on workspace coupling. The root-module replacement is required because shared package tests and helper packages may resolve `github.com/vrooli/vrooli/...` paths during `GOWORK=off go mod tidy` and builds. See [docs/package-governance.md](../../docs/package-governance.md) for the canonical policy.

### Go graph extraction

`gograph` owns Go module loading, extraction profiles, deterministic node and
edge normalization, warnings, hashes, file-cache behavior, and the common graph
protobuf projection. Code Facts calls this package in-process for Go sources.
Go Code Graph keeps its Connect API, diagnostics, fixtures, and rewrite service;
its graph package is a thin adapter to `gograph` and its handler continues to
shape the scenario-specific response. Add direct Go parsing behavior to
`gograph`, not to either consumer.

## Test Companions

Shared-package consumer test helpers live in top-level `<pkg>test` sibling
packages, documented in [Shared Package Testing](../../docs/TESTING.md#shared-package-test-helpers).

- `databasetest` provides `FakeExecer`, the canonical fake for
  `database.SchemaExecer`.
- `connectxtest` provides Connect handler server and logger harnesses for
  tests that consume `connectx`.

## Database Connections

The `database` package provides database connections with automatic configuration from environment variables and retry with exponential backoff.

### Basic Usage

```go
import (
    "context"
    "log"

    "github.com/vrooli/api-core/database"
)

func main() {
    // Preflight checks first...

    // Connect to database - reads POSTGRES_* from environment automatically
    db, err := database.Connect(context.Background(), database.Config{
        Driver: "postgres",
    })
    if err != nil {
        log.Fatalf("Database connection failed: %v", err)
    }
    defer db.Close()

    // Use db...
}
```

### How It Works

PostgreSQL uses the following lifecycle settings. SQLite uses the scenario's storage namespace.

| Variable | Description |
|----------|-------------|
| `POSTGRES_HOST` | Database host (required) |
| `POSTGRES_PORT` | Database port (required) |
| `POSTGRES_USER` | Username (required) |
| `POSTGRES_PASSWORD` | Password (optional for local dev) |
| `POSTGRES_DB` | Database name (required) |
| `POSTGRES_SSLMODE` | SSL mode (default: `disable`) |
| `POSTGRES_URL` | Complete URL (used if set, overrides components) |
| `POSTGRES_POOL_SIZE` | Most connections one pool may have (default: 25) |

### Sharing One Postgres Server

All apps on a computer share one Postgres server, and it refuses connections past its limit. Every Postgres pool opened by this package therefore shares that limit with all the others, without any setting:

- All apps together use at most 90 percent of what the server allows. The rest is for people and tools that connect without this package.
- A pool starts with two connections. It grows while requests wait, up to its own maximum, and gives connections back after ten quiet seconds. A request that has to wait waits inside its own pool, as in any full pool.
- When 80 percent of the shared part is in use, `Postgres is getting full` is logged. What is left is then only for the first two connections of a pool, so a busy app cannot shut out another.
- A pool that finds no place at all waits up to 30 seconds, and then opening it fails with `database.ErrServerFull`.
- A size an app sets itself with `SetMaxOpenConns` is taken as its maximum.

Pools count through locked files in `~/.vrooli/cache/postgres-connections/`. A program that ends, however it ends, gives its places back.

### Retry Behavior

Connections are retried automatically with exponential backoff and jitter:

- **10 attempts** by default
- **500ms** base delay, growing exponentially
- **30s** maximum delay
- **25% jitter** to prevent thundering herd

```go
// Custom retry configuration
db, err := database.Connect(ctx, database.Config{
    Driver: "postgres",
    Retry: &retry.Config{
        MaxAttempts: 5,
        BaseDelay:   time.Second,
        MaxDelay:    time.Minute,
    },
})
```

### Custom Pool Settings

```go
db, err := database.Connect(ctx, database.Config{
    Driver:          "postgres",
    MaxOpenConns:    50,
    MaxIdleConns:    10,
    ConnMaxLifetime: 10 * time.Minute,
})
```

### Explicit DSN (Bypass Environment)

```go
db, err := database.Connect(ctx, database.Config{
    Driver: "postgres",
    DSN:    "postgres://user:pass@host:5432/db?sslmode=require",
})
```

### SQLite Support

Use the scenario slug so the storage resolver picks the correct live or
variant database. SQLite ignores inherited `SQLITE_PATH` and `SQLITE_DB`.
The SQLite package registers its driver, while `database.Open` provides the
request routing used by Test Genie.

```go
import (
    "github.com/vrooli/api-core/database"
    _ "github.com/vrooli/api-core/database/sqlite"
)

// In the scenario bootstrap
db, err := database.Open(ctx, database.Config{
    Driver: database.DriverSQLite,
    Scenario: "my-scenario",
    MaxOpenConns: 1,
    MaxIdleConns: 1,
})
```

For a second read pool, resolve the path with `storage.SQLitePath` and
construct `DSN` and `ReadDSN` with `storage.SQLiteDSNAt` and
`storage.SQLiteReadPoolDSNAt`. Set `storage.SQLiteTuning.SecureDelete` on
the writer to overwrite deleted records in ordinary tables.

Import `database/sqlite` by name when registering a deterministic scalar
with `sqlite.MustRegisterDeterministicScalar` during package initialization.
The same function is then available to writer, reader and test pools.
For a file migration, `sqlite.Snapshot(ctx, sourcePath, destinationPath)`
copies committed pages, including the WAL, and publishes the copy only if
the destination is absent. Both paths come from the owning application.
The caller decides whether to retain the source.

### Testing

```go
func TestDatabaseLogic(t *testing.T) {
    cfg := database.Config{
        Driver: "postgres",
        EnvGetter: func(key string) string {
            // Return test values
            env := map[string]string{
                "POSTGRES_HOST": "testhost",
                "POSTGRES_PORT": "5432",
                // ...
            }
            return env[key]
        },
        Opener: func(driver, dsn string) (*sql.DB, error) {
            // Return mock DB
            return sqlmock.New()
        },
        Retry: &retry.Config{
            MaxAttempts: 1,
            Sleeper:     func(d time.Duration) {}, // No-op for fast tests
        },
    }

    db, err := database.Connect(context.Background(), cfg)
    // ...
}
```

## Retry Utilities

The `retry` package provides generic retry logic with exponential backoff and jitter. Used internally by `database.Connect()` but available for any retry needs.

### Basic Usage

```go
import (
    "context"
    "github.com/vrooli/api-core/retry"
)

err := retry.Do(ctx, retry.DefaultConfig(), func(attempt int) error {
    return someOperation()
})
```

### Custom Configuration

```go
cfg := retry.Config{
    MaxAttempts:    5,           // Stop after 5 attempts
    BaseDelay:      time.Second, // Start with 1s delay
    MaxDelay:       time.Minute, // Cap at 1 minute
    JitterFraction: 0.25,        // Add up to 25% random jitter
    OnRetry: func(attempt int, err error, delay time.Duration) {
        log.Printf("Attempt %d failed: %v (retrying in %v)", attempt, err, delay)
    },
}

err := retry.Do(ctx, cfg, func(attempt int) error {
    return connectToService()
})
```

### Delay Calculation

```
delay = min(baseDelay * 2^attempt, maxDelay) + random(0, delay * jitterFraction)
```

Example with defaults (500ms base, 30s max, 25% jitter):
- Attempt 0: 500ms + 0-125ms jitter
- Attempt 1: 1s + 0-250ms jitter
- Attempt 2: 2s + 0-500ms jitter
- Attempt 3: 4s + 0-1s jitter
- ...
- Attempt 6+: 30s + 0-7.5s jitter (capped)

### Testing

```go
func TestRetryLogic(t *testing.T) {
    var delays []time.Duration

    cfg := retry.Config{
        MaxAttempts:    3,
        BaseDelay:      100 * time.Millisecond,
        JitterFraction: 0, // Disable jitter for predictable tests
        Sleeper:        func(d time.Duration) { delays = append(delays, d) },
    }

    attempts := 0
    retry.Do(ctx, cfg, func(attempt int) error {
        attempts++
        if attempts < 3 {
            return errors.New("not ready")
        }
        return nil
    })

    // Verify: 2 sleeps (100ms, 200ms), succeeded on 3rd attempt
}
```

## Storage Paths

The `storage` package resolves runtime storage directories by class (`config`, `data`, `cache`, `logs`, `state`) with profile-aware defaults (`auto`, `vps`, `desktop`, `mobile`) and environment overrides.

Detailed reference: `packages/api-core/docs/storage.md`.

```go
import "github.com/vrooli/api-core/storage"

resolver, err := storage.NewResolver(storage.ResolverConfig{
    AppID:   "vrooli",
    Profile: storage.ProfileAuto,
})
if err != nil {
    // handle
}

paths, err := resolver.Resolve(storage.Options{
    ScenarioID: "landing-page-business-suite",
})
if err != nil {
    // handle
}

// Example: atomically persist config/state
if err := storage.WriteFileAtomic(
    filepath.Join(paths.StateDir, "runtime.json"),
    []byte(`{"ok":true}`),
    storage.DefaultFilePerm,
); err != nil {
    // handle
}
```

Environment overrides:
- `VROOLI_STORAGE_ROOT` (global root for all classes)
- `VROOLI_CONFIG_ROOT`, `VROOLI_DATA_ROOT`, `VROOLI_CACHE_ROOT`, `VROOLI_LOGS_ROOT`, `VROOLI_STATE_ROOT` (class-specific roots)

## Scenario Discovery

`api-core/discovery` resolves local scenario ports through lifecycle peer
records and the runtime registry before using the Vrooli CLI as a recovery
path. Lookups are coalesced and cached briefly; transport failures invalidate
the address, and short negative caching limits repeated work for stopped
targets. This keeps normal local calls off the process-launch path while
allowing a restarted scenario's new port to be discovered promptly.

This is local service discovery. A deployed service address is configured
explicitly with a target-aware `Resolver` or `StaticBaseURL`; a local loopback
port is never treated as a deployment service-discovery mechanism.

Use this resolver for scenario API to scenario API communication. Do not pass
peer scenario API bases through Agent Manager or Swarm Manager runner
environment variables; service location is a lifecycle discovery concern.

```go
import (
    "context"
    "log"

    "github.com/vrooli/api-core/discovery"
)

func callOtherScenario() {
    resolver := discovery.NewResolver(discovery.ResolverConfig{})
    url, err := resolver.ResolveScenarioURLDefault(context.Background(), "other-scenario")
    if err != nil {
        log.Printf("resolve failed: %v", err)
        return
    }
    // url -> http://localhost:<port>
}
```

### Testing with Static URLs

For unit tests using `httptest.Server`, use `NewStaticResolver` to bypass CLI discovery:

```go
func TestMyClient(t *testing.T) {
    server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
    }))
    defer server.Close()

    resolver := discovery.NewStaticResolver(server.URL)
    client := NewClient(resolver, server.Client())

    // Test your client...
}
```

This replaces the need for complex mocking of the `CommandRunner`:

```go
// Before: ~15 lines of URL parsing and CommandRunner mocking
resolver := discovery.NewResolver(discovery.ResolverConfig{
    Host:   host,
    Scheme: parsed.Scheme,
    CommandRunner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
        return []byte(port), nil
    },
})

// After: 1 line
resolver := discovery.NewStaticResolver(server.URL)
```

## What Preflight Does

The `preflight` package combines two critical startup checks:

1. **Staleness Detection** - Detects if source files changed since compilation and auto-rebuilds
2. **Lifecycle Guard** - Verifies the API is running under the Vrooli lifecycle system

### Flow Diagram

```
vrooli scenario start my-scenario
         │
         ├─► Sets VROOLI_LIFECYCLE_MANAGED=true
         ├─► Sets API_PORT, VROOLI_ROOT, etc.
         │
         └─► Executes: ./my-scenario-api
                  │
                  ▼
            preflight.Run()
                  │
         ┌───────┴───────┐
         │               │
    Binary stale?    Binary fresh?
         │               │
         ▼               ▼
      Rebuild      Lifecycle guard
      Re-exec      (check env var)
         │               │
         ▼               ▼
    New process     Continue to
    starts fresh    initialization
```

## Features

### Auto-Rebuild on Source Changes

When source files are modified after the binary was compiled:

```
api-core: binary is stale (source file modified: pkg/handlers/scores.go)
api-core: rebuilding binary...
api-core: rebuild successful, restarting...
```

### Shared Package Detection

Changes to local dependencies via `replace` directives are detected. For each local dependency, the following are monitored:
- Source files (`*.go`)
- `go.mod` changes
- `go.sum` changes (dependency version updates)

```go
// go.mod
replace github.com/vrooli/api-core => ../../../packages/api-core
replace github.com/vrooli/repo-contract-go => ../../../packages/repo-contract-go
```

```
api-core: binary is stale (dependency modified: ../../../packages/api-core (checker.go))
api-core: binary is stale (dependency go.sum modified: ../../../packages/api-core)
```

### Lifecycle Guard

Prevents direct execution without the lifecycle system:

```
$ ./my-scenario-api
This binary must be run through the Vrooli lifecycle system.

Instead, use:
   vrooli scenario start my-scenario
```

### Graceful Fallbacks

- **No `go` in PATH**: Logs warning, continues with existing binary
- **Build fails**: Logs error, continues with existing binary
- **Rebuild loop**: Detected and prevented (60-second cooldown)

## Configuration

```go
preflight.Run(preflight.Config{
    // Required: scenario name for error messages
    ScenarioName: "my-scenario",

    // Optional: disable staleness check (e.g., in production)
    DisableStaleness: os.Getenv("PRODUCTION") == "true",

    // Optional: detect staleness without rebuilding
    SkipRebuild: false,

    // Optional: disable lifecycle guard (for testing)
    DisableLifecycleGuard: false,

    // Optional: custom logger
    Logger: log.Printf,
})
```

## Environment Variables

| Variable | Set By | Description |
|----------|--------|-------------|
| `VROOLI_LIFECYCLE_MANAGED` | Lifecycle system | Required for API to start; set to `"true"` |
| `VROOLI_API_SKIP_STALE_CHECK` | User/Environment | Set to `"true"` to disable staleness checking |
| `API_CORE_REBUILD_TIMESTAMP` | api-core (internal) | Unix timestamp of last rebuild; used for loop detection |

## Package Structure

```
packages/api-core/
├── database/               # Database connections with retry
│   ├── connect.go
│   └── connect_test.go
├── discovery/              # Scenario port resolution
│   ├── resolve.go
│   └── resolve_test.go
├── preflight/              # Startup checks (recommended entry point)
│   ├── preflight.go
│   └── preflight_test.go
├── retry/                  # Exponential backoff with jitter
│   ├── backoff.go
│   └── backoff_test.go
├── staleness/              # Low-level staleness detection
│   ├── checker.go
│   ├── checker_test.go
│   ├── gomod.go
│   ├── gomod_test.go
│   ├── timestamps.go
│   └── timestamps_test.go
├── docs/                   # Documentation with flow diagrams
│   ├── preflight.md
│   └── staleness.md
├── go.mod
└── README.md
```

## Documentation

- [Preflight Checks](docs/preflight.md) - Detailed preflight documentation with flow diagrams
- [Staleness Detection](docs/staleness.md) - Low-level staleness checker details

## Testing

```bash
cd packages/api-core
go test ./...
```

## Migration from Separate Checks

If your scenario has separate staleness and lifecycle checks:

### Before

```go
func main() {
    checker := staleness.NewChecker(staleness.CheckerConfig{})
    if checker.CheckAndMaybeRebuild() {
        return
    }

    if os.Getenv("VROOLI_LIFECYCLE_MANAGED") != "true" {
        fmt.Fprintf(os.Stderr, "Must run via lifecycle\n")
        os.Exit(1)
    }
    // ...
}
```

### After

```go
func main() {
    if preflight.Run(preflight.Config{
        ScenarioName: "my-scenario",
    }) {
        return
    }
    // ...
}
```

## Currently Using api-core

**Preflight:**
- `scenario-completeness-scoring` - Reference implementation

**Database:**
- New package - scenarios can migrate from manual backoff implementations

**Discovery:**
- `browser-automation-studio` - Discovers `test-genie`
- `git-control-tower` - Discovers `workspace-sandbox`
- `system-monitor` - Discovers `agent-manager`

**Retry:**
- Used internally by `database.Connect()`
- Available for HTTP clients, external APIs, etc.

**Secrets:**
- `api-core/secrets` is the shared boundary for local `~/.vrooli/secrets.json`
- Uses `repo-contract-go` for canonical user-home path resolution and enforces trust checks before reads
- Preserves `_metadata` while requiring all secret values to be JSON strings
- Supports both user-scoped stores and explicit-path stores for scenario-local files

Typical usage:

```go
store, err := secrets.NewUserStore(secrets.Config{
	EnvLookup: os.Getenv,
})

resolved, err := store.Resolve("API_KEY")
err = store.SaveKey("API_KEY", "value")
deleted, err := store.DeleteKey("API_KEY")
```

## Shared request authentication

Verified request identity is installed through `server.Config.Authentication`.
The middleware is passive: it records signed-out, expired, service, conflict,
and other failure states in the request context so read-only status routes can
explain recovery without making the whole API unavailable. A mutating domain
must call `identity.PrincipalFromContext` and require `Principal.IsHuman()` in
its own policy boundary.

Custom HTTP servers must install the same middleware explicitly around their
`net/http` handler with `authn.Middleware(config)`. The lifecycle helper can
only wrap `server.Config.Handler`; callback-based servers such as Fiber own
their request adapter and must preserve the request context when adapting it.
# Scope catalog

The `scopecatalog` package builds a deterministic authorization vocabulary from
the `governance.effect` entries already present in the project and scenario CLI
manifests. The root CLI uses the stable `vrooli` scope identity; scenario
manifests retain their own identities and may not collide with it. It
schema-validates each manifest, records connect-RPC and omitted-method
coverage, and exposes `Catalog.WriteJSON` for build-time consumers. Building
the catalog is read-only over the repository; no scenario registers a scope.

`Resolve` is deliberately pure and exact-match: held `*`, `<scenario>:*`, and
`*:<effect>` wildcards are supported, while case differences and whitespace do
not grant access.

### The installation's owner

For an action that spends money:

- `authn.ProvenOwner(principal, capability)`: the packaged app's session, a
  password sign-in carrying the `owner` role, or an Access identity an owner
  binding grants the capability. Agents and tokens had without a password never.
- `cfg.WithOwnerSignIn(page)`: accepts that sign-in (bearer or shared cookie)
  and the Access identity of `page`'s tunnel address. A packaged app is
  unchanged. `authn.SignedInBearer(header)` passes the proof on.
- `browsersession.NewDoor(cfg, capability)`, mounted at `browsersession.DoorPath`:
  sign in, renew, sign out, make the first account, replace a forgotten
  password. It answers `{state, by, new_password, forgot, ...}`; `state` is
  `proven`, `signed_out`, `code_needed`, `not_owner`, `no_account` or
  `unavailable`.

## Binary boot tests

Use `boottest.Run(t, boottest.Config{Service: "my-scenario-api"})` from an
`e2e`-tagged API test. The harness builds the current API, allocates a loopback
port, redirects storage through `VROOLI_STORAGE_ROOT`, and checks decoded
health JSON for the exact healthy status and service identity. Unix shutdown
requires exit success after SIGTERM. Startup, HTTP requests, build, and shutdown
have deadlines; failures include bounded child-process logs.

A suite checking the same API in many isolated installations can build it
once in a suite-owned temporary directory and pass its absolute path in
`Config.Binary`. Keep the binary alive until the last check exits. Each call
still creates a fresh storage root and verifies identity and shutdown. Leave
this field empty for a normal boot check.

`Config.Env` carries scenario-specific startup inputs. `StartupTimeout` extends
the ten-second default for a scenario with slower initialization. Unit Health
sets `WindowsTermination` to retain native Windows boot coverage; that branch
uses forced termination and does not establish graceful shutdown. Other callers
retain their Windows skip or exclusion policies.

The harness simulates a lifecycle-owned environment. It does not prove actual
control-plane supervision, stale-source re-execution, domain schema contents, or
cleanup-hook effects beyond process exit. Keep those assertions with their
owning integration tests. Existing scenario E2E gates remain responsible for
running each API's boot check.
