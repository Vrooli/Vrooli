# Git source into the library

`/apps/git` adds an app from a reviewed Git revision without executing the
repository on the host. It is a separate Onboarding contract
(`vrooli.vrooli_onboarding.v1.gitsource.GitSourceService`) so the shared
`library.proto` and package-source flow remain untouched.

## Flow

1. The person chooses the **official Vrooli repository** or a personal/custom
   repository, the repository default, a branch, a tag or a full exact commit,
   the scenario ID and package or desktop target. Repository, revision, target
   and platform are segmented choices with keyboard-visible focus. The default
   choice is the repository's own default branch; no branch name is hardcoded
   or implied. The official repository is server-owned; a browser cannot
   replace it. For the official repository, known library apps are offered as
   scenario suggestions from real library metadata; a personal repository keeps
   an explicit scenario ID input with no shared suggestions. An exact commit
   must be a full lowercase 40- or 64-character object ID and is resolved as a
   detached commit, so a moving branch or tag cannot replace it. No manual
   version is requested in the primary flow: the source-build owner resolves
   the exact version from the pinned scenario manifest. An optional secondary
   field exists only for repositories whose manifest has no declared version.
2. `InspectGitSource` asks deployment-manager
   `POST /api/v1/source-builds/inspect` through the existing local-client
   authority boundary. It returns a pinned commit, resolved exact version,
   source digests, the build plan, trust/isolation requirement status and setup
   prerequisites. The repository locator, including any URL credential, is
   never returned or logged. An opaque `gitreview-...` handle owns the reviewed
   request (including the resolved version) on the server for 20 minutes.
3. The screen shows the resolved immutable commit, resolved exact version,
   source digests, trust, isolation, packaging/signing plan and every setup
   requirement before the person chooses **Build reviewed source**. A repository
   default and a named branch are labelled distinctly from the producer's
   resolved reference.
4. `ExecuteGitSource` calls `POST /api/v1/source-builds` with the stored review
   digest. The source-build owner runs only protected workspace-sandbox
   isolation. Missing `git`, workspace-sandbox or the scenario builder returns
   an explicit missing-tools explanation; nothing is installed.
5. The producer intentionally never signs repository-controlled content. Build
   results are `staged_needs_release_signing` or `candidate_validated` and are
   never offered for installation. If the release owner has separately signed
   the exact matching release, the optional **Bind signed release** step calls
   `POST /api/v1/source-builds/bind` with content only (no paths). For a
   reviewed desktop candidate the public `BindGitSourceRequest` also carries
   the matching optional `startup_json` content from the reviewed release
   media; the UI shows the **Startup proof** file only for a desktop build and
   requires it before binding. The content is bounded to 1 MB, is refused for a
   package-target review, and is forwarded by Onboarding to the producer's
   existing `BindRequest.Startup` verification. A tampered, mismatched or
   missing proof cannot replace the reviewed artifact. An `artifact_verified`
   signed stage receives a single-use opaque `gitstage-...` producer handle
   bound to the current account, immutable review, digest/size, entry digests
   and startup state. Onboarding then calls `POST /api/v1/source-builds/stage`
   with that handle and exact expected identity, receiving content only. It
   verifies the publisher signature with the existing installation trust root,
   exact archive/entry digest and size, and any signed desktop startup
   attestation, then writes its own bounded `entry.signed.json`,
   `component.tar.gz` and optional `started.json` stage and issues the opaque
   `gitpkg-...` handle. It never reads deployment-manager's filesystem and
   never trusts a caller path.
6. `PlanGitSource` resolves that handle server-side and invokes the existing
   shared library planner with the signed package stage. It returns the
   existing opaque review plan handle; the person reviews and approves through
   the normal plan/apply screens.

## Refusals and privacy

- Repository locators, URL credentials, host paths and operator paths never
  enter the address, browser history, browser storage, error answers or the
  plan. Only opaque handles cross the browser boundary.
