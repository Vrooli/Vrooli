# Testing

## Run

```bash
# the packages you change, in a private home
(cd api && ../../../.vrooli/work/onboarding-redesign/tools/private-run.sh go test ./internal/library/)
# everything, on the server
test-genie execute vrooli-onboarding --wait
```

`private-run.sh` gives a test its own home, its own key store and no live API.
Use it for every run and every probe: without it, a test can change the settings
or the keys of the person who works here.

The whole run belongs to the server. Wait for it once, with the command that it
prints. How that works is in [`/docs/TESTING.md`](../../../../docs/TESTING.md).

## What proves what

| Test | Proves |
|---|---|
| `api/internal/<domain>` | the rules of one domain, with fakes at its edges |
| `api/handlers/<domain>` | codes, refusals, and what goes to another computer |
| `api` | the engine, the marks and the wiring, with a stand-in for the control plane |
| `cli` | each command against a server in memory, and its exit code |
| `ui/src/flows` | what a person does on the screens, in words that they see |
| [Browser tests](../../bas/README.md) | first visit with the Go API, offline navigation, and complete journeys with a library in memory |
| `experience/` | the journeys, in a browser |

## Never weaken these

- **Nothing is lost.** A settings file with fields that we do not know keeps them.
- **One writer.** Only `internal/operatorstate` writes settings.
- **Protect credentials.** Lists, plans, logs, browser caches and URLs must contain no secret values. Test individual reveal and encrypted recovery separately with an authorized person and invented credentials.
- **A yes needs a person.** Every call that changes something refuses an agent, and
  a stranger.
- **A yes is for one plan.** Something moved: nothing happens.
- **Every call is served, and every command has one.** The contract, the router,
  the terminal and the catalog of endpoints say the same.
- **Without a repository.** With only `BUNDLE_ROOT` set, the lists still answer.

## Rules

- Say what a person should get, not how the code does it. A test that pins the old
  product goes with the old product.
- No made-up copy of a real thing where the real one runs in a temporary home.
- Name the requirement: `[REQ:ID]`. Floors are in `.vrooli/testing.json`.
- A key in a test is an invented word, never a real one.
