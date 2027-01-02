# Nashira deployment documentation

This is the maintained entry point for deployment-manager. The scenario owns
deployment policy, approval gates, release records, and the
shared evidence contract. The website adapter advances the public channel.
Target ramps own builds, packaging, execution and private staging.

These pages describe technical deployment targets. They are separate from the
commercial delivery tiers in `docs/monetization/strategy/TIERS.md`.

## Start here

- [Choose a deployment and resume a review](QUICKSTART.md)
- [Select release platforms and test devices](release-planner.md)

- [Write release notes in Versions](guides/release-notes.md)
- [Build a pinned scenario source package](guides/source-build.md) — exact repository references, managed isolation and candidate intake contract

- [Read Money and answer People](guides/money-people.md)
- [Shop operations](guides/shops.md) — availability, receipts, public checks and recovery
- [Generated endpoint catalog](../.vrooli/endpoints.json) — Connect procedures and their CLI bindings. Run `make endpoints` from the scenario directory after changing a procedure or command.
- [Shop HTTP inventory](api/shops.openapi.json) — route names, parameters and requirement identifiers for the browser and CLI
- [Resolve deployment issues](api/agent.md) — task selection, sandbox permissions, run limits and status
- [Office and Your part](api/office.md) — seller details, papers, alert schedules and agent permissions

- [Prepare an app listing](guides/listing.md) — copy, pictures, draft prices and public page text

- [Architecture](concepts/ARCHITECTURE.md) — boundaries and proto-first data flow
- [Evidence contract](guides/evidence-contract.md) — the reviewable release evidence model
- [Desktop workflow](workflows/desktop-deployment.md) — scenario-to-desktop release path
- [Commercial release runbook](workflows/commercial-release.md) — governed desktop publication into LPBS
- [Tier 2 desktop](tiers/tier-2-desktop.md) — desktop target requirements
- [Website and staging](website.md) — public availability, customer checks, waitlist and landing page updates
- [Cloud deployment guide](DEPLOYMENT-GUIDE.md) — phone-facing operator route and support status
- [Release governance engineering reference](internal/RELEASE-GOVERNANCE-REFERENCE.md) — release commands and contracts
- [CLI overview](cli/overview-commands.md) — current command surface
- [API reference](api/bundles.md) — representative Connect/API contracts
- [Product requirements](../PRD.md) — operational targets and traceability

## Reference by task

| Task | Document |
| --- | --- |
| Create and inspect profiles | [Profile commands](cli/profile-commands.md) |
| Preview desktop preparation | [Desktop commands](cli/deployment-commands.md) |
| Review target evidence | [Evidence contract](guides/evidence-contract.md) |
| Assemble a bundle | [Bundle manifest schema](guides/bundle-manifest-schema.md) |
| Sign a release | [Code signing](guides/code-signing.md) |
| Diagnose a failed release | [Troubleshooting](workflows/troubleshooting.md) |

Target-specific behavior is intentionally not repeated here. For desktop
runtime, packaging, secrets, updates, and native evidence, use the
[scenario-to-desktop documentation](../../scenario-to-desktop/docs/OVERVIEW.md).

## Engineering references

- [Architecture decision records](decisions/006-greenfield-storage.md)
- [Shared evidence decision](decisions/007-shared-evidence-contract.md)
- [Current problems and seams](internal/PROBLEMS.md) and [test seams](internal/SEAMS.md)
- [Requirements registry](../requirements/README.md)
