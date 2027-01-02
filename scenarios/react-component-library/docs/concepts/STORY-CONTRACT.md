# Story Contract v5


`story.json` is the single declarative preview and test contract for one
catalog asset version. Version 5 is the authored contract: it carries public
argument definitions, deterministic fixtures, named composition roles, story
states, interactions, and expectations. Executable preview
recipes live only in the version-local `story.tsx`.

Each story names the question it answers: `anatomy` is the default rendered
shape, `axis` is a matrix for one declared enum prop, and `boundary` demonstrates
a meaningful edge condition. Axis stories declare their prop and the rendered
option union in `covers`; boundary stories may name states such as `empty`,
`truncate`, `overflow`, `loading`, `error`, `disabled`, `rtl`, or `forced-colors`.

These roles are deliberately separate: anatomy establishes the stable subject
shape, an axis proves the meaningful values of one public dimension, and a
boundary proves behavior at a credible edge. The canonical worked example is
`library/primitives/Text/versions/1.1.0/story.json`; use it when deciding
whether a new frame is a distinct question or only a duplicate specimen.

## Fixture principle

A story is a **fixture**: the component itself, rendered with the props, environment
and interactions that put it in one condition. Three cases cover everything:

| The specimen renders | Declared as | Belongs here? |
|---|---|---|
| The component alone | nothing (the default) | Yes |
| The component inside the smallest semantic host it cannot render without (a `ul` for a list item, a `table` for a row, a `dialog`, a context provider) | `host: { element, reason }` | Yes |
| The component inside page or scene chrome (a titled panel, a labelled frame, a caption row, sibling content) | not a fixture | No. Page and scene context belong to the **In Context** tab |

Chrome in a fixture hides what the component does on its own: the surrounding heading
supplies the text, the panel supplies the padding, the frame supplies the width. The
fixture checks below measure the component, so the thing they measure must be the
component.

The harness, not the story, says which elements are the component. The preview bundler
marks (`data-rcl-owned`) every host element the asset's own source creates, in JSX or
`createElement`, wherever a story mounts it and including portaled roots; elements the
story or another asset creates are never marked. The `context` check fails text or
boxes painted outside the marked elements (except the declared `host`). A test id on a
story's own wrapper proves nothing, and a story that paints content but none of the
component's own elements fails `no-owned-root`: the story wraps something else, or
the component only returns other assets and must render a root element of its own.

## Bad data and duplicate DOM

Two more readings come from the same page visit as the natural one:

- **Stress.** Spaced prose cannot show that a long identifier, URL or name still fits, so the
  harness appends one unbroken 48-character word to every visible text node of the subject,
  re-reads `clip` and `contain`, and puts the text back. It is persisted as a `fixture_checks`
  result of the same story whose evidence carries `environment.stress` (`Result.FixtureStress()`
  tells it from the natural-size and width rows). It fails where the component breaks under the
  longer text and held without it; a check the natural reading already fails reads `na`
  (`already-failing`) so one defect is not charged twice. The component fixes it; the story
  cannot. How depends on what the text is:

  | Text | Rule | Never |
  |---|---|---|
  | Label of a control (button, key cap, chip, tab, toggle, badge, menu or toolbar item) | Single line: `white-space: nowrap; overflow: hidden; text-overflow: ellipsis` with `min-inline-size: 0`. A short word is never broken, whatever box a host gives it; a label longer than its box is cut with an ellipsis and the full text stays in the accessible name. | `overflow-wrap: anywhere`, `word-break: break-all`, or wrapping a control the host sizes to its content |
  | Prose, description, value, title in a list or card | `overflow-wrap: break-word` with `min-inline-size: 0` on a flex or grid child. Words stay whole until one is longer than the line. | `overflow-wrap: anywhere` (it drops the min-content width to one character, so a flex item, grid track or shrink-to-fit box collapses and breaks short words at natural sizes) |
  | Label of a form field (checkbox, radio, switch, slider) | Wraps at word boundaries, `overflow-wrap: break-word`, and does not set `min-inline-size: 0` on the text, so a short word is never split when the row is squeezed. | `anywhere`, or `min-inline-size: 0` on the label text |
  | Code, paths, URLs, ids | `overflow-wrap: anywhere` is allowed here only on the element that holds the token itself, never on a control or on a container that shares a row with controls. | |

  Layout that makes these rules work:

  - A grid or flex parent of a single-line label gives its track `minmax(0, 1fr)` (or the item `min-inline-size: 0`).
    An implicit `auto` track takes its size from the label's full text width, so `max-inline-size: 100%` clamps
    nothing; that is why authors reached for `anywhere`. `fieldset` needs `min-inline-size: 0` for the same reason.
  - In a flex container, text must sit in its own element (a `span`) to take `min-inline-size`, `overflow` and
    `text-overflow`; a bare text node is an anonymous flex item and an ellipsis does not apply to it.
  - A badge or count placed inside a control is positioned against the control's root (`position: relative` on the
    root), not against the label slot, so the label's `overflow: hidden` does not clip it and its own text stays
    on one line (`white-space: nowrap`).
  - The squeezed `words` reading (a row that gives the component half the width it asks for) is the natural-size
    counterpart of the stress word: both must pass. A fix that satisfies only the stress word with `anywhere`
    fails `words`.

  Wrapping a control's label is a deliberate design (a full-width form action), stated by the
  component as a prop or a variant, and the natural-size fixture still shows every short word
  whole. The 48-character stress word is a test of the ellipsis or `break-word`, not a reason
  to let the shortest label split.
- **Words stay whole.** The natural reading has a `words` check: a word of the component's own
  text that a line splits ("Es" over "c") fails, `split-word`, except where the line had to break
  it: the run of text around the word, up to the next whitespace, is wider than the room the text
  has (a URL in a card, an identifier; the room is the nearest block container's content width,
  looking through inline boxes and flex items, because a flex item's own width is what shrinking
  took from it). A word is the run between break opportunities (whitespace, hyphens, soft hyphens,
  zero-width spaces, slashes). Text in a script written without spaces (CJK, Thai, Lao, Khmer,
  Myanmar), text the page hyphenates (`hyphens: auto`) and one-line text (`white-space: nowrap`,
  `pre`) is read as whole. Stress cannot see this defect: `overflow-wrap: anywhere` lets the
  stress word wrap, and also lowers a flex item's least width to one character, so a toolbar
  or keys bar squeezes the item until "Esc" breaks.
