# LPBS Metered Inference

The LPBS Metered Inference provides centralized AI access with credit management for all Vrooli applications. It receives AI requests, atomically checks and charges credits, resolves the OpenRouter credential from the shared credential authority, calls the provider, and returns responses. LPBS owns entitlement and credit accounting; it does not own a second OpenRouter API-key setting.

## Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         REQUEST FLOW                                         │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│  BAS (or other app)                                                          │
│       │                                                                      │
│       ├─► User provides API key? ─► YES ─► BYOK Provider ─► OpenRouter      │
│       │                                    (no credits)       directly       │
│       │                                                                      │
│       └─► NO ─► VrooliProvider ─► LPBS Metered Inference                           │
│                                        │                                     │
│                                        ├─► Check user auth (JWT)            │
│                                        ├─► Check credits (atomic)           │
│                                        ├─► Resolve vrooli/openrouter        │
│                                        ├─► Call OpenRouter                  │
│                                        ├─► Charge credits                   │
│                                        └─► Return response (stream/full)    │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘
```

OpenRouter is configured through the `resource-openrouter` credential
authority entry (`vrooli/openrouter`, `api-key`). The LPBS administrator API
key table is not consulted by metered inference. This keeps provider
credentials with the resource owner while LPBS remains the server-authorized
metering owner.

## Hosted batch recovery

The prepared speech route uses the shared `lpbsbatch` wire contract.
Transcription counts complete 16 kHz mono PCM16 samples. Preset synthesis
counts Unicode scalars and returns canonical 24 kHz mono PCM16 WAV. The
capability owner supplies the allowed presets, pricing, and delivery policy.

The LPBS process runs recovery for durable prepared-result batch operations
on startup and once a minute. The worker uses the primary database and the
process's funding mode. It settles committed acknowledgements, completes
releases, and clears expired prepared media. It uses measurements already
stored with the delivery, so recovery needs no supplier request. Shutdown
cancels the active pass before closing the database. Each pass has a
15-second deadline and can claim up to eight pages of 100 deliveries. Busy
delivery rows and timed-out attempts remain eligible on a later pass.
Each page has a 20-second database claim shared by all LPBS replicas.
Completing a page or shutting down releases its claim. If the process is
lost or a row stays locked during cleanup, the claim expires on its own.
During an upgrade, replica startup serializes schema reconciliation on
the target PostgreSQL schema before recovery starts.
The `batch_recovery_pass` log records claims, attempts, failures and whether
the pass reached the page limit. The worker logs `batch_recovery_pass_failed`
on error and retries on the next tick.

## API Endpoints

### POST /api/v1/ai/inference

Owner-scoped non-streaming inference for a scenario caller. Requests require
the signed-in user's `Authorization` token and a separate verified scenario
principal in `X-Vrooli-Credit-Caller-Authorization`. LPBS checks account
membership and the generated role-owner registry before it reserves credits or
contacts the provider. `author.generator` is owned by `web-console`; the
server supplies its app and feature scope from that registry. Caller-provided
`app_bundle_key` and `operation` metadata do not grant that scope.

```http
POST /api/v1/ai/inference
Authorization: Bearer <user-session>
X-Vrooli-Credit-Caller-Authorization: Bearer <signed-scenario-principal>
Content-Type: application/json
```

```json
{
  "role": "author.generator",
  "business_account_id": "acct-selected-by-user",
  "messages": [{"role": "user", "content": "Summarize this change."}],
  "metadata": {"gateway_root_operation_id": "7deea55f-4a8d-42a5-9711-827acf3fac77"}
}
```

The account field may be omitted when LPBS can resolve the signed-in user's
default account. The server validates membership either way. Do not send a
`model`; the role selects the server-owned model and pricing policy. Generate a
bounded root operation ID for each logical operation and keep it with the
caller result. LPBS binds the account reservation to this key and refuses a
replay before provider dispatch. If the provider outcome is uncertain, LPBS
tries to retain the reservation and returns the original root ID in
`X-Vrooli-Root-Operation-ID`; a retention failure is also an explicit error.
The account usage summary reports aggregate reserved credits, not root-specific
recovery state. Preserve the root ID and reconcile with the reservation owner
before starting a new operation. A new ID is a new billable attempt, not a
retry of the uncertain one.

### POST /api/v1/ai/chat

Non-streaming chat completion.

**Authentication:** Required (User JWT in `Authorization: Bearer <token>` header)

**Request:**
```json
{
  "model": "openai/gpt-4o-mini",
  "messages": [
    {"role": "system", "content": "You are a helpful assistant."},
    {"role": "user", "content": "Hello!"}
  ],
  "max_tokens": 1000,
  "metadata": {
    "app_bundle_key": "browser-automation-studio",
    "operation": "ai.analysis"
  }
}
```

**Response:**
```json
{
  "id": "chatcmpl-abc123",
  "model": "openai/gpt-4o-mini",
  "content": "Hello! How can I help you today?",
  "prompt_tokens": 15,
  "completion_tokens": 10,
  "total_tokens": 25,
  "credits_charged": 150000,
  "finish_reason": "stop"
}
```

### POST /api/v1/ai/stream

Streaming chat completion via Server-Sent Events (SSE).

**Authentication:** Required (User JWT)

**Request:** Same as `/api/v1/ai/chat`

**Response:** Server-Sent Events stream

### POST /api/v1/ai/inference-stream

Account-scoped, role-based streaming for callers that must meter against a
selected LPBS business account. The authenticated user must be a member of the
requested `business_account_id`; the server resolves the account subscription
and reserves against that account's `ai_credits` limit. The response uses the
same LPBS SSE event format as `/stream`. Requests may include tool declarations
and prior assistant tool calls. Tool-call deltas are returned as structured
stream events; they are not flattened into assistant text.

The `code.default` role currently resolves to the server-priced
`openai/gpt-4o-mini` policy. Callers cannot choose a different account model by
placing a model name in the request. Provider tool-call support and measured
settlement have fixture coverage. This protocol support alone does not qualify
or advertise a paid coding-agent route; the calling harness must also bind an
actual selected account, session, cancellation path, and accounting result.

Authenticated callers can read the same account's current usage and pending
holds with `GET /api/v1/usage/business-account-summary?business_account_id=…`.
The endpoint resolves membership and subscription server-side; a caller cannot
select a tier or bill a different account by editing the response request.

Browser inference binds the authenticated Gateway operation to an LPBS browser
session reservation and an AM run/grant plus opaque BAS evidence reference.
Caller-supplied `browser_usage` counters are rejected; LPBS accepts minutes,
actions, and bytes only from the BAS verifier after the signed session closes.
The verified browser counters and the provider, model, token counts, provider
cost, and settled credits are recorded on the same immutable reservation and
`business_account_usage_events` receipt. Browser time is attributed on that
existing credit receipt and does not create a second wallet or charge.

An authenticated business-account member can retrieve that final receipt with
`GET /api/v1/usage/business-accounts/{reservationID}/browser-receipt?business_account_id=…`.
The route returns the reservation status, session-level token and browser-time
totals, plus each settled Gateway child with its actual provider, model, token
counts, cost, and credits. It returns 404
for an unknown reservation or one owned by another account, and does not expose
the AM grant, raw BAS proof, run ID, or session ID. A pending receipt reports
its status until proof-verified close completes; clients should refresh the
same reservation instead of constructing a second receipt or charge.

```
data: {"type":"chunk","content":"Hello"}

