# Quickstart

## With the screens
```bash
cd scenarios/vrooli-onboarding
make start
vrooli scenario port vrooli-onboarding
```
Open that address.

- **New computer:** say in your own words what you want. You see one paragraph with the parts you can change, a plan, and one button.
- **Computer in use:** you see the house. What needs you is on top.

Nothing changes on the computer before you say yes to a plan.

## In the terminal
The same calls, the same words.

```bash
vrooli-onboarding library overview            # what needs you, what is on, memory
vrooli-onboarding library list                # every app, and what can be added
vrooli-onboarding library show <app>          # what it uses, who needs it, how it runs
vrooli-onboarding library parts               # the programs several apps share
```

**Change something:** plan first, then say yes to that plan.

```bash
vrooli-onboarding library plan --mode <app>=when_needed   # prints the plan and its digest
vrooli-onboarding library apply --help                    # say yes to that digest
vrooli-onboarding library changes                         # what was changed, and how to go back
```

A plan names who starts, who stops and what is lost. If the computer changed after you looked, the yes is refused and you get a new plan.

**A first result:**

```bash
vrooli-onboarding job form --help             # an app's first job, and what you can choose
vrooli-onboarding job start --help
vrooli-onboarding job decide --help           # keep it, discard it, or undo what was kept
```

The job works on a copy. Your project is not touched until you keep the result.

## On a computer without a desktop
There is no key store that opens at sign-in, so make one once, before any key:

```bash
vrooli credentials store init
vrooli credentials doctor
```

## If something is wrong
`vrooli-onboarding library overview` names the cause and the next step for each thing that needs you. For keys, run `vrooli credentials doctor`. More in [troubleshooting](guides/troubleshooting.md) and the [runbook](operations/RUNBOOK.md).
