# Nashira · Deployment Manager

Use Nashira to prepare a Vrooli app for sale, check what a stranger can actually get and decide where a specific build may go live. The scenario identifier remains `deployment-manager`.

## Open the street

```sh
vrooli scenario start deployment-manager
vrooli scenario wait deployment-manager
vrooli scenario open deployment-manager
```

Use your signed-in Vrooli workspace. The street is private, including the app directory, release history and shopper evidence. A local browser without a verified session shows **Check access**. Open the configured sign-in link when available and recheck access after returning. A signed-in account needs Deployment Manager read access. Saving changes and approving publication require separate permissions.

1. Choose **Deploy** to resume an app or add one. Search by name or scenario ID. Select **Cloud**, **Desktop** or **Agent plugin** for a private setup. **Choose shops** lets you plan several stores together. Selecting an app alone creates nothing.
2. Choose **Listing** to prepare copy, pictures, facts and support links. **Office** holds seller details, papers, reminders and agent permissions. Only a person can make the seller’s declarations.
3. Select a shop on the street. Check its requirements and the shopper’s record for the exact build. A missing check stays visible. A private build or a successful upload alone cannot establish availability.
4. Review the version and scope before holding any public action. Let go or move off the button to cancel. Publication requires verified operator authority, the approved candidate, matching evidence and a destination revision.
5. Check the public copy. Only an observation can establish **Open**. When the outcome is uncertain, reconcile the recorded attempt before asking for another change.

**In progress and waiting** links to the exact release or readiness review. **Deploy → Saved deployments** separates profiles for the same app. **Readiness** shows checks and independent observations for one profile. **Versions** links to release details, health and recovery. **Money** distinguishes test payments from real revenue. **People** keeps customer questions and draft responses.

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

## Browser assets for desktop bundles

[Device Control](../device-control/bundle/README.md#transfer-interactive-desktop-browser-assets)
owns the offline browser and driver inventory. Deployment Manager wires the
API to the verified payload without a separately supervised driver.
