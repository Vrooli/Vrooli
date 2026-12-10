// Fixture checks: the one owner of every visual rule applied to a rendered
// story. The harness embeds this file ahead of harness.js, calls
// `measureStage` once per measurement and `buildFixtureChecks` to turn those
// facts into the `rcl-fixture-checks/v2` object that the workbench and the
// persisted component-test reports share. Rules and thresholds live only here.
//
// Keep names unique: this file shares one module scope with story-evaluator.js
// and harness.js.

export const FIXTURE_CHECKS_SCHEMA = "rcl-fixture-checks/v2";

const TOUCH_TARGET_PX = 44;
const CONTRAST_PASS = 4.5;
const CONTRAST_WARN = 3;
// Sub-pixel layout rounding is not a finding.
const LAYOUT_SLACK_PX = 1;
// A glyph box is taller than a tight line box (line-height: 1) by a fraction
// of the font size; that overhang being clipped is not cut-off text.
const GLYPH_OVERHANG_EM = 0.25;
// Subtrees faded below this are not visible.
const MIN_VISIBLE_OPACITY = 0.01;
// Bounds the work (and the payload) for very large fixtures.
const MAX_TEXT_ELEMENTS = 80;
// Undersized targets reported with their boxes; `small` still counts them all.
// Page chrome around a component fails the fixture when it shows text (a
// heading, caption or label the story added: unambiguous, and 97 of the 124
// composed stories the corpus could measure carry it). Painted boxes alone
// only warn: a frame or backdrop can be a legitimate required host that the
// story has not declared yet, and a false fail blocks publishing.
const CONTEXT_TEXT_VERDICT = "fail";
const CONTEXT_BOX_VERDICT = "warn";
// How many offending texts the context check quotes back.
const MAX_CONTEXT_SAMPLES = 3;
// Slides in one carousel row differ in width by no more than this fraction.
const SLIDE_WIDTH_TOLERANCE = 0.15;
const MAX_TARGET_BOXES = 12;
const LABEL_LENGTH = 32;
// The part of a selector-ish node name that is not its quoted text.
const NODE_NAME_LENGTH = 48;
const NODE_TEXT_LENGTH = 20;
const NON_RENDERING_TAGS = /^(SCRIPT|STYLE|NOSCRIPT|TEMPLATE)$/;
// Elements that paint without a background, border or text of their own.
const PAINTED_TAGS = /^(IMG|SVG|CANVAS|VIDEO|AUDIO|IFRAME|OBJECT|EMBED|INPUT|SELECT|TEXTAREA|PROGRESS|METER|HR)$/i;
// Elements whose pixels make the colour behind text unknowable.
const BACKDROP_TAGS = /^(IMG|SVG|CANVAS|VIDEO|IFRAME|OBJECT|EMBED)$/i;
const NATIVE_INTERACTIVE_SELECTOR = "button, a[href], input, select, textarea, [role='button'], [role='link'], [role='tab']";
const INTERACTIVE_SELECTOR = `${NATIVE_INTERACTIVE_SELECTOR}, [tabindex='0']`;
const NOT_EXPOSED_SELECTOR = "[hidden], [aria-hidden='true'], [data-preview-readiness-marker]";
const DISABLED_SELECTOR = "[disabled], [aria-disabled='true']";
// What the preview bundler leaves behind so the checks can tell the component
// from whatever a story wrapped around it (owned-jsx-runtime.js, owned-react.js;
// a story cannot forge either by authoring a wrapper or a test id):
//   - every host element the subject asset's own source creates carries
//     data-rcl-owned, and
//   - every props object of a component element that source creates is in the
//     window's __rclOwnedProps WeakSet. A component that only delegates (Heading
//     rendering Text) has no element of its own to mark; the React fiber of
//     what it rendered still leads back to a props object in the set.
export const OWNED_ATTRIBUTE = "data-rcl-owned";
const OWNED_PROPS_REGISTRY = "__rclOwnedProps";
const REACT_FIBER_KEY = /^__reactFiber\$/;
// The frame composition's data-source panel is harness chrome beside the
// component, never part of it.
const HARNESS_PANEL_SELECTOR = ".rcl-preview-fixture";
const CLIPPING_OVERFLOW = /hidden|clip/;
const SCROLLING_OVERFLOW = /auto|scroll/;
const CLIP_RECT = /^rect\(\s*(-?[\d.]+)(?:px)?[\s,]+(-?[\d.]+)(?:px)?[\s,]+(-?[\d.]+)(?:px)?[\s,]+(-?[\d.]+)(?:px)?\s*\)$/;

// ---------------------------------------------------------------------------
// Serialization for the BAS mirror.
// ---------------------------------------------------------------------------

// BAS redacts the frozen page's text with a phone-number pattern
// (/\b\+?\d[\d ().-]{7,}\d\b/), and a long float such as
// 1849.3000000007451 matches it. A redacted bare number makes the whole result
// invalid JSON, so every number is rounded to two decimals (at most
// seven characters at the magnitudes measured here) before it is mirrored.
export function mirrorJSON(result) {
  return JSON.stringify(result, (_key, value) => (typeof value === "number" && Number.isFinite(value) ? Math.round(value * 100) / 100 : value));
}

// ---------------------------------------------------------------------------
// Colour: parsing, compositing and the WCAG contrast ratio.
// ---------------------------------------------------------------------------

const RGB_FUNCTION = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)(?:\s*[,/]\s*([\d.]+)(%?))?\s*\)$/i;

// Computed colours are normally `rgb()`/`rgba()`. Other colour spaces (oklch,
// color-mix, lab) are converted by painting one pixel, which is the browser's
// own sRGB conversion; without a canvas they are simply unresolved.
function parseCssColor(value, doc) {
  const text = String(value || "").trim();
  const match = RGB_FUNCTION.exec(text);
  if (match) {
    const alpha = match[4] === undefined ? 1 : Number(match[4]) / (match[5] ? 100 : 1);
    return { r: Number(match[1]), g: Number(match[2]), b: Number(match[3]), a: Math.min(1, Math.max(0, alpha)) };
  }
  if (!text || !doc || typeof doc.createElement !== "function") return null;
  let context = null;
  try {
    const canvas = doc.createElement("canvas");
    canvas.width = 1;
    canvas.height = 1;
    context = canvas.getContext && canvas.getContext("2d", { willReadFrequently: true });
  } catch (_error) {
    return null;
  }
  if (!context) return null;
  const sentinel = "#010203";
  context.fillStyle = sentinel;
  context.fillStyle = text;
  if (context.fillStyle === sentinel && text.toLowerCase() !== sentinel) return null;
  context.clearRect(0, 0, 1, 1);
  context.fillRect(0, 0, 1, 1);
  const [r, g, b, a] = context.getImageData(0, 0, 1, 1).data;
  return { r, g, b, a: a / 255 };
}

// Porter-Duff "over" for straight (non-premultiplied) colours. With an opaque
// `under` the result is the opaque colour a person sees.
function blendOver(top, under) {
  const alpha = top.a + under.a * (1 - top.a);
  if (alpha === 0) return { r: 0, g: 0, b: 0, a: 0 };
  const mix = (channel) => (top[channel] * top.a + under[channel] * under.a * (1 - top.a)) / alpha;
  return { r: mix("r"), g: mix("g"), b: mix("b"), a: alpha };
}

// Resolves the two opaque colours a person compares: the text and what is
// behind it. `layers` runs from the text's element up to the document root as
// `{ color, image, opacity }`: the element's computed background and its OWN
// opacity (1 for anything outside the subject). Rendering is simulated from the
// inside out: each element's content (its background, with the text on top of
// it for the text pixel) is composited, faded by that element's opacity, then
// laid over its parent's background. A faded card therefore fades its text and
// its background together, once, which a per-layer opacity product cannot do.
// Returns `{ text, background, through }`, `through` being the outermost layer
// whose background contributed, or `{ text: null, reason }` when the backdrop
// cannot be known: a background image or unparsable colour that shows through,
// or nothing opaque beneath.
export function resolvePixels(layers, textColour, parse) {
  const clear = { r: 0, g: 0, b: 0, a: 0 };
  let text = textColour;
  let background = clear;
  let through = null;
  const fade = (colour, opacity) => ({ ...colour, a: colour.a * opacity });
  for (const [index, layer] of layers.entries()) {
    // A layer's background shows only while something beneath the content is
    // still see-through; the text element's own layer always counts.
    if (index === 0 || background.a < 1 || text.a < 1) {
      if (layer.image) return { text: null, reason: "background-image" };
      const own = parse(layer.color);
      if (!own) return { text: null, reason: "background-unresolved" };
      if (own.a > 0) {
        through = layer;
        text = blendOver(text, own);
        background = blendOver(background, own);
      }
    }
    const opacity = layer.opacity === undefined ? 1 : layer.opacity;
    text = fade(text, opacity);
    background = fade(background, opacity);
  }
  if (text.a < 1 || background.a < 1 || !through) return { text: null, reason: "background-unresolved" };
  return { text, background, through };
}

