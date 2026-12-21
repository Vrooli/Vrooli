# Website verification orders

LPBS delivers a private Device Control report from quote through buyer acceptance. The current offer is available for local rehearsal only. The proposed price is **$1.00 USD per report** (100 minor units). Pricing, site-testing rights, retention and release approval remain open. No live checkout is configured by default.

The [staged Offer Desk record](../../../offer-desk/api/internal/serviceoffer/testdata/website-verification-offer.json) owns identity, version, proposed price, input, limits and delivery terms. Its sample explains how to read an observed site defect. [Device Control](../../../device-control/verification/README.md) owns checks, execution and screenshot validation. LPBS owns the order, buyer proof and exact delivered bytes. Treasury owns x402 verification and settlement. Money Ledger owns the accepted posting and original receipt.

## Find and try the service

The public storefront lives at `/services/website-verification/`. Its [source](../../ui/public/services/website-verification/index.html) is a static LPBS document. The primary landing page links to it. Both Go and Node serve the complete text and relative links before JavaScript runs. LPBS adds the configured canonical origin and lists the guide and storefront in its sitemap. No live purchase or user account is needed to read either page.

- Open **Run the free example** to measure one coffee-shop page before and after a CSS change. This exercise only measures the included page at 390 pixels. The downloadable sample preserves two real Chromium reports from an isolated TLS fixture. Its example.com URL identifies the local mapping in that test. Do not send it to a public server.
- Use **Prepare a check for your page** to save a local `check.json`. The form makes no requests. A provisioned Device Control owner can run the full check on an approved origin. The runner enforces the origin and network restrictions.
- Read `/llms.txt` or follow the storefront’s alternate JSON link to `/services/website-verification/offer.json`. The [agent guide](../../ui/public/services/website-verification/agents/index.html) shows how to install a trusted local archive, call MCP and compare the same input in CI.
- To serve the buyer and agent pages on that same listener, set `LPBS_VERIFICATION_PAGE_DIR` to the absolute path of `scenarios/landing-page-business-suite/ui/public/services/website-verification`. Open `/services/website-verification/` directly on the rehearsal host. Leave the variable unset to keep the API alone. Requests through a reverse proxy remain blocked. The browser rehearsal deliberately offers only the healthy and broken fixtures. The browser holds the proof in this tab. Resume an interrupted order here and review the ZIP before accepting. The optional [private order file](#reopen-or-delete-a-test-report) works on the direct HTTPS loopback listener.

The sample’s **Before** and **After** controls switch between original screenshots without running a new job. The report table links to the full image for each score. The two downloadable ZIPs use the [same writer as private fulfillment](../../api/internal/verificationbundle/bundle.go). Each archive contains `report.json` and the referenced JPEGs. Check its exact size and SHA-256 against `sample.downloads` in [offer.json](../../ui/public/services/website-verification/offer.json). The report’s evidence entries identify the expected size and digest of each image. A valid report can still record a failed website check.

### Keep the public documents aligned

Run these from the repository root. The check needs a local Go toolchain and Node. It uses neither a running service nor production state.

```sh
make -C scenarios/landing-page-business-suite verification-discovery
```

After reviewing a change to the Offer Desk source or replacing both synthetic reports and their comparison, regenerate the files and inspect the diff.

```sh
node scenarios/landing-page-business-suite/scripts/sync-verification-offer.mjs --write
make -C scenarios/landing-page-business-suite verification-discovery
```

The [projector](../../scripts/sync-verification-offer.mjs) reads the exact staged Offer Desk version, Device Control plugin registration and public example. It updates the service terms, schema, browser version, ZIPs, guide, plugin descriptor, JSON service description and plain-text discovery links. The sample producer rejects unexpected report fields, private job keys, grants, expiry values, changed screenshots and a mismatched comparison. A new example also requires review of the visible date, measurements and accessibility details.

Only configured public documents are eligible for indexing. The public URLs are the service page and `agents/` with trailing slashes. The static samples, private rehearsal routes and test or unconfigured previews carry robots exclusions. Configure the canonical origin through Branding. Do not derive a public URL from a request header. Price and slot checks still require a directly mounted rehearsal. Static files cannot grant that access.

### Reproduce the public sample

The direct `report.json` download must be byte-identical to the one inside
the corresponding ZIP. Use the sample output without reformatting it.
Ordinary local CI output can include a private reason code.

Use a fresh output directory for the [installed browser qualification](../../../device-control/verification/RELEASE.md). The worker privately maps the synthetic address. It cannot use this path to contact a live shop.

```sh
set -eu
work=$(mktemp -d)
sample=scenarios/landing-page-business-suite/ui/public/services/website-verification/sample
cp "$sample/check.json" "$work/check.json"
cp "$sample/shop.html" "$work/before.html"
sed 's/<html lang="en">/<html lang="en" class="fixed">/' "$sample/shop.html" > "$work/after.html"
make -C scenarios/device-control verification-qualify OUT="$work/review" SAMPLE_DIR="$work"
```

Inspect `$work/review/sample` against the current public reports. Expect new IDs, timestamps and durations. For the same approved runtime, compare each JPEG digest and the one mobile layout repair. The original mobile report records 126 pixels of overflow and the repair records zero. The mobile accessibility review flags one incomplete rule, color contrast, for manual inspection. Replace only the two report JSON files, four JPEGs and `after/comparison.json` after review, then repeat the projection and integrity checks above. Keep private tickets and authority files outside the public tree.

### Verify signed plugin discovery

The [plugin descriptor](../../ui/public/services/website-verification/agents/plugin.json) advertises the expected executable, skill, launch arguments and tools. No public binary is available. Use the [release qualification](../../../device-control/verification/RELEASE.md) to produce a private rehearsal. For a real release review, obtain the verifier, trust anchor, key ID and approved digest independently of the incoming archive. Keep those inputs outside the incoming directory.

```sh
node scenarios/landing-page-business-suite/scripts/verify-client-discovery.mjs \
  --dir "$INCOMING" --verifier "$TRUSTED_VERIFIER" --public-key "$PUBLIC_KEY" \
  --key-id "$KEY_ID" --sha256 "$EXPECTED_SHA256"
```

Use absolute paths. Only the ephemeral rehearsal key may use `--rehearsal`. The verifier authenticates a private copy, then derives the role, name, platform, digest and provenance from those same bytes. It never runs the client or publishes a listing. Even a verified production artifact stays pending publication review.

For an already verified and installed client, check what the agent actually discovers. Use the absolute executable path supplied by the trusted installation.

```sh
cd scenarios/landing-page-business-suite/api
test -n "${CLIENT:?set an absolute verified client path}"
VROOLI_INSTALLED_VERIFICATION_CLIENT="$CLIENT" TEST_DATABASE_URL= GOWORK=off \
  go test -p 1 -tags lpbs_qualification ./journeytest \
  -run '^TestInstalledVerificationPluginDiscovery$' -v -count=1
```

This test compares `tools/list` and input schemas in five host configurations. Unconfigured service mode advertises rehearsal tools before it can run jobs. Zero budget exposes only the quote. Binding one existing order adds read access for that order. Neither listing nor a quote grants authority to purchase.

## Observe price and capacity

Use direct loopback HTTP or the pinned test HTTPS listener. The rehearsal router rejects forwarded requests, remote hosts and cross-origin browsers. It sets `Cache-Control: no-store`. The rehearsal never exposes public orders. The [approved checkout](#release-the-agent-checkout) uses the same reads over the configured HTTPS origin.

| Read | Meaning |
|---|---|
| `GET /api/v1/service-orders/offer?offer_id=website-verification&offer_version=1` | Resolve the exact selected version and amount. |
| `GET /api/v1/service-orders/availability?offer_id=website-verification&offer_version=1` | Resolve the same quote and report current admission slots under `mode=sandbox` or `mode=production` as configured. |

The second read calls the scoped verifier through LPBS. `capacity.status` is `ready`, `busy` or `unavailable`. A busy runner has no free slots. If the runner cannot provide a trustworthy answer, both counts are zero and status is unavailable. An unavailable price source returns 503. An unbound service version returns 404. Neither read creates an order or reserves a slot. Capacity says nothing about permission to check a particular website.

A [bounded pilot worker](../../../compute-manager/docs/operations/RUNBOOK.md#compare-a-website-verification-worker) receives one slot and the UTC admission cutoff from its reviewed lease. Device Control stops admitting checks two minutes before expiry. During drain, availability is `unavailable` with zero slots. New fixture and hosted orders stop before a payment challenge or authorization. An already completed report remains recoverable under its original proof. Default local workers have two slots. Read the counts again before each new order.

## Release the agent checkout

The [ordinary LPBS build](../../api/ps2_service_orders.go) accepts private, agent-initiated orders for exactly one offer, `website-verification` v1, through `door: "x402"`. It defaults to closed. No production price, customer authority, host, review or listing ships with this repository. The storefront, browser example and MCP checkout remain rehearsal surfaces.

| Owner | Required evidence before opening the seller endpoint |
|---|---|
| Offer Desk | First finalize the [exact source record](../../../offer-desk/api/internal/serviceoffer/testdata/website-verification-offer.json), replacing rehearsal-only copy and confirming rights, limits and price. A human reviews those bytes and the linked sample. The operator-controlled deployment supplies `OFFER_DESK_VERIFICATION_REVIEW` as a JSON object with `offer_sha256` over the file bytes, `operator_approval` and `legal` containing a review timestamp `reviewed_at` in RFC 3339, `status` and nonempty `evidence` references. Only an approved decision with a passing, nonfuture review and the exact digest releases a quote. This is a trusted deployment input. Never take it from buyer requests. The normal preview remains staged. |
| Treasury | Configure the deployed `production` runtime, private `OFFER_DESK_BASE_URL`, protected recovery storage, authorized `treasury ledger destination-set` and a working Money Ledger emitter. The operator's `X402_FACILITATOR_URL` must be a non-loopback HTTPS service accepting unauthenticated relative `GET /supported`, `POST /verify` and `POST /settle` with exact v2 Base support. Providers requiring merchant API authentication need a separately authorized integration. Verify acceptance and recovery in that environment before promising service. |
| Worker | Provision [reviewed dedicated capacity](../../../device-control/verification/DEDICATED.md), the approved origin and [three LPBS principals](../../.vrooli/service-principals.json) for verification, Treasury order operations and receipt lookup. Pass the trusted launch's numeric loopback TLS origin and public leaf PEM, including its final newline, through `LPBS_VERIFICATION_WORKER_URL` and `LPBS_VERIFICATION_WORKER_CERT_PEM`. Each replacement requires a new pin. Preserve the seller database and recovery service across launches. |
| LPBS | Apply the [scoped SQL migration](../../api/internal/commerce/approved_verification.sql) on the approved seller's primary PostgreSQL database after schema initialization. This is an explicit operator action. Configure production, `PUBLIC_BASE_URL` as the canonical HTTPS DNS origin without a custom port, and exact numeric loopback HTTP origins including ports for `OFFER_DESK_API_URL`, `TREASURY_API_URL` and `SCENARIO_AUTHENTICATOR_API_URL`. Disable all rehearsal settings. Use `LPBS_VERIFICATION_X402_ENABLED=1` only for the reviewed release. |
| Ingress | Serve direct HTTPS or terminate TLS at an explicitly trusted peer in `TRUSTED_PROXY_CIDRS`. Preserve the canonical Host, strip client forwarding headers and write one `X-Forwarded-Proto: https` at that proxy. Forward the three x402 headers unchanged. Suppress request bodies and payment or bearer headers from logs. Keep admin paths and internal owners private. Qualify private retrieval, duplicate submission, expired evidence, backups and the manual return process before admitting buyers. |

An authorized Treasury operator declares the price at [`POST /api/v1/x402/prices/offer-desk`](../../../treasury/docs/reference/api-endpoints.md#deferred-x402-service-orders). Select `offer_id=website-verification` and `offer_version=1`. In the nested `price`, specify `resource_url` equal to the exact public origin plus `/api/v1/service-orders`, `description`, `mime_type=application/json`, `network=eip155:8453`, `scheme=exact`, approved `pay_to`, [Base USDC](../../../treasury/x402order/challenge.go) as `asset`, `asset_decimals=6` and `max_timeout_seconds` sufficient for a full verification. Use the JSON string `{"assetTransferMethod":"eip3009","name":"USD Coin","version":"2"}` as `extra_json`. Omit amount, currency, variant and price ID. Treasury derives them from the same approved quote LPBS uses. Never reuse a fork database or payment authority.

### Buy one authorized check

1. Use a server-side HTTP client without cookies or browser headers. Read `GET /api/v1/service-orders/availability?offer_id=website-verification&offer_version=1`. Require `mode=production`, ready capacity, an acceptable price and a 24-hour retrieval window.
2. Generate a fresh private order proof. Follow [site authorization](#authorize-an-https-site) for the exact HTTPS input. Use the [order shape](#rehearse-a-private-order) with `door` set to `x402`. Omit run and acquisition fields. A fixture cannot receive a paid challenge.
3. Send the unsigned JSON with the buyer bearer. Verify the 402 `Payment-Required` resource, recipient, network, asset, atomic amount and validity against the reviewed seller terms and buyer budget. An authorized x402 client can then repeat the identical POST with a single `Payment-Signature` header. The seller executes one job and requests settlement only after validating and retaining the report.
4. Save the order ID and successful `Payment-Response`. On interruption use [the recovery protocol](#interpret-a-payment-response) with the original bearer and key. Once settled, `POST /api/v1/service-orders/{id}/reconcile` with an empty body until Treasury confirms the matching authoritative posting. Use the same proof for `GET /result` under that order ID. Verify the ZIP, retain a private copy and acknowledge the digest. Use a fresh bearer and key only for a new check.

## Authorize an HTTPS site

The direct browser rehearsal runs fixtures only. The installed client can exercise the site authorization protocol against an isolated TLS site. Its ordinary order commands still require the local rehearsal service. Opening the storefront or checking available slots never authorizes access to a customer's site.

For a non-fixture check, prepare one buyer proof as described below. Use that proof on both private POSTs and the eventual order. The body for each POST contains only `offer_id`, `offer_version` and the exact HTTPS `job_input` from the proposed order. Use JSON and omit query parameters and payment headers.

1. Call `POST /api/v1/service-orders/site-challenge`. The response includes a relative `path` under `/.well-known/vrooli-website-verification/` and a one-hour `grant` object. Only the site owner should make that object available at that path on the approved origin. Never publish the bearer proof or its digest. The hosted qualification writes only to a disposable test directory.
2. Call `POST /api/v1/service-orders/preflight`. Require `status=ready` and `reason=site_authorized`. A denial means the origin or grant was refused. Busy and unavailable indicate a temporary capacity or network issue. Neither POST creates a job, payment or reservation.
3. Submit the unchanged check. LPBS performs another preflight before a new checkout. Device Control independently requires its exact origin approval and retrieves the current grant again at execution over anonymous HTTPS without redirects. LPBS sends only an opaque binding derived from the buyer and input. Changing the buyer, path, profile or expected behavior requires a new grant.
4. Verify the grant in the delivered report against the binding, input digest and start time. Revocation stops future checks. A retry of an already completed job can recover its private report without touching the site again.

## Rehearse a private order

Use the [standalone verification client](../../../device-control/verification/INSTALL.md) for a full buyer flow. For direct integration, generate a new random 32-byte proof and encode it as 64 lowercase hexadecimal characters. Send it only as an `Authorization: Bearer` header on this order. Keep the same proof and idempotency key through recovery. LPBS persists the proof digest. Never put the proof, payment data or account credentials in the job input.

Send this JSON shape to `POST /api/v1/service-orders` with a unique key for each new job.

```json
{
  "offer_id": "website-verification",
  "offer_version": 1,
  "door": "mcp",
  "idempotency_key": "release-42-homepage",
  "job_input": {
    "url": "fixture://healthy",
    "profile": "standard",
    "expect_text": "Ready",
    "interaction": {"click": "Show details", "expect_text": "Details"}
  }
}
```

The local `browser`, `browsing_agent` and `mcp` doors use a simulated provider and require a configured isolated test ledger. The `agent_manager_x402` door also requires a canonical nonzero `agent_manager_run_id`. An unsigned request returns 402 and `Payment-Required` without creating an order. Only the sandbox facilitator journey should resubmit its test signature in `Payment-Signature`. Keep the same input, payment authorization, proof and key on replay. A different payload for the key is a conflict. Callers cannot set an amount.

The standalone `x402` door uses the same private order with no Agent Manager run ID. On the direct numeric loopback HTTP test origin, an unsigned POST returns 402 with a Base64 `Payment-Required` challenge. A signed retry performs verification and capture together. It returns a 200 order receipt with `Payment-Response` only after the exact transfer has been confirmed. A separate accepted seller posting still gates the ZIP. The pinned HTTPS browser and MCP listener does not accept a challenge for a different HTTP origin.

Keep the private bearer, request key, signed envelope and input together. The same human CI label may belong to multiple buyers. A buyer gets one immutable order per proof, and a signed envelope can authorize only one order. The worker receives an opaque owner binding and the exact authorized site binding. It never receives the proof or its stored digest.

If the checkout response was lost, first send `POST /api/v1/service-orders/recover` with the original bearer proof and exactly `{"idempotency_key":"release-42-homepage"}`. Omit query parameters and payment headers. This private read can recover the order ID, state and input while the worker is drained or the site grant is revoked. Check offer, version and original input before continuing. HTTP 404 covers both an unknown key and a different buyer. It cannot establish that a payment never occurred. Only retry the original request with unchanged proof, key, terms and authorization. A temporary 503 warrants another lookup.

All following operations use the same buyer proof and the prefix `/api/v1/service-orders/{order_id}`.

| Operation | Contract |
|---|---|
| `GET` | Return the order including its original `job_input`. |
| `POST /verify-capture` | Run the authorized check and persist a verified ZIP before a capture attempt. Send an empty body. |
| `POST /reconcile` | Link the accepted seller posting. Send an empty body. A pending settlement or receipt can return 503 with `Retry-After`. Retry the same operation. |
| `GET /result` | Download the reconciled, unrefunded report. Verify `X-Content-SHA256` over the exact ZIP bytes before opening it. The buyer-only `X-Verification-Checks` header gives the number passed over the total, such as `13/14`. |
| `DELETE /result` | Send an empty request with the original buyer bearer. HTTP 200 confirms seller and worker removal. HTTP 202 closes access immediately and reports a pending worker acknowledgment. Retry the same DELETE. A 409 means an authorization or settlement still needs resolution. |
| `POST /accept` | After reviewing the report, send exactly `{"result_sha256":"<issued lowercase SHA-256>"}`. Repeating an acknowledgment returns the same receipt. |
| `POST /cancel` | Void a private authorization before the verified report commits. An ambiguous or completed capture returns 409. Repeat an interrupted cancellation with the same proof. |
| `POST /refund-review` | Request seller review of a confirmed x402 capture. HTTP 202 returns the original request while review is pending. HTTP 200 returns the seller’s recorded decision. Neither changes balances or access. |
| `POST /refund` | Supported only for reconciled local simulated orders. The refund creates a separate negative posting and blocks later delivery. There is no automated x402 refund. |

A quick report covers desktop Chromium. Standard adds a mobile viewport in the same bounded job. The verifier uses up to 45 seconds, with no paid compute or model cost. The ZIP contains `report.json` and at most two JPEG files under `evidence/`. Match the input hash and each file's SHA-256, pixel dimensions and byte count. A complete report with failed website checks is a delivered result. A terminal runner failure or incomplete evidence voids the authorization. A temporary failure remains retryable.

A lost settlement response does not authorize a replacement job or another payment. The runner key is derived from the order and job. LPBS checks the stored report hash again before retrying capture. Treasury resumes only the same protected payload and verified payer nonce. Its one inflow is the seller posting for an x402 order. LPBS records the corresponding receipt instead of emitting another sale.

### Interpret a payment response

| Signal | Safe next action |
|---|---|
| 402 with `Payment-Required` on an unsigned order | Check the exact origin, asset, network, recipient, amount and report scope before signing. The one-dollar fixture uses 1,000,000 atomic units of an explicitly permitted mock asset. |
| 402 with a rejected `Payment-Response` and no transaction | Recover the declined order. No report or new challenge is issued. |
| 503 with `Retry-After` | Recover the order using the original proof. If a pending broadcast is known, the response includes its original hash. Keep the authorization unchanged. |
| 200 with a successful `Payment-Response` | Save the transaction and order ID. Reconcile the seller posting, then retrieve the private ZIP. The buyer's acknowledgment covers the delivered digest. |

See [Treasury recovery](../../../treasury/docs/operations/RUNBOOK.md#website-verification-payments) for broadcast finality, held payments and replay limits. An Agent Manager run label alone proves neither a run identity nor permission to spend.

Before capture and again before download, LPBS reopens the durable archive with the [client’s bundle reader](../../../device-control/verification/bundle/read.go). It verifies the bound input, report ID, site grant where required, individual images and recorded runtime costs. A stored digest cannot override a failed check on the package. A valid report showing a site defect remains deliverable. The buyer summary comes directly from this verified report. No separate score or copy of the report is stored.

## Reopen or delete a test report

The proposed v1 retrieval window is **24 hours from the first durable seller reconciliation**, after LPBS links the accepted ledger receipt. The quote advertises `X-Verification-Retention-Hours`. A reconciled order and ZIP return the exclusive UTC deadline in `X-Verification-Expires-At`. Downloads, repairs, acknowledgments and review requests leave that time unchanged. At the deadline, protected reads, recovery by key and acceptance return HTTP 410. A confirmed refund also closes delivery.

Save the ZIP while this tab holds the original order. On a direct HTTPS numeric loopback listener, the optional **Save access for later** action downloads `verification-order.json` only after confirmation. The file holds a **plaintext bearer**. Anyone holding it can use the order API, including deletion. Keep it in a private directory with owner-only permissions, outside source control, shared downloads, assistant prompts and CI artifacts. The browser cannot set file permissions. Restrict them to 0600 before using the [read-only client](../../../device-control/verification/INSTALL.md). Remove the file when finished.

**Reopen a saved order** accepts only the unmodified browser file on the original origin. It checks the existing order and ZIP without creating a purchase or submitting a job. It never takes an API address from the file. The reopened view is read-only. Use the original tab’s **Delete test report** action or the authenticated DELETE operation above to end access early. A lost response is safe to retry. Copies already downloaded or in transit cannot be recalled. A deleted or expired delivery cannot be restored.

## Recover an order as a seller

Use the direct loopback listener and the existing LPBS administrator session. Every mutation also requires recent administrator reauthentication. Buyer credentials, payment headers, reverse proxies and cross-origin requests are refused. These routes require an explicitly configured verification checkout and operate only on orders in its own mode. They cannot create an order, mint payment authority, choose another worker or initiate a new refund.

1. Start with `GET /api/v1/admin/verification-orders`. Follow `?after=<next_after>` for the next page of up to 20 records. Use `GET /api/v1/admin/verification-orders/{order_id}` to inspect one case. It returns status, amounts, financial receipts, expiry, archive integrity and worker cleanup facts. It omits input, buyer proof, wallet, ZIP and payment headers.
2. Compare the original identifiers before acting. The paths below are relative to `/api/v1/admin/verification-orders/{order_id}`. Submit one action at a time to `POST /recover` as a JSON object such as `{"action":"reconcile"}`. After any timeout, inspect the same case before retrying. A conflict can mean the earlier attempt already succeeded.
3. Preserve pending authorizations and effective transfers until a matching receipt or definitive refusal is available. Never replace the job, change the amount, substitute a new signed request or post a guessed offset.

| Observation | Supported action | Evidence of resolution |
|---|---|---|
| `created` without a known authorization | Recover the original buyer request and provider identity. Leave uncertain authorization on hold. | The original authorization or refusal appears. |
| `authorized` with abandoned work, or `verification_failed` | Use `void_unverified` only to abandon this unverified order. A committed verification wins the race against cancellation. | State becomes `voided` with no capture. |
| x402 `capture_pending` after a lost reply | Use `observe_capture` first. This reads [Treasury’s stored status](../../../treasury/docs/reference/api-endpoints.md#deferred-x402-service-orders) for this exact admission even when the archive is damaged. | Only an existing confirmed settlement or definitive refusal can close the hold. Missing, conflicting and uncertain replies leave it pending. This action never dispatches a payment. |
| `verified` or `capture_pending` | Check the archive first. Use `retry_capture` on the same authorization. Follow [Treasury’s transaction procedure](../../../treasury/docs/operations/RUNBOOK.md#website-verification-payments) if settlement is ambiguous. | A unique capture moves to the pending ledger state, or a definitive refusal closes this order. |
| `captured` or `ledger_pending` | Use `reconcile`. An x402 sale waits for Treasury’s accepted seller receipt. | One posting ID and receipt ID, with no second LPBS posting for the Treasury inflow. |
| `damaged` or `missing` | A trusted original may be returned via `PUT /result`, `Content-Type: application/zip`, up to 3 MiB. No URL or server file path is accepted. | The ZIP must match the original verification event, requested checks, buyer binding, metering, image hashes and any issued or accepted digest. Verify `archive=intact` and the unchanged deadline. |
| `refund_pending` on a local simulated order | Use `resume_refund`. It can finish the existing negative posting after evidence deletion. | The original refund receipt and one distinct refund posting. |
| `refund_review=requested` on a confirmed x402 order | Review the original capture. Record one human decision with `manual_return_required` or `declined`. Repeating the same decision is safe. | The buyer can repeat the review request while access remains active. The seller can still see the decision after erasure. A required return remains outstanding until an independently authorized process completes it. |
| Buyer requests removal before expiry | Use `DELETE /result` with no body after confirming the exact order. Unresolved capture and delivery holds are protected. | The seller removal time and reason persist. A 202 response still requires worker follow-up. |

If no valid original archive exists, use only `observe_capture` for a pending x402 payment. Leave an uncertain capture on hold. For a confirmed capture, preserve the original accounting evidence for a seller review. A review carries no money movement. A new run cannot repair the historical purchase. No automatic external refund rail or off-system communications are enabled.

### Confirm cleanup

LPBS validates its durable ZIP before capture and asks the original worker to erase the job. The dedicated worker is bound to its launch certificate. A replacement at the same port cannot acknowledge a prior job. The ordinary isolated fixture uses its loopback origin. Pending cleanup retries the same owner and job after 1, 2, 4, 8 and then 16 minutes between attempts. A missing or different worker pin appears as `original_worker_unavailable`. Verify original host cleanup separately. Never manufacture a success receipt. Worker-side service jobs have their own one-hour fallback expiry, independent of the seller’s delivery window.

The configured checkout server prioritizes expired deliveries over worker-only retries. It sweeps on startup and every minute. Run one bounded pass manually with `POST /api/v1/admin/verification-orders/cleanup` and an empty body. Each pass examines up to 32 eligible cases. Inspect remaining pending cases and repeat as needed. The pass has no settlement or refund authority.

Active-store cleanup deletes the ZIP row, scrubs the job payload and removes the acquisition link. It retains the order and job IDs, proof hash, idempotency and worker bindings, original digest, duration, provider cost and accounting and decision receipts. A confirmed seller erasure is distinct from worker confirmation. Expiry blocks access even during downtime between sweeps. Unresolved orders require an operator to resolve the hold before the retrieval clock starts. These checks do not establish deletion from backups, WAL archives, customer downloads, printed records or a retired host’s disks. Qualify backup expiry, restore-time revocation and worker disk destruction separately before launch.

## Repeat the acceptance check

To check the closed-by-default release path, run `go test -tags lpbs_qualification ./journeytest -run '^TestApprovedVerificationCheckout$'` from `scenarios/landing-page-business-suite/api` with the disposable PostgreSQL test harness. This uses the ordinary handler, isolated synthetic service peers and a TLS worker fixture. The separate Treasury test `TestApprovedHostedVerification` exercises the real HTTP facilitator client over an in-memory transport. Neither test proves a commercial transfer.

From `scenarios/landing-page-business-suite/api`, use the local Go toolchain, Docker with the test PostgreSQL image, and the Device Control Chromium runner.

```sh
TEST_DATABASE_URL= GOWORK=off go test -p 1 -tags lpbs_qualification ./journeytest \
  -run '^TestWebsiteVerification(PaidJourney|DrainedWorker|Retention)$' -count=1 -v -timeout 4m
```

This starts disposable test binaries for Offer Desk, Device Control, Treasury and Money Ledger and an isolated LPBS router. It exercises the healthy and broken fixtures, unauthorized input, protected recovery, concurrent reconciliation and corrupted evidence. A third run verifies a private HTTPS page through a pinned test adapter. The same journey rejects a missing grant before payment and voids a revoked grant before transfer. The facilitator is synthetic. No wallet, external site, real funds or provider account are required.

For a complete client and order test including archive installation, site authorization and private result recovery, follow [Device Control release qualification](../../../device-control/verification/RELEASE.md). The client uses a test CA and numeric loopback HTTPS listener. No public DNS or publication is involved.

### Exercise an independent agent buyer

The [official SDK test](../../api/journeytest/x402_client_test.go) uses an isolated Node workspace containing `@x402/fetch`, `@x402/evm` and `@x402/core` at 2.34.0 plus `viem` at 2.58.14. Supply its absolute directory as `VROOLI_X402_SDK_DIR`. These are external client test inputs. The test installs nothing. It checks all four versions, generates one disposable signer in memory and limits the buyer to the loopback order URL. Run from the same API directory.

```sh
test -n "${VROOLI_X402_SDK_DIR:?use an isolated SDK workspace}"
TEST_DATABASE_URL= GOWORK=off go test -p 1 -tags lpbs_qualification ./journeytest \
  -run '^TestWebsiteVerificationExternalX402$' -count=1 -v -timeout 4m
```

The official client rejects the synthetic asset by default. The fixture accepts that asset only with exact test terms and the one-dollar cap. Lowering the cap by one atomic unit must fail. The test independently recovers the signature, loses the settlement reply, and expects one transfer, one seller posting and one verified ZIP after retry. It also checks that Treasury's general GET buyer receives 405 before signing. See [Compute Manager's qualification](../../../compute-manager/docs/operations/RUNBOOK.md#qualify-a-dedicated-verification-worker) for the complete leased-worker run.

To include the operating system, disposable encrypted storage and enrollment withdrawal, run the [offline Linux guest](../../../compute-manager/docs/operations/RUNBOOK.md#boot-one-offline-linux-verification-guest) with both the Linux rehearsal artifact and SDK directory. The guest uses the same order journey with precompiled test peers and an isolated PostgreSQL 16 Unix socket. It has no physical network interface or host port forwarding. All transfers and posting fixtures stay in the disposable guest.

### Reusable rehearsal boundary

Only the `lpbs_rehearsal` build with `LPBS_SERVICE_ORDER_TEST_MODE=1` can mount the test server. An unknown or production environment, deployed release or live billing signal blocks the synthetic authority. The ordinary build cannot mount the test server. All service origins are numeric loopback. This offer additionally requires `LPBS_TEST_DEVICE_CONTROL_URL` as an exact IPv4 loopback HTTPS origin and `LPBS_TEST_DEVICE_CONTROL_CERT_PEM` as the supervisor-issued public certificate including its final newline. LPBS rejects a replaced listener before sending a service token. The worker must attest dedicated isolation on every response, report one slot and stop admitting before the lease cutoff. Keep private signing keys, buyer proofs and service tokens out of page metadata. See [the composition](../../api/ps2_service_orders_rehearsal.go) for scoped identities and local configuration.

Keep this rehearsal isolated. A live release still requires approved seller terms, deployed cleanup and backup-retention evidence, trusted identity provisioning, authorized payment infrastructure, an operational refund path and an explicitly reviewed deployment.