- Inspect, Execute, Bind and Plan are mutation operations requiring a verified
  person who may change the computer, and are local-only. View-only or remote
  screens do not offer the action; direct remote calls are refused.
- Unsigned, unverified, unreviewed or changed-source packages cannot reach the
  library planner. The shared `appinstall`/`desktop-component` verifier re-checks
  the signed package against the installation trust root. Desktop startup proof
  content is optional only on the wire so package-target binds stay unchanged;
  a desktop review requires the matching proof and a package review refuses one.
- Default, branch, tag and full exact commit are mutually exclusive inputs.
  The inspected commit and resolved exact version are pinned in the review
  digest; changing the reference, manifest version or any request input
  requires a fresh inspection, and acquisition verifies that the checked-out
  `HEAD` equals the reviewed commit.

## Verification

- `cd scenarios/vrooli-onboarding/api && GOMAXPROCS=2 go test -mod=readonly ./internal/gitsource ./handlers/gitsource ./internal/authz ./internal/modules -count=1`
- Cross-scenario handoff proof: `cd scenarios/vrooli-onboarding/api && GOMAXPROCS=2 go test -mod=readonly ./internal/gitsource -run 'TestGitSourceFixtureHandoff|TestGitSourceStageTransfer' -count=1`. The fixture is the serialized real producer output under `scenarios/deployment-manager/api/sourcebuild/testdata/git-library-handoff` (throwaway public key only in `publisher.json`; producer test `TestGitLibraryHandoffProducerProof` regenerates it when `SOURCEBUILD_WRITE_HANDOFF_FIXTURE_DIR` is set). The fixture carries no ignored `.pem` or `.tar.gz` files: `stage.response.json` owns the signed entry and component archive content, and both producer and consumer tests copy only the explicit non-ignored fixture files to a temporary export directory before reading them. The two-temp-root HTTP integration keeps producer and onboarding storage separate and covers tampered/incomplete/replayed/wrong/stale stages and changed publisher. Producer side: `cd scenarios/deployment-manager/api && GOMAXPROCS=2 go test -mod=readonly ./sourcebuild -run 'TestGitLibraryHandoff|TestStageTransfer' -count=1`.
- One real producer-to-consumer proof with no serialized response fixture: `cd scenarios/deployment-manager/api && VROOLI_GIT_HANDOFF_CROSS_MODULE=1 GOMAXPROCS=2 go test -mod=readonly ./sourcebuild -run '^TestCrossModuleGitHandoffWorkflow$' -count=1 -v`. It compiles and launches the Onboarding `internal/gitsource` helper binary in its own module and the sourcebuild helper binary in its module; they share only a loopback URL, fixed synthetic session actor and disjoint temp state/home roots. It drives default-branch resolution with omitted version, unsigned build, release-signing test seam over the actual built stage, bind, trusted content-only stage transfer, plan/apply install, saved data and reopened app/plan, wrong-actor/unauthenticated refusals, wrong publisher owner refusal, changed producer archive refusal on redownload, and changed onboarding-owned stage refusal on reopen.
- `cd scenarios/vrooli-onboarding/api && GOMAXPROCS=2 go test -mod=readonly ./internal/server -run 'TestEndpointContract|TestConnectReference|TestTransportDriftGate|TestEveryRegisteredRouteIsInTheSurfaceContract|TestEveryOnboardingProcedureHasExplicitAuthorizationClassification' -count=1`
- Transport through the actual Connect handler: `cd scenarios/vrooli-onboarding/api && GOMAXPROCS=2 go test -mod=readonly ./handlers/gitsource -run '^TestConnectBindGitSourceTransportsOptionalDesktopStartupProof$' -count=1`
- `cd scenarios/vrooli-onboarding/ui && npx vitest run src/flows/git-source.test.tsx src/flows/source.test.tsx --reporter=dot`
