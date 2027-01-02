# Developer source build

`deployment-manager` owns the path from a Git repository and a chosen reference
to an unsigned, validated scenario stage, plus verified import/binding of an
already-signed release to that exact pinned artifact. The owner entry point is
`api/sourcebuild`. Downloaded code is never executed on the host. Building Git
is never authority to sign repository-controlled content: `sourcebuild` never
calls a signer, never creates local trust, and never treats a builder-controlled
`artifact_url` or signature as approval.

## Inspect, review, then execute

Inspection and execution are separate operations. Inspection pins the commit,
checks the tree and derives the deterministic build plan; it runs no build
command. Execution requires the exact inspection digest in
`execution_review_sha256`. Any changed commit, tree, request, plan or capability
availability produces a review mismatch and requires a fresh inspection.

`POST /api/v1/source-builds/inspect`, `POST /api/v1/source-builds`,
`POST /api/v1/source-builds/bind` and `POST /api/v1/source-builds/stage`
(work authorization required) and
`deployment-manager source-build` use these fields:

| Field | Required | Contract |
| --- | --- | --- |
| `scenario` | yes | Exact lowercase scenario slug. |
| `version` | no | Exact semantic version. Defaults to the exact version declared by the pinned scenario manifest; when supplied it must match that manifest version (or validate it when an older manifest omits the field). Floating values are refused. |
| `repository` | yes | Supported repository location (below). |
| `branch` / `tag` / `commit` | mutually exclusive | Chosen branch or tag, or a full lowercase 40- or 64-character Git commit ID; none pins the repository default reference. An exact commit is resolved and checked out as that object, even when a branch moves. |
| `target` | no | `package` (default) or `desktop`. |
| `platform` | only for `desktop` | `linux`, `windows` or `macos`. |
| `execution_review_sha256` | build/bind | Exact `review_sha256` returned by inspection. |

Supported repository locations are explicit:

- HTTPS URLs without embedded credentials, query or fragment.
- Local directories only beneath `DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS`
  (platform path-list). Local paths must be a repository root, not nested inside
  another repository.

`http`, `ssh`, `git@`, `ext::`, credential-bearing URLs and arbitrary local
paths are refused as `unsupported_location`. Repository receipts redact local
location values; no server-local path is serialized.

```bash
export DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS=/srv/source-fixtures
deployment-manager source-build --inspect \
  --repository /srv/source-fixtures/app-repo \
  --scenario my-app --version 1.2.3 --branch release/next \
  --target desktop --platform linux --format json

deployment-manager source-build --inspect \
  --repository /srv/source-fixtures/app-repo \
  --scenario my-app --version 1.2.3 \
  --commit 0123456789abcdef0123456789abcdef01234567 --format json

# Source stage only: never signs; copy review_sha256 from inspection.
deployment-manager source-build \
  --execution-review <review_sha256> \
  --repository /srv/source-fixtures/app-repo \
  --scenario my-app --version 1.2.3 --branch release/next \
  --target desktop --platform linux --format json
```

The inspection returns `status:"inspected"`, `review_sha256`, normalized
`request`, redacted `repository`, `source`, `plan` (target, os, arch, builder,
packaging, `signing:"separate-release-approval-or-bind"` and desktop
startup-proof requirement) and `requirements` (git, workspace-sandbox,
builder-toolchain, release-signing always false, trust-anchor for signed import,
and native-startup-proof for desktop). The review digest binds normalized
request, validated location, repository/commit, source digests, plan and
requirement availability.

Missing execution review returns HTTP 428 `execution_review_required`; changed
source/plan/capability returns HTTP 409 `execution_review_mismatch`.

## Pinning and source refusal

The reference resolves once to a full commit ID. Branch and tag references
pin that resolved commit for the review; an explicit `commit` must be a full
lowercase 40- or 64-character object ID and is resolved as a detached commit,
so moving a branch or tag cannot replace the reviewed object. Acquisition checks
out that exact commit into a fresh temporary directory and verifies `HEAD`. Git
runs with a private temporary home, system/global configuration disabled, no
credential helpers, no terminal prompt, no SSH agent and no inherited parent
environment. Checkout metadata is removed before inspection. Any changed
repository input or resolved commit requires a fresh inspection and review.

