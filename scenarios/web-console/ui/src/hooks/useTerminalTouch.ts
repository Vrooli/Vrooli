import { useCallback, useEffect, useRef, useState } from "react";
import type { Terminal } from "@xterm/xterm";

const INTERACTIVE_TOUCH_TARGET = "button, a[href], input, textarea, select, [role='button'], [role='menuitem'], [contenteditable='true']";
import {
  TOUCH_MOVE_THRESHOLD_PX,
  TOUCH_LONG_PRESS_MS,
  TOUCH_TAP_MAX_MS,
  TOUCH_DOUBLE_TAP_MS,
  TOUCH_SCROLL_CANCEL_PX,
  TOUCH_SCROLL_MIN_VELOCITY,
} from "../consts/config";
import { createLineAccumulator, createScrollController, decayTouchScrollVelocity, terminalCellHeight, touchScrollVelocity } from "../lib/terminalScroll";
import { writeText } from "../lib/clipboard";
import { clampFontSize } from "../lib/fontSizeUtils";
import { logActionFailure } from "../lib/errors";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface UseTerminalTouchOptions {
  terminal: Terminal | null;
  containerRef: React.RefObject<HTMLDivElement | null>;
  enabled?: boolean;
  /** Fired on right-click (desktop) or long-press-release without drag (mobile). */
  onContextMenu?: (x: number, y: number) => void;
  /**
   * Send synthetic terminal control bytes. Controls are best-effort and
   * deliberately bypass the reliable stdin gate.
   */
  sendControl?: (data: string) => boolean;
  /**
   * The production scroll seam, supplied by `useTerminalSession`. Prefer it:
   * it is the only path wired to every scroll transport.
   */
  scrollBy?: (lines: number, source: "touch") => void;
  /**
   * Server-side scrolling for standalone use without `scrollBy`. Without it a
   * pane that has no client scrollback and no mouse tracking — which is every
   * tmux-backed pane running a program that does not request the mouse — has
   * nothing that can scroll it, and touch drags do nothing at all.
   */
  sendScroll?: (lines: number) => boolean;
  fontSize?: number;
  isFollower?: boolean;
  onFontSizeCommit?: (size: number) => void;
  /** Injectable monotonic clock for deterministic momentum decay tests. */
  now?: () => number;
  /** Shows the live pinch preview while the gesture is active. */
  onFontSizePreview?: (size: number | null) => void;
  /**
   * A plain tap/click (no drag, no long-press) at these viewport coordinates.
   * Return true if it landed on a link and was consumed — the gesture layer
   * then suppresses focus/keyboard so the link action menu can take over.
   */
  onLinkActivate?: (clientX: number, clientY: number) => boolean;
  /** Whether a link sits under these coordinates — drives the hover cursor. */
  isOverLink?: (clientX: number, clientY: number) => boolean;
}

export interface UseTerminalTouchReturn {
  /** Whether a text selection is currently active (drives copy button). */
  hasSelection: boolean;
  /** Copy current selection to clipboard. Returns true on success. */
  copySelection: () => Promise<boolean>;
  /** Clear the active selection. */
  clearSelection: () => void;
}

/** Internal gesture states tracked via ref (no re-renders). */
type GestureState =
  | { type: "idle" }
  | {
      type: "pending";
      touchId: number;
      startX: number;
      startY: number;
      startTime: number;
      longPressTimer: ReturnType<typeof setTimeout>;
    }
  | {
      type: "scrolling";
      touchId: number;
      startX: number;
      startY: number;
      lastY: number;
      lastTime: number;
      velocity: number;
      /** Cumulative distance scrolled (px). Once this exceeds
       *  TOUCH_SCROLL_CANCEL_PX the long-press timer is cancelled — the
       *  gesture is clearly an intentional scroll, not tremor. */
      cumulativeDist: number;
      /** Sub-row travel not yet converted into a scroll, in rows. Without it
       *  a slow drag scrolls nothing at all: `lastY` advances to the finger on
       *  every move, so any sample that rounds to zero rows is discarded, and
       *  a 3px-per-event drag discards all of its travel forever. */
      scrollResidual: number;
      /** The long-press timer is kept alive for small movements (hand tremor)
       *  but cancelled once cumulativeDist proves real scroll intent. */
      longPressTimer: ReturnType<typeof setTimeout> | null;
    }
  | {
      type: "selecting";
      touchId: number;
      anchorCol: number;
      anchorRow: number;
      hasDragged: boolean;
    }
  | {
      type: "pinching";
      firstId: number;
      secondId: number;
      initialDistance: number;
      initialFontSize: number;
      pendingFontSize: number;
    };

