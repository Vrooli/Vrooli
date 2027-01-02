import { useCallback, useEffect, useRef, useState } from "react";

import type { ChannelSetupPlatform, ChannelSetupStatus } from "../../api/channelSetup";
import { useChannelSetupStatusProvider } from "./setupStatusProvider";

/** Poll cadence while the path is incomplete, and once it is ready. */
const ACTIVE_INTERVAL_MS = 5_000;
const SETTLED_INTERVAL_MS = 30_000;

export type ChannelSetupPhase = "loading" | "live" | "unavailable";

export interface ChannelSetupSnapshot {
  readonly status: ChannelSetupStatus | undefined;
  readonly phase: ChannelSetupPhase;
  readonly checkedAt: Date | undefined;
  readonly refreshing: boolean;
  /** Force an immediate check (the "Check now" control). */
  readonly refresh: () => void;
}

export interface UseChannelSetupStatusOptions {
  /** Poll cadence while the path is incomplete. */
  readonly intervalMs?: number;
}

/**
 * Polls the channel setup status for one platform.
 *
 * Three behaviours worth knowing:
 *
 *   - **It never blocks the page.** A failed check sets `phase` to
 *     `unavailable` and leaves the last good status in place, so the guided
 *     steps are still usable before the backend endpoint exists.
 *   - **It backs off when the path is ready** (5 s → 30 s) rather than polling
 *     a finished setup forever.
 *   - **It pauses while the tab is hidden** and checks again on return, so a
 *     forgotten tab is not a load source.
 */
export function useChannelSetupStatus(
  platform: ChannelSetupPlatform,
  options: UseChannelSetupStatusOptions = {},
): ChannelSetupSnapshot {
  const provider = useChannelSetupStatusProvider();
  const intervalMs = options.intervalMs ?? ACTIVE_INTERVAL_MS;

  const [status, setStatus] = useState<ChannelSetupStatus>();
  const [phase, setPhase] = useState<ChannelSetupPhase>("loading");
  const [checkedAt, setCheckedAt] = useState<Date>();
  const [refreshing, setRefreshing] = useState(false);
  const [nonce, setNonce] = useState(0);
  const statusRef = useRef<ChannelSetupStatus | undefined>(undefined);

  const refresh = useCallback(() => {
    setNonce((current) => current + 1);
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;

    const isHidden = () =>
      typeof document !== "undefined" && document.visibilityState === "hidden";

    // Read through a call so control-flow analysis does not narrow the
    // signal to "never aborted" at the point of the check — it is aborted by
    // the cleanup below, which runs after this closure is created.
    const aborted = () => controller.signal.aborted;

    const schedule = () => {
      if (aborted()) return;
      const delay = statusRef.current?.ready ? SETTLED_INTERVAL_MS : intervalMs;
      timer = setTimeout(() => void check(false), delay);
    };

    const check = async (initial: boolean) => {
      if (aborted()) return;
      if (!isHidden()) {
        if (!initial) setRefreshing(true);
        try {
          const next = await provider.fetchStatus(platform, controller.signal);
          if (aborted()) return;
          statusRef.current = next;
          setStatus(next);
          setPhase("live");
          setCheckedAt(new Date());
        } catch {
          if (aborted()) return;
          setPhase("unavailable");
        } finally {
          if (!aborted()) setRefreshing(false);
        }
      }
      schedule();
    };

    const onVisibilityChange = () => {
      if (isHidden()) return;
      if (timer) clearTimeout(timer);
      void check(false);
    };

    void check(true);
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [provider, platform, intervalMs, nonce]);

  return { status, phase, checkedAt, refreshing, refresh };
}
