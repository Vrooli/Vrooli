# Public capture, page audits and scheduled rechecks

## Capture a public page

Open **Checks** on a public project. The API records a new observation under the signed-in workspace and unchanged project revision. Capture accepts a public HTTP or HTTPS page on a standard port. Use the final page address. A redirect stops the source check so you can review the new destination. Public access must be enabled for Device Control and for investigation in Settings. No authenticated browser, provider key or model participates.

`POST /api/capture` takes `projectId` and `url`. Optional `marker` requires text in the filtered browser document. Set `refresh` to true for a fresh read. Otherwise a successful observation for the same actor, project and address may be reused for two minutes. Concurrent reads of the same origin return 429. Send an `html` string up to 2 MiB instead for an offline import. Imports carry no live visitor or HTTP evidence. An external publisher URL can be checked without changing the project’s own history.

For the project address, the server appends a capture record. A browser cannot write records of this kind directly. Earlier observations stay available when a refresh is incomplete. The API keeps recent source documents in memory for private repair under the [capture limits](../internal/PERFORMANCE.md). Recapture after expiration or restart. Project history receives metadata, check results, a bounded link list (limit 128) and redacted JPEG thumbnails. Keep the project private. Review evidence before sharing since public pages may contain personal information.

| Evidence | What it establishes |
|---|---|
| Source | A bounded HTML response, its digest, and raw metadata. Public DNS answers are checked before connecting to an approved address. Title or image declarations alone do not establish search appearance or image availability. |
| Desktop and phone | Anonymous Device Control views at 1440 × 900 and 390 × 844. Each carries a timestamp, digest of the filtered document, status, counts of canonical and structured data tags before filtering, and a thumbnail when available. A verified capture can still contain failed checks. |
| Section links | A separate public page exercises the first visible fragment links per width (limit 8). Desktop uses Enter and mobile uses touch emulation. The destination path, query, fragment and target visibility have to agree on both views. Links outside the bounded probe remain unknown. No forms, purchases or customer messages are exercised. |
| Partial | A privacy block, incomplete browser lens, unexpected page or missing evidence prevents verification. Keep the previous evidence and retry or import a private document. An unavailable browser view cannot establish a public outage. |

Capture uses the private Device Control client. It checks the artifact digests against the returned manifest and requests cleanup of external ephemeral bundles, including on cancellation after a manifest is available. An unavailable screenshot never triggers a retry on a more privileged browser.

## Repeat the checks

Run `go test . ./internal/capture` in `scenarios/seo-optimizer/api`. For a live public check, set `SEO_CAPTURE_LIVE_URL` to the final public address and run `go test . -run TestPublicCaptureLive -count=1 -v`. The live check expects complete evidence at both sizes. The independent browser fixtures in Device Control run with `pnpm exec jest --config jest.integration.config.js --runInBand tests/integration/visitor-navigation.test.ts` in its Playwright driver, with `CHROMIUM_BIN` set to Chromium when needed.

## Compatibility audit

An audit records the response for the requested URL after redirects. It reads raw HTML and HTTP headers. Reported findings have stable codes, and browser performance, crawler access, index coverage and organic traffic require their own data sources. The `depth` field remains accepted for older clients and has no effect.

## Establish the expected visibility

- **Preview** requires a global `noindex` meta directive or response header. Use a private network or authentication to protect content. The absence of an explicit canonical and TLS on a loopback URL are acceptable here.
- **Public** requires HTTPS, a final HTTP 200 HTML response, a nonempty title and description, a viewport declaration, exactly one canonical matching the final URL, and no observed `noindex`. Both profiles flag missing image alt attributes and fragment destinations broken by a different document base. The response includes the original reference, resolved destination and document base in `content_audit.actions`. A decorative image can have an empty alt attribute.

The gate is a Vrooli release convention. It records HTTP and page signals. A public pass still requires a browser check, robots.txt and sitemap verification, and a Search Console observation after publication. For a redirected public target, inspect the recorded final URL and audit the canonical separately.

