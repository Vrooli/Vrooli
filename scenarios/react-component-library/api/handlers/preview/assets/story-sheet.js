(function () {
  const root = document.querySelector("[data-preview-sheet]");
  const summary = document.querySelector("[data-story-sheet-summary]");
  const result = document.querySelector("#rcl-story-result");
  const frames = [...document.querySelectorAll("iframe")];
  const readiness = document.createElement("span");
  readiness.dataset.previewReadinessMarker = "true";
  readiness.setAttribute("aria-hidden", "true");
  readiness.style.cssText = "position:absolute;width:1px;height:1px;overflow:hidden;pointer-events:none;";
  root.appendChild(readiness);

  // The capture waits for a document that has stopped changing, so the sheet
  // writes only what differs from what is there, and stops looking once every
  // specimen has run: a sheet that rewrote the same values every tick was a
  // document that never settled, and cost every capture its full wait.
  const setData = (element, name, value) => {
    if (element.dataset[name] !== value) element.dataset[name] = value;
  };
  const clearData = (element, name) => {
    if (name in element.dataset) delete element.dataset[name];
  };
  const setText = (element, text) => {
    if (element.textContent !== text) element.textContent = text;
  };
  const setStyle = (element, property, value) => {
    if (element.style[property] !== value) element.style[property] = value;
  };

  const setState = (state, status) => {
    setData(root, "experienceState", state);
    setData(root, "rclStoryStatus", status);
    setData(readiness, "experienceState", state);
    setData(readiness, "rclStoryStatus", status);
    // The sheet is ready once every specimen has run to completion, whatever
    // its verdict, so a failing story is captured instead of timing out.
    if (state === "ready") setData(readiness, "previewReady", "true");
    else clearData(readiness, "previewReady");
  };

  const check = () => {
    let completed = 0;
    const failedStories = [];
    for (const frame of frames) {
      try {
        const document = frame.contentDocument;
        const harness = document?.querySelector(
          '[data-experience-surface="component-harness"]',
        );
        const state = harness?.getAttribute("data-experience-state");
        const status = harness?.getAttribute("data-rcl-story-status");
        const tile = frame.closest("[data-story-id]");
        const viewport = tile?.querySelector("[data-story-viewport]");
        const meta = tile?.querySelector("[data-story-meta]");
        const size = tile?.querySelector("[data-story-size]");
        const paintedNodes = Number(harness?.getAttribute("data-rcl-painted-nodes") || 0);
        const renderedHeight = Number(harness?.getAttribute("data-rcl-rendered-height") || 0);
        const renderedWidth = Number(harness?.getAttribute("data-rcl-rendered-width") || 0);
        if (size) setText(size, renderedWidth && renderedHeight ? `${renderedWidth} × ${renderedHeight}px` : "no visible content");
        if (meta && paintedNodes === 0 && status === "passed") setData(meta, "emptyRender", "true");
        if (renderedHeight > 0) setStyle(frame, "height", `${Math.min(1200, Math.max(96, renderedHeight + 32))}px`);
        if (viewport && frame.offsetWidth > 0) {
          const scale = Math.min(1, viewport.clientWidth / 1280);
          setStyle(frame, "transform", `scale(${scale})`);
          setStyle(viewport, "height", `${Math.ceil(frame.offsetHeight * scale) + 2}px`);
        }
        if (state === "error" || status === "failed") failedStories.push(tile?.getAttribute("data-story-id") || "unknown");
        if (state === "error" || (state === "ready" && (status === "passed" || status === "failed"))) completed += 1;
      } catch (_) {
        // Cross-document readiness is retried on the next frame event.
      }
    }

    const done = completed === frames.length && frames.length > 0;
    if (done) {
      const passed = failedStories.length === 0;
      setState("ready", passed ? "passed" : "failed");
      setText(summary, passed
        ? `Ready · ${frames.length} labeled story specimens`
        : `Validation failed · ${failedStories.join(", ")}`);
      setText(result, JSON.stringify({ passed, failures: failedStories.map((id) => `story ${id} failed`), stories: frames.length }));
    } else {
      setState("loading", "pending");
      setText(summary, `Validating ${completed} of ${frames.length} story specimens`);
    }
    return done;
  };

  // Looks every tick while a specimen is still running (nothing tells the sheet
  // when a frame's own harness finishes), and not at all once every one has.
  let timer = 0;
  const look = () => {
    if (check()) {
      clearInterval(timer);
      timer = 0;
    } else if (!timer) {
      timer = setInterval(look, 100);
    }
  };
  frames.forEach((frame) => frame.addEventListener("load", () => setTimeout(look, 50)));
  look();
})();
