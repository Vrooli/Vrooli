# What each screen must say

The screens of the house, as a contract that can be checked. The short table for people is [docs/SCREENS.md](../docs/SCREENS.md).

| Folder | Holds |
|---|---|
| `pages/` | One file for each screen: what it must say, its states, its parts, its claims |
| `journeys/` | The paths a person takes through several screens |

Check the files after an edit. This opens no browser.

```bash
experience-manager spec list vrooli-onboarding --check
```

## Drafts
A screen is a draft when a capture cannot reach it: its address holds an id (an app, a message, a change). Claims of a draft never fail a build. They are proven by `ui/src/flows/` and `bas/flow.py`.

## Claims
- `machine`: read from the running page.
- `manual`: seen by a person, or proven by the tests above.

## Order of work
Write the state here, check the files, build it, then take the pictures again with `bas/pictures.py`.