/** Pending double-tap detection tracked separately. */
interface DoubleTapState {
  time: number;
  x: number;
  y: number;
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/**
 * Convert a touch point (client coords) to terminal cell coordinates
 * by dividing the .xterm-screen element dimensions by cols/rows.
 */
export function touchToCell(
  terminal: Terminal,
  container: HTMLElement,
  clientX: number,
  clientY: number,
): { col: number; row: number } {
  const screenEl = container.querySelector<HTMLElement>(".xterm-screen");
  if (!screenEl) return { col: 0, row: 0 };

  const rect = screenEl.getBoundingClientRect();
  const cellWidth = rect.width / terminal.cols;
  const cellHeight = rect.height / terminal.rows;

  const col = Math.floor((clientX - rect.left) / cellWidth);
  const row = Math.floor((clientY - rect.top) / cellHeight);

  return {
    col: Math.max(0, Math.min(col, terminal.cols - 1)),
    row: Math.max(0, Math.min(row, terminal.rows - 1)),
  };
}

/**
 * Find word boundaries around `col` in `text`.
 * Returns [startCol, endCol) or null if col is on whitespace.
 */
export function findWordBoundaries(
  text: string,
  col: number,
): [number, number] | null {
  if (col < 0 || col >= text.length) return null;
  const ch = text.charAt(col);
  if (/\s/.test(ch)) return null;

  const wordRe = /\S/;
  let start = col;
  while (start > 0 && wordRe.test(text.charAt(start - 1))) start--;
  let end = col;
  while (end < text.length - 1 && wordRe.test(text.charAt(end + 1))) end++;

  return [start, end + 1];
}

/** Get the tracked touch from changedTouches matching the current gesture. */
function findGestureTouch(
  e: TouchEvent,
  g: GestureState,
): Touch | undefined {
  if (g.type === "idle" || g.type === "pinching") return undefined;
  const id = g.touchId;
  for (let i = 0; i < e.changedTouches.length; i++) {
    const t = e.changedTouches[i] as Touch | undefined;
    if (t && t.identifier === id) return t;
  }
  return undefined;
}

function touchById(touches: TouchList | Touch[], id: number): Touch | undefined {
  for (let i = 0; i < touches.length; i += 1) {
    const touch = touches[i];
    if (touch && touch.identifier === id) return touch;
  }
  return undefined;
}

function touchDistance(first: Touch, second: Touch): number {
  return Math.hypot(first.clientX - second.clientX, first.clientY - second.clientY);
}

// ---------------------------------------------------------------------------
// Hook
// ---------------------------------------------------------------------------

export function useTerminalTouch({
  terminal,
  containerRef,
  enabled = true,
  onContextMenu,
  sendControl,
  scrollBy,
  sendScroll,
  fontSize = 14,
  isFollower = false,
  onFontSizeCommit,
  onFontSizePreview,
  onLinkActivate,
  isOverLink,
  now = () => performance.now(),
}: UseTerminalTouchOptions): UseTerminalTouchReturn {
  const [hasSelection, setHasSelection] = useState(false);
  const gestureRef = useRef<GestureState>({ type: "idle" });
  const doubleTapRef = useRef<DoubleTapState | null>(null);
  const momentumRafRef = useRef<number | null>(null);
  const onContextMenuRef = useRef(onContextMenu);
  onContextMenuRef.current = onContextMenu;
  const onLinkActivateRef = useRef(onLinkActivate);
  onLinkActivateRef.current = onLinkActivate;
  const isOverLinkRef = useRef(isOverLink);
  isOverLinkRef.current = isOverLink;
  const sendControlRef = useRef(sendControl);
  sendControlRef.current = sendControl;
  const scrollByRef = useRef(scrollBy);
  scrollByRef.current = scrollBy;
  const sendScrollRef = useRef(sendScroll);
  sendScrollRef.current = sendScroll;
  const terminalRef = useRef<Terminal | null>(terminal);
  terminalRef.current = terminal;
  const fallbackScrollControllerRef = useRef<ReturnType<typeof createScrollController> | null>(null);

  // ---- Clipboard helpers ----

  const copySelection = useCallback(async (): Promise<boolean> => {
    if (!terminal) return false;
    const text = terminal.getSelection();
    if (!text) return false;
    const result = await writeText(text);
    return result.ok;
  }, [terminal]);

  const clearSelection = useCallback(() => {
    terminal?.clearSelection();
    setHasSelection(false);
  }, [terminal]);

  // ---- Cancel helpers ----

  const cancelMomentum = useCallback(() => {
    if (momentumRafRef.current !== null) {
      cancelAnimationFrame(momentumRafRef.current);
      momentumRafRef.current = null;
    }
  }, []);

  const resetGesture = useCallback(() => {
    const g = gestureRef.current;
    if (g.type === "pending") clearTimeout(g.longPressTimer);
    if (g.type === "scrolling" && g.longPressTimer !== null) clearTimeout(g.longPressTimer);
    if (g.type === "pinching") onFontSizePreview?.(null);
    gestureRef.current = { type: "idle" };
  }, [onFontSizePreview]);

  // ---- Main effect: attach touch listeners ----

  useEffect(() => {
    if (!terminal || !containerRef.current || !enabled) return;

    // Alias for use in closures — guaranteed non-null by the guard above.
    const term: Terminal = terminal;
    const container: HTMLDivElement = containerRef.current;

    // Set touch-action: none on the xterm canvas surface
    const screenEl = container.querySelector<HTMLElement>(".xterm-screen");
    if (screenEl) {
      screenEl.style.touchAction = "none";
    }

    const cellH = (): number => terminalCellHeight(term, container);

    function scrollTerminal(lines: number) {
      const providedScrollBy = scrollByRef.current;
      if (providedScrollBy) {
        providedScrollBy(lines, "touch");
        return;
      }
      if (fallbackScrollControllerRef.current === null) {
        fallbackScrollControllerRef.current = createScrollController(
          () => terminalRef.current,
          (data) => sendControlRef.current?.(data) ?? false,
          {
            sendScroll: (lines) => sendScrollRef.current?.(lines) ?? false,
            onAcknowledgementTimeout: () => logActionFailure("terminal.scroll.acknowledgement", {
              message: "Terminal scroll acknowledgements stalled",
              code: "dependency_timeout",
              category: "dependency",
            }),
          },
        );
      }
      fallbackScrollControllerRef.current.scrollBy(lines, "touch");
    }

    // ---- Momentum scroll ----
    function startMomentum(velocity: number) {
      cancelMomentum();
      let v = velocity;
      let lastFrameAt = now();
      const momentumLines = createLineAccumulator();
      const tick = () => {
        const timestamp = now();
        const elapsed = Math.max(1, timestamp - lastFrameAt);
        lastFrameAt = timestamp;
        v = decayTouchScrollVelocity(v, elapsed);
        if (Math.abs(v) < TOUCH_SCROLL_MIN_VELOCITY) {
          momentumRafRef.current = null;
          return;
        }
        const ch = cellH();
        if (ch > 0) {
          const lines = momentumLines.consume(v / ch);
          if (lines !== 0) scrollTerminal(lines);
        }
        momentumRafRef.current = requestAnimationFrame(tick);
      };
      momentumRafRef.current = requestAnimationFrame(tick);
    }

    // ---- Word select (double-tap) ----
    function selectWordAt(col: number, row: number) {
      const bufferRow = row + term.buffer.active.viewportY;
      const line = term.buffer.active.getLine(bufferRow);
      if (!line) return;
      const text = line.translateToString();
      const bounds = findWordBoundaries(text, col);
      if (bounds) {
        term.select(bounds[0], row, bounds[1] - bounds[0]);
        setHasSelection(true);
      }
    }

    // ---- Touch handlers ----

    function onTouchStart(e: TouchEvent) {
      if (e.touches.length === 2 && !isFollower && onFontSizeCommit) {
        const first = e.touches[0];
        const second = e.touches[1];
        if (first && second) {
          cancelMomentum();
          resetGesture();
          const initialDistance = touchDistance(first, second);
          gestureRef.current = {
            type: "pinching",
            firstId: first.identifier,
            secondId: second.identifier,
            initialDistance,
            initialFontSize: fontSize,
            pendingFontSize: fontSize,
          };
          e.preventDefault();
        }
        return;
      }
      // Only track single-finger gestures after pinch detection.
      if (e.touches.length !== 1) return;
      const touch = e.touches[0] as Touch | undefined;
      if (!touch) return;

      // The gesture layer owns touches on the terminal surface. Controls
      // drawn over it own their touches so the browser can dispatch click.
      const target = e.target as HTMLElement | null;
      if (target?.closest(INTERACTIVE_TOUCH_TARGET)) return;

      // Cancel any running momentum
      cancelMomentum();

      // Clear previous gesture if any
      resetGesture();

      const now = performance.now();

      // Check for double-tap
      const prev = doubleTapRef.current;
      if (
        prev &&
        now - prev.time < TOUCH_DOUBLE_TAP_MS &&
        Math.abs(touch.clientX - prev.x) < TOUCH_MOVE_THRESHOLD_PX * 2 &&
        Math.abs(touch.clientY - prev.y) < TOUCH_MOVE_THRESHOLD_PX * 2
      ) {
        doubleTapRef.current = null;
        const { col, row } = touchToCell(
          term,
          container,
          touch.clientX,
          touch.clientY,
        );
        selectWordAt(col, row);
        // Open context menu at the double-tap location so the user can
        // immediately Copy/Speak the selected word.
        onContextMenuRef.current?.(touch.clientX, touch.clientY);
        e.preventDefault();
        return;
      }

      // Start long-press timer.
      // This timer fires after TOUCH_LONG_PRESS_MS and accepts both
      // "pending" and "scrolling" states — hand tremor during a hold
      // easily exceeds the 8px movement threshold.  However, once the
      // finger travels beyond TOUCH_SCROLL_CANCEL_PX the timer is
      // cancelled (in onTouchMove) because that much movement is clearly
      // an intentional scroll, not tremor.
      const longPressTimer = setTimeout(() => {
        const g = gestureRef.current;
        if (g.type !== "pending" && g.type !== "scrolling") return;

        // Enter selection mode at the *original* touch-down position,
        // not the current finger position (which may have drifted).
        const { col, row } = touchToCell(term, container, g.startX, g.startY);

        // Haptic feedback is optional across browsers.
        const vibrate = Reflect.get(navigator, "vibrate");
        if (typeof vibrate === "function") vibrate.call(navigator, [30]);

        term.select(col, row, 1);
        setHasSelection(true);

        gestureRef.current = {
          type: "selecting",
          touchId: g.touchId,
          anchorCol: col,
          anchorRow: row,
          // If the finger already moved (was scrolling), mark as dragged
          // so onTouchEnd keeps the selection instead of showing only the
          // context menu.
          hasDragged: g.type === "scrolling",
        };
      }, TOUCH_LONG_PRESS_MS);

      gestureRef.current = {
        type: "pending",
        touchId: touch.identifier,
        startX: touch.clientX,
        startY: touch.clientY,
        startTime: now,
        longPressTimer,
      };
    }

    function onTouchMove(e: TouchEvent) {
      const g = gestureRef.current;
      if (g.type === "pinching") {
        const first = touchById(e.touches, g.firstId);
        const second = touchById(e.touches, g.secondId);
        if (!first || !second || g.initialDistance <= 0) return;
        const scale = touchDistance(first, second) / g.initialDistance;
        if (Math.abs(scale - 1) >= 0.03) {
          const preview = clampFontSize(g.initialFontSize + (scale - 1) * 12);
          g.pendingFontSize = preview;
          // Preview only. The font authority commits once on touch end.
          term.options.fontSize = preview;
          onFontSizePreview?.(preview);
        }
        e.preventDefault();
        return;
      }
      const touch = findGestureTouch(e, g);
      if (!touch) return;

      if (g.type === "pending") {
        const dx = touch.clientX - g.startX;
        const dy = touch.clientY - g.startY;
        const dist = Math.sqrt(dx * dx + dy * dy);

        if (dist > TOUCH_MOVE_THRESHOLD_PX) {
          // Moved beyond threshold — transition to scrolling. Keep the
          // long-press timer alive for now (could be hand tremor); it will
          // be cancelled once cumulativeDist exceeds TOUCH_SCROLL_CANCEL_PX.
          gestureRef.current = {
            type: "scrolling",
            touchId: g.touchId,
            startX: g.startX,
            startY: g.startY,
            lastY: touch.clientY,
            lastTime: performance.now(),
            velocity: 0,
            cumulativeDist: dist,
            scrollResidual: 0,
            longPressTimer: g.longPressTimer,
          };
          e.preventDefault();
        }
      } else if (g.type === "scrolling") {
        const deltaY = g.lastY - touch.clientY; // positive = finger up = scroll down
        const now = performance.now();
        const dt = now - g.lastTime;

        // Track cumulative scroll distance and cancel long-press timer
        // once the finger has clearly moved beyond tremor range.
        g.cumulativeDist += Math.abs(deltaY);
        if (g.longPressTimer !== null && g.cumulativeDist > TOUCH_SCROLL_CANCEL_PX) {
          clearTimeout(g.longPressTimer);
          g.longPressTimer = null;
        }

        const ch = cellH();
        if (ch > 0) {
          // Work in rows, not pixels, so the carried remainder survives a
          // font-size change mid-gesture.
          const total = g.scrollResidual + deltaY / ch;
          const lines = Math.round(total);
          g.scrollResidual = total - lines;
          if (lines !== 0) {
            scrollTerminal(lines);
          }
        }
        // Track samples on every move. Momentum normalizes decay by elapsed
        // time, so display refresh rate no longer changes fling distance.
        g.velocity = touchScrollVelocity(deltaY, dt);
        g.lastY = touch.clientY;
        g.lastTime = now;
        e.preventDefault();
      } else if (g.type === "selecting") {
        g.hasDragged = true;
        const { col, row } = touchToCell(
          term,
          container,
          touch.clientX,
          touch.clientY,
        );

        // Compute selection from anchor to current position
        const colDelta = col - g.anchorCol;
        const rowDelta = row - g.anchorRow;
        const length = rowDelta * term.cols + colDelta;

        if (length >= 0) {
          term.select(g.anchorCol, g.anchorRow, Math.max(1, length + 1));
        } else {
          // Selecting backwards: anchor at current position
          term.select(col, row, -length + 1);
        }
        setHasSelection(true);
        e.preventDefault();
      }
    }

    function onTouchEnd(e: TouchEvent) {
      const g = gestureRef.current;
      if (g.type === "pinching") {
        if (g.pendingFontSize !== g.initialFontSize) {
          onFontSizeCommit?.(g.pendingFontSize);
        }
        onFontSizePreview?.(null);
        gestureRef.current = { type: "idle" };
        e.preventDefault();
        return;
      }
      const touch = findGestureTouch(e, g);
      if (!touch) return;

      if (g.type === "pending") {
        clearTimeout(g.longPressTimer);
        const elapsed = performance.now() - g.startTime;

        if (elapsed < TOUCH_TAP_MAX_MS) {
          // A tap on a link opens its action menu instead of focusing the
          // terminal. Suppress focus and the double-tap arm so the keyboard
          // does not pop and a second tap does not start a word selection.
          if (onLinkActivateRef.current?.(touch.clientX, touch.clientY)) {
            doubleTapRef.current = null;
            e.preventDefault();
            gestureRef.current = { type: "idle" };
            return;
          }
          // Record for potential double-tap
          doubleTapRef.current = {
            time: performance.now(),
            x: touch.clientX,
            y: touch.clientY,
          };
          // Single-tap: focus terminal.
          // preventDefault suppresses the synthetic click the browser would
          // fire ~300ms later.  By that time the virtual keyboard has opened
          // and the terminal container has shrunk, so the click coordinates
          // may land outside the terminal and blur it.
          e.preventDefault();
          // Signal typing intent to the browser by temporarily allowing the
          // virtual keyboard. xterm's textarea defaults to inputMode="none"
          // (set in TerminalPane.tsx) to suppress the keyboard on programmatic
          // focus. A direct tap is the strongest signal that the user wants
          // to type, so we flip to inputMode="" before focusing. The blur
          // handler in TerminalPane.tsx will reset it back to "none" when
          // the terminal later loses focus.
          if (term.textarea) {
            term.textarea.inputMode = "";
          }
          term.focus();
        }
      } else if (g.type === "scrolling") {
        // Clean up the long-press timer if it's still alive
        if (g.longPressTimer !== null) clearTimeout(g.longPressTimer);
        // Start momentum scroll if there's velocity
        if (Math.abs(g.velocity) > TOUCH_SCROLL_MIN_VELOCITY) {
          startMomentum(g.velocity);
        }
      } else if (g.type === "selecting") {
        if (!g.hasDragged) {
          // Long-press without drag: show context menu instead of keeping
          // the single-character selection.
          term.clearSelection();
          setHasSelection(false);
          onContextMenuRef.current?.(touch.clientX, touch.clientY);
        }
        if (g.hasDragged) {
          // Long-press + drag completed a selection — open context menu at
          // the release point so the user can Copy/Speak the selected text.
          onContextMenuRef.current?.(touch.clientX, touch.clientY);
        }
      }

      gestureRef.current = { type: "idle" };
    }

    function onTouchCancel() {
      resetGesture();
    }

    // Right-click context menu (desktop)
    function onContextMenuEvent(e: MouseEvent) {
      e.preventDefault();
      onContextMenuRef.current?.(e.clientX, e.clientY);
    }

    // Desktop mouse-drag selection: after mouseup, check if xterm has a
    // selection and auto-open the context menu at the release point.
    function onMouseUp(e: MouseEvent) {
      // Small delay lets xterm finalize the selection before we read it.
      requestAnimationFrame(() => {
        const sel = term.getSelection();
        if (sel) {
          setHasSelection(true);
          onContextMenuRef.current?.(e.clientX, e.clientY);
          return;
        }
        // A plain click with no selection may be a link activation.
        onLinkActivateRef.current?.(e.clientX, e.clientY);
      });
    }

    // Desktop hover affordance: show a pointer cursor over a link. Recompute
    // only when the pointer crosses into a new cell to keep this cheap.
    let lastHoverCol = -1;
    let lastHoverRow = -1;
    function onMouseMove(e: MouseEvent) {
      if (!isOverLinkRef.current) return;
      const { col, row } = touchToCell(term, container, e.clientX, e.clientY);
      if (col === lastHoverCol && row === lastHoverRow) return;
      lastHoverCol = col;
      lastHoverRow = row;
      container.style.cursor = isOverLinkRef.current(e.clientX, e.clientY) ? "pointer" : "";
    }

    // Sync hasSelection with xterm's native selection state (covers desktop
    // mouse selection, programmatic select/clear, and Ctrl+Shift+A).
    const selectionDisposable = term.onSelectionChange(() => {
      const sel = term.getSelection();
      setHasSelection(!!sel);
    });

    // Attach in capture phase to intercept before xterm's bundled gesture system
    container.addEventListener("touchstart", onTouchStart, { capture: true });
    container.addEventListener("touchmove", onTouchMove, {
      capture: true,
      passive: false,
    });
    container.addEventListener("touchend", onTouchEnd, { capture: true });
    container.addEventListener("touchcancel", onTouchCancel, { capture: true });
    container.addEventListener("contextmenu", onContextMenuEvent);
    container.addEventListener("mouseup", onMouseUp);
    container.addEventListener("mousemove", onMouseMove);

    return () => {
      container.removeEventListener("touchstart", onTouchStart, {
        capture: true,
      });
      container.removeEventListener("touchmove", onTouchMove, {
        capture: true,
      });
      container.removeEventListener("touchend", onTouchEnd, { capture: true });
      container.removeEventListener("touchcancel", onTouchCancel, {
        capture: true,
      });
      container.removeEventListener("contextmenu", onContextMenuEvent);
      container.removeEventListener("mouseup", onMouseUp);
      container.removeEventListener("mousemove", onMouseMove);
      container.style.cursor = "";
      selectionDisposable.dispose();

      // Clean up touch-action style
      if (screenEl) {
        screenEl.style.touchAction = "";
      }

      cancelMomentum();
      resetGesture();
    };
    // containerRef is a stable ref — its .current is read inside the effect.
    // cancelMomentum and resetGesture are stable useCallback([]) refs.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [terminal, enabled]);

  return { hasSelection, copySelection, clearSelection };
}