data: {"type":"chunk","content":"! How can"}

data: {"type":"chunk","content":" I help you?"}

data: {"type":"done","usage":{"prompt_tokens":15,"completion_tokens":10,"total_tokens":25,"credits_charged":150000}}
```

**Event Types:**
- `chunk`: Contains partial response content
- `done`: Final event with usage statistics
- `error`: Error event if something fails mid-stream

### GET /api/v1/ai/models

List available AI models.

**Authentication:** None required

**Response:**
```json
{
  "models": [
    "openai/gpt-4o",
    "openai/gpt-4o-mini",
    "anthropic/claude-3.5-sonnet",
    "anthropic/claude-3-haiku",
    "google/gemini-pro-1.5",
    "google/gemini-flash-1.5"
  ]
}
```

### GET /api/v1/ai/usage

Get AI usage statistics for the current user.

**Authentication:** Required (User JWT)

**Response:**
```json
{
  "user_identity": "user@example.com",
  "tier": "pro",
  "billing_period": "2026-01",
  "reset_date": "2026-02-01T00:00:00Z",
  "ai_credits_used": 5000000,
  "ai_credits_limit": 50000000,
  "ai_credits_remaining": 45000000,
  "display": {
    "used": 50.0,
    "limit": 500.0,
    "remaining": 450.0,
    "unit": "credits"
  }
}
```

### GET /api/v1/ai/health

Health check endpoint.

**Authentication:** None required

**Response:**
```json
{
  "healthy": true
}
```

Or if unhealthy:
```json
{
  "healthy": false,
  "error": "no OpenRouter API key configured"
}
```

## Error Responses

All error responses follow this format:

```json
{
  "error": "Error message",
  "error_type": "error_code"
}
```

**Error Types:**

| Code | HTTP Status | Description |
|------|-------------|-------------|
| `unauthorized` | 401 | Missing or invalid JWT token |
| `insufficient_credits` | 402 | User doesn't have enough credits |
| `validation` | 400 | Invalid request (bad model, missing fields, etc.) |
| `rate_limited` | 429 | Too many requests (60/minute per user) |
| `server_error` | 500/502/503 | Internal error or AI provider error |

## Credit Charging

### Atomic Operation

Credits are checked and charged atomically using database transactions with row-level locking (`SELECT FOR UPDATE`). This prevents TOCTOU (time-of-check-time-of-use) race conditions where concurrent requests could exceed limits.

### Cost Calculation

Costs are calculated based on token usage with model-specific pricing:

| Model | Input (per 1M tokens) | Output (per 1M tokens) |
|-------|----------------------|------------------------|
| openai/gpt-4o | $2.50 | $10.00 |
| openai/gpt-4o-mini | $0.15 | $0.60 |
| anthropic/claude-3.5-sonnet | $3.00 | $15.00 |
| anthropic/claude-3-haiku | $0.25 | $1.25 |
| google/gemini-pro-1.5 | $1.25 | $5.00 |
| google/gemini-flash-1.5 | $0.075 | $0.30 |

### Estimation vs Actual

For non-streaming requests:
1. **Pre-check:** Estimate cost based on input message length (with 1.5x safety margin)
2. **Reserve:** Atomically check limit and charge estimated cost
3. **Execute:** Call OpenRouter
4. **Adjust:** Refund difference if actual < estimated, charge extra if actual > estimated

For streaming requests:
1. **Reserve:** Create credit reservation atomically (prevents TOCTOU races)
2. **Stream:** Send response chunks to client via SSE
3. **Finalize:** Mark reservation as finalized with actual usage

### Streaming Credit Reservation System

Streaming requests use a reservation-based system to prevent race conditions where concurrent requests could exceed credit limits:

```
┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐
│ 1. Reserve      │────►│ 2. Stream       │────►│ 3. Finalize     │
│    Credits      │     │    Response     │     │    Reservation  │
└─────────────────┘     └─────────────────┘     └─────────────────┘
      │                       │                       │
      ▼                       ▼                       ▼
 Check limit +          Forward chunks         Mark reservation
 create pending         to client via          as finalized +
 reservation            SSE events             record actual usage
