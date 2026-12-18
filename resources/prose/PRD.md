# Product Requirements Document (PRD) - Prose

## Infrastructure Definition

Prose exposes Slashy's writing model through the shared Vrooli AI provider
contract. The resource owns the provider endpoint, credential descriptor, model
policy, and thin CLI. It does not own routing; AI Gateway selects this provider
only when a role names it.

## Functional Requirements

### Must Have

- [x] OpenAI-compatible chat completions at `https://api.slashy.com/v1`
- [x] Credential descriptor `vrooli/prose:api-key` with no secret in policy
- [x] Role policy for `write.human`, `write.default`, and `write.diverse`
- [x] Health check against `GET /v1/models` with the resolved key
- [x] Shared `resource-prose` CLI through `resources/internal/aiproviderapp`
- [x] Manifest validation and policy conformance test

### Should Have

- [ ] Live qualification of Prose against AI Gateway's human-voice role
- [ ] Recorded comparison against the current hosted prose route for short-form
      prompts

### Not Applicable

- Long-form fiction, non-English writing, tools/function calling, image input,
  and audio output are outside the provider's documented contract.

## Quality Gates

- `vrooli resource validate prose`
- `cd resources && GOWORK=off go test ./prose/...`
- `cd packages/ai-provider-go && GOWORK=off go test ./...`
- AI Gateway `make verify-provider-catalog` and role-catalog tests

## Dependencies

- Vrooli credential authority for `vrooli/prose:api-key`
- Network access to `api.slashy.com`
- AI Gateway for policy-based routing and metering
