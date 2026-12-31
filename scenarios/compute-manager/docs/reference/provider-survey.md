# Provider Survey: Resale Terms And Billing Facts

May Vrooli buy capacity from a provider and let a customer use it, and how does that
provider bill? Each claim names the document, its date and its clause, so a person can
read it again before money moves. **This is not legal advice.**

It matters only for selling. Renting on a person's own account is between them and the
provider. Nothing in the app sells capacity, and a row here permits nothing: see the
[launch checklist](../business/GO-TO-MARKET.md#launch-gating-checklist).

**Not surveyed: RunPod and Shadeform.** Both can be connected, and nobody has read
whether their terms allow resale. Renting from RunPod is refused, because its containers can't
join. Shadeform passes on other providers' servers, so theirs
count too.

## How To Read Terms

- **General terms are not the whole contract.** Scaleway's are silent on resale, and its conditions for Instances forbid it and take precedence.
- **Permission has four shapes:** in the standard terms, after joining a programme, under a policy that can be withdrawn, or not at all.
- **The scope is one product.** Lightsail was read, not EC2, and Scaleway Instances, not Elastic Metal.
- **A provider's guides and marketing count for nothing.** Fly.io's guides recommend what its terms forbid.

## What Was Read, And When

| Provider | Documents read | Document's own date | Retrieved | Method |
|---|---|---|---|---|
| Hetzner Online GmbH | Terms and Conditions | Version 2.0.0, 27 October 2021 | 2026-09-03 | Direct fetch, two independent fetchers, identical text |
| DigitalOcean | Terms of Service; Partner Terms and Conditions | Partner Terms effective 15 April 2026 | 2026-09-03 | Direct fetch |
| Amazon Web Services | AWS Customer Agreement; AWS Service Terms | Customer Agreement last updated 14 August 2026; Service Terms last updated 1 September 2026 | 2026-09-03 | Direct fetch, two independent fetchers, identical text |
| Scaleway | General Terms of Service; Specific Conditions applicable to Instance Services; five further Specific Conditions | General Terms v17/07/2024 and v2026; Instance Specific Conditions v07/04/2026 | 2026-09-03 | Direct fetch of the published PDFs |
| Fly.io | Terms of Service | Effective 29 April 2026 | 2026-09-03 | Direct fetch |
| Linode / Akamai Connected Cloud | Akamai Master Services Agreement; Akamai Reseller Policy | MSA v1.4.0, updated 4 January 2023, effective 1 April 2020; Reseller Policy v1.0, updated 15 December 2019, effective 1 January 2020 | 2026-09-03 | Direct fetch |
| Vultr | Terms of Service; Acceptable Use Policy; Partner Program Terms | ToS 28 March 2024; AUP 11 March 2026; Partner Terms 20 September 2021 | Archived captures, not live: ToS and Partner Terms captured 2026-06-14, AUP captured 2026-05-17 | Common Crawl WARC byte-range fetches. See the caveat below |

**The Vultr rows are archived captures. Read the live terms before use.** `vultr.com`
answers HTTP 403 to every fetcher tried. The quotations come from Common Crawl records.

The Akamai agreement is the operative one for Linode: `www.linode.com/legal-tos/` is gone.

## Resale And Third-Party Use

| Provider | May a customer let a third party use the capacity? | Governing clause | Programme required? | Per-end-customer acceptance? | Revocable? |
|---|---|---|---|---|---|
| **Hetzner** | **Yes, by the standard terms** | T&C §7.1 | No | No | Only by terminating the contract |
| DigitalOcean | Yes, but only inside the Partner Program | Partner Terms §1.1, §1.3 | Yes | **Yes, each End Customer individually** | Yes, on programme termination |
| Linode / Akamai | Prohibited by default; granted on consent to the Reseller Policy | MSA §4.4; Reseller Policy §2 | Yes, consent to the reseller SUP or SPA | Written contract required with every end user | **Yes, "revocable by Linode at any time"** |
| Scaleway | **No, for Instances**; the other product lines are silent | Instance Specific Conditions, resale undertaking | n/a | n/a | n/a |
| AWS (Lightsail) | No | Customer Agreement §6.4(c) | Solution Provider or Distribution Program, neither self-serve | n/a | n/a |
| Fly.io | No | ToS §1.4(d) | No programme exists | n/a | n/a |
| Vultr | No, without written permission | AUP; ToS §5(b)(ii) | Signed Partner Agreement; programme acceptance alone is **not** sufficient | n/a | n/a |

Three of seven permit resale in some form, and Hetzner is the only one whose standard
terms are enough.

## Per-Provider Detail

### Hetzner Online GmbH

Terms and Conditions, Version 2.0.0, last updated 27 October 2021, retrieved
2026-09-03.

§7 is headed *Use by third parties*. §7.1, verbatim:

> The Customer is entitled to grant third parties a contractual term of use to
> any services the Customer orders from Hetzner. In this case, the Customer
> nevertheless remains the sole contractual partner. The Customer continues to be
> solely and fully liable for compliance with the contractual agreements between
> us and the Customer.

§7.2 requires the customer to ensure legal and contractual provisions are
followed at the time of transfer. §7.3 makes the customer fully liable for the
third party's breaches and indemnifies Hetzner against claims.

The document never says *resell*, so a search for that word finds nothing.

**What can cost us the account** is §8.3, verbatim:

> The operation of applications for mining cryptocurrencies remains prohibited.
> These include, but are not limited to, mining, farming and plotting of
> cryptocurrencies.

followed by:

> We are entitled to lock the Customer's access to their Hetzner services or
> account in the event of non-compliance.

So a customer who mines on capacity Vrooli bought is Vrooli's breach, and Hetzner may lock
the whole account. §5.2 allows the same for (d)DoS and open relays, "without prior notice".

§9.2 makes the customer liable for all
direct and indirect damages arising from a §8 breach, including legal defence
costs. §1.3 reserves Hetzner's right to change the terms, the System Policies
and the prices on notice through the customer account or by email.

### DigitalOcean

Terms of Service and Partner Terms and Conditions, retrieved 2026-09-03.
Partner Terms effective 15 April 2026.

The general Terms of Service do contemplate third parties: §4.4 defines "End
Users" to include parties who access your Services Content "including via
resale", and §4.5 makes you responsible for their compliance. Read alone this
looks permissive.

The Partner Terms are the operative document. §1.1, verbatim in part:

> Subject to the terms and conditions of the Partner Terms and the other Partner
> Program Documents, we authorize you to promote and/or resell the Services to
> end customers ("End Customers") in the Territory in accordance with the Program
> Track(s) for which you are approved.

Authorization is a grant, and it is conditional on approval for a Program Track.
The clause that blocks a white-label subscription is §1.3, verbatim in part:

> If you are participating in any Program Track that involves the reselling of
> Services, you are responsible for ensuring that each End Customer agrees to the
> End Customer Terms in a manner that is legally binding upon the End Customer.
> We may refuse to enable or provide Services to an End Customer until we have
> confirmed (either through an End Customer's acceptance of the End Customer
> Terms through our site or through written documentation from you) that the End
> Customer has accepted the End Customer Terms.

§1.3 also forbids adding to or varying the End Customer Terms, allowing the
partner to set only pricing and payment terms.

### Amazon Web Services

AWS Customer Agreement, last updated 14 August 2026, retrieved 2026-09-03. The
surveyed product was Lightsail, but §6.4 governs "the Services" generally.

§6.4 *Restrictions*, verbatim:

> Neither you nor any End User will use the AWS Content or Services in any manner
> or for any purpose other than as expressly permitted by this Agreement. Neither
> you nor any End User will, or will attempt to (a) reverse engineer, disassemble,
> or decompile the Services or AWS Content or apply any other process or procedure
> to derive the source code of any software included in the Services or AWS
> Content (except to the extent applicable law doesn't allow this restriction),
> (b) access or use the Services or AWS Content in a way intended to avoid
> incurring fees or exceeding usage limits or quotas, or (c) resell the Services
> or AWS Content.

Clause (c) is a flat prohibition rather than a gate. §2.5 makes the customer
responsible for End Users' compliance and requires immediate suspension on
becoming aware of a violation.

The gated paths are the AWS Solution Provider Program and the AWS Distribution
Program. Neither is self-serve; entry runs through an AWS Distributor. **The
text of the AWS Distribution Seller Agreement was not retrieved**, so nothing is
claimed about its contents.

### Scaleway

General Terms of Service (v17/07/2024 and the 2026 revision) and six Specific
Conditions PDFs, all retrieved 2026-09-03.

The General Terms of Service are silent on resale in both the 2024 and 2026
versions. The Specific Conditions applicable to Instance Services, version of
07/04/2026, state their own precedence, verbatim:

> The Specific Conditions herein supplement the provisions of the General Terms
> of Service. The provisions of the Specific Conditions shall take precedence
> over those of the General Terms of Service, in the event of any conflict
> between the two.

and then, verbatim:

> The Client undertakes not to resell the subscribed Instances to third parties.

**The prohibition is Instance-specific and does not generalise.** The Specific
Conditions for Bare Metal, Dedibox VPS, Containers, Storage, AI Services and Web
Hosting are all silent on resale. Bare Metal goes further and contemplates the
opposite, verbatim:

> The Client acknowledges that it is the administrator of the Dedicated Server
> made available to it as part of the Services, and might therefore be considered
> as a "hosting service provider" within the meaning of the Digital Services Act
> Regulation 2022 (EU) 2022/2065.

So Elastic Metal stays open where Instances are closed.

### Fly.io

Terms of Service, effective 29 April 2026, retrieved 2026-09-03.

§1.4 *Restrictions*, verbatim:

> Customer will not, and will not permit any Authorized User or other party to:
> (a) knowingly interfere with or disrupt the integrity or performance of the
> Fly.io Services or the data contained therein; (b) reverse engineer, disassemble
> or decompile any component of the Fly.io Services; (c) interfere in any manner
> with the operation of the Fly.io Services or the hardware and network used to
> operate the Fly.io Services; (d) sublicense any of Customer's rights under this
> Agreement, or otherwise use the Fly.io Services for the benefit of a third
> party; (e) modify, copy or make derivative works based on any part of the
> Fly.io Services; or (f) otherwise use the Fly.io Services in any manner that
> exceeds the scope of use permitted under this Agreement.

Clause (d) is the operative one, and the framing matters: **the agreement never
uses the word "resell" at all.** The prohibition is on the underlying conduct,
"use the Fly.io Services for the benefit of a third party", which is broader
than resale and would also capture free hosting and agency work.

Two clauses make (d) unambiguous. §1.1 grants "a non-sublicensable,
non-transferable, non-exclusive subscription to, solely for Customer's internal
use". The §13 definition of "Authorized User" covers only "Customer's employees,
agents, and independent contractors". There is no End User concept anywhere in
the agreement, and no reseller programme: `/legal/reseller` and `/legal/partner`
both return 404.

### Linode / Akamai Connected Cloud

Akamai Master Services Agreement (v1.4.0, updated 4 January 2023, effective
1 April 2020) and Akamai Reseller Policy (v1.0, updated 15 December 2019,
effective 1 January 2020), both retrieved 2026-09-03.

MSA §4.4 is headed *Resale Prohibited*, verbatim:

> Covered Users are prohibited from selling or reselling any Service unless you,
> on behalf of yourself and all Covered Users, consent to the appropriate
> reseller SUP or SPA without exception.

Two fetches differed on the last words, "without exception". The rule was the same.

"Covered Users" means "you, your Representatives, your End Users, and the End
Users of your Representatives". MSA §2.3 makes the account holder responsible
and liable for all activities associated with the account, and §4.2 requires
ensuring all Covered Users comply with the Terms of Service.

The Reseller Policy is the SUP that §4.4 points at. §1 lists the Eligible
Services, which include Standard, Dedicated, High Memory and Graphics Cloud
Compute. §2, verbatim in part:

> Linode grants Reseller a non-exclusive, revocable right to resell the Eligible
> Services solely to Qualified End Users ... this right is non-exclusive and
> revocable by Linode at any time

§3 requires a written contract with every end user carrying the data-processing
and supplemental-use-policy flow-down. §4.1 makes the reseller solely
responsible for end-user use and disputes. §5 is the channel prohibition,
verbatim:

> Reseller is strictly prohibited from marketing, soliciting, or selling any
> Eligible Service to any current customer of Linode, provided that Reseller is
> not prohibited from responding to any inbound inquiry from any customer,
> including customers of Linode.

### Vultr

Terms of Service (28 March 2024), Acceptable Use Policy (11 March 2026) and
Partner Program Terms (20 September 2021). Archived captures rather than live
retrievals; see the provenance caveat above.

The operative written-permission requirement is in the **Acceptable Use Policy**,
not the Terms of Service, verbatim:

> You agree NOT to attempt to resell Vultr's products and/or access to the
> Services without our written permission.

The Terms of Service §5(b)(ii) restriction is broader but weaker as a resale
rule, verbatim in part:

> You may not: ... (ii) reproduce, modify, prepare derivative works based upon,
> distribute, license, lease, sell, resell, transfer, publicly display, publicly
> perform, transmit, stream, broadcast or otherwise exploit the Services except
> as expressly permitted by Vultr

The Partner Program Terms explicitly refuse to be the written permission,
verbatim:

> Acceptance into the Program alone does not authorize you to resell or
> sublicense Vultr services.

Authorization needs a separately signed Partner Agreement.

### Akash Network

Terms of Service and the Console terms were read on 2026-12-24; the Console
terms page returned no readable clauses, so no resale wording was captured for
either. What was read, from Akash's own documentation:

- A lease is funded from an **escrow** of about two days' cost per deployment;
  unused money returns when the lease closes. With no credit left the escrow
  runs down and the deployment closes.
- There is **no useful off state**: closing a lease deletes its data, including
  persistent volumes.
- A lease's price is quoted **per block** in the chain's own token (`uakt` on
  mainnet, `uact` on a sandbox chain), not in dollars. Turning that into a
  monthly figure needs a block interval, the token's base-unit scale and an
  exchange rate — each a sourced fact, never a default.
- An account key can be limited to a role, so a **read-only key** is possible;
  no key can only close a lease.
- Billing and spend are read per **wallet address**, not per deployment.

Because the terms page was unreadable, treat resale and third-party use as
unconfirmed: this app connects a person's own wallet and uses it only for what
they allow, and nothing here resells.

## Billing Facts

Read on 2026-09-03 in the providers' public documentation. What an adapter uses is data in
`api/internal/accounts/catalogue.go`.

### Hetzner rounds up to whole hours

> We always round up the hourly usage of a server. If you create a server just
> for a few minutes, we will still bill you for one whole hour.

> Your server's bill will never exceed its monthly price cap... we will bill you
> for the minimum amount, whether that is the monthly price cap OR the hourly
> price multiplied by the number of hours you used the server.

A server costs `min(monthly cap, whole hours * hourly price)`. The cap is for each server,
so many short rentals get no protection: fifty of ten minutes cost fifty hours.

### Hetzner raised prices on 15 June 2026

For all cloud plans and dedicated servers, but only "new orders and rescales of existing
servers", so **resizing takes the new price**. Hetzner published no percentages. These are
computed from its old and new monthly prices:

| Line | What it is | Region | Derived increase |
|---|---|---|---|
| CX | Cloud shared vCPU, Intel/AMD | Germany, Finland (EU only) | +30.8% to +37.6% |
| CAX | Cloud shared vCPU, Arm | Germany, Finland (EU only) | +30.2% to +33.4% |
| CPX | Cloud shared vCPU, AMD | Germany, Finland | +143.9% to +175.4% |
| CPX | Cloud shared vCPU, AMD | USA | +166.8% to +209.0% |
| CPX | Cloud shared vCPU, AMD | Singapore | +50.8% to +93.9% |
| CCX | Cloud dedicated vCPU | Germany, Finland | +113.4% to +173.1% |
| CCX | Cloud dedicated vCPU | USA | +107.1% to +157.4% |
| CCX | Cloud dedicated vCPU | Singapore | +65.3% to +110.7% |

### DigitalOcean bills by the second

Since 1 January 2026, with "a minimum charge of 60 seconds or $0.01, whichever is higher".
Bundled CPU Droplets cap at 672 hours a month. v5-configuration Droplets have no cap.

### No provider says how late its bill may be

AWS says "about 24 hours" and adds that some data may come later. DigitalOcean, Vultr and
Hetzner say nothing, and nothing was found for Linode, Scaleway and Fly.io. So the
comparison with the bill accepts any delay and corrects the past. Don't write a limit in
hours unless we measured it, with the method and the date.

## Not Shown Here

Other documents say these, and nothing read for this survey supports them. Find a source
for each provider before any of it is published.

- A server that is switched off costs the full price at five of the seven providers.
- Hetzner bills outgoing traffic only, and AWS's small servers count incoming traffic too.
- Hetzner includes twenty times DigitalOcean's traffic.

## When To Read Again

- Before selling capacity of any provider: its rows, with the new version and date in the table above.
- Before the first paying customer: Hetzner §7.1 and §8.3. Hetzner may change its terms on notice (§1.3).
- When a provider is added to the catalogue: add its row, or its name to "Not surveyed".
