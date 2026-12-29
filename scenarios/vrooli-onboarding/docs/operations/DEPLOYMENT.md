# Deployment

## Upgrading an existing installation

The library, Portal and Bridge use the same app modes, schedules and control plane.
Keep the running versions together until an upgrade has been rehearsed against
the installed registry version, including a rollback. Check the backup and
restore evidence for this computer. Stop accepting new work and let active jobs
finish before the maintenance window.

For a Linux source installation, start with `make rebaseline-check` in the
repository root. Use `JSON=1` for the app list, reasons and queue conflicts.
Read the [mode review](../../../../docs/configuration/operating-mode.md#moving-over-from-the-older-settings)
before approving sleep for an app that receives incoming traffic or runs
background work. The preview can read the previous registry without migrating
it. It checks for tasks through the next hour. It cannot certify a backup.

For a source installation with the previous settings, the operator runs
`make rebaseline` at the repository root, reviews the proposed app modes and
confirms the system change locally. Restart Bridge and Onboarding through the
scenario lifecycle after the upgrade. Wait for each with
`vrooli scenario wait <name>` before proceeding. Check the library and a
sleeping app from Portal. A failed control plane upgrade can be reversed with
`vrooli runtime update go-back`. Check the registry and running apps again
after going back. A rollback can leave automatic updates paused with no
transition left to resume. Follow the recorded progress and check enrollment
before scheduling another upgrade. Run the [configuration discovery checks](../reference/configuration.md#find-a-setting-through-search-hub)
against the running services to catch a registration that still links to old screens.

If the computer already completed the settings and registry migration, check
the installed version and `vrooli runtime update preflight --json` before
planning the app refresh. A stale app alone does not require repeating the
control plane upgrade. Review the apps that were open at migration. Match
permanent routes and enabled webhooks to their actual listening ports, and
keep background workers available when their schedules run inside the app.

Before replacing Bridge, compare its backup with the active computer list.
Record each grant, owner revision, enrollment generation and revocation in a
private recovery set. Check for unfinished pairings and transfers. After
startup verify those permissions again, including read-only and empty grants.
Keep the control plane's existing identity. Compare Portal and Onboarding
using the same library revision and filters. Verify that a sleeping app opens
from Portal and retains its on-demand mode.

### Keeping recoverable app builds

Bridge, Onboarding and Portal each declare their runtime files in
`.vrooli/runtime-release.json`. For a source checkout, stage the declared
server files, compiled API and UI, and the server's runtime modules in a
private directory. Exclude development dependencies, private files and app
data. Keep module links inside the staging directory. Resolve the same
native Node executable used by the serving process. A shell launcher cannot
identify the interpreter bytes.

Use `vrooli scenario capture-runtime <name> --artifact-dir <directory> --json`
and `vrooli scenario verify-runtime <name> <release-id> --json`. Verification
checks the retained files and interpreter. It leaves the running selection
unchanged. Check the deployed API identity, assets and health separately.
Keep compatible settings and database backups with their own restore tests.
A retained build alone cannot undo a data migration.

### Checking the installed control plane

On a shared checkout, [retain the Linux build](../../../../docs/resources/deployment-contract.md#operator-rebaseline)
and use the same `VROOLI_REVIEWED_BUNDLE` digest for the rehearsal, the
preview and the operator's upgrade. Verify each installed program against
its digest in that manifest and check the running supervisor. This covers the
control plane. Check the deployed Bridge and Onboarding builds separately.
If building from an unchanged checkout, use `VROOLI_EXPECTED_SOURCE`
instead to pin the CLI source and run `vrooli version --check-source` afterward.
Confirm the scheduled job history and the identity of the running apps. If
a job began during confirmation, let it finish and inspect its attempt count
before retrying. Avoid submitting it again while a prior attempt is unresolved.

## Joining without a local interface

A production join without a selected workload connects the computer without
installing engines. Check `vrooli node plan` before joining. Use
`--setup-resources enabled` to request the project's enabled engines or
`--setup-resources` with a comma-separated list to name them.

Production setup with `--onboarding none` and no selected scenarios prepares
the control plane and leaves UI file dependencies for their first consumer.
The project binary build after pairing uses the same rule. An SSH command
started in the user's home resolves the installed runtime layout before
looking for the Go toolchain. It still verifies the selected checkout.
The full host toolset includes pnpm and, on Linux and macOS, ast-grep. On
Linux the system command `sg` can select a group and cannot substitute for
the scanner. A later UI build still needs enough memory to compile the
component library. Check the first app separately after joining.

Each completed setup records its environment for that checkout. App starts
and shared service installs, starts and restarts honor an explicit
`VROOLI_ENVIRONMENT`. Otherwise they use the last completed setup for the
same project and root. A sealed CLI artifact uses production requirements
for shared services. An older marker without an environment still proves
setup finished. The default in that case is development. If a production
node asks for a development tool such as `protoc`, check the shell override
and the environment chosen at setup. Run setup again with the intended
profile to refresh an old marker.

After a Linux reboot, check readiness before starting a job. The user
manager's default target should request both `vrooli-agents.slice` and
`vrooli-services.slice`. If either startup dependency is missing, follow the
setup repair for [agent session containment](../../../../docs/configuration/host/safeguards.md#agent-session-containment).
Starting a slice by hand only lasts as long as that manager.

Startup checks the tools for the app and its mandatory dependencies.
Ignored apps contribute no requirements. A dependency that may fail checks
its own tools when it starts. Its failure can reduce functionality without
preventing the main app from starting.

Pairing establishes a connection. When a configuration is also requested,
Bridge calls the target's Onboarding CLI. On a fresh Linux host missing
that command, Bridge requests API setup only after staging the selection.
A readiness check cannot install the missing command. Check the configuration
result separately from the node's online status.

When a person adds or enables an app, the target also checks for missing
parts required by the core apps. The plan lists each such installation and
the app that needs it. A core requirement alone cannot reverse an explicit
choice to turn a part off. Resolve any resulting conflict on that computer
and review the updated plan.

## Verifying the selected services

An interactive `GetReadiness` can return while checks are in progress. The
CLI requests `wait_for_checks` for its single report, including the one
Bridge reads after applying a selection. It uses the same ten-second wait
as setup completion. A required check that remains pending still blocks
completion. The full recovery diagnosis includes keys generated or derived
by their owners. Only required keys supplied by a person for the current
selection can become missing-key recovery tasks here.

On Linux each user unit validation runs in its own temporary runtime
directory. The live status checks still use the operator's user manager.
This separation prevents a verifier from replacing the manager's socket
while a safeguard checks a timer or a slice.

For each required resource, `GetReadiness` reports a host row with kind
`resource`. It reads the supervisor's latest health observation without
waking services. A missing declaration, a stale observation or a running
process without a health result cannot establish readiness. A failed
check blocks the setup marker until the service answers. The report
names the affected resource and an action without exposing driver output.

An installed engine may sleep when only on-demand apps need it and none
currently holds it. The report defers that check when the control plane
confirms sleep for the same observation. Open the app and check again
to verify it while awake. A service still answering with reduced capability
is reported as degraded.

For `vrooli scenario start <app> --json`, exit 2 with a successful receipt
and a degraded verdict for the requested app means the app started with
reduced functionality. Check the listed dependencies and resources. Exit
2 alone cannot establish success. Setup still checks the required services
and credentials before recording completion.

## Where the catalog lives

| Tier | Catalog | Operator state | Entry |
|---|---|---|---|
| Repository install | Repository root | `~/.vrooli/state/vrooli/vrooli-onboarding/operator-state.json` | `make start`, or `vrooli setup` opens it |
| Desktop bundle | Staged bundle catalog | App-data storage root | The app's first-run flow |
| Remote host / VPS | That host's catalog | That host's state | vrooli-bridge or scenario-to-cloud driving the non-interactive surface |

## Supported environment and target capabilities

The deployment tier describes where onboarding runs. The selected target
describes which machine it inspects or configures. These are separate choices;
the current implementation does not make every capability portable to every
target.

| Environment / target | Supported capability | Unsupported or unverified edge | Current evidence |
|---|---|---|---|
| Repository install, local target | Read local host facts and manifest-derived requirements; configure local safeguards and the local notification recipient. Project-scope requirements are included. | Applying local host changes still requires the owning host tool and operator consent. | `api/internal/hostcheck/`; its `conformance_test.go` checks repository scope parity. |
| Desktop bundle, local target | Use staged scenario, resource, tool and safeguard catalogs; keep operator state in app-data storage; inspect the bundled machine. | Repository-root requirements and writes are excluded. The supported desktop OS/architecture set is determined by the bundle build and is not a universal cross-platform claim. | Bundle staging checks and the Bundle requirements contract below; `api/internal/hostcheck/` derives platform facts from the running host. |
| Remote host / VPS through vrooli-bridge | Discover registered nodes and carry every call to one that answers. The first computer may do there what a person may do here, unless a person limited it at that computer. | Signing in to the account stays at each computer. A discovered/offline node is not proof that remote setup or recovery is available. | `api/internal/neighbours/bridge_test.go` covers which computers answer and what is allowed there; `api/internal/targetproxy/interceptor_test.go` proves what is carried and what stays; `api/internal/signin/callers_test.go` proves that the other computer decides; `ui/src/flows/library.test.tsx` covers switched-off controls where a person may only look. |
| Local host with graphical session | Use a native credential store when the platform provider is present and usable. | A graphical session alone does not prove a credential provider is available; provider status must be evaluated. | Credential provider diagnosis is surfaced by readiness. |
| Headless host | Use the encrypted file credential store after it is initialized. | Credential provisioning is unsupported when neither native nor initialized encrypted-file storage is usable; no silent downgrade or split authority is allowed. | `docs/internal/SECURITY.md`; credential readiness and deployment runbook. |
| Physical device / TV | No Onboarding device-control capability is declared by this deployment contract. | Direct device configuration and recovery are unsupported here; this row does not qualify Portal's separate TV integration. | No Onboarding device-control owner or journey is declared in this scenario. |

The API currently returns the local machine as an available target and adds
bridge nodes only through the registered-node discovery path. Target
availability is an admission signal, not a promise that all host operations
are implemented for that target. Do not infer
support for a provider, operating system, device, or remote write path from a
successful local readiness response.

## Bundle requirements

A desktop bundle needs `catalog/scenarios/` and each additional catalog its
apps require. Shared parts use `catalog/resources/`. Tools and safeguards use
`catalog/internal/tools/` and `catalog/internal/safeguards/`.
The desktop validator rejects a missing path in the bundle’s declared
`catalog_requirements`. A deliberately small bundle can omit unused catalogs.

The desktop runtime supplies `BUNDLE_ROOT` and `VROOLI_STORAGE_ROOT` and
deliberately does not supply `VROOLI_ROOT` — a standalone app has no monorepo,
and writing into a repository it may not own would be worse.

If an installation loses a required catalog, the affected request returns
Connect `failed_precondition` (HTTP 400). The `Vrooli-Catalog-Missing` header
names the affected section using `apps`, `parts`, `tools`, `safeguards` or
`all`. Restore the affected installation files from the matching release.
Leave app data and settings in place. **Check again** repeats the affected reads
without restarting setup. An individual unreadable file still has its own row.

### First visit without a checkout

Exercise the packaged UI and runtime with an empty app-data directory, no
source tree and no existing Vrooli service. Check the responses to
`GetOverview`, `GetSetup`, `ListWants`, `ListApps` and `ListComputers`
through the UI proxy. A passing runtime health check can coexist with
failed reads. Verify the visible pages and compare their claims with those
responses. Check that a second launch uses the same private state root.

The bundle reads its staged catalog and saved settings. An app's saved
mode gives no evidence of a live process. Host memory and space on the
state volume can be measured before an application starts. Missing process
accounting leaves attribution unknown. On Windows, keep the `.exe` suffix
on any copy of the apply runner and exercise a path containing spaces.

A catalog containing only Onboarding can pass inspection with no installable
suggestions. Check that **Check again** reads the list again, that the page
explains the unavailable choices and that it never asks for an impossible
selection. This is distinct from a missing required catalog, described above.
The bundle's `vrooli` shim controls the desktop runtime. A new computer still
needs the authenticated platform installer for independent setup. Qualify
the computer by completing a local job with the other computer offline.

For a joined machine, verify the approved direction and local limit, then
run a permitted job and confirm refusal outside its grant. Follow the
[Bridge Windows procedure](../../../vrooli-bridge/docs/operations/WINDOWS-QUALIFICATION.md).
Test reconnect and revocation. The background node and interactive desktop
have separate sessions. A successful heartbeat cannot certify the GUI.

Keep a record of the installer digest and a separate manifest of the files
it installs. Test an in-place upgrade with the same application identity,
user, test data and install scope. Check those files and repeat the job.
Rehearse recovery using a disposable checkpoint before changing real data.
Record desktop removal, platform removal and Bridge revocation separately.

## Credentials on a deployment target

A bundle must never embed a user credential. It provisions through the local
credential authority at run time.

A target with no graphical session has no native store, so the encrypted file
store is the authority there and must be initialized before provisioning. A
target with no working store of either kind is reported **unsupported** — it is
never silently downgraded, because credentials split across backends by session
health are invisible until a value cannot be found.

## Remote deployment

Vrooli Bridge maintains the connection. Onboarding applies a selection and
returns a readiness report and a machine-readable exit code. Check the reported
capabilities of the selected computer. Use an invitation and compare the three
words when nearby discovery is unavailable.

Run setup as the account that will own Vrooli. Only the designated worker
performs privileged steps. The generated packages and their active and
last-known-good records belong to that account. Verify that a repeat setup
finds the same records. Avoid copying another user's home or credentials.

**Move** needs the app installed on both computers. Onboarding checks the
destination again when the operator accepts the plan. A catalog entry or
saved files alone do not qualify. This operation transfers app data. It does
not send an unsigned executable package or grant access to another machine's
plaintext keys.

## Release gating

Before a tier ships, the recorded journeys for that tier are handed to
deployment-manager as evidence. A tier with no journey evidence is not
releasable, regardless of unit coverage.