## Run and schedule

From the repository root, use the scenario-owned script. It discovers the live API port via `vrooli scenario port`. Supply `--api-port` for a named variant. For a portable schedule across shells, make `vrooli` available on the user systemd manager's PATH or supply the current port.

```bash
seo_tool=scenarios/seo-optimizer/scripts/audit-recheck.py
"$seo_tool" capture http://127.0.0.1:18971/ \
  --profile preview --output /absolute/evidence/bundle-baseline.json

"$seo_tool" schedule http://127.0.0.1:18971/ \
  --profile preview --baseline /absolute/evidence/bundle-baseline.json \
  --after 15s --unit bundle-15s --output /absolute/evidence/bundle-recheck.json

systemctl --user show seo-recheck-bundle-15s.timer \
  -p ActiveState -p LastTriggerUSec -p NextElapseUSecMonotonic
journalctl --user -u seo-recheck-bundle-15s.service --no-pager -o short-iso
```

Treat registration and execution as separate receipts. Save the timer state at registration, then require the service journal and the audit JSON. The JSON includes the unit name, systemd invocation ID when present, observed target, structured observations, SHA-256 of the received page body, timestamps, gate outcome, and issue codes. Compare the body digest to the exact served file for an immutable build that serves bytes unchanged. A baseline adds a SHA-256 pin and added, resolved, and unchanged findings. A stale or unavailable fetch produces a failure receipt without claiming the old defects were resolved. Existing receipts are immutable to the command; each scheduled run needs a distinct unit name and output path.

A timer is a one-shot owned by the Linux user systemd manager. It can outlive the initiating process, and it is transient across a reboot. Inspect the expected due time after interruption and reschedule a missed check with a fresh output path. To cancel a pending check, use `systemctl --user stop seo-recheck-bundle-15s.timer`. Recording and scheduling read-only audits does not submit URLs or change a search property.

## Interpret findings

| Observation | Check and action |
|---|---|
| Missing title, description, viewport or alt | Check the raw response first, repair the owning template or offer record, then collect a new receipt. Review accessible names in a rendered browser. |
| Noindex on a public target | Inspect raw HTML and HTTP headers, including crawler-specific directives, and confirm which deployment emitted them. Private previews should retain global noindex. |
| Invalid, competing or external canonical | Verify the owner’s approved hostname, path and redirect chain. Bring HTML, sitemap and internal paths into agreement. |
| 4xx, 5xx or non-HTML | Verify final status, redirect and deployment logs. A failed fetch cannot establish recovery. |
| Score change | Inspect issue code changes. The score is a rule-based audit diagnostic. Measure performance with a browser and indexing with provider evidence. |

## Rehearse a storefront release profile on loopback

Use `scripts/check-private-release.py --manifest RELEASE.json --profile preview --origin http://127.0.0.1:PORT --output RECEIPT.json` to check required action links, protected preview metadata, and response digests across a manifest. The manifest provides `schema_version: 1` and a `routes` list with one origin-relative `path` per entry. Add `required_actions` for exact verified links including query or fragment, and `forbidden_action_paths` for routes with restricted actions. The checker resolves links against the first applicable document base. It records an observed target only when the full path, query and fragment agree. Browser acceptance checks cover interactions beyond those linked targets.

The `public` profile is a production-shaped loopback rehearsal for HTTPS, self-canonical, robots and a flat sitemap. Supply a local fixture CA with `--certificate` when needed. Use a fresh output path for every receipt. The checker enforces a literal loopback origin and refuses redirects. Live indexing remains a provider observation.

A public capture also inspects the declared Open Graph image with the bounded public-address reader. Trace checks the actual PNG or JPEG, declared media type, dimensions and 5 MiB limit. A missing address, a confirmed missing resource and an unavailable origin produce different observations. The preview includes the measured digest and a thumbnail where supported. Saved HTML never triggers a network request.

A release assessment still requires its own immutable deployment identity, owner-approved offer, route inventory and retained image bytes. See [Public page checks](../public-page-checks.md).
