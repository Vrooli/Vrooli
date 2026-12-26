# Prose Resource

Slashy's Prose writing model behind an OpenAI-compatible chat completions API.

## Intent

- Resource ID: `prose`
- Category: `hosted-service`
- Driver: `cloud-api`
- Provider family: `openai-compatible`
- Default role: `write.human`

Prose is a writing model, not a general-purpose agent. It is strongest on
reader-facing English short-form prose: cold emails, posts, social copy,
marketing drafts, agent replies, and humanizing rewrites. The public provider
documentation says it is not built for long-form fiction, non-English writing,
tools, images, or audio.

## Use Cases

- Route prose-studio's human-voice lane through a model trained for natural
  writing rather than general assistant prose.
- Humanize or rewrite drafts while keeping facts and structure.
- Generate short-form reader-facing copy where a generic chat model sounds
  stilted.

## Contract

- Endpoint: `https://api.slashy.com/v1`
- Model: `echo`
- Credential: `vrooli/prose` field `api-key`, injected as `PROSE_API_KEY`
- Context: 262,144 tokens
- Supported request parameters: text messages, `max_tokens`,
  `max_completion_tokens`, `temperature`, `top_p`, `min_p`, penalties, `seed`,
  `stop`, `response_format` (`text`, `json_object`, `json_schema`), `stream`,
  and Prose's `references` extension.
- Unsupported: tools/function calling, logprobs, image or audio content,
  `n > 1`.

The concrete model lives only in [`model-policy.json`](model-policy.json).
Consumers resolve a role through `resource-prose policy resolve --role <role>`.

## Usage

```bash
# Validate or install the resource contract
vrooli resource validate prose
vrooli resource install prose

# Provision the key through the credential authority (prompts securely)
vrooli credentials provision --identity vrooli/prose --field api-key

# Inspect roles and models
resource-prose policy roles --json
resource-prose policy resolve --role write.human --json
resource-prose list-models --json

# Generate a draft through a role
resource-prose generate --role write.human --prompt "Write a short email asking Sam whether Thursday works."

# Check resolved runtime state without printing the key
resource-prose show-config --json
```

## Qualification while access is waitlisted

An unconfigured Prose key is not a broken route. AI Gateway reports the
candidate as unconfigured and continues the `write.human` walk to its general
hosted and local prose fallbacks. Prose Studio's short-form default therefore
still works, and its recorded comparison harness shows which provider actually
served each side:

```bash
AI_GATEWAY_URL="http://localhost:$(vrooli scenario port ai-gateway API_PORT)" \
  scenarios/prose-studio/evals/run-human-voice-compare.sh
```

The run is a fallback comparison until every `write.human` row records
`provider: prose`. Do not claim Prose is the measured default before then.

## Notes

- A Slashy key starts with `slsh_live_`. Keys are shown once and expire one
  year after creation.
- Requests from a browser (`Origin` header) are refused. Only server-side
  callers may use the key.
- Rate limits are 60 requests/minute per key and 4 concurrent requests per
  person; a 429 carries `Retry-After`.
- Prose is prepaid. A `402 insufficient_credits` response means the account
  balance is exhausted.
