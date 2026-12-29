import type { ReviewHandler } from "../dictation-studio/components/DictationRecorder";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { encodeWavFromPcm16, TARGET_SAMPLE_RATE } from "@vrooli/audio-capture-browser";
import { SpeakerNotices } from "../dictation-studio/components/SpeakerNotices";
import { speakerWarning, type SpeakerWarnings } from "../dictation-studio/speakerWarnings";
import { localReplay, type ReplayHints } from "../dictation-studio/localReplay";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

interface QuietRetryProps extends ReplayHints {
  amplified: Int16Array;
  onReview: ReviewHandler;
  onAutoStart?: () => void;
}

export function QuietRetry({ amplified, initialPrompt, language, onReview, onAutoStart }: QuietRetryProps) {
  const { t } = useTranslation();
  const labels = strings.studio.dictate;
  const [state, setState] = useState<"idle" | "busy" | "failed" | SpeakerWarnings>("idle");
  // The editor can acquire unsaved changes while recognition is pending.
  const review = useRef(onReview);
  useLayoutEffect(() => { review.current = onReview; }, [onReview]);

  const current = useRef<AbortController | null>(null);
  useLayoutEffect(() => {
    setState("idle");
    return () => { current.current?.abort(); current.current = null; };
  }, [amplified, initialPrompt, language]);

  const retry = useCallback(async () => {
    current.current?.abort();
    const attempt = new AbortController();
    current.current = attempt;
    setState("busy");
    try {
      const reply = await localReplay(
        () => encodeWavFromPcm16(amplified, TARGET_SAMPLE_RATE), attempt.signal, { initialPrompt, language },
      );
      if (attempt.signal.aborted) return;
      if (reply.rejected) setState(speakerWarning("excluded", reply.cause));
      else if (reply.unverified) review.current(reply.text, speakerWarning("unverified", reply.cause));
      else review.current(reply.text);
      return;
    } catch {
      // Keep the recording available without falling back to another provider.
    }
    if (!attempt.signal.aborted) setState("failed");
  }, [amplified, initialPrompt, language]);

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

  if (typeof state === "object") return <SpeakerNotices warnings={state} inline />;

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
