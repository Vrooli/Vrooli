---
name: web-experience-design
description: "Design and build distinctive, high-trust public web pages for products, services, and capabilities. Use when the outcome is a landing page, service site, portfolio, offer page, or web showcase that must be clear, memorable, fast, and usable. Stack-neutral: choose the simplest implementation that fits the real behavior; RCL, React, TypeScript, and image generation are optional."
license: "CC-BY-4.0"
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [web, landing-page, marketing, visual-design, performance, accessibility]
  icon: sparkles
  status: active
  revision: 13
  createdAt: "2026-12-09T00:00:00Z"
  updatedAt: "2026-12-21T12:00:00Z"
  requires:
    scenarios: [prompt-manager]
    commands: [prompt-manager skill read]
  origin:
    kind: authored
---

## Practice focus: Web Experience Design

Build a public web experience that makes its offer obvious, earns trust with evidence, and gives the right visitor a memorable reason to act. Use the lightest stack that meets the page's real interaction and delivery needs; visual quality does not require a React or TypeScript lock-in.

### Scope and handoffs

Use this method for marketing pages, service offers, capability pages, portfolios, and public product showcases. Keep offer truth and buyer evidence in their existing brief or research artifact. For Vrooli commercial pages, follow the applicable offer-evidence and approval rules; this skill does not authorize publishing, contact, purchases, or invented claims.

Use `experiential-ui-design` for substantial in-product scenario UI composition. Use `ux` for task journeys and usability evidence. Use `polish` only after the page direction and structure are already right. Do not require RCL, a mockup tool, a design framework, or generated art when the project does not need them.

Required reading:
- `path:docs/design/web-experiences/workflow.md` — the shared stages, exit evidence, and refinement loop.
- `path:docs/design/web-experiences/directions.md` — visual direction options and candidate comparison.
- `path:docs/design/web-experiences/color.md` — palette choice and role-based color review.
- `path:docs/design/web-experiences/motion.md` — when motion could carry the selected direction; add `prompt-manager skill read web-motion-design` when the page needs expressive motion or a meaningful interactive showpiece.

### Method

#### 1. Resolve the buyer decision

Write one compact page brief before styling:

| Field | Required answer |
|---|---|
| Visitor | The specific person or agent this page serves |
| Offer | What they can get, in concrete nouns |
| Outcome | What becomes easier, faster, safer, or possible |
| Proof | The artifact, result, source, or demonstration that supports the promise |
| Boundary | What the offer does not include or what remains unknown |
| Next step | The lowest-friction action that advances the decision |

Use the claim-evidence table in `path:docs/design/web-experiences/workflow.md#keep-claims-at-their-evidence-level` before styling. Keep wording at the level the recorded evidence supports.

For a paid fixed-scope service, establish the acceptance evidence, sign-off point, and failure remedy from the owner's actual terms before presenting the offer. Show supported terms beside the price or action. Pair each defined acceptance check with the artifact the buyer keeps; state how the overall result governs sign-off or the owner's stated remedy. Stack these pairs on phone rather than requiring horizontal reading. Leave unknown terms unresolved and never invent a guarantee.

Place the boundary beside any promise it qualifies. Mark synthetic examples as synthetic. Never turn a prototype action into a real intake, payment, download, or account flow unless that path exists and is authorized. If offer, proof, or boundary is unknown, preserve the gap and design around what is known.

If agents are intended buyers, treat that as a visitor requirement rather than an art style. Make scope, price and currency, delivery, inputs, exclusions, evidence, and next action explicit. Keep structured offer data (for example JSON-LD) synchronized with the visible page from the same current source. Metadata can support discovery; it does not make availability, checkout, or buyer protection live. Use an API or commerce integration for actions only when the offer owner has a real supported contract and the change is authorized. Keep the human-readable page and semantic controls usable as well. See `path:docs/design/web-experiences/workflow.md#if-agents-are-intended-buyers` and verify current platform guidance before an integration.

#### 2. Explore directions before polishing

