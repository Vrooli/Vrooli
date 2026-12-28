# deployment-manager CLI

Go-native, cross-platform CLI built on `packages/cli-core` for automating deployment-manager APIs.

## Install

```bash
# From repo root
./packages/cli-core/install.sh scenarios/deployment-manager/cli --name deployment-manager
# Binary lands in ~/.vrooli/bin by default (adds build fingerprint + timestamp).
```

## Usage

Read [Office and Your part](../docs/api/office.md) for shared paper records, agent permissions and alert preferences.

```bash
deployment-manager help
deployment-manager status
deployment-manager profiles list --json
deployment-manager profiles create "demo" "picker-wheel" --tier 2
# Use the identifier returned by profiles create.
deployment-manager deploy-desktop --profile "$PROFILE_ID" --commit "$(git rev-parse HEAD)" --dry-run
deployment-manager releases dossier "$RELEASE_ID"
deployment-manager releases health "$RELEASE_ID"
```

### Nashira

Use `deployment-manager shops help` to list actions and `deployment-manager shops walk --help` to inspect the exact arguments. These commands return JSON. The month defaults to the current UTC month.

```bash
deployment-manager shops list web-console
deployment-manager shops walk website web-console linux "$VERSION" "$DIGEST" --pictures
# Use walk.id from the failed result to prepare a task without running it.
deployment-manager shops repair "$WALK_ID"
deployment-manager shops installer web-console "$PROFILE"
deployment-manager shops package-status win web-console 1.2.3
deployment-manager shops submissions web-console "$PROFILE" win
deployment-manager office calendar web-console
deployment-manager listing pages web-console
deployment-manager shops trial linux my-app profile-id 1.5.0
deployment-manager people list web-console
deployment-manager people pending
deployment-manager people planner
deployment-manager people refusals nutrition-planner 'App Store'
deployment-manager money 2026-12
deployment-manager secrets plan --scenario web-console
```

Use `listing get APP --editor` for the private editor response and `shops walk SHOP APP PLATFORM VERSION DIGEST --pictures` for retained app frames. Default reads omit this evidence. Keep these responses out of public catalogs and shared logs.

