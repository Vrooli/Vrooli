---
name: "vrooli-onboarding-improve"
description: "Improve Vrooli Onboarding from evidence: do plans do what they showed, do changes finish or go back, does \"needs you\" stay short and true, do people get a first result."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["onboarding","improve","plans","first-job","needs-you"]
  icon: "gauge"
  status: "active"
  revision: 2
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-12-25T00:00:00Z"
  requires:
    scenarios: ["vrooli-onboarding", "agent-manager"]
    commands: ["vrooli-onboarding library", "agent-manager"]
  origin: {kind: "authored"}
---
## Practice focus: Vrooli Onboarding Improve

Find the one place where the product says something that is not so, or leaves a person stuck, and fix that at its owner. The look of the screens is a separate job.

Required reading: `prompt-manager skill read improvement-do-and-dont`, `prompt-manager skill read scenario-work-ladder`, `prompt-manager skill read vrooli-onboarding`.

### What to measure
| Row | Wanted | Read it from | If not |
|---|---|---|---|
| plan-truth | Every finished change did what its plan showed, no more | `library changes`, each with its plan | Fix the plan rule, not the text |
| change-ends | Every change is done or has gone back. None is stuck | `library changes` | Fix the step at the control plane |
| needs-you-true | Each line names one cause and one next step that works | `library overview` | Join lines with one cause; repair the next step |
| yes-refused | A yes is refused only when something really changed | Changes and refusals | Narrow what the plan's revision looks at |
| first-result | A first job ends with a result a person kept | `job show` | Fix the job's data file, then the form |
| list-honest | No app without a name, a line and a room | `library list` | Fix the app's own file |

Take one reading, change one thing at the most serious row, and take the same reading again.

### Report
Each row as `in_band`, `out_of_band` or `unavailable`, with the evidence, the owner, and the reading before and after. Too few cases is `unavailable`, not a trend.

### Traps
- An empty list of changes proves nothing. Say so.
- Never make a row green by hiding a line from the person.
- A repair of the computer belongs to the control plane, never here.
