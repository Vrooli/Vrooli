---
name: "secrets-manager"
description: "Store, look up and use API keys, passwords and other secrets securely: request time-boxed access to a credential, run a command with a brokered secret, and revoke it, without printing secret values. Secrets Manager is the authority for metadata-safe vault operations, fresh human assurance, bounded grants, agent identity verification and brokered credential use."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["secrets-manager", "secrets", "api-key", "password", "password-manager", "credentials", "vault", "credential-authority", "grants", "broker"]
  status: "active"
  revision: 3
  learning:
    scope: "secrets-manager-usage"
    capture: "every attempt"
  requires:
    scenarios: ["secrets-manager", "scenario-authenticator", "agent-manager"]
    commands: ["secrets-manager access ask", "secrets-manager access wait", "secrets-manager broker create-session", "secrets-manager broker execute", "secrets-manager broker revoke"]
  origin:
    kind: "authored"
---

## Trust boundary

In Strict mode, Agent Manager verifies a live run. Signed tool and project identifiers allow the vault to recognize the same worker across runs. When either is absent the run stands alone. A human can approve with a fresh passphrase bound to the decision. Open mode gives every caller owner access without verifying identity. Reserve that mode for isolated testing with invented records. Never treat an Open receipt as proof of identity.

## Find shared items

Use `GET /api/v1/shared/items` on the Secrets Manager API without credentials to find items shared with every agent in the local personal vault. Each entry in `items` contains only `id`, `name`, `type` and `who`. Use the ID when asking for a job. Discovery grants no credential access. An empty list means nothing is publicly listed.

## Browser sign-in

For a site login request the `inject` operation. After approval, use `secrets-manager browser open` with the exact origin, target URL and field selectors, then `browser act` on the returned protected session. Check for confirmation before reporting sign-in and close the session when done. Never resubmit an uncertain action. See [browser operations](../../docs/reference/api-endpoints.md) for supported actions. Device Control keeps this browser separate from general browsing. The owner can review requests, pause and revoke access through the Chrome extension or the app.

## Ask for a job

1. Name the complete set of item IDs and operations, why you need them and the job lifetime. Use `secrets-manager access ask` with `--places`, `--reason`, `--duration-seconds` and a stable `--idempotency-key`. No prior grant is required.
2. Use `secrets-manager access wait --id REQUEST_ID`. Resume a timeout with the same ID. Stop on denial or expiry. A change in scope requires a new decision.
3. Select the grant matching each place. Create a session only for the reviewed target and operation. Keep session capabilities out of prompts, logs and handoffs.
4. Revoke the session when the task ends. Report the request ID, outcome and remaining gaps. The owner can end all access from the lock screen.

See [the job walkthrough](../../docs/operations/JOBS.md) for input shapes. The HTTP broker sends credentials to the approved service. A process receiving a raw environment variable can read it. Browser fill reaches the approved document. Describe the actual exposure.

## Project keys and recovery

Use the project authority for declared keys. Check the provider state before interpreting a missing field. Use `node-delivery` only for paired Bridge nodes. Deployment Manager owns tier manifests. Security Health owns scanning.

Keep a successful backup separate from a verified restore drill. Report unavailable evidence as unknown and keep recovery material private.
