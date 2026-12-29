import { parseActivity, readActivity, validSize } from "./activity.js";
import type { ActivityEvent, ActivityKind, OpenStream, Presentation, PresentationOptions, Size } from "./activity.js";
import { Motion, type Pace } from "./motion.js";
import { paint } from "./paint.js";

export { parseActivity };
export type { ActivityEvent, ActivityKind, OpenStream, Point, Presentation, PresentationMode, PresentationOptions, Size } from "./activity.js";

const disabled: Presentation = { show() {}, follow() {}, clear() {}, destroy() {} };

/** Own one transparent overlay for one visible, authorized turn. The host owns access and input. */
export function createPresentation(canvas: HTMLCanvasElement, options: PresentationOptions): Presentation {
  const doc = canvas.ownerDocument;
  const win = doc.defaultView;
  canvas.style.pointerEvents = "none";
  canvas.setAttribute("aria-hidden", "true");
  if (!win || options.mode === "off") return disabled;
  let context: CanvasRenderingContext2D | null;
  try {
    context = canvas.getContext("2d");
  } catch {
    return disabled;
  }
  if (!context) return disabled;
  return attach(canvas, context, win, options);
}

function attach(
  canvas: HTMLCanvasElement,
  ctx: CanvasRenderingContext2D,
  win: Window & typeof globalThis,
  options: PresentationOptions,
): Presentation {
  const doc = canvas.ownerDocument;
  const media = win.matchMedia?.("(prefers-reduced-motion: reduce)");
  const pace = (): Pace => media?.matches || options.reducedMotion || options.mode === "instant"
    ? "instant" : options.mode === "demonstration" ? "demonstration" : "natural";

  let motion = new Motion(pace());
  let box: Size = { width: 0, height: 0 };
  let family = "system-ui, sans-serif";
  let intersecting = !win.IntersectionObserver;
  let awaitingVisibility = !intersecting;
  let pending: ActivityEvent | undefined;
  let active = false;
  let destroyed = false;
  let suspended = false;
  let open: OpenStream | undefined;
  let stream: AbortController | undefined;
  let animation: number | undefined;
  let alarm: number | undefined;
  let said = "";
  let lastAnnouncement = -Infinity;

  function announce(message: string) {
    if (!options.onAnnouncement || said === message) return;
    said = message;
    options.onAnnouncement(message);
  }

  function title(kind: ActivityKind) {
    const verb = options.labels?.[kind];
    return (verb ? options.actor + " · " + verb : options.actor).slice(0, 160);
  }

  function cancelDraw() {
    if (animation !== undefined) win.cancelAnimationFrame(animation);
    if (alarm !== undefined) win.clearTimeout(alarm);
    animation = alarm = undefined;
  }

  function erase() {
    cancelDraw();
    motion.clear();
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.restore();
    lastAnnouncement = -Infinity;
    announce("");
  }

  function clear() {
    pending = undefined;
    erase();
  }

  function queue() {
    if (animation !== undefined || !active) return;
    if (alarm !== undefined) win.clearTimeout(alarm);
    alarm = undefined;
    animation = win.requestAnimationFrame(render);
  }

  function render() {
    animation = undefined;
    if (!active) return;
    const now = win.performance.now();
    const frame = motion.frame(now, options.retain && !open);
    ctx.clearRect(0, 0, box.width, box.height);
    if (!frame) {
      announce("");
      return;
    }
    const text = title(frame.kind);
    paint(ctx, box, frame, text, family);
    let next = frame.nextIn;
    if (options.onAnnouncement && frame.kind !== "move" && said !== text) {
      // Coalesce fast actions into the latest word, including in instant mode
      // where no animation will wake the screen reader after a burst.
      const wait = 550 - (now - lastAnnouncement);
      if (wait > 0) next = Math.min(next, wait);
      else {
        lastAnnouncement = now;
        announce(text);
      }
    }
    if (!active) return;
    if (next <= 0) queue();
    else if (Number.isFinite(next)) alarm = win.setTimeout(queue, next);
  }

  function display(event: ActivityEvent) {
    if (!active) return;
    const current = options.viewport();
    const size = current && { width: current.width, height: current.height };
    if (!validSize(size) || event.kind === "clear") {
      clear();
      return;
    }
    motion.present(event, size, win.performance.now());
    queue();
  }

  function stop() {
    const previous = stream;
    stream = undefined;
    previous?.abort();
    clear();
  }

  async function start(connect: OpenStream) {
    const request = new AbortController();
    stream = request;
    try {
      const response = await connect(request.signal);
      await readActivity(response, request.signal, display);
    } catch {
      // A closed, unsupported, or interrupted optional feed has no bearing on control.
    } finally {
      if (stream === request) {
        open = undefined;
        stop();
      }
    }
  }

  function reconcile() {
    const visible = !destroyed && !suspended && !doc.hidden && intersecting && box.width > 0 && box.height > 0;
    if (!visible && !options.retain && (!awaitingVisibility || doc.hidden || suspended)) pending = undefined;
    if (visible === active) return;
    active = visible;
    if (!active) {
      if (open) stop();
      else erase();
    } else if (open) {
      void start(open);
    } else if (pending) {
      display(pending);
      if (!options.retain) pending = undefined;
    }
  }

  function resize() {
    const { width, height } = canvas.getBoundingClientRect();
    if (destroyed || !Number.isFinite(width) || !Number.isFinite(height)) return;
    box = { width, height };
    if (width > 0 && height > 0) {
      // Bound the memory cost on large and high-density displays.
      const scale = Math.min(win.devicePixelRatio || 1, 2, 8192 / Math.max(width, height), Math.sqrt(4194304 / (width * height)));
      const w = Math.max(1, Math.round(width * scale));
      const h = Math.max(1, Math.round(height * scale));
      if (canvas.width !== w) canvas.width = w;
      if (canvas.height !== h) canvas.height = h;
      ctx.setTransform(w / width, 0, 0, h / height, 0, 0);
      const style = win.getComputedStyle(canvas);
      family = style.fontFamily || "system-ui, sans-serif";
      ctx.direction = style.direction === "rtl" ? "rtl" : "ltr";
    }
    reconcile();
    queue();
  }

  const sizeObserver = win.ResizeObserver && new win.ResizeObserver(resize);
  const visibleObserver = win.IntersectionObserver && new win.IntersectionObserver(entries => {
    intersecting = !!entries[entries.length - 1]?.isIntersecting;
    awaitingVisibility = false;
    reconcile();
  });
  const hide = () => { suspended = true; reconcile(); };
  const resume = () => { suspended = false; resize(); };
  const motionChange = () => {
    erase();
    motion = new Motion(pace());
    if (pending) display(pending);
  };
  sizeObserver?.observe(canvas);
  visibleObserver?.observe(canvas);
  doc.addEventListener("visibilitychange", reconcile);
  win.addEventListener("resize", resize);
  win.addEventListener("pagehide", hide);
  win.addEventListener("pageshow", resume);
  media?.addEventListener?.("change", motionChange);
  resize();

  return {
    show(value) {
      const local = options.retain && !open;
      if (destroyed || (!local && (doc.hidden || suspended))) return;
      const event = parseActivity(value);
      if (!event) return;
      if (event.kind === "clear") return clear();
      // A React layout effect can precede the first visibility report.
      // Only local diagrams retain their selection while off screen.
      if (awaitingVisibility || local) pending = event;
      display(event);
    },
    follow(connect) {
      if (destroyed) return;
      stop();
      open = connect;
      if (active) void start(connect);
    },
    clear,
    destroy() {
      if (destroyed) return;
      destroyed = true;
      active = false;
      open = undefined;
      stop();
      sizeObserver?.disconnect();
      visibleObserver?.disconnect();
      doc.removeEventListener("visibilitychange", reconcile);
      win.removeEventListener("resize", resize);
      win.removeEventListener("pagehide", hide);
      win.removeEventListener("pageshow", resume);
      media?.removeEventListener?.("change", motionChange);
    },
  };
}
export { openBrowserHistory, startHistoryPress, type BrowserHistory } from "./history.js";