- **Squeezed.** So a **squeezed** reading sits beside the width and stress readings (a
  `fixture_checks` result carrying `environment.squeeze`; `Result.FixtureSqueeze()`; it answers
  only `words`). Each row of the subject (the parent of what the story mounted, harness wrappers
  looked through) is made a flex row as wide as its items want, with an inert spacer that leaves
  the items half of that width. This is how a consumer's toolbar, button group or keys bar
  treats a component, and items shrink to their least width. A word whole at the natural size and
  split now fails; a word the natural layout already broke is not charged twice. Out-of-flow
  subjects have no row (`na: no-row`), a subject with no text answers `na: no-text`. The fix is
  in the component: `overflow-wrap: break-word` (or an ellipsis), never `anywhere` or
  `word-break: break-all` on a label, and `min-inline-size: min-content` or `flex-shrink: 0`
  where a label must not give way.
- **Fingerprints.** A passing natural `render` check carries two 16-hex-character hashes in its
  value, and `FixtureChecks.DOMHash()` / `FixtureChecks.DrawnHash()` read them. `domHash` is
  structural evidence: tag, sorted attributes, text and live form values of the settled subject
  (ids and the attributes that point at them renumbered by first appearance; `data-rcl-*`, script
  and style excluded). `drawnHash` is what a person can see: the box, paint (background, border,
  outline, shadow, radius, opacity) and text style (colour, font, size, weight, decoration,
  transform) of every painted node in document order, relative to the subject's top-left, with the
  words and field values each shows. Attribute-only differences (a `data-tone`, `aria-busy`, a
  class with no rule, an aria-live region nothing paints) change `domHash` but never `drawnHash`,
  so attribute padding is not a distinct story. Judgments about twins and `inert` use `drawnHash`;
  `domHash` stays for evidence. A harness that states no `drawnHash` leaves it empty and no
  judgment may use it. `drawnHash` includes what an SVG draws, so two icons with different
  shapes differ and two with the same shapes are equal whatever their markup: path data and the
  other geometry attributes, the view box, every transform in the nesting, the computed paint
  (`currentColor` resolved), the words in `<text>`, a `<use>` followed to the symbol it draws
  (ids renumbered by first appearance), and an image's source. Class, `data-*`, `aria-*`, ids and
  `<title>` are not drawn and are not part of it.
- **One explicit kind and verdict per reading.** Every `rcl-fixture-checks/v2` payload names its
  `reading` (`natural`, `width`, `stress`, `squeeze` or `alias`); a width reading also states its
  width, and an alias reading states its alias in `environment`. Persisted readings carry a
  top-level `verdict`, stamped by Go (`FixtureChecks.Rollup()`) when the reading is decoded;
  whatever a harness states there is discarded. It is the worst of the checks: any
  `fail` is `fail`, else any `warn` is `warn`, else any `unmeasured` is `unmeasured` (a missing
  check is never passed over), else any `pass` is `pass`, else (all `na`) `na`. A reading stored
  before the field existed has none, and a reader shows that as not known, never guessing from the
  checks. The story's `fixture_checks` result verdict (`failed` exactly when the reading's verdict
  is `fail`) comes from the same checks.
- **Form controls are text.** An input's or textarea's value, a button input's caption, the
  selected option of a select and a placeholder (judged in its own colour) are read as text:
  contrast measures them, and `na: no-text` never covers visible text. A field scrolls its
  content, so a long value is not a clip. The stress reading lengthens them through their
  value (a number field takes digits), and a subject with no text at all (no text node,
  value, caption or placeholder) still answers with a `stress-no-text` row, never a missing one.
- **Hidden text is not read.** `words` reads what a person can see. Text in an element that hides
  itself (visually-hidden and `sr-only` text, a one-pixel clip, `opacity: 0`) or has no box
  (`display: none`, `font-size: 0`) is not a word of the fixture; the same text made visible is.
  Words styled in parts ("Es" and a bold "c" in one flow) are one word. A word that is split is
  charged even when an ancestor with `overflow: hidden` hides the second line, because it is
  rendered; a truncated label (`text-overflow: ellipsis` over one line) is not split. Right-to-left
  and mixed-direction lines are read by line, SVG `<text>` never wraps. Text a stylesheet
  generates with `::before` / `::after` is not read (a known blind spot, never a false fail).

## Responsive evidence

**Never author a story at a width.** A component test measures every story at each
required viewport width (`MeasuredWidthsPx`: 320 and 390, the widths the `responsive`
gate requires in `api/internal/gatedecl/declarations.json`) as well as at its natural size, so a fixture
that fits only a desktop viewport fails there on its own. Writing a "phone" or
"width-320" story to satisfy a gate is the page-scaffold pattern the fixture principle
rules out, and it no longer satisfies anything: the gate reads the width readings, not
a story's `geometry.width`.

How it works, so nobody has to rediscover it:

