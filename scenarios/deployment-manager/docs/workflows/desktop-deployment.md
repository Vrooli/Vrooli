# Desktop deployment workflow

This workflow covers the governance path for a deployment Tier 2 desktop
release. It explains what deployment-manager decides. The target-specific build,
runtime, and evidence procedures live in [scenario-to-desktop](../../../scenario-to-desktop/docs/OVERVIEW.md).

## Choose the deployment shape

| Shape | Use when | Requires |
| --- | --- | --- |
| Bundled private | The app must run without a Vrooli server | Eligible local routes for every required capability |
| External-server thin client | A Tier 1 server remains the source of truth | Reachable, authenticated scenario API |
| Shared provider | A desktop app may reuse an existing provider | Broker consent, scoped lease, expiry, and provider evidence |
| Tier 2 peer | Desktop applications need direct communication | Not available until the peer protocol is implemented |

Do not call a thin client an offline app. Do not call a provider candidate a
peer protocol.

## Prerequisites

The target scenario must run through the Tier 1 lifecycle. The deployment
services should be available:

```bash
vrooli scenario start deployment-manager
vrooli scenario wait deployment-manager
vrooli scenario start scenario-to-desktop
vrooli scenario wait scenario-to-desktop
```

The dependency analyzer and credential services are started according to the
local deployment flow. If a required classification or artifact decision is
unavailable, the release must show that state rather than silently omit it.

## 1. Create a profile

Use a named profile to make the target decision reproducible:

```bash
deployment-manager profiles create my-profile my-scenario --tier 2 --json
# Set PROFILE_ID to the returned profile identifier.
deployment-manager profiles show "$PROFILE_ID"
```

The profile is operator intent. It is not a release approval.

## Try a private Linux installer

In **Deploy**, choose Desktop and Web Console. Set the version, select
Linux and include this computer in the device plan. Start the private build.
Scenario to Desktop builds an unsigned AppImage from the local workspace,
including uncommitted changes. Web Console opts into the owner’s
`build:desktop` hook. Scenario to Desktop rebuilds the renderer and
checks the entry point digest against the exported manifest. Other
scenarios without that hook need a current UI distribution before
packaging. Test Genie runs alongside the builder.
Keep the build URL to reopen the same run.

Choose **Inspect files** as soon as packaging finishes. Verify the filename
and digest. After the run finishes, choose **Check offline launch** and
confirm the check. Deployment Manager verifies the downloaded bytes against
the selected build and opens a disposable Linux x64 session with Bubblewrap
and Xvfb. The result covers offline startup of this Web Console version.
Check connected services, installation and customer journeys separately.
If the host lacks the required tools or desktop builder access, the device
stays pending. You can still report a manual test of the same file.
Use **Review release** for outstanding checks. Private tests never publish
a download or authorize a signed release.

The profile-based CLI has a separate installer receipt. Create a request
file with the profile ID and a unique key. Reuse it to replay a lost reply.

```sh
jq -n --arg profile "$PROFILE_ID" --arg key "$(uuidgen)" \
  '{app:"web-console", profile:$profile, key:$key, platform:"linux"}' > private-build.json
deployment-manager shops call website pack private-build.json
deployment-manager shops installer web-console "$PROFILE_ID"
```

Use the returned `id` to follow the builder. When the shop reports
`completed`, use the matching `sha256` and a new local output path.

```sh
scenario-to-desktop pipeline wait "$BUILD_ID" --timeout 1200
deployment-manager shops installer web-console "$PROFILE_ID"
deployment-manager shops download-installer web-console "$PROFILE_ID" "$BUILD_ID" "$SHA256" ./test.AppImage
```

