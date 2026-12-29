# Installation and update receipts

Keep these checks pending until a person independent of the build has installed from the intended channel and then updated the same installation. Use the [evidence contract](evidence-contract.md) for the receipt. Retain reference-only evidence and redact account names, device identifiers and private notifications.

| Requirement | Environments | Observe |
| --- | --- | --- |
| [REQ:DM-P0-053] Desktop | Linux, Windows, macOS | App name and icon, signature or integrity result, OS warnings and any manual steps |
| [REQ:DM-P0-054] Phone | Android, iOS | Approved account and channel, store listing, invitation or availability, installation and update behavior |

1. Record the app, profile, version, candidate digest, release channel, target OS version and display geometry. Check that the device starts clean and that the candidate has approval for this channel. Stop if either is missing.
2. Follow the customer link independently. Capture installation, first launch, sign-in and access to an entitled feature. Attach screenshots before and after each step, the recording reference and the observed result. Use a test entitlement for a test channel.
3. With a separately approved successor available, check whether the existing installation discovers it. Record the update, verification, relaunch, successor identity, preserved data and restored access. Include the predecessor and successor receipts.
4. Record any failed, skipped or human-only step explicitly. A trial, invitation or simulator result applies only to that environment. Keep a public target open until a public install and update have been observed on that platform.

No receipt in this guide authorizes an upload, release, purchase or refund.

## Android validation status

Deployment Manager discovers `scenario-to-android` through the lifecycle registry. Register the producer there. The former `SCENARIO_TO_ANDROID_URL` override no longer selects a destination for service credentials. One operation keeps the same origin through metadata, selection and matrix start. A status lookup checks the requested run ID.

A terminal matrix can still be waiting for its release receipt. HTTP 202 means the result is pending, including when the timestamp is missing or zero. A producer reporting error returns 502. HTTP 200 and `receipt_confirmed: true` confirm the reporting timestamp. Check the actual gate result separately before treating the build as ready.

## Ask someone to check a desktop build

For a Mac App Store check, open the reported release from **Store setup** and choose **Review device checks**. This uses the Mac App Store channel and the reported build digest. A Developer ID package report belongs to the direct download.

For a Windows or direct Mac download, import the package report for the approved
build. Expand **Check on a Windows PC** or **Check on a Mac**. Confirm
the read-only version and SHA-256 before creating the link. A Mac refusal
identifies a staged executable, so it cannot supply an archive. A new report
for the same version can supersede the selection. Refresh before retrying.

For Linux, expand **Check on a Linux computer** and enter the version
and file SHA-256. The Linux check is a manual reference to the download.
It cannot satisfy the automated website shopper.

Send the check link to another authorized workspace member. Arrange access
to the approved distribution channel separately. The tester should start
on a clean computer, note the app name and icon, verify the signature or
integrity, and report any warning or workaround. If a warning blocks launch,
record the failure and leave the later steps unchecked. Do not bypass it.
A package report only describes the local build. The Microsoft Store may
repackage an upload. Neither fingerprint nor report proves which bytes
the customer received.

```sh
deployment-manager shops device-checks web-console "$PROFILE_ID" mac --json
```

## Ask someone to check a phone build

In the App Store or Google Play shop, expand **Check on an iPhone** or
**Check on an Android phone**. Select the channel and enter the version and
SHA-256 from the approved build receipt. Choose **Create check link**.
Copy the link to another authorized workspace member. Arrange store access
through the store separately. A link grants no workspace or store access.

The tester opens the link with their own account, confirms the build, and
records the phone OS version, display name, installation, launch, access,
update and saved work. Leave anything untested as **Not checked**. For an
attempted update, include the version before the update. Check saved work
only when the update succeeded. A failed attempt is worth recording.

A different signed-in human writer must submit the report. The first
submission is final. Use a new check for a new attempt. The displayed name
is supplied by the tester. The server keeps the account identity private.
The requester can use **View check** to see the report after submission.

Inspect the reports with the app ID, deployment profile ID and shop.
An optional fourth argument selects a single check.

```sh
deployment-manager shops device-checks nutrition-planner "$PROFILE_ID" ios --json
deployment-manager shops device-checks nutrition-planner "$PROFILE_ID" play "$CHECK_ID" --json
```

The [API contract](../api/shops.openapi.json) describes the request and
report fields. A workspace member’s observation cannot by itself establish
store approval, a verified download, independence from the build team or
an automated pass. Retain the evidence listed above separately. Never
include names of customers, credentials or device identifiers.

## Check a repair against a failure

Choose the original channel and a different build file. Under **Compare
with an earlier failure**, select the tester, OS and version from the
original check. For a desktop package, import the new receipt first.
Send the new link to the original tester. A different workspace member
must create it.

The tester must sign in with the same account, enter the same OS version
and repeat at least one failed step. For a failed update or missing saved
work, start from the same previous version when testing the update again.
If the update fails before you can check saved work, record the failed
update and leave saved work **Not checked**. A successful update alone
does not confirm that the work survived. Record anything skipped as
**Not checked**. If the device or starting
conditions changed, create a separate check instead.

The repair page compares the original failed steps with the new answers.
Follow **Original report** to see what happened before. The API and CLI
expose the original check ID as `recheck_of`. A matching account and OS
cannot establish that the physical device or installation was identical.
Review the evidence before answering a customer. The comparison leaves
the support case, store decision and release approval unchanged.
