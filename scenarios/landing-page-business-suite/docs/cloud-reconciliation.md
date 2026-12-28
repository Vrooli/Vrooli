# Cloud reconciliation

This checked-in manifest records the declared production target for
`landing-page-business-suite` and the public hostname `vrooli.com`.

The manifest contains the production target address, but no deployment or remote
write is authorized by the hosted journey. Offline tests replace that address
with a documentation-only address and use isolated fixture archives.

LPBS requires AI Gateway and includes its code in the hosted bundle. The gateway
starts before LPBS and has private listeners. Only LPBS's UI and API are exposed
through the existing domain. The manifest explicitly deselects Ollama, Ollaya,
OpenRouter, OrcaRouter and Abliteration resources; the hosted release must not
start local inference or router resource wrappers.

```mermaid
flowchart LR
    Client -->|HTTPS, one domain| LPBS
    LPBS -->|authenticated private execution| Gateway[AI Gateway]
    LPBS --> PostgreSQL
    Gateway -->|approved supplier route| Supplier
```

The composed sign-in test injects a completed optional resource startup failure,
continues through the cloud executor into a separate LPBS test process, and
submits a real HTTP magic-link request. LPBS persists its token and email outbox
entry in isolated PostgreSQL. It does not send mail or prove external delivery.

The cloud bundle includes the embedded AI Gateway catalog. The candidate test
checks that an unapproved route stays unavailable in the credit chooser. Paid
inference also needs a valid caller identity and an approved supplier decision.

The deployment still needs the tier-4-saas credential descriptors declared by
the LPBS service manifest. Unconfigured Stripe credentials remain an operator
gap. Supplying them unlocks payment processing and the revenue rollup.

Before a live release, the operator must provision and verify the declared
credential bindings and recovery copy, consumer signing key and public JWKS,
transactional email delivery, supplier decisions and trust, and prices/payment
terms. The operator then authorizes the hosted deployment and live validation.
No fixture credential-presence observation, plan digest, or passing test grants
that authority.


## Read a candidate result

[Deployment Manager](../../deployment-manager/docs/DEPLOYMENT-GUIDE.md) opens
the cloud review for an exact commit and signed artifact. Test Genie runs the
[LPBS qualification producer](../scripts/qualify-journeys.sh) with that immutable
source and a private home directory. PostgreSQL, browser checkouts, the local
object store and signed payment events use disposable fixtures.

Check `journeytest-summary.json` and `root-journeys-summary.json` in the retained
producer output. Each records missing, failed, interrupted and unexpectedly
skipped checks. The corresponding JSONL file contains the original Go events.
Either group can block the release. The second group checks browser account
selection, subscription state and delivery of the exact candidate bytes.

A pending funded operation can mean AI Gateway rejected dispatch. Inspect the
private response code and the count of provider calls in the funded restart test.
A refusal before dispatch does not establish receipt recovery. Keep the release
blocked until the supported LPBS caller contract and AI Gateway admission agree.

The isolated restart test checks separate Gateway processes, the signed caller,
durable credit accounting and recovery without another provider request. A claim
about managed service restart also requires
`TestAC3_ManagedGatewayScenarioRestartRecoversPendingReceiptThroughFundedDoor`
on a host with the complete Vrooli lifecycle. The isolated producer has no
permission to mutate that host. Installed plugin checks, dedicated replica load
and external SDK checks likewise have separate environments. Their status is
recorded independently of the cloud candidate verdict.