A verified local session must have read access to the desktop builder for
downloads. If the session lacks access, a finished job shows `restricted`.
A changed file, removed file, superseded job or missing digest cannot be
downloaded through this flow. Read the [builder checklist](../../../scenario-to-desktop/docs/guides/build-and-packaging.md#private-linux-inputs)
and `scenario-to-desktop pipeline logs "$BUILD_ID"` for repairs.

## Prepare a signed Linux release

The signed AppImage workflow currently supports Landing Page Business Suite.
Web Console supports signed cloud archives for `web-console/staging` only.
System Monitor needs a signed Electron project before desktop publication.
Both apps can build a private Linux installer. Check the optional services
listed on the receipt before testing a feature that depends on them.

On the Landing Page Business Suite profile, open **Website for releases**
to save the destination. **Check status** asks the website for the current channel.
Choose **Prepare a signed release** there to start from an empty release
history or recheck the current destination. Enable a managed Linux GPG key
in Scenario to Desktop if prompted. Return to this tab, choose **Check
signing again** and identify the responsible team and support contact.
**Confirm website and continue** reads the current channel head from the
site and saves an immutable destination. Recheck the site after a change
to the app key, domain, update URL, channel or remote profile.

Select a complete Linux source build for the exact commit, confirm the
displayed destination and build the signed candidate. Run the Test Genie
customer journey and supply the review facts. **Open this readiness review**
returns to the exact review under this app and profile. Human approval
is separate. On a site with no previous version, signing and review are
available. The current shop opening gate still requires a verified shopper
journey from an existing version and blocks publication until then.

For the same destination step in the CLI, use the current profile version.
The resulting record includes the revision ID for candidate preparation.

```sh
jq -n --arg profile "$PROFILE_ID" --argjson version "$PROFILE_VERSION" \
  '{app:"landing-page-business-suite", profile:$profile, profile_version:$version}' > website.json
deployment-manager shops call website destination website.json
```

Use **Release readiness** for the evidence bound to a signed release.
A private build supplies no publication approval or native launch evidence.

## 2. Inspect dependencies

Read the scenario graph in Scenario Dependency Analyzer. Check each required service against the target environment, especially native binaries and databases.

## 3. Resolve blockers

Change incompatible dependencies in the scenario and test the affected workflows. Existing profile substitutions are still read during export. Verify the resulting manifest before relying on them.

## 4. Preview the target plan

Run a dry run before building a release artifact:

```bash
deployment-manager deploy-desktop --commit "$(git rev-parse HEAD)" --profile "$PROFILE_ID" --platforms linux --dry-run --timeout 20m
```

Review the generated plan for each resource:

- selected deployment mode;
- platform and architecture;
- privilege and host requirements;
- bundling policy;
- artifact identity and checksum;
- fallback and limitation;
- health and readiness contract;
- secret treatment;
- promotability.

An unsupported required resource is a terminal runtime limitation. A conditional
resource must display its host requirement before installation. A build may be
useful for investigation while remaining non-promotable.

## 5. Build and exercise the artifact

Run the pipeline after the plan is understood:

```bash
deployment-manager deploy-desktop --commit "$(git rev-parse HEAD)" --profile "$PROFILE_ID" --platforms linux --timeout 20m
```

The ramp owns the following work:

1. generate the Electron wrapper;
2. stage the scenario and selected resource artifacts;
3. verify the manifest and checksums;
4. run preflight;
5. start the private runtime when bundled mode is selected;
6. validate API, dependency, secret, and readiness behavior;
7. run the native user journey;
8. build the platform installer or portable artifact;
9. persist the evidence references.

Follow [scenario-to-desktop quickstart](../../../scenario-to-desktop/docs/QUICKSTART.md),
[build and packaging](../../../scenario-to-desktop/docs/guides/build-and-packaging.md),
and [smoke-test pipeline](../../../scenario-to-desktop/docs/reference/smoke-test-pipeline.md)
for implementation details.

## 6. Review evidence

The following are separate claims:

| Claim | Required proof |
| --- | --- |
| Source/build correctness | Build result bound to an exact source revision |
| Package integrity | Artifact hashes and release-manifest trust |
| Dependency eligibility | Target plan and resource readiness results |
| Native behavior | App launch, interaction, service operation, and clean shutdown |
| Communication | Machine assertion of the route and provider identity |
| Visual journey | Reviewer-visible, ordered, redacted evidence |
| Update behavior | Update detection, replacement, relaunch, and failure handling |

Compile or package success does not prove native behavior. A recording does not
prove communication. `unsupported` and `unavailable` are terminal evidence
states, not degraded passes. The authoritative labels and sidecar requirements
are in the [desktop evidence contract](../../../../docs/reference/scenario-to-desktop-evidence-and-tier-contract.md).

## 7. Gate and publish

The ramp asks deployment-manager for the release decision using the exact target
identity and evidence set. Publish only after the gate permits it. The release
record must retain:

- source revision;
- target OS and architecture;
- profile and target-plan identity;
- artifact hashes;
- evidence references;
- warnings and limitations;
- approval and promotion state.

Use the [managed release authority](../../../../docs/configuration/release-authority.md)
for release-manifest signing. OS installer signing and release-manifest signing
are separate trust mechanisms.

## Failure handling

When the workflow stops, preserve the distinction between:

- build failure;
- target ineligibility;
- missing or unavailable credential provider;
- missing user credential;
- service transport failure;
- service readiness failure;
- communication/authentication failure;
- insufficient evidence;
- rejected release gate.

Do not “fix” a failed release by removing a dependency, downgrading a required
service to optional, or marking an unavailable environment as passed.

## Related references

- [Deployment Hub](../../../../docs/deployment/README.md)
- [Tier 2 desktop contract](../tiers/tier-2-desktop.md)
- [Bundle manifest schema](../guides/bundle-manifest-schema.md)
- [Secrets management](../guides/secrets-management.md)
- [Evidence contract](../guides/evidence-contract.md)
- [Troubleshooting](troubleshooting.md)
