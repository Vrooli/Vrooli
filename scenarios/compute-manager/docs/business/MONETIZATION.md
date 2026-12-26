# Monetization — Compute Manager

This document records how the scenario could create revenue or support a
monetizable Vrooli capability. Keep it honest: `not-applicable` is better
than inventing a commercial story.

**What is built.** A person rents on their own provider account, with a review of the price
first and a receipt after ([commands](../reference/cli-commands.md)). That is not Vrooli
revenue. Servers that other Vrooli apps order can be paid with compute minutes from the
subscription, and that path is built too. Nothing has been rented from a real provider, and
nothing in the app offers compute for sale.

**Pricing, bundle membership and whether to monetize at all are
operator-curated canon.** This document states a hypothesis and the
evidence behind it; it does not set strategy. Read, do not write:
`path:../../docs/monetization/README.md`,
`path:../../docs/monetization/strategy/STRATEGY.md`, and the catalog. Wiring a
paid feature follows `path:../../docs/concepts/PAID_FEATURES.md`.


Use this document to answer:

- Is this scenario a direct product, internal capability, SKU component,
  add-on, or service accelerator?
- Who would pay for it, and why?
- What packaging or pricing hypothesis exists?
- What has to be built, seeded and declared before a single credit can be
  charged, and where does each of those things live?
- What validation signal would justify more investment?

A note on vocabulary. The words `deferred`, `not-applicable` and
`hypothesis` are used below as document-local status labels. They are
**not** Offer Desk catalog states. The catalog lifecycle is `idea`,
`candidate`, `trigger-met`, `proposed`, `active`, `shipped`, `retired`,
per `path:../../docs/monetization/catalogs/CATALOG.md`. Nothing in this document
sets or reports a catalog state.

## Role In Vrooli

Compute Manager is **operator infrastructure first and a sellable product
second**, and the ordering is not a hedge. The capability it supplies to
the rest of the system (capacity that arrives already trusted, already
metered, and already scheduled to die) is worth building whether or not
anyone outside Vrooli ever buys a minute of it.

- **Direct product: not decided.** [PRD.md](../../PRD.md) has no target for selling
  capacity. It needs the operator's decision on supplier, price and terms.
- **Internal capability: primary role.** Every scenario that needs a
  machine that does not exist yet composes this one instead of learning a
  provider API. Validation bursting past the standing fleet, deployments targeting a host that does not exist yet,
  and the operator buying their own capacity without opening a provider
  console are all the same capability.
- **SKU/bundle candidate: business bundle, proposed only.** Bundle
  membership is operator canon and is not decided here. It pairs
  naturally with `vrooli-bridge` (which turns the capacity into a trusted
  node) and `landing-page-business-suite` (which holds the wallet).