The pinned tree is refused as `unsafe_source` when it contains a nested
repository (`.git` anywhere), submodules/gitlinks, escaping or absolute
symlinks, special files, or an unsafe file name. The scenario manifest must be
a bounded regular file at `scenarios/<scenario>/.vrooli/service.json`.
Inspection resolves the exact version from that pinned manifest when `version`
is omitted (and validates an explicit request against it); a manifest version
that is missing without an explicit exact request, or is not exact semantic
versioning, is refused. `service.name` (when present) must equal the requested
scenario. The resolved exact version is part of the review digest and response
so no floating version can be confirmed.

## Existing builder owner in protected isolation

Builds reuse the existing `vrooli scenario package` owner, invoked only through
`workspace-sandbox` managed execution: `isolationLevel=full`,
`executionMode=protected`, `allowNetwork=false`, `disableHostHome=true`, a
sanitized environment and the fixed `--stage-only` package command (plus
`--desktop` for desktop targets). The execution receipt must prove
`mode=protected`, a real backend, no containment gaps, `network-deny` and
filesystem containment. Only declared regular output files are copied out and
the sandbox is deleted afterward.

### Provisioned trusted builder

The builder never resolves `vrooli` or `go` from ambient `PATH`. It resolves a
narrow trusted builder root from `DEPLOYMENT_MANAGER_SOURCE_BUILDER_ROOT` or,
when unset, the provisioned managed Vrooli runtime home (`~/.vrooli`), using
this layout:

```
<root>/bin/vrooli
<root>/opt/go/go/{VERSION,bin/go,...}
<root>/opt/node/node-v<version>-<platform>/bin/node   # optional
```

No download, host install or host tool execution occurs during resolution. The
builder binary is mounted read-only through Workspace Sandbox `policyFiles` with
its SHA-256 identity; allowlisted toolchain roles (`go`, optional `node`) are
mounted read-only through the narrow Workspace Sandbox `toolchains` capability
at fixed destinations below `/opt/deployment-manager-builder`; callers cannot
select arbitrary host mounts or destinations. The environment is an explicit
sanitized set: `GOROOT`, `GOTOOLCHAIN=local`, `GOCACHE`/`GOMODCACHE` in the
sandbox `/tmp`, `GOMAXPROCS`, and a fixed `PATH` with the builder mounts first.
`VROOLI_LOCAL_REFRESH=0` stops the provisioned CLI from compiling or writing a
host checkout inside the build; the trusted builder is already the admitted
executable. No credentials, signing material or network capability cross the
boundary.

The builder identity is the SHA-256 of the exact `vrooli` executable, the Go
release `VERSION`, and the complete content tree of the pinned Go root (plus
optional Node root). It is included in the `builder-toolchain` requirement
detail, so the execution review digest binds it. Build refuses a changed
builder as `execution_review_mismatch` before launch, and re-verifies content
after execution, refusing the artifact if the provisioned toolchain changed
during the build. The Workspace Sandbox requirement also verifies that the
service advertises `read-only-toolchain-roots`; an older service is reported as
an up-front incompatible prerequisite instead of a misleading missing-toolchain
failure.

The build stage is a random single directory inside the disposable sandbox
copy, never inside the reviewed host source tree. Workspace Sandbox applies a
`behavior.writePolicy` allowing writes only to that one stage path; everything
else in `/workspace` is read-only, and outputs are copied back through the
Workspace Sandbox files API. After the build the owner re-inspects the pinned
source and refuses the artifact with `execution_review_mismatch` if the
reviewed content or tree digest changed.

Built stages are validated through existing `desktop-component` app package
rules (`ValidateStagedApp`, `Unpack`, `VerifyAppTree`, desktop launch files and
startup proof). No parallel packager is used. A builder-supplied
`entry.signed.json` or any extra file is refused. A builder-controlled
`artifact_url` is inert metadata and never triggers signing.

Vrooli basic install does not embed build toolchains. Missing `git`, protected
`workspace-sandbox` containment, the existing builder toolchain, or
deployment-manager state storage is returned as HTTP 412
`prerequisites_missing`, never as a successful receipt.

## Unsigned staging and signed-release import/bind

