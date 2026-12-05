import { useEffect, useState } from "react";
import { useLocation } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { ViewerProjection } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";

import { viewShare } from "../../api/sharing";
import { useTranslation } from "../../i18n";
import { Projection } from "./Projection";
import { copy } from "./shareLabels";
import "./sharing.css";

export function SharedViewerPage() {
  const { hash } = useLocation();
  return <SharedViewer key={hash} hash={hash} />;
}

function SharedViewer({ hash }: { hash: string }) {
  const { t } = useTranslation();
  const [projection, setProjection] = useState<ViewerProjection>();
  const [status, setStatus] = useState<"loading" | "available" | "unavailable" | "retry">("loading");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const [ownerCode = "", grantId = "", extra] = hash.slice(1).split(".");
    if (!/^[0-9a-f]{64}$/.test(ownerCode) || !grantId || extra !== undefined) {
      setStatus("unavailable");
      return;
    }

    const lifetime = new AbortController();
    let pending = false;
    let unavailable = false;
    const isDisplayable = () => !lifetime.signal.aborted && document.visibilityState === "visible";
    async function refresh() {
      if (pending || unavailable || !isDisplayable()) return;
      pending = true;
      try {
        const next = await viewShare(ownerCode, grantId, lifetime.signal);
        if (!isDisplayable()) return;
        setProjection(next);
        unavailable = next.commitments.length === 0;
        setStatus(unavailable ? "unavailable" : "available");
      } catch (error) {
        if (!isDisplayable()) return;
        setProjection(undefined);
        unavailable = ConnectError.from(error).code === Code.NotFound;
        setStatus(unavailable ? "unavailable" : "retry");
      } finally {
        pending = false;
      }
    }

    void refresh();
    const refreshAfterVisibility = () => {
      if (unavailable) return;
      if (document.visibilityState !== "visible") {
        setProjection(undefined);
        setStatus("loading");
        return;
      }
      void refresh();
    };
    const onFocus = () => void refresh();
    const timer = window.setInterval(onFocus, 15_000);
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", refreshAfterVisibility);
    return () => {
      lifetime.abort();
      window.clearInterval(timer);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", refreshAfterVisibility);
    };
  }, [attempt, hash]);

  return <main className="sharing-viewer" aria-labelledby="shared-heading">
    <header className="sharing-viewer-heading">
      <div>
        <h1 id="shared-heading">{t(copy.viewerTitle)}</h1>
        <p>{t(copy.viewerHint)}</p>
      </div>
    </header>
    {status === "loading" && <p role="status">{t(copy.loadingShare)}</p>}
    {status === "available" && projection && <Projection projection={projection} />}
    {status === "unavailable" && <p role="alert">{t(copy.unavailable)}</p>}
    {status === "retry" && <div role="alert">
      <p>{t(copy.loadFailed)}</p>
      <Button type="button" variant="secondary" onClick={() => setAttempt((next) => next + 1)}>{t(copy.retry)}</Button>
    </div>}
  </main>;
}
