# Observability: Compute Manager

An app that breaks is noticed. A server that nobody watches goes on charging while every
light is green. So the signals that matter here are the ones a person sees in the app, with
the money beside them.

## Signals

| Signal | Where | What it means |
|---|---|---|
| Still charging | Your computers, `compute-manager rental operations` | A provider has not confirmed an end. It should never last. Follow [the runbook](RUNBOOK.md#check-that-a-rental-really-ended) |
| Needs you | The first page, `compute-manager activity` | Everything a person has to decide: an agent's question, a refused key, files at risk, a round that could not be rented |
| The watcher | Accounts, `compute-manager watcher status` | Whether rentals end while this computer is off, and since when it is quiet |
| The last good comparison | `compute-manager accounts list` | How old our knowledge of an account is. An old one hides servers we did not rent |
| Computers we did not rent, leftovers | Your computers, Costs | They cost money. A person decides |
| The month against the limit | Costs, `compute-manager limit show` | What is spent and what is promised |
| Where a figure comes from | Costs, the receipt | Our count, the provider's usage, or its bill |
| `GET /health` | API | The database answers. It says nothing about providers |

## Logs

`make logs`, or `vrooli scenario logs compute-manager --tail 100`.

| Look for | It means |
|---|---|
| `rental step failed` | One step of a rental failed and is tried again. It names the rental and its state |
| `a background round failed and is tried again`, `a background job broke and starts again` | One of the jobs, by name |
| `the watcher did not take the new list` | A later end does not count yet |
| `another app cannot be reached` | Which one |
| `kept the cause of a failure off the page` | A person saw a plain sentence. The cause is only here |
| `[POST] /vrooli.compute_manager… 12ms` | One request and its time |

A key, a provider's raw answer and a session are never logged:
[ERROR-HANDLING.md](../internal/ERROR-HANDLING.md#never-in-an-error-or-a-log).

## Metrics

There is no metrics endpoint. What a rental cost, how long it ran, and when each part was
confirmed gone are rows in the database: [DATA.md](../concepts/DATA.md). Test coverage is in
Test Genie.

## Alerts / Health

The lifecycle checks `/health` of the API and the pages, and starts the app again when it is
down. Everything else reaches a person as a notice through Notification Hub. Each fact is
told once, and the person chooses which kinds under Accounts:
[notices](../reference/configuration.md#notices).

A provider's own spending alert is not part of this. It sends an email and stops nothing.
The limit does.

## Telemetry Gaps

| Gap | Consequence |
|---|---|
| No notice goes out while this app is off | The watcher still ends rentals. Without one, nobody does |
| No real bill has been compared with our count | We don't know yet how far they differ |
| Nobody counts how the app is used | What people do with it is not known |

## Cross-References

- [RUNBOOK.md](RUNBOOK.md): what to do about each of these
- [SECURITY.md](../internal/SECURITY.md)
- [PERFORMANCE.md](../internal/PERFORMANCE.md)
