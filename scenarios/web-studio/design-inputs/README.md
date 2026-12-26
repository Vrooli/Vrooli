# Web Studio design inputs

Start with the smallest useful request. `web-studio inputs compose` includes the online research policy by default. The CLI assembles a prompt. The agent performs the research and supplies actual observations through `--references`. Keep sensitive details local. Use `--research local` or `--research off` to narrow the request.

The catalog is optional. From this directory, with an existing work folder and brief, resolve a request and compose the inputs before drawing.

```sh
mkdir -p "$folder/.studio"
node resolve.cjs inputs.json request.json > "$folder/.studio/decisions.json"
web-studio inputs compose "$folder" concept --brief brief.md --decisions "$folder/.studio/decisions.json"
```

A request can be as small as the following example.

```json
{"pins":{"task":"Find a missed delivery and arrange a new date.","research":"local"},"sample":["method"],"seed":124}
```

## Extending the catalog

Add a named group or append a field to a group. An ID is stable across presentation changes. Each field supplies a label and default. Use `type` for a text, number or boolean control, or supply an array of options with IDs, labels and structured JSON values. A choice can add an instruction and source. New fields automatically enter the form and the agent's decision file. A new medium may also need its own renderer.

```json
{
  "id":"units","label":"Distance units","default":"metric",
  "options":[
    {"id":"metric","label":"Kilometers","value":"km"},
    {"id":"imperial","label":"Miles","value":"mi"}
  ],
  "guidance":"Apply the unit consistently in lists and details."
}
```

- Use `when` on a field or `requires` on an option, e.g. `{"units":["metric"]}`. Values in one array are alternatives. All named dependencies must match. The resolver rejects cycles, unknown options and conflicting pins.
- Named preset values override catalog defaults. An explicit pin wins. For a sampled option the first draw is the unsigned FNV-1a hash of the decimal seed, a slash and field ID, modulo the eligible count. If the preferred choice prevents another pin, resolution tries compatible alternatives in catalog order. Record the catalog version and content with the request. Changing eligible options can change results.
- `researchField` identifies the control whose resolved ID travels as the document's research policy. Contradictory CLI flags fail. Fields marked `sample:false` cannot be randomized.
- Load `registry.js` and `form.js` as classic scripts. Call `inputForm(root, registry, request, onChange)` with `registry = designRegistry(catalog)`. Repaint with the returned request on change. Pass `registry.resolve(request).document` to the CLI as JSON. Browser values follow JavaScript number precision. Use strings for identifiers.
- `references.json` holds reusable candidates, their sources, the intended check and limits. Add a reference when research changes a design decision. Keep an account of the trial in the work. A candidate needs independent evidence before it replaces an established default.

Run `node --test registry.test.cjs` and `(cd ../cli && go test ./...)`. The Fieldwork proposal in Web Studio includes the catalog, a working form and a browser-to-CLI test in its managed work folder.

## Asking for more ambition

`--ambition standard|showpiece` sets how far the agent should go. The form shows it first under
**Brief**. Showpiece asks for wide reference research, a different composition for every section, one
thing the visitor operates, a separate page idea per product and two finished directions. The rules
live in `cli/ambition.json` and the catalog test checks the form against that file. For several
linked pages, choose the **Landing page set** deliverable (`campaign`).

## Choosing motion and respecting existing products

The agent chooses motion by default. Set `--motion auto|still|quiet|expressive|immersive` or pin
`motionPolicy` in a request. The CLI rejects a contradictory flag. The choice is independent
of product identity. A preserved theme can have different motion, and a complete redesign can
stay still. The catalog test checks the form against `cli/motion.json`.

Test each moment at rest, in progress, at completion and when interrupted. Record the event,
purpose, affected element, timing, easing, user control, expected focus, performance cost and
reduced-motion result. Preserve a still frame that communicates the same state. Auto describes
the designer's decision, not behavior inferred by a runtime model.

For existing work, pin only the agreed constraints. Capture the current task and style, identify
existing defects and test a before/after pair at the same widths. Keep the identity verdict
separate from usability. A failing required match stays visible. Treat a proposed style change
as an explicit departure. For new products use the brief and external peers to establish a
baseline. Earlier work can demonstrate a technique without becoming the standard for taste.

Bind a specific existing choice through a request such as
`{"inherited":{"palette":{"value":"pine","source":"product/v3/kit.json"}}}`.
The resolver preserves the source on the resolved field. A conflicting pin fails explicitly.
“Match” is an instruction to the agent. Supply inherited bindings for the actual target
to enforce them during sampling. A source string alone does not verify the visual match.

## Creative brief controls

Edit `commission.json` to add a group or field. Plain strings allow free direction. Entries starting with `@` reuse a field and its options from `inputs.json`. Build the UI to validate those references and regenerate the controls. Keep example-specific choices such as trail ordering in Fieldwork. The saved assignment retains the chosen wording even when catalogs change.
