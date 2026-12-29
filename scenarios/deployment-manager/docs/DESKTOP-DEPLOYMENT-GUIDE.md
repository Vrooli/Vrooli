# Desktop deployment guide

This file is retained as a stable link for existing references. The desktop
workflow is maintained at [workflows/desktop-deployment.md](workflows/desktop-deployment.md).
The desktop packager’s implementation and runtime behavior are maintained in
the [scenario-to-desktop documentation](../../scenario-to-desktop/docs/OVERVIEW.md).

For an unsigned local AppImage, use the [private Linux installer](workflows/desktop-deployment.md#try-a-private-linux-installer).
The shop tracks the build and verifies its download independently of publication.

## Review a build

Choose **Deploy**, the app, and **Desktop**. Select a version, platforms and
devices. Expand **Test Genie** to pause a phase for one hour, one day, or
three days. A pause affects future deployment runs for that app only. Choose
**Resume** to include the phase again. Test Genie still applies its own
applicability and policy rules.

Follow the platform tracks and Test Genie together. Open **Review release**
when the build finishes. A selected device without a test result still needs
attention. Choose checks and **Resolve** to prepare an agent assignment, or
use **Recheck** to start a fresh build and suite with the same selections.

For a missing device result, skipped phase or failed suite, **Continue with
exceptions** shows every outstanding check. The checkbox accepts all listed
gaps for this release. A missing installer or source revision requires a new
build. A private installer stays private until a signed candidate for the
matching revision and targets has its own readiness approval.

Choose the release profile and signed candidate. If no candidate matches,
open website setup and prepare one. Return to Review after approval, refresh
the candidates and check the website, channel and targets before publishing.
**Publish anyway** saves the exceptions privately and starts the governed
release. If publication is uncertain, check the receipt and **Release details
and recovery** before trying again. The receipt shows **Published** once the
operation completes and each platform has a matching publication receipt.

### Evidence and retries

- `GET /api/v1/build-pauses/{app}` returns Test Genie's phase catalog and
  active expirations. A release operator can POST a phase and a duration in
  hours (0 to resume, 1, 24 or 72). The comprehensive suite receives the
  active skips when it starts.
- `POST /api/v1/builds/{id}/review` records the operator, build snapshot,
  acceptance and candidate review key. The returned key identifies this
  publication attempt across retries. It grants no release authority.
- Read `GET /api/v1/release-operations/{operation_id}` for the operation's
  idempotency key. Use it in `GET /api/v1/builds/{id}/review/{key}` to
  inspect the decision. The exception details stay out of customer-facing
  release notes.

## Web Console Linux downloads

Choose the Web Console **desktop** profile and the stable channel for a
Linux x64 AppImage. The legacy `web-console/staging` tarball belongs to
cloud staging. It cannot qualify a desktop download.

Review carries the build commit into candidate preparation. Select a clean
Scenario to Cloud source release for that commit. The commit must include
`scenarios/web-console/ui/desktop/electron-lock.json`, the desktop qualification
script and its Test Genie configuration. Scenario to Desktop rebuilds the
candidate in isolation and requires an approved Linux signer.

Readiness policy v5 requires a Test Genie receipt for the exact Web Console
desktop candidate. Test Genie checks its identity, launches it offline in a
virtual display and runs the customer journey tests from the pinned source.
The journey tests exercise application code separately from the launch check.
Configure the Test Genie readiness reporter before requesting qualification.
If an older review reports a stale policy, prepare a fresh candidate.
Private launch results and accepted test gaps cannot replace this receipt.

## CLI quick path

```bash
deployment-manager profiles create my-profile my-scenario --tier 2 --json
# Set PROFILE_ID to the returned profile identifier.
deployment-manager deploy-desktop --commit "$(git rev-parse HEAD)" --profile "$PROFILE_ID" --platforms linux --timeout 20m
```

This command starts the target pipeline. It does not, by itself, prove that the
artifact is safe to promote or that every target platform runs natively.

Read next:

- [Desktop workflow](workflows/desktop-deployment.md)
- [Tier 2 desktop contract](tiers/tier-2-desktop.md)
- [Scenario-to-desktop quickstart](../../scenario-to-desktop/docs/QUICKSTART.md)
- [Desktop evidence contract](../../../docs/reference/scenario-to-desktop-evidence-and-tier-contract.md)
