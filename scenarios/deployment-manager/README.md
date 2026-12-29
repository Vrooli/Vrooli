# Nashira · Deployment Manager

Use Nashira to prepare a Vrooli app for sale, check what a stranger can actually get and decide where a specific build may go live. The scenario identifier remains `deployment-manager`.

## Open the street

```sh
vrooli scenario start deployment-manager
vrooli scenario wait deployment-manager
vrooli scenario open deployment-manager
```

Use your signed-in Vrooli workspace. The street is private, including the app directory, release history and shopper evidence. A local browser without a verified session shows **Check access**. Open the configured sign-in link when available and recheck access after returning. A signed-in account needs Deployment Manager read access. Saving changes and approving publication require separate permissions.

## Decide what to ship

Street shows the public website and the shops distributing your apps. Switch to **Queue** to work through the same decisions as a list. A successful website check means the page responded. Each download, login and payment journey still needs its own evidence.

- **Landing page** opens the site report. Check the public mode, customer journeys, private staging and server connection separately. A public address alone grants no access to a machine.
- **Web Console** opens [release preparation](docs/release-planner.md). Choose a version, platforms and devices. Follow each build and Test Genie on its own track. You can leave the page and return from Street.
- **Agent plugin** lists declared plugins and saved plugin setups. Select the app to inspect its builder requirements before packaging.
- **All apps and deployments** searches the full directory, including saved profiles. Choose **Readiness** on the exact profile to resume a release decision.
- **Set up stores** brings account, signing, seller and listing work together. You can do the work yourself or [review a scoped assignment](docs/api/agent.md).

A private package, an accepted test gap and a published release are different records. When a result is uncertain, reopen the original operation before retrying. Verify the public copy after distribution.

## What runs where

| Owner | Responsibility |
| --- | --- |
| Nashira | Profile identity, listing revisions, shop actions, shopper decisions and release history |
| [Delivery ramp](../../packages/delivery-ramp-go/) | Shop definitions, request and receipt types, website transport |
| [Desktop packager](../scenario-to-desktop/) | Building, signing, installer identity and private upload |
| [Landing Page Business Suite](../landing-page-business-suite/) | Download channels, update feeds and access checks |
| [Device Control](../device-control/) | Device access, capture and evidence storage |
| [Scenario to Plugin](../scenario-to-plugin/) | Agent plugin composition, signed release evidence and OCI registry checks |
| [Compute Manager](../compute-manager/) | Provider connections, machine selection and server cost records |
| [Cloud ramp](../scenario-to-cloud/) | Server execution and recovery |
| [Scenario Dependency Analyzer](../scenario-dependency-analyzer/) | Dependency analysis and portability advice |

Shop definitions describe requirements even when no adapter or account is connected. Check the returned actions for that app and platform. A store appearing on the street says nothing about account approval or distribution rights.

## Inspect and verify

- [Operator quickstart](docs/QUICKSTART.md) covers local preparation.
- [SQLite upgrade rehearsal](docs/decisions/006-greenfield-storage.md#rehearse-an-upgrade) checks a private copy of existing operator data.
- [Deployment secrets](docs/api/deployment-secrets.md) come from resource and scenario declarations. Preview a plan with `deployment-manager secrets plan --scenario NAME --tier tier-4-saas`.
- [Documentation](docs/README.md) links to release evidence, command references and the cloud runbook.
- [Product requirements](PRD.md) and the [requirement registry](requirements/) track delivery obligations.

```sh
deployment-manager profiles list
test-genie execute deployment-manager --wait
```

The [browser cases](bas/) open the catalog on a phone and a wide screen without creating a profile. Use isolated test data for mutations. Never use live payment cards, open a public download or change a live site as part of a test.

### Record the deployment workspace

From `scenarios/deployment-manager`, build the UI and run the opt-in Playwright contract. It needs Chromium, Python Playwright and FFmpeg. The deployment walkthrough reads the public vrooli.com endpoints and the local System Monitor plugin and device inventory. Use a running Scenario to Plugin owner. It uses a disposable database, test principal, empty cloud inventory and controlled producer events so the failure and exception paths are reproducible.

```sh
(cd ui && pnpm build)
(cd api && NASHIRA_BROWSER_OUTPUT=/tmp/deployment-proof NASHIRA_BROWSER_DEPLOY=1440 go test ./server -count=1 -run '^TestStreetBrowser$')
```

Use width 390 for touch or 320 for dark mode with reduced motion. Each run saves the MP4, screenshots and request status log. To exercise the real private Linux packager separately, run the following from the same scenario directory with Scenario to Desktop available. This builds an unsigned installer and leaves distribution unchanged.

```sh
(cd api && NASHIRA_BUILD_WEB_CONSOLE=1 go test -timeout 35m -count=1 -v ./handlers/builds -run '^TestPrivateLinuxPackage$')
```

### Record a real private build

With Scenario to Desktop and Test Genie running, this opt-in test builds Web Console 0.0.1 for Linux and starts the comprehensive Web Console suite. The browser uses an isolated workspace. A failing suite can produce a valid review. The test requires a terminal Test Genie receipt and a completed installer with a digest.

```sh
(cd api && NASHIRA_BROWSER_OUTPUT=/tmp/private-linux NASHIRA_BROWSER_DEPLOY=1440 NASHIRA_BROWSER_LIVE_LINUX=1 go test -timeout 100m ./server -count=1 -run '^TestStreetBrowser$' -v)
```

To rehearse a restart, add `NASHIRA_BROWSER_RESUME=/tmp/private-linux/linux-build.json` to that command with a completed package and an existing suite ID. The test follows the existing run in temporary storage. It opens the offline confirmation and cancels before launch. Use [the Linux workflow](docs/workflows/desktop-deployment.md#try-a-private-linux-installer) for an actual startup check.

## Browser assets for desktop bundles

[Device Control](../device-control/bundle/README.md#transfer-interactive-desktop-browser-assets)
owns the offline browser and driver inventory. Deployment Manager wires the
API to the verified payload without a separately supervised driver.
