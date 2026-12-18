import { useCallback, useEffect, useState } from "react";
import { endUsageMode, getUsageMode, startUsageMode, type UsageModeStart, type UsageModeState } from "../../api/usageMode";
import { logActionFailure, type ErrorInfo } from "../../lib/errors";

const EMPTY: UsageModeState = { modes: [], agents: [], canControl: false };

/**
 * The active usage mode, read from Web Console's own API. A failed read means
 * "no mode": the launcher must never wait on, or be blocked by, this.
 */
export function useUsageMode(enabled: boolean) {
  const [state, setState] = useState<UsageModeState>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorInfo | null>(null);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!enabled) { setState(EMPTY); return; }
    const abort = new AbortController();
    let retry: number | undefined;
    const read = (attempt = 0) => {
      getUsageMode(abort.signal).then((next) => { if (!abort.signal.aborted) setState(next); })
        .catch((cause: unknown) => {
          if (abort.signal.aborted) return;
          setState(EMPTY);
          // A brief connection change must not hide supported controls until
          // the minute refresh. Retry this read only, with a bounded budget.
          if (attempt < 2) retry = window.setTimeout(() => { read(attempt + 1); }, 1000 * (attempt + 1));
          else logActionFailure("launcher.usage_mode.get", cause);
        });
    };
    read();
    // An expiring mode must disappear on its own while the launcher is open.
    const timer = window.setInterval(() => { setRevision((value) => value + 1); }, 60_000);
    return () => { abort.abort(); window.clearTimeout(retry); window.clearInterval(timer); };
  }, [enabled, revision]);
  const run = useCallback(async (operation: string, action: () => Promise<UsageModeState>) => {
    setBusy(true); setError(null);
    try { setState(await action()); return true; } catch (cause: unknown) {
      setError(logActionFailure(operation, cause));
      return false;
    } finally { setBusy(false); }
  }, []);
  return {
    state, busy, error,
    start: useCallback((body: UsageModeStart) => run("launcher.usage_mode.start", () => startUsageMode(body)), [run]),
    end: useCallback((id: string) => run("launcher.usage_mode.end", () => endUsageMode(id)), [run]),
  };
}

export type UsageModeController = ReturnType<typeof useUsageMode>;
