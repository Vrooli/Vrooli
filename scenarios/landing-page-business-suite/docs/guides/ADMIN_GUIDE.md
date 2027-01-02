---
title: "Admin Portal Guide"
description: "How to use the admin portal to manage your landing page"
category: "getting-started"
order: 2
audience: ["users", "marketers"]
---

# Admin Portal Guide

This guide covers the admin portal for the Landing Page Business Suite. It is grounded in the UI navigation config, admin page catalog, and route map:
- [CODE: ui/src/surfaces/admin-portal/config/navigation.ts#NAVIGATION_CONFIG]
- [CODE: ui/src/surfaces/admin-portal/config/adminPages.ts]
- [CODE: ui/src/App.tsx]

## Accessing the Admin Portal

- Login URL: `http://localhost:<port>/admin/login`
- Admin home after login: `http://localhost:<port>/admin`
- The admin portal is not linked from the public landing page.

### Admin Credentials

There is no built-in password. The admin account is seeded on startup:

- **Email:** `admin@localhost`, unless `ADMIN_DEFAULT_EMAIL` is set.
- **Password:** the operator-provisioned `admin-default-password` credential. Set or reset it with:

  ```bash
  vrooli credentials provision --identity vrooli/landing-page-business-suite --field admin-default-password
  vrooli scenario restart landing-page-business-suite
  ```

  The value is read from stdin. On restart, the credential is applied to the seeded admin only while
  that account still uses the bootstrap email; after you change the email in `/admin/profile`, the
  account is yours and restarts leave it alone.

#### Recover a locked-out administrator

If you no longer know the admin password, use one of these operator-only paths.
None of them require the current password, and none are reachable from a
browser session.

- **Same host:** `landing-page-business-suite admin-credential-reset --email <email> --new-password-stdin`
  reads the new password from stdin. When the account still uses the bootstrap
  email it also rotates the `admin-default-password` authority value, so a
  restart keeps the reset.
- **Local control plane → deployment:** the deployment declares
  `admin-default-password` as a managed credential, so rotating it through
  `scenario-to-cloud` distributes the new value over the deployment transport
  and restarts the consumer automatically:

  ```bash
  printf '%s' "$NEW_PASSWORD" | scenario-to-cloud credential rotate \
    --deployment <deployment-id> \
    --binding <admin-default-password-binding-id> \
    --value-stdin
  ```

  A local LPBS with a stored remote profile can also proxy the recovery call
  without an interactive session on the VPS:
  `landing-page-business-suite admin-credential-reset --profile-tag prod --new-password-stdin`.
- **Unknown or unreachable email:** pass `--new-email` to
  `admin-credential-reset` to set a sign-in email you control.

A password reset revokes the account's other sessions and records an
`admin_credential_reset` security event.

If the credential is not provisioned, development starts generate a random one-time password nobody
knows, and production refuses to start. Two-factor sign-in applies only after you enroll it in
`/admin/profile`.

## Admin Navigation Map

This section mirrors the UI navigation config. If you update `NAVIGATION_CONFIG`, update this map.

### Direct Links

- Home (`/admin`): Admin overview with quick flows, stats, and reset controls.
  - [CODE: ui/src/surfaces/admin-portal/routes/AdminHome.tsx]
- Docs (`/admin/docs`): Built-in documentation viewer backed by `docs/manifest.json`.
  - [CODE: ui/src/surfaces/admin-portal/routes/DocsViewer.tsx]
  - [CODE: docs/manifest.json]

### Landing

- Dashboard (`/admin/landing`): Landing page health, quick flows, and resume actions.
  - [CODE: ui/src/surfaces/admin-portal/routes/LandingDashboard.tsx]
- Customization (`/admin/customization`): Manage landing variants, sections, and weights.
  - [CODE: ui/src/surfaces/admin-portal/routes/Customization.tsx]
- Analytics (`/admin/analytics`): Conversion metrics and variant performance.
  - [CODE: ui/src/surfaces/admin-portal/routes/AdminAnalytics.tsx]
- Branding (`/admin/branding`): Site identity, SEO defaults, and coming soon settings.
  - [CODE: ui/src/surfaces/admin-portal/routes/BrandingSettings.tsx]
- Agent (`/admin/customization/agent`): Trigger AI-powered landing improvements.
  - [CODE: ui/src/surfaces/admin-portal/routes/AgentCustomization.tsx]

### Billing

- Dashboard (`/admin/billing-home`): Stripe readiness, plans status, and quick flows.
  - [CODE: ui/src/surfaces/admin-portal/routes/BillingDashboard.tsx]
- Stripe (`/admin/billing`): Configure Stripe keys and webhook settings.
  - [CODE: ui/src/surfaces/admin-portal/routes/BillingSettings.tsx]
- Plans (`/admin/tiers`): Subscription tier management (marked as "Soon" in UI).
  - [CODE: ui/src/surfaces/admin-portal/routes/TiersManagement.tsx]
- AI Keys (`/admin/api-keys`): Manage supported legacy/BYOK provider keys. The
  OpenRouter credential is managed by the shared resource credential authority
  and is not configured here.
  - [CODE: ui/src/surfaces/admin-portal/routes/APIKeysSettings.tsx]

### Apps

- Dashboard (`/admin/apps`): App distribution health and usage quick flows.
  - [CODE: ui/src/surfaces/admin-portal/routes/AppsManagement.tsx]
- Downloads (`/admin/downloads`): App registry, installers, hosting, and artifacts.
  - [CODE: ui/src/surfaces/admin-portal/routes/DownloadSettings.tsx]
- Remote Profiles (`/admin/remote-profiles`): Remote admin sessions for deployed suites.
  - [CODE: ui/src/surfaces/admin-portal/routes/RemoteProfiles.tsx]
- Usage (`/admin/usage`): Monthly AI credit usage reporting.
  - [CODE: ui/src/surfaces/admin-portal/routes/UsageDashboard.tsx]
- Tier Limits (`/admin/tier-limits`): Credit limits per subscription tier.
  - [CODE: ui/src/surfaces/admin-portal/routes/TierLimitsSettings.tsx]
- App Limits (`/admin/app-limits`): Per-app quota configuration.
  - [CODE: ui/src/surfaces/admin-portal/routes/AppLimitsSettings.tsx]

### Users

- Dashboard (`/admin/users`): User activity, feedback, and waitlist stats.
  - [CODE: ui/src/surfaces/admin-portal/routes/UsersDashboard.tsx]
- Accounts (`/admin/accounts`): User accounts, subscriptions, and sessions (UI marks as "Soon").
  - [CODE: ui/src/surfaces/admin-portal/routes/UserAccounts.tsx]
- Feedback (`/admin/feedback`): Triage user feedback and requests.
  - [CODE: ui/src/surfaces/admin-portal/routes/FeedbackManagement.tsx]
- Waitlist (`/admin/waitlist`): Coming soon signups and toggle.
  - [CODE: ui/src/surfaces/admin-portal/routes/WaitlistManagement.tsx]

### Account

- Profile (`/admin/profile`): Update admin email and password.
  - [CODE: ui/src/surfaces/admin-portal/routes/ProfileSettings.tsx]

### Deep Links Used By Editors

- Presentation Editor (`/admin/presentation/:variantSlug`): Configure app and bundle pages, inspect private previews, save drafts, publish and roll back revisions.
  - [CODE: ui/src/surfaces/admin-portal/presentation/PresentationAdminPage.tsx]
- Variant Editor (`/admin/customization/variants/:slug`): Edit experiment metadata and inspect retained legacy snapshots.
  - [CODE: ui/src/surfaces/admin-portal/routes/VariantEditor.tsx]
- Former Section Editor (`/admin/customization/variants/:variantSlug/sections/:sectionId`): Redirects old bookmarks to the typed Presentation Editor.
  - [CODE: ui/src/surfaces/admin-portal/routes/SectionEditor.tsx]
- Analytics Variant Shortcut (`/admin/analytics/:variantSlug`): Opens analytics pre-filtered to a variant.
  - [CODE: ui/src/surfaces/admin-portal/routes/AdminAnalytics.tsx]

## Admin Home

The Admin Home page (`/admin`) is a quick-entry dashboard for the entire suite. It provides:
- Quick links to Landing, Billing, Apps, and Users dashboards.
- Snapshot stats (active variants, traffic allocation, Stripe readiness, live variant).
- A preview shortcut to the public landing page.
- A "Danger Zone" to reset the demo data when needed.

## Landing Management

### Landing Dashboard

Use the Landing dashboard (`/admin/landing`) for at-a-glance landing health and quick flows. It highlights:
- Current live variant and resolution status.
- Variant health summaries and traffic allocation.
- Resume shortcuts for the last variant or analytics view.

### Customization (Experiments and Presentations)

The Customization page (`/admin/customization`) is the hub for A/B testing:
- Create, edit, archive, and delete variants.
- Adjust traffic weights (relative weights; all-zero means an even split).
- Open variant metadata or the typed Presentation Editor.

#### Variant Editor

The Variant Editor (`/admin/customization/variants/:slug`) lets you:
- Update variant metadata (name, slug, axes).
- Inspect retained legacy section records and export/import recovery snapshots.
- Open the Presentation Editor for the current public page model. Editing old
  snapshot JSON does not publish a typed presentation.

#### Presentation Editor

Open `/admin/presentation/:variantSlug` for an explicit experiment. The typed
document contains bundle membership, each app's page, ordered blocks, localized
copy, capability status, safe action references and asset references.

- Edit the complete document and review validation errors before saving.
- Local preview resolves valid edits after a 300ms debounce without saving.
  Desktop uses adjacent editing and preview columns; narrow screens stack them.
  Invalid edits hide the obsolete preview while keeping the source text.
- Save a draft without changing the public page.
- Switch explicitly to saved-revision inspection at `/` or `/apps/:slug`, with the requested locale.
  This stays inside the authenticated editor and is marked as private preview.
- Publish the saved draft only after confirming the revision and generation.
  The server qualifies capability and asset references before activation.
- Roll back to a retained published revision through the same guarded controls.

Generation conflicts require a deliberate reload or reconciliation; they do not
overwrite another editor's work. Missing owner evidence is a publication error,
not permission to fabricate an available claim. The private renderer is shared
with public pages, but preview actions do not perform purchases or downloads.
Legacy section-editor URLs redirect here; Browser Automation Studio recovery
material remains available separately.

### Analytics

The Analytics page (`/admin/analytics`) shows:
- Total visitors, conversions, and conversion rate.
- Variant comparisons with conversion and trend signals.
- Filters for time range and variant.

### Branding

The Branding page (`/admin/branding`) configures:
- Site identity (name, tagline, logos, favicon).
- SEO defaults and social previews.
- Support contact channels.
- Coming soon messaging that pairs with the Waitlist page.

### Agent Customization

The Agent page (`/admin/customization/agent`) triggers AI-assisted landing improvements. Provide:
- A brief describing goals and target audience.
- Optional asset URLs.
- Optional preview mode to review changes before applying.

## Billing and Monetization

### Billing Dashboard

Use the Billing dashboard (`/admin/billing-home`) to:
- Check Stripe readiness.
- Jump to Stripe settings, plans, and AI key management.

### Stripe Settings

Use **Billing → Stripe** (`/admin/billing`) for the non-secret Stripe settings
and configuration status. Secret values are write-through authority values;
provision them through Vrooli onboarding or the governed credential command,
then use this page to confirm the active mode and redacted status. Deployment
readiness is the authoritative check for missing mode-specific fields,
catalog alignment, HTTPS origin, and public webhook reachability.

The Stripe page (`/admin/billing`) configures:
- Publishable key, secret key, and webhook secret.
- Status indicators for each key.

Related reference docs:
- [DOC: docs/reference/STRIPE_WEBHOOKS.md#stripe-webhooks--signing-secret]
- [DOC: docs/reference/STRIPE_RESTRICTED_KEYS.md#stripe-restricted-keys]

### Plans (Coming Soon)

The Plans page (`/admin/tiers`) is a placeholder. Use:
- Tier Limits for credit allocations.
- Stripe settings for price configuration.

### AI Keys

The AI Keys page (`/admin/api-keys`) lets you:
- Add, test, enable/disable, and remove provider keys.
- Configure the fallback keys used when customers do not provide their own.

## Apps and Usage

### Apps Dashboard

The Apps dashboard (`/admin/apps`) focuses on distribution readiness:
- Downloads health (apps configured, platforms, store links).
- Quick links to Downloads, Usage, Tier Limits, and App Limits.

### Downloads

The Downloads page (`/admin/downloads`) manages:
- App registry entries and read-only installer versions.
- Installer hosting, storage settings, and artifacts.
- Previewing the public landing page download section.

Upload stores an installer for review. Saving an app changes listing details only. Omit `platforms` from REST and Connect writes. Use Deployment Manager to promote a complete release with its notes. Paid installers require an entitlement.

The Hosting tab's storage wizard configures the S3-compatible bucket that holds
installer artifacts. Bucket, region, and prefix open with sensible defaults
(`<bundle-key>-downloads`, `us-east-1`, `artifacts`) that you can override before
saving. `delivery-s3-access-key-id` and `delivery-s3-secret-access-key` are
required; `delivery-s3-session-token` is optional and only for temporary AWS STS
credentials. Access keys are written through to this host's credential authority
— never to the settings row — and the wizard shows only per-field presence
(`configured`, `missing`, `unavailable`, or `authority_error`). Entering a new
value rotates it; ticking a clear box removes it. The secret is never returned
to the browser or prefilled.

The wizard also shows the configured bucket and region, the complete AWS IAM
console flow and the required `VrooliDeliveryBucketAccess` policy (with both
ARNs naming the configured bucket), copyable provision commands, why the bucket
stays private even for free downloads, and the rotation procedure. You can
provision keys out of band instead:

```bash
vrooli credentials provision --identity vrooli/landing-page-business-suite --field delivery-s3-access-key-id
vrooli credentials provision --identity vrooli/landing-page-business-suite --field delivery-s3-secret-access-key
vrooli credentials doctor --format json
```

Use separate IAM users and credential pairs for local and production
(`vrooli-lpbs-local`, `vrooli-lpbs-prod`); they should not be identical. Never
attach `AdministratorAccess`, `AmazonS3FullAccess`, or a root-user access key.

The **Verify** step runs **Test storage access**, which proves the bucket
accepts object list, write, read, and delete with a unique canary under the
internal `.vrooli/healthchecks/<uuid>` prefix, verifies the region, and reports
a structured diagnostic when something is wrong. A local instance publishes
through a remote profile, so the deployed suite that signs the upload URL needs
the same key fields provisioned on its own host.

CLI automation (optional):
- Stage a managed artifact: `landing-page-business-suite admin-downloads-upload-managed --file <path> --app-key <app> --platform <platform> --release-version <version>`
- Proxy allowlisted remote admin/settings calls via stored sessions: `landing-page-business-suite remote-profiles-proxy <id> --method <METHOD> --path /admin/...` (or one of the documented Connect settings procedures). Arbitrary remote paths and secret-reveal procedures are refused.

### Desktop Auto-Update Endpoints

LPBS exposes public update endpoints that electron-updater (Generic Provider) polls for new versions.

**URL pattern:** `https://<lpbs-domain>/api/v1/updates/<app-key>/<channel>/<file>`

**Manifest files** (GET, returns YAML):
- `latest.yml` — Windows
- `latest-mac.yml` — macOS
- `latest-linux.yml` — Linux

Only the current installer filename for the requested channel receives a temporary storage redirect. The public download button and exact-ID links select the stable channel (`default`). A safety halt stops new redirects and hides that offer. Withdrawal also hides the public offer, while active subscribers who joined the bundle before withdrawal retain authenticated downloads of the same managed installer. Repeating withdrawal preserves the original cutoff. Previously issued storage links can remain valid until expiry.

Channel promotion accepts `release_notes` and `requires_entitlement`. The YAML encoder preserves punctuation and line breaks in release notes. A staged paid build always requires entitlement. For free builds, omit the entitlement field on subsequent promotions to preserve the current policy. A paid installer requires a signed-in buyer with an active or trialing subscription on both download paths. Use a bearer session for paid updates. An app update key alone cannot establish purchase.

When the app has an `update_api_key`, supply `X-Update-Key` on each update request.

**electron-updater configuration** (in the desktop app's electron-builder config):
```json
{
  "provider": "generic",
  "url": "https://your-lpbs-domain.com/api/v1/updates/your-app-key",
  "channel": "stable"
}
```

If `update_api_key` is set, add `requestHeaders`:
```json
{
  "provider": "generic",
  "url": "https://your-lpbs-domain.com/api/v1/updates/your-app-key",
  "channel": "stable",
  "requestHeaders": { "X-Update-Key": "your-secret-key" }
}
```

Uploads via `admin-downloads-upload-managed` now automatically compute and store SHA512 hashes, which are required for serving update manifests.

### Remote Profiles

Remote Profiles (`/admin/remote-profiles`) let admins store encrypted sessions for deployed
landing-page-business-suite instances so automation can route admin tasks through the local API.
Use this page to create a profile, authenticate to the remote admin portal, verify session status,
and revoke access when needed.

The page now exposes both sides of connector sessions:
- **Outgoing profile state** (local): stored session status, connector id, remote session id, and remote inspection/revoke actions.
- **Incoming connector sessions** (current LPBS): sessions created by remote-profile logins from other LPBS instances, with direct revoke controls.

This means:
- On your local LPBS, you can inspect/revoke the remote VPS-side session tied to a profile.
- On the deployed LPBS, you can see and revoke incoming remote-profile sessions directly.

#### Troubleshooting

- **"Remote session expired"**: Click Login to refresh the session cookie.
- **"API base must include /api/v1"**: Use the full remote API base URL (for example, `https://your-domain/api/v1`).
- **Remote test failures**: Confirm the deployment is reachable and the admin credentials are valid.
- **Incoming session appears but profile action fails**: revoke the incoming session and re-login the profile to re-establish linkage.

### Usage

The Usage dashboard (`/admin/usage`) provides:
- Monthly usage totals and active user counts.
- Breakdown by app and top users.
- Period navigation to historical months.

### Tier Limits

The Tier Limits page (`/admin/tier-limits`) sets:
- Monthly AI credit allocations per subscription tier.
- Bulk actions like reset and doubling limits.

### App Limits

The App Limits page (`/admin/app-limits`) sets:
- Per-app quotas beyond global AI credits.
- Limits scoped by subscription tier.

## Users and Feedback

### Users Dashboard

The Users dashboard (`/admin/users`) shows:
- Feedback counts by status.
- Waitlist totals.
- Quick links to feedback and waitlist workflows.

### Accounts (In Progress)

The Accounts page (`/admin/accounts`) lists user accounts and sessions. The UI currently marks this area as "Soon" in navigation; expect workflows to evolve.

### Feedback

The Feedback page (`/admin/feedback`) supports:
- Filtering by type and status.
- Status changes, replies, and deletion.
- Bulk actions for triage.

### Waitlist

The Waitlist page (`/admin/waitlist`) manages:
- Coming soon signups and CSV export.
- The coming soon toggle (pairs with Branding settings).

## Account and Security

### Profile

The Profile page (`/admin/profile`) is the recommended way to:
- Replace the seeded admin email.
- Rotate the admin password.
- Verify whether default credentials are still active.

### Docs Viewer

Use `/admin/docs` to browse this scenario's documentation. The tree is driven by `docs/manifest.json`.

Admin page headers show a documentation icon when a related guide section exists. The link routes into the docs viewer with the correct document path and anchor (driven by `ui/src/surfaces/admin-portal/config/adminPages.ts`), so you land directly on the matching section.

## Best Practices

### A/B Testing

1. Change one variable at a time between variants.
2. Wait for adequate sample size before deciding a winner.
3. Run tests long enough to cover weekly cycles.
4. Record your hypothesis for each variant before reviewing results.

### Content Quality

1. Keep hero headlines short and benefit-driven.
2. Use specific CTAs ("Start Free Trial" beats "Get Started").
3. Validate mobile layout with the live preview.

## Troubleshooting

### "Session expired"

Your login timed out. Log in again at `/admin/login`.

### Changes not saving

1. Check the browser console for errors.
2. Confirm the API is running ("/health" returns "healthy").
3. Refresh the page and retry.

### Analytics missing data

Analytics ingestion can lag by several minutes. If data is stale:
1. Check API health.
2. Verify database connectivity.
3. Review API logs for errors.

### Stripe webhooks failing

1. Verify the webhook secret in Stripe settings.
2. Confirm the webhook endpoint is reachable.
3. Review Stripe's webhook delivery logs for errors.

### Website checkout reporting and refunds

The metrics reader can request `GET /api/v1/metrics/shop-sales?month=2026-12` for aggregate website checkout payments. The server records the app key only when the purchased plan declares exactly one app. It keeps the catalog currency and shop on the original session. Shared offers, unknown historical app ownership and ambiguous payment evidence cannot become per-app revenue. See [Money and People](../../../deployment-manager/docs/guides/money-people.md) for interpretation and limits.

The same response includes `checkouts`, an array of per-app website counts. For example, `{"app":"demo","shop":"website","started":10,"paid":3}` means three of ten eligible sessions had a signed positive payment processed within 24 hours of creation. Each session counts once, including when payment falls in the next month. A payment processed exactly 24 hours later falls outside the window. Webhook delays can affect this measure.

The selected month applies to session creation. Only sessions at least 24 hours old with positive prices, a single app, an exact bundle match and a live Stripe creation response showing money due count as starts. Abandoned sessions count. Zero-due trials, tests and older records missing creation evidence do not. An empty array means no eligible starts. These counts measure checkout sessions and cannot identify individual customers or measure trial conversion.

After a website payment is confirmed, the [fee check](../reference/STRIPE_WEBHOOKS.md#processing-fees) can read the original [charge](https://docs.stripe.com/api/charges/object) and [balance transaction](https://docs.stripe.com/api/balance_transactions/object). The report includes `fees` in minor units only when every checkout in a group has matching evidence by session, mode, payment intent, amount and currency. Zero means a verified zero fee. An absent value means incomplete coverage. Reading the report makes no Stripe request. The fee check does not account for later refunds, renewals, conversions or payouts.

For monthly Stripe subscriptions with invoice-backed credits, access follows the latest recorded paid period in the corresponding payment mode. A full refund of that period removes access on the next entitlement read and blocks redownload as a prior buyer. A partial refund or a refund of an older period leaves current access intact. A paid renewal can restore it. Already issued offline leases last until expiry. The provider’s subscription remains separate from the local access decision.

For an isolated checkout rehearsal, `LPBS_TEST_CHECKOUT_TAX=stripe` asks the guarded Stripe test-outcome flow to collect a billing address and request automatic tax for subscriptions. It has no effect on ordinary checkout. A test-mode response with an actual tax amount still needs verification. The operator decides whether to activate tax in production.
