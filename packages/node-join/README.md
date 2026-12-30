# node-join

`node-join` is the shared authority for copyable machine-side Bridge node join
instructions. It owns:

- target spelling (`unix` / `windows`),
- control-plane URL normalization,
- setup-profile resolution through `packages/setup-contract`,
- shell escaping and the exact POSIX/Windows bootstrap commands,
- the canonical owner approval command shape.

Bridge readiness (API, CLI, and UI) renders commands from this package so one
profile registry and one command contract drive every surface.

## A limited first connection

An invitation from Cepheus requests the `minimal` setup profile, the local
`look-only` limit and a fixed release tag together. The profile selects the
installation work. The limit caps operations at the joining machine. The
controller still has to approve a separate request.

`Resolve` pins both scripts to the same tag as the requested release and
propagates it as `-Version` on Windows or `VROOLI_VERSION` on Unix. A custom
HTTPS installer base must end in `/<tag>/install` or `/main/install`. The latter
is rewritten to the requested tag. `Resolved.Matches` checks both rendered
commands and all setup metadata against the original request. A tag check
validates format and consistency only. The release owner authenticates the
release. Verify the script source separately before use.

The owner command requests the `inventory` preset. `InventoryScopes` derives
the root read and corresponding Bridge transport read from the scope catalog.
These grant all governed reads in the two namespaces, including host inventory.
They exclude reads from other apps, writes and destructive operations. A
returning identity keeps its existing grants. Check effective access after
rejoining.

Generic callers that omit the profile or version still get the existing
installation defaults. Use the [limited connection procedure](../../scenarios/vrooli-bridge/docs/guides/add-a-machine.md#join-from-the-machine)
for an attended first connection.

## Private HTTPS listener

Windows Onboarding passes `--lan-tls` directly to the Bridge agent for a
private HTTPS invitation with a controller key. The managed service keeps
that transport when restarting the paired node. `PrivateLANTLSEndpoint`
matches a direct literal private or loopback IP on port 18767. The agent
verifies the issuer against the controller key before sending credentials.
The bootstrap scripts do not accept agent transport flags.
