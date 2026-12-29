# Settings and library recovery

## What follows your work

Appearance, language and manuscript size apply to the current browser. **Writing space** also sets the situation and voice for a new draft. An existing draft keeps its choices. **Training** sets the preferred computer prompt and where to go after preparing a dataset. Each run still needs approval.

The local installation has one private workspace. Its writing and training defaults share a revision. When a save conflicts with another tab, select **Reload**, check the new choices and reapply your change. Draft review scheduling uses the separate installation schedule. A change to the manuscript size leaves the schedule untouched.

## Recover a copy

1. Open **Privacy & backup** and choose **Back up library**. The JSON file contains private writing in plain text. Store it privately.
2. Select a trusted copy and choose **Review restore**. This sends the file to your installation, which tests the restore and rolls it back. Check the project, version and excluded sample counts. Select **Add copies to library** to confirm the verified file. If the file changes, review it again.
3. Open the copied project and check its piece order, versions, final read and notes. An unfinished draft from the New page appears in **Unfiled**. The draft you are currently preparing stays in place.
4. Check archived training sets and review the rights to each sample before considering it for training.

The portable format covers the library, source notes, feedback and sample text. It excludes credentials, running jobs, installation settings, voice definitions, model files and access grants. Pending requests become saved feedback. Restored samples begin excluded. A portable copy does not replace a full installation backup for upgrades or rollback.

The maximum file size is 128 MiB. A failed validation adds nothing. If the response is interrupted, retry **Add copies to library** in the same tab with the same file still selected. Selecting a file again starts an independent restore.

## Connections and charges

**Integrations** checks service health and reports a version when available. **Manage** opens the owning app to review actual permissions. **Downloads** shows AI Gateway's local writing models and Model Forge's training bases. The service that owns the files also manages installation and removal.

**Compute** checks this host, opens shared planning and activity panels, and displays System Monitor tasks and Compute Manager receipts. Pairing requires proof for Vrooli Bridge. Prose Studio cannot place a rental order or transfer a training set. Review provider charges and rental history in Compute Manager.

Choose a GPU offer and a time limit of 1, 2, 4 or 8 hours to request a price from Compute Manager. The quote includes the provider maximum, currency, latest end time and expiry. A price or destination change invalidates the quote. Refresh the offers and review a new one. This request contains no writing, tasks or files. Local writing remains available when the provider is offline.

**Account** and **Credits** read the customer session managed by Vrooli Onboarding. Choose a billing account to see the latest usage reported by Landing Page Business Suite. Refresh the account after a sign-in change and verify the plan again. A negative remaining balance can mean usage exceeded a finite plan. **Unlimited** requires the service to report an unlimited plan limit. An unavailable value means the authority could not supply or verify it. Test wallet funds are excluded from live balances. The billing account grants no access to the library.

To check the compute allowance, verify the plan for the selected account. The signed limit covers Compute Manager minutes. Only Compute Manager can reserve or settle that usage. Reading a quote or a plan limit spends no credits. The account balance, plan limit and provider price use separate units. A signed allowance ends at the displayed expiry.

The classic Models screen retains gateway role selection, manifest verification and job preparation. **Downloads** and **Training** open in separate tabs so the existing draft stays open.

## API

The browser uses the following endpoints under `/api/v1/settings`. The API accepts local installation access or verified owner proof. The server never selects a workspace from a client-supplied identity.

| Method | Path | Contract |
| --- | --- | --- |
| GET, PUT | `/defaults` | Read or replace defaults with the current revision. A stale write returns 409. |
| GET | `/integration?id=…` | Check one known service and discover its management URL. |
| GET | `/accounts` | Return the linked business account list. |
| GET | `/usage?business_account_id=…` | Verify membership and require a matching usage receipt. |
| GET | `/entitlement?business_account_id=…` | Require current membership, matching customer identity and a signed, unexpired Compute Manager grant. |
| POST | `/restore-preview` | Validate the library, remap references in a transaction and roll back. The response contains counts and the digest for the confirmation request. |
| GET | `/backup` | Read a consistent `prose-studio/library/1` snapshot. |
| POST | `/restore` | Send the unchanged JSON file and an `Idempotency-Key`. Reuse the key only for the same payload. |

Review scheduling remains at `/api/v1/review/settings`. The shared Connect relay allows the exact procedures in `api/handlers/settings/relay.go`. Customer session material remains server-side.


## Verification

The settings API tests exercise authorization, account changes, restore replay and rollback. The quote tests use shared Compute UI fixtures. Follow [Compute Manager’s isolation guide](../../../compute-manager/docs/internal/TESTING.md) before running provider checks. The bounded rental test in Compute Manager exercises lost replies, restart, settlement and cleanup against an isolated provider. The model variant worker’s upload test checks identity, incomplete transfers and retries in a temporary directory. These tests do not authorize live rental or remote training.