If the brief leaves the visual form open, count credible directions from the catalog and choose a proof-story pattern from what the visitor needs to decide. Compare both when exactly two directions fit. When three or more fit, compare the three that differ most in visual medium, composition, and proof presentation. If only one fits, proceed with it and record why. Give each concept a short thesis and reason it fits this offer. Study one craft move from a reference such as type hierarchy, proof placement, image crop, or interaction; do not copy its identity. Do not create multiple versions that vary only by palette.

Compare the rendered first screen and a representative proof section. When the page uses hydrated or animated artwork, confirm the actual image is visible after startup and after the motion settles; DOM text does not prove the visual layer rendered. Keep a useful fallback for a failed visual layer. Ask a fresh reader to identify, within five seconds, what is offered, who it is for, and what to do next. If the direction cannot carry those answers, revise the hierarchy or reject it before implementation polish.

Use the simplest stack that fits:

| Page need | Starting point |
|---|---|
| Mostly content with a few links or toggles | Semantic HTML, CSS, and small vanilla JavaScript |
| Existing product site or shared app behavior | Keep its established stack and reuse only components whose real contract fits |
| Complex state, routing, or reusable application behavior | Choose the framework that the project already supports |
| A one-off visual or interaction | Use CSS, SVG, or a small script before adding a dependency |

This table selects a starting point, not a ban. Adopt RCL or another library when its available components materially reduce work and preserve the intended direction. Do not add TypeScript, a build system, a component library, or a runtime service only for the appearance of rigor.

#### 3. Give the page a visual thesis

Write one sentence that controls the composition. Choose a visual world from the offer's real subject, material, audience, or proof. Define a small set of CSS custom properties or equivalent tokens for type, color roles, spacing, surfaces, and motion. Keep the system small enough to explain.

Give each page one clear visual peak. Spend detail on that moment and the proof that makes the offer credible. Let copy, layout, typography, imagery, and interaction support the same thesis. Use a signature effect only when it explains, reveals, or makes the subject memorable. If a page would still look the same after changing its name and offer, revisit its thesis.

Treat style rules as context, not bans. A gradient, serif, glass surface, dark palette, card, or animation earns its place when the offer and composition explain it. Remove repeated generic choices when they accumulate into a template. Delete decoration, duplicate labels, unsupported claims, and sections that do not help the buyer decide.

Choose color roles from the page's visual world and existing brand requirements; do not start from a default SaaS palette. Name the intended motion level, including still, responsive, narrative, direct manipulation, or immersive. When the direction calls for a memorable moving story or showpiece, consider motion explicitly and use `web-motion-design`. If still composition carries the idea better, keep the page still.

#### 3a. Push for a signature, then keep it legible

When the brief calls for memorability or a page has already been judged competent but forgettable, pick a creative platform before layout: a physical object, place, process, visual art form, or surprising but understandable metaphor that belongs to this offer. Name the hero's one visual peak, the proof artifact that carries the idea, and the page gesture that moves the story forward. Build those directly into the composition with original art, typography, SVG, CSS, photography, or a small amount of JavaScript; a visual asset or interaction is optional when type and composition already make a strong signature. Do not require WebGL, a framework, or heavy motion to reach a distinctive result.

Keep the concepts structurally different. A new palette over the same centered headline, floating dashboard, three-column process, and scope panel is one direction with several skins. When comparing alternatives, vary the visual medium and narrative order too: for example, an evidence file, a dispatch manifest, an instrument readout, or a campaign poster. Use only a metaphor that makes the offer easier to understand. If the direction relies on a reference, identify one concrete craft move from it and make the result your own.

Before finishing, compare the served first screen against the nearest existing site or prior round. Ask whether someone can describe its signature after a brief look, and whether the signature explains the subject or simply decorates it. If either answer is weak, return to the creative platform and recomposition. Keep one strong peak; support it with clear offer, honest proof, and a usable next step. Do not pile on unrelated effects to manufacture excitement.

#### 3b. Plan the section sequence before building

