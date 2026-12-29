# Monetization Conformance Phase

The phase validates the declaration and trust boundary for scenarios that gate
features or report usage to LPBS.

## North Star

A monetized scenario declares its paid surface, carries no shared service
secret, derives identity from a verified consumer token, verifies leases with
asymmetric public keys, and sends Class A work through the trusted authority.

## The rungs and their gates

L0 means the inventory cannot be inspected. L1 means the source is readable and
trust-boundary findings are visible. L2 means the declaration and enforcement
paths are present. L3 means meter classes have a valid server, durable outbox,
or LPBS atomic-reservation posture. L4 is a clean monetization contract.

## What each finding means

- `money.undeclared_monetization`: applicable monetization code has no sidecar declaration.
- `money.service_token_in_client_bundle`: a shared service credential remains in client source or deployment configuration.
- `money.symmetric_token_verification`: client code verifies a token with a symmetric signing secret.
- `money.feature_not_enforced`: a declared feature or meter has no real enforcement path.
- `money.meter_missing_tier_limits`: a meter has no lease-backed limit declaration.
- `money.identity_from_request_body`: usage identity is accepted from request data.
- `money.cost_bearing_meter_client_executed`: Class A work is executable in an untrusted client.
- `money.limits_from_local_config`: a lease limit is duplicated in local configuration.
- `money.gate_blocks_offline`: a transient outage denies work without consulting a valid cached lease.
- `money.no_outbox_for_local_meter`: Class B usage lacks a durable outbox.
- `money.remote_reservation_invalid`: a Class B LPBS reservation has missing, contradictory, or unverified reserve/commit/release paths.
- `money.no_account_surface`: an entitled scenario does not declare a reachable account, plan, subscription, and credit surface.
- `money.no_journey_probe`: an entitled scenario does not declare a provider-neutral monetization journey probe.

These findings are gating errors because each can undermine account isolation.

The provider contract is version `1.5.0`. An entitled scenario must declare
`account_surface_paths` and `journey_probe_paths`; scenarios outside the paid
release surface may remain not applicable.

## Reading a customer account

Prose Studio shows linked accounts and usage in Settings. Compute Manager
owns rental admission, holds, and charges. The signed allowance displayed
in Prose Studio belongs to Compute Manager. A second product meter would
attribute the same work to the wrong app.

The provider reports `dependency_role=account_view` when all these checks agree.

- The enabled LPBS dependency declares exactly one use, `account-view` in the
  `account` group. The service name matches the target. The principal inventory
  exists and grants no LPBS authority.
- Production Go code imports the shared `monetization-go/accountview` reader
  and calls `accountview.NewReader()`. The provider checks application sources
  for direct LPBS access, entitlement gates, payment clients, checkout,
  reservations and usage reporting. Any such evidence requires a product
  review. This static inventory cannot authorize a transaction.
- A monetization sidecar always takes precedence. Registration in the active
  bundle requires a product declaration. An unavailable catalog degrades
  validation. Service credential and identity checks still run.

Version 1.4.0 predates account views. Compare the running provider version
with the LPBS phase descriptor when the source and result disagree.

To compare this checkout with the active local catalog while leaving the
running service unchanged, run the opt-in check from the repository root.

```bash
cd scenarios/landing-page-business-suite/api
LPBS_ACCOUNT_VIEW_CATALOG_TEST=1 go test -v -count=1 -run '^TestActiveAccountViewCatalog$' ./internal/monetization
```

The check reads the active bundle through the LPBS plans command. It reads
only registered app keys from the local managed LPBS PostgreSQL binding in a
read-only transaction and rolls back. It runs the checkout’s provider against
the Prose Studio source and reports the version, role, count and result.
This checks the installation using that binding. A remote LPBS or custom
database requires a matching catalog reader. Test Genie continues to report
the version served by the running provider.

## Publishing other apps

The LPBS dependency selects a scenario for inspection. A server that only
manages releases can publish other apps without selling its own features.
The provider reports `dependency_role=release_management` in its native
detail when the following evidence agrees.

- The LPBS dependency declares `release-management` and optionally
  `shop-sales` in `uses`. The server calls the corresponding readiness
  and sales endpoints.
- The scenario declares its own release principal with exactly the
  LPBS release scope. An additional LPBS role requires separate review.
- The source has no detected entitlement client, metering, or consumer
  billing paths. A monetization sidecar always takes precedence.
- The configured LPBS bundle must be checked live. A matching catalog
  app requires a product declaration. An unavailable check degrades the
  result. Publisher checks read the active bundle’s app keys only. Product
  declarations also require the tier limits used to check their meters.

If the result conflicts with the declared role, compare the running LPBS
`DescribeProvider` response for `monetization-conformance` with the maturity
version in LPBS’s `.vrooli/test-genie.json`. Version 1.3.0 predates publisher
classification. Refresh a stale provider through the scenario lifecycle and
repeat the check before changing the product declaration.

Credential and identity checks still run. Marked temporary build
snapshots contain dependencies and copies of other apps, so the scanner
excludes those snapshots. A folder name alone cannot exclude source.
Static evidence describes dependency use and cannot authorize a release.

## The canonical fix

Add `.vrooli/monetization.json`, use the shared consumer session and LPBS JWKS,
derive identity from verified claims, and route Class A operations through LPBS.
For Class B, declare exactly one accounting mode: persist reports in a durable
outbox for offline reporting, or declare LPBS atomic reservation begin/commit/
release paths for operations that require authoritative admission. A reservation
must fail closed while LPBS is unavailable and cannot replace outbox reporting.

## How to verify

```bash
test-genie phases inspect "monetization-conformance" --json
test-genie execute device-control --phases monetization-conformance
```
