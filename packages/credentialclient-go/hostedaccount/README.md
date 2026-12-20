# Hosted account approvals

One approval protocol, two grants. A registered installation's server begins a
request at LPBS, the person approves at `<LPBS>/auth/hosted#<request>` from any
device (signing in or creating the account there by email code), and the
server polls with a PKCE verifier it never shows to a browser.

| Scope | Products | What the server receives | Lifetime |
|---|---|---|---|
| `account:read` | Aquila (web-console), Vega, Prompt Manager | a read secret for plan and balance | 1 hour |
| `account:connect` | Aquila only (`lpbsidentity.HostedScopeAllowed`) | an ordinary customer refresh token, stored by `Flow.Machine` in the credential authority | the site's customer-session idle and absolute limits, counted from the approving sign-in |

A connect session spends only through the account's own spending caps, never
approves another request, and is revoked by the product's disconnect
(`POST /api/v1/auth/logout` with its bearer) or from LPBS Account security.

## Registering an installation

All three parts are operator decisions; nothing is enabled by default.

1. **Installation principal** at the scenario-authenticator that the target
   LPBS trusts (`VROOLI_AUTH_SCENARIO_JWKS_URL`): a service-principal profile
   named `<source>-hosted-account`, resource `landing-page-business-suite`,
   scope `lpbs:account.hosted-read`, and the resource audience
   `landing-page-business-suite=scenario-authenticator:landing-page-business-suite`.
   `<source>` is `<product>-<installation>`, for example `web-console-studio`.
   Issue it; the credential lands at
   `scenario-authenticator/service-principal/<source>-hosted-account/landing-page-business-suite`.
2. **LPBS registration** in `LPBS_HOSTED_INSTALLATIONS`:
   `{"web-console-studio":{"tenant":"…","installation":"Studio PC","scopes":["account:read","account:connect"]}}`.
   Omitting `scopes` means read-only. `installation` is shown on the consent
   page as the machine name and stored as the session label.
3. **Product source**: web-console reads `WC_HOSTED_ACCOUNT_SOURCE=<source>`.
   Without it `/api/v1/auth/hosted/account` answers
   `503 {"status":"unavailable","reason":"installation_not_registered"}`.

The issuer must be HTTPS. By default the installation credential is exchanged
at the local scenario-authenticator, which only an LPBS trusting that
authenticator accepts. For a hosted LPBS such as vrooli.com, issue the
principal at the site's own authenticator, store that credential at the
address above, and set `WC_HOSTED_ACCOUNT_AUTHENTICATOR_URL` to the
authenticator's HTTPS origin.

## Tests

- `scenarios/landing-page-business-suite/api/internal/test-account-postgres.sh`
  (PostgreSQL approval and session rules, including connect).
- From LPBS `api`: `HOSTED_INTEROP=1 TEST_DATABASE_URL= go test -count=1 . -run '^TestHostedWebConsoleInterop$'`
  runs web-console (read and connect), Vega and Prompt Manager against a TLS LPBS.
- `scenarios/web-console/ui/tests/e2e/hosted-connect.sh [evidence-dir]` adds a
  headless browser in which a new, signed-out visitor signs up and approves.
