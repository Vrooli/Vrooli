# Tunnel Manager

Choose which apps you can open away from this computer and when that access ends. Start with **Add app** in Overview. Use **Your apps** to find an address again, change its duration or stop access.

For agent-assisted sharing and withdrawal, see the [Tunnel Manager usage skill](skills/tunnel-manager/SKILL.md).

## What You Get

- An inventory of saved addresses and active access. A saved address can be off. Running a scenario locally never publishes it.
- A choice of duration, including a specific date or **Never ends**. The latter requires an explicit decision. Ending remote access leaves the address available for reuse.
- Sign-in checks for Cloudflare addresses. Review any warning before sharing a link. A QR code carries the address alone. The person opening it still needs permission.
- Local and external probes, fixed-port checks, ingress reconciliation and automatic tunnel recovery. [Diagnostics](docs/concepts/UX-DIRECTION.md) explains how to tell an app failure from a tunnel failure.

## First run

```bash
vrooli scenario start tunnel-manager
vrooli scenario wait tunnel-manager
vrooli scenario status tunnel-manager
```

Open the reported UI port on localhost. Review **Connections** before enabling an address. For Web Console alone, start in that app’s **Settings → Remote access**. Both surfaces depend on Tunnel Manager for publication.

To inspect the same installation from a terminal, start with read-only operations.

```bash
tunnel-manager routes list
tunnel-manager exposure leases
tunnel-manager tunnel status
tunnel-manager config credentials-status
tunnel-manager access audit
```

A route records the intended destination. A lease grants access for the selected duration. Neither establishes whether the app responds or whether strangers must sign in. Check those separately before handing out a link.

## Documentation Map

| To do this | Read |
|---|---|
| Start locally and check the API | [Quickstart](docs/QUICKSTART.md) |
| Configure the provider and preview changes | [Configuration](docs/reference/configuration.md) |
| Understand who can open an address | [Sign-in checks and repairs](docs/reference/gated-ui-authentication.md) |
| Investigate a broken link | [Runbook](docs/operations/RUNBOOK.md) · [Troubleshooting](docs/guides/troubleshooting.md) |
| Automate a supported operation | [CLI](docs/reference/cli-commands.md) · [API](docs/reference/api-endpoints.md) |
| Change the product | [Start here](docs/START-HERE.md) · [Product requirements](PRD.md) · [Design](DESIGN.md) |

## Customize Safely

Use the credential authority for Cloudflare secrets. Keep anonymous access to [public assets](../../docs/concepts/PUBLIC_ASSETS.md) scoped to the asset path. Preview reconciliation with `tunnel-manager config sync --dry-run true` before applying changes. A live sync can change which addresses reach this computer.
