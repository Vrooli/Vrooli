# Product pieces

Put a scenario's real interface on a design page. The tool compiles the scenario's own React components and styles into one script that any page can load, including a page inside Web Studio's sandbox. Use it instead of redrawing a component by hand.

```sh
node scenarios/web-studio/tools/product-pieces/build.mjs \
  --scenario system-monitor --entry pieces/vega.tsx --out src/pieces --name vega
```

`pieces/vega.tsx` is written for the design. It imports components through `@app/…` (the scenario's `ui/src`), gives them example data and exports a map of names to components as its default export:

```tsx
import { ResourceFocus } from "@app/features/overview/ResourceFocus";
export default { dial: Dial, plan: Plan };
```

On the page:

```html
<div id="dial" data-piece style="min-height:494px"></div>
<script src="pieces/vega.js"></script>
<script>
  const dial = Pieces.vega.mount(document.querySelector("#dial"), "dial", { percent: 91 });
  dial.update({ percent: 40 });
</script>
```

`mount(host, piece, props, pageAttributes)` returns `ready`, `update(props)`, `dress(attributes)` and `unmount()`. The host gets `data-piece-ready`, or `data-piece-failed` with the reason.

| Option | Use |
|---|---|
| `--keep REGEX` | Keep on-demand package modules that match. The rest are left out to save size |
| `--plugins spec#export` | Add an esbuild plugin the scenario needs |
| `--sources FILE` | List every repository file the build read, with its hash. A live page compares the list to know when a product has changed |
| `--at-src 1` | Resolve `@/…` to the scenario's `ui/src` |

## How it stays separate from the page

- Each piece lives in a shadow root. `html`, `body` and `:root` rules apply to the piece only.
- Width rules read the piece's own width, so a narrow piece on a wide page uses its phone layout.
- There is no network, storage or sign-in. Supply sample replies with `globalThis.__pieceAnswers[NAME] = (url, init) => data`.

A live page can ship pieces too. `scenarios/landing-page-business-suite/scripts/product-pieces.mjs` builds them into hashed folders and reports when they are out of date.

## Before you publish

- Use example data. Never put the operator's real sessions, files or names in an entry file.
- Reserve each piece's measured height in the page's HTML or CSS, at phone width too. Setting it from a script causes a jump.
- Load a script when its piece comes near the screen. Bundles are between 0.7 and 3 MB.
- Operate the piece and read what it says before writing the sentence beside it. A compact version may drop a control the full one has.
- Compare it with the running app at the same size.
- Let it move the way the app does: text streams, tools tick off, panels slide in. An answer that appears all at once reads as a picture.
- Match the reply type the app expects. Some endpoints read binary protobuf, and a JSON sample shows as "Unavailable".
- Find sample rows by name. The app may sort them.

`scope-css.mjs` is tested by `ui/tests/product-pieces.test.js`. A complete example is in `.vrooli/work/landing-redesign-v7`; its `peek.py` photographs one piece after a list of clicks.
