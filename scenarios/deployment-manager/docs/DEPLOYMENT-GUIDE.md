# Deploy a cloud release

Choose **Deploy → Landing page** for the public site, or **Deploy → All apps and deployments** for a saved server profile. Select the environment and check the domain before preparing a build. A failed inventory check protects against placing an order while an existing server might be out of view. Reconnect and try again.

## Set up the destination

- **Landing Page Business Suite production** uses its existing deployment. Select **Inspect deployment** to compare the serving baseline with current health in Scenario to Cloud. If the expected target is missing, check the app, environment and access before setting up another server.
- **Other first deployments** start in Compute Manager and continue through **Set up the first deployment** in Scenario to Cloud. Return to the Cloud page and refresh the inventory. For a landing page preview, verify a separate Landing Page Business Suite staging target. The integrated Web Console staging order cannot create that target.

The legacy `web-console/staging` profile remains scoped to Web Console. Its saved DNS policy names `staging.vrooli.com`. Check for existing bindings before allocating that hostname. Never transfer an old approval to another scenario. See [deployment ownership](../../../docs/deployment/README.md#choose-the-thing-being-released).

Use an authorized operator session for the selected owners. Compute Manager requires personal local proof for enrollment and spending. Use each product's own setup to register access. Keep credentials out of source, forms and deployment manifests.

## Prepare and review

1. Choose **Prepare staging** or **Prepare an update**. Enter the exact release commit, version, responsible team and customer support contact. The commit needs the app's cloud manifest or staging template, producer declarations, UI sources and frozen lockfiles. The build owner must have a Linux signer configured.
2. Choose **Sign and run checks**. The app, commit, source archive, signer, destination and release policy are bound together. Test Genie checks Web Console's signed Linux archive or the LPBS Linux AppImage against the frozen source. If contact breaks after signing, reload the same page and choose **Resume preparation** to recover the saved request.
3. Review the audience and payment model. For updates, include the data compatibility decision. Choose **Prepare exact preview** and review the evidence, recovery options and any outstanding review work. A changed destination, receipt, policy or target needs a new review.
4. Hold the approval button only when ready to proceed. For legacy Web Console staging only, that authorizes the capped order and deployment. Scenario to Cloud asks Tunnel Manager for the DNS record for `staging.vrooli.com` before configuring HTTPS. A conflicting record stops the change. Other domains have no DNS permission from this profile.

## Follow progress and recover

Keep the operation link. Reopen it to view the server, downstream deployment, health observation, customer journey receipt and release history. A running server alone does not establish that the intended release is serving customers. Check both the active release and the public journey.

If a reply is lost, check the saved order before authorizing a retry. An outstanding order prevents another order for the profile. If Scenario to Cloud asks for input, open the linked deployment and use the original request key. Resume the saved operation after providing that input. Cancellation ends the wait and preserves the last confirmed managed DNS result. Reopen the same operation for a fresh observation. A server can continue accruing charges after cancellation.

If an activation receipt is over two hours old, Deployment Manager asks Scenario to Cloud to verify the active release on that same server. When the machine is unreachable or the active release has changed, inspect the deployment before continuing. A new observation still needs independent health and customer journey checks.

If verification fails, inspect the retained diagnostics. Governed rollback needs the original publication and the exact previous release. For a direct deployment without that binding, a release decision maker can check the serving bundle and close the failed attempt without promotion. This leaves the server unchanged. Teardown and other irreversible actions require a separate decision.

## Qualification status

The focused local tests cover the staging template and Bridge binding, DNS acknowledgements, candidate identity checks, interrupted preparation, release review and recovery. Browser rehearsals used simulated owners. A live provider quote, enrollment, DNS change, production rollout and external health verification still require an authorized operator run.

See the [Deployment Hub](../../../docs/deployment/README.md) and [release governance reference](internal/RELEASE-GOVERNANCE-REFERENCE.md) for ownership and evidence requirements.
