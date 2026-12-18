# Motion and Interaction Catalog

Motion is a page-design choice, not a checkbox. It can make a page feel authored when it reveals a relationship, gives feedback, makes a state change legible, or advances the story. A static page can still be high quality. A motion effect that does not fit the offer adds weight without adding meaning.

## Choose a motion scale

| Level | Name | Use when | Typical form |
|---|---|---|---|
| 0 | Still | The page's imagery, type, and composition already carry the idea. | No nonessential motion; interactions still have clear focus and hover states. |
| 1 | Responsive | A control needs acknowledgment or a visual asset benefits from a small physical response. | Short press feedback, an underline draw, a light lift, or a small state transition. |
| 2 | Narrative | Order or cause-and-effect is part of the explanation. | One-time reveal, SVG path draw, panel handoff, or typographic entry tied to the reading sequence. |
| 3 | Direct manipulation | The visitor learns by moving, choosing, comparing, or controlling the subject. | Drag, scrub, tilt, pointer-follow, or a stateful illustration with equivalent keyboard and touch paths. |
| 4 | Immersive | The visual world itself is the product of the experience and the budget supports it. | Layered scroll story, canvas, 3D/WebGL, or view transitions with a static fallback. |

Choose the lowest level that delivers the direction. If a page promises high craft or an interactive story, explicitly consider Levels 2–4 before choosing Level 0. Do not assume that a motionless page is automatically more performant or that an animated page is automatically more memorable.

## Pattern catalog

| Pattern | What it can communicate | Light implementation path | Avoid when |
|---|---|---|---|
| **Drawn path** | Source-to-result, progress, connection, or route | SVG `stroke-dashoffset` or CSS clip; keep labels visible when still | The path is decorative and does not correspond to a real relation |
| **Layered reveal** | A subject arriving, a comparison being uncovered, or the next story beat | CSS transform/opacity or clip-path; trigger once at a meaningful boundary | It delays access to the offer or repeats on every tiny scroll change |
| **Kinetic type** | One short, brand-specific phrase or editorial transition | CSS transforms, stagger with a small static fallback | It harms reading, animates long paragraphs, or depends on splitting words into inaccessible fragments |
| **Stateful specimen** | A choice or input changes a meaningful example | Native controls update a clearly labeled illustration and text | The state is fake, unlabelled, or unavailable from keyboard/touch |
| **Parallax depth** | A physical, layered scene or sense of scale | Two or three lightweight layers with small distance differences | The subject is a data dashboard, the motion distracts from copy, or movement causes disorientation |
| **Cursor response** | Direct control of an object, spotlight, or magnifier | Pointer events with static, touch, and keyboard alternatives | It imitates a native cursor, blocks selection, or has no non-pointer route |
| **Scroll progression** | A sequence whose order matters | Sticky chapter with an explicit progress state; avoid tying meaning to exact pixel positions | Content becomes inaccessible by normal scrolling or the page is read with reduced motion |
| **View transition** | Continuity between meaningful page or theme states | Native View Transition API when supported; ordinary navigation remains correct | A one-page content change does not need a page-level transition |
| **Ambient loop** | Atmosphere, light, or living material | Small, slow, pausable CSS/SVG loop; pause when offscreen when scripted | It is decoration in a reading area, moves continuously near text, or competes with controls |

The browser-performance guidance in [web.dev's animation overview](https://web.dev/articles/animations-overview) favors `transform` and `opacity` for inexpensive animation paths. This is a starting point, not a guarantee: inspect complex filters, large layers, and the target device.

## Shared motion rules

- Start with a complete, understandable still state. Motion may enhance the state; it must not repair weak hierarchy or carry essential information by itself.
- Use one primary showpiece per page. Make nearby controls quiet.
- Tie each effect to one purpose: feedback, origin, state, continuity, explanation, or rare delight. Remove effects with no named purpose.
- Prefer opacity and transform. Avoid animating layout properties on large regions when a composited transition can express the same change.
- Preserve interruption and navigation. A visitor must not wait for an animation to finish to read or act.
- Provide a `prefers-reduced-motion` path. Replace large movement and parallax with immediate state changes or simple opacity; leave essential information visible. See [MDN's reduced-motion guidance](https://developer.mozilla.org/en-US/docs/Web/CSS/Reference/At-rules/%40media/prefers-reduced-motion).
- Under WCAG 2.2 SC 2.2.2, automatically moving content that lasts over five seconds alongside other content needs a pause, stop, or hide mechanism unless the motion is essential. Prefer a brief, one-time cue for decorative storytelling; provide an accessible control for a longer loop. See [W3C's Pause, Stop, Hide explanation](https://www.w3.org/WAI/WCAG22/Understanding/pause-stop-hide.html).
- Support pointer, touch, and keyboard for any meaningful interaction. Hover is an enhancement, not the only way to discover content.
- Avoid auto-playing audio, flashing, unbounded movement, or motion that masks text. Provide pause or stop controls for persistent nonessential animation.
- Compare still and moving versions at phone width. Check that the first screen remains complete and that the motion does not delay the primary action.

## Motion decision record

```text
Chosen level:
Purpose:
Trigger and duration:
What changes visually:
Still state:
Keyboard and touch equivalent:
Reduced-motion behavior:
Performance risk / measured device:
```
