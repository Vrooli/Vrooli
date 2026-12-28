# Limited Linux updates

A trial leaves the stable download and ordinary update feed on the current
channel revision. Only opted-in Linux installations can see the candidate.
The server reserves one of ten slots on the first eligible manifest request.
A repeated check keeps its slot. An admission means an offer, while an opening
means the installed app reported a successful launch. Reinstalling without
the original profile counts as another installation.

## Release owner

Read `GET /api/v1/admin/download-channels/trial` with `app_key`,
`platform=linux` and `variant_key=default`. The deployment principal can read
aggregate counts. The release owner uses POST on the same path through the
authenticated remote profile. A trial changes what a customer can receive,
so obtain the release decision before starting or repairing it.

Optionally append `&candidate_version=1.2.3` to the GET request. The
summary then includes `candidate` with `version`, `eligible` and `reason`.
A blocked version returns HTTP 200 with its explanation inside `candidate`,
preserving the trial's own reason and counts. An eligible version has an
empty reason. Omit the parameter to omit the object.

The stable channel must be running with no trial or a stopped trial. The
production X.Y.Z version must exceed stable and any current stopped trial.
Retired versions stay blocked after rollback. This check reserves nothing.
POST still verifies the current revision, trial identity, artifact and
data compatibility.

The read returns `stable_version` from the same locked channel as the
trial revision. For a stopped trial, `stop_cause` records the first event
(`owner`, `launch_failed` or `launch_timeout`). Late reports can change
the counts. They cannot replace that cause or its explanation. A repair
starts a new observation. For older records without a cause, display the
reason without inferring who stopped the trial.

| Action | Required evidence |
| --- | --- |
| start | Current channel revision, expected trial artifact ID 0, approved staged release |
| stop | Current revision and exact active trial artifact ID |
| repair | Current revision, exact stopped trial artifact ID and a newer compatible release |

All writes carry `action`, `app_key`, `platform`, `variant_key`,
`expected_revision` and `expected_trial_artifact_id`. Start and repair also
carry `data_compatibility=compatible`, `version` (production X.Y.Z),
`release_id`, `sha512` and optional `release_notes`. LPBS resolves exactly one
artifact in the active bundle and verifies `artifact_id` when supplied.
The staged identity, checksums and version must match. Both the existing
asset policy and any stricter staged entitlement apply to the download.

States are `none`, `testing`, `stopped` and `ready`. Responses include
`revision`, `artifact_id`, `version`, `limit`, `admitted`, `opened`, `failed`
and `reason`. A ready group still needs a separate authorized promotion.
A promotion advances the channel revision. When the Linux file stays
the same, the trial follows it to the new revision with its members,
startup deadlines and stop reason intact. Read the new revision before
making the next decision.

A repair replaces the stopped offer and excludes its version from
future trials and promotions. An independently approved newer public
build can also end an unfinished trial. The website then deletes the
group and retains the excluded version in `download_retired_trials`,
scoped to the bundle, app, variant and platform. Even after a rollback,
that version cannot be retried under a different artifact ID. A successful
trial promoted to stable closes the group without excluding the release.

On upgrade, startup recovers an explicit stop from a retained older trial
record when its version differs from the public file. This does not reopen
the old group. Earlier records already overwritten before the upgrade
cannot be reconstructed.

## Desktop check and startup

The stable Linux feed recognizes an app-local random token in
`X-Vrooli-Trial` and the running version in `X-Vrooli-Version`. LPBS stores
only a digest of the token in the bounded membership map. Public manifests
are private to the request and cannot be cached. A candidate includes
`vrooli.trialId` and an installer path bound to that ID and filename.
The download must repeat the token. Neither the filename nor the token
alone grants paid access.

The app posts `artifact_id` and an event to
`/api/v1/updates/{app_key}/stable/trial` with the same token. The first
`applying` starts a ten-minute deadline. Rechecking before replacement
cannot extend it. An explicit `failed` stops offers immediately. A missed
deadline stops offers on the next read or operation, before another
candidate can be served. A retry of `opened` counts once. Signals are
client-reported and cannot attest to the health of a whole release.

Repair reuses the original group even when a crash occurred before the
tenth admission. Existing copies take a higher version so their normal
downgrade protections remain in effect. Never claim data compatibility
without testing the profile format in both versions.

## Local verification

From the API directory run `go test . -run TestTrial -v` with the desktop
template development dependencies installed. The PostgreSQL test races
twenty callers and exercises promotion. The consumer test serves the actual
YAML and verified bytes on loopback. The Linux supervisor starts a fixture
that exits with status 17, reopens the verified predecessor and reports
failure from that process. The same installation receives a higher repair
and retains its document. The HTTP test uses small executable fixtures.
The [desktop guide](../../../scenario-to-desktop/docs/guides/AUTO_UPDATES.md)
describes the installed app behavior. For the packaged check, run the
[Device Control guest](../../../device-control/verification/shopper/README.md#packaged-linux-trial).
It compiles the guest-only test with the `trialguest` tag. The same handler
and state assertions run against three Electron AppImages on a fresh Linux
filesystem. The test offers a repair only after the restored app sees the
stable manifest and the database records the stopped trial.