- One page visit per story. The runner opens the story with `widths=320,390`; after
  the natural reading the harness opens the same story, hidden, in a same-origin frame
  of each width (a real viewport, so the component's own media queries decide), runs
  the whole story there, and takes that frame's reading. No extra browser capture.
- The frame gives the story the whole viewport (the specimen padding and well are
  removed), and a width reading answers only the width-dependent checks, `clip` and
  `contain`. `contain` here also fails when the component extends past the screen
  (`viewportX`): a component wider than the phone is cut off or scrolls the page
  sideways however well it contains its own content. Contrast, touch size and the other
  checks are properties of the fixture and are read once, at the natural size.
- Every fixture is measured at every required width in a frame of that width, even one
  whose natural subject is narrower: a layout can depend on the viewport (`vw`, `%`,
  media queries), so narrow at 1280px is not known to fit at 320px.
- Each reading is persisted as a `fixture_checks` result of the same story (subject =
  story id) whose evidence carries `environment.width`; the natural-size row has none.
  `Result.FixtureWidth()` tells them apart. A width with no reading, or a frame that
  never answered (`width-probe-timeout`), is unmeasured, never passed.
- The `responsive` gate passes when no fixture fails at any required width, is
  unmeasured when a width has no reading for some fixture, and names the fixture and
  width in each finding. A story's `geometry` only sizes the browser viewport of its
  natural reading; it is not responsive evidence.

Status: the `host` field, the distinctness rule, prop-derived coverage, and the
deprecation and context-wrapper warnings are implemented and tested
(`api/internal/components/story_render.go`, `api/internal/gates/story_*.go`). The
context-wrapper detector reads `story.tsx` text and is advisory, never blocking.

## Required shape

Every contract has `schemaVersion: 5`, `kind` (`component`, `hook` or `page`), optional public `args`,
`environment.fixtures`, and at least one named story. Unknown fields are errors.
The published machine-readable contract is
`.vrooli/schemas/story-contract.schema.json`.

```json
{
  "$schema": "../../../../.vrooli/schemas/story-contract.schema.json",
  "schemaVersion": 5,
  "kind": "component",
  "args": { "fields": [{ "path": "tone", "kind": "enum", "options": ["success", "warning"] }] },
  "environment": { "fixtures": [] },
  "composition": {
    "specimen": { "module": "./story.tsx", "export": "MetricCard" },
    "fixture": { "asset": "fixtures.resource-collection", "version": "1.0.0", "state": "ready" },
    "frame": { "asset": "navigation.page", "version": "1.0.0", "region": "content", "fixture": "fixtures.user-directory" }
  },
  "stories": [{
    "id": "success",
    "name": "Success",
    "role": "axis",
    "axis": "tone",
    "covers": { "tone": ["success", "warning"] },
    "args": { "tone": "success" },
    "interactions": [{ "kind": "settle" }],
    "expect": [{ "kind": "role", "role": "status" }]
  }]
}
```

Two optional declarations carry a reason because a bare claim cannot be checked:

```json
{
  "notApplicable": { "loading": "The meter renders a value it is given; it never waits for one." },
  "stories": [{
    "id": "default",
    "name": "Default",
    "role": "anatomy",
    "host": { "element": "ul", "reason": "A list item is only valid inside a list element." },
    "composition": { "specimen": { "module": "./story.tsx", "export": "InList" } }
  }]
}
```

`host.reason` and every `notApplicable` reason need at least 20 characters; both are
validated by the parser and the published schema, and a missing or short reason is a
blocking diagnostic. `host.element` is checked by the `story-grammar` gate (see
[Story host](#story-host)).

`composition.specimen` is a named export from `./story.tsx`. `composition.harness`
is a versioned catalog harness with `asset`, `version`, `export`, and optional
JSON `config`. `composition.fixture` and `composition.frame` are immutable
catalog references. A story-level composition overrides only the roles it
declares; there is no second story-level `frame` field.

## Arguments and safe values

Each argument field has one unique dot-separated path and one kind: `text`,
`number`, `boolean`, `enum`, `object`, `array`, or `structured`. Values are
JSON scalars, arrays, and plain objects. Structured values use only the
allowlisted renderer tags (`$text`). Component-specific composition belongs in
the version-local `story.tsx`, referenced by `composition.specimen`. Style
choices belong to the component token contract, not to story args. The removed structured tags `$node`, `$icon`, `$handler`, `$rowKey`,
`$columns`, and `$filters` are blocking parser diagnostics; move their
behavior into the named `story.tsx` specimen instead.

## Story host

A host is the one semantic element a component cannot render without: `ul` or `ol` for a
list item, `dl` for a term, `table` or `tbody` for a row, `form` for a field, `dialog`
for a dialog part, `menu` for a menu item, `listbox` for an option, `provider` for a
context consumer. The list is `StoryHostElements` in `api/internal/components`. A host
is not a way to place the component on a page; `button`, `div`, `p`, `section` and
`main` are refused.

The `story-grammar` gate reports `catalog.story_host_invalid` (blocking on an open draft,
informational on the released latest) when a story's host is not on the list, when the story has no
specimen, or when the specimen (the exported component and every component the
`story.tsx` declares that it renders) contains no `<element>` tag, or for `provider`
no `<...Provider>` tag. A host that fails verification does not exempt the story from
the context-wrapper detector. A component's own compound parts (a `Menu.Trigger` for a
`Menu`) are part of the component, not a host: compose them in the specimen and declare
nothing.

## Story roles

The catalog asset taxonomy requires exactly one `role: anatomy` story (`catalog.story_anatomy_duplicate`
when there are several; page-route contracts may use several anatomy stories for distinct routes). The
requirement that there is an anatomy, and that every enum prop of the component has an `axis` story naming
it with every option rendered, is derived from the compiler-read props and enforced by `story-coverage`
(see Coverage); `args.fields` is not consulted. An axis story's `covers` values discharge release coverage
because they describe what a specimen renders, not merely the input passed to it. Boundary stories describe
conditions that cannot be reduced to an enum, such as empty content or truncation; one whose only args are
enum values is an axis value in disguise (`catalog.story_boundary_is_axis_value`). Every story
has at least one expectation (`catalog.story_tautological_expectation`; an expectation on `body` or `html`
is visible in every document and counts as none), and a story other than the anatomy asserts something the
anatomy does not (`catalog.story_expectation_inherited`, routed: a story whose every
expectation the default render also meets cannot fail when its own condition breaks). The
`story-grammar` gate enforces the structural role rules and relays an invalid contract once
(`catalog.story_contract_invalid`); `story-coverage` and `story-distinctness` enforce the two sections below.

`states` names the conditions a story renders. The accepted vocabulary is `empty`,
`one`, `many`, `overflow`, `loading`, `error`, `disabled`, `truncate`, `rtl`, and
`forced-colors`; any other value is a blocking diagnostic.

## Distinctness

Two stories are the same story when they **render** the same thing. The
`story-distinctness` gate fingerprints what renders: the effective composition
(specimen, harness, fixture, frame; the file-level composition applies to any role a
story does not override), the args with the component's code defaults applied (`({ tone = "quiet" })` makes an omitted `tone` and `"tone": "quiet"` the same render), environment,
the interactions that change the render, `apiState`, route, and geometry. A declared
`host` is not part of the fingerprint: the specimen renders the host, so the specimen
already is. It
ignores `id`, `name`, `description`, `role`, `states`, `expect`, and the deprecated
`mode` and `evidence`, because those are claims about a render, not part of it.
`settle` and `waitFor` only wait, so they do not distinguish a render; `click`,
`type`, `key`, `focus`, and `blur` change it and do.

Inputs that change nothing the user can see do not distinguish a render either: strings
are compared with leading and trailing whitespace trimmed (`"Hello "` is `"Hello"`), a
`key` interaction that presses only a modifier (`Shift`, `Control`, `Alt`, `Meta`,
`CapsLock`) is dropped, and a `focus` immediately followed by a `blur` of the same
target cancels out. Specimens are compared by what their code does, not by the name of
the export: in a `story.tsx`, an alias (`export const Empty = Default`) and a re-typed
copy of the same body are the same specimen, and so are two specimens whose bodies
differ only in their own name, whitespace, comments, and parentheses around JSX. A
specimen that renders a different helper component, or the same helper with different
props, is a different specimen.

Args that cannot resolve into valid props (a default that crosses an explicit scalar, a value of the
wrong kind) leave no render to compare and are reported as `catalog.story_args_unresolvable`.

Same render means duplicate (`catalog.story_sibling_duplicate`), whatever the stories expect. The survivor of a group is
its anatomy story, else an axis story, else a boundary story, else the first declared.
Each other story is reported with the remediation to delete it, or to change its args
or composition so it renders a different condition; a story that claimed a state the
component cannot render is resolved with a `notApplicable` waiver, never by merging
states onto another story. Stories that share one specimen export but differ in args
are distinct.

The gate, like `story-coverage`, checks the versions that can still change: each
asset's `latest` release and its open `draft`. Earlier releases are immutable, so a
finding on one could only be fixed by a version that supersedes it. Each finding names
the version it is on.

Different args are not proof of a different render. After a component test, the harness's
drawn fingerprint (`drawnHash`, see "Bad data and duplicate DOM") shows what each story really
painted, and `story-distinctness` reads it from the version's newest report when that report
matches the version's current source revision (a stale report describes other code and judges
nothing; a report without `drawnHash` judges nothing either). Two stories of one version with the
same drawn hash are twins (`catalog.story_dom_twin`: blocking on an open draft, informational on a
released version): the later one was added to put an enum option or state into some story, not to
show something. An attribute nothing paints never makes a story distinct. Delete it, or declare it:

```json
{"id": "status-retry", "role": "boundary", "args": {"status": "retry"},
 "inert": {"sameAs": "default", "reason": "retry only changes the aria-live region, which is not drawn"}}
```

`inert` says the component draws this condition the same as the story named by `sameAs`
(a different story of the contract that is not itself inert), with a reason of at least
20 characters. The anatomy cannot be inert and an inert story names no `states`: a story
that shows nothing of its own shows no state. An inert story still satisfies the
enum coverage (its args set the option, so the option is rendered) and is reported with its reason
(`catalog.story_inert`, informational), but it never counts toward a state requirement.
The claim is checked, not trusted: if the measured drawing of the two stories differs, the
declaration is false and blocks (`catalog.story_inert_contradicted`); delete `inert` and
give the story its own expectation. With no current measurement of both stories it is
unverified (`catalog.story_inert_unverified`): blocking on an open draft, informational on a
released version, so declaring stories inert is never a way around a missing report.

For an inert axis comparison, start with the reference story's records and
change just the option under review. For example, a hosted list changes its
accessibility roles. Keep the same status badges in both examples so that
the test measures the effect of the roles. Before requesting browser evidence,
run `react-component-library asset check <asset-id> --version <draft-version>`.
The unverified finding names any other resolved inputs that differ. Review
those differences before capture. Only measured drawings establish equivalence.

The indexer runs this same analysis once and serves the result in each story entry of
a projection's stories JSON: `renderKey` (equal keys mean equal renders) and
`duplicateOf` (the id of the surviving story; absent when the story is its own
survivor). Clients read those fields and do not recompute the comparison. A stored
projection carries them after its version is re-indexed.

## Coverage

The `story-coverage` gate derives what a component can render from its public props,
read with the TypeScript compiler (`packages/react-component-library/tooling/derive-props.mjs`,
fronted by `components.PropSurfaceDeriver`), not from words in its source. The compiler
resolves `Omit<>`, intersections, generics and props types imported from other library
assets, and follows every prop through the component body (and through the library
components it hands the prop to) to see where its value ends up. The same prop surface
serves the indexer's `args.fields`, so the gates and the workbench cannot disagree.

| Requirement | Derived from |
|---|---|
| one anatomy story | every renderable asset |
| an axis story per enum prop | an enum prop |
| `loading` | a boolean `loading`, `pending` or `busy` prop (an `is` prefix is accepted), or an enum prop with a `loading` or `pending` option |
| `error` | a prop whose name starts `error` (`is` and `has` prefixes accepted), or an enum prop with an `error` option |
| `empty`, `overflow` | a text prop that reaches a rendered child (directly, through a local alias, or through a library component that renders it) or is used as a form `value` or `placeholder`. A prop used only in `aria-*`, `title`, `alt`, ids or other attributes is not content, whatever it is called. A prop whose placement the compiler cannot follow falls back to its name (`label`, `title`, `description`, `message`, ...) |
| `empty`, `one`, `many` | an array prop placed in the render (mapped into children, or handed to a component that renders it). An array read only for `.length` or a condition is not a list |
| `disabled` | a boolean `disabled` prop (an `is` prefix is accepted) |

Every option of an enum prop must be rendered by some story: its args set the prop to the option,
a harness story lists it in `covers`, a specimen story draws it, or the component's code default is the
option and the story leaves the prop out. A specimen story draws the option its own args set when the
specimen receives that arg (`args.tone`, a destructuring, or `args` passed on whole), so a specimen that
only supplies a store or a frame needs no `covers`. Its `covers` counts for an option only when the
specimen file names the option (a literal, or a list it maps over) or receives it the same way:
`covers` is a declaration, and one specimen cannot close every option of an axis by listing them. That one rule (`components.StoryCoverageGaps`) also runs in the draft-publish
preflight over the same compiler-read props, so the gate and the publish step cannot disagree about what
the options are. A default is read from a destructuring initializer (`({ tone = "quiet" })`) or a `@default`
tag; a default the compiler cannot reduce to a literal is unknown, never guessed.

### Option aliases and open sets

Two rules keep a contract from padding stories to reach a count.

An **open set** is an enum whose options are a vocabulary, not designs the component draws
differently. The compiler marks it (`PropField.openSet`): a type that also takes any string
(`"a" | (string & {})`), a CSS property's value space (the union carries `inherit` and `revert`, as
csstype writes `align-items`), or the keys of an exported registry (`type IconName` with
`export const ICON_REGISTRY: Record<IconName, ...>`). One story that renders any one option of an open
set meets it, whichever story it is; the other options need none.