function relativeLuminance(colour) {
  const channel = (value) => {
    const unit = value / 255;
    return unit <= 0.03928 ? unit / 12.92 : ((unit + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(colour.r) + 0.7152 * channel(colour.g) + 0.0722 * channel(colour.b);
}

// WCAG 2.x contrast ratio of a (possibly translucent) foreground over an
// opaque background.
export function contrastRatio(foreground, background) {
  const flattened = foreground.a < 1 ? blendOver(foreground, background) : foreground;
  const first = relativeLuminance(flattened);
  const second = relativeLuminance(background);
  return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
}

const formatColour = (colour) => `rgb(${Math.round(colour.r)}, ${Math.round(colour.g)}, ${Math.round(colour.b)})`;

// ---------------------------------------------------------------------------
// Measurement conditions: the environment a reading was taken under.
// ---------------------------------------------------------------------------

// Text scale is applied as the root font size, so rem/em text grows the way a
// text-only zoom (WCAG 1.4.4) grows it and clip/contain are measured enlarged.
export const TEXT_SCALES = [1, 1.5, 2];

// What the document is currently set to. `theme` is "system" until the host
// resolves one; `motion` is the harness's deterministic mode ("reduce"), not
// the OS preference.
export function readEnvironment(doc) {
  const root = doc.documentElement;
  const scale = Number(root.dataset.rclTextScale);
  const environment = {
    theme: root.dataset.resolvedTheme || "system",
    dir: root.dir === "rtl" ? "rtl" : "ltr",
    motion: root.dataset.rclCapture === "deterministic" ? "reduce" : "normal",
    textScale: TEXT_SCALES.includes(scale) ? scale : 1,
  };
  // Only a frame opened to read one viewport width states it (see readAtWidths).
  const width = Number(root.dataset.rclViewportWidth);
  if (Number.isInteger(width) && width > 0) environment.width = width;
  return environment;
}

// Design tokens state type sizes and line heights in px (`--text-body-size:
// 14px`), which root font-size scaling cannot reach, so a scale that only set
// the root would leave most components unchanged and read as a false pass.
// The scale therefore also rewrites every px length in the `--text-*` and
// `--font-size-*` custom properties the stylesheets declare.
const TEXT_TOKEN = /^--(text|font-size)-/;
const PX_LENGTH = /(-?\d*\.?\d+)px/g;
const scaledTokens = new WeakMap();

function declaredTextTokens(doc) {
  const names = new Set();
  const visit = (rules) => {
    for (const rule of Array.from(rules || [])) {
      if (rule.style) {
        for (const name of Array.from(rule.style)) if (TEXT_TOKEN.test(name)) names.add(name);
      }
      if (rule.cssRules) visit(rule.cssRules);
    }
  };
  for (const sheet of Array.from(doc.styleSheets || [])) {
    // A cross-origin stylesheet's rules are unreadable; its tokens stay unscaled.
    try { visit(sheet.cssRules); } catch (error) { /* unreadable */ }
  }
  return names;
}

function scaleTextTokens(doc, scale) {
  const root = doc.documentElement;
  const view = doc.defaultView;
  let bases = scaledTokens.get(doc);
  if (!bases) {
    bases = new Map();
    scaledTokens.set(doc, bases);
  }
  if (view && scale !== 1) {
    const computed = view.getComputedStyle(root);
    for (const name of declaredTextTokens(doc)) {
      if (bases.has(name)) continue;
      const value = computed.getPropertyValue(name).trim();
      if (value.includes("px")) bases.set(name, value);
    }
  }
  for (const [name, base] of bases) {
    if (scale === 1) root.style.removeProperty(name);
    else root.style.setProperty(name, base.replace(PX_LENGTH, (_, px) => `${Math.round(Number(px) * scale * 100) / 100}px`));
  }
  if (scale === 1) bases.clear();
}

// A theme sets tokens as inline custom properties on the same element the text
// scale writes to. When a theme touches (or stops touching) a text token, the
// value the scale was derived from has changed, so the scale is re-derived from
// what is now in effect instead of keeping, or clobbering, the old one.
export function refreshTextScale(doc, changedTokens) {
  const bases = scaledTokens.get(doc);
  if (!bases || bases.size === 0) return;
  for (const name of changedTokens) bases.delete(name);
  scaleTextTokens(doc, readEnvironment(doc).textScale);
}

// Applies the axes the harness can set in-frame and ignores anything invalid.
// Forced-colors and the real prefers-reduced-motion media feature cannot be
// emulated from inside a frame (they need browser-level control), so they are
// deliberately not attempted: `motion: "reduce"` is the harness's own
// deterministic mode. Theme has its own message and is not applied here.
// Returns the environment now in effect.
export function applyEnvironment(doc, change) {
  const root = doc.documentElement;
  if (change.dir === "ltr" || change.dir === "rtl") {
    root.dir = change.dir;
    root.dataset.rclDirection = change.dir;
  }
  if (change.motion === "reduce") {
    root.dataset.rclCapture = "deterministic";
    root.style.setProperty("--rcl-capture-motion", "reduced");
  } else if (change.motion === "normal") {
    delete root.dataset.rclCapture;
    root.style.removeProperty("--rcl-capture-motion");
  }
  const width = Number(change.width);
  if (Number.isInteger(width) && width >= MIN_READING_WIDTH_PX && width <= MAX_READING_WIDTH_PX) root.dataset.rclViewportWidth = String(width);
  const scale = Number(change.textScale);
  if (TEXT_SCALES.includes(scale)) {
    root.dataset.rclTextScale = String(scale);
    if (scale === 1) root.style.removeProperty("font-size");
    else root.style.setProperty("font-size", `${scale * 100}%`, "important");
    scaleTextTokens(doc, scale);
  }
  return readEnvironment(doc);
}

// A message is for this frame when the host's own window sent it and any
// identity it carries (the host may target one story) names this story.
function isForThisFrame(win, event, identity) {
  const data = event && event.data;
  if (!data || event.source !== win.parent) return false;
  return (data.componentId === undefined || data.componentId === identity.id)
    && (data.story === undefined || data.story === identity.story)
    && (data.version === undefined || data.version === identity.version);
}

// The host changes dir, motion or text size without reloading the frame by
// posting {type:"rcl-preview-environment", dir?, motion?, textScale?}. The
// frame answers {type:"rcl-preview-environment-applied", ...identity,
// environment} with the environment now in effect, then calls `measure` so a
// fresh reading states the conditions it was taken under.
export function installEnvironmentBridge(win, identity, measure) {
  win.addEventListener("message", (event) => {
    if (!isForThisFrame(win, event, identity) || event.data.type !== "rcl-preview-environment") return;
    const environment = applyEnvironment(win.document, event.data);
    try {
      win.parent.postMessage({ type: "rcl-preview-environment-applied", ...identity, environment }, "*");
    } catch (error) { /* the host went away */ }
    measure();
  });
}

// ---------------------------------------------------------------------------
// Readings at viewport widths.
// ---------------------------------------------------------------------------

// Whether a fixture holds at a phone width cannot be read from its natural
// size: media queries answer the viewport, not the box. So the page visit that
// measures a story also opens it, hidden, in a same-origin frame of each
// requested width, runs the whole story there, and takes that frame's own
// reading. One visit, no extra browser capture, and the component sees a real
// viewport. Only the checks that depend on the width are kept; everything else
// (contrast, touch size, ...) is a property of the fixture, read once at its
// natural size.
export const MIN_READING_WIDTH_PX = 200;
export const MAX_READING_WIDTH_PX = 1920;
const MAX_READING_WIDTHS = 4;
export const WIDTH_CHECK_IDS = ["clip", "contain"];
// The checks the squeezed reading answers.
export const SQUEEZE_CHECK_IDS = ["words"];
// Frames load in parallel; a story that cannot mount in one never answers.
const WIDTH_PROBE_TIMEOUT_MS = 8000;

// The widths a harness URL asks for (`widths=320,390`): integers within range,
// without repeats, at most MAX_READING_WIDTHS, in the order given.
export function parseReadingWidths(raw) {
  const widths = [];
  for (const part of String(raw || "").split(",")) {
    const width = Number(part);
    if (Number.isInteger(width) && width >= MIN_READING_WIDTH_PX && width <= MAX_READING_WIDTH_PX && !widths.includes(width)) widths.push(width);
  }
  return widths.slice(0, MAX_READING_WIDTHS);
}

function widthReading(width, subject, environment, checks) {
  const answered = WIDTH_CHECK_IDS.map((id) => checks.find((check) => check.id === id) || { id, verdict: "unmeasured", reason: "not-reported" });
  return { schema: FIXTURE_CHECKS_SCHEMA, reading: "width", subject, typography: null, checks: answered, environment: { ...environment, width } };
}

export function unmeasuredWidthReading(width, subject, environment, reason) {
  return widthReading(width, subject, environment, WIDTH_CHECK_IDS.map((id) => ({ id, verdict: "unmeasured", reason })));
}

// What one probe frame answered: its own reading (`read`), or nothing in time.
const PROBE_TIMED_OUT = Symbol("width probe timed out");

function probeWidth(win, width, source, timeoutMs) {
  const doc = win.document;
  const frame = doc.createElement("iframe");
  frame.setAttribute("aria-hidden", "true");
  frame.tabIndex = -1;
  frame.dataset.rclWidthProbe = String(width);
  // Laid out and rendered like any frame, but invisible and inert.
  frame.style.cssText = `position:fixed;top:0;left:0;width:${width}px;height:${win.innerHeight}px;border:0;opacity:0;pointer-events:none;z-index:-1`;
  let timer = 0;
  let settle;
  const outcome = new Promise((resolve) => { settle = resolve; });
  const finish = (answer) => {
    win.removeEventListener("message", onMessage);
    win.clearTimeout(timer);
    frame.remove();
    settle(answer);
  };
  const onMessage = (event) => {
    const data = event && event.data;
    if (event.source !== frame.contentWindow || !data || data.type !== "rcl-story-result") return;
    finish(data.fixtureChecks);
  };
  win.addEventListener("message", onMessage);
  timer = win.setTimeout(() => finish(PROBE_TIMED_OUT), timeoutMs);
  frame.src = source;
  doc.body.appendChild(frame);
  return { outcome, cancel: () => finish(PROBE_TIMED_OUT) };
}

// Opens the probe frames now and returns what turns their answers into
// readings. A frame is a whole story visit that waits on the story's own
// timers, so the host opens them as soon as it starts its own visit and
// collects them last: the waits overlap instead of adding up. `readings`
// takes the subject and environment of the natural reading, which only
// stand in for a frame that answered nothing.
export function startWidthReadings(win, { widths, probeURL, timeoutMs = WIDTH_PROBE_TIMEOUT_MS }) {
  const probes = widths.map((width) => probeWidth(win, width, probeURL(width), timeoutMs));
  return {
    // Frames that are no longer wanted (the story never mounted).
    cancel: () => probes.forEach((probe) => probe.cancel()),
    readings: async (subject, environment) => Promise.all(probes.map(async (probe, index) => {
      const width = widths[index];
      const read = await probe.outcome;
      if (read === PROBE_TIMED_OUT) return unmeasuredWidthReading(width, subject, environment, "width-probe-timeout");
      if (!read || !Array.isArray(read.checks)) return unmeasuredWidthReading(width, subject, environment, "not-reported");
      return widthReading(width, read.subject || subject, read.environment || environment, read.checks);
    })),
  };
}

// One reading per width, in the order given. `subject` and `environment` are
// those of the natural reading; `probeURL(width)` is the address that opens this
// story to be read at that width (see `viewportWidth` in applyEnvironment).
export function readAtWidths(win, { widths, subject, environment, probeURL, timeoutMs }) {
  return startWidthReadings(win, { widths, probeURL, timeoutMs }).readings(subject, environment);
}

// Bad data must not break a component: a fixture whose copy is spaced prose
// cannot show that a long identifier, URL or name still fits. The stress reading
// appends one unbroken STRESS_TOKEN_LENGTH-character word to every visible text
// node of the subject ("Label" becomes "LabelWWWW..."), measures clip and contain again, and puts the text back.
// A check fails here only when the component broke under the longer text and
// held without it; a check the natural reading already fails is not charged
// twice (`na: already-failing`). The reading is stated by `environment.stress`.
export const STRESS_TOKEN_LENGTH = 48;
const STRESS_TOKEN = "W".repeat(STRESS_TOKEN_LENGTH);

// Whether an element belongs to what the subject shows: not harness chrome or
// a panel, not hidden, and (when a story composes the component among chrome
// of its own, `owned`) inside the component: the chrome's headings are not the
// component's to defend.
function subjectVisibility(containers, doc, owned) {
  const view = doc.defaultView;
  const ownership = owned ? ownershipTest(view, (element) => containers.includes(element)) : null;
  return (element) => {
    if (isHarnessChrome(element) || element.closest(`${HARNESS_PANEL_SELECTOR}, ${NOT_EXPOSED_SELECTOR}`)) return false;
    if (ownership && !ownership.isInside(element)) return false;
    const style = view.getComputedStyle(element);
    return style.display !== "none" && style.visibility !== "hidden";
  };
}

// The text nodes of the subject's own content, in document order. A textarea's
// or option's text node is not what is drawn (the control is), so it is not one.
function subjectTextNodes(containers, doc, owned) {
  const visible = subjectVisibility(containers, doc, owned);
  const nodes = [];
  for (const container of containers) {
    const walker = doc.createTreeWalker(container, 4 /* NodeFilter.SHOW_TEXT */);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const parent = node.parentElement;
      if (!parent || !(node.data || "").trim() || UNFINGERPRINTED_TAGS.test(parent.tagName) || /^(?:textarea|option|optgroup)$/i.test(parent.tagName)) continue;
      if (visible(parent)) nodes.push(node);
    }
  }
  return nodes;
}

// The visible text of the subject, as things to lengthen and put back. Text
// nodes are stressed in place; a form control's text (a value, a button
// input's caption, the selected option, a placeholder) is stressed through its
// property, since it is no text node. A number field takes a long run of
// digits, as anything else is not a number.
function stressTargets(containers, doc, owned) {
  const view = doc.defaultView;
  const visible = subjectVisibility(containers, doc, owned);
  const targets = [];
  const lengthen = (read, write) => {
    const original = read();
    targets.push({ stress: () => write(original + STRESS_TOKEN), restore: () => write(original) });
  };
  for (const node of subjectTextNodes(containers, doc, owned)) lengthen(() => node.data, (data) => { node.data = data; });
  for (const container of containers) {
    for (const control of container.querySelectorAll("input, textarea, select")) {
      if (!visible(control)) continue;
      if (control.tagName === "SELECT") {
        const option = control.selectedOptions && control.selectedOptions[0];
        if (option && controlTextOf(control)) {
          const attribute = option.hasAttribute("label") ? "label" : "text";
          lengthen(() => option[attribute], (value) => { option[attribute] = value; });
        }
      } else if (controlTextOf(control)) {
        const token = control.type === "number" ? "9".repeat(STRESS_TOKEN_LENGTH) : STRESS_TOKEN;
        const original = control.value;
        targets.push({ stress: () => { control.value = original + token; }, restore: () => { control.value = original; } });
      } else if (placeholderTextOf(control, view).length > 0) {
        const original = control.getAttribute("placeholder");
        targets.push({ stress: () => control.setAttribute("placeholder", original + STRESS_TOKEN), restore: () => control.setAttribute("placeholder", original) });
      }
    }
  }
  return targets;
}

// `containers` are the stage and layer root the subject renders into; `owned`
// says a story composed the component among its own chrome (see measureStage's
// context); `measure` reads the subject's facts as the natural reading did;
// `natural` is that reading (buildFixtureChecks output). A subject with no text
// to lengthen still answers, `na: stress-no-text`, so a reader sees a gap
// instead of an absent row. The page is left as it was found.
export function readUnderStress({ containers, owned = false, doc, measure, story, environment, natural }) {
  const targets = stressTargets(containers.filter(Boolean), doc, owned);
  const stressEnvironment = { ...environment, stress: true };
  if (targets.length === 0) {
    const checks = WIDTH_CHECK_IDS.map((id) => ({ id, verdict: "na", reason: "stress-no-text" }));
    return { schema: FIXTURE_CHECKS_SCHEMA, reading: "stress", subject: natural.subject, typography: null, checks, environment: stressEnvironment };
  }
  let stressed;
  try {
    for (const target of targets) target.stress();
    stressed = buildFixtureChecks(measure(), story, environment, "stress");
  } finally {
    for (const target of targets) target.restore();
  }
  const naturalVerdict = (id) => (natural.checks.find((check) => check.id === id) || {}).verdict;
  const checks = WIDTH_CHECK_IDS.map((id) => {
    const reading = stressed.checks.find((check) => check.id === id) || { id, verdict: "unmeasured", reason: "not-reported" };
    return naturalVerdict(id) === "fail" && reading.verdict === "fail"
      ? { id, verdict: "na", reason: "already-failing" }
      : reading;
  });
  return { schema: FIXTURE_CHECKS_SCHEMA, reading: "stress", subject: stressed.subject, typography: null, checks, environment: stressEnvironment };
}

// ---------------------------------------------------------------------------
// Words: ordinary text stays whole.
// ---------------------------------------------------------------------------
// A word of the component's own text that lands on two lines is a defect
// ("Esc" shown as "Es" over "c"): the component let a box shrink below its
// word. Stress passes such a component (a long token wraps), which is why
// this is a check of its own. A word is a run between the places a line may
// legitimately break: whitespace, hyphens, soft hyphens, zero-width spaces and
// slashes. Scripts written without spaces (CJK, Thai, ...) and text the author
// hyphenates (`hyphens: auto`) break anywhere by design and are read as whole. A
// word is excused when the run of text around it up to the next whitespace is
// wider than the room the text has: the line has to break that (a URL in a card,
// the stress word), and `overflow-wrap: anywhere` may cut it anywhere in it. The
// room is the content width of the nearest block container, looking through
// inline boxes and flex items: a flex item's own width is what shrinking took
// from it, not the room it was meant to have.
const WORD_SEPARATORS = /[^\s\-\u00ad\u200b\u2010-\u2015/]+/g;
const WORD_MIN_LENGTH = 2;
const UNSPACED_SCRIPT = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\p{Script=Thai}\p{Script=Lao}\p{Script=Khmer}\p{Script=Myanmar}]/u;
// The squeezed reading leaves the items of each row this share of the width they
// want, so they shrink to the least their content allows.
const SQUEEZE_RATIO = 0.5;

// The width a run of text has to lay out in.
function inlineRoomOf(element, view, isBoundary) {
  let current = element;
  while (current.parentElement && !isBoundary(current) && !isBoundary(current.parentElement)) {
    const display = view.getComputedStyle(current).display;
    const parentDisplay = view.getComputedStyle(current.parentElement).display;
    if (display.startsWith("inline") || display === "contents" || /flex/.test(parentDisplay)) current = current.parentElement;
    else break;
  }
  const style = view.getComputedStyle(current);
  const content = current.clientWidth - (Number.parseFloat(style.paddingLeft) || 0) - (Number.parseFloat(style.paddingRight) || 0);
  return content > 0 ? content : current.getBoundingClientRect().width;
}

// True when a person cannot see this text: an ancestor out to the stage hides
// itself (visually-hidden text, a 1px clip, `sr-only`) or is transparent.
// Text with no box (display: none, font-size: 0) never reaches a Range rect.
function concealedFromSight(element, view, isBoundary) {
  for (let current = element; current && !isBoundary(current); current = current.parentElement) {
    const style = view.getComputedStyle(current);
    if (Number.parseFloat(style.opacity) < MIN_VISIBLE_OPACITY || hidesItself(current, style, current.getBoundingClientRect())) return true;
  }
  return false;
}

// The text a person can read, node by node: the subject's own text nodes that
// are not concealed from sight.
function readableTextNodes(containers, doc, owned) {
  const isBoundary = (element) => containers.includes(element);
  return subjectTextNodes(containers, doc, owned).filter((node) => !concealedFromSight(node.parentElement, doc.defaultView, isBoundary));
}

const SVG_NAMESPACE = "http://www.w3.org/2000/svg";
// Elements that are not part of a flow of words: a break, an image, a control.
const NOT_INLINE_TEXT = /^(?:br|wbr|img|svg|canvas|video|audio|iframe|object|embed|input|select|textarea|button|hr)$/i;

// The nearest ancestor whose box lays the text out: not an inline box.
function lineBox(element, view) {
  let current = element;
  while (current.parentElement && /^(?:inline|contents)$/.test(view.getComputedStyle(current).display)) current = current.parentElement;
  return current;
}

// Whether `second` continues the same string of words as `first`: the same
// line box, and between them nothing but the start and end of inline wrappers
// ("Es<b>c</b>" is one word; a <br>, an image or other text is not between).
function continuesFlow(first, second, doc, view) {
  if (lineBox(first.parentElement, view) !== lineBox(second.parentElement, view)) return false;
  const walker = doc.createTreeWalker(doc.body, 1 /* SHOW_ELEMENT */ | 4 /* SHOW_TEXT */);
  walker.currentNode = first;
  for (let node = walker.nextNode(); node && node !== second; node = walker.nextNode()) {
    if (node.nodeType === 3) return false;
    if (NOT_INLINE_TEXT.test(node.tagName) || !/^(?:inline|contents)$/.test(view.getComputedStyle(node).display)) return false;
  }
  return true;
}

// The strings of words the subject shows: text nodes that continue one another
// are one string, so a word styled in parts ("Sear" and a bolded "ch") is read
// whole. SVG text never wraps and is read node by node.
function textRuns(nodes, doc) {
  const view = doc.defaultView;
  const runs = [];
  nodes.forEach((node, index) => {
    const previous = nodes[index - 1];
    const joins = previous && node.parentElement.namespaceURI !== SVG_NAMESPACE && previous.parentElement.namespaceURI !== SVG_NAMESPACE
      && continuesFlow(previous, node, doc, view);
    if (joins) runs[runs.length - 1].push(node);
    else runs.push([node]);
  });
  return runs;
}

// Every word of `runs` that the page lays out, with whether a line split it
// and whether it was too wide for its room. `key` names the word by its place
// in the text, so two readings of the same page can be compared.
function readWords(runs, doc, isBoundary) {
  const view = doc.defaultView;
  const words = [];
  runs.forEach((nodes, runIndex) => {
    const text = nodes.map((node) => node.data).join("");
    // Where each node's text sits in the joined string, to turn an index back into a place in a node.
    const segments = [];
    let offset = 0;
    for (const node of nodes) {
      segments.push({ node, start: offset, end: offset + node.data.length });
      offset += node.data.length;
    }
    const placeOf = (index, atEnd) => {
      const segment = segments.find((entry) => (atEnd ? index > entry.start && index <= entry.end : index >= entry.start && index < entry.end)) || segments[segments.length - 1];
      return [segment.node, index - segment.start];
    };
    const rangeOf = (start, end) => {
      const range = doc.createRange();
      range.setStart(...placeOf(start, false));
      range.setEnd(...placeOf(end, true));
      return [...range.getClientRects()].filter((rect) => rect.width > 0 && rect.height > 0);
    };
    for (const run of text.matchAll(/\S+/g)) {
      let excused = null;
      for (const match of run[0].matchAll(WORD_SEPARATORS)) {
        const word = match[0];
        if (word.length < WORD_MIN_LENGTH || !/[\p{L}\p{N}]/u.test(word)) continue;
        const start = run.index + match.index;
        const key = `${runIndex}:${start}`;
        const owner = placeOf(start, false)[0].parentElement;
        const style = view.getComputedStyle(owner);
        // Text that cannot split (one line, SVG) or may break anywhere by design
        // (hyphenated by the page, written without spaces) is read as whole.
        const unbreakable = owner.namespaceURI === SVG_NAMESPACE || style.hyphens === "auto" || /^(?:nowrap|pre)$/.test(style.whiteSpace);
        if (unbreakable || UNSPACED_SCRIPT.test(word)) {
          words.push({ key, word, split: false, overlong: false });
          continue;
        }
        const rects = rangeOf(start, start + word.length);
        if (rects.length === 0) continue;
        const lines = [];
        for (const rect of rects) if (!lines.some((top) => Math.abs(top - rect.top) <= rect.height / 2)) lines.push(rect.top);
        const split = lines.length > 1;
        if (split && excused === null) {
          const runWidth = rangeOf(run.index, run.index + run[0].length).reduce((sum, rect) => sum + rect.width, 0);
          excused = runWidth > inlineRoomOf(owner, view, isBoundary) + LAYOUT_SLACK_PX;
        }
        words.push({ key, word, split, overlong: split && excused });
      }
    }
  });
  return words;
}

// The facts the natural reading keeps: how many words were read, and the ones
// a line split that had room to stay whole.
function wordsFacts(words) {
  return { read: words.length, split: words.filter((entry) => entry.split && !entry.overlong).map((entry) => entry.word), overlong: words.filter((entry) => entry.overlong).length };
}

function wordsCheck(facts) {
  const { read, split, overlong } = facts.words;
  if (read === 0) return { id: "words", verdict: "na", reason: "no-text" };
  if (split.length === 0) return { id: "words", verdict: "pass", value: { words: read, overlong } };
  return { id: "words", verdict: "fail", reason: "split-word", value: { words: read, split: split.length, overlong, sample: cutLabel(split[0]) } };
}

// The rows the squeezed reading applies to: each parent of an outermost
// element the story mounted (harness wrappers are looked through), grouped,
// with the roots that sit in it.
function squeezeRows(containers, doc) {
  const view = doc.defaultView;
  const rows = new Map();
  const visit = (parent) => {
    for (const child of parent.children) {
      if (child.matches(HARNESS_PANEL_SELECTOR) || child.matches(NOT_EXPOSED_SELECTOR)) continue;
      const style = view.getComputedStyle(child);
      if (style.display === "none") continue;
      if (isHarnessChrome(child) || child.hasAttribute("data-preview-sheet") || style.display === "contents") { visit(child); continue; }
      if (style.position === "absolute" || style.position === "fixed" || !child.getClientRects().length) continue;
      let host = child.parentElement;
      while (host && view.getComputedStyle(host).display === "contents") host = host.parentElement;
      rows.set(host, [...(rows.get(host) || []), child]);
    }
  };
  for (const container of containers) visit(container);
  return rows;
}

// Consumers put a component in a toolbar, a button group or a keys bar: a row
// where other items take room, so every item gets less than it asks for and
// shrinks to the least its content allows. A component that lets its words
// break (`overflow-wrap: anywhere` lowers an item's least width to one
// character) is then shown as "Es/c". The squeezed reading renders the subject
// that way: each row of the subject becomes a flex row, as wide as its items
// want, in which an inert spacer takes the rest of what they would be left
// short of (so they get SQUEEZE_RATIO of it), the words are read, and the page
// is put back. (The row is as wide as a real bar is, so `max-inline-size: 100%`
// does not cap an item at the squeeze.) Only a word
// whole in the natural layout and split now is charged; a word that already
// broke there (too long for its room, or reported by the natural reading) is
// not charged twice. The reading is stated by `environment.squeeze`. `natural`
// is the natural reading (buildFixtureChecks output); a subject with no text,
// or none that is laid out in a row, still answers, with `na`.
const SQUEEZED_STYLE = [["display", "flex"], ["flex-direction", "row"], ["flex-wrap", "nowrap"], ["align-items", "flex-start"], ["justify-content", "flex-start"], ["max-width", "none"], ["min-width", "0"]];
const SQUEEZE_SPACER_CLASS = "rcl-preview-squeeze-spacer";

export function readUnderSqueeze({ containers, owned = false, doc, environment, natural }) {
  const stage = containers.filter(Boolean);
  const squeezeEnvironment = { ...environment, squeeze: true };
  const answer = (check) => ({ schema: FIXTURE_CHECKS_SCHEMA, reading: "squeeze", subject: natural.subject, typography: null, checks: [check], environment: squeezeEnvironment });
  const isBoundary = (element) => stage.includes(element);
  const runs = textRuns(readableTextNodes(stage, doc, owned), doc);
  if (runs.length === 0) return answer({ id: "words", verdict: "na", reason: "no-text" });
  const rows = squeezeRows(stage, doc);
  if (rows.size === 0) return answer({ id: "words", verdict: "na", reason: "no-row" });
  const before = readWords(runs, doc, isBoundary);
  const broken = new Set(before.filter((entry) => entry.split).map((entry) => entry.key));
  const saved = [...rows.keys()].map((host) => [host, host.getAttribute("style")]);
  const spacers = [];
  let after;
  try {
    for (const [host, items] of rows) {
      const wanted = items.reduce((sum, item) => sum + item.getBoundingClientRect().width, 0);
      const spacerWidth = Math.max(1, Math.round(wanted * (1 - SQUEEZE_RATIO)));
      for (const [property, value] of SQUEEZED_STYLE) host.style.setProperty(property, value, "important");
      host.style.setProperty("width", `${Math.round(wanted)}px`, "important");
      const spacer = doc.createElement("div");
      spacer.className = SQUEEZE_SPACER_CLASS;
      spacer.setAttribute("aria-hidden", "true");
      spacer.style.cssText = `flex:none;order:-1;width:${spacerWidth}px;height:1px`;
      host.appendChild(spacer);
      spacers.push(spacer);
    }
    after = readWords(runs, doc, isBoundary);
  } finally {
    for (const spacer of spacers) spacer.remove();
    for (const [host, style] of saved) {
      if (style === null) host.removeAttribute("style");
      else host.setAttribute("style", style);
    }
  }
  const split = after.filter((entry) => entry.split && !broken.has(entry.key)).map((entry) => entry.word);
  if (before.length === 0) return answer({ id: "words", verdict: "na", reason: "no-text" });
  if (split.length === 0) return answer({ id: "words", verdict: "pass", value: { words: before.length } });
  return answer({ id: "words", verdict: "fail", reason: "split-word", value: { words: before.length, split: split.length, sample: cutLabel(split[0]) } });
}

// ---------------------------------------------------------------------------
// Aliases: a declared claim that two options draw the same, tried.
// ---------------------------------------------------------------------------
// A story contract may declare that some options of an enum prop draw exactly
// as another (`aliases`: prop, options, sameAs). The claim is only refutable
// when two stories happen to render both options, so the harness renders the
// claim itself: the story is re-rendered with the prop set to `sameAs` and to
// each aliased option (everything else as the story has it), and what each
// draws (`drawnHash`) is compared. A claim that holds reads `pass`; one the
// drawings contradict reads `fail`; one that could not be tried (a render that
// threw, a component that does not draw the same twice) reads `unmeasured`.
// Each aliased option has a reading of its own, stating `environment.alias`.
export const ALIAS_CHECK_IDS = ["alias"];
// Aliased options tried per story; the rest are left unread, never passed.
const ALIAS_PROBE_LIMIT = 24;

// `{ "a.b": value }` as the nested override the story's props merge takes.
const overrideAt = (path, value) => String(path).split(".").reduceRight((inner, key) => ({ [key]: inner }), value);

// An option is a string in the contract; the prop may be a number or a boolean.
const likeCurrent = (option, current) => (typeof current === "number" ? Number(option) : typeof current === "boolean" ? option === "true" : option);

// `render(override)` re-renders the story with props merged over its own and
// `settle()` waits for layout to be final; `measure()` reads the subject's
// facts as the natural reading did; `current(path)` is the story's own value
// of a prop. The page is re-rendered as the story has it before returning.
export async function readAliasProbes({ aliases, render, settle, measure, current, environment, natural }) {
  const readings = [];
  const drawnWith = async (prop, option) => {
    render(overrideAt(prop, likeCurrent(option, current(prop))));
    await settle();
    return measure().drawnHash;
  };
  try {
    for (const alias of aliases) {
      const options = alias.options.slice(0, Math.max(0, ALIAS_PROBE_LIMIT - readings.length));
      if (options.length === 0) break;
      const answer = (option, check) => readings.push({
        schema: FIXTURE_CHECKS_SCHEMA,
        reading: "alias",
        subject: natural.subject,
        typography: null,
        checks: [check],
        environment: { ...environment, alias: { prop: alias.prop, option, sameAs: alias.sameAs } },
      });
      let target;
      let again;
      const drawn = new Map();
      try {
        target = await drawnWith(alias.prop, alias.sameAs);
        for (const option of options) drawn.set(option, await drawnWith(alias.prop, option));
        again = await drawnWith(alias.prop, alias.sameAs);
      } catch (_error) {
        for (const option of options) answer(option, { id: "alias", verdict: "unmeasured", reason: "render-failed" });
        continue;
      }
      for (const option of options) {
        if (target !== again) answer(option, { id: "alias", verdict: "unmeasured", reason: "unstable-render" });
        else {
          const same = drawn.get(option) === target;
          answer(option, { id: "alias", verdict: same ? "pass" : "fail", ...(same ? {} : { reason: "draws-differently" }), value: { prop: alias.prop, option, sameAs: alias.sameAs, drawnHash: drawn.get(option), sameAsHash: target } });
        }
      }
    }
  } finally {
    render({});
    await settle();
  }
  return readings;
}

// Theme bridge: the host posts {type:"rcl-theme-apply", themeId, tokens:
// {"--color-primary": "#..."}} and each token becomes a custom property on
// :root, so the component re-styles at once. Tokens from the previous theme are
// cleared first; keys without the "--" prefix are ignored. `applied(themeId)`
// runs after the tokens are in place.
export function installThemeBridge(win, applied) {
  let appliedTokens = [];
  win.addEventListener("message", (event) => {
    const data = event && event.data;
    if (!data || event.source !== win.parent || data.type !== "rcl-theme-apply") return;
    const root = win.document.documentElement;
    const tokens = data.tokens || {};
    const previous = appliedTokens;
    for (const key of previous) root.style.removeProperty(key);
    appliedTokens = [];
    for (const key of Object.keys(tokens)) {
      if (typeof key !== "string" || !key.startsWith("--") || typeof tokens[key] !== "string") continue;
      root.style.setProperty(key, tokens[key]);
      appliedTokens.push(key);
    }
    refreshTextScale(win.document, [...previous, ...appliedTokens].filter((key) => TEXT_TOKEN.test(key)));
    applied(data.themeId || "");
  });
}

// ---------------------------------------------------------------------------
// Measurement: one walk over the rendered subject.
// ---------------------------------------------------------------------------

const hasClass = (element, test) => [...(element.classList || [])].some(test);
const isHarnessChrome = (element) => hasClass(element, (name) => name.startsWith("rcl-preview-"));
const hasHiddenClass = (element) => hasClass(element, (name) => /(?:visually-hidden|sr-only)/i.test(name));
const isClippingOrScrolling = (overflow) => CLIPPING_OVERFLOW.test(overflow) || SCROLLING_OVERFLOW.test(overflow);
const isOutOfFlow = (style) => style.position === "absolute" || style.position === "fixed";

const directText = (element) => [...element.childNodes]
  .filter((node) => node.nodeType === 3)
  .map((node) => node.textContent || "")
  .join(" ")
  .replace(/\s+/g, " ")
  .trim();

// Words a person reads that CSS generates (::before/::after `content`), which
// no text node holds: a label painted this way is still text on the page.
// Glyphs with no letter or digit in them (a chevron, an icon-font codepoint)
// are decoration, not text.
function pseudoTextOf(element, view) {
  const parts = [];
  for (const pseudo of ["::before", "::after"]) {
    let style;
    try {
      style = view.getComputedStyle(element, pseudo);
    } catch (_error) {
      continue;
    }
    const content = style.content;
    if (!content || content === "none" || content === "normal" || style.display === "none" || style.visibility === "hidden") continue;
    const quoted = /^(["'])([\s\S]*)\1$/.exec(content);
    if (!quoted) continue;
    const text = quoted[2].replace(/\\(.)/g, "$1").replace(/\s+/g, " ").trim();
    if (/[\p{L}\p{N}]/u.test(text)) parts.push({ text, style });
  }
  return parts;
}

// Text a person reads that sits in a form control, not in a text node: an
// input's or textarea's value, a button input's caption, the selected option of
// a select, and a placeholder while the field is empty. Date and time inputs
// draw their own format text and are not read here. A password is drawn as
// bullets and measured as those.
const TEXT_FIELD_TYPES = /^(?:text|search|url|tel|email|password|number)$/;
const BUTTON_INPUT_TYPES = /^(?:button|submit|reset)$/;

function isTextField(element) {
  return element.tagName === "TEXTAREA" || (element.tagName === "INPUT" && TEXT_FIELD_TYPES.test((element.type || "text").toLowerCase()));
}

// The words a control draws as its own content, or "".
function controlTextOf(element) {
  const flat = (text) => String(text || "").replace(/\s+/g, " ").trim();
  if (element.tagName === "SELECT") {
    const option = element.selectedOptions && element.selectedOptions[0];
    return option ? flat(option.label || option.text) : "";
  }
  if (element.tagName === "INPUT" && BUTTON_INPUT_TYPES.test((element.type || "").toLowerCase())) return flat(element.value);
  if (!isTextField(element)) return "";
  return element.type === "password" ? "\u2022".repeat(element.value.length) : flat(element.value);
}

// The placeholder, drawn in its own colour, while the field has no value.
function placeholderTextOf(element, view) {
  if (!isTextField(element) || element.value) return [];
  const text = (element.getAttribute("placeholder") || "").replace(/\s+/g, " ").trim();
  if (!text) return [];
  try {
    return [{ text, style: view.getComputedStyle(element, "::placeholder") }];
  } catch (_error) {
    return [];
  }
}

// The box a control draws its text in: inside its border and padding.
function controlTextRect(rect, style) {
  const inset = (side) => (Number.parseFloat(style[`border${side}Width`]) || 0) + (Number.parseFloat(style[`padding${side}`]) || 0);
  const box = { left: rect.left + inset("Left"), top: rect.top + inset("Top"), right: rect.right - inset("Right"), bottom: rect.bottom - inset("Bottom") };
  if (box.right - box.left < 1 || box.bottom - box.top < 1) return null;
  return { ...box, probeX: (box.left + box.right) / 2, probeY: (box.top + box.bottom) / 2 };
}

// An element hidden from sight whatever its class: the visually-hidden
// pattern (out of flow, a clip rectangle or inset clip-path of nothing, or a
// 1px overflow-hidden box) and its inline-style equivalents.
function hidesItself(element, style, rect) {
  if (hasHiddenClass(element)) return true;
  if (/^inset\((?:50|100)%\)$/.test(style.clipPath)) return true;
  if (!isOutOfFlow(style)) return false;
  const clip = CLIP_RECT.exec(style.clip);
  if (clip && (Number(clip[2]) - Number(clip[4]) <= LAYOUT_SLACK_PX || Number(clip[3]) - Number(clip[1]) <= LAYOUT_SLACK_PX)) return true;
  return CLIPPING_OVERFLOW.test(style.overflowX) && CLIPPING_OVERFLOW.test(style.overflowY)
    && rect.width <= LAYOUT_SLACK_PX && rect.height <= LAYOUT_SLACK_PX;
}

// A fingerprint of what the subject rendered, for telling two stories that draw
// the same DOM apart from two that do not. It serializes the subject roots
// (tag, sorted attributes, text, the live value of form fields) and hashes the
// result. Ids and the attributes that point at them are renumbered by order of
// first appearance, so generated ids (React useId) never make equal DOM differ;
// data-rcl-* marks and the contents of <script> and <style> never count.
const ID_REFERENCES = new Set(["for", "aria-labelledby", "aria-describedby", "aria-controls", "aria-owns", "aria-activedescendant", "aria-details", "aria-errormessage", "list", "form", "headers", "popovertarget"]);
const UNFINGERPRINTED_TAGS = /^(?:script|style|noscript|template)$/i;
const FINGERPRINT_ATTRIBUTE_SKIPPED = /^data-rcl-/;

function hashText(text) {
  let a = 0x811c9dc5;
  let b = 0x01000193 ^ text.length;
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index);
    a = Math.imul(a ^ code, 0x01000193) >>> 0;
    b = Math.imul(b ^ (code + index), 0x85ebca6b) >>> 0;
    b ^= b >>> 13;
  }
  return a.toString(16).padStart(8, "0") + (b >>> 0).toString(16).padStart(8, "0");
}

function domFingerprint(roots) {
  if (roots.length === 0) return "";
  const ordinals = new Map();
  const ordinal = (id) => {
    if (!ordinals.has(id)) ordinals.set(id, ordinals.size + 1);
    return ordinals.get(id);
  };
  const parts = [];
  const visit = (node) => {
    if (node.nodeType === 3) {
      const text = (node.textContent || "").replace(/\s+/g, " ").trim();
      if (text) parts.push(`#${text}`);
      return;
    }
    if (node.nodeType !== 1 || UNFINGERPRINTED_TAGS.test(node.tagName)) return;
    const attributes = [...node.attributes]
      .filter((attribute) => !FINGERPRINT_ATTRIBUTE_SKIPPED.test(attribute.name))
      .map((attribute) => {
        const { name, value } = attribute;
        if (name === "id") return `id=@${ordinal(value)}`;
        if (ID_REFERENCES.has(name)) return `${name}=${value.split(/\s+/).filter(Boolean).map((id) => `@${ordinal(id)}`).join(" ")}`;
        return `${name}=${value}`;
      });
    if (/^(?:input|textarea|select)$/i.test(node.tagName)) attributes.push(`value=${node.value}`, `checked=${Boolean(node.checked)}`);
    parts.push(`<${node.tagName.toLowerCase()} ${attributes.sort().join(" ")}`);
    for (const child of node.childNodes) visit(child);
    parts.push(">");
  };
  for (const root of roots) visit(root);
  return hashText(parts.join("\n"));
}

// What is drawn, not what is in the DOM: the box, paint and text style of every
// painted node, in document order, relative to the subject's top-left. Two
// stories whose DOM differs only in attributes nothing paints (a data-tone, an
// aria-live region, a class with no rule) draw the same thing and share this
// hash; a story that changes a colour, a size, a word or a box does not. This
// is the equivalence for "twins" and for `inert` args; `domHash` stays the
// stricter structural evidence.
const DRAWN_BOX_STYLE = ["backgroundColor", "backgroundImage", "boxShadow", "outlineStyle", "outlineWidth", "outlineColor", "borderRadius", "opacity",
  ...["Top", "Right", "Bottom", "Left"].flatMap((side) => [`border${side}Width`, `border${side}Style`, `border${side}Color`])];
const DRAWN_TEXT_STYLE = ["color", "fontFamily", "fontSize", "fontWeight", "fontStyle", "textDecorationLine", "textTransform", "letterSpacing"];

// What an SVG draws: its geometry and paint, not its markup. Two icons are the
// same drawing when their shapes, view box, transforms, paint and words are the
// same; attributes nothing paints (class, data-*, aria-*, ids, a <title>) are
// not part of it, and ids are renumbered by first appearance so generated ones
// never make equal icons differ. A `<use>` is followed to the element it
// draws, so a sprite's icons are told apart by their shapes. The transform
// chain is the nesting itself: each element carries its own transform inside
// its parents'.
const SVG_GEOMETRY_ATTRIBUTES = ["viewBox", "preserveAspectRatio", "x", "y", "width", "height", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "d", "points", "pathLength", "transform", "gradientTransform", "patternTransform", "gradientUnits", "offset", "refX", "refY", "markerWidth", "markerHeight", "dx", "dy", "textLength"];
const SVG_PAINT_STYLE = ["fill", "fillOpacity", "fillRule", "stroke", "strokeWidth", "strokeOpacity", "strokeLinecap", "strokeLinejoin", "strokeDasharray", "strokeDashoffset", "opacity", "clipPath", "mask", "filter", "stopColor", "stopOpacity", "visibility", "fontFamily", "fontSize", "fontWeight", "textAnchor"];
const SVG_NON_DRAWING = /^(?:title|desc|metadata|script|style)$/i;
const SVG_FOLLOW_DEPTH = 8;

function svgFingerprint(svg, doc) {
  const view = doc.defaultView;
  const ordinals = new Map();
  const ordinal = (id) => {
    if (!ordinals.has(id)) ordinals.set(id, ordinals.size + 1);
    return ordinals.get(id);
  };
  const renumbered = (value) => value.replace(/#([^\s)"']+)/g, (_match, id) => `#@${ordinal(id)}`);
  const parts = [];
  const visit = (element, depth) => {
    if (depth > SVG_FOLLOW_DEPTH || SVG_NON_DRAWING.test(element.localName)) return;
    const style = view.getComputedStyle(element);
    const attributes = SVG_GEOMETRY_ATTRIBUTES.filter((name) => element.hasAttribute(name)).map((name) => `${name}=${element.getAttribute(name).replace(/\s+/g, " ").trim()}`);
    for (const name of SVG_PAINT_STYLE) attributes.push(`${name}=${renumbered(String(style[name] || ""))}`);
    if (element.id) attributes.push(`id=@${ordinal(element.id)}`);
    const href = element.getAttribute("href") || element.getAttribute("xlink:href") || "";
    if (href) attributes.push(`href=${renumbered(href)}`);
    parts.push(`<${element.localName} ${attributes.join(" ")}`);
    for (const child of element.childNodes) {
      if (child.nodeType === 3 && child.data.trim()) parts.push(`#${child.data.replace(/\s+/g, " ").trim()}`);
      else if (child.nodeType === 1) visit(child, depth);
    }
    if (element.localName === "use" && href.startsWith("#")) {
      const target = doc.getElementById(href.slice(1));
      if (target) visit(target, depth + 1);
    }
    parts.push(">");
  };
  visit(svg, 0);
  return parts.join("\n");
}

// One painted node's drawn description, minus its position. `words` is every
// text the node draws: its own text, the control value, generated content.
function drawnKey(tagName, style, words, content = "") {
  const box = DRAWN_BOX_STYLE.map((name) => style[name]).join(",");
  const text = words.length === 0 ? "" : `|${words.join("\u241f")}|${DRAWN_TEXT_STYLE.map((name) => style[name]).join(",")}`;
  return `${PAINTED_TAGS.test(tagName) ? tagName : ""}|${box}${text}${content ? `|${content}` : ""}`;
}

// What an element draws that no style or text carries: an SVG's shapes, an
// image's source.
function drawnContent(element, doc) {
  if (element.namespaceURI === SVG_NAMESPACE && element.localName === "svg" && !element.ownerSVGElement) return svgFingerprint(element, doc);
  if (element.tagName === "IMG") return `src=${element.currentSrc || element.getAttribute("src") || ""}`;
  return "";
}

// `entries` are {rect, key} for each painted node; `origin` is the subject's
// top-left. "" when nothing was painted.
function drawnFingerprint(entries, origin) {
  if (entries.length === 0) return "";
  const at = (value, base) => Math.round(value - base);
  return hashText(entries
    .map(({ rect, key }) => `${at(rect.left, origin.left)},${at(rect.top, origin.top)},${Math.round(rect.width)},${Math.round(rect.height)}${key}`)
    .join("\n"));
}

const emptyFacts = () => ({
  measured: false,
  painted: { paintedNodes: 0, renderedWidth: 0, renderedHeight: 0, renderedX: 0, renderedY: 0 },
  targets: { total: 0, small: 0, min: null, boxes: [] },
  textCount: 0,
  textEligible: 0,
  exemptDisabled: 0,
  text: [],
  typography: null,
  clipped: [],
  spillX: 0,
  spillSample: "",
  // How far the subject reaches past the viewport; null unless the reading
  // states a viewport width (see readAtWidths), where it is the point.
  viewportSpillX: null,
  viewportSample: "",
  context: null,
  domHash: "",
  drawnHash: "",
  // The words of the subject's own text that a line split (see readWords).
  words: { read: 0, split: [], overlong: 0 },
});

// Picks `limit` items spread across the whole list, so a long fixture is
// judged by its tail as well as its head.
const sampleEvenly = (items, limit) => (items.length <= limit
  ? items
  : Array.from({ length: limit }, (_, index) => items[Math.floor((index * items.length) / limit)]));

// WCAG 1.4.3 exempts text that is "part of an inactive user interface
// component". That is the control's own text, its label, and the text that
// names it, and nothing else on the page: a paragraph in a disabled fieldset or
// an aria-disabled container is still read by everyone. So exempt only text
// inside a control that is inactive (disabled itself, disabled by its fieldset,
// or aria-disabled itself or by a container), a <label> whose control is
// inactive, and an inactive control's aria-labelledby targets. aria-describedby
// is help text, not part of the control, and is judged.
const CONTROL_SELECTOR = `${NATIVE_INTERACTIVE_SELECTOR}, option, [role='checkbox'], [role='radio'], [role='switch'], [role='menuitem'], [role='option'], [role='textbox'], [role='combobox'], [role='slider'], [role='spinbutton']`;

function inactiveControlTest(doc) {
  const inactive = (control) => {
    if (!control || control.nodeType !== 1) return false;
    return control.matches(":disabled") || Boolean(control.closest(DISABLED_SELECTOR));
  };
  const named = new Set();
  for (const control of doc.querySelectorAll("[aria-labelledby]")) {
    if (!inactive(control)) continue;
    for (const id of (control.getAttribute("aria-labelledby") || "").split(/\s+/)) {
      const target = id ? doc.getElementById(id) : null;
      if (target) named.add(target);
    }
  }
  return (element) => {
    if (inactive(element.closest(CONTROL_SELECTOR))) return true;
    const label = element.closest("label");
    if (label && inactive(label.control)) return true;
    for (let node = element; node && node.nodeType === 1; node = node.parentElement) {
      if (named.has(node)) return true;
    }
    return false;
  };
}

// Whether an element is part of the subject component: it is, or sits under,
// something the subject's own source created. `isBoundary` stops the climb at
// the harness's own roots. A story's wrapper is never owned, so what it paints
// stands outside; whatever the story passes into the component is inside it.
function ownershipTest(view, isBoundary) {
  const registry = view[OWNED_PROPS_REGISTRY];
  const fiberOwned = (element) => {
    if (!registry) return false;
    const key = Object.keys(element).find((name) => REACT_FIBER_KEY.test(name));
    for (let fiber = key ? element[key] : null; fiber; fiber = fiber.return) {
      if (fiber.memoizedProps && registry.has(fiber.memoizedProps)) return true;
    }
    return false;
  };
  const own = new Map();
  const directlyOwned = (element) => {
    if (!own.has(element)) own.set(element, element.hasAttribute(OWNED_ATTRIBUTE) || fiberOwned(element));
    return own.get(element);
  };
  const inside = new Map();
  const isInside = (element) => {
    if (!inside.has(element)) {
      const parent = element.parentElement;
      inside.set(element, directlyOwned(element) || Boolean(parent && !isBoundary(element) && isInside(parent)));
    }
    return inside.get(element);
  };
  return { directlyOwned, isInside };
}

// Reads the rendered subject once and returns plain facts. No verdicts are
// decided here; `buildFixtureChecks` owns every threshold. The subject is the
// stage plus, when given, the portal layer root: dialogs, popovers and
// tooltips render there rather than in the stage. `context` is `{ owned, host }`:
// whether the asset's own elements (see OWNED_ATTRIBUTE) are to be told from
// the story around them, and the declared required host element, which lets the walk tell the component from
// whatever it was wrapped in, or `{ direct: true }` when the harness itself mounted the bare
// component, so there is no authored wrapper to find. Nothing is mutated.
export function measureStage(stage, doc, layerRoot = null, context = null) {
  const facts = emptyFacts();
  if (!stage) return facts;
  facts.measured = true;
  const view = doc.defaultView;
  const layer = layerRoot && layerRoot !== stage && !stage.contains(layerRoot) && !layerRoot.contains(stage) ? layerRoot : null;
  const isBoundary = (element) => element === stage || element === layer;
  const inSubject = (element) => stage.contains(element) || Boolean(layer && layer.contains(element));
  const colours = new Map();
  const parse = (value) => {
    if (!colours.has(value)) colours.set(value, parseCssColor(value, doc));
    return colours.get(value);
  };

  // Per element: computed style, box, and what its ancestors do to it. The
  // opacity is the product down the chain (a faded card fades its text), and
  // a visually hidden ancestor hides everything inside it.
  const entries = new Map();
  const entryOf = (element) => {
    if (entries.has(element)) return entries.get(element);
    let entry = { style: null, rect: null, opacity: 1, ownOpacity: 1, concealed: false };
    if (!isBoundary(element) && element.parentElement) {
      const above = entryOf(element.parentElement);
      const style = view.getComputedStyle(element);
      const rect = element.getBoundingClientRect();
      const own = Number.parseFloat(style.opacity);
      const ownOpacity = Number.isFinite(own) ? own : 1;
      entry = {
        style,
        rect,
        ownOpacity,
        opacity: above.opacity * ownOpacity,
        concealed: above.concealed || hidesItself(element, style, rect),
      };
    }
    entries.set(element, entry);
    return entry;
  };

  // A node that takes part in layout and is visible: the subject candidates.
  const boxes = new Map();
  const renderedBox = (element) => {
    if (boxes.has(element)) return boxes.get(element);
    let box = null;
    if (!NON_RENDERING_TAGS.test(element.tagName) && !element.closest("[data-preview-readiness-marker]")) {
      const { style, rect, opacity, concealed } = entryOf(element);
      if (!concealed && style.display !== "none" && style.visibility !== "hidden" && opacity >= MIN_VISIBLE_OPACITY
        && rect.width >= 1 && rect.height >= 1) box = { style, rect, opacity };
    }
    boxes.set(element, box);
    return box;
  };
  const exposed = (element) => !element.closest(NOT_EXPOSED_SELECTOR);

  // The subject roots are the outermost rendered elements the story mounted:
  // harness wrappers are looked through, harness panels are not the subject.
  // Containment is judged against them.
  const isWrapper = (element) => isBoundary(element)
    || isHarnessChrome(element)
    || element.hasAttribute("data-preview-sheet")
    || view.getComputedStyle(element).display === "contents";
  const expandRoots = (element) => [...element.children].flatMap((child) => {
    if (child.matches(HARNESS_PANEL_SELECTOR)) return [];
    if (isWrapper(child)) return expandRoots(child);
    return renderedBox(child) && exposed(child) ? [child] : [];
  });
  const roots = [...expandRoots(stage), ...(layer ? expandRoots(layer) : [])];
  facts.domHash = domFingerprint(roots);
  const rootClips = new Map(roots.map((root) => [root, isClippingOrScrolling(renderedBox(root).style.overflowX)]));
  // In a reading at a viewport width the subject must fit that width: anything
  // the component paints that straddles the screen's edge is cut off or scrolls
  // the page sideways, however well its own content is contained. It is judged
  // per painted element in the walk below, and the root and the offender are
  // named so the author can act on it.
  const viewportReading = Boolean(readEnvironment(doc).width);
  if (viewportReading) facts.viewportSpillX = 0;

  // A component may be transparent and inherit the harness surface, so the
  // walk runs past the stage to the surface a person actually sees. A
  // background image decides the colour only when the component owns it.
  const backgroundLayers = (element) => {
    const layers = [];
    for (let current = element; current; current = current.parentElement) {
      const style = view.getComputedStyle(current);
      const harness = !inSubject(current) || isBoundary(current) || isHarnessChrome(current);
      layers.push({
        element: current,
        color: style.backgroundColor,
        image: !harness && style.backgroundImage !== "none",
        opacity: inSubject(current) ? entryOf(current).ownOpacity : 1,
      });
    }
    return layers;
  };
  let left = Infinity, top = Infinity, right = -Infinity, bottom = -Infinity;
  // An out-of-flow layer that covers the viewport or the stage and has nothing
  // of its own to read is a backdrop scrim: it is painted, but it is part of
  // the overlay, neither the component's size nor context the story added. It
  // sets the subject box only when nothing else does. One predicate serves the
  // size and the context measures.
  let scrim = null;
  const stageRect = stage.getBoundingClientRect();
  const covers = (rect, width, height) => width > 0 && height > 0 && rect.width >= width - LAYOUT_SLACK_PX && rect.height >= height - LAYOUT_SLACK_PX;
  const isScrim = (element, style, rect, text) => isOutOfFlow(style) && !text && !PAINTED_TAGS.test(element.tagName)
    && (covers(rect, view.innerWidth, view.innerHeight) || covers(rect, stageRect.width, stageRect.height));
  // Straddling the screen's edge, and not hidden there by an ancestor that clips
  // or scrolls it (a carousel track, a scrolling table wrapper, a text field).
  // Wholly off-screen things (a closed drawer, a skip link) are not cut off,
  // they are not shown. A fixed element ignores its ancestors' clipping, and a
  // viewport-covering overlay does not count as a clipper: a dialog wider than
  // the screen inside a scrolling scrim is still cut off.
  const cutByViewport = (element, style, rect) => {
    if (!(rect.right > view.innerWidth + LAYOUT_SLACK_PX || rect.left < -LAYOUT_SLACK_PX)) return false;
    if (rect.right <= 0 || rect.left >= view.innerWidth) return false;
    if (style.position === "fixed") return true;
    for (let ancestor = element.parentElement; ancestor && !isBoundary(ancestor); ancestor = ancestor.parentElement) {
      const ancestorBox = renderedBox(ancestor);
      const ancestorStyle = ancestorBox ? ancestorBox.style : view.getComputedStyle(ancestor);
      if (!isClippingOrScrolling(ancestorStyle.overflowX)) continue;
      if (ancestorBox && isScrim(ancestor, ancestorStyle, ancestorBox.rect, "")) continue;
      return false;
    }
    return true;
  };
  const candidates = [];
  const drawn = [];
  const isInactive = inactiveControlTest(doc);
  const walked = [...stage.querySelectorAll("*"), ...(layer ? layer.querySelectorAll("*") : [])];
  // Things that paint a backdrop of their own (images, canvases, any element
  // with a background), found once. A caption over a photo has the page for a
  // background layer but not for a backdrop.
  const paintsBackdrop = (element) => {
    if (BACKDROP_TAGS.test(element.tagName)) return true;
    const style = view.getComputedStyle(element);
    const colour = parse(style.backgroundColor);
    return style.backgroundImage !== "none" || Boolean(colour && colour.a > 0);
  };
  const painters = walked
    .filter((element) => !isHarnessChrome(element) && !element.closest(`${HARNESS_PANEL_SELECTOR}, [data-preview-readiness-marker]`)
      && renderedBox(element) && paintsBackdrop(element))
    .map((element) => ({ element, rect: renderedBox(element).rect }));
  // True when something other than an ancestor is painted under the text: it
  // sits inside the layer the background resolved to, covers the text's probe
  // point, and comes before the text in document order (so it is painted
  // first). Geometry and tree position decide this, not hit testing, so
  // pointer-events:none images count. z-index reordering is not modelled.
  const backdropBehind = (element, textRect, through) => painters.some(({ element: behind, rect }) => {
    if (behind === element || behind.contains(element) || !through.element.contains(behind)) return false;
    if (!(behind.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING)) return false;
    return textRect.probeX >= rect.left && textRect.probeX <= rect.right && textRect.probeY >= rect.top && textRect.probeY <= rect.bottom;
  });
  // The asset's own elements, and what stands outside them: text or painted
  // boxes belonging to neither the component nor the declared host are page
  // chrome the fixture wrapped it in.
  const ownership = ownershipTest(view, isBoundary);
  // An owned element counts wherever it is: a placeholder with no size or a
  // hidden panel still proves the component rendered something of its own.
  const subjects = context && context.owned
    ? walked.filter((element) => !isHarnessChrome(element) && !element.closest(HARNESS_PANEL_SELECTOR) && ownership.directlyOwned(element)).length
    : 0;
  const hostSelector = context && context.host ? `${context.host}, [role="${context.host}"]` : null;
  if (context && context.owned) facts.context = { direct: false, subjects, outsideText: 0, outsideBoxes: 0, sample: [] };
  else if (context && context.direct) facts.context = { direct: true, subjects: 0, outsideText: 0, outsideBoxes: 0, sample: [] };
  for (const element of walked) {
    if (isHarnessChrome(element) || element.closest(HARNESS_PANEL_SELECTOR)) continue;
    const box = renderedBox(element);
    if (!box) continue;
    const { style, rect } = box;
    const control = controlTextOf(element);
    const text = control || directText(element);
    const placeholder = placeholderTextOf(element, view);
    const pseudoText = [...pseudoTextOf(element, view), ...placeholder];

    // Painted bounds count every rendered node, including decorative
    // aria-hidden media: an icon-only fixture still paints something.
    const painted = (style.backgroundColor && style.backgroundColor !== "rgba(0, 0, 0, 0)")
      || style.backgroundImage !== "none"
      || style.boxShadow !== "none"
      || (style.outlineStyle !== "none" && Number.parseFloat(style.outlineWidth) > 0)
      || ["borderTopWidth", "borderRightWidth", "borderBottomWidth", "borderLeftWidth"].some((key) => Number.parseFloat(style[key]) > 0)
      || text.length > 0
      || pseudoText.length > 0
      || PAINTED_TAGS.test(element.tagName);
    if (painted && facts.context && subjects > 0
      && !isScrim(element, style, rect, text)
      && !ownership.isInside(element)
      && !(hostSelector && element.matches(hostSelector))) {
      if (text || pseudoText.length > 0) {
        facts.context.outsideText += 1;
        if (facts.context.sample.length < MAX_CONTEXT_SAMPLES) facts.context.sample.push(cutLabel(text || pseudoText[0].text));
      } else {
        facts.context.outsideBoxes += 1;
      }
    }
    if (painted) {
      facts.painted.paintedNodes += 1;
      drawn.push({ rect, key: drawnKey(element.tagName, style, [text, ...pseudoText.map((part) => part.text)].filter(Boolean), drawnContent(element, doc)) });
      if (isScrim(element, style, rect, text)) {
        scrim = scrim ? { ...scrim, left: Math.min(scrim.left, rect.left), top: Math.min(scrim.top, rect.top), right: Math.max(scrim.right, rect.right), bottom: Math.max(scrim.bottom, rect.bottom) } : { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom };
      } else {
        left = Math.min(left, rect.left); top = Math.min(top, rect.top);
        right = Math.max(right, rect.right); bottom = Math.max(bottom, rect.bottom);
        if (viewportReading && cutByViewport(element, style, rect)) {
          const spill = Math.max(rect.right - view.innerWidth, -rect.left);
          if (spill > facts.viewportSpillX) facts.viewportSample = describeNode(element);
          facts.viewportSpillX = Math.max(facts.viewportSpillX, spill);
        }
      }
    }

    if (!exposed(element)) continue;

    if (element.matches(INTERACTIVE_SELECTOR) && !(element.tagName === "A" && style.display === "inline") && !isScrollRegion(element, style)) {
      // A checkbox or radio is operated through its label.
      const labelled = /^(checkbox|radio)$/.test(element.type || "") ? element.closest("label") : null;
      const targetRect = labelled && renderedBox(labelled) ? renderedBox(labelled).rect : rect;
      const smallest = Math.min(targetRect.width, targetRect.height);
      facts.targets.total += 1;
      if (targetRect.width < TOUCH_TARGET_PX - 0.5 || targetRect.height < TOUCH_TARGET_PX - 0.5) {
        facts.targets.small += 1;
        facts.targets.boxes.push({ x: targetRect.left, y: targetRect.top, width: targetRect.width, height: targetRect.height });
      }
      facts.targets.min = facts.targets.min === null ? smallest : Math.min(facts.targets.min, smallest);
    }

    const textRect = !text ? null : control ? controlTextRect(rect, style) : textRectOf(element, doc);
    const root = roots.find((candidate) => candidate.contains(element));
    if (root && !rootClips.get(root) && insideFlowOf(element, root, renderedBox, view)) {
      // A root's own box is the reference; only its text can reach past it.
      // An element that clips or scrolls its own overflow (an ellipsised label)
      // cannot show text past its box, so its box is as far as it reaches.
      const clipsItself = element !== root && isClippingOrScrolling(style.overflowX);
      const reach = clipsItself ? rect : element === root ? textRect : widenedBy(rect, textRect);
      const rootRect = renderedBox(root).rect;
      if (reach) {
        const spill = Math.max(reach.right - rootRect.right, rootRect.left - reach.left);
        if (spill > facts.spillX) facts.spillSample = describeNode(element);
        facts.spillX = Math.max(facts.spillX, spill);
      }
    }

    // Generated words are judged for contrast like any other text, against the
    // element's own backdrop and from where it sits.
    if (pseudoText.length > 0 && !isInactive(element)) {
      const probe = { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom, probeX: rect.left + rect.width / 2, probeY: rect.top + rect.height / 2 };
      for (const part of pseudoText) candidates.push({ element, box: { style: part.style }, label: cutLabel(part.text), textRect: probe });
    }
    // A placeholder is text a field cannot clip (it scrolls), so it counts as read text.
    if (placeholder.length > 0) facts.textCount += 1;
    if (!text) continue;
    facts.textCount += 1;
    const label = cutLabel(text);
    if (textRect && clippingAncestor(element, isBoundary, textRect, Number.parseFloat(style.fontSize) || 0, renderedBox, view)) facts.clipped.push({ sample: label });
    // Text of an inactive control (its label included) is exempt from contrast.
    if (textRect) {
      if (isInactive(element)) facts.exemptDisabled += 1;
      else candidates.push({ element, box, label, textRect });
    }
  }

  facts.textEligible = candidates.length;
  for (const { element, box, label, textRect } of sampleEvenly(candidates, MAX_TEXT_ELEMENTS)) {
    const { style } = box;
    const layers = backgroundLayers(element);
    // The painted text colour: -webkit-text-fill-color overrides `color`, and
    // text clipped to its own background has no colour of its own. Opacity is
    // applied while the backdrop is resolved, together with the background it
    // fades with.
    const fill = parse(style.webkitTextFillColor) || parse(style.color);
    const clipsBackground = style.webkitBackgroundClip === "text" || style.backgroundClip === "text";
    const resolved = fill ? resolvePixels(layers, fill, parse) : { text: null, reason: "text-not-solid" };
    let reason = resolved.reason || "";
    if (!reason && backdropBehind(element, textRect, resolved.through)) reason = "background-covered";
    if (!reason && (clipsBackground || fill.a === 0)) reason = "text-not-solid";
    const reading = {
      label,
      fontFamily: style.fontFamily,
      fontSize: style.fontSize,
      ratio: reason ? null : contrastRatio(resolved.text, resolved.background),
      reason,
      foreground: resolved.text ? formatColour(resolved.text) : fill ? formatColour(fill) : "",
      background: resolved.background ? formatColour(resolved.background) : "",
    };
    facts.text.push(reading);
    if (!facts.typography) facts.typography = { ...reading, color: style.color, backgroundStack: layers.map((entry) => entry.color) };
  }

  const painted = facts.painted;
  if (right < left && scrim) ({ left, top, right, bottom } = scrim);
  facts.drawnHash = drawnFingerprint(drawn, { left, top });
  facts.words = wordsFacts(readWords(textRuns(readableTextNodes([stage, layer].filter(Boolean), doc, Boolean(context && context.owned)), doc), doc, isBoundary));
  // Boxes are reported relative to the same origin as `renderedX/Y`, the
  // subject's top-left clamped to the page, so an overlay draws them where the
  // subject is painted. A subject that starts left of the page (RTL, negative
  // margins) therefore has boxes with negative coordinates, not shifted ones.
  const originX = painted.paintedNodes ? Math.max(0, left) : 0;
  const originY = painted.paintedNodes ? Math.max(0, top) : 0;
  facts.targets.boxes = facts.targets.boxes.slice(0, MAX_TARGET_BOXES).map((box) => ({
    x: Math.round(box.x - originX), y: Math.round(box.y - originY), width: Math.round(box.width), height: Math.round(box.height),
  }));
  painted.renderedWidth = painted.paintedNodes ? Math.round(right - left) : 0;
  painted.renderedHeight = painted.paintedNodes ? Math.round(bottom - top) : 0;
  painted.renderedX = painted.paintedNodes ? Math.max(0, Math.round(left)) : 0;
  painted.renderedY = painted.paintedNodes ? Math.max(0, Math.round(top)) : 0;
  return facts;
}

// A keyboard-focusable scroll area is operated by scrolling, not by tapping.
function isScrollRegion(element, style) {
  return !element.matches(NATIVE_INTERACTIVE_SELECTOR)
    && (SCROLLING_OVERFLOW.test(style.overflowX) || SCROLLING_OVERFLOW.test(style.overflowY));
}

// A short selector-ish name for an element, so a failing measurement can say
// which node caused it: its test id, id or first class, then a snippet of its
// own text.
function describeNode(element) {
  const testId = element.getAttribute("data-testid");
  const className = typeof element.className === "string" ? element.className.trim().split(/\s+/)[0] : "";
  const base = testId ? `[data-testid="${testId}"]` : element.id ? `${element.tagName.toLowerCase()}#${element.id}` : `${element.tagName.toLowerCase()}${className ? `.${className}` : ""}`;
  const text = directText(element);
  const name = cutLabel(base, NODE_NAME_LENGTH);
  return text ? `${name} "${cutLabel(text, NODE_TEXT_LENGTH)}"` : name;
}

// The one cut every quoted sample goes through (a contrast label, a clipped
// text, an outside text, a contain offender), so a shortened sample always
// says so: whitespace collapsed, cut on a word boundary when one falls in the
// back half of the allowance, and ended with an ellipsis that counts toward
// the length.
export function cutLabel(text, length = LABEL_LENGTH) {
  const flat = String(text).replace(/\s+/g, " ").trim();
  if (flat.length <= length) return flat;
  const room = flat.slice(0, length - 1);
  const boundary = room.lastIndexOf(" ");
  const kept = boundary >= (length - 1) / 2 ? room.slice(0, boundary) : room;
  return `${kept.trimEnd()}…`;
}

// The element's box widened by the text it lays out itself, so unwrapped text
// that overflows a box with no child element is still seen.
function widenedBy(rect, textRect) {
  if (!textRect) return rect;
  return { left: Math.min(rect.left, textRect.left), right: Math.max(rect.right, textRect.right) };
}

// Bounding box of the element's own text nodes (not its children's), plus a
// point that lies on its first line of text.
function textRectOf(element, doc) {
  let box = null;
  for (const node of element.childNodes) {
    if (node.nodeType !== 3 || !node.textContent.trim()) continue;
    const range = doc.createRange();
    range.selectNodeContents(node);
    const rect = range.getBoundingClientRect();
    if (rect.width < 1 || rect.height < 1) continue;
    const line = range.getClientRects()[0] || rect;
    box = box
      ? { ...box, left: Math.min(box.left, rect.left), top: Math.min(box.top, rect.top), right: Math.max(box.right, rect.right), bottom: Math.max(box.bottom, rect.bottom) }
      : { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom, probeX: line.left + line.width / 2, probeY: line.top + line.height / 2 };
  }
  return box;
}

// An element spills only if nothing between it and its root clips it or
// takes it out of flow: popovers, scrollers and carousels are by design.
function insideFlowOf(element, root, renderedBox, view) {
  for (let current = element; current && current !== root; current = current.parentElement) {
    const style = (renderedBox(current) || { style: view.getComputedStyle(current) }).style;
    if (isOutOfFlow(style)) return false;
    if (current !== element && isClippingOrScrolling(style.overflowX)) return false;
  }
  return true;
}

// True when the clipper is a carousel track showing part of a longer row, so
// the part shown is cut by design. A cut label is not excused by an unrelated
// sibling pushed out of the box (a long title shoving its badge away): both
// halves of the evidence are needed. Repetition: the node or an ancestor below
// the clipper has at least one other in-flow sibling of about the same width
// (slides are uniform; a title and its badge are not). Mechanism: something
// makes the row navigable, namely scroll snapping, a transformed track, or a
// clipper that has been scrolled programmatically.
function isTrackCutAt(element, clipper, renderedBox, view) {
  const similar = (a, b) => Math.abs(a.width - b.width) <= SLIDE_WIDTH_TOLERANCE * Math.max(a.width, b.width);
  const repeated = (node) => {
    const own = renderedBox(node);
    if (!own || !node.parentElement) return false;
    return [...node.parentElement.children].some((sibling) => {
      const box = sibling !== node && renderedBox(sibling);
      return box && !isOutOfFlow(box.style) && similar(box.rect, own.rect);
    });
  };
  let navigable = clipper.scrollLeft !== 0;
  let uniform = false;
  for (let node = element; node && node !== clipper; node = node.parentElement) {
    const style = view.getComputedStyle(node.parentElement);
    if ((style.scrollSnapType && style.scrollSnapType !== "none") || (style.transform && style.transform !== "none")) navigable = true;
    if (repeated(node)) uniform = true;
  }
  const clipperStyle = view.getComputedStyle(clipper);
  if (clipperStyle.scrollSnapType && clipperStyle.scrollSnapType !== "none") navigable = true;
  return uniform && navigable;
}

// The nearest ancestor (or the element itself) whose overflow cuts the text
// off without intent. Ellipsis and line-clamp are intentional truncation;
// scroll containers keep their content; text lying wholly outside the clip
// box is an off-screen slide, not a cut-off one. The walk stops at the
// stage/layer boundary: everything above is the harness, not the component.
function clippingAncestor(element, isBoundary, textRect, fontPx, renderedBox, view) {
  const stoppedAt = { x: false, y: false };
  for (let current = element; current && !isBoundary(current) && !(stoppedAt.x && stoppedAt.y); current = current.parentElement) {
    const style = view.getComputedStyle(current);
    if (style.display === "inline" || (current.clientWidth === 0 && current.clientHeight === 0)) continue;
    const box = current.getBoundingClientRect();
    const clip = {
      left: box.left + current.clientLeft,
      top: box.top + current.clientTop,
      right: box.left + current.clientLeft + current.clientWidth,
      bottom: box.top + current.clientTop + current.clientHeight,
    };
    const axes = [
      { axis: "x", overflow: style.overflowX, intentional: style.textOverflow === "ellipsis", start: "left", end: "right", other: ["top", "bottom"], slack: LAYOUT_SLACK_PX },
      { axis: "y", overflow: style.overflowY, intentional: hasLineClamp(style), start: "top", end: "bottom", other: ["left", "right"], slack: Math.max(LAYOUT_SLACK_PX, GLYPH_OVERHANG_EM * fontPx) },
    ];
    for (const { axis, overflow, intentional, start, end, other, slack } of axes) {
      if (stoppedAt[axis]) continue;
      if (SCROLLING_OVERFLOW.test(overflow)) { stoppedAt[axis] = true; continue; }
      if (!CLIPPING_OVERFLOW.test(overflow)) continue;
      stoppedAt[axis] = true;
      if (intentional) continue;
      const crossesEdge = textRect[end] > clip[end] + slack || textRect[start] < clip[start] - slack;
      const overlapsBox = textRect[end] > clip[start] && textRect[start] < clip[end]
        && textRect[other[1]] > clip[other[0]] && textRect[other[0]] < clip[other[1]];
      if (crossesEdge && overlapsBox && !(axis === "x" && isTrackCutAt(element, current, renderedBox, view))) return current;
    }
  }
  return null;
}

function hasLineClamp(style) {
  const value = style.webkitLineClamp || style.getPropertyValue("-webkit-line-clamp") || style.getPropertyValue("line-clamp");
  return Boolean(value) && value !== "none";
}

// ---------------------------------------------------------------------------
// Verdicts: facts in, `rcl-fixture-checks/v2` out.
// ---------------------------------------------------------------------------

function contrastCheck(facts) {
  // Inactive controls are exempt, so a fixture of only those has no text to
  // judge; the count says how much was set aside.
  if (facts.text.length === 0) return facts.exemptDisabled > 0
    ? { id: "contrast", verdict: "na", reason: "no-text", value: { exemptDisabled: facts.exemptDisabled } }
    : { id: "contrast", verdict: "na", reason: "no-text" };
  const readings = facts.text.filter((reading) => reading.ratio !== null && Number.isFinite(reading.ratio));
  if (readings.length === 0) {
    const unmeasured = { id: "contrast", verdict: "unmeasured", reason: facts.text[0].reason || "background-unresolved" };
    return facts.exemptDisabled > 0 ? { ...unmeasured, value: { exemptDisabled: facts.exemptDisabled } } : unmeasured;
  }
  const worst = readings.reduce((low, reading) => (reading.ratio < low.ratio ? reading : low));
  const verdict = worst.ratio >= CONTRAST_PASS ? "pass" : worst.ratio >= CONTRAST_WARN ? "warn" : "fail";
  const value = {
    ratio: Math.round(worst.ratio * 100) / 100,
    label: worst.label,
    foreground: worst.foreground,
    background: worst.background,
    pass: CONTRAST_PASS,
    warn: CONTRAST_WARN,
    sampled: facts.text.length,
    total: facts.textEligible,
  };
  if (facts.exemptDisabled > 0) value.exemptDisabled = facts.exemptDisabled;
  // Text over something unknowable was skipped, not passed.
  if (readings.length < facts.text.length) value.unresolved = facts.text.length - readings.length;
  return { id: "contrast", verdict, value };
}

// A fixture is the component itself, not the component inside something. Text
// or painted boxes outside the asset's own root (other than a declared required
// host) are the page chrome a story wrapped it in.
function contextCheck(facts) {
  if (!facts.context) return { id: "context", verdict: "na", reason: "not-a-component" };
  if (facts.context.direct) return { id: "context", verdict: "na", reason: "harness-mounted" };
  if (facts.context.subjects === 0) {
    // Painted content with none of it the component's own cannot be a fixture of
    // the component: the story wraps something else, or the component renders
    // no element of its own (it only delegates) so there is no root to hold the
    // wrapper's chrome apart from it. Never a pass.
    return facts.painted.paintedNodes > 0
      ? { id: "context", verdict: "fail", reason: "no-owned-root", value: { painted: facts.painted.paintedNodes } }
      : { id: "context", verdict: "na", reason: "nothing-rendered" };
  }
  const { outsideText, outsideBoxes, sample } = facts.context;
  if (outsideText + outsideBoxes === 0) return { id: "context", verdict: "pass" };
  return { id: "context", verdict: outsideText > 0 ? CONTEXT_TEXT_VERDICT : CONTEXT_BOX_VERDICT, reason: "outside-subject", value: { text: outsideText, boxes: outsideBoxes, sample } };
}

// `environment` is what `readEnvironment` reported when the facts were read,
// so a reading is never ambiguous about the conditions it was measured under.
export function buildFixtureChecks(facts, story, environment, reading = "natural") {
  const { renderedWidth: width, renderedHeight: height, paintedNodes } = facts.painted;
  const declaredEmpty = story.rendersNothing === true;
  const unmeasured = (id) => ({ id, verdict: "unmeasured", reason: "no-stage" });
  const checks = [];
  if (!facts.measured) {
    checks.push({ id: "render", verdict: "fail", reason: "empty" });
    for (const id of ["size", "touch", "contrast", "clip", "contain", "words", "context"]) checks.push(unmeasured(id));
  } else {
    if (paintedNodes > 0) checks.push({ id: "render", verdict: "pass", reason: "rendered", ...(facts.domHash || facts.drawnHash ? { value: { domHash: facts.domHash, drawnHash: facts.drawnHash } } : {}) });
    else checks.push(declaredEmpty ? { id: "render", verdict: "na", reason: "renders-nothing" } : { id: "render", verdict: "fail", reason: "empty" });

    if (paintedNodes === 0 && declaredEmpty) checks.push({ id: "size", verdict: "na", reason: "renders-nothing" });
    else checks.push({ id: "size", verdict: width >= 1 && height >= 1 ? "pass" : "fail", value: { width, height } });

    if (facts.targets.total === 0) checks.push({ id: "touch", verdict: "na", reason: "no-interactive" });
    else {
      checks.push({
        id: "touch",
        verdict: facts.targets.small > 0 ? "warn" : "pass",
        value: { small: facts.targets.small, total: facts.targets.total, min: Math.round(facts.targets.min), threshold: TOUCH_TARGET_PX, targets: facts.targets.boxes },
      });
    }

    checks.push(contrastCheck(facts));

    if (facts.textCount === 0) checks.push({ id: "clip", verdict: "na", reason: "no-text" });
    else {
      checks.push({
        id: "clip",
        verdict: facts.clipped.length > 0 ? "fail" : "pass",
        value: { clipped: facts.clipped.length, sample: facts.clipped.length > 0 ? facts.clipped[0].sample : "" },
      });
    }

    if (paintedNodes === 0 && declaredEmpty) checks.push({ id: "contain", verdict: "na", reason: "renders-nothing" });
    else {
      const overflowX = facts.spillX > LAYOUT_SLACK_PX ? Math.round(facts.spillX) : 0;
      const value = { overflowX };
      let viewportX = 0;
      if (facts.viewportSpillX !== null) {
        viewportX = facts.viewportSpillX > LAYOUT_SLACK_PX ? Math.round(facts.viewportSpillX) : 0;
        value.viewportX = viewportX;
      }
      // Name the node that spills furthest so the author can act on it.
      if (overflowX > 0 || viewportX > 0) value.sample = viewportX > overflowX ? facts.viewportSample : facts.spillSample;
      checks.push({ id: "contain", verdict: overflowX > 0 || viewportX > 0 ? "fail" : "pass", value });
    }

    checks.push(wordsCheck(facts));

    checks.push(paintedNodes === 0 && declaredEmpty ? { id: "context", verdict: "na", reason: "renders-nothing" } : contextCheck(facts));
  }
  const typography = facts.typography
    ? { fontFamily: facts.typography.fontFamily, fontSize: facts.typography.fontSize, label: facts.typography.label }
    : null;
  const result = { schema: FIXTURE_CHECKS_SCHEMA, reading, subject: { width, height }, typography, checks };
  if (environment) result.environment = environment;
  return result;
}
