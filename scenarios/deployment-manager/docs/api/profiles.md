# ProfilesService

The [profile schema](../../../../packages/proto/schemas/deployment-manager/v1/profiles/) defines the Connect requests and responses. Use ListProfiles and GetProfile for discovery, ListProfileVersions for history, and CreateProfile, UpdateProfile or DeleteProfile for authorized mutations.

Profiles supply preparation settings. Public availability is tracked separately from profile edits. [CLI examples](../cli/profile-commands.md)

## Edit an opening plan

Read the profile, retain its version alongside the selections being edited,
then send a dedicated plan change through `UpdateProfile`. For example, a
client editing version 3 can request the website and Linux shops.

```json
{
  "profileId": "profile-example",
  "expectedVersion": 3,
  "openingPlan": { "shopIds": ["website", "linux"] }
}
```

Use distinct IDs from the shop catalog. Include at least one. Send the plan
alone with the ID and expected version. The server changes
`settings.opening_shops` and records the resulting profile and history
together. Other settings stay intact.

A stale version returns Connect `aborted` (HTTP 409). Fetch the current
profile and review the new selections before saving again. Automatically
substituting a fresh version would discard another editor’s choices.
Other profile updates can also include `expectedVersion`. Without it, the
repository checks for concurrent writes during the request only.