An **alias** is a declared option the component draws exactly as another option of the same prop
(`default` for the code default, `destructive` for `danger`). The contract says so once:

```json
"aliases": [{"prop": "variant", "options": ["destructive", "error"], "sameAs": "danger",
             "reason": "ControlBase maps destructive and error to the danger style table entry"}]
```

An aliased option counts as rendered when its target is, and an aliased `error` or `loading`
option derives no state of its own. The declaration is checked, not trusted: the prop must be an enum
of the component and every option and the target one of its options (`catalog.story_alias_invalid`),
the target cannot itself be aliased, and when two stories differ only in that prop, one set to the
alias and one to the target, the component test's drawn fingerprints must match
(`catalog.story_alias_contradicted`). The claim is also tried directly: on the contract's anatomy
story (the first story when none is), the harness re-renders the story with the prop set to the
target and to each aliased option and compares what each draws. Each aliased option has a
`fixture_checks` result of its own (`environment.alias`: prop, option, sameAs;
`Result.FixtureAlias()`; one check, `alias`): `pass` when they draw the same, `fail`
(`draws-differently`) when they do not, `unmeasured` (`render-failed`, `unstable-render`) when the
claim could not be tried. At most 24 options per story are tried. Each alias is reported with its reason
(`catalog.story_alias`, informational) so a reviewer sees what was claimed. An alias never replaces
the story for its target.

