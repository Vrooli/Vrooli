# Website shopper on Linux

The shopper answers whether a stranger can get through six steps on a particular version. The website adapter checks this result before opening. Approval is a separate decision.

## Read a walk

`GET /api/v1/shopper/walk` requires `app`, `shop`, `platform`, `version` and `digest`. Use the scenario ID, the shop ID (website or linux), the linux platform, the customer version and the installer SHA-256. Each shop requires its own evidence. The read returns the latest attempt for the entire tuple. Missing evidence returns HTTP 200 with disposition `unavailable` and a reason. Missing parameters return 400. An unreadable record returns 503. This endpoint cannot accept a verdict, a payment or an executable.

When no receipt exists and no device provider is configured, the reason
identifies the isolated Linux shopper and separate test checkout needed to
run the check. Reading an empty history does not start an attempt.

If `repair_error` is true, the failed step still shows the original verdict.
**Check repair status** repeats the read. It cannot create an Agent Manager
task. A partial destination log is labeled even when filtering leaves no
addresses to show. The remaining addresses describe the guest as a whole.

The latest attempt wins from the moment it starts. A crash, lost device or failed retry cannot restore an earlier pass. The routed database stores the attempt in `shopper_walks` and reserves each boot once in `shopper_boots`. The journey includes redacted Device Control capture references with checksums. Device Control keeps the pictures. Treat captured words as untrusted content.

## What counts

| Step | Required observation |
| --- | --- |
| Finds it | The price link reaches the card field with the expected amount and currency. Stop before submission on live pages. |
| Gets it | The downloaded file matches the exact candidate fingerprint. |
| Opens it | The declared action produces the expected visible result without a warning. |
| Pays | A separate test checkout is verified before purchase. The test order matches the price, unlocks the app and produces a receipt. |
| Gets the update | The previous public version updates itself and keeps saved data. Without a predecessor the step stays untried. |
| Leaves | Test cancellation, refund and removal all succeed. |

All six steps need fixed-rule evidence. Incomplete checks, unknown verdicts and a manual or model-only judgment cannot qualify a file. A missing isolation probe prevents any step from running. After an attempted walk, destruction and destination capture must also be verified.

The [response contract](shops.openapi.json) keeps the expected offer and
predecessor in `walk.expected_offer` and `walk.previous_version`. Each
observed step has `decision.measurements`. For example, the update records
the versions seen before and after, whether it happened automatically and
whether the saved work survived. A missing boolean within a recorded step
means false. The download check uses the two file hashes on the walk.

Reading a pass repeats the same checks as the original walk. A report
without the measurements cannot authorize delivery or a new repair task.
Run a fresh walk instead of filling in historical reports. A release also
checks the listing’s current offer. The worker reads the active channel revision and
compares its platform version with that same walk’s predecessor before
starting a trial or promoting an update. The owner checks the revision
again on the write. This establishes the catalog version. A public download
still requires independent observation.

A partial log retains `destinations_incomplete: true` after sanitization. The private editor and walk response preserve that signal. A second read of the filtered hosts cannot qualify the walk or admit pictures from it. Older records without this field cannot recover entries discarded before the flag was introduced.

## Execution boundary

The server currently has no qualified online Device Control provider. It can read evidence and refuse an unverified file. The walk coordinator accepts only a trusted in-process device provider. Website actions, capture and payment inputs stay with that provider. The LPBS local rehearsal build rejects live billing and deployed releases. Development database routing alone does not establish a separate test checkout.

Run `scenarios/device-control/verification/shopper/isolation.sh /path/to/trusted/vmlinuz` on a Linux KVM host with QEMU, static BusyBox and cpio. The probe boots two fresh diskless guests without a network adapter, verifies no persistent marker or route to the host and compares boot IDs. It runs no app and creates no shopper pass. An online provider still needs a disposable desktop, audited restricted egress, a reviewed useful action for the app and a separate test checkout. Do not substitute a local browser, desktop smoke result or operator session.

The [offline desktop rehearsal](../../../device-control/verification/shopper/README.md) runs real local Aquila AppImages against a synthetic storefront and guest-only HTTPS feed. The test-only apply flag accepts the update. The guest verifies the installed bytes, automatic restart, retained data and removal. Its evidence stays outside the release gate.

Focused checks run from the Deployment Manager API with `go test ./internal/shopper ./handlers/shopper ./internal/modules` and from the UI with `pnpm exec vitest run src/nashira/ShopperWalk.test.tsx`.

## Preparing a repair

A failed step can support a repair or a People report only when the device
was destroyed, the destination log is complete, and the steps through the
failure are in order. Earlier steps must satisfy the same rules as a full
pass. A wrong download can explain a failure at download time. It cannot
establish a launch defect in the requested file.

On a failed step, open **See what happened** and choose **Fix this**.
A signed-in operator with write access can prepare a task. Nashira sends
the app, file identity, rule explanation and checksums of the redacted
pictures to Agent Manager. Observed screen text, guest URLs and payment
details stay out of the task. Preparing the task starts no run and does
not approve a release.

```sh
deployment-manager shops walk website "$APP" linux "$VERSION" "$DIGEST" --pictures
deployment-manager shops repair "$WALK_ID"
```

Use the returned `walk.id`. The optional `repair` object names the failed
step and attempt. A `task_id` confirms preparation. The HTTP equivalent is
`POST /api/v1/shopper/repair` with just `{"walk_id":"…"}`. The server selects
the step and pictures from the recorded result. Missing checks and superseded
walks cannot prepare new tasks.

If the reply is lost, retry with the same ID. The reservation survives a
restart and the owner checks the same task identity. A concurrent request
can return 409. Recheck the latest walk before retrying. If Agent Manager
cannot confirm the task, Nashira returns 503.
Agent Manager may require approval (412, `repair_approval_pending`) or decline
the task (403, `repair_refused`). Review the request or check permissions
before explicitly retrying with the same walk ID. The reservation keeps
its attempt number. Nashira omits private decision details.

After the repair, obtain a fresh isolated walk. A new failure at the same
step can use another attempt. After three reservations for one app, shop,
platform and step, review the fault by hand. A verified full pass resets
the allowance. A new version alone does not. A completed task is never
evidence of a successful walk.

## Named device observations

The device checklist has its own records. It never creates a shopper walk.
See [the tester guide](../guides/device-receipts.md#ask-someone-to-check-a-phone-build).

- `GET /api/v1/shopper/device-checks` requires `app`, `profile` and `shop`.
  Add `id` to select one record. An unmatched ID returns an empty list.
- `POST /api/v1/shopper/device-checks` accepts the same scope plus
  `version`, `digest` and `channel`. Use 64 hexadecimal digits. The iOS
  channels are `testflight` and `app_store`. Play uses `play_test` and
  `google_play`. Use `microsoft_store` for win, `developer_id` for mac
  and `linux_download` for linux. The win and mac checks require the
  current local package report for that version. A missing, superseded
  or refused package returns 409.
- `POST /api/v1/shopper/device-checks/report` accepts the scope, record ID
  and observations from another human writer. The workspace determines
  the actor. The submitted name is a display label. A duplicate report
  returns 409, a mismatched scope returns 404 and self-reporting returns 403.

Desktop reports require five additional outcomes. Use `passed` for a
clean start, correct identity, verified integrity, absence of unexpected
warnings and absence of manual workarounds respectively. Use `failed` when
the opposite was observed. Use `unchecked` for unknowns. Phone reports omit
all five fields. See the [desktop guide](../guides/device-receipts.md#ask-someone-to-check-a-desktop-build).

The [OpenAPI schemas](shops.openapi.json) describe the three operations.