- **Revenue line: metered usage under the `compute_minutes` limit key**,
  Class A, cost-bearing. See
  [Selling Provisioned Capacity](#selling-provisioned-capacity).

### The delivery tier this actually serves

The framing above treats the paid path as a narrow P2 add-on, and that
framing understates it. `path:../../docs/monetization/strategy/TIERS.md`
describes Tier 3, `hosted_cloud`, as "a managed, per-account Vrooli
instance on our infrastructure", calls it "probably the largest long-term
revenue surface", and gives it a revisit trigger whose second condition is
that a scenario "can reliably provision a full Vrooli instance per account
on a VPS or container platform".

**That condition is this scenario.** The trigger names `scenario-to-cloud`
as its subject, and `scenario-to-cloud` deploys onto a host; it does not
acquire one. The acquire-and-meter half of Tier 3 has no owner other than
this scenario.

Two consequences follow, and they pull in opposite directions:

- The paid path is not a speculative side quest. It is the missing half of
  a delivery tier that project canon already names as the largest
  long-term revenue surface, which is a materially better reason to build
  it than "a subscriber might want it".
- It is still gated behind Tier 2 being `active` and shipped, which is the
  trigger's first condition and is not this scenario's to satisfy. The
  ordering does not change; the reason for the ordering does.

Tier 3's own cost-of-goods note is the sharpest available statement of the
risk: "this is the tier where unit economics matter most". Everything under
[Pricing Hypothesis](#pricing-hypothesis) is that sentence made specific.

## Customer / Buyer

- **Primary user (today, unpaid):** the Vrooli operator who needs a
  machine, wants it to become a trusted node without a first-touch
  ritual, and wants one place that knows what the machine has cost so far
  and when it dies. This user supplies their own provider credential and
  pays their own provider bill. They are never charged by Vrooli.
- **Primary user (later, paid):** a subscriber who wants capacity without
  holding a cloud account at all, and is willing to pay a margin over the
  provider rate for that convenience.
- **Buyer:** in both cases the same person as the user. This is a
  self-serve purchase through the existing subscription and credit rails,
  not an enterprise sale, and it should not grow a second payment path.
- **Pain, stated concretely:** the failure mode is not "provisioning is
  hard", it is "provisioning is easy and forgetting is easier". An
  instance created while the API response was lost bills forever and
  appears in no inventory. A provider spend alert sends mail and stops
  nothing. And the first honest external signal that something is wrong
  arrives late by an amount nobody can bound: **no provider in scope
  publishes a billing-data latency SLA at all.** AWS documents an
  approximately 24-hour Cost Explorer refresh and then explicitly states
  that some data may arrive later than that; DigitalOcean, Vultr, Hetzner,
  Linode, Scaleway and Fly.io document nothing. See
  [`../reference/provider-survey.md`](../reference/provider-survey.md).
  The product claim is cost visibility and enforced mortality, not a nicer
  create button.
- **Existing alternatives:** the provider console (free, no memory, no
  fleet view, no expiry), infrastructure-as-code tooling (excellent at
  declaring capacity, indifferent to what it costs per hour and to
  whether it should still exist), and hosted platform-as-a-service
  vendors (which solve this by owning the machine and charging a large
  markup). None of them make the machine a trusted node in an existing
  fleet, which is the part that only composes inside Vrooli.

## Packaging

| Packaging Option | Status | Details |
|---|---|---|
| Standalone app | not-applicable | Capacity without a fleet to join is a worse provider console. The value comes from composing with `vrooli-bridge` and the wallet, so it does not ship alone. |
| Bundle component | candidate | The most likely path. Proposed for the business bundle; membership is operator canon and is proposed here only, never decided here. |
| Add-on | candidate | "Managed capacity" as an add-on to a deployment or validation tier, where Vrooli supplies the machine the subscriber does not own. |
| Tier 3 substrate | candidate | The acquire-and-meter half of `hosted_cloud`. See [The delivery tier this actually serves](#the-delivery-tier-this-actually-serves). |
| Service/consulting assist | deferred | Standing up bounded, self-destructing fleets for a client is plausible done-for-you work, but it follows product validation rather than preceding it. |

### The free / metered / gated split

The governing rule is the one in `path:../../docs/concepts/PAID_FEATURES.md`:
if a self-hoster could run it with their own keys, gating it means the
framing is wrong. That rule decides almost everything here, because
almost all of this scenario is exactly that.

| Capability | Class | Reason |
|---|---|---|
| Connecting a computer the operator already owns (`OT-P1-003`) | **free, permanently** | Vrooli pays nothing and creates nothing. It makes no rental and holds no credit. Metering a machine the user already bought would be charging for a network call. |
| The whole lifecycle spine against the operator's own provider credential | **free, permanently** | Renting, ending, comparing with the provider, costs and the computer list all run locally against a key the operator supplies. Vrooli bears no marginal cost, so there is nothing to meter. This is the bring-your-own-key path and it must stay a first-class path, not a degraded one. |
| Comparing with the provider, and showing servers we did not rent | **free, permanently** | This is the scenario's integrity feature. An operator who cannot see an orphan cannot trust the tool at all, and an integrity feature behind a paywall is a worse product for everyone including the people who pay. |
| Ending on time, including the watcher on another computer | **free, permanently** | Same reasoning. Ending rentals while this computer is off is a safety property, not a premium one. |
| Capacity Vrooli provisions on a Vrooli-owned provider account | **metered, Class A** | Vrooli pays a real hourly bill. This is the one thing here with a genuine marginal cost, so it is the one thing metered. |
| Off-box retention of cost and reconciliation history beyond the local instance | **deferred, would be metered** | Storage cost, and only relevant to an operator who wants durability off the box. Not scoped, listed so the boundary is explicit. |

**Nothing is gated.** There is no plan-tier flag anywhere, and that is deliberate rather than unfinished. Every candidate
for a gate here (a fleet ceiling, a provider choice, a longer maximum
lifetime) is either a safety limit that should apply to everybody or a
limit that already falls out of the allowance. The monthly limit (`OT-P0-008`) is a
spend bound, not an entitlement.

The [manifest](../../.vrooli/monetization.json) says the same: `requires_entitlement` is
`false` and `features` is empty. The schema's default is `true`, so keep the field.

## Selling Provisioned Capacity

The mechanism is built and unproven: no real server has been paid with it.

### The meter

The limit key is `compute_minutes`, Class A. Declared and enforced here:

| What | Where |
|---|---|
| Declaration, with `byok: true` for the free path | [`.vrooli/monetization.json`](../../.vrooli/monetization.json) |
| Holding, refreshing and settling | `api/internal/rental/credit.go`, `api/internal/meter/service.go` |
| The fleet's list of meters | `packages/monetization-go/meter-inventory.json`, written by `go run ./cmd/meter-inventory` there |
| The allowance of each tier | `scenarios/landing-page-business-suite/api/startup_seed.go` |

In Offer Desk the stream has the unlock edge from Compute Manager, and still an older one
from `vrooli-bridge`, which shows as a missing meter in `offer-desk offers meters`. Only the
operator can remove it. The stream's own status, and whether an offer exists, are the
catalogue's to say.

### Seeding `subscription_tier_limits`

These rows are seeded, all `count_based` under `business_suite`:

| Tier | Compute minutes |
|---|---|
| `free` | 0 |
| `solo` | 60 |
| `pro` | 600 |
| `studio` | 3000 |
| `business` | -1, no limit |

**A minute is not a unit of cost.** On Hetzner's own published prices a month of CX23 is
€5.49 and a month of CCX63 is €853.49, a factor of 155. So these rows bound time and not
money, and a `solo` subscriber can cost 155 times more on one size than on another. Two ways
out:

1. Keep the key and define a compute minute as a **normalized cost unit**: one minute of a
   declared reference size, with every other size converted by its price ratio.
2. Make the limit `cost_based`, and ask the catalog strategist for a name shaped like cost.

Option 1 is the recommendation because it needs no catalog change. Write the unit next to the
seed rows, whichever is chosen. Before a sale, decide what "no limit" means for `business`.

### The class, and where enforcement runs

Hosted compute is named verbatim as a Class A, cost-bearing example in
`path:../../docs/concepts/PAID_FEATURES.md`, in the same list as LLM tokens and
TTS/STT seconds. Vrooli pays the provider in real money, per hour, whether
or not the client is honest. Therefore:

- Enforcement runs **server-side, before the machine boots**. Credit is
  reserved before any provider API call.
- The business suite reads the tier from its own subscription records and never from the
  request.
- A refused reservation short-circuits with **no provider call at all**.
  There is no optimistic local path and no outbox, because a Class B
  shape here would mean a machine that boots before anybody checked
  whether it could be paid for.

### Holding and settling

Compute Manager calls the business suite's
[compute-minute reservations](../../../landing-page-business-suite/docs/reference/COMPUTE_QUOTA.md)
with the owner's own session, so one customer can't settle another's hold.

- **Before the server is made** it holds the whole minutes of the rental, at least one.
- **While it runs** it refreshes the same hold. A hold lasts 24 hours and is refreshed after half of that.
- **Once the server is confirmed gone** it settles the minutes used, at least one and never more than held.
- **If the server never came** it releases the hold.

A lost answer is asked again with the same key and counts once.

### Two money seams, and their ordering

There are two independent spend controls and they are not the same thing.
Conflating them is the likeliest design error in this area.

| Seam | Direction | Owner | Question it answers | Behaviour when unavailable |
|---|---|---|---|---|
| `landing-page-business-suite` | **Inbound.** Charges a customer. | The wallet and the tier limits | "Has this customer paid, and do they have headroom?" | **Fail closed.** Provisioning refuses. |
| `treasury` | **Outbound.** Bounds an agent's spend. | The signed mandate | "Is this agent authorized to commit Vrooli's money at all?" | Agent-initiated provisioning refuses; operator-initiated continues. |

They apply on different paths. Treasury applies only where one of Vrooli's
own agents requests capacity. It does not apply when a human operator asks,
and it does not apply when a paying customer asks, because a customer
spending their own credit is not an agent spending Vrooli's money. LPBS
applies wherever Vrooli is the one paying the provider bill, which is the
paid path and only the paid path.

**The ordering is mandate first, reservation second**, on the agent path
where both apply. Three reasons:

1. The treasury check is local and cheap; the reservation writes a durable
   row. Doing the cheap refusal first wastes
   nothing.
2. A reservation created and then abandoned because the mandate refused has
   to be released, and a release that is dropped holds credit against the
   customer until the reservation expires. Reserving second means there is
   nothing to unwind.
3. The mandate answers a question about authority, and authority questions
   belong before resource questions. An agent with no mandate should never
   have caused a row to be written in the customer's billing period.

**When the two disagree**, the refusal wins and the reason is reported
distinctly, never collapsed into one error:

- **Mandate refuses, wallet would have allowed.** No reservation is
  created because none was attempted. The caller is told the agent is not
  authorized, not that the customer is out of credit. Telling a paying
  customer they are out of credit when the real cause is an internal
  authorization limit is a support incident manufactured out of a bad
  error message.
- **Mandate allows, wallet refuses.** The business suite answers 402. The mandate is not consumed,
  because nothing was spent. The caller is told the customer is out of
  credit.
- **Both refuse.** Report the authority failure, because it is the earlier
  one and the one the agent can do nothing about.

The one ordering that must not be built is provision-then-check-either.
Both seams exist to prevent a machine from booting, and a check that runs
after the boot prevents nothing.

### The dependency posture that follows

A direct cloud purchase needs the original owner's confirmed subscription
reservation and a valid Bridge first boot. An enrollment outage after
allocation leaves the server billable. [Review the pilot's cost assumptions
and release procedure](../operations/RUNBOOK.md#compare-a-website-verification-worker)
before considering admission.

### What a sale still needs

| Needed | Why |
|---|---|
| The operator's decision, and an offer they promote | Agents never promote. See [`GO-TO-MARKET.md`](GO-TO-MARKET.md) |
| One real rental that ended on time and matched its bill (`OT-P2-006`) | Without it nobody knows what a minute costs to deliver |
| The unit of a compute minute | See [Seeding](#seeding-subscription_tier_limits) |
| An acceptable-use policy and an abuse runbook | See [Abuse](#abuse-acceptable-use-and-the-shared-account-risk) |

## Pricing Hypothesis

- **Model:** pass-through of the provider rate plus a margin, billed per
  `compute_minutes` with a **minimum billable unit**. Not a flat
  subscription for capacity, because the underlying cost is genuinely
  variable and hiding that inside a flat fee means either overcharging
  light users or absorbing an unbounded bill.
- **Willingness-to-pay evidence: none.** There is no evidence anyone will
  pay a margin for capacity when the free bring-your-own-key path exists
  and is deliberately not degraded. That is the central open question and
  it should not be glossed.
- **Comparable products:** hosted platform-as-a-service vendors price at a
  large multiple of raw provider cost and justify it with the operational
  layer. The named comparison set is **Fly.io, Render, Railway, Heroku,
  Northflank and DigitalOcean App Platform**. No price comparison against
  any of them has been retrieved, so the multiple is an impression rather
  than a measurement, and no asset may quote one until it is. The honest
  qualitative comparison is narrower than the category anyway, because the
  operational layer being sold here is trust plus mortality plus cost
  visibility, not a full application platform. Every one of those six also
  sells a deployment experience this scenario deliberately does not own.

### The minimum billable unit is a fleet property, not an adapter property

The minimum billable unit must be **at least the worst rounding behaviour
across every provider the router may select**, not the rounding behaviour
of whichever provider happens to serve a given request.

Every provider sits behind one interface (`OT-P0-001`). A caller that lets Vrooli
choose does not know which provider will serve it, so
a per-provider minimum billable unit would mean the price of the same
request depends on a routing decision the customer cannot see. That is
either an unpriceable product or an unhedged loss, depending on which way
the routing goes.

Today the worst case is Hetzner, verbatim from its billing FAQ: "We always
round up the hourly usage of a server. If you create a server just for a
few minutes, we will still bill you for one whole hour." The full rule is
`min(monthly_cap, ceil(hours) * hourly)`, and **the cap is per server, so
it gives no protection against churn**: fifty ten-minute servers cost fifty
provider hours and no cap applies to any of them.

DigitalOcean bills per second with "a
minimum charge of 60 seconds or $0.01, whichever is higher" since
1 January 2026. That is a dual floor, and on the cheapest Droplets the
money floor binds first. It is much better than an hour, which is exactly
why it cannot be allowed to set the fleet-wide minimum: adding a
finer-grained provider must not silently reduce a minimum sized for a
coarser one still in the pool. **The minimum billable unit stays at 60
minutes until Hetzner leaves the routing pool**, and the rule to encode is
`max` over declared provider rounding, evaluated across the pool rather
than per request. The accounts catalogue holds each provider's rounding as data, so the maximum is computable rather than
hand-maintained.

Citations for both providers, with retrieval dates, are in
[`../reference/provider-survey.md`](../reference/provider-survey.md).

### A worked margin example, with sourced numbers

The interesting risk is not the margin, it is the supplier moving under a
published price. Hetzner's June 2026 increase makes that concrete, using
only Hetzner's own published prices.

A CCX23 (cloud dedicated vCPU, Germany) cost **€31.49 per month** before
15 June 2026 and **€85.99 per month** after, a rise of 173.1 percent. Take
a price sheet written in May 2026 with a 30 percent margin:

| | Before 15 June 2026 | After |
|---|---|---|
| Provider cost | €31.49 | €85.99 |
| Our price, 30% margin over the May cost | €40.94 | €40.94 |
| Gross margin per instance-month | **+€9.45** | **−€45.05** |

A healthy 30 percent margin became a **loss of 110 percent of revenue**
overnight, on a price that was never republished. The increase was
announced on 27 May 2026 and took effect on 15 June at 08:00 CEST, which
is nineteen days of notice, delivered while nobody was watching for it.

Three details make this worse than it first reads, and all three are
sourced:

- **The increase applies to "new orders and rescales of existing
  servers".** Existing contracts keep their pricing, so a long-lived fleet
  sees nothing and a scenario whose entire product is short-lived
  instances sees all of it. This scenario is on the wrong side of that
  line by design. A resize codepath is also a repricing event.
- **"Shared rose by about a third" is false.** CX and CAX, both shared
  lines, rose 30 to 38 percent in the EU. CPX is also a shared vCPU line
  and it rose 143.9 to 175.4 percent in the EU and up to 209.0 percent in
  the USA. Sizing a buffer from the CX figure would under-provision by a
  factor of six on a line an automated system would plausibly pick for
  being cheap per vCPU.
- **Hetzner published no percentage at all.** Every figure above is
  arithmetic on its published per-plan prices. Cite it as derived.

The conclusion is not "add a bigger buffer". It is that **any published
price must carry a supplier-change clause and a revision mechanism**, and
that a multi-year fixed price would be a bet against a supplier that has
already moved 173 percent once with nineteen days of notice.

### Rounding, stated rate-independently

For short workloads the rounding, not the rate, is the margin. A
ten-minute instance costs one provider hour. Billing the customer ten
minutes recovers one sixth of what was paid, so **break-even on a
ten-minute job requires charging six times the provider's per-minute
equivalent** no matter what the rate is. This holds for every rate, which
is why the mitigation cannot be a pricing tweak.

Two mitigations exist and both are hypotheses. A minimum billable unit
passes the rounding through honestly, so the customer pays for the hour
that was actually bought. Warm pooling, which is not planned, amortizes one
provider hour across several short jobs, which is the only way to make the
rounding disappear rather than be passed on. Warm pooling is worth
building only once measured churn shows rounding dominating the bill, and
that measurement cannot be taken until real instances exist.

### What is held

The whole requested length is held before the server starts, so a rental that can't be paid
for in full never boots. The price is that a modest allowance is tied up by one long rental,
even if it ends after ten minutes. Holding less and refreshing would be friendlier and would
let somebody start what they can't afford, so the refusal would come mid-life, the
[worst case here](#out-of-credit-mid-instance).

### Cost drivers

- The provider hourly rate, which is not stable. See the worked example.
- **Hourly rounding on short-lived instances**, which is the dominant
  driver for this workload shape and is not mitigated by the monthly cap.
- **Stopped instances that still bill.** A stopped instance continues to
  bill at the full rate on most providers, which is why `OT-P0-012` allows
  End and Park and no power-off, and a test asserts it. This is the
  clearest case in the document of a cost driver becoming a product
  decision: a pause button would be a control that costs full price and
  delivers nothing, and the only way to be sure nobody ships one is for the
  provider interface not to have the method. *The specific claim that this
  holds on five of the seven surveyed providers is currently unsourced;
  see
  [Not Shown Here](../reference/provider-survey.md#not-shown-here).*
- Outbound traffic beyond the included allowance. Hetzner bills outbound
  only, which is why it was chosen first, and which is why a provider that
  also bills inbound would turn a fixed cost into one an attacker
  controls. *Also currently unsourced.*
- Zero local resource cost, since this scenario requires no resources and
  its state is SQLite.

## The Refund And Failure Matrix

Every row is a case where money and reality can disagree. All but the last are built.

| Case | What happens |
|---|---|
| **The server never came** | The hold is released once it is proved that none exists |
| **The answer to a create was lost** | The operation was recorded first (`OT-P0-002`), so the server is found again by its mark. The hold stays until that is known, because a timeout is not a failure |
| **A server we did not rent** | It is shown, and nothing is refunded or deleted for it |
| **The provider bills more than we counted** | The month takes the provider's figure (`OT-P1-005`). It never becomes a charge to the customer, because bills arrive late |
| **Settling twice** | The second answer is the first quantity again |
| **The customer runs out of credit mid-instance** | See below. This is the one that is genuinely bad |

### Out of credit mid-instance

**Running out of credit mid-instance can lose a customer's data.** There is no pause.
The instance keeps running at Vrooli's expense, or it ends. Park can save an image first,
and an image costs money too. Nothing here decides yet which of these a paying customer gets.

This is not a corner case introduced by an implementation shortcut. It is
the direct consequence of `OT-P0-012`, which is a good decision made for
good reasons: a stopped instance still bills, so a pause button costs full
price and delivers nothing. But the decision's cost lands here, and it
lands on the customer.

The design must therefore make it nearly impossible to arrive at:

- **Refuse early rather than stop late.** This is built: the full requested
  lifetime is held at request time. A request that cannot be paid for
  in full never boots, and a refusal at request time costs nobody
  anything.
- **Warn before the boundary, not at it.** It could say "this instance
  will be destroyed in N minutes for non-payment" while N is still large
  enough to act on. A warning that arrives with the destruction is not a
  warning.
- **Never destroy silently.** The destruction must produce an operator
  alarm and a customer-visible record naming credit exhaustion as the
  cause, distinct from expiry and distinct from an operator-requested
  destroy.
- **Prefer absorbing a bounded overrun to destroying.** A grace allowance,
  bounded in both money and time and applied once per billing period, is
  cheaper than the support cost and reputational cost of destroying a
  customer's running workload. It must be bounded in both dimensions,
  because a grace bounded only in time is an unbounded bill on a large
  instance.
- **Say so in the product surface, in advance.** A customer who was told
  at purchase that capacity ends rather than pauses when credit
  runs out has been sold a different product from one who discovers it.
  This belongs in the offer text, not only here.

**No public asset may describe the paid path without stating this
behaviour.** It is the sharpest difference between this product and every
platform-as-a-service comparator, all of which suspend rather than delete.

## Abuse, Acceptable Use, And The Shared-Account Risk

**One abusive customer can get the shared provider account terminated,
taking every customer's instance with it.** This is the largest
non-financial risk in the paid path and it has no technical mitigation on
its own.

Hetzner's Terms and Conditions §8.3 prohibits spam and sender-identity
falsification, and then states verbatim: "The operation of applications for
mining cryptocurrencies remains prohibited. These include, but are not
limited to, mining, farming and plotting of cryptocurrencies." The remedy
it reserves is: "We are entitled to lock the Customer's access to their
Hetzner services or account in the event of non-compliance." §5.2 reserves
the same remedy for (d)DoS and open relays, and does so "without prior
notice".

The account is the unit of enforcement, not the server. And §7.1, the
clause that makes the whole model possible, is explicit that "the Customer
nevertheless remains the sole contractual partner" and "continues to be
solely and fully liable". Permission to let third parties use the capacity
comes bundled with full liability for what they do with it, and §9.2 adds
liability for all direct and indirect damages plus legal defence costs.

Crypto mining is the specific named case and it is also the most likely
one, because mining is the highest-value use of anonymous rented compute
and short-lived instances are exactly what a miner wants.

Four things follow, and none of them is optional before a first paying
customer:

1. **A published acceptable-use policy**, written to be at least as strict
   as the strictest provider in the routing pool, since a customer cannot
   be expected to read seven providers' terms and a router may send them
   anywhere. It must name crypto mining, (d)DoS sourcing and open relays
   explicitly rather than gesturing at "illegal use".
2. **An abuse runbook** that exists before it is needed: how a report
   arrives, who can destroy an instance without waiting for consensus, what
   the customer is told, and what is preserved for the provider. The mean
   time to first response is the number the provider will judge, and a
   runbook written during an incident is written too late.
3. **Detection that does not depend on the customer being honest.** Sustained
   full CPU on a small instance with negligible network is the mining
   signature, and it is cheap to look for. This is a hypothesis about a
   detector, not a detector.
4. **An accepted answer to "what happens when the account is locked".**
   Under a single shared account the answer is that every customer's
   instance stops at once, including the honest ones, and no code in this
   scenario can prevent it.

`../internal/SECURITY.md` records the same risk from the security side and
should be read alongside this.

## Tenancy Model

The choice is unresolved and it determines the blast radius of everything
in the previous section.

| Model | Blast radius of one abuse incident | Operational cost | Margin impact |
|---|---|---|---|
| **One shared Vrooli provider account** | **Total.** Account locked, every customer's instance stops, including customers with no involvement. | Lowest. One credential, one billing relationship, one reconciliation. | Best. Volume pricing applies across the whole fleet. |
| **Sub-account or project per customer** | Bounded to the offending customer, if the provider's sub-account boundary is genuinely an enforcement boundary rather than an organisational one. | Highest. Credential lifecycle per customer, N reconciliations, N quota ceilings, and a provisioning flow that can fail because a sub-account could not be created. | Worse. Volume pricing may not aggregate across sub-accounts. |
| **Customer-supplied credential** | None. But this is the free bring-your-own-key path, and a customer who has a provider credential is not the paid customer. | Lowest. | Not applicable; there is no margin because there is no cost. |

The paid audience is defined as "a subscriber who wants managed capacity
without holding a cloud account at all", which rules out the third row for
that audience by construction.

**The shared account is the default and it must be an explicit, recorded
operator acceptance rather than a default nobody chose.** The correct
question to put to the operator is not "shared or per-customer" but "is a
total outage for every paying customer, caused by one customer we cannot
fully vet, an acceptable risk at the revenue this is expected to produce".
At low revenue the answer is plausibly yes, and it stops being yes at some
volume nobody can currently name.

**A prerequisite nobody has checked:** whether the provider's sub-account
boundary is an *enforcement* boundary for terms violations, or only a
billing and organisational convenience. If a provider locks the parent
account for a sub-account's mining, the middle row buys nothing and costs a
great deal. This question is not answered by the terms survey and must be
answered before the middle row is chosen.

## Churn Policy

**An instance destroyed before the minimum billable unit elapses is
non-refundable, and this must be stated at purchase.**

The reason is arithmetic rather than commercial. The provider has already
charged a full hour by the time the instance is ten minutes old; refunding
the customer for the fifty minutes they did not use means paying for them
out of margin. A refund policy that is generous about early destruction
converts every impatient customer into a direct loss, and an automated
system creates and destroys instances far more often than a human does.

Three consequences:

- The minimum billable unit is charged **at creation**, not at teardown.
  Settling less than the minimum at teardown reintroduces exactly the loss
  the minimum exists to prevent.
- Extending an instance past the minimum bills the additional time in the
  same units, so extension is not a way to buy cheaper minutes.
- The policy is stated in the offer text before purchase. A customer who
  destroys an instance after two minutes and is billed an hour has not been
  treated unfairly if they were told; they have been if they were not.

The one exception is a destruction caused by us: a provisioning failure, a
reconciler error, or an instance destroyed for credit exhaustion without
the warning described above. Those are refunded in full, and they are
distinguishable from customer-initiated destruction because the receipt says who
asked.

## Commercial Metrics

The measurements that would tell an operator whether the paid path is
working. None can be taken yet, and the first three are also the inputs to
any defensible price.

| Metric | Definition | Why it matters | Source once built |
|---|---|---|---|
| **Gross margin per compute-minute** | Revenue recognised per compute-minute minus the provider cost attributed to that minute, over a full billing period. | The single number the business rests on. A positive margin computed against a meter that disagrees with the supplier is not a margin. | Metered usage joined to the provider statement, per `OT-P1-005`. |
| **Rounding waste** | Provider-billed time minus customer-billed time, as a fraction of provider-billed time. | Decides whether warm pooling is worth building or whether a minimum billable unit alone suffices. | The rentals' own times against the provider's rounding rule in the catalogue. Computable without a provider statement, which makes it the cheapest of these to obtain. |
| **Meter-to-statement divergence** | Absolute difference between metered usage and the provider's own billing, per billing period, per provider. | Gate on any pricing conversation. This is the check that catches a metering bug before a customer does. | `OT-P1-005`. |
| **Release rate** | Reservations released as a fraction of reservations created. | A rising release rate means provisioning is failing more often, and each failure is a customer who asked for capacity and did not get it. A release rate near zero when failures are known to occur means the release path is not being called, which is worse. | `compute-manager meter reservations`. |
| **Grace-allowance usage** | Instances that entered the credit-exhaustion grace window, and how many were destroyed for non-payment. | Any destruction for non-payment is a product failure by the standard set above. This counts them. | The lifecycle's destruction reason. |
| **Free-path share** | Instances created against an operator's own credential versus a Vrooli-owned account. | The honest denominator for the whole hypothesis. If it stays near 100 percent after the paid path ships, the paid path has no customer. | Who pays, on each rental. |

## Validation Plan

- **Demand signal needed:** an operator who has the free path working and
  still asks for Vrooli-provisioned capacity. Anything short of that is
  interest in the capability rather than in paying for it.
- **The question that matters most:** whether not holding a cloud account
  is worth a margin. If a buyer is willing to open a Hetzner account, the
  free path is strictly better for them and the paid path has no
  customer. The paid path exists for the buyer who will not, or cannot,
  hold provider credentials at all.
- **Channel:** see [`GO-TO-MARKET.md`](GO-TO-MARKET.md).
- **Success threshold:** set against the project-level monetization
  taxonomy, not here.

### Revisit triggers

`path:../../docs/monetization/catalogs/CATALOG.md` requires a catalog revisit
trigger to be machine-evaluable and warns against phrasings like "revisit
when we feel ready". The triggers below are stated in that form. They are
document-local until a catalog record exists for this scenario, at which
point the operator who creates the node decides which of them the record
carries.

| Trigger | Evaluable as |
|---|---|
| The reserve, provision, settle spine holds against the fake provider | `api/internal/rental/credit_test.go` passes. |
| At least one real instance has completed the full lifecycle | `OT-P2-006` is met for one provider, with a settled hold. |
| The meter agrees with the supplier | Meter-to-statement divergence is **below 2 percent of the provider-billed total, over a full billing period, on the provider serving the majority of instance-hours**. Two percent is chosen as roughly one hour in fifty, which is the granularity Hetzner's own rounding imposes; it is a starting figure to be replaced by a measured one, not a derived bound. |
| Rounding waste is understood | Rounding waste has been computed over at least 30 completed instances, so the warm-pooling decision has a denominator. |
| Tier limits actually refuse | A reservation exceeding a seeded `compute_minutes` limit is refused in an integration test, and `undeclared_streams` from `offer-desk offers meters` no longer lists `compute_minutes`. |
| Demand exists | Count of identified buyers who have the free path available, understand it, and still ask to be billed, is `>= 1`. |

Before the first four hold there is no basis for a price, because nobody
knows what a compute minute actually costs to deliver here.

## Current Status

The meter, its declaration, the tier rows and the holds are built. The managed
offering remains a `hypothesis`. The prices, the bundle and the decision to sell at all remain operator
canon and are not decided here. No willingness-to-pay evidence exists.

Three claims in this document are sourced only by a retrieved-and-cited
artifact rather than by code, and are listed here so they are re-checkable:
the Hetzner rounding rule, the June 2026 price move, and the absence of any
published billing-latency SLA. All three, with retrieval dates, are in
[`../reference/provider-survey.md`](../reference/provider-survey.md).
It also lists three claims that nothing supports yet.

## Cross-References

- [`../../PRD.md`](../../PRD.md): product requirements
- [`GO-TO-MARKET.md`](GO-TO-MARKET.md): channel, launch motion, the launch-gating checklist and the operator-only promotion rule
- [`../reference/provider-survey.md`](../reference/provider-survey.md): resale clauses, rounding rules, the price move and the billing-latency finding, with retrieval dates
- [`../internal/DECISIONS.md`](../internal/DECISIONS.md): why Hetzner is first, why there is no stop, and the per-service annex method rule
- [`../internal/SECURITY.md`](../internal/SECURITY.md): account termination as a fleet-wide availability failure, and the missing per-tenant isolation
- [`../internal/PERFORMANCE.md`](../internal/PERFORMANCE.md): cost-relevant timing budgets, all targets
- [`../operations/OBSERVABILITY.md`](../operations/OBSERVABILITY.md): telemetry needed for business validation
- Paid-features contract: `path:../../docs/concepts/PAID_FEATURES.md`
- Project-level monetization strategy: `path:../../docs/monetization/README.md`
- Tier definitions and the `plan_tier` vocabulary: `path:../../docs/monetization/strategy/TIERS.md`
- Catalog lifecycle and revisit-trigger discipline: `path:../../docs/monetization/catalogs/CATALOG.md`
