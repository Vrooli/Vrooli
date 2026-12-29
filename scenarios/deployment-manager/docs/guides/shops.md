# Shop operations

Nashira shows a shop from its description in
[`delivery-ramp-go/shops`](../../../../packages/delivery-ramp-go/shops).
Descriptions include accepted platforms, drawing, questions, limits, seller
papers, fee source and last check. A rule older than 30 days needs checking.
A catalog entry without an adapter can show its requirements. It cannot open.

## Website and downloads

On **All apps**, the first storefront shows the public website. Choose
**Landing page** to focus on that site or **View site** to inspect its
health and release history. **Live** means the homepage responded. A
waitlist can be live. Sign-in, payments and installing an app each need
their own evidence. If the probe fails, **Check website** leaves
availability unresolved.

Select an app to see **Downloads** at the same address. That door opens
the app’s distribution record. The website can be live before any app
has a public installer. **Prepare** opens release planning for that app.
A new workspace can suggest **Web Console** from the local catalog before
any deployment exists. This preview shows **No saved release**. Choosing
it leaves the list of profiles unchanged.

## Checking an open shop

Select one app on the Street. **No walk** means the shopper has no recorded
attempt for the current file at that shop. If every open shop has that gap,
the headline calls it out. The shop stays open. Select its door to inspect
the release and the available checks.

The app-specific shops response includes `walk_history` on open shops.
The shopper checks the exact app, destination, platform, version and SHA-256
digest. A different file requires another attempt even at the same version.
`untried` means there is no matching record. `unknown` means identity or
history was unavailable. `attempted` includes unfinished and failed walks.
Consult the actual shopper report for the outcome. History never authorizes
opening a shop or expanding a rollout.

## Finding an app

With multiple apps, open a store from **All apps** to see the apps
already open there first, followed by the remaining apps and their status. With more than five apps,
search by display name or scenario ID. In **Queue**, use the same search to filter
the app list and expand **All destinations** to compare shop statuses.
Select a cell to open the exact app and destination.
Apps sharing a name show their scenario IDs so you can choose the right one.

**Setup** points to unfinished account requirements. Select the storefront
to prepare that store. The **Opening days** row still opens the full shop
checklist. A direct Mac download can be open while the Mac App Store
submission is in review. **Review** opens the store decision for its saved
deployment profile.

The Street requests `fallback=initials` for display icons. A colored
monogram fills in for a missing or solid-color template PNG. For store
artwork, request the assigned PNG without a fallback.

## Reviewing Office activity

Open **Office → Diary** to see the latest 100 actions, confirmations
and shopper checks grouped by local calendar day. Choose an app entry
to open its shop. A historical outcome describes the check at that time.
The shop page shows the current evidence. A trial stop only stops the
limited group. A public pause applies to the public download.

