# Vrooli Autoheal

Setpoint: core and supervised scenarios serving, no check suspended past 24 h (R6), a tick every 60 s; any skip, suspension or gate hold is a non-ok check; no incident open unseen past 24 h.
Sensors: ~100 checks incl. strict UI probe (200, root, first bundle 200), `vrooli-supervision-set-source`, `vrooli-recovery-gate`; canary-proven by planted-fault unit tests only.
Actuators: `vrooli scenario restart/start`, language and resource recovery run in the background, core first (5 at once); a restart needs 2 failed probes >=30 s apart; cooldown, 3-failure suspension, gate holds; a root-update-fence refusal is held and retried, not a failure; a restart stuck >5 min in provider_fence is critical (`--force-lifecycle`).
Manager: portfolio steward (`core_health`, `steward.py rules`); steward core repair is the independent second path.
Tooling: Go API, `vrooli-autoheal` CLI, React dashboard.

After a repair, `vrooli-autoheal check run <check-id> --json` refreshes one
registered observation without waiting for its interval or running recovery
actions. It persists the result and updates that check's incident evidence.
The operation refuses concurrent observation cycles, leaves recovery settings
unchanged, and does not mark the whole fleet fresh. For example, run
`vrooli-autoheal check run system-boot-recovery-readiness --json` after project
setup refreshes the watchdogs.

## Quick Start

```bash
# Build and install
vrooli scenario run vrooli-autoheal --setup

# Start the scenario through the managed lifecycle
make start

# Check health status
vrooli-autoheal status

# Run a single health cycle
vrooli-autoheal tick

# Run continuous health monitoring
vrooli-autoheal loop --interval-seconds=60
```

## Architecture

```
literal:vrooli-autoheal/
├── api/           # Go API server (health registry, status endpoints)
├── cli/           # CLI wrapper (vrooli-autoheal binary)
├── ui/            # React dashboard (Vite + TypeScript)
├── .vrooli/       # Lifecycle configuration
├── requirements/  # Technical requirements (11 modules)
└── test/          # Phased test suite
```

### Health Check Registry

All health checks implement a common interface and are registered at startup:

```go
type HealthCheck interface {
    ID() string
    Description() string
    IntervalSeconds() int
    Platforms() []Platform  // nil = all platforms
    Run(ctx HealthCheckContext) HealthResult
}
```

### Platform Detection

The system detects the current platform and capabilities:

- **Platforms**: Linux, Windows, macOS, other
- **Capabilities**: supportsRdp, supportsSystemd, supportsLaunchd, hasDocker, isHeadlessServer

## Health Checks

### P0 (Core)
- Resource health for every resource in `vrooli supervision-set`
- Scenario health for every scenario in `vrooli supervision-set`
- OS watchdog verification

### P1 (Infrastructure)
- Network connectivity and DNS resolution
- Disk space and swap usage
- Docker daemon health
- Cloudflared tunnel connectivity when an external route is configured
- RDP/xrdp/TermService health

A local boot can run Autoheal without installing Cloudflared or opening a
tunnel. Autoheal checks the managed connector through the control plane, so
its executable can stay in the managed resource directory. A missing or
disabled connector is a warning with no start or restart action. Tunnel
Manager still requires the connector for external access.

## Configuration

Coding-agent escalation waits for the continuous-unhealthy grace period and
mechanical recovery threshold, then uses the control-plane recovery broker.
The broker shares a per-scenario hourly admission window across API processes.
Inspect its durable receipts with `vrooli agent recover list --json`.
Unavailable executables permit a fallback runner; an ambiguous launch result
or timeout leaves an `unconfirmed` receipt and blocks overlapping work.
A successful runner exit does not itself establish repaired health.

An API crash can leave a `scheduled` or `running` receipt whose native agent
state needs reconciliation. Automatic reconciliation of those native sessions
is still an open reliability gap; the hourly window does not erase that
uncertainty. See [the investigation record](docs/internal/PROBLEMS.md).

Health checks and supervised resources/scenarios are governed via:

1. **Canonical authority**: `vrooli supervision-set --json` computes the scenarios that are always on, everything they need, and why each is in the set.
2. **Additive overrides**: `~/.vrooli-autoheal/config.json` may add monitoring targets, but cannot remove or disable canonical members.
3. **Last-known-good behavior**: a source outage retains the most recent non-empty set and raises `vrooli-supervision-set-source` as degraded; startup fails closed if no good set has ever loaded.
4. **SQLite** stores bounded health history and action logs, never supervision membership.

Canonical members take precedence when an additive override names the same
check. Scenarios that are always on use `must_start`: autoheal treats them as
critical and retains their core lifecycle demand. Dependencies keep the intent
their manifest declares.

After the computer starts, the runtime supervisor brings the set back in order.
Until it has finished, autoheal observes and does not start anything; other
repairs go on. See `docs/configuration/operating-mode.md` in the repository.

Use `vrooli supervision-set --json` to inspect the effective member and its
attribution chain before changing autoheal configuration.

Resource checks use one shared typed fleet snapshot per 20-second TTL. The
30-second refresh-cycle deadline and 5-second failed-refresh backoff are fixed
safety bounds in the provider; tests may inject shorter values for deterministic
fixtures. Stable resources use the fast fleet result. Anomaly, mode-drift, and
reacquire evidence invokes one named deep check, while stale or incomplete
evidence is reported as `undetermined`.

All scheduled and manual recovery actions cross the same heal interlock. A
successful start-like action blocks a dangerous action from another check
against the same target for the 30-second safety window. This guard is separate
from orphan classification because independently scheduled checks can race
even when both classify the process correctly.

Supervised-member availability is persisted as continuous outage intervals.
Query both total unavailable seconds and distinct outage count with:

```bash
vrooli-autoheal measure outages --member-id resource-qdrant --window-hours 24
```

After three consecutive real recovery failures by default, autoheal suspends
that check, raises a durable incident, and continues observing without retrying
forever. Inspect with `vrooli-autoheal check suspended`; after repairing the
cause, resume only that check with `vrooli-autoheal check resume <check-id>`.

The project-level model and precedence table are documented in
[`docs/concepts/ARCHITECTURE.md`](../../docs/concepts/ARCHITECTURE.md#supervision-authority).

## Testing

```bash
# Full test suite
make test

# Phased tests
vrooli scenario test vrooli-autoheal

# Quick developer loop
vrooli scenario test vrooli-autoheal
```

## Documentation

- [PRD.md](./PRD.md) - Operational targets and product requirements
- [docs/internal/PROGRESS.md](./docs/internal/PROGRESS.md) - Development progress log
- [docs/internal/PROBLEMS.md](./docs/internal/PROBLEMS.md) - Known issues and deferred work
- [docs/internal/RESEARCH.md](./docs/internal/RESEARCH.md) - Background research and related scenarios
- [requirements/README.md](./requirements/README.md) - Technical requirements registry

## Related Scenarios

- **system-monitor** - Metrics and anomaly detection (complements autoheal)
