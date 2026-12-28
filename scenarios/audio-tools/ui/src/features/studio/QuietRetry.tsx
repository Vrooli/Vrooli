import type { ReviewHandler } from "../dictation-studio/components/DictationRecorder";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { amplifiedCopy } from "./quietAudio";
import { transcribeAudioDetailed } from "../../audio-integration/api/voice";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { resolveModel } from "../../services/models";

interface QuietRetryProps {
  pcm: Int16Array;
  retryPcm?: Int16Array;
  initialPrompt?: string;
  onReview: ReviewHandler;
  onAutoStart?: () => void;
}

export function QuietRetry({ pcm, retryPcm, initialPrompt, onReview, onAutoStart }: QuietRetryProps) {
  const { t } = useTranslation();
  const labels = strings.studio.dictate;
  const [state, setState] = useState<"idle" | "busy" | "failed" | "rejected">("idle");
  // The editor can acquire unsaved changes while recognition is pending.
  const review = useRef(onReview);
  useLayoutEffect(() => { review.current = onReview; }, [onReview]);

  const current = useRef<AbortController | null>(null);
  useLayoutEffect(() => {
    setState("idle");
    return () => { current.current?.abort(); current.current = null; };
  }, [pcm, retryPcm, initialPrompt]);

  const retry = useCallback(async () => {
    current.current?.abort();
    const attempt = new AbortController();
    current.current = attempt;
    setState("busy");
    try {
      const result = await resolveModel({ capability: "stt", language: "en", engineId: "whisper-local", requireLocalBatch: true }, attempt.signal);
      if (attempt.signal.aborted) return;
      const model = result.ok && result.data.model;
      if (model && model.readiness === "available" && model.id.trim() &&
          model.engineIds.includes("whisper-local") && model.providerIds.includes("whisper-stt")) {
        const copy = amplifiedCopy(pcm, retryPcm);
        const { text, speakerPolicy } = await transcribeAudioDetailed(copy, "en", {
          providerTier: "local", providerId: "whisper-stt", modelId: model.id, initialPrompt,
        }, attempt.signal);
        if (attempt.signal.aborted) return;
        if (speakerPolicy === "rejected") {
          setState("rejected");
          return;
        }
        if (text.trim() && (!speakerPolicy || speakerPolicy === "applied" || speakerPolicy === "degraded")) {
          if (speakerPolicy === "degraded") review.current(text.trim(), { unverified: true });
          else review.current(text.trim());
          return;
        }
      }
    } catch {
      // Keep the recording available without falling back to another provider.
    }
    if (!attempt.signal.aborted) setState("failed");
  }, [pcm, retryPcm, initialPrompt]);

  useEffect(() => {
    if (!onAutoStart || state !== "idle") return;
    // Wait for the capture to commit. A replaced take or StrictMode remount
    // cancels the scheduled start before it can request a model.
    const timer = setTimeout(() => {
      onAutoStart();
      void retry();
    }, 0);
    return () => clearTimeout(timer);
  }, [onAutoStart, retry, state]);

  if (state === "rejected") return <span role="status">{t(strings.dictationStudio.speakerRejected)}</span>;

  return (
    <div className="st-stack">
      <button type="button" className="st-btn st-btn--secondary" data-testid="quiet-retry"
        disabled={state === "busy"} onClick={() => { void retry(); }}>
        {t(state === "busy" ? labels.quietBusy : labels.quietRetry)}
      </button>
      <span role="status">{t(state === "failed" ? labels.quietFailed : labels.quietWarning)}</span>
    </div>
  );
}