**Agents** controls which preparation steps can run alone. Opening a
shop still needs a human decision. **Alerts** sets the timing of in-app
reminders. A weekly reminder can still appear after 100 newer diary
entries. These settings do not deliver background phone notifications.
Unanswered refund requests and store refusals follow their own schedules. The [People summary](money-people.md#service-calls) keeps them visible until someone confirms a reply. Each reminder uses the app name and count. Read the message and edit its draft in People. The [shop page](money-people.md#a-store-refused-a-submission) also shows outstanding refusals for that app and shop.


The Office API returns separate `diary` and `reminders` arrays. Read
`source`, `app`, `shop`, `profile`, `version`, `audience`, `action` and
`outcome` where present. Use `event` as display text. The server groups
matching alert events over seven days before the device applies the
chosen schedule. Office entries made by the signed-in operator have
`mine` set to true.

## What counts as open

The Street counts a destination once if any selected app has an **Open** observation there. **Listed** means the public listing was observed but installation remains unverified. **Partly open** means a limited rollout. Neither contributes to the open total. Uploading or sending a version for review cannot establish any of these three states.

Older Chrome and Vrooli receipts used `partly_open` for listing visibility. The current shop view shows these as `listed` and preserves the original receipt in history.

## Choose where to start

On the Street, choose **Add an app** and then **All apps and deployments**.
Find your app, choose **Choose shops** and select the shops to prepare. Yellow cards are selected. Select the paper count to see
which documents are missing, pending or expired, which shops need each
one, and which prerequisite comes first. The count excludes papers already
in good standing. Office still flags approaching renewals.

The time estimate counts a shared account or paper once. The same
listing question on two different apps counts twice. Starting **Do your
part** from one app limits preparation to that app. The Office calendar
uses the saved plan and opens the blocking paper for the selected shop.

**Save opening plan** creates the profile. Select the app and choose
**Edit opening plan** to change it later. The profile stores shop IDs in
`settings.opening_shops`. Profiles without a plan include every shop.
The calendar and preparation list keep shops with existing activity in
view even after you deselect them. Every shop stays accessible on the
Street. Saving a plan never publishes, withdraws or starts a build.
If another editor saves first, reload the saved plan and review their changes
before saving again. See the [version check](../api/profiles.md#edit-an-opening-plan).

## Choose a seller and read opening dates

Select an app and choose **Choose** under **Who’s selling** on the Street.
Compare the company and individual plans. Enter the seller name and any
contact details you intend to make public. **Save seller** applies to all
apps and returns you to the Street. Office keeps these details locally.
It cannot create or transfer a provider account.

**Opening days** shows each shop’s longest chain of work and waiting.
Independent tasks can overlap. The bars share a time scale, and the
calendar names the largest wait when one shop takes longest. Selecting
a row on the Street opens the shop. An estimated date never authorizes
publication. Office and the calendar use the same
[planning assumptions](../../api/internal/office/planning.json).

For a personal Google Play account, enter its creation date if known.
Leaving it blank includes the closed test in the estimate. Changing the
account type or creation date can invalidate tracking across apps. If
there is saved progress, review the number of affected apps and confirm
the reset before saving. The API checks the Office revision and requires
`confirm_play_reset` for that change. The diary records the reset.
Updating contact details alone preserves test progress.

Choose **Google Play** in **Opening days** and follow **Closed test** to
report participation. Enter the number of testers who have stayed opted
in continuously and the date that group started. Check the saved count
and earliest finish against Play Console. If the count drops below the
minimum, save it immediately. The next group starts a new clock.
On the last day the calendar still shows one day remaining. Once that
day ends, use the [production access confirmation](../api/office.md#track-a-play-test)
only after the decision appears in Play Console.

## Inspect a shop

```bash
deployment-manager shops list
deployment-manager shops list my-app
```

The API equivalents are `GET /api/v1/shops` and
`GET /api/v1/shops?app=my-app&profile=profile-id&platform=linux&channel=stable`.
The first response also includes available apps. Select a profile when the
scenario has several. Each shop exposes its state, missing parts and relevant
actions. Saving a [listing](listing.md) leaves the public catalog untouched.

### Follow the opening checklist

Choose an unopened shop and select **See the opening checklist**. A shop
already being built opens this view directly. Selecting a pin opens the
corresponding list and moves focus to it. **Your part** takes you to
the first task that needs a person. Its minutes cover the outstanding
human tasks for this shop.

| Pin | What to check |
| --- | --- |
| Sign | Name, short line and brand |
| Window | Pictures, description and search words |
| Door | Build, adapter, installation and closed testing |
| Till | Bank details and payout setup |
| Forms | Category, reviewer questions and seller paperwork |
| Letterbox | Help and privacy pages |

**Review listing** opens the relevant editor. For example, Letterbox
opens Answers. **Open Office** takes you to seller paperwork. Changing
a draft only affects the local checks. A check mark means the listed
checks for that area passed. A clock with no checks listed means there
is no evidence to assess. Neither establishes a public installation.

The shop read above exposes outstanding work in `parts`. A listing
issue includes `field` or `question_id`. When the server assessed a
draft, `completed_fields` contains each passing requirement once and
uses `question:<id>` for answered store questions. An empty list means
no fields passed. An absent list means no draft was assessed. The
counts can differ from the number of fields because one field may
need corrections in several languages.

## Make a request

Use `POST /api/v1/shops/{shop}/{action}` or
`deployment-manager shops call <shop> <action> request.json`. A minimal
readiness check uses the following request.

```json
{"app":"my-app","platform":"linux","key":"review-my-app-1"}
```

Use a fresh key per distinct request. Repeating the same request returns the
recorded receipt. A different request with an existing key returns a conflict.
Receipts stay in the routed Deployment Manager database. An uncertain public
effect blocks another change until an observation checks the same file.

| Website action | What it does |
| --- | --- |
| check | Compare the current listing and papers with the destination rules. |
| pack | Start private desktop preparation and return the pipeline ID. |
| put | Stage an approved file privately for a matching review, profile and destination. |
| submit | Report whether the site needs an external review. |
| status | Read the named website revision and its offer controls. |
| open | Queue a governed release or resume an unchanged previously approved head. |
| halt | Pause offers for the exact release. |
| withdraw | Close new downloads while preserving eligible existing customers. |
| restore | Request a compatible predecessor after checking its revision. |
| observe | Check the anonymous public download and hash the returned bytes. |
| report | Identify the counts that are unavailable for this destination. |

For website releases, a passing shopper check identifies the file.
Before showing **Ready**, the server verifies the approved review against
the stored candidate, source revision, artifact manifest, platform and
configured website destination. Notes and publishing use those same checks.
If the website has changed, review the destination again before sending.

A closed or paused version can reopen only when the published release
matches its promoted review, authorization epoch and website artifact.
The website must still report that same artifact when you confirm.
A publishing or unverified release can still have a recovery record.

For website changes follow the [commercial release runbook](../workflows/commercial-release.md).
Use the approved review key for opening. For recovery, supply the published
release ID in `approval_id`, its profile, version, channel, platform and
digest, and an explicit confirmation in `note`. Restore also requires the exact
`predecessor` revision and evidence that `compatibility` is `compatible`.
A missing or mismatched owner receipt leaves the outcome uncertain.

## Investigate a shopper warning

Open the affected shop and choose **See what happened**. On a phone, the
six steps scroll to the one that failed. The card quotes the words observed
by the guest. Select the card to compare the expected result with what
appeared on screen and check which device ran the step.

Expand **File and captures** to compare the build fingerprint with the
download measured inside the guest. The capture references identify redacted
evidence held by Device Control. **Opens it** can also show original app
frames retained by a listing refresh. The viewer starts on the last picture.
Use **Previous picture** and **Next picture** or the left and right arrow keys
while a picture control has focus. Select **Actual size** to inspect details.
Focus the enlarged image to pan with the arrow keys. **Fit picture** returns
to the full image.

The walk API returns references by default. Add `include=pictures` to the
existing walk query to include verified app frames. The server checks the
app, walk identity, start time, version, downloaded file and frame checksums.
A changed listing image cannot replace the original. Missing frames leave
the recorded words visible. Payment and cancellation frames stay private.
Open **Finds it** or **Pays** to inspect the
observed price and trial terms when available. Later steps can remain
untried when the shopper turns back. Fix the reported issue before arranging
a fresh walk. Checking a public listing does not start a device.

Choose **Fix this** on an eligible failure to [prepare a task](../api/shopper.md#preparing-a-repair). The task stays queued in Agent Manager. Check its ID before starting work. A repair requires a fresh walk to verify the outcome.

## Interpret the result

A shop can be ready only when the exact file has a passing walk and approved
review, and the listing and seller requirements are satisfied. Only observation
can mark an anonymous public download open. The check requires HTTPS and a
public network address for the site and the file. The website must report the
right app, platform and version, and the downloaded SHA-256 must match.
A sign-in request leaves paid access unverified. A generic web-server 404 is
insufficient evidence of withdrawal. A recognized catalog response is needed.

The website shopper compares the public page and the isolated test checkout.
Both must show the same USD monthly amount, trial length and price audience
as the current listing. A price, trial or audience change requires matching
evidence before opening or reopening, even if the download is unchanged.
The seller’s tax estimate does not affect this check. Older walks without
both observations remain in history and cannot authorize a release.
The release worker checks the terms, seller papers, listing requirements and
applicable tests again before acting on the decision.

A failed or missing check never counts as proof. Do not retry publication
with a fresh key to resolve ambiguity. Inspect the existing operation, the
website head and the public copy first. Keep public tests on a hidden app
unless the operator has authorized a live change for that app and version.

## First ten

In **Versions**, edit the customer notes and choose **Preview update**.
Each nonempty line becomes one item in the preview. Check the version,
destination and audience. Expand **Check the file** to compare the exact
digest with the reviewed build. **Edit notes** returns to the draft.
Previewing sends no release request. A repair keeps the original group
if installations were already admitted.

Check a proposed version without uploading it.

```bash
deployment-manager shops trial linux my-app profile-id 1.5.0
```

The equivalent request is
`GET /api/v1/shops/linux/trial?app=my-app&profile=profile-id&candidate_version=1.5.0`.
The website reports `candidate.version`, `candidate.eligible` and
`candidate.reason` alongside the current trial. Its production version
format is X.Y.Z. A repair must advance past the stable and stopped
versions. A retired number cannot be reused. Omit the final argument
to inspect the trial alone.

If the website cannot confirm the proposed version, limited delivery
stays disabled. The operator must select a public rollout explicitly.
The shop checks the website before showing **Open**, again when you choose
it, and once more in the publication worker. A saved pass can still describe
an earlier website version. If the website changed after approval, refresh
the release review. If the shopper started from a different version, repeat
the walk from the current one. A connection failure leaves the shop closed
to new updates. A paused release uses the existing resume checks.

Before either a limited or wider update, the worker reads the
[website channel head](../../../landing-page-business-suite/docs/contracts/download-channel-head.md).
The approved revision must still be active. For each platform the current
artifact must have an ID and a version. That version must match the starting
version in the shopper walk that verified the file and current offer.
A version from another platform or an earlier walk cannot fill a gap.
If the version changes, check the new update path and renew the decision.
If the owner omits versions, update the website service before retrying.
An empty channel cannot demonstrate an update from a public predecessor.

Before starting a limited release, Deployment Manager checks the channel
revision and the stopped artifact again with the website. The owner
still verifies the actual uploaded artifact and compatibility at delivery.

An operator can select `audience: "first_ten"` on a compatible Linux
candidate for the stable website. Supply the current nonzero channel revision
as `predecessor` and `compatibility: "compatible"` only when the data format
has been verified. A repair or stop also names the existing `trial_artifact`.
A trial decision authorizes only that trial. Opening to everyone requires its
own decision.

Read `GET /api/v1/shops/website/trial?app=my-app&profile=profile-id` to check
the owner's counts and outcome. The response can settle an interrupted trial
when the app, profile, predecessor, version and staged artifact match.

If the release and its worker both failed before the worker attached a
file to the trial, correct the failure and try again with a fresh decision.
The original receipt will show the refusal. If the worker attached a file
and the website reply was lost, refresh Versions to check the website
before trying again. An uncertain result keeps that trial reserved.

The shop heading identifies the file under inspection. It can be a private
replacement. After a stop, **Your website** and **Linux** show the stable
version the website reports for that profile, when available. This tells
you which release the website selected. It cannot tell you whether a
particular installation restarted successfully. Use **Review versions**
to check the group and review the replacement before sending it.

In Versions, **Offered** counts installations admitted to the trial and
**Opened** counts confirmed launches. The difference is pending, including
offers that have not been installed. **Review** becomes ready when the
website confirms the trial passed. **Everyone** stays on hold until you
approve wider delivery of that same release. The stable version appears
under **So far** even when local deployment history is empty.

After a trial upload is recorded, the Street checks the website for that
app and profile. **See why** opens Versions for the same profile. A launch
failure or startup timeout can stop a trial automatically. An owner stop
keeps its original explanation even if a later report adds a failure.
The numbers count installations. A timeout means startup was never
confirmed. If the website cannot be reached, check the connection before
making another release decision.

Refreshing the same public Linux file preserves the first group and its
stop decision. Reload Versions before approving a repair against the new
website revision. Use a higher version for the repair. The website rejects
a retired failed version even after a rollback.

Once an installation starts applying the update, a newer file cannot skip
the group. After a stop, offer the repair to that group first. Wait for
every member to open it, then choose **Send to everyone** in Versions.
The website checks the version and SHA-512 digest again when publishing.
A new upload of identical bytes can carry a fresh release approval.
Rebuilding a different file with the same version cannot reuse the result.
A newer approved release can replace an untouched initial offer only while
no installation has begun applying it and nobody has stopped the trial.

On a Linux desktop that supports [supervised updates](../../../scenario-to-desktop/docs/guides/AUTO_UPDATES.md), a trial executable that exits before startup completes automatically returns to the verified predecessor. A failed launch stops further offers once reported. Power loss can delay reporting until the next start. The server checks the launch deadline before serving another candidate. Repair uses a higher compatible version for the original group.

## Set up distribution

Choose **Store setup** for the app. Select Google Play, App Store, Microsoft Store, Mac App Store or Linux. Each row opens the manual steps. **Resolve together** passes the outstanding tasks to the permissions screen. Opening that screen grants no authority.

- **Developer account** links to enrollment. Record its status and expiration in Office from here. For personal Play accounts, record the closed test and check production access. Linux uses a download website.
- **Signing key** records the public certificate fingerprint for the selected app, profile and store. Use the certificate’s SHA-256 fingerprint. Never paste the key or an access token. Confirm the actual build’s signature with the signing provider. Recording a fingerprint alone cannot sign a package.
- For **Linux**, the signer comes directly from Scenario to Desktop. With no signing configuration, confirm a public name and email to enable a managed GPG key across this app’s profiles. The desktop service creates or reuses the default identity and keeps its secrets in Credential Authority. This screen cannot rotate an existing key. If setup is interrupted, refresh signing before trying again.
- **Business details** updates the shared seller profile and any applicable business or payment records. **Store listing** shows missing fields and opens the saved listing.
- **Prepare build** opens the app’s release plan. The checklist counts local setup steps. It cannot establish store acceptance or public availability.

### Export a signed iPhone app

Private iOS builds prepare an Xcode project. To request a signed package, choose **App Store → Export IPA** in Store setup. This operation never uploads, submits or publishes.

1. Record the seller, current Apple membership and distribution certificate SHA-256. Keep the actual signing credentials on the Mac.
2. Run Deployment Manager and Scenario to iOS on the same provisioned Mac. They need shared access to the app’s compiled files and the owner’s temporary export directory. Check the [iOS builder prerequisites](../../../scenario-to-ios/docs/reference/store-preparation.md). The builder must report program enrollment, verified identity, a Mac host and a signing reference as ready. A connected simulator or an Office record alone cannot satisfy these checks. The current default iOS service probes the host only. Until its owner supplies trusted Apple readiness evidence, export stays blocked.
3. Place an opaque 1024 × 1024 `mobile-icon.png` of at most 10 MiB beside `ui/dist/index.html`. Include only public assets, with no symbolic links. Enter the display name, ten-character Apple team ID, registered bundle ID, numeric version and positive build number.
4. Choose **Review export** and verify the identity, source and icon hashes. The same signed-in human has ten minutes to confirm **Sign and export IPA**. This approval works once. Changes to the source or signing selection require a new review. Xcode uses automatic signing for the chosen team. A mismatched certificate fails verification after export.
5. Deployment Manager checks the returned digest, file location, embedded web assets, code signature, certificate, team and bundle metadata. **IPA verified** includes the local path and SHA-256. Choose **Review submission** to carry that version and digest into the manual status form. Apple acceptance and on-device testing remain separate.
6. After an interruption or missing receipt, check the signing Mac before starting a new review. A previous attempt may have produced an archive even when Deployment Manager could not verify it.

## Track a store review

Choose **Review submission** or expand **Already submitted?** to record an existing submission. Open the provider dashboard to submit a signed build or check a decision. Only a signed-in person with write permission can record the result. Linux downloads use the website release workflow.

1. Check the opening checklist, listing, account and any closed test still in progress. For Windows import the MSIX package report. For iOS, Android or the Mac App Store use the version and SHA-256 from the exact build receipt.
2. Choose **Record store status**. Enter the current dashboard status. Use **Preparing** until there is a submission. After that include the submission ID or build number. Leave out credentials, private links and correspondence.
3. Set an optional follow-up date. The Street shows an in-app reminder on that date in the device’s local time. **Update status** records a new observation of the same file. Check the store yourself. Nashira does not poll these dashboards or send external notifications.
4. For **Changes requested**, choose the issue category. Read the reviewer’s response in the store. A [reviewer message in People](money-people.md#a-store-refused-a-submission) has its own reply and sign-in checks. Select **Track another build** for a different file. On Windows import its package report first.
5. Approval, a release request and a reported release are separate milestones. Make release decisions in the store with the appropriate authorization. Record only observed milestones. Each shop tracks one build at a time for this app and profile. Changing builds replaces the Street reminder. **Store history** keeps every entry. Use **Update this build** to resume an earlier submission.
6. After a reported release, choose **Review device checks**. Compare the digest and channel before creating a [check link](device-receipts.md). Counts cover public-store reports for the exact app, profile, shop, version and SHA-256. TestFlight and closed tests are excluded. Installed requires successful installation, launch and entitled access. Windows and macOS also require all five desktop checks. A successful update includes saved work. Any failure stays visible even when other reports succeed. One person may submit multiple reports.

For Windows, a previously used PC can demonstrate an update. A clean installation still needs a fresh PC. Only the latest MSIX for the reported version can receive new check links. If a rebuild changes the file, confirm the exact version in Partner Center. Earlier reports stay available.

Manual updates never change release eligibility, public shop status or the shopper verdict. Recording a dashboard status cannot publish, withdraw or reply to a reviewer. Chrome has its own [connected review flow](#sending-a-chrome-extension-for-review). Direct Mac downloads use Developer ID and a ZIP package report. Mac App Store submissions use a separate dashboard history (`mas`) and device channel (`mac_app_store`).

### Store updates from the CLI

```sh
deployment-manager shops submissions my-app my-profile play
deployment-manager shops record-submission update.json
deployment-manager shops list my-app my-profile
```

Use zero for the first `expected_revision` and the latest revision from the first command thereafter. Stale updates return a conflict. After an interrupted save read the history before trying again. Here is an example `update.json` for an already submitted test fixture.

```json
{
  "app": "my-app",
  "profile": "my-profile",
  "shop": "play",
  "expected_revision": 0,
  "version": "1.2.3",
  "digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "reference": "build-23",
  "stage": "in_review",
  "follow_up": "2027-01-04"
}
```

The [HTTP inventory](../api/shops.openapi.json) lists stages, reason codes and endpoints. The profile-specific shops response includes `store_review.latest` and, after a reported release, `store_review.checks`. An absent checks summary on a reported release means the checks could not be read. If `store_review.unavailable` is true, reload before editing. An empty history alone gives no evidence of approval or publication.

## Chrome and the Vrooli app library

Save public release coordinates under the deployment profile’s settings. Choose the profile explicitly if an app has several. Both destinations use the stable channel. The values below show the field names. Replace every placeholder with an owner receipt.

```json
{
  "shops": {
    "chrome": {
      "build_id": "<scenario-to-extension build>",
      "publisher_id": "<Chrome publisher>",
      "item_id": "<extension ID>",
      "version": "1.0.0",
      "sha256": "<ZIP SHA-256>"
    },
    "vrooli": {
      "target": "<saved desktop target>",
      "stage_dir": "<packaged app directory>",
      "site": "https://example.org",
      "version": "1.0.0",
      "sha256": "<package SHA-256>",
      "app_plan": "<reviewed PlanApp digest>",
      "list_plan": "<reviewed PlanAppList digest>"
    }
  }
}
```

Use the shop’s platform, profile, version, digest and approval_id from a fresh GET. A change of item, account, site or plan invalidates a stale request. A verified person confirms uploads, submissions, public changes and recovery. Use a new key per decision and replay the same key after a lost response.

### Sending a Chrome extension for review

1. Open **Chrome** from the app’s Street. After the private ZIP upload,
   check the version and finish any remaining listing or seller tasks.
   A validated local archive alone does not establish store approval.
2. **Hold to send for review** submits this version for staged review.
   The review state survives a reload. **Check the public copy** reads
   Chrome’s current status and checks a published listing when available.
3. After approval, compare the staged version with the version you intend
   to publish. **Hold to open** requests publication. A matching submission
   receipt must identify the profile, destination, version and archive hash.
   A remote version number alone cannot enable the button.
4. If Chrome still reports a staged item after publication was requested,
   check again later. A pending request cannot authorize a second release.
   A visible public listing changes the state to **Listed**.

A successful status check on an uploaded draft preserves **Ready to send**
when Chrome still confirms upload success and no review has begun.
If the matching submission receipt is missing, verify the item and publisher
dashboard before deciding how to proceed. Repeated observations cannot
reconstruct the original upload evidence.

### Checking a Chrome installation

After publication, open the Chrome task in Office. The shop shows the public item ID and expected version for the selected release. Open the store link in a fresh Chrome profile and compare both values under Manage extensions after installation. Stop if either differs. The link only opens the public listing. Neither visiting it nor refreshing the listing records a successful installation. Independent installation evidence remains outstanding.

For Chrome, validate the existing ZIP with **pack**. The extension owner checks the manifest identity and digest. Put rechecks the downloaded ZIP before sending it to the [Web Store upload API](https://developer.chrome.com/docs/webstore/api/reference/rest/v2/media/upload). The publisher’s OAuth access token belongs in credential authority under `chrome-web-store/publisher/<publisher_id>`, field `access_token`. Renew expired tokens there. Submit requests staged review and blocks warnings. Observe the [revision status](https://developer.chrome.com/docs/webstore/api/reference/rest/v2/publishers.items/fetchStatus) before opening. Cancel pending review with halt. Unpublish an already published extension in the developer dashboard. For a correction, package a higher version. Observation also checks the anonymous store listing. A published revision alone leaves installation unverified. The connection supports an existing item and a completed versioned ZIP upload. Finish asynchronous uploads in the dashboard and recheck the version before continuing.

For Vrooli, package and start the app first. Review the desktop owner’s PlanApp digest and use **pack** to verify it. Put signs and uploads that one package. The desktop owner checks the signed-in person’s publish capability independently. Check status and review the entire PlanAppList before adding its digest to the profile. Refresh the shop. Open only accepts a single-app plan containing the exact version, SHA-256 and site. A batch requires separate review at the desktop owner. To withdraw, record the withdrawal at the library owner and review the new list digest. To restore, prepare a corrected offer and confirm the replacement plan. Removing a shop listing does not delete an installed app.

Observation verifies the site’s signed list against the installation’s release key and refuses a sequence older than the latest recorded for the site. It downloads the offered archive anonymously and checks the byte count and SHA-256. A **Listed** receipt still requires a clean Cepheus library install for end-to-end proof.

## AI directories

Each profile selects one Agent Plugin package and a stable tag at an HTTPS
OCI registry. The registry can restrict access to a private group.

1. Choose **Agent plugin** in deployment options or open **AI directories**
   and choose **Set up plugin**. Nashira reads the declaration and the latest
   private package from [Scenario to Plugin](../../../scenario-to-plugin/README.md).
   Build the declared executable on the packaging computer first. For
   [Vega](../../../system-monitor/plugin/INSTALL.md), run
   `make -C scenarios/system-monitor plugin-client` on Linux.
2. Choose **Make local package** to check the current files. The service
   checks skills against the CLI manifest, validates the package and, for a
   service client, installs twice in a clean offline Linux sandbox and
   checks MCP discovery. Full applications need separate installation tests.
   **Download private package** checks the current package ID and SHA-256.
   Follow its `INSTALL.md` and try the tool in a fresh assistant session.
   A local draft leaves any selected release alone.
3. Build the exact source commit on the packaging computer. Enter the full
   lowercase Git commit and choose **Make release package**. The entered
   commit records the source claim. The packager reads local files and
   cannot verify the checkout. Have the trusted build pipeline scan and
   sign the exact archive and sign its [source record](../../../scenario-to-plugin/README.md#signed-source-record).
   The app, commit and archive digest must match that record. Configure the [release service](../../../scenario-to-plugin/README.md#release-evidence)
   and refresh the plugin page.
4. Choose **Verify evidence and link**. This checks the scan and managed
   files, records evidence for this package and selects the stable
   destination. It adds a required Linux host target for the plugin and
   keeps the profile’s other release requirements. **Request approval**
   starts review of this package and commit. An independent operator
   decides. Each commit and platform has one review per profile. A rejected
   build or another package at the same commit needs a new commit.
5. In **AI directories**, choose **Check requirements**. Compare the
   address under **Your part**. **Hold to open** requests publication of
   this profile, package, revision, digest and tag. The plugin owner checks
   the release gate, archive and managed evidence again.
6. **Check the public copy** reads the current registry manifest.
   **Listed** requires the saved publication, package identity and archive
   layer to match. If a reply is lost, check the registry before trying
   again. A changed tag does not prove removal. To withdraw a plugin,
   remove it at the registry and verify access independently.
7. **Try the plugin in an assistant** shows the listed package’s digest.
   Install that exact version, discover the tool in a fresh session and
   compare a read-only result with the app. The listing remains distinct
   from this manual check.

### Prepare a plugin from the CLI

```sh
deployment-manager shops plugin "$APP" "$PROFILE"
deployment-manager shops prepare-plugin "$APP" "$PROFILE" request.json
deployment-manager shops download-plugin "$APP" "$PROFILE" "$PACKAGE_ID" "$SHA256" private.tar.gz
```

Use the latest `profile_version` in every request. A local package request
looks like this.

```json
{"action":"compose","expected_version":1}
```

For a release, include `source_revision`. To check an existing package,
send `action` set to `verify`, its `package_id`, `source_revision`, `digest`
including `sha256:`, and `expected_version`. Use `qualify` and include the
exact HTTPS `coordinate` for operator linking. Check both `blocker` and
`candidate.blocker`. Only `linked` confirms selection. For the download
command use the digest without the prefix and a new output path.

The shop API uses `dir`, platform `tool` and channel `stable`. Read the
current shop view before each decision. Use the returned approval ID and
a unique key with `check`, `open` or `observe`.

## Inspect a specific destination from the CLI

```sh
deployment-manager shops list "$APP" "$PROFILE"
deployment-manager shops trial linux "$APP" "$PROFILE"
deployment-manager shops walk website "$APP" linux "$VERSION" "$DIGEST"
deployment-manager shops package-status win "$APP" "$VERSION"
deployment-manager shops packages mac "$APP" "$VERSION" receipt.json
```

The last command imports a local build report. Omit the file for a read-only check. A package receipt cannot establish that a store accepted an app or that a customer installed it. Use the same app, version, platform and digest as the walk you are inspecting.

Add `--pictures` to `shops walk` to include retained app frames for that exact walk. The response can contain private image data. A true `picture_error` means the optional frames could not be read. The original verdict still applies. An absent picture alone tells you nothing about whether the app passed.

### Gatekeeper refused a Mac build

If [native packaging](../../../scenario-to-desktop/docs/guides/build-and-packaging.md) produces `refusal.json`, choose that report in the Mac shop or substitute it for `receipt.json` above. Preview the checks and import the report. **See what to fix** opens the result after reload. A failed pack has no ZIP. The report fingerprints the staged main executable, so its digest cannot identify a downloadable archive or a shopper walk.

Check the notarization result and attach the ticket if it was not confirmed. If the ticket was already validated, inspect the signing identity and Gatekeeper assessment on the packaging Mac. Repeat packaging and import the resulting report. The latest check time for this app and version determines the displayed local result. An older success imported later cannot hide a refusal. A new refusal on the same executable can update the recorded checks when the identity and byte count still match. These are supplied local observations. They do not change the public shop status or prove a customer launched the app.
