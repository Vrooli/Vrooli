// @ts-check
/**
 * Gesture transport only. The host composites the iframe; never scale, measure,
 * or change scrolling geometry inside the authored document during a pinch.
 * @param {Window} previewWindow
 * @param {boolean} [frameRelative] Let the host map frame-relative points when the sandbox masks or translates screen coordinates.
 * @returns {() => void}
 */
export function installHtmlPreviewPinch(previewWindow, frameRelative = false) {
  const document = previewWindow.document;
  const root = document.documentElement;
  const originalTouchAction = root.style.touchAction;
  let panEnabled = false;
  let pinching = false;
  let panning = false;
  /** @param {Record<string, unknown>} message */
  const send = (message) => { previewWindow.parent.postMessage({ type: "fv-html-gesture", ...message }, "*"); };
  /** @param {Touch} finger */
  const point = (finger) => frameRelative
    ? { x: finger.clientX, y: finger.clientY, client: true }
    : { x: finger.screenX, y: finger.screenY };
  /** @param {TouchEvent} event */
  const pair = (event) => {
    if (event.touches.length !== 2) return null;
    const a = event.touches[0];
    const b = event.touches[1];
    if (!a || !b) return null;
    const localX = (a.clientX + b.clientX) / 2, localY = (a.clientY + b.clientY) / 2;
    const first = point(a), second = point(b);
    const distance = Math.hypot(second.x - first.x, second.y - first.y);
    return distance > 0 ? {
      distance, localX, localY,
      x: (first.x + second.x) / 2, y: (first.y + second.y) / 2,
      ...(frameRelative && { client: true }),
    } : null;
  };
  /** @param {TouchEvent} event */
  const onStart = (event) => {
    const touches = pair(event);
    pinching = !!touches;
    panning = !touches && panEnabled && event.touches.length === 1;
    if (touches) {
      if (event.cancelable) event.preventDefault();
      send({ kind: "pinch-start", ...touches });
    } else if (panning && event.touches[0]) {
      send({ kind: "pan-start", ...point(event.touches[0]) });
    }
  };
  /** @param {TouchEvent} event */
  const onMove = (event) => {
    const touches = pair(event);
    const finger = event.touches[0];
    if (pinching && touches) {
      if (event.cancelable) event.preventDefault();
      send({ kind: "pinch-move", distance: touches.distance, x: touches.x, y: touches.y, ...(touches.client && { client: true }) });
    } else if (panning && event.touches.length === 1 && finger) {
      if (event.cancelable) event.preventDefault();
      send({ kind: "pan-move", ...point(finger) });
    }
  };
  /** @param {TouchEvent} event */
  const onEnd = (event) => {
    pinching = false;
    const finger = event.touches.length === 1 ? event.touches[0] : undefined;
    panning = panEnabled && !!finger;
    send({ kind: "end" });
    if (panning && finger) send({ kind: "pan-start", ...point(finger) });
  };
  const onCancel = () => { pinching = false; panning = false; send({ kind: "cancel" }); };
  /** @param {WheelEvent} event */
  const onWheel = (event) => {
    if (!event.ctrlKey) return;
    if (event.cancelable) event.preventDefault();
    send({ kind: "wheel", localX: event.clientX, localY: event.clientY, delta: event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? previewWindow.innerHeight : 1) });
  };
  /** @param {MessageEvent} event */
  const onMessage = (event) => {
    if (event.source !== previewWindow.parent || !event.data || event.data.type !== "fv-html-inspection") return;
    if (typeof event.data.pan === "boolean") {
      panEnabled = event.data.pan;
      root.style.touchAction = panEnabled ? "none" : "pan-x pan-y";
    }
    if (typeof event.data.scrollX === "number" && Number.isFinite(event.data.scrollX) && typeof event.data.scrollY === "number" && Number.isFinite(event.data.scrollY)) {
      previewWindow.scrollBy({ left: event.data.scrollX, top: event.data.scrollY, behavior: "instant" });
    }
  };
  root.style.touchAction = "pan-x pan-y";
  document.addEventListener("touchstart", onStart, { passive: false, capture: true });
  document.addEventListener("touchmove", onMove, { passive: false, capture: true });
  document.addEventListener("touchend", onEnd, true);
  document.addEventListener("touchcancel", onCancel, true);
  document.addEventListener("wheel", onWheel, { passive: false, capture: true });
  previewWindow.addEventListener("message", onMessage);
  send({ kind: "ready" });
  return () => {
    document.removeEventListener("touchstart", onStart, true);
    document.removeEventListener("touchmove", onMove, true);
    document.removeEventListener("touchend", onEnd, true);
    document.removeEventListener("touchcancel", onCancel, true);
    document.removeEventListener("wheel", onWheel, true);
    previewWindow.removeEventListener("message", onMessage);
    root.style.touchAction = originalTouchAction;
  };
}
