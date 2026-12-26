# Nashira delivery roadmap

Start with the [operator guide](../README.md) and [shop contract](guides/shops.md). Use the [requirements](../requirements/index.json) for the test mapping. An entry in the catalog describes a shop’s rules. Only a receipt for the selected app and file can show what happened there.

## Evidence needed for release

| Workflow | Local evidence | Remaining acceptance check |
| --- | --- | --- |
| Street and Office | Chrome replays profile creation, listing persistence and six tabs on phone and desktop. Calendar tests exercise expiry and seller dependencies. | Repeat through the authenticated running scenario and confirm delivery to a real device. |
| Website and Linux | Tests bind an approval to a candidate and separate trial receipts from the public pointer. | With the operator’s decision for one version, observe the public download, close it, reopen it and verify customer access. |
| Shopper | An isolated Linux guest installs Aquila, exercises the terminal and retains saved work across automatic restart. | Qualify a network-isolated online provider, verify provider checkout in test mode and repeat after repairs. |
| Versions | The [packaged Linux check](../../../.vrooli/work/deployment-manager-redesign/audit/update-trials/README.md) recovered after a failed launch and kept the saved document. The Street links the affected profile to its trial and stable version. | Verify delivery through the approved public object store and measure how often release notes need edits. |
| Money and People | Checkout evidence and support messages are separate from settlement and refund execution. | Reconcile fees, payouts and refunds against provider statements. Verify alert delivery. |
| Desktop checks | [Named reports](guides/device-receipts.md#ask-someone-to-check-a-desktop-build) preserve clean-start, identity, warning and update observations. Windows and Mac links require a matching local package. | Confirm delivery and update on clean machines with independently captured evidence. |
| Repair checks | [Repeat a failure](guides/device-receipts.md#check-a-repair-against-a-failure) with the original tester on another build. A failed update can prevent checking saved work. Both reports remain available. | Confirm the repair with an independent tester and compare with the customer’s original report. |
| Phone checks | [Named observations](guides/device-receipts.md#ask-someone-to-check-a-phone-build) bind one report to a specific build, channel and second workspace member. | Collect independent device and store evidence for both phone platforms. A manual report leaves the release gate unchanged. |
| Native and directory shops | Each connected owner reports what it prepared. Missing credentials and missing evidence leave work outstanding. | Collect native signing and store receipts, then install through each storefront on a clean device. |

A store account, a payment decision and a publication decision each belong to the operator. The same applies to making this service available to other sellers. Treat that as a separate product decision.

## Where to continue

1. Start with [the validation record](../../../.vrooli/work/deployment-manager-redesign/audit/RESULTS.md). Each row links a design commitment to evidence and identifies the decision or observation still needed. A successful local check covers only the operation it exercised.
2. For an approved website release, compare the proposed audience, file digest and destination revision with the review. Stop when they differ. Use the [shop guide](guides/shops.md) to investigate missing evidence. After an ambiguous response, reconcile the recorded operation before trying again.
3. Record the first failed customer step, the expected behavior and the evidence from that step. Repair the owning adapter and rerun the same journey on a clean device. Follow the [installation receipt guide](guides/device-receipts.md) to retain the device and version evidence.
4. Keep payment-provider reconciliation and phone notifications separate from message ingestion. The [Money and People guide](guides/money-people.md) describes the local projections. Preserve the provider reference and currency when investigating any difference.
5. Use observed customer failures to prioritize recurring repairs before adding another shop. A proposed destination needs an owner, an independent way to observe its state and an explicit recovery policy.

## Work owned elsewhere

| Work | Owner and acceptance condition |
|---|---|
| Dependency analysis and substitution | Scenario Dependency Analyzer owns the graph and swap recommendations. Verify the chosen build with the resulting dependency set. |
| Bundle construction and platform packaging | The relevant packaging scenario owns the artifact. Windows path handling, macOS notarization, Linux launch permissions and architecture support require platform-specific installation receipts. |
| Cloud target changes | Review and recovery remain available through the release dossier. Scenario to Cloud owns execution and reports target health. |
| Hosted downloads and updates | Landing Page Business Suite enforces public access and trial admission. The desktop runtime owns installation and recovery on the customer machine. |
| Future build and enterprise work | Caching, delta updates, new infrastructure providers and disconnected distribution need separate owner plans and measured demand. They confer no additional shop availability. |

For implementation ownership see [domains](concepts/DOMAINS.md). The [progress log](PROGRESS.md) preserves earlier engineering milestones.
