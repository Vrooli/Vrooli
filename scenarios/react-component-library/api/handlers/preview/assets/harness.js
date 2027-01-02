import * as testingLibraryDOM from "@testing-library/dom";

const componentModuleURL = __COMPONENT_MODULE_URL__;
const storyHarnessModuleURL = __STORY_HARNESS_MODULE_URL__;
const frameModuleURL = __FRAME_MODULE_URL__;
const previewStory = {
  name: __STORY_NAME__,
  version: __STORY_VERSION__,
  displayName: __STORY_DISPLAY_NAME__,
  kind: __STORY_KIND__,
  role: __STORY_ROLE__,
  rendersNothing: __STORY_RENDERS_NOTHING__,
  rendersNothingReason: __STORY_RENDERS_NOTHING_REASON__,
  props: __STORY_PROPS__,
  args: __STORY_ARGS__,
  environment: __STORY_ENVIRONMENT__,
  environmentSchema: __STORY_ENVIRONMENT_SCHEMA__,
  interactions: __STORY_INTERACTIONS__,
  expect: __STORY_EXPECT__,
  composition: __STORY_COMPOSITION__,
  geometry: __STORY_GEOMETRY__,
  slot: __STORY_SLOT__,
  assetKind: __STORY_ASSET_KIND__,
  archetype: __STORY_ARCHETYPE__,
  fixture: __STORY_FIXTURE__,
  host: __STORY_HOST__,
  aliases: __STORY_ALIASES__,
};
// Reproduce a named consumer-owned wrapper while the real consumer stylesheet
// is loaded. This adapter is intentionally explicit and narrow so the preview
// can test the Personal Planner task-action CSS rule without inventing styles.
const previewConsumerContext = new URLSearchParams(window.location.search).get("context");
// Resolved-theme bridge: the host owns the app/system decision and posts
// {type:"rcl-resolved-theme", theme:"light"|"dark"}. Stamping the root is
// essential: design-tokens.css deliberately guards its OS media fallback with
// :not([data-resolved-theme=light]), so a body class cannot override OS dark.
window.addEventListener("message", (ev) => {
  const data = ev && ev.data;
  if (!data || data.type !== "rcl-resolved-theme") return;
  const theme = data.theme;
  if (theme !== "light" && theme !== "dark") return;
  document.documentElement.dataset.resolvedTheme = theme;
  document.documentElement.style.colorScheme = theme;
});
// Theme bridge (req TH-003; installThemeBridge in fixture-checks.js): the host
// posts {type:"rcl-theme-apply", themeId, tokens} and each token becomes a
// custom property on :root, so the component re-styles immediately.
installThemeBridge(window, (themeId) => {
  try {
    parent.postMessage({ type: "rcl-theme-applied", themeId }, "*");
    scheduleMeasurement();
  } catch (e) {}
});
// Route isolation: component navigation is part of the specimen, not a
// request to replace the preview harness with the library application. Keep
// same-origin links and history updates inside this harness document while
// preserving a readable hash route for stories that want to observe it.
(() => {
  const harnessPath = window.location.pathname;
  const routeFor = (raw) => {
    if (raw === undefined || raw === null || raw === "") return null;
    let resolved;
    try { resolved = new URL(String(raw), window.location.href); } catch (e) { return null; }
    if (resolved.origin !== window.location.origin) return null;
    // Ordinary document fragments belong to the specimen. Let its React
    // handler receive the click and decide native default/focus behavior.
    if (resolved.pathname === harnessPath && resolved.search === window.location.search && resolved.hash && !resolved.hash.startsWith("#/")) return null;
    if (resolved.pathname === harnessPath && resolved.hash.startsWith("#/")) return resolved.pathname + resolved.search + resolved.hash;
    if (resolved.pathname === harnessPath && !resolved.search && !resolved.hash) return null;
    return harnessPath + "#" + resolved.pathname + resolved.search + resolved.hash;
  };
  const applyRoute = (raw, replace) => {
    const local = routeFor(raw);
    if (!local) return false;
    const method = replace ? "replaceState" : "pushState";
    window.history[method]({}, "", local);
    window.dispatchEvent(new PopStateEvent("popstate"));
    document.documentElement.dataset.previewRoute = local.slice(local.indexOf("#") + 1);
    return true;
  };
  const nativePushState = window.history.pushState.bind(window.history);
  const nativeReplaceState = window.history.replaceState.bind(window.history);
  window.history.pushState = (state, title, raw) => {
    if (routeFor(raw)) {
      nativePushState(state, title, routeFor(raw));
      window.dispatchEvent(new PopStateEvent("popstate"));
      return;
    }
    nativePushState(state, title, raw);
  };
  window.history.replaceState = (state, title, raw) => {
    if (routeFor(raw)) {
      nativeReplaceState(state, title, routeFor(raw));
      window.dispatchEvent(new PopStateEvent("popstate"));
      return;
    }
    nativeReplaceState(state, title, raw);
  };
  document.addEventListener("click", (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const anchor = event.target && event.target.closest ? event.target.closest("a[href]") : null;
    if (!anchor || anchor.target === "_blank" || !applyRoute(anchor.getAttribute("href"), false)) return;
    event.preventDefault();
    event.stopPropagation();
  }, true);
  // A specimen may handle an ordinary fragment itself. If it leaves the
  // default intact, use the browser's base-aware destination to keep a
  // <base href="/"> from turning that fragment into cross-page navigation.
  document.addEventListener("click", (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const anchor = event.target && event.target.closest ? event.target.closest("a[href]") : null;
    if (!anchor || anchor.target === "_blank" || !applyRoute(anchor.href, false)) return;
    event.preventDefault();
    event.stopPropagation();
  });
})();
// Inspector (req IS-001..003): minimal implementation of the
// @vrooli/iframe-bridge INSPECT wire protocol. The host sends
// {v:1,t:"INSPECT",cmd:"START"|"STOP"}; we reply with INSPECT_STATE,
// INSPECT_HOVER, and INSPECT_RESULT messages whose payload shape
// matches BridgeInspectHoverPayload / BridgeInspectResultPayload.
(() => {
  let active = false;
  let lastHoverEl = null;
  const post = (payload) => { try { parent.postMessage(payload, "*"); } catch (e) {} };
  const truncate = (s, n) => (s && s.length > n) ? s.slice(0, n) + "…" : s || "";
  const buildSelector = (el) => {
    if (!el || el.nodeType !== 1) return "";
    if (el.id) return "#" + el.id;
    const parts = [el.tagName.toLowerCase()];
    const cls = (el.className && typeof el.className === "string")
      ? el.className.trim().split(/\s+/).filter(Boolean).slice(0, 2)
      : [];
    for (const c of cls) parts.push("." + c);
    return parts.join("");
  };
  const buildMeta = (el) => {
    const tag = el.tagName ? el.tagName.toLowerCase() : "";
    const classes = (el.className && typeof el.className === "string")
      ? el.className.trim().split(/\s+/).filter(Boolean)
      : [];
    const text = (el.textContent || "").trim();
    return {
      tag,
      id: el.id || "",
      classes,
      selector: buildSelector(el),
      label: el.getAttribute ? (el.getAttribute("aria-label") || "") : "",
      ariaLabel: el.getAttribute ? (el.getAttribute("aria-label") || "") : "",
      ariaDescription: el.getAttribute ? (el.getAttribute("aria-description") || "") : "",
      title: el.getAttribute ? (el.getAttribute("title") || "") : "",
      role: el.getAttribute ? (el.getAttribute("role") || "") : "",
      text: truncate(text, 500),
    };
  };
  const buildRect = (el) => {
    const r = el.getBoundingClientRect ? el.getBoundingClientRect() : null;
    if (!r) return null;
    return { x: r.x, y: r.y, width: r.width, height: r.height };
  };
  const buildAncestors = (el) => {
    const out = [];
    let cur = el;
    let depth = 0;
    while (cur && cur.nodeType === 1 && depth < 12 && cur !== document.documentElement) {
      out.push({
        depth,
        tag: cur.tagName.toLowerCase(),
        selector: buildSelector(cur),
        id: cur.id || "",
        classes: (cur.className && typeof cur.className === "string")
          ? cur.className.trim().split(/\s+/).filter(Boolean) : [],
        rect: buildRect(cur),
        documentRect: buildRect(cur),
      });
      cur = cur.parentElement;
      depth++;
    }
    return out;
  };
  const buildPayload = (el) => {
    if (!el) return null;
    return {
      meta: buildMeta(el),
      rect: buildRect(el),
      documentRect: buildRect(el),
      ancestors: buildAncestors(el),
      selectedAncestorIndex: 0,
      pointerType: "mouse",
    };
  };
  const onMove = (ev) => {
    if (!active) return;
    const el = document.elementFromPoint(ev.clientX, ev.clientY);
    if (!el || el === lastHoverEl) return;
    lastHoverEl = el;
    const payload = buildPayload(el);
    if (payload) post({ v: 1, t: "INSPECT_HOVER", payload });
  };
  const onClick = (ev) => {
    if (!active) return;
    ev.preventDefault();
    ev.stopPropagation();
    const el = document.elementFromPoint(ev.clientX, ev.clientY);
    if (!el) return;
    const payload = buildPayload(el);
    if (!payload) return;
    post({ v: 1, t: "INSPECT_RESULT", payload: { ...payload, method: "pointer" } });
    setActive(false, "complete");
  };
  const onKey = (ev) => {
    if (!active || ev.key !== "Escape") return;
    ev.preventDefault();
    setActive(false, "cancel");
  };
  function setActive(next, reason) {
    active = next;
    if (next) {
      document.addEventListener("mousemove", onMove, true);
      document.addEventListener("click", onClick, true);
      document.addEventListener("keydown", onKey, true);
      document.body.style.cursor = "crosshair";
    } else {
      document.removeEventListener("mousemove", onMove, true);
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("keydown", onKey, true);
      document.body.style.cursor = "";
      lastHoverEl = null;
    }
    post({ v: 1, t: "INSPECT_STATE", active, reason: reason || (next ? "start" : "stop") });
  }
  window.addEventListener("message", (ev) => {
    const d = ev && ev.data;
    if (!d || d.v !== 1 || d.t !== "INSPECT") return;
    if (d.cmd === "START") setActive(true, "start");
    else if (d.cmd === "STOP") setActive(false, "stop");
  });
})();
const errEl = document.getElementById("preview-error");
const storyResultEl = document.getElementById("rcl-story-result");
const harnessRoot = document.getElementById("root");
const performanceEntries = [];
const longTasks = [];
let commitCount = 0;
let rerenderCount = 0;
let mountMs = 0;
let mountStartedAt = performance.now();
const captureParams = new URLSearchParams(window.location.search);
const captureTheme = captureParams.get("theme");
const captureMotion = captureParams.get("motion");
const captureSeed = captureParams.get("seed");
const captureMode = captureParams.get("runner") === "1" ? "isolated" : "workbench";
const deviceDock = captureParams.get("deviceDock") === "bottom";
const captureSheet = deviceDock || captureParams.get("sheet") === "1";
if (deviceDock) {
  const root = document.documentElement;
  const bottom = Math.min(100, Math.max(0, Number(captureParams.get("safeBottom")) || 0));
  root.dataset.rclDeviceDock = "bottom";
  root.style.setProperty("--rcl-safe-bottom", `${bottom}px`);
  root.style.setProperty("--rcl-preview-device-safe-bottom", `${bottom}px`);
  root.style.setProperty("--rcl-preview-device-safe-inline", "0px");
}
const captureFixtureShape = captureParams.get("fixtureShape") || (String(previewStory.name || "").toLowerCase().includes("failure") ? "failure" : "typical");
document.documentElement.dataset.rclCaptureMode = captureMode;
// Environment axes (see applyEnvironment in fixture-checks.js). `motion=reduce`
// is this harness's deterministic mode for capture; the OS-level
// prefers-reduced-motion and forced-colors cannot be emulated from inside a
// frame, so they are not attempted. URL params serve BAS; the
// rcl-preview-environment message lets the workbench change an axis without
// reloading the frame.
applyEnvironment(document, { motion: captureMotion === "reduce" ? "reduce" : undefined, textScale: Number(captureParams.get("textScale")), width: Number(captureParams.get("viewportWidth")) });
// The runner asks for readings at viewport widths (`widths=320,390`); the
// frames that take them are this same page opened with `viewportWidth`.
const readingWidths = captureMode === "isolated" ? parseReadingWidths(captureParams.get("widths")) : [];
// `stress=1` asks for the reading with an unbroken word appended to every text
// node (see readUnderStress), taken in the same visit.
const readingStress = captureMode === "isolated" && captureParams.get("stress") === "1";
// `squeeze=1` asks for the reading with each row of the subject squeezed to half
// its width (see readUnderSqueeze), taken in the same visit.
const readingSqueeze = captureMode === "isolated" && captureParams.get("squeeze") === "1";
// `aliases=1` asks, on the story that carries the contract's option aliases
// (previewStory.aliases), for each claim to be tried (see readAliasProbes).
const readingAliases = captureMode === "isolated" && captureParams.get("aliases") === "1";
const widthProbeURL = (width) => {
  const url = new URL(window.location.href);
  for (const name of ["runner", "widths", "stress", "squeeze", "aliases", "sheet"]) url.searchParams.delete(name);
  url.searchParams.set("viewportWidth", String(width));
  return url.toString();
};
// A width iframe can take focus from the story under test. Overlap visits
// normally, but finish keyboard assertions before mounting competing frames.
const measuresFocus = previewStory.expect?.some(item => item.selector?.includes(":focus"))
  || previewStory.interactions?.some(item => item.target?.selector?.includes(":focus"));
