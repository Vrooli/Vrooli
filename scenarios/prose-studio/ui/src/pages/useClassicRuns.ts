import { useCallback, useEffect, useState } from "react";
import { studioApi, type Run, type Situation } from "../api/studio";
import type { Opening } from "../api/jobs";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type SidePanel =
  "showcase" | "situations" | "history" | "guidance" | "tools" | null;

export function useClassicRuns(
  initialText: string | undefined,
  syncOpening: (opening?: Opening) => void,
) {
  const { t } = useTranslation();
  const [situations, setSituations] = useState<Situation[]>([]);
  const [runs, setRuns] = useState<Run[]>([]);
  const [activeRun, setActiveRun] = useState<Run>();
  const [drafts, setDrafts] = useState([initialText ?? "", ""]);
  const [activeDraft, setActiveDraft] = useState(0);
  const [panel, setPanel] = useState<SidePanel>(null);
  const [guidanceRun, setGuidanceRun] = useState<Run>();
  const [previewPending, setPreviewPending] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const refresh = useCallback(async () => {
    try {
      const [nextSituations, nextRuns] = await Promise.all([
        studioApi.situations(),
        studioApi.runs(),
      ]);
      setSituations(nextSituations);
      setRuns(nextRuns);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not load your studio library.",
      );
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    if (!activeRun || !["queued", "running"].includes(activeRun.status)) return;
    let disposed = false;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next = await studioApi.run(activeRun.id);
          if (disposed) return;
          setActiveRun(next);
          if (next.status === "done") {
            syncOpening(next.material?.opening);
            setDrafts([
              next.drafts?.[0] ?? "",
              next.drafts?.[1] ?? next.drafts?.[0] ?? "",
            ]);
            setActiveDraft(0);
            setBusy(false);
            setNotice(t(strings.workspace.draftsReady));
            void refresh();
          } else if (next.status === "failed") {
            setBusy(false);
            if (next.evidence?.recovery?.length) {
              setGuidanceRun(next);
              setPanel("guidance");
            }
            setError(
              next.error ||
                "Generation did not finish. Your previous draft is still here.",
            );
          }
        } catch (cause) {
          if (disposed) return;
          setBusy(false);
          setError(
            cause instanceof Error
              ? cause.message
              : "Could not check generation status.",
          );
        }
      })();
    }, 800);
    return () => {
      disposed = true;
      window.clearTimeout(timer);
    };
  }, [activeRun, refresh, syncOpening, t]);

  useEffect(() => {
    if (
      !previewPending ||
      !guidanceRun ||
      !["queued", "running"].includes(guidanceRun.status)
    )
      return;
    let disposed = false;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next = await studioApi.run(guidanceRun.id);
          if (disposed) return;
          setGuidanceRun(next);
          if (next.status === "done") {
            setPreviewPending(false);
            setNotice(t(strings.workspace.previewReady));
          }
          if (next.status === "failed") {
            setPreviewPending(false);
            setError(
              next.error ||
                "Guidance preview failed. Your draft is still here.",
            );
          }
        } catch (cause) {
          if (disposed) return;
          setPreviewPending(false);
          setError(
            cause instanceof Error
              ? cause.message
              : "Could not check guidance preview status.",
          );
        }
      })();
    }, 800);
    return () => {
      disposed = true;
      window.clearTimeout(timer);
    };
  }, [guidanceRun, previewPending, t]);

  return {
    situations,
    runs,
    activeRun,
    setActiveRun,
    drafts,
    setDrafts,
    activeDraft,
    setActiveDraft,
    panel,
    setPanel,
    guidanceRun,
    setGuidanceRun,
    previewPending,
    setPreviewPending,
    busy,
    setBusy,
    notice,
    setNotice,
    error,
    setError,
    refresh,
  };
}
