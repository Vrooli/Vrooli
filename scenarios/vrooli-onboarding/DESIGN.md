# Design

Apps describe themselves. Onboarding turns those descriptions into one list and one house. The control plane does the work.

## Design constraints
1. **There will always be a new app.** So nothing here names one. Rooms, locks, first jobs and parts come from data. A new app dropped in the folder gets its room without a code change, and a test fails if an app's id appears in the code.
2. **Several tools change the same computer.** Onboarding, Portal, the terminal, agents and Autoheal share the settings writer and control plane. Each approval belongs to the exact plan the person reviewed.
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
| **One mode per app**, enforced by the control plane | The old settings could contradict each other | Independent switches for each behavior |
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
1. Lead with what needs a decision. Fold secondary lists and follow the [screen limits](docs/SCREENS.md) for each view.
2. One cause, one message.
3. Say state in words as well as in light.
4. Never cover what the person is agreeing to.
5. Describe what was measured. If memory use is a remainder, call it other use. If a check failed, leave the fact unknown.
6. No ask for money while something needs the person.
7. Give touch controls a minimum width and height of 44px in CSS.

## The picture and the words

The night sky, lit rooms and five stars carry through from the first visit to the largest house. Onboarding keeps one stage behind the screens. The shared `@vrooli/house-world` package decides how to build and frame each house from its rooms, parts and optional graphics annex.

The welcome page places the question directly on the sky. Later pages put the words on one reading surface, on the left when there is room and above the navigation on a phone. The shell measures the actual surface after it wraps or rotates. The renderer fits the scene in the remaining space. The app list, consent and buttons scroll together so a short screen never puts a fixed footer over an answer. The computer name can shorten in the header. It wraps in the page title.

The WebGL renderer and the flat SVG drawing share camera bounds. Reduced motion keeps the scene still. If the picture package fails to load, the choices become text controls and the reading surface can take the whole area. App and job actions remain available in the list. The picture is decorative to assistive technology.

## Paying for work

The first job can report failed tests without a coding agent. That choice drops the agent and saving questions from both the sentence and the request. A fix uses a copy of the project. The page shows what the selected agent costs and requires a deliberate choice of a metered agent. A repeat shows the cost per run again. A changed job or unavailable choice must be resolved before a schedule can be saved.

## State and recovery
| What | Where | If it is lost |
|---|---|---|
| Wishes: modes, parts turned off, jobs, house rules | Operator state, one writer | The setup is gone. It is in the nightly copy |
| Running, last opened, use | The control plane's record | Rebuilt from what runs |
| Rooms' places, chosen world | `house.json`, owned here | The house rearranges itself once |

Keys are in none of them.
