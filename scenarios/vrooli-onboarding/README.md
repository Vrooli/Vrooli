# Vrooli Onboarding

**Cepheus** helps you choose the apps you want, check what they need and run a first job on a copy of your project. Return to see which apps are awake, update them or connect another computer.

It holds the one list of every app and engine on a computer, and the one way to change it. The screens, Portal, the terminal and agents all use the same calls.

```mermaid
flowchart LR
  P(["Person"]) --> S["Screens"]
  T(["Terminal"]) --> L
  G(["Portal, agents"]) --> L
  S --> L["The library<br/>one list, plans, first jobs"]
  M[("App files")] --> L
  W[("Signed list<br/>from vrooli.com")] --> L
  L -- "wishes" --> O[("Operator state")]
  L -- "start, stop, wake, add" --> C["Control plane"]
  O --> C
```

## Use it

For an existing installation, follow the [upgrade checks](docs/operations/DEPLOYMENT.md) before restarting against a new control plane. The [browser checks](bas/README.md) exercise a new build in isolation.

| | |
|---|---|
| Screens | `make start`, then open the address from `vrooli scenario port vrooli-onboarding` |
| Terminal | `vrooli-onboarding --help` |
| From another scenario | `LibraryService` in [`library.proto`](../../packages/proto/schemas/vrooli-onboarding/v1/library/library.proto) |

## Read
| | For |
|---|---|
| [`DESIGN.md`](DESIGN.md) | How it is built and why |
| [`docs/SCREENS.md`](docs/SCREENS.md) | Every screen: what it must do and what it may say |
| [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) | Parts, data, what calls what |
| [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) | The terminal |
| [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md) | When something is wrong |
| [`PRD.md`](PRD.md) | What it must do |

## Code
| Folder | Holds |
|---|---|
| `api/` | The list, kinds and rooms, plans and their runs, first jobs. No process is started or stopped here |
| `cli/` | The same verbs in the terminal |
| `ui/` | The screens. The picture itself is [`packages/house-world`](../../packages/house-world) |
| `experience/`, `requirements/` | What the screens and the product promise, with the tests that prove it |

The control plane keeps durable job and runtime records. Onboarding keeps display preferences and change history in its own storage. Credentials belong to the computer’s key store. See [who can reveal a key or make a recovery sheet](docs/internal/SECURITY.md).
