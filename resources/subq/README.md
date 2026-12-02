# SubQ Resource

Hosted SubQ Savant long-context models exposed through OpenAI-compatible chat
completions and model endpoints.

## Intent

- Resource ID: `subq`
- Category: `hosted-service`
- Driver: `cloud-api`
- Portability tier: `full`

## Architecture

- `resource.json` owns endpoint, credential, health, environment export, and
  lifecycle metadata.
- `model-policy.json` is the single source of truth for concrete SubQ model ids
  and roles.
- `cli/` is a thin adapter over `resources/internal/aiproviderapp` and
  `packages/ai-provider-go`.
- SubQ is an explicitly selected provider. It is not added to OpenCode's default
  tier order or to any default Gateway route.

## Models

| Model | Context | Input | Output | Notes |
|---|---:|---|---|---|
| `subq-savant-1.4` | 4M | Text + image | $0.10 / $0.50 per 1M | Preview; reasons before answering |
| `subq-savant-latest` | 4M | Text + image | $0.10 / $0.50 per 1M | Moving alias for the newest Savant |

Savant always reasons before answering and fixes `temperature` at `1`. Omit the
temperature rather than sending another value. Reasoning tokens are billed as
output tokens and can consume a small `max_tokens` before any visible text is
produced; leave a generous output budget.

The public Chat Completions base URL is `https://api.subq.ai/v1`.

## Usage

```bash
vrooli resource install subq
resource-subq status
resource-subq policy roles --json
resource-subq policy resolve --role code.default --field model
echo "Explain this repository" | resource-subq generate --role code.default --json
resource-subq list-models --json
```

Credentials are provisioned through the credential authority, never argv:

```bash
resource-subq configure
vrooli credentials provision --identity vrooli/subq --field api-key
```

## OpenCode

After the key is provisioned, make SubQ the explicit OpenCode provider:

```bash
OPENCODE_PROVIDER=subq resource-opencode config ensure
```

`opencode.json` then gets a `subq` provider block and the `subq` model ids are
selectable. Without `OPENCODE_PROVIDER=subq`, OpenCode's normal tier order is
unchanged; the provider block is still projected when a key is present.

## Notes

- Concrete model slugs live only in `model-policy.json`.
- SubQ's provider terms are recorded as `proposed`. Own-account use is permitted;
  Gateway, hosted, or Vrooli-funded use requires the operator's terms review and
  a Notification Hub-backed decision before a route is eligible.
- Re-verify model IDs, context, and pricing against the live `/models` catalog
  and SubQ docs before promotion.
