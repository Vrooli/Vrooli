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

To look at what a real computer answered, give the server a third argument: a folder with `overview.json`, `list.json`, `parts.json` and `app.json`. The pictures called `kept-...` use it, and are left out unless you name them.

`cases/accessibility/all-screens.json` opens every screen of the running product and changes nothing. After an edit there, run `test-genie registry build` in the scenario's folder. How such cases work: [browser workflows](../../../docs/testing/BROWSER-WORKFLOWS.md).
