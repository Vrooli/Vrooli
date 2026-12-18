# Page audit and scheduled recheck

An audit records the response for one URL after redirects. It reads raw HTML and HTTP headers. Reported findings have stable codes, and browser performance, crawler access, index coverage and organic traffic require their own data sources. The `depth` field remains accepted for older clients and has no effect.

## Establish the expected visibility

- **Preview** requires a global `noindex` meta directive or response header. Use a private network or authentication to protect content. The absence of an explicit canonical and TLS on a loopback URL are acceptable here.
- **Public** requires HTTPS, a final HTTP 200 HTML response, a nonempty title and description, a viewport declaration, exactly one canonical matching the final URL, and no observed `noindex`. Both profiles check missing image alt attributes. A decorative image can have an empty alt attribute.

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

Use `scripts/check-private-release.py --manifest RELEASE.json --profile preview --origin http://127.0.0.1:PORT --output RECEIPT.json` to check required action links, protected preview metadata, and response digests across a manifest. The manifest provides `schema_version: 1` and a `routes` list with one origin-relative `path` per entry. Add `required_actions` for exact verified links including query or fragment, and `forbidden_action_paths` for routes with restricted actions. Browser acceptance checks cover interactions beyond those linked targets.

The `public` profile is a production-shaped loopback rehearsal for HTTPS, self-canonical, robots and a flat sitemap. Supply a local fixture CA with `--certificate` when needed. Use a fresh output path for every receipt. The checker enforces a literal loopback origin and refuses redirects. Live indexing remains a provider observation.
