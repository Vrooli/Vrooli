---
name: "vrooli-onboarding"
description: "See and change what runs on a computer: list every app and shared part, find what needs the person, add an app, put one away, choose always on or only when needed, update, undo, set up a new computer, run a first job, check that it can be recovered. Every change is a plan that a person says yes to."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["onboarding","setup","install","apps","library","put-away","always-on","new-machine","first-run","first-job","undo","recovery"]
  icon: "rocket"
  status: "active"
  revision: 3
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-12-28T00:00:00Z"
  requires:
    scenarios: ["vrooli-onboarding"]
    commands: ["vrooli-onboarding library", "vrooli-onboarding setup", "vrooli-onboarding job"]
  origin: {kind: "authored"}
---
## Tools focus: Vrooli Onboarding

People see it as Cepheus. It holds the one list of apps and shared parts on a computer, and the one way to change it. Use it for any question or change about what runs here. Don't edit operator state, start processes or read app folders for this.

### Answer a question
| Question | Command |
|---|---|
| What needs the person? What is on? | `vrooli-onboarding library overview` |
| Where does onboarding keep its state? | `vrooli-onboarding library overview --json` (`installation.state_root`, `installation.source`) |
| Is there an app for this? What is here? | `vrooli-onboarding library list` |
| What does this app use, and who needs it? | `vrooli-onboarding library show <app>` |
| Which shared parts are there, and who uses them? | `vrooli-onboarding library parts` |
| What was changed lately? | `vrooli-onboarding library changes` |
| Which keys are missing, and for what? | `vrooli-onboarding keys list` |
| Could this computer be put back after a loss? | `vrooli-onboarding setup recovery` |

Add `--json` for data. Read `--help` of a command for its flags.

### Change something
1. **Plan it:** `library plan` with the wish. Nothing happens.
2. **Show the person the plan:** who stops, what is lost, what cannot be undone. Use its own words.
3. **The person says yes.** An agent cannot: `library apply` refuses an agent and says where a person can say yes. Give them that link.
4. **Follow it:** `library change <id>` until it is done or has gone back. Say which.

A yes belongs to one plan. If the computer changed meanwhile, it is refused: show the new plan, don't retry the old one.

### First jobs
`job form` shows what an app can do first, `job start` works on a copy, `job show` gives the tests before and after. Keeping the result is the person's decision. `job decide` can undo a kept result, unless a file was changed after it.

### Say it truthfully
- *Asleep* is not broken. The app wakes when it is opened.
- *Saved* is not *works*. A key works only if it was tried, so give the time.
- Every answer names its computer. If it is not the one you asked for, stop and say so.
- Setup done means the thing answers, not that a step ended.

### When it does not work
| You see | Do |
|---|---|
| The app is locked | Vrooli needs it. Don't look for a way around |
| A shared part cannot be turned off | The plan lists who uses it. Ask the person about those apps first |
| "Vrooli was updated and needs one step first" | The person finishes the update. Settings can only be read until then |
| A key is refused | `vrooli credentials doctor` for the store, the provider's page for the key. Never print a key |
| Another computer does not answer | Report when it was last seen. Don't answer from this computer instead |
