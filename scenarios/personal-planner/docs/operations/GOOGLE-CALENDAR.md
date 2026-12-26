# Set up read-only Google Calendar

Personal Planner can refresh one Google Calendar for an explicitly bound
workspace. The installation owner configures and maintains the Google grant.
The server refreshes that workspace automatically. Settings → Integrations
shows the last successful sync and offers manual sync, disconnect, and
reconnect. Native Planner events and accepted allocations stay in Planner.

## Bind the workspace

Configure the following non-secret settings in the API process environment.
Leave them unset to keep Google Calendar disabled.

| Setting | Value |
|---|---|
| `PERSONAL_PLANNER_GOOGLE_CLIENT_ID` | The Google OAuth client identifier associated with the grant. |
| `PERSONAL_PLANNER_GOOGLE_OWNER_KEY` | The opaque partition key for the verified Planner workspace. |
| `PERSONAL_PLANNER_GOOGLE_CALENDAR_ID` | Optional Google calendar ID. The default is the grant owner's primary calendar. |

Use the filename stem of the existing Planner workspace database under
`workspaces/`. This partition key comes from the owner binding established
by the shared identity verifier. Ask the installation owner to identify the
workspace when several exist. An unauthenticated request, a different signed-in
Planner identity, and a synthetic test lease do not see the provisioned
connection.

## Provision the Google grant

Use a dedicated Google OAuth client and the Google consent flow for offline
access. Grant exactly `https://www.googleapis.com/auth/calendar.readonly`.
Keep refresh credentials in the Vrooli credential authority. Provision
`refresh-token` at
`vrooli/personal-planner/google-calendar/<workspace-owner-key>` and provision
`client-secret` at the same address if the OAuth client requires it. Use
the credential authority's secure stdin or operator UI. The client ID and
workspace key go in the API environment. The grant and optional client secret
remain in the credential authority. Google's OAuth exchange documents offline
consent and refresh behavior. [Google web server OAuth guide](https://developers.google.com/identity/protocols/oauth2/web-server)

Integration Hub's currently registered connector supports OpenRouter. Google
consent and grant provisioning happen outside Planner's UI. [Connection owner contract](../../../../docs/configuration/integrations/connections.md)

## Verify and recover

1. Restart the scenario through its normal lifecycle after adding the non-secret settings.
2. Open Planner through the bound Vrooli workspace and check Settings → Calendars for the last successful sync. The first check runs on startup or within a minute of the workspace becoming available. Later checks run about every 15 minutes after a successful refresh. **Sync now** requests an immediate refresh.
3. Compare a known busy event with Today's day parts and the Calendar. Check that a different Planner workspace sees only its own connections and capacity.
4. On an authorized test calendar, move one recurring occurrence and delete another. After the next refresh, verify that the moved occurrence blocks its new time and the deleted occurrence releases its old time. Repeat after a Planner restart to check that the cursor was retained.
5. During an outage or quota cooldown, the prior busy holds stay reserved and the freshness warning appears. Ordinary retries back off to 15 minutes, with longer cooldown if Google sends a longer Retry-After. The last committed cursor and retry clock survive restart. If the grant is invalid, automatic refresh pauses until the credential owner renews it and the workspace owner reconnects it.
6. Select **Disconnect** (Settings → About → Connections, or `personal-planner integrations disconnect`) to stop automatic refresh and exclude known Google holds from capacity while retaining the previous snapshot. This is available before the first successful sync. Once the disconnect is saved, any in-flight refresh can no longer update Planner. Google account revocation is managed through Google and the credential authority.

Current test coverage uses synthetic HTTP responses and a disposable database.
Live setup, recurrence and revocation acceptance require the operator's consent
and an authorized test calendar.
