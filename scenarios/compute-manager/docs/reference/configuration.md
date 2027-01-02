# Configuration: Compute Manager

Every setting the programs read, where the keys are, and what
[`.vrooli/service.json`](../../.vrooli/service.json) declares. The lifecycle sets what is
needed, so this matters when a program is run by hand or a setting is added.

| What | Where |
|---|---|
| Ports and intervals | The process environment, set by the lifecycle |
| What a person chose: limit, accounts, watcher, notices | The database, changed in the app or the CLI |
| Provider keys | The credential authority, and nowhere else |
| The CLI's own address and token | A file in the person's home folder |

## Environment variables

### Set by the lifecycle

`API_PORT` and `UI_PORT`. See the
[port ranges](../../../../docs/reference/port-allocation.md). The API listens on this
computer only, unless `API_BIND_ADDRESS` says otherwise. The browser never needs the API's
port: `ui/server.js` passes its calls on.

The database is found from the app's id. `VROOLI_STORAGE_ROOT` moves the whole storage
folder, which every test needs: see [TESTING.md](../internal/TESTING.md#before-any-test).

### Scenario-prefixed CLI variables

The prefix is `COMPUTE_MANAGER`. The names and their order are in the
[CLI Core contract](../../../../packages/cli-core/README.md#scenario-cli-environment). Don't
set a plain `API_PORT` for a CLI call: in a Web Console terminal it belongs to another app.

### Compute Manager settings

A wrong value stops the start with a message that names the setting.

| Variable | Default | What it does |
|---|---|---|
| `COMPUTE_MANAGER_EXPIRY_INTERVAL` | `1m` | How often the engine looks at every open rental and does what is due. It also looks after each change |
| `COMPUTE_MANAGER_RECONCILE_INTERVAL` | `15m` | How often each connected account is compared with our rentals. It only reads |
| `COMPUTE_MANAGER_MONTHLY_SPEND_CAP_MINOR` | `709` | The most one order of Deployment Manager may cost, in US cents. It is not the monthly limit |
| `COMPUTE_MANAGER_TENANT_CEILING_MINUTES` | `1440` | The most minutes of Vrooli credit one person may hold at once |
| `COMPUTE_MANAGER_LPBS_BASE_URL` | empty | Another address for the business suite |
| `COMPUTE_MANAGER_BRIDGE_BASE_URL` | empty | Another address for Bridge. Off this computer it must be HTTPS |
| `VROOLI_BRIDGE_API_TOKEN` | empty | The owner's proof for Bridge, on a computer without a stored one |
| `COMPUTE_MANAGER_MONEY_LEDGER_BASE_URL`, `COMPUTE_MANAGER_MONEY_LEDGER_BOOK_ID`, `COMPUTE_MANAGER_MONEY_LEDGER_ACCOUNT_ID` | empty | Where approved invoice lines are posted. Without them the lines wait |
| `COMPUTE_MANAGER_PRETEND_PROVIDERS` | empty | For a rehearsal: a JSON object of provider and the local address of a pretend one. Such a run refuses every real key |

An empty address is looked up through the lifecycle.

**The monthly limit is not a setting.** A person chooses it under Accounts or with
`compute-manager limit set`. Without one nothing can be rented.

### Provider credentials

The fields are `credentials.descriptors` in the manifest, all under
`vrooli/compute-manager`:

| Provider | Only look | Look, rent and end | The watcher's own |
|---|---|---|---|
| DigitalOcean | `digitalocean-look-token` | `digitalocean-api-token` | `digitalocean-watch-token`: can't create |
| Hetzner | `hetzner-look-token` | `hetzner-api-token` | `hetzner-watch-token`: can do everything |
| RunPod | `runpod-look-key` | `runpod-api-key` | `runpod-watch-key`: can also create |
| Shadeform | | `shadeform-api-key`: one key for everything | None. Shadeform ends a rental by itself |

The person types a key in Vrooli Onboarding, which opens from Accounts. It is never a
variable, an argument or a row here. None is `required`, because looking around works without
an account. A new provider adds its fields to the manifest and its row to
`api/internal/accounts/catalogue.go`.

### Subscription account and compute minutes

Only for rentals paid with Vrooli credit. The session is `vrooli/lpbs-account`, field
`refresh-token`, shared by the apps on this computer. The access token stays in memory.

The signed-in subscription must be linked to the person who rents, through the owner
bindings of `api-core`. An email address or a header can't link them. Only the subscription
that held the minutes can settle them. The [runbook](../operations/RUNBOOK.md#compare-the-subscription-account-before-ordering)
says how to compare the two.

### Notices

Compute Manager tells one person, through Notification Hub, about what needs
them, about rentals that ended and about savings. Each fact is told once. The
recipient is the person who last chose the notice settings, or the first person
who opened Activity. That subject must also be Notification Hub's configured
recipient, and the operator must authorize the
`compute-manager-notification-hub` service principal. No configuration value is
needed. When a notice cannot be sent, the notice settings say why.

## Service manifest (`.vrooli/service.json`)

| Section | What it says here |
|---|---|
| `service`, `generation` | Name, description, abilities, and the template it came from |
| `ports`, `components`, `lifecycle.health`, `cli` | The API, the pages, how they are built, and `/health` |
| `authentication` | The modes that are supported. Who may do what is in [SECURITY.md](../internal/SECURITY.md#auth-and-authorization) |
| `environment` | The settings above that the lifecycle sets |
| `dependencies.scenarios` | The apps this one uses. The lifecycle starts only the required one, Bridge, and waits for no other. `/api/v1/capabilities/describe` reads this list. [INTEGRATIONS.md](../concepts/INTEGRATIONS.md#dependency-inventory) says more about each |
| `dependencies.resources` | Empty, and it stays so |
| `credentials.descriptors` | The keys above |
| `storage` | One folder for the database, never to be thrown away, with a ceiling of 5 GiB. One small folder for retention receipts |
| `hostTools` | QEMU, for local test machines on Linux |

## Schema bootstrap

Each domain declares its tables in its own `schema.sql`.
`api/internal/modules/registry.go` lists them, and they are applied at every start. A table
or a column is only ever added, with a default, because older programs may read the same
file. A new one also needs the operator's `make rebaseline`.
[DATA.md](../concepts/DATA.md) says who owns which table.

## CLI config file

First match wins:

1. `${COMPUTE_MANAGER_CONFIG_DIR}/config.json`
2. `${XDG_CONFIG_HOME}/vrooli/compute-manager/config.json`
3. `~/.vrooli/config/compute-manager/config.json`
4. `~/.config/vrooli/compute-manager/config.json`

```bash
compute-manager configure api_base http://localhost:15001/api/v1
compute-manager configure token "<token>"
```

The file is plain text. The token is for this app's API. A provider's key never belongs there.

## API-base resolution precedence

1. `--api-base <url>`
2. The scenario-prefixed variables
3. `api_base` in the config file
4. The port the lifecycle gave (`vrooli scenario port compute-manager API_PORT`)

If none works, the command names the address it tried and suggests `--auto-start`.

## Test/CI configuration

| File | What it holds |
|---|---|
| `.vrooli/testing.json` | Suites, time limits, coverage floors |
| `.vrooli/lighthouse.json` | Pages and thresholds for Lighthouse |
| `.vrooli/endpoints.json` | Every endpoint. Written by `make endpoints`, never by hand |
| `.github/workflows/test.yml` | The same gates for a copy of this app outside the repository |

No test needs a provider's key, and none can read one:
[TESTING.md](../internal/TESTING.md#before-any-test).

## Cross-references

- [INTEGRATIONS.md](../concepts/INTEGRATIONS.md): what each other app does here
- [SECURITY.md](../internal/SECURITY.md#secrets): how keys are handled
- [CLI commands](cli-commands.md), [API endpoints](api-endpoints.md)
- [Troubleshooting](../guides/troubleshooting.md)
