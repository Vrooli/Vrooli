# Prepare a deployment

Open Nashira from your signed-in workspace. Start on **Street** or switch to **Queue**. Choose **Deploy** for a new release.

## Update a site

Open **Landing page**. Check the hostname and time on the storefront. Expand **Health and release details** for the homepage, UI and API results. The reported build identifies the serving code. Compare it to the intended revision before calling the site current. **Public mode** describes visitor access. **Customer checks** distinguishes service health from completed customer journeys.

Use **Connect another website** to inspect a different domain. Confirm the server and environment before preparing an update. Use **Staging** for a private landing page preview. Web Console is a downloadable app. Existing Web Console server profiles remain available for recovery under saved deployments. See the [cloud guide](DEPLOYMENT-GUIDE.md).

## Build an app

1. Choose **Prepare release** on the Web Console card or find a different product in **All apps and deployments**. Choose **Desktop** for the release planner.
2. Edit the release version and [choose platforms and devices](release-planner.md). An unavailable device leaves a validation gap. Selecting a device alone does not establish a passing result.
3. Expand **Test Genie** to inspect phase settings. Any temporary pause applies to future runs for this app.
4. Choose **Build**. Select a track to inspect its last update. Pausing the animation leaves work running. Return to Street and use the build link to reopen it.
5. Review the actual outputs and outstanding checks. Select issues for a [scoped agent assignment](api/agent.md), recheck, or acknowledge eligible exceptions for this release. Missing packages, signatures, identity checks and publication authority still block distribution.

**Set up stores** opens the selected store’s requirements. Keep private keys with the signing owner. Use the public fingerprint when asked for a certificate. **Agent plugin** opens declared packages and saved setups. For example, select System Monitor to check its tools and produce a private package.

## Prepare the intended build

Choose **Use latest commit** to pin the latest commit on the deployment server, or paste a full commit ID. Verify the chosen revision contains the app, its deployment manifest and its qualification scripts. Cloud builds use committed source. Private desktop and plugin checks can use local files. A successful working-copy test cannot establish the source of a public package.

| Destination | What you can do here | What must happen before release |
| --- | --- | --- |
| Silent Founder OS production | Prepare a signed update for an existing Scenario to Cloud deployment. Review the exact bundle, target and data compatibility. | Confirm the target and predecessor evidence. The production journey also checks the signed Linux AppImage. |
| Legacy Web Console staging | Recover an existing staging deployment only when that workload is intended. Inspect the signed Linux bundle and checks before authorization. | Verify the provider, price limit, DNS and target. The authorization step can spend money. |
| Desktop | Make and download private Linux installers for Aquila or Vega. Check the build ID and SHA-256 before distributing a test copy. | Signed website preparation currently supports Silent Founder OS on Linux. A public launch needs the separate release and shopper evidence. |
| Vega plugin | Check the package locally, install it privately and verify its tools. | The trusted builder must attest to the exact app, commit and archive. Track registry review and confirm listing separately. |

When a cloud signing reply is lost, return to the same deployment in the same browser tab and choose **Resume preparation**. The service looks up the saved request before repeating unfinished work. **Open saved review** returns to checks that have started. Neither action authorizes deployment. If the profile or signing policy changed, confirm the new settings and prepare another build.

## Resume a review

**In progress and waiting** on the Street links to outstanding reviews and operations. An unknown outcome needs reconciliation. Open that attempt before starting another one. A stale progress report shows its last update time.

Choose **Deploy → All apps and deployments → app → Saved deployments → Readiness** to see earlier reviews for a profile. Open a review to compare the commit, artifact, channel and destination. Expand a check for its requirement, evidence reference and expiry when applicable. For an independent check, record your observation and a report reference without credentials. A verified reviewer must confirm the build separately. Recheck any assigned work before approving.

**Copy unresolved checks** includes the selected profile, commit, target and the evidence each owner needs to provide. Keep the review open until the owner reports fresh evidence for this build. See [checks that need an independent owner](guides/evidence-contract.md#checks-that-need-an-independent-owner) for the current limits on upgrades and first launches.

**Choose shops** opens a plan for distribution. In Windows, Google Play or iOS, [record the store’s response](guides/shops.md#track-a-store-review) against the submitted build and set a reminder. A report that a release is live still needs an independent check of the public copy.

## Inspect the same profile from the CLI

For the Aquila desktop profile, run these commands from the repository containing the candidate commit. Use the profile identifier returned by the list command.

```bash
deployment-manager status
deployment-manager profiles list
deployment-manager profiles show "$PROFILE_ID"
deployment-manager readiness-reviews list --scenario web-console --profile-id "$PROFILE_ID" --summary-only
deployment-manager deploy-desktop --profile "$PROFILE_ID" --commit "$(git rev-parse HEAD)" --platforms linux --dry-run
```

A preview describes the preparation requested for that commit. It gives no proof that a stranger can download, install or update the app. Inspect the [evidence](guides/evidence-contract.md) for the exact target and artifact. Public availability requires separate authorization.

For an existing release, start with the [read-only commands](CHEATSHEET.md).
