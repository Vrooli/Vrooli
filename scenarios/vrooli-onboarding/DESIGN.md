# Design

**In one line:** apps describe themselves as they already do, this product turns that into one list and one house, and the control plane does the work.

## Three things that shape it
1. **There will always be a new app.** So nothing here names one. Rooms, locks, first jobs and parts come from data. A new app dropped in the folder gets its room without a code change, and a test fails if an app's id appears in the code.
2. **Several hands change the same computer:** this product, Portal, the terminal, agents, Autoheal. So there is one writer of wishes, one door that starts and stops, and one plan that a yes belongs to.
3. **The person is not an operator.** They want a result. So we find out what we can, ask what we must, and say what happened in words they already know.

## Who decides, who does
| | Owns |
|---|---|
| **This product** | The one list, what kind of room an app gets, the plan before a yes, locks and their reasons, first jobs, the paragraph |
| **Control plane** | Mode, starting, stopping, sleeping, waking, the clock, installing and removing |
| **vrooli.com** | What is offered, its price word, tagline, icon and signature |
| **Portal** | How the library looks in Portal |
| Secrets Manager, Vrooli Bridge, Compute Manager, Data Backup Manager, Autoheal | Keys, joining computers, renting, copies, repairs |

If this product is closed or broken, apps still open, sleep and wake. Only adding new ones waits.

## Decisions
| Decision | Why | What we gave up |
|---|---|---|
| **One mode per app**, enforced by the control plane | Four settings decided this before, and one of them did nothing | Fine tuning nobody used |
| **A shared part is an engine and nothing else** | Programs, accounts and changes to the computer behave differently, so each has its own home | One long list |
| **Apps hold engines awake.** People can only turn one off, after seeing who loses it | Nobody should manage engines | A switch per engine |
| **Every fact has a source and a fallback.** A missing fact is left out, never guessed | An app that says little must still look finished | Some rows say less |
| **Every change is a wish, a plan and a yes** | The screen, the terminal and agents then cannot differ | One more step for small changes, which the screen takes for you when nothing is lost |
| **An added app is its own signed package in its own folder** | Files inside Vrooli's own folder vanish at the next update | Disk space for one old version |
| **The house is drawn by one package that knows no app** | It can be replaced, tested alone, and used elsewhere | |
| **Everything in the picture is also in the list** | The picture is a map. The list is the tool | |
| **An answer names its computer** | A wrong computer that answers politely is worse than an error | |

The wider set of choices, with alternatives and the cost of switching, is in the [decision record](docs/internal/DECISIONS.md).

## Rules for any screen
1. Show what needs the person, fold the rest, never print more than a dozen.
2. One cause, one message.
3. Say state in words as well as in light.
4. Never cover what the person is agreeing to.
5. If we cannot honestly say it, we do not say it. Change the words, not the truth.
6. No ask for money while something needs the person.
7. A thumb must hit everything: 44 px.

## Three places to store things
| What | Where | If it is lost |
|---|---|---|
| Wishes: modes, parts turned off, jobs, house rules | Operator state, one writer | The setup is gone. It is in the nightly copy |
| Running, last opened, use | The control plane's record | Rebuilt from what runs |
| Rooms' places, chosen world | `house.json`, owned here | The house rearranges itself once |

Keys are in none of them.
