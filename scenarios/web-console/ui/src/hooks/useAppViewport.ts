import { useEffect, useRef } from "react";
import { useViewportEnvironment } from "@vrooli/react-component-library/useViewportEnvironment/1";

/** Project shared viewport state into Web Console's app-shell contract. */
export function useAppViewport(options: { onKeyboardChange?: (open: boolean) => void } = {}): void {
  const viewport = useViewportEnvironment();
  const keyboardListenerRef = useRef(options.onKeyboardChange);
  const publishedKeyboardRef = useRef<boolean | null>(null);
  keyboardListenerRef.current = options.onKeyboardChange;

  useEffect(() => {
    const root = document.documentElement.style;
    // visualViewport can remain keyboard-shrunken for a frame (and on some
    // iOS/WebKit paths until the next interaction) after the keyboard has
    // already been dismissed.  Using that value while keyboardVisible is
    // false strands the whole shell in the upper part of the screen.  The
    // layout viewport is the stable app height; only adopt the smaller visual
    // height once the shared detector has positively established a keyboard.
    const appHeight = viewport.keyboardVisible ? viewport.visibleHeight : viewport.frameHeight ?? viewport.layoutHeight;
    root.setProperty("--wc-app-height", `${String(appHeight)}px`);
    root.setProperty("--wc-safe-top", "env(safe-area-inset-top)");
    root.setProperty("--wc-safe-left", "env(safe-area-inset-left)");
    root.setProperty("--wc-safe-right", "env(safe-area-inset-right)");
    // The library decides whether the app's bottom edge is the screen's (it
    // is not while the keyboard is up, or in an installed iOS app that stops
    // short); its overlays read that answer themselves, the shell reads it here.
    root.setProperty("--wc-safe-bottom", viewport.reachesScreenBottom ? "env(safe-area-inset-bottom)" : "0px");

    if (publishedKeyboardRef.current !== viewport.keyboardVisible) {
      publishedKeyboardRef.current = viewport.keyboardVisible;
      keyboardListenerRef.current?.(viewport.keyboardVisible);
    }

    // Correct only a demonstrated browser pan. Calling scrollTo for every
    // viewport signal creates a feedback loop that can move an idle overlay.
    // Pinch zoom intentionally moves the visual viewport inside the layout
    // viewport. Reset only browser panning at the normal scale; doing this
    // while magnified would pull the user's view back to the page origin.
    if (Math.abs(viewport.scale - 1) < 0.01 && (window.scrollX !== 0 || window.scrollY !== 0 || viewport.offsetLeft !== 0 || viewport.offsetTop !== 0)) {
      window.scrollTo(0, 0);
    }
  }, [viewport.frameHeight, viewport.layoutHeight, viewport.keyboardInset, viewport.keyboardVisible, viewport.offsetLeft, viewport.offsetTop, viewport.reachesScreenBottom, viewport.visibleHeight]);

  useEffect(() => () => {
    const root = document.documentElement.style;
    root.removeProperty("--wc-app-height");
    root.removeProperty("--wc-safe-top");
    root.removeProperty("--wc-safe-bottom");
    root.removeProperty("--wc-safe-left");
    root.removeProperty("--wc-safe-right");
    publishedKeyboardRef.current = null;
  }, []);
}
