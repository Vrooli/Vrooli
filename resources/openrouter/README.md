# OpenRouter Resource

Hosted OpenRouter API gateway for access to multiple upstream model providers through one endpoint.

## Intent

- Resource ID: `openrouter`
- Category: `hosted-service`
- Driver: `cloud-api`
- Portability tier: `full`

## Use Cases

- Route scenario traffic across multiple hosted model providers behind one API.
- Compare or switch models without rewriting every scenario client.
- Add fallback and provider diversity for AI-powered workflows.

## Architecture

This resource now follows the updated `cloud-api` structure.

- `resource.json` is the declarative authority for endpoint, credentials, exports, health, and freshness metadata.
- `cli/` is the thin binary entrypoint and delegated command wiring surface.
- `cli/internal/` is the default home for OpenRouter-specific Go logic when the manifest and shared control plane are not enough.

The intended escalation path is:

1. express behavior in `resource.json`
2. rely on the shared `vrooli resource ...` control plane
3. add OpenRouter-specific Go code under `cli/internal/...` only where specialization is real
4. add custom CLI commands only when the resource truly needs resource-local operator actions beyond the standard lifecycle surface

Current internal package boundaries:

- `cli/internal/config`: endpoint and provider configuration helpers
- `cli/internal/auth`: credential resolution and redaction helpers
- `cli/internal/health`: provider-safe connectivity and generation helpers
- `cli/internal/env`: environment, path, and defaults helpers
- `cli/internal/app`: native operator commands over the internal Go packages

## Usage

```bash
# Install or validate the resource contract
vrooli resource install openrouter

# Check status through the shared control plane
resource-openrouter status

# List available models
resource-openrouter list-models
resource-openrouter content models --json --limit 20

# Resolve a model ROLE to a concrete model (the only model-selection authority)
resource-openrouter policy resolve --role chat.default --json
resource-openrouter policy resolve --role image.generate.logo --field model
resource-openrouter policy roles
resource-openrouter policy models
resource-openrouter policy constraints --json

# Generate a response (model is selected by ROLE via policy, not a slug)
resource-openrouter generate "Summarize OpenRouter routing in one paragraph"
echo "Explain tool routing simply" | resource-openrouter generate --role chat.small
resource-openrouter generate --role chat.quality --max-tokens 640 --prompt-file ./prompt.txt
# --model is an explicit advanced override; prefer --role.

# Gateway's normalized image envelope is opt-in; the default remains raw provider JSON.
resource-openrouter images generate --result-format gateway-v1 --prompt "A blue circle"
# Cap one request at $0.25; the provider reservation is bounded to fit.
resource-openrouter images generate --role image.edit.identity --max-cost-usd 0.25 --input-file ./in.png --prompt "add a hat"

# Multimodal requests use the standard-input JSON envelope; image bytes are
# kept out of argv and logs.
resource-openrouter generate --role image.generate.logo --input-json-stdin --json <<'JSON'
{"prompt":"Describe this image briefly.","images":[{"media_type":"image/png","data_b64":"...base64..."}]}
JSON

# Store credentials through Credential Authority. The key is read from stdin,
# never accepted as a command argument.
read -rsp "OpenRouter API key: " openrouter_key
printf '\n'
printf '%s' "$openrouter_key" | resource-openrouter configure
unset openrouter_key

# Show resolved runtime configuration (default role + resolved model)
resource-openrouter show-config --json
```

## Model Role Policy

`images generate` defaults to the raw OpenRouter response. The optional
`--result-format gateway-v1` emits schema version 1 with one normalized image
(`data_b64`, `media_type`) and includes `actual_cost_usd` only when the provider
returns a finite, nonnegative numeric `usage.cost`. An explicit zero is known;
missing or malformed accounting is unknown and does not discard valid image
bytes. `--json` controls CLI output formatting and does not select this envelope.

### Image spend bound

OpenRouter reserves a request's worst-case cost before it runs, and for
token-priced image models that is several dollars (for `google/gemini-3-pro-image`,
32768 tokens at $0.00012, about $3.93) although a real 1K/2K image costs about
$0.14. The images endpoint takes no cost or token bound (unknown fields are
dropped), so a bounded request is sent through chat completions with image
modalities, where `max_tokens` is enforced, and the reply is normalized back to
the images shape. The bound is the role's `request_defaults.max_tokens`, lowered
to what `--max-cost-usd` buys at the model's current `image_output` price (read
from the model's endpoint metadata, highest endpoint price). A model that cannot
take a bound (images-endpoint only) is refused under `--max-cost-usd` unless its
own worst case already fits; with no ceiling and no role bound the request is
sent as before. A refusal reports the provider's `limit_source`/`reason` and the
reservation that was requested, so "request too large" is distinguishable from
"key or account limit".

OpenRouter is the **policy authority** for model selection. Concrete OpenRouter
model slugs live in exactly one place — [`model-policy.json`](model-policy.json).
Scenarios and resources declare the **roles** they need and resolve them through
`resource-openrouter policy resolve`; they never hard-code a provider slug or an
`OPENROUTER_*_MODEL` env default (enforced by the `openrouter_policy_facts`
repo-contract check).

- A **role** describes intent + capability (e.g. `chat.default`, `agent.tools`,
  `image.generate.logo`, `image.edit.identity`), an **endpoint** family (`chat`
  or `images`), and bounded **request defaults**.
- The policy carries the concrete default model plus an ordered **fallbacks**
  list and per-model capabilities/modalities/pricing metadata.
- Scenarios declare needed roles in `service.json` under
  `dependencies.resources.openrouter.model_roles`. At scenario start,
  `resource-openrouter ensure --config-base64 <json>` validates every declared
  role against the policy (it never downloads anything — OpenRouter is cloud
  hosted) and best-effort checks the live catalog.
- To change a model, edit `model-policy.json` (the single update point) — never a
  consumer.

The control plane resolves `vrooli/openrouter:api-key` and injects
`OPENROUTER_API_KEY` only into the resource process. `configure` provisions
through Credential Authority from stdin. The resource does not read or write
user credential files or manage secret storage.

## Notes

- This is a cloud API resource, not a local runtime owner.
- Keep `cli/main.go` thin. Do not move provider logic into CLI wiring.
- Keep endpoint, credential, and health expectations declarative in `resource.json` whenever possible.
- `generate`, `list-models`, and `content models` are now native Go commands, not retained shell wrappers.
- Use [docs/OPERATIONS.md](docs/OPERATIONS.md) as the architecture boundary for future migrations.
## Maturity

M4 (2026-08-05): lifecycle, health, platform gates, and Go CLI test evidence are covered by the fleet contract.