The `story-coverage` gate reads those results as the direct judgement: a `fail` is
`catalog.story_alias_contradicted` (blocking wherever raised), a `pass` holds the claim. Where the
harness could not try an option, or the report predates the probe, two stories that differ only in the
prop are the fallback evidence, either way. When a current report measured the version and nothing held
the claim, it is `catalog.story_alias_unverified`, which blocks an open draft: an alias is a claim to be
proved, not an exemption to be believed.

Nested props are part of the surface. An enum on the items of an array prop
(`actions[].tone`) is reported when no story renders an item with each option
(`catalog.story_nested_enum_uncovered`, informational).

**Fail closed.** A prop the compiler cannot resolve (an unresolved import, a missing
declaration) and a component it cannot find (no export named for the asset, or several
candidates) are `catalog.story_props_underived` findings, never an empty requirement set.
A prop deliberately typed `any` or `unknown` is an opaque value, not underived. Props typed as an
open record (`Record<string, unknown>`) name nothing to derive and are reported as underived, not as
"takes no props". A derived surface is cached by the version's own files and by the library files its
props resolve through (and their assets' manifests), so a dependency's edit or publish refreshes it.

A state is a claim the render has to back, judged on what the story renders and not on
what it says:

| State | A story meets it when |
|---|---|
| `empty` | it names the state and a triggering prop resolves to empty (`""`, `[]`, absent) where the anatomy's is not |
| `one` | it names the state and a triggering array prop holds exactly one item |
| `many` | it names the state and a triggering array prop holds two or more items, and differs from the anatomy |
| `overflow` | it names the state and a triggering text prop holds at least 80 characters (and twice the anatomy's), or it differs from the anatomy in geometry |
| `loading`, `disabled`, `error` | it names the state and the triggering prop is `true` (or, for `error`, a non-empty string), or its args set a triggering enum prop to the option itself (no naming needed) |
| any state not reached by args | it names the state and differs from the anatomy in its specimen (then it also needs a text, count, attribute or layout expectation), its interactions, or its API state, **and** the version's current component-test report shows its drawn fingerprint differs from the anatomy's |

A claim backed only by an input other than args is not measured by the contract, so it counts only
when the harness measured it: an unrelated click, or a specimen that draws the default, looks
the same and does not stand in for a state. With no current report (or one that predates `drawnHash`)
the claim is unverified (`catalog.story_coverage_unverified`): blocking on an open draft,
informational on a released version. A story measured drawing the same as the anatomy does not meet the
state at all. Geometry for `overflow` is exempt: a narrower container changes layout, which the
natural-size drawing does not capture.

A state is named in `states` or as a whole hyphen-separated word of the story id
(`request-error` names `error`). Geometry alone produces only `overflow`. One story
counts toward at most one state requirement (a maximum matching), so a single story
cannot stand for loading, error and empty at once. An axis story must render the option
it covers: without a specimen its args set the axis prop to a value other than the
anatomy's and `covers` lists only that value; a matrix of options needs the specimen that
renders it. The anatomy story is the default and cannot claim a state, and `covers` is a
declaration about an axis matrix, so it never satisfies a state. A story that renders the
same as a sibling does not count either; the finding says which story it duplicates.
Every finding names the prop that triggered the requirement and the version it is on.

An arg that is not a prop of the component renders nothing, yet it changes a story's
render key, so a duplicate can look distinct by `{"label": "x"}` when the prop is `title`.
For a story without a specimen or harness, every top-level arg must be a prop the
compiler read, a prop the component inherits (an HTML attribute type brings `disabled` and
`aria-*`), or `data-*`: `catalog.story_arg_unknown` names the arg and the story. A specimen
receives `{ args, environment, fixtures, log }`, so for a specimen story an arg counts only if the
specimen (or a story.tsx component it renders) reads it as `args.name`, `args["name"]` or a
destructuring of `args`; a specimen that uses `args` whole (spread, passed on) is not judged.

When a derived state truly does not apply, the contract says so instead of fabricating
a story:

```json
"notApplicable": { "error": "The component renders only what it is given and cannot fail." }
```

Only prop-derived states (`empty`, `one`, `many`, `overflow`, `loading`, `error`,
`disabled`) can be waived; anatomy and axis requirements cannot. A waiver is a visible,
reviewable claim: it needs a reason of at least 20 characters, and the gate reports each
one with its text (`catalog.story_waiver`, informational). A waiver must say something
specific and true:

- it must name the state or a prop that triggers it (`catalog.story_waiver_vague`);
- two states cannot share one reason (`catalog.story_waiver_duplicated`);
- `empty`, `one` and `many` cannot be waived for an array the component renders, which can
  always hold zero, one or many items (`catalog.story_waiver_reachable`);
- a waiver for a state no prop requires is stale (`catalog.story_waiver_stale`), and one
  that a story contradicts by naming the state or by rendering it is contradicted
  (`catalog.story_waiver_contradicted`), both informational.

### Staging and routed debt

The table also stages rules that are not about stories: `raw-tone-text` rides the same stages and the
same debt list, because "a stricter rule than the library was authored against" is one problem.

A rule the library was not authored against enters through one table, `storyFindingStages`
(`gates/story_stages.go`), which gives each finding code a stage and the gate that raises it. A code
with no entry blocks wherever it is raised (a parse fault, a refuted `inert` claim).

| Stage | Open draft | Released version |
|---|---|---|
| draft (`story_coverage_unverified`, `story_alias_unverified`, `story_dom_twin`, `story_inert_unverified`, `story_host_invalid`, `story_self_measuring`, `story_context_measured`, `story_contract_invalid`, `story_asset_unclassified`) | blocks | informational |
| debt (`story_coverage_missing`, `story_arg_unknown`, `story_waiver_*`, `story_props_underived`, `story_boundary_is_axis_value`, `args_fields_hand_authored`, `story_sibling_duplicate`, `story_anatomy_duplicate`, `raw_tone_text`) | blocks | blocks, unless `library/story-gate-debt.json` lists it for that version |

`library/story-gate-debt.json` is the worklist for the released versions measured when the stage was
introduced. An entry is `{code, asset, key, version, reason, owner}`:

- `key` is the finding's stable identity in the asset: `axis:<prop>`, `state:<state>`,
  `waiver:<state>:<code>`, `arg:<name>`, `boundary:<story>`, `sibling:<story>`, `anatomy`, `args-fields`
  `props`, or `<file>:<line>` for `raw_tone_text` (`<file>:<line>:<tone>` for a second tone on the same line).
- `version` binds the entry to the release it was measured on. A new release cannot borrow it, so
  publishing is when the asset's debt falls due; an open draft never borrows an entry either.
- `reason` is what is missing in the finding's words and `owner` is who clears it (a batch or
  `unassigned`). The loader refuses an entry without them, a duplicate, and a code that is not
  debt-staged.

A listed finding is reported as informational with the prefix "routed debt:" and still counts against
the "no `catalog.story_*` finding" done criterion. An entry that no longer matches a finding (paid, the
requirement went away, or the asset published a newer release) is reported as
`catalog.story_gate_debt_stale`, and `TestStoryGateDebtEntriesAllMatchALiveFinding` fails until it is
deleted. A release deletes them itself: the same step that writes the release (under the library
mutation lock, last, after the release is indexed) runs the debt gates for the asset it published and
removes that asset's entries no gate matches. If that step fails, the publish reports the failure and
its repair. `go run ./cmd/prune-story-debt` (from the api directory) does the same for the whole
library and is the repair for a list edited out of band. Neither ever adds an entry.

The list's size is data: `library/story-gate-debt.max` holds the entry count, and every tool that
writes the list writes the count with it. `TestStoryGateDebtOnlyShrinks` requires the two to be equal,
so a hand-added entry is red (new work meets the gates) and so is a hand deletion that leaves slack
for the debt to grow back into.

### Raw tone text

`raw-tone-text` flags source that paints text with a tone's fill token (`color: var(--color-danger)`,
a JSX style string, or `text-[var(--color-primary)]`) where the latest BaseStyles also defines the
tone's readable text token: `--color-<tone>-text` first (primary), else `--color-<tone>-foreground`
(status tones). The vocabulary is read from BaseStyles, so a tone that gains a text token starts being
flagged and a token BaseStyles does not define never is. Fills (`background`, `border-color`,
`outline-color`, `fill`, `box-shadow`) and derived values (`color-mix(...)`) are not text; story and
test files do not ship. One finding is raised per use, keyed `<file>:<line>`, with the replacement token
in its remediation. The measured fixture `contrast` check stays the truth; this gate names the cheap
cause at authoring time. A glyph painted by `currentColor` over a fill can be a legitimate use of the
fill token, and the same route clears it: switch it to the text token, which reads at least as well.

