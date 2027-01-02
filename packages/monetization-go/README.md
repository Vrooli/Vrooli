# monetization-go

Shared scenario-side paid-surface gates, durable usage outbox, and LPBS usage
transport (Go package `monetization`). Every lease is untrusted until
`entitlementclient` verifies its signature against LPBS's published JWKS.

## Read a customer account

Use [accountview.NewReader](accountview/view.go) once per application for
Settings that display linked businesses, usage, and the signed Compute Manager
allowance. Call the reader with the request context. Its view binds each read
to a linked business and keeps the customer session private. The allowance is
a plan limit. Only Compute Manager can authorize or charge for a rental.

The [account-view dependency contract](../../scenarios/test-genie/docs/phases/monetization-conformance/README.md#reading-a-customer-account)
applies to consumers outside the active product catalog.

## Gate and app-grant contracts

`NewGateForApp` binds the generated meter inventory to an app and bundle. It
fails closed on undeclared meters; `CachedMeter` accepts Class B only. Class A
usage must run through LPBS authority, so local limits cannot reserve or spend.

With app-scoped grants, unscoped `FeatureDecision`, `HasFeature`, and `Limit`
fail closed; use app-specific gate methods. Signed grant and legacy behavior
belong to [`entitlementclient-go`](../entitlementclient-go/README.md#app-scoped-effective-grants);
LPBS derives grants in [`deriveAppEntitlements`](../../scenarios/landing-page-business-suite/api/internal/commerce/account_service.go).
Identity remains account-wide while entitlements are per app.

`CredentialIssuerKeyStore` keeps public issuer keys outside the mutable lease
cache, keyed by authority origin. Configure it and declare
`vrooli/lpbs-issuer-trust:jwks-keysets` for durable offline leases. `SnapshotFromLease`
is display/local-capacity data only; `Gate` and LPBS own authorization and
Class A metering.

Governed by `.vrooli/package.json`; see [package governance](../../docs/package-governance.md).

## Delivery incidents

Use the [offline outbox recovery runbook](docs/OUTBOX-RECOVERY.md) to count pending events and inspect retry timing without disclosing payloads or contacting a billing authority.

## Signing this computer in

`Supporter.Account(clientID)` signs the computer in to vrooli.com on the one
shared customer session. Cepheus (Vrooli Onboarding) is the screen for it;
other apps link there and do not sign in themselves.

- `Start(ctx, false)` gets a short code (RFC 8628). The person opens the
  website's `/auth/device` page on any device, types the code, and sees the
  computer's name and where it asks from before saying yes. The computer asks
  at most every five seconds and collects its session once.
- `Start(ctx, true)` sends the person's browser, on this computer, to the
  website and back to a one-attempt listener on `127.0.0.1`. A website without
  the code step gets this way too.
- Either attempt lasts ten minutes and counts once. `State` follows it,
  `Standing` says who is signed in, `SignOut` ends the session on the website
  and here. The supporter record stays.
- `SessionModule.Link`, `SignedIn` and `SignOut` are the same steps for an app
  that receives a refresh token another way (Web Console).
