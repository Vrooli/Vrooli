import { useEffect, useState } from "react";
import { useLocation } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import { watchLiveChanges } from "@vrooli/api-base";
import type { ViewerProjection } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";

import { viewShare, viewShareLive } from "../../api/sharing";
import { StandaloneScreen } from "../../components/StandaloneScreen";
import { useTranslation } from "../../i18n";
import { Projection } from "./Projection";
import { copy } from "./shareLabels";

type ViewerStatus = "loading" | "available" | "unavailable" | "retry";

const SLOW_REFRESH_MS = 15_000;

function isUnavailableError(error: unknown) {
  const code = ConnectError.from(error).code;
  return code === Code.NotFound || code === Code.PermissionDenied || code === Code.Unauthenticated;
}

// Servers predating projection cursors return immediately. Keep one bounded
// refresh running only while the old server's view is on screen.
function watchLegacyShare(
  read: (signal: AbortSignal) => Promise<ViewerProjection>,
  show: (projection: ViewerProjection) => void,
  fail: (denied: boolean) => void,
) {
  let pending: AbortController | undefined;
  const refresh = async () => {
    if (pending || document.visibilityState !== "visible") return;
    const request = new AbortController();
    pending = request;
    try {
      const next = await read(request.signal);
      if (!request.signal.aborted) show(next);
    } catch (error) {
      if (!request.signal.aborted) fail(isUnavailableError(error));
    } finally {
      pending = undefined;
    }
  };
  const timer = window.setInterval(refresh, SLOW_REFRESH_MS);
  window.addEventListener("focus", refresh);
  return () => {
    window.clearInterval(timer);
    window.removeEventListener("focus", refresh);
    pending?.abort();
  };
}

export function SharedViewerPage() {
  const { hash } = useLocation();
  return <SharedViewer key={hash} hash={hash} />;
}

function SharedViewer({ hash }: { hash: string }) {
  const { t } = useTranslation();
  const [projection, setProjection] = useState<ViewerProjection>();
  const [status, setStatus] = useState<ViewerStatus>("loading");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const [ownerCode = "", grantId = "", extra] = hash.slice(1).split(".");
    if (!/^[0-9a-f]{64}$/.test(ownerCode) || !grantId || extra !== undefined) {
      setProjection(undefined);
      setStatus("unavailable");
      return;
    }

    setProjection(undefined);
    setStatus("loading");
    let terminal = false;
    let unsubscribe: (() => void) | undefined;

    const stop = () => {
      unsubscribe?.();
      unsubscribe = undefined;
    };

    const fail = (denied: boolean) => {
      setProjection(undefined);
      setStatus(denied ? "unavailable" : "retry");
      if (denied) {
        terminal = true;
        stop();
      }
    };

    const show = (next: ViewerProjection) => {
      if (next.commitments.length === 0) return fail(true);
      setProjection(next);
      setStatus("available");
    };

    const syncVisibility = () => {
      if (terminal) return;
      if (document.visibilityState !== "visible") {
        stop();
        setProjection(undefined);
        setStatus("loading");
        return;
      }
      if (unsubscribe) return;

      // Apply exactly the projection from the accepted cursor, avoiding
      // a second fetch and a race with subsequent edits or revocation.
      let staged: ViewerProjection;
      unsubscribe = watchLiveChanges({
        request: async (after, signal) => {
          try {
            const { projection, cursor } = await viewShareLive(ownerCode, grantId, after, signal);
            signal.throwIfAborted();
            if (cursor) {
              staged = projection;
              return { cursor };
            }
            stop();
            show(projection);
            if (!terminal) {
              unsubscribe = watchLegacyShare(
                (signal) => viewShare(ownerCode, grantId, signal), show, fail,
              );
            }
            return { cursor: "" };
          } catch (error) {
            // Revoked, expired and absent grants all return NotFound.
            if (isUnavailableError(error)) {
              throw new ConnectError("Share is unavailable", Code.PermissionDenied);
            }
            throw error;
          }
        },
        refresh: async () => show(staged),
        onState: (state) => {
          if (state === "offline" || state === "denied") fail(state === "denied");
        },
      });
    };

    document.addEventListener("visibilitychange", syncVisibility);
    syncVisibility();
    return () => {
      document.removeEventListener("visibilitychange", syncVisibility);
      stop();
    };
  }, [attempt, hash]);

  return (
    <StandaloneScreen labelledBy="shared-heading" className="sharing-viewer">
      <h1 id="shared-heading" className="serif">{t(copy.viewerTitle)}</h1>
      <p className="muted">{t(copy.viewerHint)}</p>
      {status === "loading" && <p role="status">{t(copy.loadingShare)}</p>}
      {status === "available" && projection && <Projection projection={projection} />}
      {status === "unavailable" && <p role="alert">{t(copy.unavailable)}</p>}
      {status === "retry" && <div role="alert" className="sharing-retry">
        <p>{t(copy.loadFailed)}</p>
        <button type="button" className="btn" onClick={() => setAttempt((next) => next + 1)}>{t(copy.retry)}</button>
      </div>}
    </StandaloneScreen>
  );
}