## Fixture checks

Status: **implemented.** The preview harness emits `rcl-fixture-checks/v2`; live UI messages and
persisted component-test reports use the same strict contract. Each payload states its reading
kind explicitly. The UI keeps legacy v1 payloads unmeasured until their source is rerun; it does
not infer a reading kind from environment flags.

Every fixture is visually checked on every component test run, not only the one a
reviewer selects. The preview harness computes the measurements and persists them as
data contract `rcl-fixture-checks/v2`: an explicit reading kind, the rendered subject box and
typography plus one verdict per registered check. The shared design-rule registry owns their
metadata, and the harness owns rendered measurements. The same
vocabulary applies to every check at every scope:

<!-- BEGIN GENERATED fixture-rule table -->
| Check | Severity | Threshold | Fix |
|---|---|---|---|
| `render` | error | {"minimumPaintedNodes":1,"minimumVisibleOpacity":0.01} | Render the component in the story fixture. |
| `size` | error | {"minimumPixels":1} | Give the component a usable rendered area. |
| `touch` | warning | {"defaultProfile":"apple","profileMinimumPixels":{"apple":44,"material":48,"desktop":40,"absolute":28},"minimumSizeTolerancePx":0.5} | Increase interactive target size or add adequate padding. |
| `contrast` | error | {"passRatio":4.5,"warnRatio":3} | Increase text-to-background contrast. |
| `clip` | error | {"slackPixels":1,"glyphOverhangEm":0.25} | Allow text to fit or declare an intentional clamp. |
| `contain` | error | {"slackPixels":1} | Keep rendered content within the component bounds. |
| `words` | error | {"maximumSplitWords":0} | Keep long words readable at narrow widths. |
| `context` | warning | {"maximumOutsideTextElements":0,"maximumOutsideBoxElements":0,"outsideTextVerdict":"fail","outsideBoxVerdict":"warn"} | Render the component itself without unrelated page chrome. |
| `alias` | error | {"sameDrawnHash":true} | Make the declared alias render the same visual result. |
| `gradient-worst-stop` | info | {"maxViolations":0,"minimumContrastRatio":4.5} | Increase text contrast against the gradient's worst colour stop. |
| `unique-view-transition-name` | info | {"maxViolations":0} | Give each view-transition-name one unique element in the page. |
| `near-miss-values` | info | {"maxViolations":0,"nearMissRatio":0.1,"minimumGreyLightnessSeparation":15} | Use the same value or make typography, neutral greys and spacing clearly distinct. |
| `focus-ring-radius` | info | {"maxViolations":0,"radiusTolerancePx":1} | Set the focus or selection ring radius to the host corner radius plus its gap. |
| `edge-corners-zero` | info | {"maxViolations":0,"viewportEdgeTolerancePx":1} | Set each corner touching the viewport edge to zero radius. |
| `single-line-full-radius` | info | {"maxViolations":0,"minimumCornerCoverage":0.5} | Use a full radius only for a one-line element. |
| `input-edge-contrast` | info | {"maxViolations":0,"minimumContrastRatio":3} | Make each visible form-field edge at least 3:1 against its field surface. |
| `icon-text-match` | info | {"maxViolations":0,"maximumSizeDifferencePx":1,"maximumColorChannelDifference":0} | Match the icon's rendered size and paint to its adjacent text. |
| `big-number-one-line` | info | {"maxViolations":0,"minimumFontSizePx":32} | Keep large numeric values on one line and reduce their size when space is tight. |
| `red-budget` | info | {"maxViolations":0,"redHueDegrees":12,"minimumSaturation":0.4} | Reserve red for destructive actions and error states. |
| `tooltip-width` | info | {"maxViolations":0,"maximumWidthPx":300,"selector":"[data-rcl-tooltip-content], [role='tooltip']"} | Keep tooltip panels at or below 300 px wide. |
| `toast-stack-count` | info | {"maxViolations":0,"maximumCount":3,"selector":"[data-rcl-toast]"} | Keep no more than three toasts open at once. |
| `tab-no-wrap` | info | {"maxViolations":0,"maximumLines":1,"listSelector":"[role='tablist'], [data-rcl-tablist]","tabSelector":"[role='tab'], [data-rcl-tab]"} | Keep all tabs on one row or let the tab list scroll horizontally. |
| `popover-viewport` | info | {"maxViolations":0,"tolerancePx":0,"selector":"[data-rcl-popover-content], [data-overlay='popover']"} | Keep the full popover inside the viewport. |
| `drawer-width` | info | {"maxViolations":0,"minimumWidthPx":320,"maximumViewportRatio":0.4,"selector":"[data-rcl-side-drawer], [data-overlay='drawer'][data-placement='right']"} | Keep desktop side drawers between 320 px and 40% of the viewport width. |
| `mono-label-costume` | warning | {"maxViolations":0,"maxViolationsBySurfaceProfile":{"operational":999,"marketing":0,"editorial":0}} | Reserve monospace for code and data; use the kit's text face for ordinary labels. |
<!-- END GENERATED fixture-rule table -->

