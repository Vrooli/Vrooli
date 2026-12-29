# Website and staging

Open **Website** on the Street to check the public landing page. The initial address is vrooli.com. To inspect another site, expand **Health and release details** and choose **Connect another site**. The browser remembers the last existing site you selected. An address alone grants no deployment access.

## Read the evidence

| Signal | What the operator can conclude |
| --- | --- |
| Live | The HTTPS homepage answered at the displayed time. Refresh the stamp to repeat the checks. |
| Public mode | Waitlist comes from public branding. When it’s off, Testing or Live catalog describes the public pricing environment. Neither proves checkout. |
| Build | The public UI and API report a runtime identity. If the two local Landing Page Business Suite services are ready and agree, Website compares the public build to the local running build. A difference does not tell you which is newer. |
| Deployment recorded | Scenario to Cloud signed an activation for this domain, deployment, server and bundle. The date refers to that event. A signed bundle may have no clean source record. |
| Source | When the signed bundle matches a complete release with a clean Git commit, Deployment Manager compares the commit to local Git HEAD. A change can be unrelated to this site. |
| Customer checks | Run checks reads the Linux Web Console download endpoint, anonymous session response, public price catalog and service dependencies. A sign-in requirement leaves installation and customer access unverified. |

Use **Resolve gaps** for an investigation with explicit permissions. A successful service probe cannot establish a completed installation, authenticated session or purchase. Candidate qualification and post-deployment verification remain part of [cloud review](DEPLOYMENT-GUIDE.md).

## Change the waitlist

Under **Public mode**, choose **Enable waitlist** or **Show landing page**. Check the domain and confirm. This changes one setting through the local Landing Page Business Suite remote profile. The operator must have human release access and one matching HTTPS administrator session with current verification. Deployment Manager reads the public configuration again before showing success. If access expires or the result is unclear, refresh before retrying. **Manage in site admin** opens the public site's own administrator workflow.

## Connect and update

Deployment Manager reads Scenario to Cloud inventory separately from the public website. If that fails, use **Get help** to check access and refresh the list. A verified interactive session can be relayed to the discovered loopback owner. Background reads require the scoped Scenario to Cloud reader.

Website automatically checks signed history for a single server or the most recent dated deployment. A tie or an undated group requires selecting a server. Choosing **Prepare update** lets you inspect each server separately. If a signature is unavailable, **Cloud record** shows the owner’s recorded deployment date and **Inspect history** opens the matching Scenario to Cloud history. Neither record proves what public visitors see today.

For an existing deployment, match the exact domain, environment and machine. If the machine or deployment timestamp changes during confirmation, refresh and review the new record. Confirming the server opens a signed build review. Select a commit and version and enter the responsible team and contact. Only the reviewed release action can publish it.

For a new site, choose **New site**, enter the domain and select **Choose server**. If there is no matching deployment, **Prepare here** opens Scenario to Cloud inside Website. The same control appears under **Staging** for a new preview. Enter the server address, check credentials, build the bundle and review preflight. The final plan requires separate approval. Opening the wizard never orders a machine or publishes the site.

**Close and refresh** rechecks cloud inventory. Only the refreshed owner list can establish a connection. Drafts for different domains and environments stay separate. **Open separately** opens the same scoped wizard if a login or browser policy prevents embedding. **Choose a server** opens Compute Manager for machine selection.

The wizard stays on Scenario to Cloud’s origin. Its UI server allows the Deployment Manager scenario through the shared frame policy. Website accepts the discovered local owner port or matching HTTPS tunnel sibling. Other networks use the separate window. Only the app, domain and environment enter the link. The parent checks the frame and origin before displaying a progress label. Credentials and approvals never pass through this channel.

**Staging** uses a separate Landing Page Business Suite deployment at the staging subdomain. Confirm private access, separate data and test payment credentials before proceeding. Check existing DNS bindings first, particularly the legacy Web Console policy for staging.vrooli.com. That policy cannot authorize a landing page order. No server is ordered by opening this page.

## API

- `GET /api/v1/website?domain=vrooli.com` checks the public signals with an eight-second deadline. The optional `local_build` comes from the lifecycle’s local UI and API health checks with a 1.5-second deadline. Add `&checks=customer` to include the anonymous download and session checks.
- `GET /api/v1/website/release?domain=vrooli.com&deployment=…` reads signed production history. For a preview, use its staging domain and add `&environment=staging`. A verified result includes the server, bundle digest and observation time. The commit appears only with matching clean source. Unavailable or mismatched evidence leaves freshness unknown.
- `POST /api/v1/website/mode` accepts a domain, an explicit boolean `enabled` and `confirm` set to `change-public-waitlist`. It requires an independent human release decision. Landing Page Business Suite owns the authenticated write.
