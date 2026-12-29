# The screens in a real browser

Two scripts use the built screens against a library in memory. They touch nothing on this computer.

```bash
cd ui
node_modules/.bin/vite build --outDir /tmp/house --emptyOutDir
node scripts/fixture-server.mjs 4600 /tmp/house
```

| Script | What it does |
|---|---|
| `python3 bas/flow.py http://127.0.0.1:4600` | Uses the product as a person would, on a computer, on a phone, and with no picture |
| `python3 bas/pictures.py http://127.0.0.1:4600 <folder> [<folder of the design's pictures>] [names...]` | Every screen at both sizes, beside its design. Also finds errors, words like "undefined", pages that scroll and targets under 44 px |

For the connection screens, use the picture names `invite-windows approve invite-line`. The phone checks look for the rendered street between the name and the sheet. A visible name tag and an intact canvas can survive a missing house. Keep the page styling unchanged when recording evidence. Check the real window and the flat fallback separately if a browser capture loses the scene.

To look at what a real computer answered, give the server a third argument: a folder with `overview.json`, `list.json`, `parts.json` and `app.json`. The pictures called `kept-...` use it, and are left out unless you name them.

`cases/accessibility/all-screens.json` opens every screen of the running product and changes nothing. After an edit there, run `test-genie registry build` in the scenario's folder. How such cases work: [browser workflows](../../../docs/testing/BROWSER-WORKFLOWS.md).

## Exercise a release build without a running installation

These checks use Python Playwright, Google Chrome and the built UI. The first-visit check
also uses the built API Base server and the Go checkout. On Linux, run them
from the scenario folder with the private test runner. Keep the build outside
the live `ui/dist` folder.

```bash
build=$(mktemp -d)
runner="$PWD/../../.vrooli/work/onboarding-redesign/tools/private-run.sh"
export PYTHONPATH="$(python3 -m site --user-site):${PYTHONPATH:-}"
(cd ui && node_modules/.bin/vite build --outDir "$build")
"$runner" python3 bas/offline.py "$build"
(cd api && ONBOARDING_UI_BUILD="$build" "$runner" go test -count=1 -run '^TestBrowserFirstVisit$' -v ./internal/server)
```

- **First visit** opens the root URL through the UI proxy and the Go handlers.
  It checks the first visible heading, chooses an available app from the checkout
  and requests its setup plan. It stops before approval. The computer, key
  store and surrounding services are isolated test doubles. Set
  `ONBOARDING_BROWSER_EVIDENCE` to an absolute folder to keep three screenshots.
- **Offline** installs the worker under a path on a shared test origin, then
  shuts down the server. It checks that a saved link opens with an actionable
  error, that another app's caches survive, and that the worker never replays
  the online page or stores responses from the API.
