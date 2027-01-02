# Workspace settings and access

Choose **Settings** in the toolbar. Search by topic or service. On a phone, select **All settings** to return to the list.

## Decide who can act

The installation owner or trusted local desktop opens a private workspace. A profile controls its display name, portrait, fallback site and time zone. Sign-in belongs to Vrooli. Editing the profile never changes an identity, team membership or byline.

**Agent permissions** limits each project separately. A new project permits private drafting after explicit run review. **Investigate** allows inspection and excludes drafting. **Off** blocks agent runs and browser work. Stop an active run and wait for confirmation before changing access. Only public sites permit Device Control inspection. **Release rules** declares intended exposure and does not certify a deployment.

**Integrations** controls access to Content Desk, Channel Manager, Personal Planner, Device Control and Search Console. A local connection test checks availability. A Search Console setup check tests the configured project and property. The service still verifies access when used. Disconnecting blocks new requests and keeps prior evidence. Withdraw outstanding reservations or reminders in their owning application. Analytics can be imported through Results.

**Plan & credits** stores a monthly ceiling and warning preference. Paid analysis is disabled for all limits. No supported funded operation currently enforces a fresh owner quote and a shared limit over committed, reserved and potential usage. A preference never authorizes a charge.

## Find and recover work

**Notifications** shows an in-app digest derived from the latest failed checks, due reviews, updated results and agent progress. Right away adds an unread badge when the workspace refreshes. Quiet hours suppress the badge in the selected time zone. Muting hides updates. No push, email or background delivery is configured.

**Data & activity** exports project records, revision history and activity as private JSON. Treat downloads as confidential. Use the activity view for recent events. To delete a project, stop running work, export anything you need and confirm the project name. Deletion immediately hides the project and revokes connections. Restore within seven days from the same section, even when all sites are deleted. Restoring keeps connections, browser work, agent work and notifications off. The end of the recovery window prevents self-service restore. Permanent purge and expiry of backups require separate owner action. External records remain with each owner.

## API

- GET /api/v1/settings accepts an optional project query parameter. The response contains account and policy objects with independent accountRevision and policyRevision values.
- PUT /api/v1/settings accepts revision and one full account or policy object. Use the project query parameter for policy writes. On conflict, reload and reconcile with the current values. A project lock serializes policy changes with dispatch and deletion.
- POST /api/v1/settings?project=ID&check=device-control checks an allowed local service without starting it. GET /api/measurement/provider?project=ID checks Search Console configuration.
- GET /api/v1/projects/ID/export downloads project history. GET /api/v1/projects/ID/activity returns recent events. DELETE /api/v1/projects/ID and POST /api/v1/projects/ID/restore take the current project revision.

Verify from the API directory with `go test ./internal/settings` and `go test . -run '^TestSettings'`. In the UI directory run `pnpm exec vitest run src/settings.test.js`.
