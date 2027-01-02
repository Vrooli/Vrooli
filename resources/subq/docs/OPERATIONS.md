# Operations

`subq` is a `cloud-api` resource.

## Boundaries

- `resource.json` owns endpoint, credential, export, lifecycle, and health metadata.
- `model-policy.json` owns role and concrete model selection.
- `cli/` owns only provider identity and wiring over `resources/internal/aiproviderapp`.
- AI Gateway owns routing across providers; this resource owns only its own
  credentials, endpoint, and policy.
- OpenCode owns harness provider projection; this resource only answers the
  policy/model catalog questions OpenCode asks.

## Required surfaces

- `policy roles|resolve|models|constraints`
- `ensure --config-base64`
- `generate --role <role>`
- `list-models`
- `show-config`
- `configure`

## Failure handling

Provider failures are emitted as typed `VROOLI_PROVIDER_ERROR` stderr lines
from the shared `ai-provider-go/providererror` package, preserving HTTP status
and `Retry-After`.

SubQ returns OpenAI-compatible error objects. A missing or invalid key is
`invalid_api_key`; exhausted credit is `insufficient_credits`; a restricted
parameter (for example, a temperature other than `1`) is `unsupported_value`.