```

**Key behaviors:**
- Reservations are created atomically with row-level locking (`SELECT FOR UPDATE`)
- Pending reservations count toward effective usage for subsequent requests
- Reservations auto-expire after 10 minutes (background cleanup every 2 minutes)
- If a failed stream includes provider-reported token usage, the reservation is
  finalized using those measured tokens and the model's configured rate
- If a stream fails before token usage is reported, its reservation is released;
  partial text length is never used to estimate a charge
- Provider read failures preserve any usage already received and return the
  stream error so callers do not mistake a partial response for completion
- If settling measured partial usage fails, retain the reservation for owner
  reconciliation instead of writing a second, non-reservation usage record
- For completed streams in the legacy person-scoped path, if finalization fails,
  fall back to direct usage recording. Account-scoped streams retain the
  reservation for reconciliation to avoid losing account attribution or
  double-writing usage.

**Why small overspend windows are acceptable:**

| Concern | Mitigation |
|---------|------------|
| Actual cost > reserved | Estimation includes 1.5x safety margin |
| User didn't consent | User authorized estimated amount, showing intent |
| Can't know final cost | Impossible to know completion tokens before streaming |
| Alternative is worse | Pre-charging max_tokens would significantly overcharge |

The reservation system prevents the more serious issue: concurrent requests from multiple sessions exceeding credit limits (TOCTOU race condition).

## Rate Limiting

- **num[threshold]:60 requests per minute** per user
- **num[threshold]:120 requests per minute** per IP address (defense in depth)
- Applies to both `/chat` and `/stream` endpoints
- Returns `429 Too Many Requests` when exceeded

The IP-based limit is more permissive than user-based to allow multiple users on corporate networks while still preventing single-IP abuse.

## Input Validation

| Field | Constraint |
|-------|------------|
| model | Must be in allowed models list |
| messages | At least 1 message required, max 100 |
| message.role | Must be "user", "assistant", or "system" |
| message.content | Max 100KB per message |
| max_tokens | 0-16384 (optional) |

## Integration from BAS

BAS uses the `VrooliProvider` to send requests to LPBS:

```go
provider := ai.NewVrooliProvider(ai.VrooliProviderOptions{
    Logger:    logger,
    APIURL:    "https://vrooli.com",  // or "http://localhost:15000" for local
    Model:     "openai/gpt-4o-mini",
    AuthToken: userJWTToken,  // User's LPBS JWT token
})

if provider.IsAvailable(ctx) {
    response, err := provider.ExecutePrompt(ctx, "Your prompt here")
    if errors.Is(err, ai.ErrInsufficientCredits) {
        // Handle insufficient credits
    }
}
```

## Configuration

### LPBS Side

The OpenRouter credential is owned by the shared `resource-openrouter`
authority. Provision it through the credential workflow, not LPBS settings:

```bash
# Provision the shared authority entry through the governed credential flow.
vrooli credentials provision --identity vrooli/openrouter --field api-key
# The command reads the value from stdin and does not place it in arguments.
```

The LPBS metered service resolves `vrooli/openrouter:api-key` in memory. The
LPBS API-key settings surface intentionally rejects new OpenRouter entries;
legacy rows are not used by metered inference and should be removed after the
shared resource credential is provisioned.

### BAS Side

Configure in environment or service.json:

```bash
BAS_AI_VROOLI_API_URL=https://vrooli.com
```

The auth token is obtained when a user authenticates with LPBS.

## Security

1. **Authentication:** All AI endpoints require valid user JWT
2. **Rate Limiting:** Per-user rate limiting prevents abuse
3. **Input Validation:** Strict validation of all request parameters
4. **Credit Isolation:** Users can only spend their own credits
5. **Provider credential security:** OpenRouter credentials stay in the shared
   authority; LPBS only receives the value for the in-memory provider call
