# How Nashira makes a release decision

A shop on the Street represents a destination for an app. Its current state comes from the [shops domain](DOMAINS.md) and destination observations. A successful upload or an approved release alone leaves the public state unconfirmed. After a lost reply, reconcile the existing operation before attempting another effect.

## From a draft to a customer

1. A profile selects an app. The listing service versions its public copy, pictures and overrides. Office holds private seller answers, permission preferences and upcoming deadlines.
2. A release binds the reviewed build to a destination. The readiness service collects attributable evidence and checks it against the policy for that review.
3. The human decision covers a specific release, audience and destination revision. A website trial reserves the staged file for the first ten. The hosted distributor enforces admission and records outcomes. A repair returns to the same participants.
4. Public observation and independent customer evidence answer different questions. The shopper verifies the path through installation and update. Money and People project business events separately from test transactions. Neither an empty inbox nor a paid order proves the installed build works.

The shopper records each attempt before it acquires a device. The newest attempt for an app, shop, platform, version and file digest supersedes every earlier result, even during a retry. The reader checks the attempt ID and candidate identity. For a pass it also checks the evidence format, plan, device disposal, downloaded bytes, six sequential steps, linked redacted captures and test payment decisions. A damaged pass stays in storage for diagnosis and reads as unavailable. The opening gate uses this same reader. These consistency checks depend on a trusted device provider.

## Work in progress

The app directory projects display metadata and declared destinations. The profiles service assigns a stable ID to each setup. The isolated `web-console/staging` identity is also the one checked by compute policy. A name can label several profiles, so the browser carries the selected ID and scenario through navigation. A conflicting identity stops the flow.

The [activity query](../../api/releases/activity.go) reads releases, operations and reviews directly. An uncertain effect survives a newer successful release. Review history filters by scenario and profile before pagination. Reading one review adds current policy, waiver and human evidence to the recorded observations. The decision path revalidates the evidence. A follow-up goal, when assigned, must be closed.

[Store reports](../../api/internal/storepackage/submissions.go) preserve what a person saw on an external dashboard. Their reminders do not grant publication rights. Only an owner receipt or a separately attributed device observation can answer what was actually published or installed.

## Release identity

Release identity is owned by `api/releases` and has four separate immutable
boundaries: `Candidate` identifies source, build inputs, policy, final signed
bytes, and its non-secret operational capability declaration;
`DestinationRevision` identifies non-secret publication
coordinates; `ReviewBinding` identifies the exact evidence and authorization
covered by approval; and `Operation` records server-owned execution standing.
The canonical Go types serialize through the generated contracts in
`packages/proto/schemas/deployment-manager/v1/releases/contracts.proto`.
Target architecture is retained from `api-core/targetmodel`; installer format
is an artifact dimension and is never inferred from platform alone.

The reviewer read authority is the release dossier. `GET
/api/v1/releases/{release_id}/dossier`, the typed `ReleasesService.Dossier`
RPC, and `deployment-manager releases dossier` all project the same durable
release, receipt-backed health, immutable identities, and explicit
`missing_proof` list. A missing candidate, destination, review, receipt, or
owner observation remains visible as an unresolved proof item; no transport
adapter can turn it into a successful release decision. Health, reconciliation,
and recovery are projections and owner-routed operations of this release
authority, not independent state stores.

## Authority at each boundary

API Core attaches the verified principal. Street routes require read access. An anonymous caller receives HTTP 401 and a signed-in caller without access receives 403. Request fields such as `reviewer` and `released_by` supply no authority.

| Operation | Authority and additional checks |
|---|---|
| Ordinary delegated edits | The write operation must cover the target. An undelegated local agent writes by default; a delegated agent keeps its grant's limits. Office preferences can narrow this grant. |
| Listing edit | An independent human with write capability edits directly. A local agent or delegated edit must pass every applicable picture and words rule; a **price draft is always allowed**, because the live offer is set only by the operator's release decision. Only a human can change answers or papers. |
| Office change | An independent human with write capability applies directly. Any other admitted writer **proposes**: the change lands only when an operator approves it, an operator cannot be bypassed by the proposer, and a proposal overtaken by a later change is refused rather than applied. |
| Release decision and publication | Require an independent human with write capability. A preference cannot grant this authority. |
| Recovery | Recheck the release identity, destination owner and destructive capability where required. |
| Evidence submission | Verify the producer identity and its binding to the ramp or evidence source. |

[Listing permissions](../../api/internal/listing/permissions.go) compare the proposed change with the stored revision. The final write uses that revision as a condition. A concurrent edit causes a conflict even if permission was granted in the meantime.

## Evidence flow

```mermaid
flowchart LR
  producer["Ramp producer"] -->|TargetVerdict + EvidenceRef| ingest["EvidenceService"]
  bridge["vrooli-bridge"] -->|host/physical verdict| ingest
  ingest --> gate["Release gate"]
  approval["Human approval"] --> gate
  gate --> decision["allow / refuse with named reason"]
  producer -->|producer-owned recording and screenshots| artifact["Producer artifact route"]
  decision --> release["Release record"]
```

For desktop target verdicts, Scenario to Desktop retains the recordings and screenshots under its capture root. The evidence service records references and checksums. This is separate from the listing artwork and isolated shopper captures managed by Nashira.

```mermaid
sequenceDiagram
  participant P as Ramp producer
  participant C as Capture store
  participant E as EvidenceService
  participant G as Release gate
  P->>C: run journey and persist recording/screenshots
  C-->>P: artifact IDs, checksums, ordered steps
  P->>E: ReportTargetVerdict(commit, target, refs, disposition)
  E-->>G: reference-backed verdict
  G->>G: match every required target and approval
  G-->>P: allow or refuse with named reason
```

## Android validation transport

Each matrix start or status lookup resolves the Scenario to Android API port once. The HTTP client uses the reserved name `scenario-to-android.invalid` as its logical authority. Its private transport accepts only that authority on HTTP port 80 and connects directly to the discovered IPv4 loopback port. It never resolves the name through DNS or an environment proxy. A redirect ends the operation. The client closes idle connections when the operation ends so a later lookup cannot inherit a connection to an earlier instance. The producer still authenticates the scoped service token.