const openWidthProbes = () => startWidthReadings(window, { widths: readingWidths, probeURL: widthProbeURL });
let widthReadings = readingWidths.length && !measuresFocus ? openWidthProbes() : null;
if (captureSeed) {
  document.documentElement.dataset.rclCaptureSeed = captureSeed;
  window.__RCL_CAPTURE_SEED__ = captureSeed;
}
if (captureTheme === "light" || captureTheme === "dark") {
  document.documentElement.dataset.resolvedTheme = captureTheme;
  document.documentElement.style.colorScheme = captureTheme;
}
const setHarnessState = (state) => {
  // The host root is an orchestration mount point. Some frame compositions
  // deliberately paint outside that node (for example fixed navigation or
  // overlay surfaces), so the root can have zero layout even while the
  // rendered preview is visibly ready. Mirror readiness onto the visible,
  // host-owned capture boundary so BAS waits on the thing it captures.
  const captureBoundary = syncPortalCaptureBoundary();
  const surfaces = [...new Set([harnessRoot, captureBoundary].filter(Boolean))];
  const status = harnessRoot?.dataset.rclStoryStatus;
  for (const surface of surfaces) {
    surface.dataset.experienceState = state;
    if (status) surface.dataset.rclStoryStatus = status;
  }
  // Standalone stories render directly into the host root and have no nested
  // preview sheet. BAS waits on the same semantic marker for both routes, so
  // use the root as the fallback capture boundary instead of silently
  // omitting readiness from every standalone story.
  const boundary = captureBoundary || harnessRoot;
  for (const surface of surfaces) {
    if (surface === boundary) continue;
    for (const staleMarker of surface.querySelectorAll("[data-preview-readiness-marker]")) {
      staleMarker.remove();
    }
  }
  if (boundary) {
    let readiness = boundary.querySelector("[data-preview-readiness-marker]");
    if (!readiness) {
      readiness = document.createElement("span");
      readiness.dataset.previewReadinessMarker = "true";
      readiness.setAttribute("aria-hidden", "true");
      readiness.style.cssText = "position:absolute;width:1px;height:1px;overflow:hidden;pointer-events:none;";
      boundary.appendChild(readiness);
    }
    readiness.dataset.experienceState = state;
    if (status) readiness.dataset.rclStoryStatus = status;
    // Ready means the story ran to completion, whatever its verdict: a failed
    // story must still be captured with its measurements. A story that could
    // not mount ends in the error state and is never ready.
    if (state === "ready" && (status === "passed" || status === "failed")) {
      readiness.dataset.previewReady = "true";
    } else {
      delete readiness.dataset.previewReady;
    }
    const positioned = [...boundary.querySelectorAll("*")].some((node) => {
      if (node === readiness) return false;
      const position = getComputedStyle(node).position;
      return position === "fixed" || position === "absolute";
    });
    if (positioned) {
      boundary.dataset.previewPositioned = "true";
      // Apply the geometry immediately as well as through the stylesheet.
      // BAS evaluates visibility at the readiness boundary and must not race
      // a style recalculation after React mounts a fixed specimen.
      boundary.style.minHeight = "100vh";
    }
  }
  const requestedTheme = captureTheme;
  if (requestedTheme === "light" || requestedTheme === "dark") {
    for (const surface of surfaces) surface.dataset.rclTheme = requestedTheme;
  }
};
const showPreviewError = (message) => {
  if (widthReadings) widthReadings.cancel();
  setHarnessState("error");
  errEl.hidden = false;
  errEl.textContent = message;
  try {
    parent.postMessage({ type: "preview-error", id: __PREVIEW_ID__, sha256: __BUNDLE_SHA256__, story: previewStory.name || "", version: previewStory.version || "", message }, "*");
  } catch (e) {}
};
const syncPortalCaptureBoundary = () => {
  const sheet = harnessRoot?.querySelector("[data-preview-sheet]");
  const portal = document.getElementById("rcl-layer-root");
  const activePortal = portal && [...portal.children].some((child) => !child.hasAttribute("data-preview-readiness-marker"));
  if (activePortal) {
    sheet?.removeAttribute("data-preview-capture-boundary");
    const staleMarker = sheet?.querySelector("[data-preview-readiness-marker]");
    staleMarker?.remove();
    portal.dataset.previewCaptureBoundary = "component-sheet";
    portal.dataset.previewSheet = "portal";
    portal.style.minHeight = "100vh";
    portal.style.width = "100%";
    return portal;
  }
  portal?.removeAttribute("data-preview-capture-boundary");
  if (portal) {
    delete portal.dataset.previewSheet;
    const staleMarker = portal.querySelector("[data-preview-readiness-marker]");
    staleMarker?.remove();
  }
  if (sheet) sheet.dataset.previewCaptureBoundary = "component-sheet";
  return sheet || harnessRoot;
};
// The subject is the mounted stage plus the portal host that dialogs,
// popovers and tooltips render into. Reading it never changes the DOM.
const measurementStage = () => document.querySelector("[data-preview-stage]") ||
  document.querySelector("[data-preview-sheet]") || harnessRoot;
