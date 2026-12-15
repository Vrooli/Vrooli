// Real-browser cases for measureStage/buildFixtureChecks. The Go test
// (fixture_checks_browser_test.go) concatenates fixture-checks.js ahead of this
// file in one module script, loads it in headless Chrome, and fails on any case
// whose verdicts differ from `expect`.
//
// `expect` maps a check id to "verdict" or "verdict:reason". `value` maps a
// check id to the subset of its value that must match.

// The cases measure inside a fixed-size iframe: a headless window can still be
// 0x0 when the script starts, and the iframe's viewport is its CSS size.
const frame = document.getElementById("frame");
// The iframe starts as about:blank and navigates to its srcdoc.
async function loadedDocument() {
  for (let attempt = 0; attempt < 500; attempt += 1) {
    const candidate = frame.contentDocument;
    if (candidate && candidate.readyState === "complete" && candidate.getElementById("root")) return candidate;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error("the cases iframe never loaded its srcdoc");
}
const doc = await loadedDocument();
const root = doc.getElementById("root");
const results = [];

const stage = (inner) => `<div data-preview-stage="stage" style="font-family:'DejaVu Sans',sans-serif">${inner}</div>`;
const specimen = (inner) => `<div class="rcl-preview-specimen" data-preview-stage="specimen"><section class="rcl-preview-well"><p class="rcl-preview-well__meta" aria-hidden="true">Interactive specimen</p><div class="rcl-preview-well__content">${inner}</div></section></div>`;
const PIXEL = "data:image/gif;base64,R0lGODlhAQABAIAAAAUEBAAAACwAAAAAAQABAAACAkQBADs=";
const VISUALLY_HIDDEN = "position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0";
const BUTTON = "min-height:44px;min-width:44px;padding:0 12px;background:#fff;color:#111;border:1px solid #333";
// Pressable 1.0.7's label CSS (library/components/Pressable/versions/1.0.7/Pressable.tsx), the rule that
// lowered a flex item's least width to one character and showed "Esc" as "Es/c".
const PRESSABLE_STYLE = `<style>[data-rcl-control][data-rcl-pressable]{max-inline-size:100%;white-space:normal;overflow-wrap:anywhere}[data-rcl-pressable-content]{position:relative;display:inline-flex;align-items:center;min-inline-size:0;max-inline-size:100%}[data-rcl-pressable-label]{display:inline-flex;align-items:center;min-inline-size:0;max-inline-size:100%}</style>`;
const pressable = (label, extra = "") => `<button data-rcl-control data-rcl-pressable style="padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit;${extra}"><span data-rcl-pressable-content><span data-rcl-pressable-label>${label}</span></span></button>`;

const cases = [
  { name: "large numeric value wrapping across lines fails",
    html: stage(`<div style="width:180px;font-size:36px;line-height:1;overflow-wrap:anywhere">123456789012</div>`),
    expect: { "big-number-one-line": "fail" }, value: { "big-number-one-line": { violations: 1, lineCount: 2, sample: "123456789012" } } },
  { name: "large numeric value kept on one line passes",
    html: stage(`<div style="width:240px;font-size:36px;line-height:1;white-space:nowrap">123456789012</div>`),
    expect: { "big-number-one-line": "pass" } },
  { name: "red used for a non-destructive action fails",
    html: stage(`<span style="color:#d00">Bad</span>`),
    expect: { "red-budget": "fail" }, value: { "red-budget": { violations: 1, sample: "Bad" } } },
  { name: "red reserved for destructive action and error passes",
    html: stage(`<button aria-label="Delete" style="background:red;border:0;width:44px;height:44px;padding:0"></button>`),
    expect: { "red-budget": "pass" } },
  { name: "tooltip wider than 300 px fails",
    html: stage(`<span data-rcl-tooltip-content role="tooltip" style="display:block;width:320px">Help</span>`),
    expect: { "tooltip-width": "fail" }, value: { "tooltip-width": { violations: 1, sample: "320px tooltip" } } },
  { name: "tooltip at 300 px passes",
    html: stage(`<span data-rcl-tooltip-content role="tooltip" style="display:block;width:300px">Help</span>`),
    expect: { "tooltip-width": "pass" } },
  { name: "four simultaneous toasts fail",
    html: stage(Array.from({ length: 4 }, () => `<div data-rcl-toast style="position:fixed;width:120px;height:32px">Saved</div>`).join("")),
    expect: { "toast-stack-count": "fail" }, value: { "toast-stack-count": { violations: 1, sample: "4 toasts" } } },
  { name: "three simultaneous toasts pass",
    html: stage(Array.from({ length: 3 }, () => `<div data-rcl-toast style="position:fixed;width:120px;height:32px">Saved</div>`).join("")),
    expect: { "toast-stack-count": "pass" } },
  { name: "tabs wrapping to another row fail",
    html: stage(`<div role="tablist" style="display:flex;flex-wrap:wrap;width:120px"><button role="tab" style="flex:none;width:70px;height:44px">One</button><button role="tab" style="flex:none;width:70px;height:44px">Two</button></div>`),
    expect: { "tab-no-wrap": "fail" }, value: { "tab-no-wrap": { violations: 1, sample: "2 tab rows" } } },
  { name: "tabs scrolling on one row pass",
    html: stage(`<div role="tablist" style="display:flex;flex-wrap:nowrap;overflow:auto;width:120px"><button role="tab" style="flex:none;width:70px;height:44px">One</button><button role="tab" style="flex:none;width:70px;height:44px">Two</button></div>`),
    expect: { "tab-no-wrap": "pass" } },
  { name: "popover crossing viewport edge fails",
    html: stage(`<div data-rcl-popover-content style="position:fixed;left:1240px;top:100px;width:100px;height:40px">Menu</div>`),
    expect: { "popover-viewport": "fail" }, value: { "popover-viewport": { violations: 1, sample: "popover crosses viewport edge" } } },
  { name: "popover fully inside viewport passes",
    html: stage(`<div data-rcl-popover-content style="position:fixed;left:1180px;top:100px;width:100px;height:40px">Menu</div>`),
    expect: { "popover-viewport": "pass" } },
  { name: "desktop drawer wider than 40 percent fails",
    html: stage(`<aside data-rcl-side-drawer style="position:fixed;right:0;width:600px;height:200px">Drawer</aside>`),
    expect: { "drawer-width": "fail" }, value: { "drawer-width": { violations: 1, sample: "600px drawer" } } },
  { name: "desktop drawer within the width range passes",
    html: stage(`<aside data-rcl-side-drawer style="position:fixed;right:0;width:400px;height:200px">Drawer</aside>`),
    expect: { "drawer-width": "pass" } },
  { name: "input edge below 3:1 fails",
    html: stage(`<input aria-label="Email" style="box-sizing:border-box;width:220px;height:40px;border:1px solid #ddd;background:#fff;color:#111">`),
    expect: { "input-edge-contrast": "fail" }, value: { "input-edge-contrast": { violations: 1, minimumRatio: 1.36, sample: "Email" } } },
  { name: "input edge at 3:1 or above passes",
    html: stage(`<input aria-label="Email" style="box-sizing:border-box;width:220px;height:40px;border:1px solid #767676;background:#fff;color:#111">`),
    expect: { "input-edge-contrast": "pass" }, value: { "input-edge-contrast": { violations: 0, minimumRatio: 4.54 } } },
  { name: "inline icon with different size and colour from text fails",
    html: stage(`<div style="font-size:16px;color:#111"><svg aria-hidden="true" width="24" height="24" viewBox="0 0 24 24"><path fill="#f00" d="M2 2h20v20H2z"/></svg><span>Save</span></div>`),
    expect: { "icon-text-match": "fail" }, value: { "icon-text-match": { violations: 2, sizeMismatches: 1, colorMismatches: 1, sample: "Save" } } },
  { name: "inline icon matches text size and current colour",
    html: stage(`<div style="font-size:16px;color:#111"><svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16"><path fill="currentColor" d="M1 1h14v14H1z"/></svg><span>Save</span></div>`),
    expect: { "icon-text-match": "pass" } },
  // ---- false fails the review reproduced --------------------------------
  { name: "inline visually-hidden text inside a button is not a clip",
    html: stage(`<button style="${BUTTON}">Go<span data-overflow-count style="${VISUALLY_HIDDEN}">+3 more items are hidden</span></button>`),
    expect: { render: "pass", clip: "pass", contain: "pass", touch: "pass", contrast: "pass" } },
  { name: "a 1px overflow-hidden box without clip() is hidden too",
    html: stage(`<div style="background:#fff;color:#111;width:120px">Label<span style="position:absolute;width:1px;height:1px;overflow:hidden;white-space:nowrap">a very long counter text</span></div>`),
    expect: { clip: "pass", contain: "pass" } },
  { name: "everything inside a visually-hidden ancestor is hidden",
    html: stage(`<div style="${VISUALLY_HIDDEN}"><button>Close</button></div><div style="background:#fff;color:#111">Body</div>`),
    expect: { touch: "na", clip: "pass" } },
  { name: "transparent component text over the specimen gradient is measured against the harness colour",
    html: specimen(`<span style="color:#222">Ghost label</span>`),
    expect: { render: "pass", contrast: "pass" } },
  { name: "text over a gradient the component owns is unmeasured, not passed",
    html: stage(`<div style="background:linear-gradient(red,blue);color:#fff;padding:8px">over a gradient</div>`),
    expect: { contrast: "unmeasured:background-image" } },
  { name: "text clipped to its own background has no colour to judge",
    html: stage(`<div style="background:linear-gradient(red,blue);-webkit-background-clip:text;background-clip:text;color:transparent;font-size:24px">Gradient heading</div>`),
    expect: { contrast: "unmeasured:background-image" } },
  { name: "gradient-only element is painted",
    html: stage(`<div style="width:100px;height:40px;background:linear-gradient(red,blue)"></div>`),
    expect: { render: "pass", size: "pass", clip: "na", contrast: "na" }, subject: { width: 100, height: 40 } },
  { name: "box-shadow-only element is painted",
    html: stage(`<div style="width:60px;height:30px;box-shadow:0 0 0 3px #333"></div>`),
    expect: { render: "pass" } },
  { name: "outline-only element is painted",
    html: stage(`<div style="width:60px;height:30px;outline:2px solid #333"></div>`),
    expect: { render: "pass" } },
  { name: "a native checkbox is painted",
    html: stage(`<label><input type="checkbox"></label>`),
    expect: { render: "pass", size: "pass" } },
  { name: "native range, progress and meter are painted",
    html: stage(`<input type="range"><progress value="3" max="10"></progress><meter value="0.4"></meter>`),
    expect: { render: "pass" } },
  { name: "an hr is painted",
    html: stage(`<hr style="width:120px">`),
    expect: { render: "pass" } },
  { name: "svg text is real text",
    html: stage(`<svg width="200" height="40" role="img" aria-label="chart"><text x="4" y="24" fill="#111">Quarterly chart</text></svg>`),
    expect: { render: "pass", clip: "pass" } },

  // ---- opacity -----------------------------------------------------------
  { name: "a fully transparent subtree renders nothing",
    html: stage(`<div style="opacity:0;background:#fff;color:#111">invisible</div>`),
    expect: { render: "fail:empty" } },
  { name: "a faded ancestor fades its text",
    html: stage(`<div style="opacity:0.5;background:#fff;color:#000;padding:8px">half faded</div><div style="background:#fff;color:#000;padding:8px">solid</div>`),
    expect: { contrast: "warn" } },
  { name: "a faded ancestor over the harness surface weakens the text",
    html: stage(`<div style="opacity:0.4"><p style="margin:0;color:#000">faint text</p></div>`),
    expect: { contrast: "fail" } },

  // ---- clip --------------------------------------------------------------
  { name: "text cut off by overflow hidden fails",
    html: stage(`<div style="width:100px;overflow:hidden;white-space:nowrap;background:#fff;color:#000">A very long label that is cut off</div>`),
    expect: { clip: "fail" } },
  { name: "ellipsis is intentional truncation",
    html: stage(`<div style="width:100px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;background:#fff;color:#000"><span>A very long label that ellipsizes</span></div>`),
    expect: { clip: "pass" } },
  { name: "line-clamp is intentional truncation",
    html: stage(`<p style="width:100px;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;background:#fff;color:#000">A very long label that is cut off and keeps going for many more words than two lines</p>`),
    expect: { clip: "pass" } },
  { name: "a scroller keeps its text",
    html: stage(`<div style="width:100px;overflow:auto;white-space:nowrap;background:#fff;color:#000">A very long label that is scrollable</div>`),
    expect: { clip: "pass" } },
  { name: "tight line-height in a clipped box is not a cut-off",
    html: stage(`<span style="display:inline-block;height:16px;line-height:1;overflow:hidden;font-size:16px;white-space:nowrap;background:#fff;color:#000">Tagline</span>`),
    expect: { clip: "pass" } },
  { name: "a badge whose text fits its box is not clipped",
    html: stage(`<span style="display:inline-flex;align-items:center;height:20px;padding:0 8px;overflow:hidden;font-size:12px;border:1px solid #888;border-radius:10px;background:#fff;color:#000">Badge</span>`),
    expect: { clip: "pass" } },
  { name: "a slide partly inside an overflow-hidden track is by design",
    html: stage(`<div style="width:200px;overflow:hidden;scroll-snap-type:x mandatory;background:#fff;color:#000"><div style="display:flex;width:700px"><div style="flex:0 0 150px">First slide</div><div style="flex:0 0 150px">Second slide partly shown</div><div style="flex:0 0 150px">Third</div></div></div>`),
    expect: { clip: "pass", contain: "pass" } },
  { name: "a two-slide track moved by a transform is by design",
    html: stage(`<div style="width:200px;overflow:hidden;background:#fff;color:#000"><div style="display:flex;width:300px;transform:translateX(-10px)"><div style="flex:0 0 150px">First slide</div><div style="flex:0 0 150px">Second slide text</div></div></div>`),
    expect: { clip: "pass" } },
  { name: "uniform slides with nothing that moves the row are a cut-off",
    html: stage(`<div style="width:200px;overflow:hidden;background:#fff;color:#000"><div style="display:flex;width:700px"><div style="flex:0 0 150px">First slide</div><div style="flex:0 0 150px;white-space:nowrap">Second slide partly shown</div><div style="flex:0 0 150px">Third</div></div></div>`),
    expect: { clip: "fail" } },
  { name: "a long title pushing its badge out of an overflow-hidden card is a cut-off",
    html: stage(`<div style="width:200px;overflow:hidden;border:1px solid #000;background:#fff;color:#000"><div style="display:flex;gap:8px;white-space:nowrap"><span style="flex:none">A very long card title that overflows the card</span><span style="flex:none;background:#eee">Badge</span></div></div>`),
    expect: { clip: "fail" } },
  { name: "unlike items in a cut row stay a cut-off even with a snap point",
    html: stage(`<div style="width:120px;overflow:hidden;scroll-snap-type:x mandatory;border:1px solid;background:#fff;color:#000"><div style="display:flex"><span style="flex:none;white-space:nowrap">Long unwrapped label</span><span style="flex:none">x</span><span style="flex:none">y</span></div></div>`),
    expect: { clip: "fail" } },
  { name: "a slide wholly outside the clip box is off-screen",
    html: stage(`<div style="width:100px;overflow:hidden;white-space:nowrap;background:#fff;color:#000"><div style="transform:translateX(300px);display:inline-block">next slide</div></div>`),
    expect: { clip: "pass" } },

  // ---- context: the fixture is the component, not the component inside something
  { name: "a component alone passes the context check",
    html: stage(`<div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div>`),
    context: { owned: true }, expect: { context: "pass" } },
  { name: "a heading the story wrapped around the component is context",
    html: stage(`<section><h2 style="margin:0">Showcase</h2><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></section>`),
    context: { owned: true }, expect: { context: "fail:outside-subject" },
    value: { context: { text: 1, boxes: 0, sample: ["Showcase"] } } },
  { name: "a bordered frame around the component with no text only warns",
    html: stage(`<div style="border:1px dashed #888;padding:12px"><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></div>`),
    context: { owned: true }, expect: { context: "warn:outside-subject" },
    value: { context: { text: 0, boxes: 1 } } },
  { name: "layout-only wrappers around the component are not context",
    html: stage(`<div style="display:flex;padding:16px"><div style="display:grid"><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></div></div>`),
    context: { owned: true }, expect: { context: "pass" } },
  { name: "a sibling label outside the component is context",
    html: stage(`<div><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div><p style="margin:0;color:#000">Caption the story added</p></div>`),
    context: { owned: true }, expect: { context: "fail:outside-subject" } },
  { name: "the declared required host is not context",
    html: stage(`<ul style="margin:0;padding:0;border:1px solid #888"><li data-rcl-owned style="background:#fff;color:#000;list-style:none">Item</li></ul>`),
    context: { owned: true, host: "ul" }, expect: { context: "pass" } },
  { name: "the same host is context (a warning, it paints no text) when the story did not declare it",
    html: stage(`<ul style="margin:0;padding:0;border:1px solid #888"><li data-rcl-owned style="background:#fff;color:#000;list-style:none">Item</li></ul>`),
    context: { owned: true }, expect: { context: "warn:outside-subject" } },
  { name: "a story that renders none of the component's own elements never passes",
    html: stage(`<div style="background:#fff;color:#000;padding:8px">Card</div>`),
    context: { owned: true }, expect: { context: "fail:no-owned-root" }, value: { context: { painted: 1 } } },
  { name: "a fixture that paints nothing has no context to judge",
    html: stage(`<div></div>`),
    context: { owned: true }, expect: { context: "na:nothing-rendered" } },
  { name: "a wrapper carrying the component's test id is not the component",
    html: stage(`<section data-testid="primitives.card" style="padding:8px"><h2 style="margin:0">Chrome</h2><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></section>`),
    context: { owned: true }, expect: { context: "fail:outside-subject" }, value: { context: { text: 1, sample: ["Chrome"] } } },
  { name: "a component that only renders another asset's element is found through its React fiber",
    html: stage(`<h2 id="delegated" style="margin:0;color:#000">Heading text</h2><p style="margin:0;color:#000">Caption the story added</p>`),
    setup: (page) => {
      const props = {};
      (page.defaultView.__rclOwnedProps ||= new WeakSet()).add(props);
      page.getElementById("delegated").__reactFiber$test = { return: { memoizedProps: {} , return: { memoizedProps: props } } };
    },
    context: { owned: true }, expect: { context: "fail:outside-subject" }, value: { context: { text: 1, sample: ["Caption the story added"] } } },
  { name: "a fiber that never reaches a recorded element leaves the content outside",
    html: stage(`<h2 id="story" style="margin:0;color:#000">Story heading</h2>`),
    setup: (page) => { page.getElementById("story").__reactFiber$test = { return: { memoizedProps: {} } }; },
    context: { owned: true }, expect: { context: "fail:no-owned-root" } },
  { name: "every root of a component that renders several (a fragment) is the component",
    html: stage(`<div data-rcl-owned style="background:#fff;color:#000;padding:8px">First</div><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Second</div>`),
    context: { owned: true }, expect: { context: "pass" } },
  { name: "content the story passes into the component is inside it",
    html: stage(`<div data-rcl-owned style="background:#fff;color:#000;padding:8px"><h3 style="margin:0">Story title</h3><p style="margin:0">Story body</p></div>`),
    context: { owned: true }, expect: { context: "pass" } },
  { name: "a bare component the harness mounted itself has no wrapper to find",
    html: stage(`<div style="background:#fff;color:#000;padding:8px">Badge</div><p style="margin:0;color:#000">harness chrome</p>`),
    context: { direct: true }, expect: { context: "na:harness-mounted" } },
  { name: "a fixture measured without a subject selector has no context check",
    html: stage(`<div style="background:#fff;color:#000;padding:8px">Hook demo</div>`),
    expect: { context: "na:not-a-component" } },
  { name: "a trigger button beside a portaled dialog is context unless the story declares a host",
    html: stage(`<button style="${BUTTON};font:inherit">Open</button>`), layer: `<div role="dialog" data-rcl-owned style="position:fixed;left:100px;top:100px;width:300px;background:#fff;color:#000;padding:16px">Dialog body</div>`,
    context: { owned: true }, expect: { context: "fail:outside-subject" },
    value: { context: { text: 1 } } },

  // ---- opacity and backdrops -------------------------------------------------
  { name: "a faded card fades its text and background together, once",
    html: `<div data-preview-stage="stage" style="background:#000"><div style="opacity:.5;background:#fff;color:#000;padding:8px">Card text</div></div>`,
    expect: { contrast: "pass" }, value: { contrast: { ratio: 5.28 } } },
  { name: "text on an unfaded mid grey card reads the same as the faded white one",
    html: `<div data-preview-stage="stage" style="background:#000"><div style="background:#808080;color:#000;padding:8px">Card text</div></div>`,
    expect: { contrast: "pass" } },
  { name: "a faded ancestor fades a nested card over the page behind it",
    html: `<div data-preview-stage="stage" style="background:#000"><div style="opacity:.5"><div style="background:#fff;color:#000;padding:8px">Card text</div></div></div>`,
    expect: { contrast: "pass" }, value: { contrast: { ratio: 5.28 } } },
  { name: "a caption over an image the pointer passes through has an unknowable backdrop",
    html: stage(`<div style="position:relative;width:200px;height:80px;background:#fff"><img alt="" src="${PIXEL}" style="position:absolute;inset:0;width:100%;height:100%;pointer-events:none"><p style="position:relative;margin:0;color:#fff">Caption on a photo</p></div>`),
    expect: { contrast: "unmeasured:background-covered" } },
  { name: "an image beside the caption does not hide its backdrop",
    html: stage(`<div style="display:flex;width:300px;background:#fff;color:#000"><img alt="" src="${PIXEL}" style="width:40px;height:40px"><p style="margin:0">Caption beside a photo</p></div>`),
    expect: { contrast: "pass" } },
  { name: "an image outside the layer the background resolved to cannot cover the text",
    html: stage(`<div style="position:relative"><img alt="" src="${PIXEL}" style="position:absolute;inset:0;width:100%;height:100%"><div style="position:relative;background:#fff;color:#000;padding:8px">Opaque card over a photo</div></div>`),
    expect: { contrast: "pass" } },

  // words CSS generates are text on the page
  { name: "a heading painted by ::before outside the component is context",
    html: stage(`<style>.showcase::before { content: "Showcase heading"; display: block; color: #111 }</style><div class="showcase"><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></div>`),
    context: { owned: true }, expect: { context: "fail:outside-subject" }, value: { context: { text: 1, sample: ["Showcase heading"] } } },
  { name: "a decorative glyph painted by ::after outside the component is not context",
    html: stage(`<style>.crumb::after { content: "\\203A"; color: #aaa }</style><div><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div><span class="crumb"></span></div>`),
    context: { owned: true }, expect: { context: "pass" } },
  // an overlay's own scrim is part of the overlay, not context the story added
  { name: "a portaled scrim next to the dialog is not context",
    html: stage(`<button style="${BUTTON}">Open</button>`),
    layer: `<div style="position:fixed;inset:0"><button class="rcl-dialog__backdrop" aria-label="Close" style="position:absolute;inset:0;width:100%;height:100%;border:0;padding:0;background:rgba(0,0,0,.5)"></button><div role="dialog" data-rcl-owned style="position:fixed;left:200px;top:100px;width:320px;padding:16px;background:#fff;color:#111;border:1px solid #333">Dialog body</div></div>`,
    context: { owned: true, host: "button" }, expect: { context: "pass" } },
  { name: "a stage-sized backdrop sibling of the panel is not context",
    html: `<div data-preview-stage="stage" style="position:relative;height:300px;font-family:'DejaVu Sans',sans-serif"><button class="rcl-sidebar__backdrop" aria-label="Close" style="position:absolute;inset:0;width:100%;height:100%;border:0;padding:0;background:rgba(0,0,0,.4)"></button><nav data-rcl-owned style="position:absolute;left:0;top:0;bottom:0;width:240px;background:#fff;color:#111;padding:8px">Menu</nav></div>`,
    context: { owned: true }, expect: { context: "pass" } },
  { name: "a small painted box beside the dialog still warns",
    html: stage(`<div style="width:40px;height:40px;background:#ccc"></div>`),
    layer: `<div role="dialog" data-rcl-owned style="position:fixed;left:200px;top:100px;width:320px;padding:16px;background:#fff;color:#111;border:1px solid #333">Dialog body</div>`,
    context: { owned: true }, expect: { context: "warn:outside-subject" } },

  // ---- contain -----------------------------------------------------------
  { name: "a child wider than the root spills",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid"><span style="display:inline-block;width:260px;background:#eee">wide child</span></div>`),
    expect: { contain: "fail" } },
  { name: "unbreakable text wider than the root spills",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid;white-space:nowrap">unbreakable text that overflows the root box</div>`),
    expect: { contain: "fail" } },
  { name: "an absolutely positioned popover is allowed outside",
    html: stage(`<div style="width:120px;position:relative;background:#fff;color:#000;border:1px solid">menu<div style="position:absolute;left:100px;top:0;width:200px;background:#eee">popover content</div></div>`),
    expect: { contain: "pass" } },
  { name: "an ellipsised label that clips itself does not spill",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid"><span style="display:block;width:100%;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">A label far longer than its tab</span></div>`),
    expect: { contain: "pass", clip: "pass" } },
  { name: "a hidden-overflow box that cuts text without ellipsis does not spill but is clipped",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid"><span style="display:block;width:100%;overflow:hidden;white-space:nowrap">A label far longer than its tab</span></div>`),
    expect: { contain: "pass", clip: "fail" } },
  { name: "a clipped sample is cut on a word boundary and says so",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid"><span style="display:block;width:100%;overflow:hidden;white-space:nowrap">A label far longer than its tab could ever hold</span></div>`),
    expect: { clip: "fail" }, value: { clip: { sample: "A label far longer than its…" } } },
  { name: "the same label without any clipping spills, and the check names it",
    html: stage(`<div style="width:120px;background:#fff;color:#000;border:1px solid"><span class="tab-label" style="display:block;white-space:nowrap">A label far longer than its tab</span></div>`),
    expect: { contain: "fail" }, value: { contain: { sample: 'span.tab-label "A label far longer…"' } } },
  { name: "the root that sticks out past the viewport is named",
    html: stage(`<div data-testid="patterns.resource-collection" style="width:calc(100% + 40px);background:#fff;color:#000">Collection</div>`),
    env: { width: 1280 }, expect: { contain: "fail" }, value: { contain: { viewportX: 40, sample: '[data-testid="patterns.resource-collection"] "Collection"' } } },
  { name: "a fixed toast wider than the screen is cut off, not exempt for being out of flow",
    html: stage(`<div></div>`),
    layer: `<div role="status" style="position:fixed;right:0;bottom:0;width:1500px;background:#333;color:#fff">Toast wider than the screen</div>`,
    env: { width: 1280 }, expect: { contain: "fail" }, value: { contain: { viewportX: 220 } } },
  { name: "a dialog wider than the screen inside its scrim is cut off, the scrim is not",
    html: stage(`<div></div>`),
    layer: `<div style="position:fixed;inset:0;overflow:auto;background:rgba(0,0,0,.4);display:flex;align-items:center;justify-content:center"><div role="dialog" style="flex:none;width:1500px;background:#fff;color:#111">Dialog wider than the screen</div></div>`,
    env: { width: 1280 }, expect: { contain: "fail" } },
  { name: "a popover running past the right edge is cut off",
    html: stage(`<div style="position:relative;height:40px"><div style="position:absolute;left:1100px;width:400px;background:#eee;color:#111">Popover cut by the edge</div></div>`),
    env: { width: 1280 }, expect: { contain: "fail" }, value: { contain: { viewportX: 220 } } },
  { name: "the scrim alone, covering the screen, is not cut off",
    html: stage(`<div></div>`),
    layer: `<div style="position:fixed;inset:0;background:rgba(0,0,0,.4)"></div><div role="dialog" style="position:fixed;left:100px;top:100px;width:300px;background:#fff;color:#111">Dialog</div>`,
    env: { width: 1280 }, expect: { contain: "pass" } },
  { name: "a closed drawer parked wholly off-screen is not cut off",
    html: stage(`<div></div>`),
    layer: `<aside style="position:fixed;left:-2000px;top:0;width:300px;height:100px;background:#fff;color:#111">Drawer</aside>`,
    env: { width: 1280 }, expect: { contain: "pass" } },
  { name: "wide content inside a scrolling wrapper is not cut off",
    html: stage(`<div style="overflow-x:auto;background:#fff"><div style="width:2000px;background:#ccc;color:#111">Wide table</div></div>`),
    env: { width: 1280 }, expect: { contain: "pass" } },
  { name: "content pushed off the left edge is cut off",
    html: stage(`<div style="margin-left:-100px;width:300px;background:#ccc;color:#111">Starts off-screen</div>`),
    env: { width: 1280 }, expect: { contain: "fail" }, value: { contain: { viewportX: 100 } } },

  // ---- touch -------------------------------------------------------------
  { name: "a small button warns and reports the threshold",
    html: stage(`<button style="height:24px;padding:0 6px;background:#fff;color:#000">tiny</button>`),
    expect: { touch: "warn" }, value: { touch: { small: 1, total: 1, min: 24, threshold: 44 } } },
  { name: "undersized targets are reported as boxes relative to the subject origin",
    html: stage(`<div style="padding-left:20px"><button style="display:block;width:30px;height:24px;padding:0">a</button><button style="display:block;width:50px;height:50px;padding:0">b</button></div>`),
    expect: { touch: "warn" }, value: { touch: { small: 1, total: 2, targets: [[0, 0, 30, 24]] } } },
  { name: "boxes are relative to the clamped paint origin when the subject starts left of the page",
    html: stage(`<div style="margin-left:-30px"><button style="width:40px;height:40px;background:#fff;color:#111">Go</button></div>`),
    expect: { touch: "warn" }, boxes: 1, value: { touch: { small: 1 } }, box: { x: -30, y: 0, width: 40, height: 40 } },
  { name: "near-miss font sizes, neutral greys and spacing are reported",
    html: stage(`<div style="display:grid;gap:16px;background:#fff"><p style="margin:0;color:#777;font-size:16px">First</p><p style="margin:0;color:#808080;font-size:17px">Second</p><div style="display:grid;gap:17px"></div></div>`),
    expect: { "near-miss-values": "fail" }, value: { "near-miss-values": { violations: 3, fontPairs: 1, greyPairs: 1, gapPairs: 1 } } },
  { name: "equal or clearly separated font sizes, greys and spacing pass",
    html: stage(`<div style="display:grid;gap:16px;background:#fff"><p style="margin:0;color:#555;font-size:16px">First</p><p style="margin:0;color:#999;font-size:20px">Second</p><div style="display:grid;gap:24px"></div></div>`),
    expect: { "near-miss-values": "pass" } },
  { name: "a rounded corner touching the viewport edge fails",
    html: stage(`<div style="position:absolute;left:0;top:0;width:120px;height:80px;border-radius:12px;background:#ddd"></div>`),
    expect: { "edge-corners-zero": "fail" }, value: { "edge-corners-zero": { violations: 1, sample: "top-left at viewport edge" } } },
  { name: "corners touching the viewport edge have zero radius",
    html: stage(`<div style="position:absolute;left:0;top:0;width:120px;height:80px;border-top-left-radius:0;border-bottom-left-radius:0;border-top-right-radius:12px;border-bottom-right-radius:12px;background:#ddd"></div>`),
    expect: { "edge-corners-zero": "pass" } },
  { name: "a full-radius surface fails when its text wraps to multiple lines",
    html: stage(`<div style="width:72px;padding:8px;border-radius:9999px;overflow-wrap:anywhere;font:16px/24px sans-serif">Many words wrap on a narrow pill surface</div>`),
    expect: { "single-line-full-radius": "fail" }, value: { "single-line-full-radius": { violations: 1 } } },
  { name: "a one-line capsule may use full radius",
    html: stage(`<div style="box-sizing:border-box;width:160px;height:48px;padding:8px;border-radius:9999px;white-space:nowrap;font:16px/24px sans-serif">Short label</div>`),
    expect: { "single-line-full-radius": "pass" } },
  { name: "focus ring radius adds its gap to the selected corner radius",
    html: stage(`<button aria-selected="true" style="position:relative;border:0;border-radius:8px">Selected<style>button[aria-selected=true]::after{content:"";position:absolute;inset:-4px;border:2px solid #05f;border-radius:8px}</style></button>`),
    expect: { "focus-ring-radius": "fail" }, value: { "focus-ring-radius": { violations: 1, ringPairs: 1, sample: "8px host, 8px ring, 4px gap" } } },
  { name: "focus ring radius follows a selected control corner plus its gap",
    html: stage(`<button aria-selected="true" style="position:relative;border:0;border-radius:8px">Selected<style>button[aria-selected=true]::after{content:"";position:absolute;inset:-4px;border:2px solid #05f;border-radius:12px}</style></button>`),
    expect: { "focus-ring-radius": "pass" }, value: { "focus-ring-radius": { violations: 0, ringPairs: 1 } } },
  { name: "target boxes are capped and the count stays honest",
    html: stage(Array.from({ length: 20 }, () => `<button style="display:block;width:20px;height:20px;padding:0">x</button>`).join("")),
    expect: { touch: "warn" }, value: { touch: { small: 20, total: 20 } }, boxes: 12 },
  { name: "a focusable scroll region is not a tap target",
    html: stage(`<div tabindex="0" style="width:120px;height:60px;overflow:auto;background:#fff;color:#000">Scrollable list of many items that goes on</div>`),
    expect: { touch: "na" } },
  { name: "a checkbox is judged by its label",
    html: stage(`<label style="display:inline-flex;min-height:44px;min-width:44px;align-items:center;background:#fff;color:#000"><input type="checkbox">Accept</label>`),
    expect: { touch: "pass" } },

  // ---- contrast ----------------------------------------------------------
  { name: "pale text fails and reports the thresholds",
    html: stage(`<div style="width:300px;background:#fff;color:#bbb">pale text</div>`),
    expect: { contrast: "fail" }, value: { contrast: { pass: 4.5, warn: 3, sampled: 1, total: 1 } } },
  { name: "text over an image the component paints behind it is unmeasured",
    html: stage(`<div style="position:relative;width:200px;height:80px;background:#fff"><img alt="" src="${PIXEL}" style="position:absolute;inset:0;width:100%;height:100%"><p style="position:relative;margin:0;color:#fff">Caption on a photo</p></div>`),
    expect: { contrast: "unmeasured:background-covered" } },
  { name: "text above an opaque panel is judged against that panel",
    html: stage(`<div style="position:relative;width:200px;height:80px;background:#fff"><img alt="" src="${PIXEL}" style="position:absolute;inset:0;width:100%;height:100%"><p style="position:relative;margin:0;padding:8px;background:#fff;color:#111">Caption on a panel</p></div>`),
    expect: { contrast: "pass" } },
  { name: "disabled controls are exempt from contrast",
    html: stage(`<button disabled style="${BUTTON};color:#ccc">off</button>`),
    expect: { contrast: "na", touch: "pass" } },
  { name: "the label wrapped around a disabled control is exempt, and counted",
    html: stage(`<p style="margin:0;background:#fff;color:#111">Settings</p><label style="display:block;background:#f8fafc;color:#8d9aab"><input type="checkbox" disabled> Use this only on a private device</label>`),
    expect: { contrast: "pass" }, value: { contrast: { exemptDisabled: 1 } } },
  { name: "a label pointing at a disabled control with for= is exempt",
    html: stage(`<input id="off" type="checkbox" disabled><label for="off" style="display:block;background:#f8fafc;color:#8d9aab">Receipts by post</label>`),
    expect: { contrast: "na:no-text" }, value: { contrast: { exemptDisabled: 1 } } },
  { name: "text named by a disabled control's aria-labelledby is exempt",
    html: stage(`<div role="checkbox" aria-disabled="true" aria-labelledby="name" tabindex="-1" style="width:20px;height:20px;background:#fff"></div><span id="name" style="display:block;background:#f8fafc;color:#8d9aab">Share usage</span>`),
    expect: { contrast: "na:no-text" }, value: { contrast: { exemptDisabled: 1 } } },
  { name: "help text named by aria-describedby is not part of the control and is judged",
    html: stage(`<div role="checkbox" aria-disabled="true" aria-describedby="hint" tabindex="-1" style="width:20px;height:20px;background:#fff"></div><span id="hint" style="display:block;background:#f8fafc;color:#8d9aab">Only an admin can change this</span>`),
    expect: { contrast: "fail" } },
  { name: "the control inside a disabled fieldset and its label are exempt, plain text is not",
    html: stage(`<fieldset disabled style="border:0;padding:0;background:#f8fafc"><legend style="color:#8d9aab">Notifications</legend><p style="margin:0;color:#8d9aab">Muted while billing is paused</p><label style="display:block;color:#8d9aab"><input type="checkbox"> Email me</label><button style="${BUTTON};color:#8d9aab">Save</button></fieldset>`),
    expect: { contrast: "fail" }, value: { contrast: { exemptDisabled: 2 } } },
  { name: "a disabled fieldset with only controls and labels reads as nothing to judge",
    html: stage(`<fieldset disabled style="border:0;padding:0;background:#f8fafc"><label style="display:block;color:#8d9aab"><input type="checkbox"> Email me</label><button style="${BUTTON};color:#8d9aab">Save</button></fieldset>`),
    expect: { contrast: "na:no-text" }, value: { contrast: { exemptDisabled: 2 } } },
  { name: "an aria-disabled container exempts the controls inside it, not its plain text",
    html: stage(`<div aria-disabled="true" style="background:#f8fafc"><p style="margin:0;color:#8d9aab">Section copy</p><button style="${BUTTON};color:#8d9aab">Action</button></div>`),
    expect: { contrast: "fail" }, value: { contrast: { exemptDisabled: 1 } } },
  { name: "a faint label on an enabled control is still judged",
    html: stage(`<label style="display:block;background:#f8fafc;color:#8d9aab"><input type="checkbox"> Use this only on a private device</label>`),
    expect: { contrast: "fail" } },
  { name: "a disabled control's label does not exempt its neighbours",
    html: stage(`<label style="display:block;background:#f8fafc;color:#8d9aab"><input type="checkbox" disabled> Off</label><p style="margin:0;background:#f8fafc;color:#8d9aab">Unrelated faint copy</p>`),
    expect: { contrast: "fail" }, value: { contrast: { exemptDisabled: 1 } } },
  { name: "generated words are judged for contrast",
    html: stage(`<style>.tag::after { content: "New"; color: #aab }</style><div class="tag" style="background:#fff;color:#111;padding:8px">Release </div>`),
    expect: { contrast: "fail" }, value: { contrast: { label: "New" } } },
  { name: "a generated decorative glyph is not text and is not judged",
    html: stage(`<style>.tag::after { content: "\\203A"; color: #eee }</style><div class="tag" style="background:#fff;color:#111;padding:8px">Release </div>`),
    expect: { contrast: "pass" } },
  { name: "oklch colours are converted by the browser",
    html: stage(`<div style="background:oklch(0.98 0 0);color:oklch(0.2 0 0)">oklch pair</div>`),
    expect: { contrast: "pass" } },
  { name: "a long fixture is sampled evenly and says so",
    html: stage(Array.from({ length: 100 }, (_, index) => `<p style="margin:0;background:#fff;color:${index === 90 ? "#ccc" : "#111"}">Row ${index}</p>`).join("")),
    expect: { contrast: "fail" }, value: { contrast: { sampled: 80, total: 100 } } },

  // ---- form controls draw text no text node holds -------------------------
  { name: "an input's value is text: it is judged, never na:no-text",
    html: stage(`<input value="Visible value" style="width:200px;background:#fff;color:#000">`),
    expect: { contrast: "pass", clip: "pass" } },
  { name: "a faint input value fails contrast",
    html: stage(`<input value="Faint value" style="width:200px;background:#fff;color:#bbb">`),
    expect: { contrast: "fail" } },
  { name: "a textarea's value is judged",
    html: stage(`<textarea style="width:200px;background:#fff;color:#bbb">Faint notes</textarea>`),
    expect: { contrast: "fail" } },
  { name: "the selected option of a select is judged",
    html: stage(`<select style="width:200px;background:#fff;color:#bbb"><option>Faint choice</option></select>`),
    expect: { contrast: "fail" } },
  { name: "a button input's caption is judged",
    html: stage(`<input type="submit" value="Send" style="min-height:44px;min-width:80px;background:#fff;color:#bbb;border:1px solid #333">`),
    expect: { contrast: "fail" } },
  { name: "a placeholder is judged in its own colour",
    html: stage(`<style>.faint::placeholder{color:#c8c8c8;opacity:1}</style><input class="faint" placeholder="Search here" style="width:200px;background:#fff;color:#000">`),
    expect: { contrast: "fail" } },
  { name: "a legible placeholder passes",
    html: stage(`<style>.legible::placeholder{color:#444;opacity:1}</style><input class="legible" placeholder="Search here" style="width:200px;background:#fff;color:#000">`),
    expect: { contrast: "pass" } },
  { name: "a password is measured as the bullets it draws",
    html: stage(`<input type="password" value="secret" style="width:200px;background:#fff;color:#bbb">`),
    expect: { contrast: "fail" }, value: { contrast: { sampled: 1 } } },
  { name: "a long value in a narrow field scrolls: it is not a clip",
    html: stage(`<input value="https://example.test/a/very/long/path/that/does/not/fit/in/the/field" style="width:120px;background:#fff;color:#000">`),
    expect: { clip: "pass", contain: "pass", contrast: "pass" } },
  { name: "an empty field with no placeholder has no text",
    html: stage(`<input style="width:200px;background:#fff;color:#000">`),
    expect: { contrast: "na:no-text", clip: "na:no-text" } },
  { name: "a checkbox draws no text of its own",
    html: stage(`<input type="checkbox" checked>`),
    expect: { contrast: "na:no-text" } },
  { name: "a disabled input's value stays exempt, and counted",
    html: stage(`<input disabled value="Not editable" style="width:200px;background:#f8fafc;color:#8d9aab">`),
    expect: { contrast: "na:no-text" }, value: { contrast: { exemptDisabled: 1 } } },

  // ---- words: ordinary text stays whole ------------------------------------
  { name: "text that wraps between its words keeps every word whole",
    html: stage(`<p style="width:120px;margin:0;color:#000">Hello wide world of words</p>`),
    expect: { words: "pass" }, value: { words: { words: 5, overlong: 0 } } },
  { name: "a label squeezed by a flex row that lets its word break is split",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Esc</span></div>`),
    expect: { words: "fail:split-word" }, value: { words: { split: 1, sample: "Esc" } } },
  { name: "the same flex item that keeps its word whole passes",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:break-word;color:#000">Esc</span></div>`),
    expect: { words: "pass" } },
  { name: "a split word is named even when a wrapper sits between the item and its text",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere"><b style="font-weight:400">Tab</b></span></div>`),
    expect: { words: "fail:split-word" }, value: { words: { sample: "Tab" } } },
  { name: "a word wider than the room its text has is broken by necessity, not by defect",
    html: stage(`<div style="width:90px;overflow-wrap:anywhere;color:#000">https://example.test/a/very/long/path/to/a/report</div>`),
    expect: { words: "pass" } },
  { name: "a hyphenated word may break at its hyphen",
    html: stage(`<div style="width:56px;color:#000;margin:0">well-known</div>`),
    expect: { words: "pass" } },
  { name: "text written without spaces may break anywhere",
    html: stage(`<div style="width:30px;color:#000;overflow-wrap:anywhere" lang="ja">\u65e5\u672c\u8a9e\u306e\u30c6\u30ad\u30b9\u30c8</div>`),
    expect: { words: "pass" } },
  { name: "text the page hyphenates is read as whole",
    html: stage(`<div lang="en" style="width:40px;hyphens:auto;color:#000;overflow-wrap:break-word">internationalization</div>`),
    expect: { words: "pass" } },
  { name: "a single letter is not a word",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 1px;overflow-wrap:anywhere">X</span></div>`),
    expect: { words: "na:no-text" } },
  { name: "no text, no words",
    html: stage(`<div style="width:40px;height:40px;background:#ccc"></div>`),
    expect: { words: "na:no-text" } },
  // Adversarial: what a person sees decides. Each hidden form is paired with the
  // visible one that fails (above and below).
  { name: "text at font-size 0 is not seen, so it is not a word",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;font-size:0">Esc</span><span style="color:#000">shown</span></div>`),
    expect: { words: "pass" }, value: { words: { words: 1 } } },
  { name: "visually hidden text that would split is not seen",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;${VISUALLY_HIDDEN}">Escape</span><span style="color:#000">shown</span></div>`),
    expect: { words: "pass" }, value: { words: { words: 1 } } },
  { name: "the same text, visible, splits (the hidden cases above are not a blanket pass)",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Escape</span><span style="color:#000">shown</span></div>`),
    expect: { words: "fail:split-word" } },
  { name: "opacity 0.5 text is seen, so it splits",
    html: stage(`<div style="display:flex;width:300px;opacity:0.5"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Esc</span></div>`),
    expect: { words: "fail:split-word" } },
  { name: "a display:none duplicate is not seen",
    html: stage(`<div style="display:flex;width:300px"><span style="display:none;flex:0 1 8px;overflow-wrap:anywhere">Esc</span><span style="flex:0 1 8px;overflow-wrap:break-word;color:#000">Esc</span></div>`),
    expect: { words: "pass" }, value: { words: { words: 1 } } },
  { name: "transparent text that would split is not seen",
    html: stage(`<div style="display:flex;width:300px;opacity:0"><span style="flex:0 1 8px;overflow-wrap:anywhere">Esc</span></div><p style="margin:0;color:#000">shown</p>`),
    expect: { words: "pass" }, value: { words: { words: 1 } } },
  { name: "text a story generates with ::before is not read (a known blind spot, never a false fail)",
    html: stage(`<style>.generated::before{content:"Esc"}</style><div class="generated" style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere"></span></div>`),
    expect: { words: "na:no-text" } },
  { name: "SVG text never wraps, so its words are whole",
    html: stage(`<svg width="40" height="20" role="img" aria-label="Escape"><text x="0" y="14" fill="#000">Escape</text></svg>`),
    expect: { words: "pass" }, value: { words: { words: 1 } } },
  { name: "a split word is still a split word when an ancestor clips it",
    html: stage(`<div style="display:flex;width:300px;overflow:hidden"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Esc</span></div>`),
    expect: { words: "fail:split-word" } },
  { name: "an ellipsised label is truncated, not split",
    html: stage(`<div style="width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;color:#000">Quarterly adoption</div>`),
    expect: { words: "pass" }, value: { words: { words: 2 } } },
  { name: "right-to-left words laid out whole pass, with an embedded number and Latin word",
    html: stage(`<div dir="rtl" style="width:200px;color:#000">\u05e9\u05dc\u05d5\u05dd \u05e2\u05d5\u05dc\u05dd abc 123</div>`),
    expect: { words: "pass" }, value: { words: { words: 4 } } },
  { name: "a right-to-left word squeezed until it breaks is split",
    html: stage(`<div dir="rtl" style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">\u05e9\u05dc\u05d5\u05dd</span></div>`),
    expect: { words: "fail:split-word" } },
  { name: "a word styled in parts is one word: Es<b>c</b> splits",
    html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Es<b style="font-weight:400">c</b></span></div>`),
    expect: { words: "fail:split-word" }, value: { words: { sample: "Esc" } } },
  { name: "words either side of a line break are two words, not one",
    html: stage(`<div style="width:200px;color:#000">foo<br>bar</div>`),
    expect: { words: "pass" }, value: { words: { words: 2 } } },
  { name: "Pressable 1.0.7 in a tight flex row splits Esc",
    html: stage(`${PRESSABLE_STYLE}<div style="display:flex;width:60px;gap:0"><button data-rcl-control data-rcl-pressable style="flex:1 1 auto;padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit"><span data-rcl-pressable-content><span data-rcl-pressable-label>Esc</span></span></button><button data-rcl-control data-rcl-pressable style="flex:1 1 auto;padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit"><span data-rcl-pressable-content><span data-rcl-pressable-label>Tab</span></span></button></div>`),
    expect: { words: "fail:split-word" } },
  { name: "the same row with overflow-wrap: break-word keeps both words whole",
    html: stage(`${PRESSABLE_STYLE.replace("anywhere", "break-word")}<div style="display:flex;width:60px;gap:0"><button data-rcl-control data-rcl-pressable style="flex:1 1 auto;padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit"><span data-rcl-pressable-content><span data-rcl-pressable-label>Esc</span></span></button><button data-rcl-control data-rcl-pressable style="flex:1 1 auto;padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit"><span data-rcl-pressable-content><span data-rcl-pressable-label>Tab</span></span></button></div>`),
    expect: { words: "pass" } },

  // ---- harness chrome ----------------------------------------------------
  { name: "the frame composition's data-source panel is not the subject",
    html: `<div data-preview-stage="stage" style="font-family:'DejaVu Sans',sans-serif"><section class="rcl-preview-fixture"><span class="rcl-preview-fixture__heading" style="color:#ddd">Live data surface</span><strong style="color:#ddd;white-space:nowrap">A fixture asset name wider than the panel</strong></section><div style="background:#fff;color:#111;width:200px">Component</div></div>`,
    expect: { contrast: "pass", clip: "pass", contain: "pass" }, subject: { width: 200 } },
  { name: "an empty stage renders nothing",
    html: stage(`<div></div>`),
    expect: { render: "fail:empty", size: "fail" } },
  { name: "an empty stage is fine for a story that declares it",
    html: stage(`<div></div>`), story: { rendersNothing: true },
    expect: { render: "na:renders-nothing", size: "na", contain: "na" } },

  // ---- portaled overlays -------------------------------------------------
  { name: "a portaled dialog is part of the subject",
    html: stage(`<button style="${BUTTON}">Open</button>`),
    layer: `<div role="dialog" style="position:fixed;left:200px;top:100px;width:320px;padding:16px;background:#fff;color:#111;border:1px solid #333">Dialog body text<button style="${BUTTON}">Confirm</button></div>`,
    expect: { render: "pass", touch: "pass", contrast: "pass", clip: "pass", contain: "pass" }, subject: { width: 554 } },
  { name: "a dialog's backdrop scrim is not the subject box",
    html: stage(`<button style="${BUTTON}">Open</button>`),
    layer: `<div style="position:fixed;inset:0"><button aria-label="Close" style="position:absolute;inset:0;width:100%;height:100%;border:0;padding:0;background:rgba(0,0,0,.5)"></button><div role="dialog" style="position:fixed;left:200px;top:100px;width:320px;padding:16px;background:#fff;color:#111;border:1px solid #333">Dialog body text</div></div>`,
    expect: { render: "pass", contrast: "pass" }, subject: { width: 554 } },
  { name: "a scrim alone still gives the subject a size",
    html: stage(`<div></div>`),
    layer: `<div style="position:fixed;inset:0;background:rgba(0,0,0,.5)"></div>`,
    expect: { render: "pass", size: "pass" }, subject: { width: 1280, height: 900 } },
  { name: "portaled text is checked for contrast and clipping",
    html: stage(`<button style="${BUTTON}">Open</button>`),
    layer: `<div role="tooltip" style="position:fixed;left:20px;top:80px;width:60px;overflow:hidden;white-space:nowrap;background:#fff;color:#ccc">A tooltip that is cut off</div>`,
    expect: { contrast: "fail", clip: "fail" } },
  { name: "an empty portal host adds nothing",
    html: stage(`<button style="${BUTTON}">Open</button>`), layer: "",
    expect: { render: "pass", touch: "pass" } },

  // ---- environment axes ---------------------------------------------------
  { name: "a label that fits its box at the default text size passes and says so",
    html: stage(`<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:1rem">Adoption health</div>`),
    expect: { clip: "pass" },
    environment: { theme: "system", dir: "ltr", motion: "normal", textScale: 1 } },
  { name: "the same label is cut off once text is enlarged to 150 percent or more",
    html: stage(`<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:1rem">Adoption health</div>`),
    env: { textScale: 2 }, expect: { clip: "fail" },
    environment: { theme: "system", dir: "ltr", motion: "normal", textScale: 2 } },
  { name: "text set from a px design token grows with the scale too",
    html: stage(`<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:var(--text-body-size)">Adoption health</div>`),
    env: { textScale: 1.5 }, expect: { clip: "fail" } },
  { name: "the token scale is undone when the scale returns to one",
    html: stage(`<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:var(--text-body-size)">Adoption health</div>`),
    env: { textScale: 1 }, expect: { clip: "pass" } },
  { name: "text with a fixed px size does not grow, as in a browser text-size setting",
    html: stage(`<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:14px">Adoption health</div>`),
    env: { textScale: 2 }, expect: { clip: "pass" } },
  { name: "direction and motion are stamped beside the scale",
    html: stage(`<div style="background:#fff;color:#000">Label</div>`),
    env: { dir: "rtl", motion: "reduce", textScale: 1.5 }, expect: { clip: "pass" },
    environment: { theme: "system", dir: "rtl", motion: "reduce", textScale: 1.5 } },
  { name: "two elements cannot share a view transition name",
    html: stage(`<div style="view-transition-name:hero">One</div><div style="view-transition-name:hero">Two</div>`),
    expect: { "unique-view-transition-name": "fail" }, value: { "unique-view-transition-name": { violations: 1, sample: "hero" } } },
  { name: "distinct view transition names pass",
    html: stage(`<div style="view-transition-name:hero">One</div><div style="view-transition-name:panel">Two</div>`),
    expect: { "unique-view-transition-name": "pass" } },
  { name: "gradient text uses the worst stop contrast",
    html: stage(`<div style="background:linear-gradient(#fff,#000);color:#fff;padding:8px">Summary</div>`),
    expect: { "gradient-worst-stop": "fail" }, value: { "gradient-worst-stop": { violations: 1, minimumRatio: 1, sample: "Summary" } } },
  { name: "gradient text passes when every stop keeps enough contrast",
    html: stage(`<div style="background:linear-gradient(#fff,#ddd);color:#000;padding:8px">Summary</div>`),
    expect: { "gradient-worst-stop": "pass" } },
];