`POST /api/v1/source-builds` always stages unsigned results:

- `staged_needs_release_signing` (package): valid unsigned stage stored,
  `outstanding:["release_signing"]`, artifact kind `unsigned-app-package`,
  `entry_name:"entry.json"`, `signed:false`.
- `candidate_validated` (desktop): validated desktop candidate through the
  existing app package rules, with `outstanding` naming
  `native_startup_proof` when valid `started.json` for the exact package/target
  is absent and always `release_signing`. Candidate contract
  `deployment-manager.sourcebuild.desktop-candidate/v2` has status `validated`
  and is never `verified` from Build.

Genuinely unsigned or unproven results remain staged and need separate approval
by the existing release owner (or supported isolated developer use). Sourcebuild
never signs an unsigned stage and never generates or trusts a local key.

An already-signed release (`entry.signed.json` + `component.tar.gz`) can be
imported/bound through `POST /api/v1/source-builds/bind` or:

```bash
deployment-manager source-build --bind \
  --execution-review <review_sha256> \
  --signed-entry ./entry.signed.json --component-archive ./component.tar.gz \
  --repository /srv/source-fixtures/app-repo \
  --scenario my-app --version 1.2.3 --format json
```

The CLI reads local files and sends content only; the API accepts no file
paths. Bind requires the configured publisher anchor
(`DEPLOYMENT_MANAGER_SOURCE_PUBLISHER_ANCHOR`, fallback
`DEPLOYMENT_MANAGER_SOURCE_TRUST_ANCHOR` or
`<VROOLI_ROOT>/install/vrooli-release.pub`); a missing anchor is
`prerequisites_missing`. Bind re-pins the source, rejects stale review, requires
a previously stored source stage from the same review and exact artifact
identity, verifies the signature against the configured publisher anchor with
existing `SignedEntry.Verify`, compares the canonical signed entry to the exact
pinned unsigned stage (plus valid signed desktop startup proof), verifies
archive SHA256/size/tree and `Unpack`/`VerifyAppTree`, and then stores
deterministic verified local library media in the stage directory
(`entry.json`, `component.tar.gz`, optional `started.json`,
`entry.signed.json`).

Changed artifact, changed publisher, changed source/review or missing pinned
stage is refused (`verification_failed` or `execution_review_mismatch`), never
silently re-signed. On success the receipt is `status:"artifact_verified"`,
`artifact.kind:"signed-app-package"`, `entry_name:"entry.signed.json"`,
`signed:true`, `outstanding:[]`; signed desktop also requires valid startup
proof and returns candidate status `verified`. When the caller is a verified
account, Bind also issues a single-use opaque `stage_handle` bound to that
identity, review, binding, digest/size, entry digests and startup state.

`POST /api/v1/source-builds/stage` accepts only that opaque handle plus the
expected exact review, artifact digest/size, entry name/digest and startup
state — never a server path or arbitrary digest. It rechecks work authorization,
the same current account, the stored immutable build binding, the configured
publisher anchor/signature, exact archive/entry bytes and signed startup
attestation, then returns content only (`entry_signed`,
`component_archive_base64`, optional `startup`) and consumes the handle. A
replayed, expired, tampered, incomplete, wrong-stage or other-account request is
refused. This lets a remote Onboarding consumer receive a verified stage
without sharing deployment-manager's filesystem.

## Go owner entry points

```go
inspection, err := sourcebuild.Service.Inspect(ctx, sourcebuild.Request{...})

receipt, err := sourcebuild.Service.Build(ctx, sourcebuild.Request{
    ..., ExecutionReviewSHA256: inspection.ReviewSHA256,
})

bound, err := sourcebuild.Service.Bind(ctx, sourcebuild.BindRequest{
    ..., ExecutionReviewSHA256: inspection.ReviewSHA256,
    EntrySigned: signedEntryJSON, ComponentArchiveB64: base64Archive,
})

stage, err := sourcebuild.Service.OpenStage(bound.Artifact.SHA256)
// stage.EntryPath is entry.signed.json when stage.Signed; both are inside stage.Dir.
// OpenStage re-verifies stored proof against the configured publisher anchor,
// unsigned stage entry and archive digest after a restart.

transfer, err := sourcebuild.Service.TransferStage(ctx, sourcebuild.StageTransferRequest{
    StageHandle: bound.StageHandle, ExecutionReviewSHA256: inspection.ReviewSHA256,
    ArtifactSHA256: bound.Artifact.SHA256, ArtifactSizeBytes: bound.Artifact.SizeBytes,
    EntryName: bound.Artifact.EntryName, EntrySHA256: bound.Artifact.EntrySHA256,
    StartupProof: bound.Artifact.App.StartupProof,
})
```