// A component fixture is the component itself. When the harness mounts the bare
// component there is nothing authored around it to measure. When a specimen,
// harness or frame composes the story, the component is whatever the asset's own
// source rendered (marked by the bundler, see OWNED_ATTRIBUTE), and anything painted
// outside it except a declared required host is context the story wrapped around it.
const measurementContext = () => {
  if (previewStory.assetKind !== "component") return null;
  const composition = previewStory.composition || {};
  if (!composition.specimen && !composition.harness && !composition.frame) return { direct: true };
  return { owned: true, host: previewStory.host ? previewStory.host.element : null };
};
const measureSubject = () => measureStage(measurementStage(), document, document.getElementById("rcl-layer-root"), measurementContext());
// One walk over the rendered subject feeds the painted bounds, the persisted
// fixture checks and the legacy probe. The rules live in fixture-checks.js.
const measureStory = () => {
  const facts = measureSubject();
  const probe = facts.measured
    ? {
        measured: true,
        targets: { total: facts.targets.total, small: facts.targets.small },
        typography: facts.typography && {
          fontFamily: facts.typography.fontFamily,
          fontSize: facts.typography.fontSize,
          color: facts.typography.color,
          backgroundStack: facts.typography.backgroundStack,
          label: facts.typography.label,
        },
      }
    : { measured: false, targets: { total: 0, small: 0 }, typography: null };
  return {
    painted: facts.painted,
    // Deprecated: the workbench reads fixtureChecks. Remove once nothing
    // consumes probe (componentProbe.ts in the UI).
    probe,
    fixtureChecks: buildFixtureChecks(facts, previewStory, readEnvironment(document), "natural"),
    pageChecks: buildPageChecks(facts),
  };
};
const measurePaintedContent = () => measureSubject().painted;
// Layout is final only after webfonts have loaded, a frame has painted and
// the transitions and animations the mount started have finished (a fade or
// scale in flight skews every measurement). Endless animations (spinners) are
// never waited for. The wait is bounded so a throttled or hidden page can
// never stall readiness.
const SETTLE_CAP_MS = 1000;
const settleLayout = async () => {
  const frames = new Promise((resolve) => {
    if (typeof window.requestAnimationFrame !== "function") { resolve(); return; }
    window.requestAnimationFrame(() => window.requestAnimationFrame(resolve));
  });
  const fonts = document.fonts && document.fonts.ready ? document.fonts.ready.catch(() => {}) : Promise.resolve();
  const settled = (async () => {
    await Promise.all([fonts, frames]);
    const running = typeof document.getAnimations === "function" ? document.getAnimations() : [];
    await Promise.all(running
      .filter((animation) => {
        try { return Number.isFinite(animation.effect.getComputedTiming().endTime); } catch (_error) { return false; }
      })
      .map((animation) => animation.finished.catch(() => {})));
  })();
  await Promise.race([settled, new Promise((resolve) => setTimeout(resolve, SETTLE_CAP_MS))]);
};

