# Website verification

Open Device Control and choose **Runs → Check a local sample**. Choose
**Working page** to try a desktop and mobile check with screenshots.
No sign-in, terminal or payment is required. The local interface, CLI and
MCP owner socket share this installation's reports. A website in another
tab cannot claim that access through a cross-site request.

Device Control can also check one approved anonymous HTTPS page. LPBS owns
buyer authorization, private delivery and acceptance. Checkout defaults to
closed. A host can configure [one approved x402 check](INSTALL.md#buy-one-verification-with-x402)
when a seller is released. Use the
[dedicated worker](DEDICATED.md) to isolate buyer work from the desktop.
Use the [standalone installation and CI guide](INSTALL.md) to connect an
agent without a checkout. The [verification skill](../skills/verify-website/SKILL.md)
covers discovery, safe page selection, retries and evidence review.

## Check a release from the CLI

```sh
device-control verify website fixture://healthy --profile standard --expect Ready \
  --click 'Show details' --then Details --key pickup-check-1 --json
device-control verify list --json
device-control verify get "$id" --json
device-control verify evidence "$id" --viewport mobile --out mobile.jpg
```

Replace the fixture with an approved page and its read-only expectations.
A quick run uses 1440 × 900 desktop Chromium. Standard also runs a fresh
390 × 844 mobile context. The mobile result covers browser emulation.
`expect_text` checks visible text before the optional interaction. A click
targets one exact accessible button name and must reveal newly visible,
exact text. Layout, axe and screenshots describe the resulting state.
Console errors, uncaught exceptions and unsuccessful responses span the run.
The checked page must load and render content.

A completed run returns one JPEG and a list of checks per viewport. The CLI
exits nonzero on a detected defect and retains the JSON result. An
`unavailable` report indicates missing evidence, a provisioning failure or a
blocked request. Never count it as a delivered check. Axe inspects the main
document using automated WCAG A and AA rules. A pass means axe found no
violations. Review incomplete rules manually, even on a passing page.
Reports include affected element counts for the first 12 failed rules
and name up to six incomplete rules. Additional findings are counted.
No browser check establishes full compliance or physical phone behavior.

### Inspect a report in Runs

Choose **Runs → Check a local sample → Broken page** and keep the standard
profile and button check. The sample passes 2 of 14 checks. Open either
screenshot next to the score to see the overflow. **Check incomplete**
means there is no site verdict. Follow the recovery guidance before retrying.

Open **Compare runs** on a later completed report to inspect each change
and its screenshots. The picker offers earlier reports in your workspace
with the same URL, profile, text expectation and button check. Working page
and Broken page have different URLs. To compare a real fix, run the same
approved page again under a new key after the change.

## Connect an MCP client

For a standalone agent, use the [signed installation path](INSTALL.md).
[Build and qualification](RELEASE.md#build-and-check-the-standalone-clients)
are separate for each target. For this local installation, build from
the repository root and point an owner-side stdio host at
`scenarios/device-control/verification/bin/device-control-verification`.
Without flags the client connects to its private owner socket. Use
`--service` in standalone hosts to keep the client off that socket.

```sh
make -C scenarios/device-control verification-package
scenarios/device-control/verification/bin/device-control-verification --ready
```

Follow the [stdio handshake](INSTALL.md#connect-a-stdio-agent). Use
`tools/list` to discover the available operations. The following
`tools/call` parameters work after legacy initialization. With the
current protocol, also include the three per-request client fields in
`_meta`.

```json
{
  "name": "website-verification",
  "_meta": {"io.vrooli/idempotencyKey": "pickup-check-1"},
  "arguments": {
    "url": "fixture://healthy",
    "profile": "standard",
    "expect_text": "Ready",
    "interaction": {"click": "Show details", "expect_text": "Details"}
  }
}
```

`website-verification-result` takes the returned `id`. Include `viewport`
with `desktop` or `mobile` to read the verified image. Supply a stable key
for retries across client requests. Without an explicit key, the adapter
derives one from the RPC ID and a random per-process seed.

Use `website-verification-repeat` with a fresh key, the prior
`previous_id` and the same arguments under `input`. The comparison names
regressions and fixes per viewport and includes remediation for changed
checks. A JPEG digest change flags a visual difference for review. Only
failed checks affect the result. The workbench and API compare completed
reports within the same owner scope.

For a local rehearsal, start the adapter with `--service` and the
[loopback HTTPS configuration](INSTALL.md). The
`website-verification-quote` tool reads the staged price and available
browser slots. LPBS reads `GET /api/v1/verifications/capacity` using its
verification service identity. The no-store response has only `status`,
`slots` and `available`. It never reserves a slot or approves a site.
Busy and unavailable responses prevent the client from starting checkout.
The `--service --ready` probe reports the current quote and exits 2 if all
slots are occupied or the worker is unavailable. For a retry, use the
original private session, key, input and cap with a fresh CI output path.
The client asks LPBS for the original order before requesting a new quote.
Completed deliveries stay retrievable while a worker drains.
The default zero budget permits quotes and read-only retrieval with an
existing order file. An explicit `--max-sandbox-usd-minor` caps each
simulated checkout. The adapter binds a disposable buyer proof to each key
and normally keeps it in this process. For separate CI commands, use a
private, certificate-bound `--sandbox-session` file as described in
[the client guide](INSTALL.md#authorize-a-hosted-https-check). Set
`viewport` to `archive` to retrieve the self-contained ZIP.
Call `website-verification-accept` with `id` and `result_sha256` only after
review. Acceptance is separate from collecting a result.

### Reopen a browser order

On the loopback HTTPS checkout, **Save report ZIP** keeps the evidence.
Choose **Save access for later** only if you also need to retrieve that
order again. Its private file contains a plaintext bearer credential.
Anyone holding it can read or delete the report. Keep it out of chats,
source control, shared directories and build artifacts.

Use **Reopen a saved order** on the same checkout, or supply the file to
the installed client. Keep the directory private (0700) and the order
file owner-only (0600 on Linux or macOS, protected owner ACL on Windows). Use the original check input and the same trusted
certificate as the test listener.

```sh
"$HOME/.local/bin/device-control-verification" --service --sandbox-origin "$ORDER_TLS_URL" \
  --sandbox-ca "$ORDER_TLS_CA" --order-file "$PRIVATE/verification-order.json" \
  --ci "$PRIVATE/check.json" --out "$PRIVATE/recovered"
```

Omit `--ci` and `--out` to expose read-only MCP tools to the configured
host. Use `website-verification-order` first, then
`website-verification-result` with the returned report ID. A new retrieval
never creates an order. After deletion or expiry, HTTP 410 ends access.
Saved ZIPs remain under the buyer's control.

## Authorize a hosted website

A non-fixture LPBS check also requires a grant from the website. Request
`website-verification-site-challenge` with the exact URL, profile and
assertions. The authorized site administrator reviews the request and
serves only the returned `grant` object at its supplied `path`, using
`application/json` and no redirects. Use one host key across challenge,
`website-verification-preflight` and checkout. A retry keeps its key. A new
check or repeat needs another key and a fresh grant.

LPBS issues a one-hour grant. It contains a public, buyer-specific binding,
the request SHA-256, version and expiry. It carries no buyer proof or
service token. The verifier accepts at most 1,024 bytes, requires the full
45-second execution window before expiry and rejects grants lasting more
than 24 hours. Preflight does not launch a browser or reserve capacity.
Device Control independently checks the grant again for every fresh
execution. The grant, page and assets use the same pinned connection
destination during execution. Removing a grant stops fresh jobs.
The service's report and buyer ZIP retain the validated grant.

LPBS is the only service caller. Its requests use the
[shared binding contract](site.go). Send one `X-Verification-Owner` for
the buyer on every scoped operation, omitting it on capacity. For a site
preflight or hosted HTTPS job send `X-Verification-Site-Binding` as well.
The service role alone cannot select a report. The owner and exact site
binding must match.
Only configured origins can enter the per-process limits. One website
can occupy one hosted slot at a time. The worker allows up to 16 grant
reads per origin in a rolling minute, of which at most 12 can be preflight
probes. An origin throttle returns `origin_busy`. Service capacity and site
authorization remain separate. The private owner and built-in fixtures
need no hosted grant.

## Operate the worker

`fixture://healthy` and `fixture://broken` are always available to authorized
callers without DNS. The latter exercises console, network, accessibility and
layout defects. Give it the healthy expectations to exercise text and button
failures. The sample picker uses these two built-in pages.

For approved sites on the ordinary local worker, configure
`DEVICE_CONTROL_VERIFICATION_ORIGINS` with a
comma-separated list of exact lowercase HTTPS origins without paths, ports
or trailing slashes. An empty list disables external requests. Inputs exclude
credentials, queries and fragments. The broker permits anonymous same-origin
GETs on port 443, pins a public address for the run and refuses redirects,
local subnets, private addresses, cookies and caller headers. Sites requiring
other origins, stateful requests, downloads or authentication may produce
inconclusive evidence.

### Provision the worker

Use Linux x64, Bubblewrap with user, PID, mount and network namespaces,
`prlimit`, system libraries and fonts. Keep nested user namespaces enabled
for the dedicated host. The [pinned build](assets/assets.go) includes the
Chrome for Testing headless shell, Microsoft Playwright core, a native
Node binary, axe and UI Health's document geometry probe. Each browser runs in a
new isolated namespace.

For an interactive Device Control installation, provision the builder or
development user's private cache once. Install the UI and Playwright driver
dependencies first. This target uses the dependency gateway for the worker's
pinned Playwright core when absent. It fetches [size and SHA-256 pinned
archives](assets/stage/source.go) from Google, Node.js and Microsoft. It
reuses verified inputs on subsequent builds. No global tools change.

```sh
make -C scenarios/device-control verification-browser
```

For an offline builder, preinstall the reviewed dependencies including
`tools/verification-browser` and supply `BROWSER_ARCHIVES=/absolute/path`
to the same target. Use the original `chrome-headless-shell-linux64.zip`,
`node-v24.24.0-linux-x64.tar.gz` and `ffmpeg-linux.zip` files.
The provisioner verifies each archive before extraction. It stores the
immutable browser payload under
`$XDG_CACHE_HOME/vrooli/device-control/verification/<sha256>` (default
`~/.cache`). Run the development API as the provisioned user. Provision
before startup and before a [retained release](../bundle/README.md)
capture. Each retained variant includes the exact runtime. A missing or
changed payload closes admission. No listener downloads software or
substitutes a host interpreter.

For a dedicated verification host, follow the [worker-only build](DEDICATED.md#review-a-new-runtime).
That build uses just the Chrome and Node archives. It has no video encoder.

### Browser video

The interactive driver records VP9 WebM with Playwright's Linux x64
[FFmpeg archive](https://playwright.download.prss.microsoft.com/dbazure/download/playwright/builds/ffmpeg/1013/ffmpeg-linux.zip).
Build 1013 is 2,302,701 bytes with SHA-256
`ee986434d158f74fb5d9c5ff1092026ceedb63f324fe90b5be89460926b7b679`.
The [encoder verifier](assets/recording/recording.go) checks the driver
revision and the executable, license and notice separately. The source
cache is `$XDG_CACHE_HOME/vrooli/device-control/recording/<archive-sha256>/ffmpeg-1013`.
Only the driver child receives the parent of this directory as its
[Playwright registry](https://playwright.dev/docs/browsers#managing-browser-binaries).
There is no dependency on system FFmpeg for browser recording.

If an upgrade leaves the source encoder unavailable, ordinary browsing
continues. A video request reports the missing capability. Run
`make -C scenarios/device-control verification-browser` before restarting
Device Control through the lifecycle owner. If an existing cache fails
verification, preserve it for inspection and provision into a clean private
cache. Retained and desktop releases require the complete verified driver
at launch. Restore the approved release if a file is damaged.

To review an update, compare the installed driver's
`node_modules/playwright-core/browsers.json` with Playwright's
`install --dry-run chromium`. Verify the official archive and its contents,
update the pins and notices together, then record a private page and
[close the context](https://playwright.dev/docs/videos) before decoding the WebM.
Keep the encoder separate from the website verification runtime.

#### Distribution review

Keep `COPYING.LGPLv2.1` and [NOTICE](assets/recording/NOTICE) next to
`ffmpeg-linux`. Build 1013 reports FFmpeg n7.0.1, static linking,
libvpx 1.14.1 and zlib 1.3.1. Before external distribution, archive the
exact source of the shipped build, configuration, build scripts and any
patches. Record hashes and supply the corresponding source and any required
relinking materials alongside the release. Check that recipients can
retrieve and use them. The upstream tags in the notice identify review
inputs. They alone cannot establish a complete source delivery. Review the
[FFmpeg distribution checklist](https://ffmpeg.org/legal.html) and the
[LGPL terms](https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html)
with the release owner before approval.

### Desktop requirements

The Linux x86-64 app includes Node, the browser, Playwright, axe and the
layout measurement. The desktop launcher supplies an absolute
`PLAYWRIGHT_BROWSERS_PATH` ending in `managed-browser/runtime`. The API
checks that path against the package descriptor, driver and compiled runtime
pin. The driver child gets its own `driver/dist` registry for video.
A missing or altered package cannot fall back to a development cache.

The host supplies the following dependencies. Check them on the target
machine before relying on local verification.

- Bubblewrap at `/usr/bin/bwrap`, with unprivileged user, PID, mount and
  network namespaces, seccomp filters and `--disable-userns` support.
- `/usr/bin/prlimit` from util-linux, readable `/etc/fonts` and
  `/usr/share/fonts`, and the system libraries listed in
  `runtime/chrome-headless-shell-linux64/deb.deps` under the browser package.
- An executable package mount and a host policy that lets this user create
  the isolated job. The Ubuntu 24.04 x86-64 qualification used Bubblewrap
  0.9.0 and util-linux 2.39.3.

In **Runs**, choose **Check a local sample**. Run **Working page** with
the standard profile and interaction enabled.
Expect 14 passing checks and two screenshots. On a private owner connection
the installed client also offers `device-control-verification --ready` for
a quick fixture check. If a prerequisite is missing or the host denies
isolation, verification stays unavailable. Use a supported host without
weakening its sandbox policy.

### Execution and retention limits

See the [dedicated deployment review](DEDICATED.md) for the additional
checks, isolation, operator approvals and lease required by checkout.

| Limit | Per job |
| --- | --- |
| Total execution, including Chromium startup | 45 seconds |
| HTTP requests | 128 |
| Response body | 4 MiB per resource, 24 MiB delivered to Chromium |
| Evidence | One JPEG up to 1 MiB per viewport |
| Local owner images | Seven days from request admission |
| Checkout worker copy | Released after durable handoff, with a one-hour fallback on access |

Readiness waits for Chromium to start, run the isolated fixture and return
the evidence. A cold start uses the same execution budget as the checks.
If time runs out, the host stops the sandbox and the job is unavailable.

The local default admits two concurrent jobs per verification database.
Set `verification_local_slots` to 1 or 2 in the scenario configuration.
Set `verification_require_lease` to true to require a bounded activation
on a retained ordinary instance. The [checkout worker](DEDICATED.md)
requires a signed one-slot lease review and its own origin list. It has
no shared workspace database or local owner endpoints. Either viewport
profile consumes one slot. Missing or invalid activation keeps admission
closed.

SQLite stores the input fingerprint, requested URL, report and private
screenshots. Visible page content may be sensitive even when form controls
are masked. Use dedicated non-sensitive pages. Local owner receipts remain
after image expiry. For checkout, [worker erasure](DEDICATED.md#release-the-worker-copy)
and [buyer access](../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md)
have separate lifetimes. Save the ZIP before the expiry shown by checkout.

## Qualify the installed package in CI

On a provisioned builder, run from the repository root. Use a new private
output directory and keep these files out of public CI artifacts.

```sh
make -C scenarios/device-control verification-qualify OUT="$PWD/tmp/verification-qualification"
```

Scenario to Plugin composes the actual client, checks conformance and
rehearses installation offline. A second installation runs from a clean
temporary home outside the checkout. The owner test uses a real isolated
Chromium browser, a disposable TLS certificate and a test-only connection
to a local fixture. The URL in the examples identifies the synthetic
origin. No requests go to a public website or payment service.

Inspect `plugin.log`, `client.tar.gz` and `client.tar.gz.sha256` for the
locally composed package. The digest records these exact bytes. This
archive receives a detached, synthetic signature under `rehearsal/`.
[Release qualification](RELEASE.md) covers its exact trust scope, the
opt-in hosted journey and the steps still required before promotion.
`installed.log` records readiness and three checks of the same page.
`examples/baseline` passes 14 checks, `examples/candidate` has 12 planted
failures, and `examples/repair` fixes all 12. Each directory includes
`report.json` and two verified JPEGs. Read the latter two directories'
`comparison.json` alongside both sets of images. The installer refuses
altered binaries and CI refuses changed prior evidence. `integrity.log`
records refusal of the modified browser probe.

## Rehearse LPBS delivery

For a separate full checkout rehearsal, the LPBS qualification harness
provides a loopback HTTPS listener, disposable PostgreSQL and isolated
test peers. Run it only on a provisioned test host with container access.
From the repository root, use a private temporary binary.

```sh
cd scenarios/landing-page-business-suite/api/journeytest
fixture=$(mktemp -d)
GOWORK=off go test -c -tags lpbs_qualification -o "$fixture/orders" .
VROOLI_WEBSITE_ORDER_JOURNEY=1 VROOLI_VERIFICATION_JOURNEY_TLS_SITE=1 "$fixture/orders" \
  -test.run '^TestWebsiteVerificationOrderServer$' -test.timeout=5m -test.v
```

Copy `ORDER_TLS_URL` and `ORDER_TLS_CA` from the local output to the client
terminal. For the synthetic `https://example.com/release` check, use the
same assertions as the healthy fixture. Write only the returned grant JSON
under `ORDER_SITE_DIR` at the supplied relative path. The automated
[hosted qualification](RELEASE.md#run-the-candidate) does this for you.
Follow [the client guide](INSTALL.md) and leave the fixture's
standard input open while checking. Send EOF in the fixture terminal to
close its listeners, peers and test database. Remove the temporary binary
and directory. This test buys nothing and publishes nothing.

## Integrate a service

The authenticated LPBS service principal is
`landing-page-business-suite-verifications`, with exclusive audience
`scenario-authenticator:device-control` and sole scope
`device-control:verifications.run`. Keep the buyer credential inside LPBS.
Local reports stay in the operator's workspace. Each checkout buyer has a
separate partition, even when two buyers supply the same job key. A browser
cannot select a buyer or use a service-only endpoint by adding headers.
The dedicated listener requires pinned TLS and
`X-Verification-Isolation: dedicated-v1`. It exposes only capacity,
preflight, submission, report, evidence and erasure. Its order key must be
`service-order:<order UUID>:job:<job UUID>`. The ordinary instance
rejects dedicated requests. Listing and comparison stay on the ordinary
instance.

| Method | Resource | Behavior |
| --- | --- | --- |
| GET | `/api/v1/verifications/capacity` | Service only. Read the current worker slots without reserving one. |
| POST | `/api/v1/verifications/preflight` | Service only. Send the exact HTTPS request and its site binding to check eligibility. |
| POST | `/api/v1/verifications` | Send the tool arguments as JSON and one `Idempotency-Key` header. |
| DELETE | `/api/v1/verifications` | Service only. [Erase one worker copy](DEDICATED.md#release-the-worker-copy) with the original buyer partition and order key. |
| GET | `/api/v1/verifications` | Read the newest 25 reports. Pass `?cursor=` with the previous `next_cursor` for older pages. |
| GET | `/api/v1/verifications/{id}` | Read a report with checks, usage and image digests. |
| GET | `/api/v1/verifications/{id}/compare/{previous}` | Compare two completed reports in time order with identical URL, profile and assertions. |
| GET | `/api/v1/verifications/{id}/evidence/{viewport}` | Retrieve one private JPEG while retained. |

An accepted request returns HTTP 200 on completion. Repeating the same key
and input recovers the result or HTTP 202 while it runs. Changed input returns
409 and a saturated worker pool returns 429. During drain, capacity reports
`unavailable` with zero slots, site preflight reports `worker_unavailable`
and new jobs return 503. Recover an interrupted job by
reading its original receipt. A stale run becomes unavailable and never
re-executes automatically.

The [shared Go contract](contract.go) and [receipt validator](receipt.go)
bind checkout to the original input and complete evidence. The buyer ZIP
contains `report.json` and relative `evidence/{viewport}.jpg` paths. Complete
defect reports qualify for delivery. Incomplete results do not.