Write one line per section: what the visitor learns or does there, and what fills the frame. Read the list back. If two lines could share a layout, merge them or give one a different shape. A small label over a headline over a paragraph over a card is one shape, however many times the colors change.

- Let one story carry the page, such as a day, a route, a session or a single object that changes.
- Give the visitor something real to operate, and let a later section remember what they did.
- For several products, give each its own page with its own composition, type and gesture. Share the facts, prices and navigation. Do not share the layout.
- Show each product with its own components. For a Vrooli scenario, mount them with `path:scenarios/web-studio/tools/product-pieces/README.md` and example data. A hand-drawn dial or chat window reads as cheap beside the real one, however strong the page idea is.
- Operate each component before writing the sentence beside it. A page that says "drag it" beside a control that cannot be dragged is a false claim.
- When one page passes through several products, change type, color, corners and scale with them, in one movement that follows the scroll and also runs backwards. Reserve the widest state so nothing jumps.
- Finish two directions that differ in medium and story, not in color.

#### 3c. Say less

Wordiness is the most common reason a finished page reads as machine-made. Cut before review, not after.

- Budget per section: a headline, one line of at most 15 words, then the thing itself. The first screen may need no line at all.
- Delete any sentence the picture, the control or the headline already says. Delete words that explain the page's own metaphor.
- Write the line from what the visitor gains, not from how the feature works.
- Keep a limit only where it changes the decision, beside the action it affects. Move the rest to plain answers near the end.
- Read the page with every paragraph hidden. If it still makes sense, most of them can stay hidden.
- Web Studio's `Reading load` check counts these words. A warning means cut, not reword.

#### 3d. Give price, download and account the same craft as the hero

These pages take the decision, and they are where effort usually runs out.

- **Price:** three choices at most, one of them clearly favored. Show the free or lowest price first when the bundle price could surprise. For a bundle sold beside single products, put one product and the full set side by side. Fold larger plans into a size choice on the bundle card. Show the yearly total next to the monthly figure. Check that no cheaper plan promises something the dearer one leaves out.
- **Download:** detect the system and offer one large button that names it. Keep files, checksums and older versions one step away. Show what to do after the click, including any security warning the visitor will meet. On a phone, offer to send the link to a computer.
- **Sign in:** design every state the product really has: new account, code, wrong or expired code, trouble signing in, connected app, account. Keep the product's actual method; do not add a password screen to a product without passwords.
- Keep floating elements clear of every buying or signing button.

#### 4. Build the real page

Implement the chosen direction in the project's actual delivery shape. Start with the content and responsive structure; add effects after the offer, proof, and action work without them. Use semantic elements, visible focus, keyboard-operable controls, meaningful link names, and reduced-motion behavior. Keep the primary action obvious and any secondary action quieter.

Use original or generated imagery when it gives the page a specific subject or material that code alone cannot carry. Art-direct composition, subject, lighting, negative space, and crop for the text placement. Reject images with garbled text, false product UI, or generic decoration. Prefer compressed, responsive image formats, declare intrinsic dimensions, and use a lightweight poster or fallback before expensive effects.

#### Make evidence scannable without losing its trail

Keep the claim, its source/date, at least one decision-relevant example, and any material limit visible in the default reading path. Choose a proof-story pattern from the direction catalog: for example, source-to-disposition for an exception, cited claim for research, acceptance trace for a fixed-scope service, or separate capability records when a bundle is not established. Show where evidence came from, what it shows, and what remains uncertain; do not substitute isolated metric tiles when the underlying record is more informative. Put secondary rows, full methodology, hashes, and supporting records behind a clearly named native disclosure or a direct file link. Do not hide scope, price, exclusions, risks, or details a visitor needs before using the primary action. Keep the evidence limitation beside the claim it qualifies. Consolidate repeated caveats and scope summaries; remove duplicate copy before hiding useful proof. On phone, review the full section sequence and page height. Treat height as a comparison signal, not a universal target.