const reportStoryResult = (passed, failures, skipped = [], axeEvidence = null, widthChecks = [], stressCheck = null, squeezeCheck = null, aliasChecks = [], environmentChecks = []) => {
  const { painted, probe, fixtureChecks, pageChecks } = measureStory();
  performanceEntries.push(...performance.getEntriesByType("measure").map((entry) => ({ name: entry.name, duration: entry.duration })));
  const result = {
    passed,
    failures: Array.isArray(failures) ? failures : [],
    skipped: Array.isArray(skipped) ? skipped : [],
    paintedNodes: painted.paintedNodes,
    renderedWidth: painted.renderedWidth,
    renderedHeight: painted.renderedHeight,
    renderedX: painted.renderedX,
    renderedY: painted.renderedY,
    probe,
    fixtureChecks,
    pageChecks,
    performance: {
      mountMs: mountMs || Math.max(0, performance.now() - mountStartedAt),
      commitCount,
      rerenderCount,
      longTasks: [...longTasks],
      nodeCount: harnessRoot ? harnessRoot.querySelectorAll("*").length : 0,
      measures: performanceEntries,
    },
  };
  if (axeEvidence) result.axe = axeEvidence;
  if (widthChecks.length > 0) result.widthChecks = widthChecks;
  if (stressCheck) result.stressCheck = stressCheck;
  if (squeezeCheck) result.squeezeCheck = squeezeCheck;
  if (aliasChecks.length > 0) result.aliasChecks = aliasChecks;
  if (environmentChecks.length > 0) result.environmentChecks = environmentChecks;
  if (harnessRoot) {
    harnessRoot.dataset.rclStoryStatus = passed ? "passed" : "failed";
    harnessRoot.dataset.rclStoryRole = previewStory.role || "";
    harnessRoot.dataset.rclRendersNothing = previewStory.rendersNothing ? "true" : "false";
    if (previewStory.rendersNothingReason) harnessRoot.dataset.rclRendersNothingReason = previewStory.rendersNothingReason;
    harnessRoot.dataset.rclPaintedNodes = String(result.paintedNodes);
    harnessRoot.dataset.rclRenderedWidth = String(result.renderedWidth);
    harnessRoot.dataset.rclRenderedHeight = String(result.renderedHeight);
    harnessRoot.dataset.rclRenderedX = String(result.renderedX);
    harnessRoot.dataset.rclRenderedY = String(result.renderedY);
  }
  // The DOM mirror is consumed only by the server-owned headless runner; the
  // normal iframe path continues to receive the typed postMessage below.
  storyResultEl.textContent = mirrorJSON(result);
  storyResultEl.hidden = true;
  parent.postMessage({ type: "rcl-story-result", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "", ...result }, "*");
  return result;
};
// A specimen can change after the initial story result: props, theme tokens,
// or a reset. Those paths rerender the iframe without re-running the story
// assertions, so they need a measurement-only update or the workbench keeps
// showing the first paint forever.
const reportMeasurements = () => {
  const { painted, probe, fixtureChecks, pageChecks } = measureStory();
  parent.postMessage({
    type: "rcl-story-measure",
    id: __PREVIEW_ID__,
    story: previewStory.name || "",
    version: previewStory.version || "",
    paintedNodes: painted.paintedNodes,
    renderedWidth: painted.renderedWidth,
    renderedHeight: painted.renderedHeight,
    renderedX: painted.renderedX,
    renderedY: painted.renderedY,
    probe,
    fixtureChecks,
    pageChecks,
  }, "*");
};
const scheduleMeasurement = () => {
  if (typeof window.requestAnimationFrame === "function") {
    window.requestAnimationFrame(() => reportMeasurements());
    return;
  }
  reportMeasurements();
};
installEnvironmentBridge(window, { id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "" }, scheduleMeasurement);
try {
  const [{ createRoot }, Mod, React, Icons, HarnessMod, FrameMod] = await Promise.all([
    import("react-dom/client"),
    import(componentModuleURL),
    import("react"),
    import("lucide-react").catch(() => ({})),
		previewStory.composition?.specimen || previewStory.composition?.harness ? import(storyHarnessModuleURL) : Promise.resolve({}),
		previewStory.composition?.frame ? import(frameModuleURL) : Promise.resolve({}),
  ]);
  const Cmp = isRenderableComponent(Mod.default)
    ? Mod.default
    : Mod[Object.keys(Mod).find(k => isRenderableComponent(Mod[k]))] ?? null;
  const hookEntry = hookEntryOf(Mod);
  const Frame = Object.values(FrameMod).find((value) => isRenderableComponent(value));
  if (previewStory.kind === "hook" && !hookEntry) {
    showPreviewError("preview: hook file exports no callable use* hook");
  } else if (previewStory.kind !== "hook" && !Cmp) {
    showPreviewError("preview: component file exports neither a default nor a callable named export");
  } else {
    const root = createRoot(document.getElementById("root"));
    try {
      const observer = new PerformanceObserver((list) => {
        for (const entry of list.getEntries()) {
          if (entry.entryType === "longtask") longTasks.push(entry.duration);
        }
      });
      observer.observe({ type: "longtask", buffered: true });
    } catch (e) {}
    const onProfile = (_id, phase, actualDuration) => {
      commitCount += 1;
      if (phase === "update") rerenderCount += 1;
      if (phase === "mount") mountMs += Number(actualDuration) || 0;
    };
    const renderElement = (element) => {
      mountStartedAt = performance.now();
      root.render(React.createElement(React.Profiler, { id: "story", onRender: onProfile }, element));
    };
    const renderSheet = (element, kind) => renderElement(
      React.createElement(
        "div",
        { "data-preview-sheet": kind || "standalone", "data-preview-capture-boundary": "component-sheet" },
        element,
      ),
    );
    const postPreviewEvent = (name, ...args) => {
      const sanitize = (value, depth = 0) => {
        if (depth > 5) return "[depth limit]";
        if (value === null || typeof value === "string" || typeof value === "boolean") return value;
        if (typeof value === "number") return Number.isFinite(value) ? value : "[number]";
        if (Array.isArray(value)) return value.slice(0, 50).map((item) => sanitize(item, depth + 1));
        if (typeof value === "object") { const out = {}; for (const [key, item] of Object.entries(value).slice(0, 50)) out[key] = sanitize(item, depth + 1); return out; }
        return "[" + typeof value + "]";
      };
      parent.postMessage({ type: "rcl-preview-event", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "", name: String(name), args: args.map((value) => sanitize(value)), ts: Date.now() }, "*");
    };
    const resolveFixtureContext = (environment) => resolveFixtures(previewStory.environmentSchema, environment);
    const validateEnvironment = (environment) => {
      if (!environment || typeof environment !== "object" || Array.isArray(environment)) return ["Environment override must be an object."];
      const declared = Array.isArray(previewStory.environmentSchema && previewStory.environmentSchema.fixtures) ? previewStory.environmentSchema.fixtures : [];
      const failures = [];
      for (const [key, value] of Object.entries(environment)) {
        const fixture = declared.find((candidate) => candidate && candidate.key === key);
        if (!fixture) failures.push(key + ": fixture is not declared.");
        else if (!Array.isArray(fixture.options) || !fixture.options.includes(value)) failures.push(key + ": fixture option is not declared.");
      }
      return failures;
    };
    const wrapStandalone = (subject) => {
      if (captureSheet) return subject;
      const archetype = previewStory.geometry?.archetype || previewStory.archetype || "pattern";
      if (archetype !== "primitive") {
        const className = "rcl-preview-stage rcl-preview-stage--" + archetype;
        return React.createElement("div", { className, "data-preview-stage": "stage", "data-preview-archetype": archetype }, subject);
      }
      return previewStory.kind === "component"
      ? React.createElement(
        "div",
        { className: "rcl-preview-specimen", "data-preview-stage": "specimen" },
        React.createElement(
          "section",
          { className: "rcl-preview-well", "aria-label": "Component specimen" },
          React.createElement("p", { className: "rcl-preview-well__meta", "aria-hidden": "true" }, "Interactive specimen"),
          React.createElement("div", { className: "rcl-preview-well__content" }, subject),
        ),
      )
      : subject;
    };
    const CompositionFixture = ({ rawProps }) => {
      const spec = rawProps.bindings.$preview;
      const [state, setState] = React.useState(spec.initial);
      const [assigned, setAssigned] = React.useState({});
      React.useEffect(() => { setState(spec.initial); setAssigned({}); }, [spec]);
      const active = Object.prototype.hasOwnProperty.call(spec.states, state) ? state : spec.initial;
      const dispatch = (name, ...args) => {
        postPreviewEvent(name, ...args);
        const rule = (spec.actions[name] || []).find((candidate) => {
          if (!candidate.argument || (candidate.argument.length === 0 && !Object.prototype.hasOwnProperty.call(candidate, "equals"))) return true;
          let value = args[0];
          for (const field of candidate.argument) {
            if (!value || typeof value !== "object" || !Object.prototype.hasOwnProperty.call(value, field)) return false;
            value = value[field];
          }
          return value === candidate.equals;
        });
        if (rule) {
          const updates = {};
          for (const assignment of rule.set || []) {
            let value = assignment.value ?? null;
            if (Array.isArray(assignment.argument)) {
              value = args[0];
              for (const field of assignment.argument) {
                value = value && typeof value === "object" && Object.prototype.hasOwnProperty.call(value, field) ? value[field] : undefined;
              }
            }
            if (value !== null && !["string", "boolean", "number"].includes(typeof value) || typeof value === "string" && value.length > 4096 || typeof value === "number" && !Number.isFinite(value)) {
              postPreviewEvent("preview-assignment-rejected", { action: name });
              return;
            }
            const storageTarget = assignment.scope === "state" ? `${active}:${assignment.target}` : assignment.target;
            updates[storageTarget] = { ...updates[storageTarget], [assignment.prop]: value };
          }
          setAssigned((previous) => {
            const next = { ...previous };
            for (const [target, props] of Object.entries(updates)) next[target] = { ...next[target], ...props };
            return next;
          });
          postPreviewEvent("preview-transition", { action: name, from: active, to: rule.state });
          setState(rule.state);
          // Fixture acceptance only; no transport or scenario action is invoked.
          return rule.result;
        }
      };
      const bindings = { ...rawProps.bindings };
      delete bindings.$preview;
      for (const [target, props] of Object.entries(spec.states[active])) {
        bindings[target] = { ...bindings[target], ...props };
      }
      for (const [target, props] of Object.entries(assigned)) {
        if (!target.includes(":")) bindings[target] = { ...bindings[target], ...props };
      }
      for (const [target, props] of Object.entries(assigned)) {
        if (target.startsWith(`${active}:`)) {
          const asset = target.slice(active.length + 1);
          bindings[asset] = { ...bindings[asset], ...props };
        }
      }
      const resolve = createNodeFactory(React, Icons, dispatch);
      return React.createElement("div", { "data-rcl-preview-state": active }, React.createElement(Cmp, resolve({ ...rawProps, bindings })));
    };
    const renderPreviewCore = (override, environment = previewStory.environment) => {
      const safeOverride = override && typeof override === "object" && !Array.isArray(override) ? override : {};
      const rawProps = mergeStoryProps(previewStory.props, safeOverride);
      if (previewStory.name === "composition" && rawProps.bindings?.$preview) {
        renderSheet(React.createElement(CompositionFixture, { rawProps }), "composition-fixture");
        return;
      }
      const props = resolveStoryProps(React, Icons, postPreviewEvent, rawProps);
      const fixtures = resolveFixtureContext(environment);
      const plan = mountingPlan(previewStory);
	      const subject = plan === "harness"
	        ? React.createElement(HarnessMod[previewStory.composition.harness.export], { subject: Cmp, args: props, config: previewStory.composition.harness.config || {}, environment, fixtures, log: postPreviewEvent })
	        : plan === "specimen"
	        ? React.createElement(HarnessMod[previewStory.composition.specimen.export], { args: props, environment, fixtures, log: postPreviewEvent })
        : plan === "hook" ? React.createElement(hookFixture(React, hookEntry, props, environment)) : React.createElement(Cmp, props);
      if (previewStory.composition?.frame && Frame) {
        const fixtureFailure = captureFixtureShape === "failure" && (previewStory.fixture?.dataShapes || []).includes("failure");
        const fixtureRegion = React.createElement(
          "section",
          { "data-frame-region": "fixture", "data-fixture-asset": previewStory.fixture?.asset || "", "data-fixture-shape": captureFixtureShape, className: "rcl-preview-fixture", "aria-label": "Data source fixture" },
          React.createElement("span", { className: "rcl-preview-fixture__heading" }, fixtureFailure ? "Fixture failure" : "Live data surface"),
          fixtureFailure
            ? React.createElement("div", { role: "alert", "data-fixture-state": "failure" }, "Fixture data source failed to load")
            : React.createElement(React.Fragment, null,
                React.createElement("strong", null, previewStory.fixture?.asset || "Fixture data"),
                React.createElement("div", { className: "rcl-preview-fixture__rows", "aria-hidden": "true" },
                  React.createElement("span", { className: "rcl-preview-fixture__row" }),
                  React.createElement("span", { className: "rcl-preview-fixture__row" }),
                  React.createElement("span", { className: "rcl-preview-fixture__row" }),
                ),
              ),
        );
        const regions = { [previewStory.composition.frame.region]: subject, content: fixtureRegion };
        // Catalog frames receive both the named regions and the original
        // region map. Named props keep simple frames such as Page ergonomic;
        // regions preserves the richer contract for frames that need to
        // inspect or iterate over all declared regions.
        renderSheet(React.createElement(Frame, { ...regions, regions, fixture: previewStory.fixture, children: subject, "data-frame-subject": previewStory.composition.frame.asset }), "frame");
        return;
      }
	  if (plan === "harness") {
		const Harness = HarnessMod[previewStory.composition.harness.export];
		if (typeof Harness !== "function") throw new Error("preview: composition harness export " + previewStory.composition.harness.export + " was not found");
		// A local harness owns its own Preview composition. Do not add the
		// host's legacy specimen well around it: that duplicates the shared
		// PreviewShowcase when a local harness has adopted the foundation and
		// still leaves the capture boundary explicit and host-owned.
		renderSheet(React.createElement(Harness, { subject: Cmp, args: props, config: previewStory.composition.harness.config || {}, environment, fixtures: resolveFixtureContext(environment), log: postPreviewEvent }), "composition-harness");
		return;
	  }
	  if (plan === "specimen") {
		const Specimen = HarnessMod[previewStory.composition.specimen.export];
		if (typeof Specimen !== "function") throw new Error("preview: specimen export " + previewStory.composition.specimen.export + " was not found");
		renderSheet(React.createElement(Specimen, { args: props, environment, fixtures: resolveFixtureContext(environment), log: postPreviewEvent }), "specimen");
		return;
	  }
      const standaloneSubject = plan === "hook"
        ? React.createElement(hookFixture(React, hookEntry, props, environment))
        : previewConsumerContext === "personal-planner-task-actions"
        ? React.createElement(
            "div",
            {
              className: "observatory " + ((document.documentElement.dataset.resolvedTheme === "dark" || new URLSearchParams(window.location.search).get("theme") === "dark") ? "appearance-night" : "appearance-day"),
              "data-consumer-context-shell": previewConsumerContext,
            },
            React.createElement(
              "div",
              { className: window.matchMedia("(max-width: 42rem)").matches ? "mobile-next-step-bar" : "next-card" },
              React.createElement(
                "div",
                { className: "task-actions", "data-consumer-context": previewConsumerContext },
                React.createElement(Cmp, { ...props, className: "quiet-action" }),
              ),
            ),
          )
        : React.createElement(Cmp, props);
      renderSheet(wrapStandalone(standaloneSubject), "standalone");
    };
    const renderPreview = (override, environment = previewStory.environment) => {
      renderPreviewCore(override, environment);
      scheduleMeasurement();
    };
    renderPreview({});
    void runStory(previewStory, { document, window }, { queries: testingLibraryDOM, measure: measurePaintedContent, settle: settleLayout, browser: true }).then(async (storyResult) => {
      let axeEvidence = null;
      if (captureMode === "isolated") {
        const captureRoot = document.querySelector('[data-preview-capture-boundary="component-sheet"]') || harnessRoot;
        if (typeof window.__rclRunAxeEvidence === "function") {
          axeEvidence = await window.__rclRunAxeEvidence(captureRoot);
        } else {
          axeEvidence = { schema: "rcl-axe-results/v1", status: "unavailable", reason: "axe-runner-not-installed" };
        }
      }
      // The BAS mirror is written once, immediately before readiness flips and
      // BAS freezes the DOM, so the numbers must already be settled.
      await settleLayout();
      const natural = readingWidths.length === 0 && !readingStress && !readingSqueeze && !readingAliases ? null : measurePaintedContent();
      if (measuresFocus && readingWidths.length) widthReadings = openWidthProbes();
      const widthChecks = natural === null || !widthReadings ? [] : await widthReadings.readings(
        { width: natural.renderedWidth, height: natural.renderedHeight },
        readEnvironment(document),
      );
      const { fixtureChecks: naturalChecks } = measureStory();
      const stressCheck = natural === null || !readingStress ? null : readUnderStress({
        containers: [measurementStage(), document.getElementById("rcl-layer-root")],
        owned: Boolean(measurementContext() && measurementContext().owned),
        doc: document,
        measure: measureSubject,
        story: previewStory,
        environment: readEnvironment(document),
        natural: naturalChecks,
      });
      const squeezeCheck = natural === null || !readingSqueeze ? null : readUnderSqueeze({
        containers: [measurementStage(), document.getElementById("rcl-layer-root")],
        owned: Boolean(measurementContext() && measurementContext().owned),
        doc: document,
        environment: readEnvironment(document),
        natural: naturalChecks,
      });
      const aliasChecks = natural === null || !readingAliases || !Array.isArray(previewStory.aliases) || previewStory.aliases.length === 0 ? [] : await readAliasProbes({
        aliases: previewStory.aliases,
        render: (override) => renderPreviewCore(override),
        settle: settleLayout,
        measure: measureSubject,
        current: (path) => valueAtPath(previewStory.props, path),
        environment: readEnvironment(document),
        natural: naturalChecks,
      });
      const environmentChecks = await readEnvironmentChecks({
        doc: document,
        story: previewStory,
        measure: measureSubject,
        settle: settleLayout,
      });
      const reported = reportStoryResult(storyResult.passed, storyResult.failures, storyResult.skipped, axeEvidence, widthChecks, stressCheck, squeezeCheck, aliasChecks, environmentChecks);
      setHarnessState("ready");
      parent.postMessage({
        type: "preview-ready",
        id: __PREVIEW_ID__,
        sha256: __BUNDLE_SHA256__,
        story: previewStory.name || "",
        version: previewStory.version || "",
        renderedWidth: reported.renderedWidth || 0,
        renderedHeight: reported.renderedHeight || 0,
        renderedX: reported.renderedX || 0,
        renderedY: reported.renderedY || 0,
      }, "*");
    }).catch((error) => {
      showPreviewError("preview: story execution failed - " + (error && error.stack || error));
    });
    window.addEventListener("message", (ev) => {
      const data = ev && ev.data;
      if (!data || (data.type !== "rcl-preview-props-override" && data.type !== "rcl-preview-props-reset" && data.type !== "rcl-preview-measure")) return;
      if (data.componentId !== __PREVIEW_ID__ || (data.story || "") !== (previewStory.name || "") || (data.version || "") !== (previewStory.version || "")) return;
      if (data.type === "rcl-preview-measure") {
        reportMeasurements();
        return;
      }
      if (data.type === "rcl-preview-props-override") {
        const override = data.props;
        if (!override || typeof override !== "object" || Array.isArray(override)) {
          parent.postMessage({ type: "rcl-preview-props-error", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "", message: "Props override must be a JSON object." }, "*");
          return;
        }
		const validationErrors = [...validateOverride(previewStory, override), ...validateEnvironment(data.environment || previewStory.environment).map((message) => ({ path: "environment", message }))];
		if (validationErrors.length > 0) {
		  parent.postMessage({ type: "rcl-preview-props-error", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "", message: validationErrors.map((error) => error.path + ": " + error.message).join(" "), fields: validationErrors }, "*");
		  return;
		}
        renderPreview(override, data.environment || previewStory.environment);
        parent.postMessage({ type: "rcl-preview-props-applied", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "" }, "*");
        return;
      }
      renderPreview({});
      parent.postMessage({ type: "rcl-preview-props-reset", id: __PREVIEW_ID__, story: previewStory.name || "", version: previewStory.version || "" }, "*");
    });
  }
} catch (e) {
  showPreviewError("preview: render failed - " + (e && e.stack || e));
}