| Verdict | Meaning |
|---|---|
| `pass` | measured and acceptable |
| `warn` | measured and borderline (a touch target under 44 px, contrast between 3 and 4.5) |
| `fail` | measured and unacceptable |
| `na` | the check does not apply to this fixture, with a reason; excluded from summaries |
| `unmeasured` | the check should have run and did not |

Bad data does not excuse bad rendering. A fixture that feeds the component an empty
string, a very long label or an unexpected value must still render without
unintended clipping (visible text cut off without `text-overflow: ellipsis` or a line
clamp) and without descendants spilling outside the component's box. That is why an
`overflow` story is required for text props: it is the fixture that proves it.

### The fixture-checks gate

Until the `fixture-checks` gate, a failed check reached only the draft-publish preflight's report
verdict: a released component whose words fell apart in a squeezed row was invisible to every rung.
The gate reads the same measurement (the version's current report, through `Scope.StoryMeasurements`,
read once per evidence pass) for the latest release and the open draft, and judges every reading
except the ones at a viewport width, which `responsive` owns: the fixture at its natural size, with a
long word appended to every text (`stress`) and squeezed in its row (`squeeze`). `render` and `context`
belong to the declared-behavior gates and `story-grammar`.

- A `fail` is a finding, `catalog.fixture_check_failed`, naming the version, the story, the reading,
  the check and the harness's sample. A `warn` is shown (`catalog.fixture_check_warning`) and does not
  drop the rung, matching the Go rollup the preflight reads.
- A version with no current report, a rendered story missing its natural, stressed or squeezed
  reading (whatever the harness usually emits), a story that never mounted, or a check the harness did
  not answer is **unmeasured**, never a pass: an older harness that never measured `words` says nothing
  about it. `components sweep` fills the reports.
- There is no debt list. A debt entry must be re-derivable from files alone and a measurement is not
  one, so a latest release that fails keeps the finding until a new release passes; a draft that fails
  is also refused by the preflight, which is the same verdict, not a second opinion.

## Retired stories

Coverage is never lost silently. When a release drops a story its predecessor carried,
the contract records it:

```json
"retired": [{ "id": "keyboard-virtualized", "reason": "Moved into the list story; the component no longer virtualizes by default.", "replacedBy": "many" }]
```

`reason` needs at least 20 characters; `replacedBy`, when present, must be a story in the
same contract; an id cannot be both retired and still declared. The draft check (and
therefore `draft-publish`) compares story ids with the asset's latest release and fails
the `story-retirement` stage for each removed story that had **interactions, an
expectation other than `visible`, or a specimen** and is neither kept nor retired. A story
that only rendered the component (visible, no interactions, no specimen) may be dropped
without a record, which is how a fake (a `loading` story with no loading prop) is removed
with one line or none. The list is not carried forward: it explains the step from the
previous release only.