Read [store review history](../docs/guides/shops.md#track-a-store-review) with `shops submissions APP PROFILE SHOP`. A signed-in person can record a status with `shops record-submission update.json`. This only updates the workspace.

Follow the [private Linux build](../docs/workflows/desktop-deployment.md#try-a-private-linux-installer) with `shops installer APP PROFILE`. Save the matching bytes with `shops download-installer APP PROFILE BUILD SHA256 OUTPUT`. It requires a new output path and verifies the digest before saving.

For read-only automation use `shops package-status`. A Mac `gatekeeper_refused` report identifies the local executable. Import `refusal.json` with `shops packages mac APP VERSION refusal.json`. Only a successful pack produces a ZIP. The older `shops packages` also accepts a receipt file as its last argument, so the manifest classifies it as a write. Use `shops call` only after reviewing the exact action and its authorization requirements.

Keep revision and receipt fields intact when editing JSON files for [listings](../docs/guides/listing.md), [messages](../docs/guides/money-people.md) and [Office](../docs/api/office.md). The API checks the submitted document.

### Quick recipes
- Bootstrap and prepare review: `deployment-manager profiles create "demo" "picker-wheel" --tier 2`, then use `readiness-reviews prepare` with the exact review identity.
- Desktop artifact dry-run: `deployment-manager deploy-desktop --profile "$PROFILE_ID" --commit "$COMMIT" --dry-run --timeout 10m` (local preparation only)
- Android physical validation: `deployment-manager android-validate --profile "$PROFILE_ID" --commit "$COMMIT" --artifact-ref <scenario-to-android-immutable-ref>`
- Inspect [the signed release scope](../docs/guides/evidence-contract.md#preparing-a-readiness-review) before preparing a review. Use `deployment-manager readiness-reviews get "$REVIEW_KEY"` to reopen it.
- Readiness applicability: `deployment-manager readiness-reviews prepare "<scenario>" "<profile-id>" "<commit>" "<artifact-digest>" stable linux --fact commercial_release=true --fact paid_release=true`
- Governed release lifecycle: `deployment-manager releases register-candidate --file candidate.json`, `deployment-manager releases register-destination --file destination.json`, then `deployment-manager releases start <profile-id> --commit <hash> --version <version> --readiness-review-key <key> --candidate-id <id> --destination-revision-id <id> --authorization-epoch <n> --artifact-digest <digest>`
- Inspect a governed release: `deployment-manager releases dossier "$RELEASE_ID" && deployment-manager releases health "$RELEASE_ID"`

Electron builds run with pnpm by default (falls back to npm if pnpm is unavailable). Use `--timeout` to extend long-running builds (default 10m).

## Structure
- `app.go` — standard `cli-core` bootstrap via `NewStandardScenarioApp(...)`
- `domains/` — canonical registration layer for CLI domains
- `domains/profiles/` — typed profile CRUD, versions, import/export, and updates
- `deployments/` — typed deployment calls plus retained local preparation compatibility
- `releases/` — candidate-bound governed release lifecycle and recovery
- `approvals/` — platform approval records
- `cmdutil/` — shared flag/output helpers

The CLI auto-discovers the API base when the scenario runs via `vrooli scenario start deployment-manager`. Override with `DEPLOYMENT_MANAGER_API_BASE` or `deployment-manager configure api_base "<url>"`. Config and token files live under `~/.deployment-manager/` by default.

### Release checks and recovery

Use the exact candidate and intent IDs returned during preparation. Qualification returns a durable Test Genie receipt. Save the receipt ID and its revision to inspect it later or wait for changes.

```bash
deployment-manager releases qualify "$CANDIDATE_ID" "$CANDIDATE_INTENT_ID"
deployment-manager releases qualification "$RECEIPT_ID"
deployment-manager releases wait-qualification "$RECEIPT_ID" "$WAIT_ID" --after-revision 3 --timeout 30s
deployment-manager releases operations "$PROFILE_ID" --page-size 20
deployment-manager releases operation "$OPERATION_ID"
```

Use the returned next-page token with `operations --page-token`. A timed-out wait leaves the receipt available for inspection. Add `--format text` to the new commands for a summary.

Use `deployment-manager releases observe-cloud-health "$OPERATION_ID"` to request a fresh observation on a completed or failed cloud operation. It leaves the original result and recovery history intact. Use `resume-cloud-verification` for an interrupted check. If the original approval lapsed after Test Genie issued a receipt, this command can look up that receipt by exact ID. Check again if it is pending. A pass still requires the original authority for publication or a human decision to close.

After a failed check, open the operation in Deployment Manager. If the build went live without a rollback target, inspect the serving deployment and use the closure command below. This also clears a stalled recovery lookup for that activation. Use `reconcile-cloud-recovery` only for a governed recovery.

Inspect the saved receipt and current service if approval changed after a pass, Test Genie ended without usable evidence or authorization lapsed before the journey started. A missing, pending or conflicting receipt and a lost acknowledgment still need reconciliation. A human can close the operation with `deployment-manager releases close-unapproved-cloud-release "$OPERATION_ID" --confirm "$OPERATION_ID"`. This records the outcome without promotion and leaves the running server unchanged. Prepare a new reviewed release for any follow-up deployment.

If a staging order lost its reply or a later server lookup failed during enrollment, run `deployment-manager releases check-staging-order "$OPERATION_ID"`. This checks the original order with Compute Manager and preserves any saved receipt. It cannot buy another server, enroll it or launch deployment. A confirmed refusal with no allocation lets you prepare a fresh review. If the review changed after reservation, deployment stays blocked. You can still cancel the verified unused reservation.

If the server was already retired independently in Compute Manager after a stopped deployment, use `deployment-manager releases request-cloud-teardown "$OPERATION_ID" --intent import-retirement --confirm "$OPERATION_ID"`. This records the verified retirement for this server without sending a retirement request.

For pending retirement, `deployment-manager releases request-cloud-teardown "$OPERATION_ID" --intent check --confirm "$OPERATION_ID"` only checks the saved owner receipt. To cancel a stopped staging reservation before deployment, use `--intent cancel-reservation` with the same confirmation. Cancellation can retire a real server and delete its data. Check the instance and owner receipt first. Deployment Manager rechecks the original server before cancellation. If its identity is uncertain or deployment may have started, resolve that uncertainty before trying again.

If the first retirement attempt stopped before dispatch and the owner has no receipt, use `--intent retry --confirm "$OPERATION_ID"` only after verifying that you still want to retire this exact instance. This authorizes another attempt with the same retirement key and may delete server data. Use `--intent check` for a status update.

For cloud work, inspect the operation before acting. Each of `resume-cloud`, `resume-cloud-verification`, `reconcile-cloud-recovery` and `request-cloud-lease-renewal` takes the operation ID. Renewal can incur costs. Destructive `request-cloud-teardown` also requires repeating that exact ID with `--confirm`. The server checks authority and operation state.

Preview a recovery with `releases recover <release-id> --review-key <key> --candidate-id <candidate-id> --destination-revision-id <revision-id> --action halt --dry-run`. Cloud halt and LPBS previews have no cloud reference. To preview cloud rollback or forward repair, use `--action rollback` or `--action forward_repair` with the exact retained `--repair-bundle-sha256 <sha256>` and `--data-compatibility compatible` after checking compatibility. Copy the preview reference from the result (`receipt.previewRef` with `--json`). Keep the release, action, target, bundle and idempotency key unchanged, replace `--dry-run` with `--preview-ref <reference>` and supply `--confirmation <confirmation>`. A changed effect needs a fresh preview. Halt and LPBS execution also require confirmation.
