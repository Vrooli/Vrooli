import { useCallback, useEffect, useRef, useState } from "react";
import { useOutletContext } from "react-router-dom";
import type { AppNavigationGuard } from "../../components/AppShell";

export function usePreviewRequest(releasePreview?: () => void) {
  const navigationGuard = useOutletContext<AppNavigationGuard | null>();
  const request = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);

  const release = useCallback(() => {
    const active = request.current;
    request.current = null;
    active?.abort();
    releasePreview?.();
  }, [releasePreview]);

  const cancel = useCallback(() => {
    release();
    setBusy(false);
  }, [release]);

  useEffect(() => {
    const routePath = window.location.pathname;
    const onHistoryDeparture = () => {
      if (window.location.pathname !== routePath) cancel();
    };
    const unregister = navigationGuard?.registerBeforePageChange(() => {
      cancel();
      return false;
    });
    window.addEventListener("popstate", onHistoryDeparture);
    window.addEventListener("pagehide", cancel);
    return () => {
      unregister?.();
      window.removeEventListener("popstate", onHistoryDeparture);
      window.removeEventListener("pagehide", cancel);
      release();
    };
  }, [navigationGuard, release, cancel]);

  function start() {
    if (request.current) return undefined;
    const active = new AbortController();
    request.current = active;
    setBusy(true);
    return active.signal;
  }

  function finish(signal: AbortSignal) {
    if (request.current?.signal !== signal) return false;
    request.current = null;
    setBusy(false);
    return true;
  }

  return { busy, cancel, start, finish };
}
