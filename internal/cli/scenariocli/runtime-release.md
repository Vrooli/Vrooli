# Retained runtime commands

These commands use the lifecycle owner. Capture and verification never stop or
start a scenario:

- `vrooli scenario capture-runtime <name[@variant]> [--path <scenario-directory>] [--artifact-dir <private-staging-directory>] [--json]`
  captures the closure declared in `.vrooli/runtime-release.json`. Capture is an
  immutable filesystem snapshot, not proof that the historical process was healthy,
  that its loaded Node modules matched disk, or that its data remains compatible.
  With `--artifact-dir`, the owner reads only declared artifacts from a separate
  private `0700` directory. Keep their paths relative to that directory. The
  service policy and closure declaration still come from the canonical scenario,
  and the owner continues to require a healthy authoritative instance. This also
  works with a retained release selected and keeps that selection in place. The
  capture reply distinguishes externally staged bytes from observed process
  identity. Retain that receipt with independent qualification evidence.
- `vrooli scenario verify-runtime <name[@variant]> <release-id> [--json]`
  verifies an exact retained manifest, files, interpreter identities, and current
  owner binding/Node closure. It uses the verified capture source path, including
  captures made with `--path`, and does not change selection.

JSON output preserves the lifecycle owner's release metadata. Human output names
the exact release ID. Errors do not emit successful release metadata. These two
commands currently support local instances only.

To select a retained runtime explicitly, use the existing restart command:

`vrooli scenario restart <name> --runtime-release <release-id> --expected-runtime-release <current-id|source>`

Both flags are required together. `source` means the working source rather than a
retained release. To return to source, provide `--runtime-release source` and the
currently selected retained ID as `--expected-runtime-release`. The lifecycle
owner checks the expected selection and verifies the retained release before stop,
under its lock. Neither `--force` nor lifecycle override flags bypass verification.
An ordinary start or restart with neither selection flag keeps durable selection.
Source CLI preparation is skipped when that lifecycle-owned selection is retained.

Selection records the previously selected retained release. If replacement fails,
the lifecycle owner restores that exact verified release only when the previous
selection was another retained release and the candidate is still current. It
never falls back automatically to mutable source. The failed start remains failed;
the restored pointer lets the next ordinary start use the known retained release.
This does not restart it inside the failed operation or prove recovery after a
controller crash between the failure and pointer write. It adds no destructive
retention or public setup-skip flag.

## Capture storage

The next capture for the same scenario and variant recovers interrupted
`.capture-v2-*` stages when no writer holds the capture lock. Keep the lock
file in place. Older `.capture-<number>` stages lack writer locks and require
separate review. External staging directories remain the caller's responsibility.

A published release may be the only copy backing a qualification receipt.
Expiration is off until you declare all external references for that variant.
To enable it, create a private regular file (mode `0600`) named
`retention.json` in the variant directory beside `selection.json`, normally
`~/.vrooli/state/scenario-releases/<scenario>/<variant>/`. For example, when
no external references exist, use

```json
{"version":1,"keep_latest":3,"external_pins":[]}
```

List every externally needed 64-character release ID in `external_pins`,
including pending deployments, independent rollbacks and direct process
launches outside lifecycle management. Update the file while captures are
idle. Remove it to disable expiration. Leave expiration off if the references
are unknown or older capture clients are still in use.

After a successful publication or recapture, the lifecycle owner can permanently
remove up to two verified releases older than seven days. It keeps the latest
`keep_latest` releases (minimum three), the returned release, current and prior
selections, external pins and releases referenced by the runtime registry,
including health, process and start-operation records. Recapture renews the
seven-day grace period. Concurrent captures defer expiration. Protected or
recent copies can exceed the configured count. No archive is created.

## Qualification and limits

The owner must author `.vrooli/runtime-release.json` before capture. Example:

```json
{"version":1,"state_contract":"external-storage-v1","paths":["api/example-api","ui/server.js","ui/package.json","ui/dist","ui/node_modules"],"interpreters":["node"]}
```

`state_contract` is a named owner compatibility contract, not a migration or data
backup. Capture excludes mutable state, credentials, environment files and
repository metadata. Service policy is retained as a normalized JSON digest only,
not copied configuration. Selection requires that digest and the current state
contract to match. A selection pointer is intent, not a running/healthy receipt.
A failed preflight restores a previous retained selection when one is verified;
without one, the failed selection stays visible for explicit recovery. Rollback
does not retry or start a process.

The supported launch subset is component executables or pinned Node script entry
points. Output, working directory and entry paths must stay in retained storage.
Node packages must have a closed declared production dependency graph, with no
external/global loader overrides. Every declared dependency rejects matching
external ancestor `node_modules` candidates at closure verification, even when an
internal directory exists: Node
can fall through when that directory has no loadable entry. Otherwise, missing
optional dependencies and explicitly optional peers are allowed. The
`--no-global-search-paths` option alone does not remove Node's ancestor lookup. Loose `.js`, `.json`, and `.node` module files
are rejected because they can shadow package directories in CommonJS resolution.
Declared `main` paths and their extension/index candidates must stay inside the
retained root, including through symlinks. These checks do not prove that every
entry is loadable or implement complete JavaScript resolution.

These are verification-time checks, not a runtime sandbox. Post-check ancestor
mutations, undeclared or dynamic imports, shared system libraries, exports,
application health, and historic modules already loaded by a running process
remain unqualified. Qualify actual behavior separately before using a release as
an operational recovery point.

An advisory foreground startup step can execute a retained native owner command
when its exact `bin/<command>` file is listed in `paths` in the runtime closure.
For example, an owner can bind a declared `["web-console", "hooks", "register"]`
step by including `"bin/web-console"` in `paths`. The bound step must declare `on_error: continue`
and use literal arguments and the canonical scenario working directory. It
executes with the managed phase environment under a 30-second cancellation
deadline. Preserve the owner command's supported dependencies across recovery.

A retained Node sidecar can name a directly managed supervisor with
`run.supervised_by`. The sidecar may use its own `{{bin.<component>}}` build
output as the entry. The lifecycle verifies both the interpreter and package
closure, then passes the pinned executable, entry, and working directory to
that supervisor through the lifecycle sidecar launch binding. The supervisor
must consume the binding on every launch, supply the configured child
environment, and include the child in its readiness proof.

A directly managed native sidecar may declare a single `run.condition.env_set`
gate. Verification still requires the exact retained native executable even
when the gate is inactive. The retained launch evaluates the gate using the
managed component environment.

Declared data/log-directory creation, unpinned or conditional lifecycle hooks,
executable stop hooks, other interpreters and Baseline engagements are rejected.
These cases require an owner-supported packaging/state-routing extension, not an
ad hoc skip flag. Existing credentials, storage, dependencies, fences, containment,
health checks and process identity rules remain in force. Selection does not make
unknown physical executors safe to stop.

Runtime health identity uses `sha256:<release-id>` for retained bytes. The build
identity of the process observed at capture is provenance only; it is not asserted
as the origin of today's on-disk files. At launch the lifecycle owner binds the
immutable release ID, selection operation ID, and exact start operation ID to the
new instance. Its health gate compares the response to those launch-time values;
the durable instance and health snapshot retain what actually served. Status and
the start-operation receipt report that process identity, even if a later CAS
selection moves the pointer while the old process is still running. A matching
healthy response from an older process therefore cannot validate the new launch.

The expected-release guard compares current content selection under the scenario
lock. It is not an intent-revision or ABA-proof history comparison. Published
release bytes are preserved; no automatic garbage collection is added.