const calibrationObservations = {};
cases.push(
  { name: "calibration render broken", html: stage(`<div style="opacity:0;width:1px;height:1px;background:#111"></div>`), expect: { render: "fail" }, calibration: { rule: "render", side: "broken" } },
  { name: "calibration render clean", html: stage(`<div style="width:1px;height:1px;background:#111"></div>`), expect: { render: "pass" }, calibration: { rule: "render", side: "clean" } },
  { name: "calibration size broken", html: stage(`<div style="width:0;height:0;background:#111"></div>`), expect: { size: "fail" }, calibration: { rule: "size", side: "broken" } },
  { name: "calibration size clean", html: stage(`<div style="width:1px;height:1px;background:#111"></div>`), expect: { size: "pass" }, calibration: { rule: "size", side: "clean" } },
  { name: "calibration touch broken", html: stage(`<button style="box-sizing:border-box;width:43px;height:43px;padding:0;border:0;background:#111"></button>`), expect: { touch: "warn" }, calibration: { rule: "touch", side: "broken" } },
  { name: "calibration touch clean", html: stage(`<button style="box-sizing:border-box;width:44px;height:44px;padding:0;border:0;background:#111"></button>`), expect: { touch: "pass" }, calibration: { rule: "touch", side: "clean" } },
  { name: "calibration contrast broken", html: stage(`<span style="background:#fff;color:#959595">Sample</span>`), expect: { contrast: "fail" }, calibration: { rule: "contrast", side: "broken" } },
  { name: "calibration contrast clean", html: stage(`<span style="background:#fff;color:#767676">Sample</span>`), expect: { contrast: "pass" }, calibration: { rule: "contrast", side: "clean" } },
  { name: "calibration clip broken", html: stage(`<div style="width:20px;overflow:hidden;white-space:nowrap;background:#fff;color:#000">A very long label</div>`), expect: { clip: "fail" }, calibration: { rule: "clip", side: "broken" } },
  { name: "calibration clip clean", html: stage(`<div style="width:200px;background:#fff;color:#000">A short label</div>`), expect: { clip: "pass" }, calibration: { rule: "clip", side: "clean" } },
  { name: "calibration contain broken", html: stage(`<div style="width:40px;background:#fff"><span style="display:block;width:42px;height:4px;background:#111"></span></div>`), expect: { contain: "fail" }, calibration: { rule: "contain", side: "broken" } },
  { name: "calibration contain clean", html: stage(`<div style="width:40px;background:#fff"><span style="display:block;width:40px;height:4px;background:#111"></span></div>`), expect: { contain: "pass" }, calibration: { rule: "contain", side: "clean" } },
  { name: "calibration words broken", html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Esc</span></div>`), expect: { words: "fail:split-word" }, calibration: { rule: "words", side: "broken" } },
  { name: "calibration words clean", html: stage(`<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:break-word;color:#000">Esc</span></div>`), expect: { words: "pass" }, calibration: { rule: "words", side: "clean" } },
  { name: "calibration context broken", html: stage(`<section><h2 style="margin:0">Added heading</h2><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></section>`), context: { owned: true }, expect: { context: "fail:outside-subject" }, calibration: { rule: "context", side: "broken" } },
  { name: "calibration context clean", html: stage(`<div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div>`), context: { owned: true }, expect: { context: "pass" }, calibration: { rule: "context", side: "clean" } },
  { name: "calibration mono label broken on marketing surface", kit: "vrooli-conversion-landing", html: stage(`<label style="font-family:monospace">Account</label>`), expect: { "mono-label-costume": "fail" }, value: { "mono-label-costume": { surfaceProfile: "marketing", violations: 1, sample: "Account" } }, calibration: { rule: "mono-label-costume", side: "broken" } },
  { name: "calibration mono label clean on operational surface", kit: "vrooli-default", html: stage(`<label style="font-family:monospace">Account</label>`), expect: { "mono-label-costume": "pass" }, value: { "mono-label-costume": { surfaceProfile: "operational", violations: 1, sample: "Account" } }, calibration: { rule: "mono-label-costume", side: "clean" } },
);

function verdictOf(check) {
  return check.verdict + (check.reason ? `:${check.reason}` : "");
}

const matches = (expected, check) => (expected.includes(":") ? verdictOf(check) === expected : check.verdict === expected);

function mismatches(entry, checks, subject, environment) {
  const failures = [];
  for (const [id, expected] of Object.entries(entry.expect)) {
    const check = checks.find((candidate) => candidate.id === id);
    if (!check) failures.push(`${id}: missing`);
    else if (!matches(expected, check)) failures.push(`${id}: expected ${expected}, got ${verdictOf(check)} ${JSON.stringify(check.value || {})}`);
  }
  for (const [id, wanted] of Object.entries(entry.value || {})) {
    const value = (checks.find((candidate) => candidate.id === id) || {}).value || {};
    for (const [key, expected] of Object.entries(wanted)) {
      if (JSON.stringify(value[key]) !== JSON.stringify(expected)) failures.push(`${id}.${key}: expected ${expected}, got ${value[key]}`);
    }
  }
  for (const [key, expected] of Object.entries(entry.environment || {})) {
    if (environment[key] !== expected) failures.push(`environment.${key}: expected ${expected}, got ${environment[key]}`);
  }
  if (entry.box) {
    const target = (((checks.find((candidate) => candidate.id === "touch") || {}).value || {}).targets || [])[0] || [];
    const first = Array.isArray(target) ? { x: target[0], y: target[1], width: target[2], height: target[3] } : target;
    for (const [key, expected] of Object.entries(entry.box)) {
      if (first[key] !== expected) failures.push(`touch.targets[0].${key}: expected ${expected}, got ${first[key]}`);
    }
  }
  if (entry.boxes !== undefined) {
    const count = (((checks.find((candidate) => candidate.id === "touch") || {}).value || {}).targets || []).length;
    if (count !== entry.boxes) failures.push(`touch.targets: expected ${entry.boxes} boxes, got ${count}`);
  }
  for (const [key, expected] of Object.entries(entry.subject || {})) {
    if (subject[key] !== expected) failures.push(`subject.${key}: expected ${expected}, got ${subject[key]}`);
  }
  return failures;
}

for (const entry of cases) {
  root.innerHTML = entry.html;
  doc.documentElement.dataset.rclKit = entry.kit || "vrooli-default";
  if (entry.setup) entry.setup(doc);
  let layer = null;
  if (entry.layer !== undefined) {
    layer = doc.createElement("div");
    layer.id = "rcl-layer-root";
    layer.innerHTML = entry.layer;
    doc.body.appendChild(layer);
  }
  // Layout is synchronous; fonts and images are not.
  await doc.fonts.ready;
  await new Promise((resolve) => setTimeout(resolve, 20));
  applyEnvironment(doc, entry.env || {});
  const facts = measureStage(root.firstElementChild, doc, layer, entry.context || null);
  const checked = buildFixtureChecks(facts, entry.story || {}, readEnvironment(doc));
  const pageReport = buildPageChecks(facts);
  const checks = [...checked.checks, ...pageReport.checks];
  const checkedJSON = JSON.stringify(checked);
  const pageJSON = JSON.stringify(pageReport);
  const payload = Math.max(checkedJSON.length, pageJSON.length);
  if (entry.calibration) {
    const { rule, side } = entry.calibration;
    const actual = checks.find((check) => check.id === rule)?.verdict || "missing";
    (calibrationObservations[rule] ||= {})[side] = actual;
  }
  results.push({ name: entry.name, schema: checked.schema, reading: checked.reading, failures: mismatches(entry, checks, checked.subject, checked.environment || {}), payload });
  // Every case starts from the default conditions.
  applyEnvironment(doc, { dir: "ltr", motion: "normal", textScale: 1 });
  doc.documentElement.removeAttribute("data-rcl-viewport-width");
  doc.documentElement.dataset.rclKit = "vrooli-default";
  if (layer) layer.remove();
  delete doc.defaultView.__rclOwnedProps;
}

const boundaryCase = async (id, change, html, expected, context = null) => {
  const rule = FIXTURE_CHECK_RULES.find((candidate) => candidate.id === id);
  const original = rule.threshold;
  rule.threshold = structuredClone(original);
  change(rule.threshold);
  root.innerHTML = stage(html);
  await new Promise((resolve) => setTimeout(resolve, 10));
  const facts = measureStage(root.firstElementChild, doc, null, context);
  const check = buildFixtureChecks(facts, {}, readEnvironment(doc)).checks.find((candidate) => candidate.id === id);
  const failure = check?.verdict === expected ? [] : [`expected ${expected}, got ${check?.verdict || "missing"}`];
  rule.threshold = original;
  root.innerHTML = "";
  results.push({ name: `registry boundary: ${id}`, failures: failure, payload: 0 });
};
await boundaryCase("render", (threshold) => { threshold.minimumPaintedNodes = 2; }, `<div style="width:1px;height:1px;background:#111"></div>`, "fail");
await boundaryCase("size", (threshold) => { threshold.minimumPixels = 2; }, `<div style="width:1px;height:1px;background:#111"></div>`, "fail");
await boundaryCase("touch", (threshold) => { threshold.profileMinimumPixels.apple = 45; }, `<button style="box-sizing:border-box;width:44px;height:44px;padding:0;border:0;background:#111"></button>`, "warn");
await boundaryCase("contrast", (threshold) => { threshold.passRatio = 5; }, `<span style="background:#fff;color:#767676">Sample</span>`, "warn");
await boundaryCase("clip", (threshold) => { threshold.slackPixels = 1000; }, `<div style="width:20px;overflow:hidden;white-space:nowrap;background:#fff;color:#000">A very long label</div>`, "pass");
await boundaryCase("contain", (threshold) => { threshold.slackPixels = 150; }, `<div style="width:40px;background:#fff"><span style="display:block;width:42px;height:4px;background:#111"></span></div>`, "pass");
await boundaryCase("words", (threshold) => { threshold.maximumSplitWords = 1; }, `<div style="display:flex;width:300px"><span style="flex:0 1 8px;overflow-wrap:anywhere;color:#000">Esc</span></div>`, "pass");
await boundaryCase("context", (threshold) => { threshold.maximumOutsideTextElements = 1; }, `<section><h2 style="margin:0">Added heading</h2><div data-rcl-owned style="background:#fff;color:#000;padding:8px">Card</div></section>`, "pass", { owned: true });

// ---- domHash: stories that draw the same DOM share a fingerprint, others do not
const fingerprintOf = async (html) => {
  root.innerHTML = stage(html);
  await new Promise((resolve) => setTimeout(resolve, 20));
  const render = buildFixtureChecks(measureStage(root.firstElementChild, doc, null, null), {}, readEnvironment(doc)).checks.find((check) => check.id === "render");
  return render.value;
};
const same = (name, equal, a, b) => ({ name, equal, a, b });
const hashCases = [
  same("identical DOM hashes equal", true, `<p style="margin:0;color:#000">Hello</p>`, `<p style="margin:0;color:#000">Hello</p>`),
  same("whitespace between words does not matter", true, `<p style="margin:0">Hello   there</p>`, `<p style="margin:0">Hello there</p>`),
  same("generated ids are renumbered (a label still points at its input)", true,
    `<label for=":r1:" style="display:block">Name</label><input id=":r1:" aria-describedby=":r2:"><span id=":r2:">Help</span>`,
    `<label for=":r9:" style="display:block">Name</label><input id=":r9:" aria-describedby=":r4:"><span id=":r4:">Help</span>`),
  same("a different reference is a different DOM", false,
    `<label for="a" style="display:block">Name</label><input id="a"><input id="b">`,
    `<label for="b" style="display:block">Name</label><input id="a"><input id="b">`),
  same("different text", false, `<p style="margin:0">Hello</p>`, `<p style="margin:0">Goodbye</p>`),
  same("different attributes", false, `<button style="${BUTTON}" disabled>Go</button>`, `<button style="${BUTTON}">Go</button>`),
  same("the owned mark does not count", true, `<p data-rcl-owned style="margin:0">Hello</p>`, `<p style="margin:0">Hello</p>`),
  same("a field's live value does count", false, `<input value="a">`, `<input value="b">`),
];
for (const { name, equal, a, b } of hashCases) {
  const first = await fingerprintOf(a);
  const second = await fingerprintOf(b);
  const failures = [];
  if (!/^[0-9a-f]{16}$/.test(first.domHash)) failures.push(`domHash ${first.domHash} is not 16 hex characters`);
  else if ((first.domHash === second.domHash) !== equal) failures.push(`expected ${equal ? "equal" : "different"} fingerprints, got ${first.domHash} and ${second.domHash}`);
  results.push({ name: `domHash: ${name}`, failures, payload: 0 });
}
// The drawn hash: what is painted, whatever the DOM carries that no one sees.
const drawnCases = [
  same("attributes nothing paints do not change what is drawn", true,
    `<p data-tone="info" class="no-rule" aria-busy="true" style="margin:0;color:#000">Hello</p>`,
    `<p style="margin:0;color:#000">Hello</p>`),
  same("a visually hidden live region is not drawn", true,
    `<p style="margin:0;color:#000">Hello</p><span aria-live="polite" style="${VISUALLY_HIDDEN}">Retrying</span>`,
    `<p style="margin:0;color:#000">Hello</p>`),
  same("generated ids do not change what is drawn", true,
    `<label for=":r1:" style="display:block">Name</label><input id=":r1:">`,
    `<label for=":r9:" style="display:block">Name</label><input id=":r9:">`),
  same("a different word is a different drawing", false, `<p style="margin:0">Hello</p>`, `<p style="margin:0">Goodbye</p>`),
  same("a different colour is a different drawing", false, `<p style="margin:0;color:#000">Hello</p>`, `<p style="margin:0;color:#c00">Hello</p>`),
  same("a different size is a different drawing", false, `<div style="width:100px;height:20px;background:#ccc"></div>`, `<div style="width:120px;height:20px;background:#ccc"></div>`),
  same("a different background is a different drawing", false, `<div style="width:100px;height:20px;background:#ccc"></div>`, `<div style="width:100px;height:20px;background:#ddd"></div>`),
  same("a different font weight is a different drawing", false, `<p style="margin:0">Hello</p>`, `<p style="margin:0;font-weight:700">Hello</p>`),
  same("a disabled control that looks the same draws the same", true,
    `<button style="${BUTTON}" disabled>Go</button>`, `<button style="${BUTTON}">Go</button>`),
  same("a different field value is a different drawing", false, `<input value="a" style="width:80px">`, `<input value="b" style="width:80px">`),
  same("a different placeholder is a different drawing", false, `<input placeholder="a" style="width:80px">`, `<input placeholder="b" style="width:80px">`),
  // SVG: what is drawn is the geometry and paint, not the markup.
  same("icons with different path data are different drawings", false,
    `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z" fill="#000"/></svg>`,
    `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M12 2l10 20H2z" fill="#000"/></svg>`),
  same("attributes an icon's pixels do not depend on do not change it", true,
    `<svg width="24" height="24" viewBox="0 0 24 24" class="icon icon-close" data-icon="close" aria-hidden="true" focusable="false"><title>Close</title><path d="M4 4l16 16" stroke="#000"/></svg>`,
    `<svg width="24" height="24" viewBox="0 0 24 24" class="x" data-icon="cross" role="img"><title>Dismiss</title><path d="M4 4l16 16" stroke="#000"/></svg>`),
  same("a different view box is a different drawing", false,
    `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></svg>`,
    `<svg width="24" height="24" viewBox="0 0 48 48"><path d="M4 4h16v16H4z"/></svg>`),
  same("a transform on a group is part of the drawing", false,
    `<svg width="24" height="24" viewBox="0 0 24 24"><g transform="rotate(0 12 12)"><path d="M4 4h16v8H4z"/></g></svg>`,
    `<svg width="24" height="24" viewBox="0 0 24 24"><g transform="rotate(90 12 12)"><path d="M4 4h16v8H4z"/></g></svg>`),
  same("the same shapes under a different transform nesting differ", false,
    `<svg width="24" height="24" viewBox="0 0 24 24"><g transform="translate(2 0)"><g transform="scale(2)"><path d="M1 1h4v4H1z"/></g></g></svg>`,
    `<svg width="24" height="24" viewBox="0 0 24 24"><g transform="scale(2)"><g transform="translate(2 0)"><path d="M1 1h4v4H1z"/></g></g></svg>`),
  same("a different paint is a different drawing", false,
    `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z" fill="#c00"/></svg>`,
    `<svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z" fill="#00c"/></svg>`),
  same("currentColor resolves to the text colour that paints it", false,
    `<span style="color:#c00"><svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z" fill="currentColor"/></svg></span>`,
    `<span style="color:#00c"><svg width="24" height="24" viewBox="0 0 24 24"><path d="M4 4h16v16H4z" fill="currentColor"/></svg></span>`),
  same("a <use> is followed to the symbol it draws", false,
    `<svg width="0" height="0"><symbol id="a" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></symbol><symbol id="b" viewBox="0 0 24 24"><path d="M12 2l10 20H2z"/></symbol></svg><svg width="24" height="24"><use href="#a"/></svg>`,
    `<svg width="0" height="0"><symbol id="a" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></symbol><symbol id="b" viewBox="0 0 24 24"><path d="M12 2l10 20H2z"/></symbol></svg><svg width="24" height="24"><use href="#b"/></svg>`),
  same("the same <use> under generated ids is the same drawing", true,
    `<svg width="0" height="0"><symbol id=":r1:" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></symbol></svg><svg width="24" height="24"><use href="#:r1:"/></svg>`,
    `<svg width="0" height="0"><symbol id=":r9:" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></symbol></svg><svg width="24" height="24"><use href="#:r9:"/></svg>`),
  same("a different image is a different drawing", false,
    `<img alt="" width="20" height="20" src="${PIXEL}">`,
    `<img alt="" width="20" height="20" src="data:image/gif;base64,R0lGODlhAQABAIAAAP8AAAAAACwAAAAAAQABAAACAkQBADs=">`),
  same("a different selected option is a different drawing", false,
    `<select><option>One</option><option selected>Two</option></select>`, `<select><option selected>One</option><option>Two</option></select>`),
];
for (const { name, equal, a, b } of drawnCases) {
  const first = await fingerprintOf(a);
  const second = await fingerprintOf(b);
  const failures = [];
  if (!/^[0-9a-f]{16}$/.test(first.drawnHash)) failures.push(`drawnHash ${first.drawnHash} is not 16 hex characters`);
  else if ((first.drawnHash === second.drawnHash) !== equal) failures.push(`expected ${equal ? "equal" : "different"} drawings, got ${first.drawnHash} and ${second.drawnHash}`);
  results.push({ name: `drawnHash: ${name}`, failures, payload: 0 });
}
{
  // Unseen differences still show in the structural hash: the two are not one number.
  const plain = await fingerprintOf(`<p style="margin:0">Hello</p>`);
  const tagged = await fingerprintOf(`<p data-tone="info" style="margin:0">Hello</p>`);
  results.push({ name: "drawnHash: domHash still tells an attribute-only difference apart", failures: plain.domHash !== tagged.domHash ? [] : ["domHash did not change"], payload: 0 });
}
const nothing = await fingerprintOf(`<div></div>`);
results.push({ name: "domHash: nothing painted carries no hash", failures: nothing === undefined ? [] : [`value ${JSON.stringify(nothing)}`], payload: 0 });

// ---- stress: bad data must not break a component spaced prose cannot break
const stressOf = async (html) => {
  root.innerHTML = stage(html);
  await doc.fonts.ready;
  await new Promise((resolve) => setTimeout(resolve, 20));
  const measure = () => measureStage(root.firstElementChild, doc, null, null);
  const environment = readEnvironment(doc);
  const state = () => `${root.textContent}${[...root.querySelectorAll("input, textarea, select")].map((control) => `|${control.value}|${control.getAttribute("placeholder")}|${control.selectedIndex}`).join("")}`;
  const before = state();
  const reading = readUnderStress({ containers: [root.firstElementChild], doc, measure, story: {}, environment, natural: buildFixtureChecks(measure(), {}, environment) });
  return { reading, restored: state() === before };
};
const stressCases = [
  { name: "a box that lets a long word wrap holds", html: `<div style="width:150px;overflow-wrap:anywhere;background:#fff;color:#000">Short name</div>`, expect: { clip: "pass", contain: "pass" } },
  { name: "a box that truncates with an ellipsis holds", html: `<div style="width:150px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;background:#fff;color:#000">Short name</div>`, expect: { clip: "pass", contain: "pass" } },
  { name: "a fixed box that cuts the word off fails clip", html: `<div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000">Short name</div>`, expect: { clip: "fail", contain: "pass" } },
  { name: "a flex item that lets the word push past its parent fails contain", html: `<div style="display:flex;width:150px;background:#fff;color:#000"><span style="flex:none">Short name</span></div>`, expect: { contain: "fail" } },
  { name: "an input's long value is stressed through its value and still scrolls", html: `<input value="Short name" style="width:150px;background:#fff;color:#000">`, expect: { clip: "pass", contain: "pass" } },
  { name: "a number field is stressed with digits it accepts", html: `<input type="number" value="12" style="width:150px;background:#fff;color:#000">`, expect: { clip: "pass", contain: "pass" } },
  { name: "a placeholder is stressed while the field is empty", html: `<input placeholder="Search" style="width:150px;background:#fff;color:#000">`, expect: { clip: "pass", contain: "pass" } },
  { name: "a textarea's value is stressed", html: `<textarea style="width:150px;background:#fff;color:#000">Short notes</textarea>`, expect: { clip: "pass", contain: "pass" } },
  { name: "the selected option is stressed", html: `<select style="width:150px"><option>Short choice</option></select>`, expect: { clip: "pass", contain: "pass" } },
  { name: "a control that grows with its text pushes past its parent and fails contain",
    html: `<div style="display:flex;width:150px;background:#fff"><input value="Short name" style="flex:none;width:auto;field-sizing:content;color:#000"></div>`, expect: { contain: "fail" } },
  { name: "a failure the natural reading already has is not charged twice", html: `<div style="width:40px;overflow:hidden;white-space:nowrap;background:#fff;color:#000">A long label that is cut already</div>`, expect: { clip: "na:already-failing" } },
];
for (const { name, html, expect } of stressCases) {
  const { reading, restored } = await stressOf(html);
  const failures = [];
  if (!reading) failures.push("no stress reading");
  else {
    if (reading.schema !== "rcl-fixture-checks/v2" || reading.reading !== "stress") failures.push(`schema/reading ${reading.schema}/${reading.reading}`);
    if (reading.environment.stress !== true) failures.push("the reading does not state environment.stress");
    if (reading.checks.map((check) => check.id).join() !== "clip,contain") failures.push(`answers ${reading.checks.map((check) => check.id)}`);
    for (const [id, wanted] of Object.entries(expect)) {
      const check = reading.checks.find((candidate) => candidate.id === id);
      if (!matches(wanted, check)) failures.push(`${id}: expected ${wanted}, got ${verdictOf(check)}`);
    }
  }
  if (!restored) failures.push("the page text was not put back");
  results.push({ name: `stress: ${name}`, failures, payload: 0 });
}
// A story's own chrome is not the component's to defend.
root.innerHTML = stage(`<h2 style="margin:0;width:220px;overflow:hidden;white-space:nowrap;color:#000">Chrome title</h2><div data-rcl-owned style="width:150px;overflow-wrap:anywhere;color:#000">Short name</div>`);
await new Promise((resolve) => setTimeout(resolve, 20));
{
  const measure = () => measureStage(root.firstElementChild, doc, null, { owned: true });
  const environment = readEnvironment(doc);
  const reading = readUnderStress({ containers: [root.firstElementChild], owned: true, doc, measure, story: {}, environment, natural: buildFixtureChecks(measure(), {}, environment) });
  const failures = [];
  if (!reading) failures.push("no stress reading");
  else if (reading.checks.some((check) => check.verdict !== "pass")) failures.push(`the chrome title was stressed: ${JSON.stringify(reading.checks.map(verdictOf))}`);
  if (reading.schema !== "rcl-fixture-checks/v2" || reading.reading !== "stress") failures.push(`schema/reading ${reading.schema}/${reading.reading}`);
  if (root.querySelector("h2").textContent !== "Chrome title") failures.push("the chrome text changed");
  results.push({ name: "stress: only the component's own text is stressed when a story composes it", failures, payload: 0 });
}
for (const [name, html] of [
  ["a box with no text", `<div style="width:20px;height:20px;background:#ccc"></div>`],
  ["an empty field with no placeholder", `<input style="width:150px">`],
  ["a checkbox", `<input type="checkbox">`],
]) {
  const { reading, restored } = await stressOf(html);
  const failures = [];
  if (!reading) failures.push("no reading: a gap must be a row, not an absent one");
  else {
    if (reading.schema !== "rcl-fixture-checks/v2" || reading.reading !== "stress") failures.push(`schema/reading ${reading.schema}/${reading.reading}`);
    if (reading.environment.stress !== true) failures.push("the reading does not state environment.stress");
    if (reading.checks.map((check) => check.id).join() !== "clip,contain") failures.push(`answers ${reading.checks.map((check) => check.id)}`);
    for (const check of reading.checks) if (verdictOf(check) !== "na:stress-no-text") failures.push(`${check.id}: ${verdictOf(check)}`);
  }
  if (!restored) failures.push("the page was not put back");
  results.push({ name: `stress: ${name} reads na:stress-no-text, never a missing row`, failures, payload: 0 });
}

// ---- squeeze: a component in a consumer's narrow row keeps its words whole
const squeezeOf = async (html, { owned = false } = {}) => {
  root.innerHTML = stage(html);
  await doc.fonts.ready;
  await new Promise((resolve) => setTimeout(resolve, 20));
  const environment = readEnvironment(doc);
  const natural = buildFixtureChecks(measureStage(root.firstElementChild, doc, null, owned ? { owned: true } : null), {}, environment);
  const before = root.outerHTML;
  const reading = readUnderSqueeze({ containers: [root.firstElementChild], owned, doc, environment, natural });
  return { reading, restored: root.outerHTML === before };
};
const squeezeCases = [
  { name: "Pressable 1.0.7 (overflow-wrap: anywhere) splits Esc in a tight row", html: `${PRESSABLE_STYLE}${pressable("Esc")}`, expect: "fail:split-word", sample: "Esc" },
  { name: "a longer label splits too", html: `${PRESSABLE_STYLE}${pressable("Save draft")}`, expect: "fail:split-word" },
  { name: "overflow-wrap: break-word keeps the word whole", html: `${PRESSABLE_STYLE.replace("anywhere", "break-word")}${pressable("Esc")}`, expect: "pass" },
  { name: "an ordinary button keeps its word whole", html: pressable("Esc"), expect: "pass" },
  { name: "a button that does not shrink keeps its word whole", html: `${PRESSABLE_STYLE}${pressable("Esc", "flex:none;")}`, expect: "pass" },
  { name: "a toolbar of several keys splits the short ones", html: `${PRESSABLE_STYLE}${["Esc", "Tab", "Ctrl"].map((label) => pressable(label)).join("")}`, expect: "fail:split-word" },
  { name: "prose in a card that wraps between words stays whole", html: `<div style="width:260px;overflow-wrap:anywhere;color:#000">A short note that wraps between its words</div>`, expect: "pass" },
  { name: "a word that is already broken at the natural size is not charged twice", html: `<div style="width:60px;overflow-wrap:anywhere;color:#000">Unbreakable-identifier_that_is_far_too_long_for_it</div>`, expect: "pass" },
  { name: "text that is clipped on one line is never split", html: `<div style="width:200px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;color:#000">Quarterly adoption report</div>`, expect: "pass" },
  // The label is a flex container, so its text and the <b> are separate flex items: "Es" is the word that splits.
  { name: "a label made of several flex items splits in the squeeze", html: `${PRESSABLE_STYLE}${pressable("Es<b style=\"font-weight:400\">c</b>")}`, expect: "fail:split-word", sample: "Es" },
  { name: "visually hidden text beside a whole label is not read", html: `${PRESSABLE_STYLE.replace("anywhere", "break-word")}${pressable(`Esc<span style="${VISUALLY_HIDDEN}">Escape hidden label</span>`)}`, expect: "pass" },
  { name: "SVG text in a squeezed icon button is whole", html: `${PRESSABLE_STYLE.replace("anywhere", "break-word")}${pressable(`<svg width="30" height="16"><text x="0" y="12" fill="#000">Escape</text></svg>`)}`, expect: "pass" },
  { name: "a subject with no text answers na", html: `<div style="width:40px;height:40px;background:#ccc"></div>`, expect: "na:no-text" },
  { name: "a subject whose text is out of flow has no row to squeeze", html: `<div style="position:fixed;top:0;left:0;color:#000">Floating label</div>`, expect: "na:no-row" },
];
for (const { name, html, expect, sample } of squeezeCases) {
  const { reading, restored } = await squeezeOf(html);
  const failures = [];
  const check = reading.checks[0];
  if (reading.schema !== "rcl-fixture-checks/v2" || reading.reading !== "squeeze") failures.push(`schema/reading ${reading.schema}/${reading.reading}`);
  if (reading.checks.map((entry) => entry.id).join() !== "words") failures.push(`answers ${reading.checks.map((entry) => entry.id)}`);
  if (reading.environment.squeeze !== true) failures.push("the reading does not state environment.squeeze");
  if (!matches(expect, check)) failures.push(`words: expected ${expect}, got ${verdictOf(check)} ${JSON.stringify(check.value || {})}`);
  if (sample !== undefined && (check.value || {}).sample !== sample) failures.push(`sample ${JSON.stringify((check.value || {}).sample)}, expected ${sample}`);
  if (!restored) failures.push("the page was not put back");
  results.push({ name: `squeeze: ${name}`, failures, payload: JSON.stringify(reading).length });
}
{
  // Chrome of a story's own is not the component's to defend.
  root.innerHTML = stage(`${PRESSABLE_STYLE}<h2 style="margin:0;color:#000">Chrome</h2><div data-rcl-owned><button data-rcl-control data-rcl-pressable style="padding:0 12px;border:1px solid #333;background:#fff;color:#111;font:inherit;flex:none"><span data-rcl-pressable-content><span data-rcl-pressable-label>Esc</span></span></button></div>`);
  await new Promise((resolve) => setTimeout(resolve, 20));
  const environment = readEnvironment(doc);
  const natural = buildFixtureChecks(measureStage(root.firstElementChild, doc, null, { owned: true }), {}, environment);
  const reading = readUnderSqueeze({ containers: [root.firstElementChild], owned: true, doc, environment, natural });
  results.push({ name: "squeeze: only the component's own words are read when a story composes it", failures: reading.checks[0].verdict === "pass" ? [] : [`got ${verdictOf(reading.checks[0])} ${JSON.stringify(reading.checks[0].value)}`], payload: 0 });
}

// ---- aliases: a declared claim that two options draw the same, tried
{
  const measure = () => measureStage(root.firstElementChild, doc, null, null);
  const settle = () => new Promise((resolve) => setTimeout(resolve, 5));
  // A fake story: `draw(value)` is what it renders for the prop's value.
  const probe = async ({ aliases, draw, current = () => "a", throws = () => false }) => {
    const calls = [];
    const render = (override) => {
      calls.push(override);
      const value = override.tone === undefined ? undefined : override.tone;
      if (throws(value)) throw new Error("boom");
      root.innerHTML = stage(value === undefined ? draw("a") : draw(value));
    };
    render({});
    calls.length = 0;
    await settle();
    const environment = readEnvironment(doc);
    const natural = buildFixtureChecks(measure(), {}, environment);
    const before = root.innerHTML;
    const readings = await readAliasProbes({ aliases, render, settle, measure, current, environment, natural });
    return { readings, calls, restored: root.innerHTML === before };
  };
  const button = (colour, attributes = "") => `<button ${attributes} style="${BUTTON};color:${colour}">Go</button>`;
  const claim = { prop: "tone", options: ["primary"], sameAs: "a" };
  const aliasCases = [
    { name: "a claim whose options draw the same passes, whatever markup differs",
      aliases: [claim], draw: (value) => button("#111", `data-tone="${value}" class="tone-${value}"`), expect: "pass" },
    { name: "a claim the drawings contradict fails and carries both hashes",
      aliases: [claim], draw: (value) => button(value === "primary" ? "#c00" : "#111"), expect: "fail:draws-differently" },
    { name: "a component that does not draw the same twice cannot be judged",
      aliases: [claim], draw: ((count) => (value) => button(value === "a" ? `#${(++count % 2) ? "111" : "222"}` : "#111"))(0), expect: "unmeasured:unstable-render", unstable: true },
    { name: "a render that throws is unmeasured, never passed",
      aliases: [claim], draw: () => button("#111"), throws: (value) => value === "primary", expect: "unmeasured:render-failed" },
  ];
  for (const { name, aliases, draw, throws, expect, unstable } of aliasCases) {
    const { readings, calls, restored } = await probe({ aliases, draw, throws });
    const failures = [];
    if (readings.length !== 1) failures.push(`${readings.length} readings`);
    else {
      const [reading] = readings;
      const check = reading.checks[0];
      if (reading.schema !== "rcl-fixture-checks/v2" || reading.reading !== "alias") failures.push(`schema/reading ${reading.schema}/${reading.reading}`);
      if (reading.checks.map((entry) => entry.id).join() !== "alias") failures.push(`answers ${reading.checks.map((entry) => entry.id)}`);
      if (JSON.stringify(reading.environment.alias) !== JSON.stringify({ prop: "tone", option: "primary", sameAs: "a" })) failures.push(`environment.alias ${JSON.stringify(reading.environment.alias)}`);
      if (!matches(expect, check)) failures.push(`alias: expected ${expect}, got ${verdictOf(check)}`);
      if (check.verdict === "fail" && (!check.value.drawnHash || check.value.drawnHash === check.value.sameAsHash)) failures.push(`hashes ${JSON.stringify(check.value)}`);
    }
    if (JSON.stringify(calls[calls.length - 1]) !== "{}") failures.push("the story was not re-rendered as it had been");
    if (!restored && !unstable) failures.push("the page was not put back");
    if (name.includes("options draw the same")) calibrationObservations.alias = { clean: readings[0]?.checks[0]?.verdict || "missing" };
    if (name.includes("drawings contradict")) (calibrationObservations.alias ||= {}).broken = readings[0]?.checks[0]?.verdict || "missing";
    results.push({ name: `alias: ${name}`, failures, payload: readings.length ? JSON.stringify(readings[0]).length : 0 });
  }
  const aliasRule = FIXTURE_CHECK_RULES.find((candidate) => candidate.id === "alias");
  const originalAliasThreshold = aliasRule.threshold;
  aliasRule.threshold = { ...originalAliasThreshold, sameDrawnHash: false };
  const changedAlias = await probe({ aliases: [claim], draw: () => button("#111") });
  aliasRule.threshold = originalAliasThreshold;
  results.push({ name: "registry boundary: alias", failures: changedAlias.readings[0]?.checks[0]?.verdict === "fail" ? [] : [`expected fail, got ${changedAlias.readings[0]?.checks[0]?.verdict || "missing"}`], payload: 0 });
  {
    // One reading per aliased option, the prop's own type is kept, and a dotted path nests.
    const { readings, calls } = await probe({
      aliases: [{ prop: "size", options: ["2", "3"], sameAs: "1" }, { prop: "tone", options: ["x", "y"], sameAs: "a" }],
      draw: () => button("#111"),
      current: (path) => (path === "size" ? 1 : "a"),
    });
    const failures = [];
    if (readings.map((reading) => `${reading.environment.alias.prop}=${reading.environment.alias.option}`).join() !== "size=2,size=3,tone=x,tone=y") failures.push(`readings ${readings.map((reading) => JSON.stringify(reading.environment.alias))}`);
    if (!calls.some((override) => override.size === 2)) failures.push(`a number prop was tried as a string: ${JSON.stringify(calls)}`);
    results.push({ name: "alias: every option is read, in the prop's own type", failures, payload: 0 });
  }
  {
    let seen = null;
    await readAliasProbes({
      aliases: [{ prop: "a.b", options: ["x"], sameAs: "y" }],
      render: (override) => { seen = seen || override; root.innerHTML = stage(button("#111")); }, settle, measure, current: () => "y",
      environment: readEnvironment(doc), natural: buildFixtureChecks(measure(), {}, readEnvironment(doc)),
    });
    results.push({ name: "alias: a dotted prop path is a nested override", failures: JSON.stringify(seen) === '{"a":{"b":"y"}}' ? [] : [`got ${JSON.stringify(seen)}`], payload: 0 });
  }
  {
    const options = Array.from({ length: 40 }, (_, index) => `o${index}`);
    const { readings } = await probe({ aliases: [{ prop: "tone", options, sameAs: "a" }], draw: () => button("#111") });
    results.push({ name: "alias: at most 24 options are tried, the rest are left unread", failures: readings.length === 24 ? [] : [`${readings.length} readings`], payload: 0 });
  }
}

results.push({ name: "calibration summary", failures: [], payload: 0, calibrations: calibrationObservations });
document.getElementById("out").textContent = JSON.stringify(results);
document.documentElement.dataset.done = "true";
