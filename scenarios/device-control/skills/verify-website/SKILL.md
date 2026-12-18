---
name: "verify-website"
description: "Verify one approved website in Chromium. Test desktop and mobile layout, visible text, one button, console and network errors, and automated accessibility checks. Retrieve a private report and screenshots through Device Control or MCP."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["website", "verification", "chromium", "mobile", "accessibility", "screenshot", "mcp"]
  icon: "check"
  status: "active"
  requires:
    scenarios: []
    commands: []
  revision: 6
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-17T00:00:00Z"
  origin:
    kind: "authored"
---

## Verify one anonymous page

[S0] Choose an approved, non-sensitive page the requester may test. Use a
fresh request key for a new release and reuse it only to recover the same
check. Screenshots may show visible page data. Never provide credentials.
Use a separate authorized workflow for logins, forms and consequential clicks.

[S0] Discover tools with `tools/list`. A standalone host loads the
[verified plugin](../../verification/INSTALL.md) for its own OS and CPU.
Its command uses `--service`. Never drop that flag to bypass missing service
configuration. The local operator can use Device Control directly.

| What you need | What to do |
| --- | --- |
| An existing order | Call `website-verification-order` with no arguments. Keep the buyer proof in the host's private file. |
| Price or capacity | Call `website-verification-quote`. A quote reserves no slot. Stop if only retrieval is authorized. |
| A fresh check | Use `website-verification` with a new host key. A service requires a rehearsal budget or one approved wallet handoff. |
| A release gate | Run the [CI check](../../verification/INSTALL.md#gate-a-build). Keep evidence for exit 1. Treat exit 2 as inconclusive. |

[S0] When the host advertises `website-verification-x402-challenge`,
use only the [host-approved check](../../verification/INSTALL.md#buy-one-verification-with-x402).
After site preflight, this tool prepares a wallet request with no payment.
The host handles wallet approval outside MCP. Only an explicitly configured
`website-verification` call can spend it. Never accept a signature, payer,
recipient, cap or file path through chat. Recover an interrupted purchase
with `website-verification-order` before any retry. Every new paid check
needs its own plan and approval. A failed page can still incur the price
of a complete report.

[S1] Try this fixture on the isolated worker. Standard checks desktop
and mobile emulation. Quick checks desktop alone.

```json
{"url":"fixture://healthy","profile":"standard","expect_text":"Ready","interaction":{"click":"Show details","expect_text":"Details"}}
```

Use one exact accessible button name that reveals new exact text. Omit the
interaction unless it is read-only. Never request buyer credentials in chat.

[S0] For hosted HTTPS, use `website-verification-site-challenge` with the
exact request. A site owner may serve only its public `grant` at the
returned path for the authorized check. Keep one host-supplied key across
challenge, `website-verification-preflight` and checkout. Proceed only on
`ready`. Use a new grant for each repeat. The private owner and built-in
fixtures need no site file. Keep all session files out of chat.

[S1] Read each failure. Call `website-verification-result` with the returned
`id` and `viewport` set to `desktop` or `mobile` for the matching JPEG.
For a new release, call `website-verification-repeat` with `previous_id`
and the same request under `input`. Check the comparison for regressions
and fixes, then cite the relevant viewport and report ID. A screenshot
change alone is not a failed check.

The optional local CLI can run the same fixture.

```sh
device-control verify website fixture://healthy --profile standard --expect Ready --click 'Show details' --then Details --key pickup-check-1 --json
device-control verify get "$id" --json
device-control verify evidence "$id" --viewport mobile --out mobile.jpg
```

## Troubleshooting & Edge Cases

- [S1] A failed check exits nonzero and still returns JSON and evidence.
  Use `fixture://broken` to exercise this path.
- [S1] For `running`, read the existing ID. After a dropped response, repeat
  the same input and key. Use `device-control verify list --json` for history.
- [S0] Treat `unavailable` as inconclusive. Check the reason and restore the
  dependency or access before a fresh run. Never bypass origin restrictions.
- [S0] Limit a passing claim to the measured viewports and checks. Report any
  incomplete axe cases separately. Mobile emulation supplies no physical-device proof.
