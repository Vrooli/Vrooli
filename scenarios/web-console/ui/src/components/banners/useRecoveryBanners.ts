import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { countRecoverableSessions } from "../../api/sessions";
import { createFailureSequenceReporter } from "../../lib/errors";
import { useSessionRecovery } from "../../hooks/useSessionRecovery";
import { crashRecoveryBanner, sessionRecoveryBanner } from "./descriptors";
import type { MaybeBanner } from "./types";

/**
 * Startup session recovery, as a banner.
 *
 * While the API reattaches surviving tmux sessions in the background the
 * session list can be incomplete — without this the workspace looks empty and
 * the user assumes their durable sessions were lost. Returns null when no
 * recovery is (or was just) observed, so steady-state chrome is unchanged.
 */
export function useSessionRecoveryBanner(onSnapshot?: Parameters<typeof useSessionRecovery>[0]): MaybeBanner {
  const { t } = useTranslation();
  const { inProgress, total, recovered, adopted, justCompleted, statusUnavailable } = useSessionRecovery(onSnapshot);
  if (!inProgress && !justCompleted && !statusUnavailable) return null;
  return sessionRecoveryBanner(t, { inProgress, total, recovered, adopted, statusUnavailable });
}

/**
 * Sessions left behind by a previous run, as a banner. Refreshes on the
 * `web-console:recoverable-changed` event the archive drawer emits.
 */
export function useCrashRecoveryBanner(onOpenArchive: () => void): MaybeBanner {
  const { t } = useTranslation();
  const [count, setCount] = useState(0);
  const failureReporter = useRef(createFailureSequenceReporter("sessions.recoverable.list"));

  useEffect(() => {
    let current: AbortController | undefined;
    const refresh = () => {
      current?.abort();
      current = new AbortController();
      const { signal } = current;
      void countRecoverableSessions(signal)
        .then((total) => {
          if (signal.aborted) return;
          failureReporter.current.reset();
          setCount(total);
        })
        .catch((cause: unknown) => {
          if (signal.aborted) return;
          failureReporter.current.report(cause);
          setCount(0);
        });
    };
    refresh();
    window.addEventListener("web-console:recoverable-changed", refresh);
    return () => {
      current?.abort();
      window.removeEventListener("web-console:recoverable-changed", refresh);
    };
  }, []);

  if (count === 0) return null;
  return crashRecoveryBanner(t, count, onOpenArchive);
}