Host paths are never returned over HTTP/CLI. Stored stages are content-addressed
by archive SHA256 under deployment-manager state with bounded regular files;
build bindings bind review/source/artifact digests to that stage.

## Verification

```bash
cd scenarios/deployment-manager/api && GOMAXPROCS=2 go test ./sourcebuild -count=1
cd scenarios/deployment-manager/api && GOMAXPROCS=2 go test ./sourcebuild -run 'TestGitLibraryHandoff' -count=1
cd scenarios/deployment-manager/cli && GOMAXPROCS=2 go test ./sourcebuild ./domains/... -count=1
```

Focused tests use a small local synthetic Git repository and deterministic safe
test machinery (a throwaway test publisher key and fake protected isolation
producing a real `desktop-component` stage from the pinned marker). Covered:
builder-controlled URL cannot trigger signing, builder-supplied signed entry is
refused, already-signed media binds and verifies as library input, changed
artifact/publisher/source/stale review rejected, desktop proof/signature states,
no server-local paths exposed, builder source mutation refused, and trusted
builder resolution/mount contracts. No real signing, external calls or toolchain
installation is required. The cross-module handoff fixture under
`testdata/git-library-handoff` uses only non-ignored files: `publisher.json`
holds the test-only public key and `stage.response.json` owns the signed entry
and component archive content (no committed `*.pem` or `*.tar.gz`). Tests refuse
extra files and copy the explicit fixture set to a temp export directory before
reading, so ignored local leftovers cannot satisfy them.

An opt-in live proof with a buildable local repository and the real Workspace
Sandbox service is available as `TestLiveProtectedBuilderRealLocalScenario`:

```bash
cd scenarios/deployment-manager/api
VROOLI_SOURCEBUILD_LIVE_SERVICE_URL=http://127.0.0.1:<port> \
  GOMAXPROCS=2 go test ./sourcebuild -run TestLiveProtectedBuilderRealLocalScenario -count=1 -v
```

For a repeatable isolated proof without touching a shared service, build and
start a fresh Workspace Sandbox API with isolated state on an ephemeral loopback
port:

```bash
cd scenarios/deployment-manager/api
DEPLOYMENT_MANAGER_SOURCE_BUILDER_ROOT=<provisioned-builder-root> \
  VROOLI_SOURCEBUILD_LIVE_ISOLATED=1 GOMAXPROCS=2 \
  go test ./sourcebuild -run TestLiveProtectedBuilderRealLocalScenario -count=1 -v
```

This requires the host's standard user-namespace/bubblewrap containment and a
provisioned builder root. `VROOLI_SOURCEBUILD_LIVE_SERVICE_URL` remains supported
for a compatible already-running service.

The deterministic two-process contract proof runs the real sourcebuild HTTP
owner and the real Onboarding `internal/gitsource` client, package store,
planner and appinstall apply as independent test helpers in their existing
modules over loopback only:

```bash
cd scenarios/deployment-manager/api
VROOLI_GIT_HANDOFF_CROSS_MODULE=1 GOMAXPROCS=2 \
  go test -mod=readonly ./sourcebuild -run '^TestCrossModuleGitHandoffWorkflow$' -count=1 -v
```

The producer helper uses the deterministic `fakeIsolation` builder seam and a
throwaway test publisher key; the separate release-signing seam signs the real
stored build stage, never a pasted response. It proves default-branch resolution
without a version input, unsigned build, bind, single-use trusted stage transfer,
Onboarding-owned staged content, plan/apply install, saved app data and reopen,
wrong-actor/unauthenticated refusals, wrong publisher refusal, and changed
producer/consumer content refusal across disjoint temporary roots. No network,
real signing, live service, credentials or host installation is used.
