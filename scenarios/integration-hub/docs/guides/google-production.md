# Take a Google connection to production

Start with the feature the user needs. A Google account connected for Gmail does
not enable Calendar or Search Console. Each has a different credential owner.
Use separate client IDs for independent flows and separate Cloud projects for
testing and production. Group clients only when they represent the same app,
audience and data practices. Google reviews the project's combined scope list.

## Choose the connection

Scope names below expand under `https://www.googleapis.com/auth/` except
`openid` and `email`.

| Feature | Registration and grant | How to connect |
| --- | --- | --- |
| Vrooli Mail via [Integration Hub](../../api/internal/googleauth/authorization.go) | Gmail API, Web application. Always `openid`, `email`, `gmail.readonly`. Send adds `gmail.send`. Modify adds `gmail.modify`. | Use [Web Console](../../../web-console/ui/src/components/GoogleAccountSetup.tsx) as the owner. Register its exact callback, save the profile and secret, authorize in the browser, then explicitly select the returned account for Mail. Check the [binding policy](../../api/mail_binding_policy.go) before enabling operations. |
| [Personal Planner](../../../personal-planner/api/handlers/integrations/provider.go) | Calendar API. Provision an independent offline grant. [Refresh](../../../personal-planner/api/internal/integrations/google_oauth.go) requires exactly `calendar.readonly`. | Configure `PERSONAL_PLANNER_GOOGLE_CLIENT_ID` and `PERSONAL_PLANNER_GOOGLE_OWNER_KEY`. Store `refresh-token` and `client-secret` in Credential Authority at `vrooli/personal-planner/google-calendar/<owner-key>`. Optionally set `PERSONAL_PLANNER_GOOGLE_CALENDAR_ID`. The adapter consumes an existing grant. |
| [Search Console](../../cli/search_console.go) | Search Console API, Desktop app, `webmasters.readonly` via the pinned GSC adapter. | Keep downloaded JSON private outside the repository. Run `integration-hub connect gsc` on the browser host and select the file. Check the intended property is visible and writes remain disabled. A configured service account uses separate credentials and needs property access. |

[Play purchase validation](../../../landing-page-business-suite/api/internal/commerce/mobile_receipts.go)
accepts an injected Android Publisher token. Keep that server integration separate
from end-user sign-in. No independent Drive or Sheets OAuth flow was found in
the scenario source surveyed.

## Configure and test Gmail

1. In [Google Auth Platform](https://console.cloud.google.com/auth/overview),
   select the test project, enable Gmail API, configure Branding, Audience and
   Data Access, and list external test accounts. Use Internal only for an
   eligible organization whose users are all in that organization.
2. Under Clients create a Web application. Copy the URL shown by Console,
   `<browser-origin>/api/v1/integrations/google/oauth/callback`, exactly,
   including scheme and port. Use HTTPS for deployed origins. HTTP loopback
   works for local setup when the browser can reach that same Console.
   The [Console proxy](../../../web-console/api/google_integrations.go)
   carries owner context. Keep the same signed-in browser through consent.
   Store the secret through the private setup form. Never log callback queries,
   tokens or credentials. The Hub's [desktop profile](../../api/internal/googleauth/profile.go)
   accepts only secretless IP-loopback configuration and remains unverified
   with Google. Use the Web client for Console.
3. Test cancellation before success. Confirm cancellation leaves the existing
   binding unchanged. Start with read access, check the account identity and
   verify a read against test mail. Verify missing permissions block writes.
   Test each requested expansion separately with disposable data and explicit
   permission for any send. Verify offline refresh after access-token expiry,
   then disconnect, confirm access stops and reconnect. External Testing
   [refresh tokens expire after seven days](https://developers.google.com/identity/protocols/oauth2#expiration)
   for these data scopes. Reauthorize under the production client at cutover.

## Release gates for external distribution

- Publish a public homepage and privacy policy on verified domains. Describe
  data access, storage, sharing, retention and deletion. Match app identity and
  support contacts across the site and [consent screen](https://developers.google.com/identity/protocols/oauth2/production-readiness/brand-verification).
- [Google classifies](https://developers.google.com/workspace/gmail/api/auth/scopes)
  Gmail read and modify as restricted and send as sensitive. Even the current
  send flow requests restricted read. Document why each scope is necessary,
  including overlap. Remove unnecessary requests before review. Confirm
  Calendar and Search Console classifications in Data Access for their projects.
- For public release, confirm the use case qualifies under
  [restricted scope rules](https://developers.google.com/identity/protocols/oauth2/production-readiness/restricted-scope-verification).
  Map where mail travels, including backend proxies, logs and downstream
  services. Budget for an annual security assessment when restricted data
  passes through or resides on third-party servers. Document any applicable
  exception with evidence before relying on it.
- Set the production project's publishing status to In production and submit
  through Verification Center with [scope justifications and a video](https://developers.google.com/identity/protocols/oauth2/production-readiness/sensitive-scope-verification)
  showing consent and each feature. Track approval separately from publication.
  Hold broad rollout until applicable reviews and assessments pass.
- Pilot with an authorized owner on the production origin. Record project,
  client type, redirect, approved scopes, refresh and revocation results without
  secrets. If the callback, account selection or authorization checks fail,
  pause onboarding, disable affected bindings and restore the previous working
  configuration. Revoke compromised grants and rotate exposed secrets.
