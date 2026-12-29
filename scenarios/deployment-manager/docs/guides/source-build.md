# Developer source build

`deployment-manager` owns the path from a Git repository and a chosen reference
to an isolated, pinned source package. The owner entry point is
`api/sourcebuild`. Downloaded code is never executed on the host and a remote
repository is never reported as ready.

## Request

`POST /api/v1/source-builds` (work authorization required) and
`deployment-manager source-build` accept the same fields:

| Field | Required | Contract |
| --- | --- | --- |
| `scenario` | yes | Exact lowercase scenario slug. |
| `version` | yes | Exact semantic version. It must match the pinned scenario manifest root `version`. |
| `repository` | yes | Supported repository location (below). |
| `branch` / `tag` | mutually exclusive | Chosen branch or tag; neither pins the repository default reference. |
| `target` | no | `package` (default) or `desktop`. |
| `platform` | only for `desktop` | `linux`, `windows` or `macos`. |

Supported repository locations are explicit:

- HTTPS URLs without embedded credentials, query or fragment.
- Local directories only beneath `DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS`
  (platform path-list). Local paths must be a repository root, not nested inside
  another repository.

`http`, `ssh`, `git@`, `ext::`, credential-bearing URLs and arbitrary local
paths are refused as `unsupported_location`.

```bash
export DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS=/srv/source-fixtures
deployment-manager source-build \
  --repository /srv/source-fixtures/app-repo \
  --scenario my-app --version 1.2.3 --branch release/next \
  --target desktop --platform linux --format json
```

## Pinning and source refusal

The reference resolves once to a full commit ID. Acquisition checks out that
exact commit into a fresh temporary directory and verifies `HEAD`. If the
reference moves between resolution and acquisition, the resolved commit is
still built when available; if it is gone, the request fails as
`reference_changed` and the operator must retry to pin the current commit.

Git runs with a private temporary home, system/global configuration disabled,
no credential helpers, no terminal prompt, no SSH agent and no inherited
parent environment. Checkout metadata is removed before inspection.

The pinned tree is refused as `unsafe_source` when it contains a nested
repository (`.git` anywhere), submodules/gitlinks, escaping or absolute
symlinks, special files, or an unsafe file name. The scenario manifest must be
a bounded regular file at `scenarios/<scenario>/.vrooli/service.json`; its
version must equal the requested exact version and its `service.name` (when
present) must equal the requested scenario.

## Managed isolation and prerequisites

Packaging runs only through `workspace-sandbox` managed execution:
`isolationLevel=full`, `executionMode=protected`, `allowNetwork=false`,
`disableHostHome=true`, an explicit sanitized environment, and a fixed
allowlisted `tar` command that writes the deterministic source archive. The
execution receipt must prove `mode=protected`, a real backend, no containment
gaps, `network-deny` and filesystem containment. The sandbox is deleted after
the artifact is copied out.

Vrooli basic install does not embed build toolchains. Missing prerequisites are
returned as HTTP 412 `prerequisites_missing` with an explicit list, never as a
successful receipt: `git` for acquisition, `workspace-sandbox` protected
containment at `WORKSPACE_SANDBOX_URL` (or discovered), `tar` inside the
isolated environment, and deployment-manager state storage.

Successful responses carry `status: "source_built"`, the repository location,
reference and commit, content manifests, the stored source package SHA256/size,
and isolation provenance. The package is stored content-addressed under
deployment-manager state; host paths are not returned over HTTP or CLI.

## Packaging candidate intake contract (Cepheus)

The callable owner entry point is:

```go
receipt, err := sourcebuild.Service.Build(ctx, sourcebuild.Request{...})
path, err := sourcebuild.Service.OpenArtifact(receipt.Artifact.SHA256)
```

For `target: "desktop"`, `receipt.Candidate` has contract
`deployment-manager.sourcebuild.candidate-source/v1` and
`status: "prepared_for_intake"`. It binds the exact source commit, scenario,
version, platform, content manifest, scenario tree and stored source package
digest. Candidate intake can consume that object and `OpenArtifact`; this owner
does not mint a `CandidateIntent`, materialize signed bytes or claim a
candidate/remote is ready.

## Verification

```bash
cd scenarios/deployment-manager/api && go test ./sourcebuild
cd scenarios/deployment-manager/cli && go test ./sourcebuild ./domains/...
```