#### 5. Judge the served experience and route back when it misses

Render the actual page at phone and desktop widths. Review the first screen, the strongest proof section, the main action, and the whole page flow. Operate every control that could change the buyer's decision. Include a narrow phone and a wide desktop; add awkward widths where the composition changes. Check keyboard use and reduced motion when the page has interaction or animation.

Use this review table:

| Review | Pass condition | If it fails |
|---|---|---|
| Five-second read | Visitor can name the offer, audience, and next step | Rewrite or reorder the first screen |
| Visual hierarchy | One obvious peak; action and proof read in the intended order | Change composition before tuning details |
| First-screen rendering | The headline, primary action, and intended visual focal point appear in the served capture after startup | Trace the visual layer's loading or animation path and show a useful fallback |
| Signature | A viewer can recall one page-specific visual idea, and it clarifies the offer | Change the visual world, hero composition, or story gesture; don't swap only the colors |
| Specificity | A name swap would make the art direction or proof feel wrong | Tie the concept to the actual subject or choose another direction |
| Trust | Important claims point to real evidence and limits are visible | Remove, qualify, or support the claim |
| Reading load | Each headline has at most one short line, and the first screen can be read in a glance | Delete sentences until the check passes |
| Page rhythm | Each section adds a necessary decision point; repeated caveats are consolidated; the key sample stays visible and deeper evidence remains reachable | Delete or combine repeated sections before collapsing the primary proof |
| Component finish | Each component, viewed alone at full size beside the running app, holds the same quality | Mount the real component. Do not add effects to a drawing |
| Section variety | Contact sheets of the whole page show different compositions. Web Studio's `Section variety` and `Linked pages` checks agree | Return to the section sequence and rebuild the weakest section |
| Responsive fit | Content remains readable and controls usable without overflow | Recompose the narrow layout; do not just scale the desktop page |
| Performance | Images reserve space and load at appropriate sizes; effects do not block the offer | Reduce bytes, defer work, or replace the effect |
| Function | Links and interactions work with pointer and keyboard | Fix the journey and rerender |

If the page feels generic after the first render, return to the visual thesis or composition. Do not attempt to rescue a weak concept with more gradients, cards, animation, or tiny polish. Keep performance visible in the design: measure the delivered page with available browser tooling, state what was measured, and distinguish a local lab result from field Core Web Vitals. Do not claim a performance score that was not measured.

### Output

Leave the working page, its essential brief and visual thesis, the rendered review evidence, and a short note naming known limits. Keep exploratory directions only when they help a real selection; do not create a parallel process ledger. Report what is demonstrably functional, what is illustrative, and what still needs buyer or owner evidence.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Start coding before the buyer decision is clear | Beautiful pages can conceal a vague offer | Write the offer, proof, boundary, and next step first |
| Render one generic template in several palettes | The concepts do not test different visual ideas | Change composition, world, subject, and proof treatment |
| Treat trends or exact design values as universal rules | Advice from one category may damage another | Keep only choices justified by this offer and audience |
| Call three palette variations three concepts | Shared composition makes them rank and feel alike | Change the medium, focal object, and story progression |
| Add unrelated motion or effects to force a wow moment | Visitors remember the effect and still may not understand the offer | Make the proof artifact itself the visual event |
| Add art, motion, or a framework to make the page feel expensive | Cost and complexity rise without improving meaning | Use one specific visual peak and the lightest implementation that supports it |
| Call a screenshot, synthetic artifact, or local browser capture buyer proof | It demonstrates the page, not demand, truth, or field performance | Label the evidence and state its limits |
| Stop when the desktop hero looks good | The full page and phone experience can still fail | Review the served phone and desktop journey, proof, controls, and lower sections |

### References

Use the stable references in `docs/design/web-experiences/` for normal work. The temporary design-intelligence collection informed their first version but is not a runtime or reading dependency. For new research, read `path:docs/design/web-experiences/sources.md`; verify standards and browser details at their maintained source.

No known operational edge cases for standard usage.
