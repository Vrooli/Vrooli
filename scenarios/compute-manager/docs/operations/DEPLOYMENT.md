# Deployment: Compute Manager

Where it runs, what it needs there, and what must be true before it goes live.

## Supported Tiers

| Where | State | What is missing |
|---|---|---|
| Vrooli on a person's own computer | Runs | A real rental (OT-P2-006) |
| Packaged desktop app | Not released | It carries a watcher for each kind of computer in `watchers/<os>-<arch>/`. An app that a person closes can't end rentals, so it needs a chosen watcher |
| Phone | Through the browser and the person's own tunnel | Nothing of its own |
| Run by Vrooli for others | Not built | Separate customers, a reviewed threat model, and a provider that allows it. It is the operator's decision |

- **Connecting a computer a person already owns stays free.** So does renting on their own account.
- **Whether credit is enough is checked by the service, before a server is asked for.** Never by a page.

## Runtime Requirements

- **Ports, storage, addresses:** the lifecycle sets them. See [configuration](../reference/configuration.md).
- **Resources:** none.
- **Other apps:** the list and what each one stops is in [INTEGRATIONS.md](../concepts/INTEGRATIONS.md#dependency-inventory).
- **The page servers in front must name their caller.** A free task planned at this computer needs no sign-in. A page server that passes calls on without saying where they come from, also another app's that embeds this one, makes the network look like this computer. So Compute Manager goes live only when every app that embeds others runs the current page server. `python3 .vrooli/work/compute-manager-redesign/tools-relays.py` from the repository root asks each running one and lists those that don't. It only reads, and takes no arguments.
- **The clock must be right.** Ends and holds depend on it.

## Packaging

| Part | How |
|---|---|
| API, CLI | Go programs, built by the lifecycle |
| Pages | A Vite build, served by `ui/server.js` |
| Shared screens | `packages/compute-ui`. Its build must be current, or the pages don't build |
| Watcher | `cmd/watcher`, for each kind of computer. A source checkout builds it when a person chooses one |
| Contracts | `packages/proto/schemas/compute-manager/v1`, generated |

## Release Checklist

- [ ] The tests, the vet and the pages' build pass, and `make rehearsal` passes with today's pages.
- [ ] `deployment-manager` and `scenario-to-cloud` pass. They rent through this app.
- [ ] Nobody is generating contracts, and nobody writes in this folder.
- [ ] New stored fields are approved with the operator's `make rebaseline`.
- [ ] The database is saved: [backup](RUNBOOK.md#backup--restore).
- [ ] `compute-manager rental operations` shows nothing in the middle of a step, or a watcher keeps watch.
- [ ] No page server hides its caller (above).
- [ ] Afterwards: `vrooli scenario wait compute-manager`, then the list, the limit and one review.

Before anything is rented for real, a person sets a monthly limit and connects an account.

## Rollback

**The program can go back. The database can't.** An older copy forgets servers that are on,
and those go on charging.

1. `make stop`. Without a watcher nothing ends meanwhile.
2. Put the older program in place and leave the database as it is. New columns have defaults, so the older program can read it.
3. `make start`, then `compute-manager accounts check <provider>` for each connected provider.
4. Look at every [computer we did not rent](RUNBOOK.md#review-a-computer-we-did-not-rent) before renting again.

If an older database must be used, follow [restore](RUNBOOK.md#backup--restore).

## Cross-References

- [RUNBOOK.md](RUNBOOK.md), [OBSERVABILITY.md](OBSERVABILITY.md)
- [SECURITY.md](../internal/SECURITY.md)
- [MONETIZATION.md](../business/MONETIZATION.md)
