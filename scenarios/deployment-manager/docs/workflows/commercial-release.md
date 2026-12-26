# Commercial release runbook

This runbook drives one governed deployment Tier 2 desktop release from a built scenario
into the Landing Page Business Suite (LPBS) download catalog. It is the operator
sequence for the commercial path. It repeats no target implementation details:
the desktop ramp is owned by
[scenario-to-desktop](../../../scenario-to-desktop/docs/OVERVIEW.md), the catalog
and update feed are owned by
[landing-page-business-suite](../../../landing-page-business-suite/docs/reference/api/OVERVIEW.md),
and the release identity and evidence rules are owned by the
[evidence contract](../guides/evidence-contract.md).

The profile's `--tier 2` value names the technical desktop target. It is not a
commercial subscription tier; see the [Deployment Hub vocabulary](../../../../docs/deployment/README.md#two-tier-vocabularies).

## Planes and ownership

| Plane | Owns | Repo surface |
| --- | --- | --- |
| deployment-manager | Profile, readiness review, release identity, publish gate, release record | `api/releases`, `api/readiness` |
| scenario-to-desktop | Electron build, packaging, signing, private upload | `api/pipeline`, `api/deploy` |
| landing-page-business-suite | Artifact bytes, catalog, immutable channel revisions, update feed | `api/internal/delivery` |

Nashira owns the decision and the public promotion. The desktop ramp stages
private artifacts. Its credential can no longer promote the website channel.
Only a successful download and digest check through Observe establishes that
the website is open.

## Platform and architecture rule

Release targets are architecture-qualified identifiers such as `linux-x64`,
`darwin-arm64`, and `win-x64`. The LPBS catalog and the electron update feed are
operating-system scoped. One canonical projection
(`api-core/targetmodel.ProjectDesktopPlatform`) maps a target identifier to
`windows`, `mac`, or `linux` plus `amd64` or `arm64`.

- The catalog stores one artifact per operating system per channel. A release
  that maps two architectures onto one operating system is refused before the
  owner effect starts.
- The architecture is retained in artifact metadata (`architecture` and
  `target_id`) so the published bytes remain attributable to a machine class.
- Always pass the same target identifiers to the readiness review, the release
  start, and the candidate. They are compared as an exact set.

## Prerequisites

Local services run through the lifecycle:

```bash
vrooli scenario start deployment-manager
vrooli scenario wait deployment-manager
vrooli scenario start scenario-to-desktop
vrooli scenario wait scenario-to-desktop
vrooli scenario start landing-page-business-suite
vrooli scenario wait landing-page-business-suite
```

Use the signed-in workspace and its verified access to Deployment Manager. The review and publication decisions require an independent human operator. An agent's delegated permission to prepare a draft cannot approve a release. Never paste credentials into shell arguments, examples or receipts.

Check access with `deployment-manager profiles list`. If the service returns 401 or 403, restore the session or request the missing capability through the workspace. A working health endpoint cannot establish permission to read private profiles.

LPBS must have all of the following before a governed release can complete:

- a `download_apps` row for the bundle/app pair (web-console is seeded under
  `business_suite`), and configured storage settings with working S3 credentials;
- an active remote-profile session and service-to-service auth enabled;
- Deployment Manager's `deployment-manager-lpbs-release-manager` principal
  issued to the credential authority. Until that principal is issued, the
  temporary `LPBS_SERVICE_SECRET` fallback may be used for Deployment Manager
  release readiness and delivery calls.
  (`scenario-to-desktop deploy-target doctor <target>` reports readiness).

Authority that is not code:

- operating-system installer signing (Windows Authenticode, macOS Developer
  ID/notarization, Linux package signing); web-console currently declares Linux
  GPG only in `signing.json`;
- release-manifest signing through `vrooli release-authority`;
- a reachable staging destination and an independent reviewer.

## 1. Create the profile

```bash
deployment-manager profiles create web-console-desktop web-console --tier 2 --json
# Set PROFILE_ID to the returned identifier.
deployment-manager profiles show "$PROFILE_ID"
```

Record the profile ID. It is the key for the release config, candidate, and
release start.

## 2. Configure LPBS release coordinates

Use the generated `LPBSService.SaveConfig` operation. Supply the profile ID
and the public site coordinates in the request.

```json
{
  "profile_id": "<profile-id>",
  "lpbs_domain": "https://<lpbs-host>",
  "lpbs_remote_profile": "<remote-profile-tag>",
  "lpbs_app_key": "web-console",
  "default_channel": "stable",
  "update_url": ""
}
```

The publish step refuses to start without an exact app key and remote profile.
The remote profile may be session-authenticated or service-authenticated. For
unattended releases, use the scoped release principal. The temporary legacy
mode uses
`LPBS_SERVICE_SECRET`. Service-principal credentials are exchanged for
short-lived tokens and reread from the credential authority on every exchange.
The legacy mode has no seven-day session expiry and requires no
human login.
Leave `update_url` blank for a governed release: the owner-derived update URL is
bound at publish time.

## 3. Register the candidate

The candidate is the immutable source, build-input, and final-signed-bytes
identity. Candidate registration hashes the canonical bytes, so the returned
`candidate_id` and `artifact_manifest_digest` are the values every later step
must bind.

```bash
deployment-manager releases register-candidate --file candidate.json
```

```json
{
  "source_revision": "<git-commit>",
  "profile_revision": "<profile-version-id>",
  "build_inputs": {"node": "22", "electron": "38"},
  "dependency_lock_digest": "sha256:<lockfile-digest>",
  "policy_digest": "sha256:<readiness-policy-digest>",
  "capability_declaration": {
    "support_owner": "vrooli-support",
    "incident_owner": "vrooli-oncall",
    "customer_contact": "support@vrooli.com",
    "release_authority": "deployment-manager",
    "rollback_authority": "deployment-manager",
    "degraded_mode_authority": "vrooli-oncall"
  },
  "artifacts": [
    {
      "target": {
        "id": "linux-x64",
        "platform": "linux",
        "os": "linux",
        "architecture": "amd64",
        "format": "appimage"
      },
      "immutable_ref": "s3://<bucket>/<final-artifact>",
      "digest": "sha256:<final-artifact-digest>",
      "size_bytes": 123456789,
      "signature_digest": "sha256:<signature-digest>",
      "signer_ref": "vrooli/desktop-signing"
    }
  ]
}
```

Add one artifact per target. The artifact `target.id` values are the exact
release target set.

## 4. Register the destination revision

```bash
deployment-manager releases register-destination --file destination.json
```

```json
{
  "kind": "lpbs",
  "destination_id": "<remote-profile-tag>",
  "configuration_digest": "sha256:<lpbs-config-digest>",
  "channel": "stable",
  "expected_channel_revision": "0"
}
```

`destination_id` must equal the LPBS remote profile in the profile release
config. Bind the actual numeric head revision from the site. Zero is only
valid before the first promotion. A changed revision requires a fresh review.
The channel must match the release channel.

## 5. Prepare and approve readiness

Use the candidate commit and artifact manifest digest from the registered build. Set the destination revision and authorization epoch from the same review context. This example assumes a paid commercial release of Web Console on stable Linux.

```bash
deployment-manager readiness-reviews prepare web-console "$PROFILE_ID" "$COMMIT" "$ARTIFACT_DIGEST" stable linux-x64 --fact commercial_release=true --fact paid_release=true --candidate-id "$CANDIDATE_ID" --destination-revision-id "$DESTINATION_REVISION_ID" --authorization-epoch "$AUTHORIZATION_EPOCH"
```

Set `REVIEW_KEY` from the result. Collect the producer evidence, then inspect the review for missing or failed criteria.

```bash
deployment-manager readiness-reviews get "$REVIEW_KEY" --json
```

Only the independent reviewer who has decided to approve this exact release should run the next command. The actor label must identify that reviewer. The server verifies the session independently.

```bash
deployment-manager readiness-reviews approve "$REVIEW_KEY" web-console "$PROFILE_ID" "$COMMIT" "$ARTIFACT_DIGEST" stable "$ACTOR" linux-x64 --candidate-id "$CANDIDATE_ID" --destination-revision-id "$DESTINATION_REVISION_ID" --authorization-epoch "$AUTHORIZATION_EPOCH"
```

Each required criterion must pass or carry a waiver permitted by policy. A missing owner producer stays visible as missing proof; never
waive a criterion only to make the gate pass. See the
[evidence contract](../guides/evidence-contract.md) and the
[qualification gap register](../internal/QUALIFICATION-GAP-REGISTER.md) for which
owners still need live provisioning.

## 6. Open the shop

Use `deployment-manager shops list web-console` to inspect the listing, seller
papers, available actions and latest receipt. Finish the isolated shopper walk
on the exact signed file. A missing walk, an unresolved step or a new digest
keeps the public gate closed. Use a hidden test app for rehearsal.

A verified operator holds **Open** for one app, website, version and platform.
For an authenticated operator using the CLI, the equivalent request is
`deployment-manager shops call website open request.json`. The request binds the
actual app profile, reviewed candidate, file hash and customer-facing version.

```json
{
  "app": "web-console",
  "profile": "<profile-id>",
  "channel": "stable",
  "platform": "linux",
  "key": "<unique-call-key>",
  "approval_id": "<approved-review-key>",
  "version": "<semver>",
  "digest": "sha256:<signed-installer-hash>",
  "note": "<release notes for customers>"
}
```

The release owner snapshots the approved inputs and queues the work.
Scenario to Desktop checks the candidate against the bytes it stages through
the named remote profile. Nashira checks provenance, target coverage, the
operator decision, papers and walk before advancing the website revision.
The site must return the same artifact set, release, candidate, review, epoch
and predecessor. An accepted request returns `waiting`.

Keep the same key and request body when retrieving a lost answer. A key cannot
be reused for a different request. When the result is `not_sure`, check the
destination before issuing another change. See [shop operations](../guides/shops.md).

## 7. Verify and inspect

```bash
deployment-manager releases get "$RELEASE_ID"
deployment-manager releases verify "$RELEASE_ID" --deep
deployment-manager releases dossier "$RELEASE_ID"
deployment-manager releases health "$RELEASE_ID"
```

Use **Check the public copy** to request the stable download without customer
credentials and independently hash the returned file. A sign-in requirement
needs separate paid-customer evidence. A private build or owner receipt alone
cannot set the street to open.

The release reaches `published` only when every requested target matches the
expected version and SHA-512 on the channel. A mismatch records
`verify_failed`; an uncertain owner effect records `ambiguous` and requires
reconciliation.

## What LPBS stores

- `download_artifacts`: one immutable row per uploaded artifact with `platform`
  (operating system), `release_version`, `release_id`, `git_commit_hash`, and
  `sha512`, plus `metadata.architecture` and `metadata.target_id`.
- `download_assets`: the customer-facing asset per `(bundle, app, platform,
  variant)` where `variant` is the channel.
- `download_channel_heads` and `download_channel_revisions`: the mutable head
  and the immutable, predecessor-bound history.

## Recovery

Use the identities from the release dossier. Preview a halt before requesting a recovery decision.

```bash
deployment-manager releases recover "$RELEASE_ID" --review-key "$REVIEW_KEY" --candidate-id "$CANDIDATE_ID" --destination-revision-id "$DESTINATION_REVISION_ID" --action halt --dry-run --json
```

The other website actions are `withdraw`, `rollback` and `forward_repair`. Select one action per preview.

Rollback and forward repair require explicit data compatibility and an exact
predecessor revision. A halt is a durable offer gate; it does not mutate
installed clients or delete revisions.

## Still requires external execution

The following are not satisfied by local tests and must be earned against real
authority or fixtures before the first commercial release can be certified:

- hosted staging publication and an installed-client update/relaunch receipt;
- Windows and macOS installer signing (or an explicit Linux-only first release);
- an independent reviewer for the final dossier.

See the [qualification gap register](../internal/QUALIFICATION-GAP-REGISTER.md)
for the exact receipts.
