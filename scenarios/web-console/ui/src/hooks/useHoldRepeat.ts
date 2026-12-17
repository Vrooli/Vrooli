import { useCallback, useEffect, useRef } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";

interface UseHoldRepeatOptions {
  onFire: (repeating?: boolean) => void;
  /** ms before auto-repeat begins after the initial press. */
  initialDelayMs?: number;
  /** ms between repeats once repeating. */
  repeatIntervalMs?: number;
  /** Inside a swipe strip, wait for touch release or hold before firing. */
  deferTouch?: boolean;
}

/**
 * Press-and-hold key repeat for buttons. Fires once on pointerdown, then
 * after initialDelayMs begins firing at repeatIntervalMs until pointerup,
 * pointercancel, or pointerleave. Mirrors OS "typematic" arrow-key behavior
 * so mobile users can hold an arrow button instead of tapping repeatedly.
 *
 * The returned handlers are intended to be spread directly onto a <button>.
 * No onClick binding is needed — pointerdown calls preventDefault, and the
 * hook invokes onFire itself on the initial press.
 */
export function useHoldRepeat({
  onFire,
  initialDelayMs = 400,
  repeatIntervalMs = 40,
  deferTouch = false,
}: UseHoldRepeatOptions) {
  const delayTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const repeatTimerRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const pendingTouch = useRef<number | null>(null);

  // Keep the latest onFire in a ref so the pointer handlers stay stable
  // across re-renders without re-subscribing timers.
  const onFireRef = useRef(onFire);
  useEffect(() => {
    onFireRef.current = onFire;
  }, [onFire]);

  const stop = useCallback(() => {
    pendingTouch.current = null;
    if (delayTimerRef.current !== null) {
      clearTimeout(delayTimerRef.current);
      delayTimerRef.current = null;
    }
    if (repeatTimerRef.current !== null) {
      clearInterval(repeatTimerRef.current);
      repeatTimerRef.current = null;
    }
  }, []);

  // Ensure any live timers are cleared if the component unmounts mid-hold.
  useEffect(() => stop, [stop]);

  const onPointerDown = useCallback(
    (e: ReactPointerEvent) => {
      if (e.pointerType === "mouse" && e.button !== 0) return;

      // Block the browser from shifting focus to the button — the terminal
      // must keep focus so the virtual keyboard stays up and keystrokes
      // route to xterm.
      e.preventDefault();

      stop();

      if (deferTouch && e.pointerType === "touch") pendingTouch.current = e.pointerId;
      else onFireRef.current();

      delayTimerRef.current = setTimeout(() => {
        delayTimerRef.current = null;
        const firstTouchPress = pendingTouch.current !== null;
        pendingTouch.current = null;
        repeatTimerRef.current = setInterval(() => {
          onFireRef.current(true);
        }, repeatIntervalMs);
        if (firstTouchPress) onFireRef.current();
      }, initialDelayMs);
    },
    [deferTouch, initialDelayMs, repeatIntervalMs, stop],
  );

  const onPointerUp = useCallback((event: ReactPointerEvent) => {
    const tap = pendingTouch.current !== null && pendingTouch.current === event.pointerId;
    stop();
    if (tap) onFireRef.current();
  }, [stop]);
  const onPointerCancel = useCallback(() => stop(), [stop]);
  const onPointerLeave = useCallback(() => stop(), [stop]);

  return { onPointerDown, onPointerUp, onPointerCancel, onPointerLeave };
}
