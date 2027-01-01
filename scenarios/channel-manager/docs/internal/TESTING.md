# Channel Manager verification matrix

## Shared guidance

Use [Test Genie](../../../../docs/TESTING.md) for scenario suites. Run `test-genie execute channel-manager --preset comprehensive` and follow its returned wait command. Use `business-health validate scenario channel-manager` to check the registry and `experience-manager spec validate channel-manager --json` for the experience contract. Record failed or unavailable captures separately from passing assertions.

## Scenario-specific testing

Use isolated synthetic accounts, URLs and opaque receipts. The following table maps [workflow requirements](../concepts/FLOWS.md) to executable checks and identifies what those checks cannot establish. A test link describes coverage. It does not report the result of a particular run.

| Behavior | Automated checks | Additional acceptance evidence |
| --- | --- | --- |
| First run and Today | [Read recovery](../../ui/src/App.test.tsx), [setup and profile](../../ui/src/v7/profile.test.jsx), [campaign totals](../../ui/src/v7/outcomes.test.jsx) | Open an empty installation, finish setup, reload and follow each Today action at phone and desktop widths. |
| Planner and composer | [Compose](../../ui/src/v7/compose.test.jsx), [time zones](../../ui/src/v7/clock.test.js), [campaign actions](../../ui/src/v7/journey.test.jsx), [studio lookups](../../api/handlers/channelmanager/composer_test.go), [manual handoff](../../api/handlers/channelmanager/workspace_test.go) | Check a real released revision, missing media, edits after approval, a broken destination and an interrupted handoff. Verify absolute schedule times through zone and daylight-saving changes. |
| Inbox | [Conversation UI](../../ui/src/v7/inbox.test.jsx), [peer access and replay](../../api/handlers/assistance/module_test.go) | Confirm a real authorized reading against the public post. Match any reported reply to the destination before claiming delivery. |
| Results | [Chart and filters](../../ui/src/v7/outcomes.test.jsx), [receipts](../../api/handlers/channelmanager/results_test.go), [attribution across periods](../../api/internal/channelmanager/results_test.go), [source reports](../../api/handlers/channelmanager/result_sources_test.go) | Match one real tagged visit and order to independent source evidence. Check orders with no matching visit separately. |
| Accounts | [Source links, imports and previews](../../ui/src/v7/profile.test.jsx), [account ledger](../../api/internal/channelmanager/service_test.go) | Compare each layout with a real approved source. Inspect imported authorship and confirm account ownership independently. |
| Settings | [Settings UI](../../ui/src/v7/settings.test.jsx), [operator authority](../../api/internal/operator/authorize_test.go), [Device Control review](../../api/handlers/settings/analysis_test.go), [opt-in alerts](../../api/handlers/channelmanager/notifications_test.go), [recipient, payer and receipt checks](../../api/handlers/settings/module_test.go) | Verify sign-in, role changes, Hub recipient and delivery, owner permissions and revocation against connected services. Check long names, keyboard, dark mode, reduced motion, zoom and localization. |
| Workspace durability | [Ordered writes and campaign switching](../../ui/src/v7/workspace.test.js), [cross-connection conflicts](../../api/internal/channelmanager/workspace_test.go), [concurrent writes and reopen](../../api/handlers/channelmanager/workspace_test.go) | Restart with a saved workspace and a preexisting account ledger. Compare stale-tab recovery against a downloaded copy. |
| Activity and Operator tools | [Operator work and consent](../../ui/src/v7/Operations.test.tsx) | Test keyboard completion, warming provenance and baseline visibility on the selected managed account. |
| Content Desk release | [Service transitions](../../api/internal/channelmanager/service_test.go), [receipt reconciliation](../../api/internal/channelmanager/release_safety_test.go), [account policy](../../api/internal/channelmanager/policy_safety_test.go), [provider projection](../../api/internal/channelmanager/provider_release_snapshot_test.go), [delivery recovery](../../api/handlers/channelmanager/release_delivery_recovery_audit_test.go) | Qualify actual provider-held, partial and uncertain outcomes. Never repeat an uncertain public operation. |

## Visual evidence

Compare the running scenario with [Web Studio v7](https://web-studio.itsagitime.com/#/work/channel-manager-release-proofs/v7). Capture first run, a populated campaign, a real save and reload, a failure and recovery, account previews, conversation, results and the seven Settings sections. Use a narrow phone and wide desktop. Record viewport, build and fixture provenance alongside the video. Keep private data, authentication prompts and real account balances out of recordings.

## Record the campaign workflow

Run the [browser journey](../../bas/campaign_browser.py) from the scenario directory with Chrome and Python Playwright installed. The [Go harness](../../api/workspace_browser_test.go) serves the production build with isolated SQLite storage. It records desktop and phone video, screenshots and a save across reload. It exercises manual receipts without publishing or charging anyone.

```sh
(cd ui && pnpm build)
export CHANNEL_BROWSER_PROOF="$(mktemp -d)"
(cd api && go test -tags=e2e -timeout 6m -run TestCampaignBrowser -count=1 .)
```

For the visual comparison set `CHANNEL_BROWSER_PHOTOS` to the absolute path of the Web Studio v7 source's photos directory before the run. Set `CHANNEL_AXE` to an absolute path to axe.min.js for per-screen accessibility reports. Inspect the recording even when every automated assertion passes.

## Outstanding release gates

- External publication, payment confirmation and notification delivery require owner evidence. A local test, recording or health result cannot establish these outcomes.
- [Shared admission](../../api/handlers/channelmanager/publication_test.go), [slot and publisher changes](../../api/handlers/channelmanager/reservation_test.go), [separate-process crash recovery](../../api/handlers/channelmanager/process_recovery_test.go) and [historical cutover](../../api/internal/channelmanager/migration_test.go) cover the private path. Independent real provider grants, consent, usage leases, external schedules and readback require separate qualification.
- Production billing needs an approved offer and proven reservation, settlement and recovery. See [commercial readiness](../business/MONETIZATION.md).
- The current interface offers English. Full right-to-left and Japanese localization need verification against the design.
- Shared customer deployment still needs tenant isolation, retention, erasure and authorization review. See [security](SECURITY.md).
