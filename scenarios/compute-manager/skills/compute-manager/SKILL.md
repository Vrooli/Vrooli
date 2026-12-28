---
name: "compute-manager"
description: "See every computer you own and rent and what each costs, rent a cloud server or GPU for a time or a task, end it, check that it is really gone, and keep to the monthly limit."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: ["compute-manager", "remote-compute", "gpu", "server", "rent", "cloud-instance", "cost", "limit", "receipt", "watcher"]
  requires:
    scenarios: ["compute-manager"]
    commands: ["compute-manager rental offers"]
  origin:
    kind: "authored"
---

## compute-manager

Every change to a rental is a review first. It shows the cost and changes nothing. The review ends with the `apply` command that does it.

| You want | Command |
|---|---|
| Every computer, owned and rented | `compute-manager computers list` |
| What can be rented, with the whole price | `compute-manager rental offers --cores 4 --memory 16 --for 3h` |
| Rent one | `compute-manager rental rent <offer> --for 3h` |
| Do what a review showed | `compute-manager rental apply <digest> --key <key>` |
| End it, or change its end | `compute-manager rental end <computer>`, `compute-manager rental change-end <computer> --until <time>` |
| What is not finished, and why | `compute-manager rental operations` |
| Whether it is really gone | `compute-manager rental receipt <id>` |
| What the month costs, and the limit | `compute-manager costs month`, `compute-manager limit show` |
| Providers and their keys | `compute-manager accounts list`, `compute-manager accounts check <provider>` |
| What ends rentals while this computer is off | `compute-manager watcher status` |
| What needs a person | `compute-manager activity` |
| Add a computer the person already has | `compute-manager computers connect`, then `computers waiting` and `computers approve <request>` |
| Never suggest it, never run tasks there, let agents use it | `compute-manager computers mark <computer> --agents on` |
| What is sent to the person's phone | `compute-manager notices`, `compute-manager set-notices` |

`--json` gives the API's own answer, and `--help` the flags.

- **Who joins, and what a computer is marked for, is the person's choice.** Compare the words with them; never approve a computer they did not ask you to add.
- **Look for a computer the person already owns first.** It costs nothing.
- **An agent spends only inside the allowance a person gave it.** Above it, the ask goes to that person. Never look for another way to rent, and never raise a limit.
- **Renting for a task is refused for now.** `rental rent --task` needs System Monitor on the rented computer, and nothing puts it there yet. Rent for a time instead.
- **A lost answer:** send the same `apply` with the same key, or read `rental operations`. A new key can buy a second server.
- **There is no stop.** A server that is switched off usually still costs the full price. End it, or `rental park` it.
- **Only the receipt shows that it is gone.** "Still charging" is tried again every minute.
- **Never delete a server that Compute Manager did not rent.** Tell the person: it may be somebody's live machine.
- Provider keys are entered on the page that `accounts connect` names, never in a chat or a command.
