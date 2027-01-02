# experience/

What each page has to make clear, in a form a validator reads. `requirements/`
says what the scenario does.

| Path | Holds |
|---|---|
| `index.json` | The pages and journeys |
| `pages/your-computers.json` | Your computers, `/` |
| `pages/computer.json` | A computer, `/computers/:id` |
| `pages/get-more.json` | Get more, `/get-more` |
| `pages/costs.json` | Costs, `/costs` |
| `pages/accounts.json` | Accounts, `/accounts` |
| `journeys/rent-use-and-end.json` | From a need to a receipt |
| `journeys/stop-paying-for-nothing.json` | From a cost that stands out to a change that can be taken back |
| `journeys/something-is-wrong.json` | A rental that won't end |

## Working rules

- Run `experience-manager spec validate compute-manager --json` after edits.
- A machine claim gates, so it only names what is always on the page. What needs
  a rental, a provider or a second computer is a manual claim.
- A state is declared only when a person can meet it.
- A journey step's `via` names an element of that step's page.
- Bindings are the `data-testid` values in `ui/src/consts/selectors.ts`.
- `ui/scripts/stories.mjs` walks the journeys against an invented world.