## Deprecated vocabulary

These fields stay valid in the schema and parser because published releases are
immutable, and each produces a non-blocking warning that the `story-grammar` gate
surfaces as an informational finding on the latest release and open draft of an asset:

| Field | Why it is deprecated | Replacement |
|---|---|---|
| story `mode` | `pinned` is the only behavior; `live` restates that the story declares a specimen or harness, which the contract already shows | delete it |
| story `evidence` (`reviewSet`, `states`) | nothing reads it | delete it; name covered conditions in `states` |

A story's `description` is display text; it never satisfies a coverage requirement.

## Derived requirements

Selector identity and i18n keys are derived data, not authored story or
manifest declarations. The selector id is the stable catalog asset id and is
emitted by the selector-coverage derivation alongside its source pointer. The
i18n gate writes the derived key set to the generated catalog coverage record,
including the source hash used to detect staleness. A changed source hash
invalidates the record and requires derivation before adoption.

Token requirements follow the same rule: the indexer derives external CSS
custom properties from version source. `requiredTokens` is not a manifest
field.

The same rule applies to `args.fields`. The indexer reads the component's public
prop surface with the TypeScript compiler (see Coverage) and projects it into the
story read model: string unions become enum fields (options in declaration order),
booleans and numbers retain their scalar kind, strings and ReactNode props become text,
arrays and objects retain their collection or object kind, and a mixed union or
deliberately opaque value is `structured`. Inherited DOM attributes, `className` and
callbacks are omitted. Authors keep story args and expectations in `story.json`, but do
not maintain a second copy of the prop field definition. The `story-args-fields` gate
reports any remaining hand-authored copy (`catalog.args_fields_hand_authored`) so it can be removed without changing the
source of truth. A version whose surface could not be derived is indexed with empty
fields and a `prop_surface_unavailable` finding.

## Deterministic behavior

Stories provide public props only. Interactions are limited to `click`, `type`,
`key`, `focus`, `blur`, `waitFor`, and `settle`; targets are selectors or safe
role/name locators. Fixtures are data-only references resolved by the
server-owned registry. Expectations use the allowlisted role, text, attribute,
visibility, layout, and count vocabularies. Contracts cannot execute scripts,
import arbitrary providers, write storage, or use production network data.

## Diagnostics and authoring

The parser returns errors and warnings together. Errors block indexing and
execution. Warnings never block and identify authoring debt with a stable rule,
JSON pointer, and one-line remediation. The warning rules are:

- `deprecated_story_mode` and `deprecated_story_evidence` (see
  [Deprecated vocabulary](#deprecated-vocabulary)).
- `expect_unreachable_text` → a text expectation that does not occur in a story's
  args; use a specimen when React composition renders the content.

The `story-grammar` gate relays the deprecation warnings. It reads the harness's `context`
fixture check from the version's current component-test report and reports a story that is not
the component itself in the measured render as `catalog.story_context_measured` (blocking on an
open draft, informational on a released version; a story that declares a valid `host` is exempt).
It also keeps the advisory text detector `catalog.story_context_wrapper` for a story that declares no `host` and whose specimen
(directly or through components declared in the same `story.tsx`) renders one of the
page-chrome helpers `Showcase`, `PreviewShowcase`, `Specimen`, `Rig`, `Example`,
`Frame`, or `Live`. A helper declared in the `story.tsx` counts only when its own body
renders a heading, paragraph, or caption; a helper imported by name counts as declared.
`catalog.story_self_measuring` flags a component story whose specimen (the export and the
declarations it refers to in the `story.tsx`) calls `getComputedStyle`, `querySelector`,
`querySelectorAll`, `getBoundingClientRect` or `setAttribute`, or writes `.dataset`: a
specimen that measures its own render ships a private verdict nothing else can audit.
Measure in the component test or a fixture check, which run the same assertion against
every fixture. `useEffect` and state in a specimen are fine; only the measuring and
verdict-writing calls count. `catalog.story_host_invalid` (see [Story host](#story-host)) and
`catalog.story_self_measuring` are staged rules: blocking on an asset's open draft,
informational on its released latest, where they are the worklist for the next version.
The context-wrapper and deprecation findings are informational on both, reported for the latest release and open draft
of each asset. The detector reads source text, so it names a likely scene rather than
proving one. Measured on 2026-11-26 against the AST census of the latest versions (391
stories classified as page-chrome): 135 flagged, none of them outside the census
class (precision 1.00), and 135 of 391 found (recall 0.35; 0.46 of the 291 classified
strong). It misses wrappers built from bare `div`, `main`, or `section` elements and
helpers outside the list.

The parser accepts only schemaVersion 5; invalid or obsolete shapes are corrected in
their source contract. The repository contains no compatibility parser or
post-release story rewrite command.

## Component manifest

`component.json` owns catalog identity, release pointers, dependencies, slot,
tags, and design-style affinities. Its published schema is
`.vrooli/schemas/component-manifest.schema.json`. Selector ids, i18n keys, and
token requirements are generated from source and are never duplicated as
hand-authored manifest fields.

## Cross-references

- [CODE: api/internal/components/story_contract.go]
- [CODE: api/internal/components/indexer.go]
- [DOC: guides/asset-preview-composition.md]

## Application pages

A source-adjacent `<PageName>.story.json` uses `kind: page` and a concrete `route`. Individual stories may override the route with another concrete URL; dynamic `:parameter` placeholders and foreign origins are rejected. Page stories cannot define public asset args or preview composition. `apiState` contains exact `path`, `method`, HTTP `status` and JSON `body` fixtures. Fixtures install before App mounts; undeclared mutation methods, including Connect POST reads, return unavailable. Unmatched GET/HEAD requests may still load real static assets, so this is not an offline browser sandbox.

Run `components test page:<PageName> --version workspace --json`. Go discovery reads source-adjacent contracts; the browser runs the same evaluator as released assets. The route guard checks every served URL pattern has a story. Tests: `api/internal/components/page_stories_test.go`, `ui/src/page-stories.test.tsx`, and `ui/scripts/experience-routes-check.mjs`.
