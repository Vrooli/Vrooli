# Start here

People see this app as **Cepheus**. It is the first thing on a new computer, and later the place to see and change what runs there.

**In one line:** one list of every app and shared part, and one way to change it: a wish, a plan, a yes.

## Read in this order
1. [Quickstart](QUICKSTART.md): see it work in five minutes.
2. [Design](../DESIGN.md): what shapes it, and who does what.
3. [Screens](SCREENS.md): what each screen must do and may say.
4. [Architecture](concepts/ARCHITECTURE.md): parts, data, calls.

## Terms used in setup
| Word | Means |
|---|---|
| **App** | Something a person opens. In the code: a scenario |
| **Shared part** | A program several apps use, such as a database. In the code: a managed resource. Its `job` says what it is for |
| **How an app runs** | `always_on`, `when_needed` or `put_away`. No mode: it was never set up here |
| **Locked** | An app Vrooli cannot work without. It says so in its own file (`service.system_required`) |
| **Wish** | What a person asks for, before anything happens |
| **Plan** | What a wish would do: who starts, who stops, what is lost. It has a digest |
| **Yes** | Applying one plan by its digest. If the computer changed meanwhile, the yes is refused and a new plan is shown |
| **Needs you** | The few things only a person can settle. One cause gives one line |
| **House, room, cellar** | The picture. Rooms are apps, the cellar holds shared parts. It never holds a fact the list lacks |
| **Computer** | Every answer names the one it came from |

## Where things live
| You want to change | Go to |
|---|---|
| The list, plans, "needs you" | `api/internal/library` |
| Which room an app gets | `kinds.json`, never code |
| House rules, a whole setup, recovery, leaving | `api/internal/setup` |
| Website sign-in, supporter benefits or a missing payment | [Supporting Vrooli](concepts/SUPPORT.md) |
| First jobs, and jobs that repeat | `api/internal/firstjob` |
| Other computers, moves, changes that wait | `api/internal/computers`. The way there is `api/internal/targetproxy` |
| Keys | `api/internal/keys`. The values stay with Secrets Manager |
| Starting, stopping, sleeping, the clock | Not here: `internal/controlplane` |
| The picture | Not here: `packages/house-world` |
| The contract | `packages/proto/schemas/vrooli-onboarding/v1` |

## Rules when you work here
- **No app's name in code.** A test fails if one appears. Use data: the app's own file, `kinds.json`, a first-job file.
- **Change the contract first,** then the requirement, then the code with its test.
- **Never start or stop a process here.** Ask the control plane.
- **Never let a key pass** through a file, an answer, a log or an address.
- **Test away from the real computer.** A private `HOME` alone still reaches the person's real key store: set `VROOLI_CREDENTIAL_BACKEND=encrypted-file` too.

What is not true yet is in [Problems](internal/PROBLEMS.md).
