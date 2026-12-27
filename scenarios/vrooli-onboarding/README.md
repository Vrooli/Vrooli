# Vrooli Onboarding

People see this as **Cepheus**: one download puts Vrooli on any computer, gets a first result, and then looks after the apps there.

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

There is no database. Keys never pass through any file or answer here.
