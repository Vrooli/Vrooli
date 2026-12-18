import { useCallback, useEffect, useRef, useState } from "react";
import { Loader2, Mic, Square } from "lucide-react";
import { acquireMicStream, installVoicePageLifecycle, releaseMicLease, type MicLease, type MicReleaseReason } from "@vrooli/audio-capture-browser";
import { MicReadinessIndicator } from "../../../audio-integration";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ApiErrorState } from "../../../components/composites/ApiErrorState";
import { transcribe, type ProviderTrace, type TranscribeResult } from "../../../services/diagnostics";
import type { ApiError } from "../../../api/client";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { useMicPermission } from "../useMicPermission";
import { TranscriptResult } from "./TranscriptResult";

interface Props {
  onTrace: (t: ProviderTrace) => void;
}

interface RecordingAttempt {
  abort: AbortController;
  lease: MicLease | null;
  recorder: MediaRecorder | null;
  chunks: Blob[];
  uploadRequested: boolean;
}

function releaseCapture(attempt: RecordingAttempt, reason: MicReleaseReason) {
  const { lease, recorder } = attempt;
  attempt.lease = null;
  attempt.recorder = null;
  attempt.chunks.length = 0;
  if (recorder) {
    recorder.ondataavailable = null;
    recorder.onstop = null;
    recorder.onerror = null;
    if (recorder.state !== "inactive") {
      try {
        recorder.stop();
      } catch {
        // The browser may have stopped the recorder while the lease was ending.
      }
    }
  }
  releaseMicLease(lease, reason);
}

export function OneshotTry({ onTrace }: Props) {
  const { t } = useTranslation();
  const attemptRef = useRef<RecordingAttempt | null>(null);
  const [phase, setPhase] = useState<"idle" | "starting" | "recording" | "uploading">("idle");
  const [result, setResult] = useState<TranscribeResult | null>(null);
  const [error, setError] = useState<ApiError | string | null>(null);
  const micPermission = useMicPermission();

  const discard = useCallback((reason: MicReleaseReason) => {
    const attempt = attemptRef.current;
    if (!attempt) return;
    attemptRef.current = null;
    attempt.abort.abort();
    releaseCapture(attempt, reason);
    if (reason !== "unmount") setPhase("idle");
  }, []);

  useEffect(() => {
    const uninstall = installVoicePageLifecycle({
      onVisibilityChange: () => {},
      cancelPendingStarts: (reason) => {
        const attempt = attemptRef.current;
        if (attempt?.uploadRequested && !attempt.recorder) return;
        discard(reason);
      },
      isActiveRecording: () => false,
      stopActiveRecording: () => {},
      suspendAudio: () => {},
    });
    return () => {
      uninstall();
      discard("unmount");
    };
  }, [discard]);

  const upload = async (attempt: RecordingAttempt, blob: Blob) => {
    const file = new File([blob], "oneshot.webm", { type: blob.type });
    const r = await transcribe(file);
    if (attemptRef.current !== attempt) return;
    attemptRef.current = null;
    setPhase("idle");
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setResult(r.data);
    onTrace(r.data.trace);
  };

  const start = async () => {
    if (attemptRef.current || document.visibilityState === "hidden") return;
    const attempt: RecordingAttempt = {
      abort: new AbortController(), lease: null, recorder: null, chunks: [], uploadRequested: false,
    };
    attemptRef.current = attempt;
    setPhase("starting");
    setError(null);
    setResult(null);
    try {
      const lease = await acquireMicStream("diagnostics-oneshot", { audio: true }, {
        signal: attempt.abort.signal,
        onRelease: (reason) => {
          if (attemptRef.current === attempt && attempt.lease) discard(reason);
        },
      });
      if (attemptRef.current !== attempt) {
        releaseMicLease(lease, "owner-replaced");
        return;
      }
      if (lease.released) {
        discard("ended");
        return;
      }
      attempt.lease = lease;
      const recorder = new MediaRecorder(lease.stream);
      attempt.recorder = recorder;
      recorder.ondataavailable = (ev) => {
        if (attemptRef.current === attempt && ev.data.size > 0) attempt.chunks.push(ev.data);
      };
      recorder.onerror = () => {
        if (attemptRef.current !== attempt) return;
        discard("provider-error");
        setError(t(strings.diagnostics.liveStartFailed));
      };
      recorder.onstop = () => {
        if (attemptRef.current !== attempt) return;
        if (!attempt.uploadRequested) {
          discard("ended");
          return;
        }
        const blob = new Blob(attempt.chunks, { type: recorder.mimeType || "audio/webm" });
        releaseCapture(attempt, "manual-stop");
        void upload(attempt, blob);
      };
      recorder.start();
      setPhase("recording");
    } catch (e) {
      if (attemptRef.current !== attempt) return;
      discard("setup-error");
      setError((e as Error).message || t(strings.diagnostics.micPermissionDenied));
    }
  };

  const stop = () => {
    const attempt = attemptRef.current;
    if (!attempt?.recorder || attempt.uploadRequested || attempt.recorder.state !== "recording") return;
    attempt.uploadRequested = true;
    setPhase("uploading");
    try {
      attempt.recorder.stop();
    } catch {
      discard("provider-error");
      setError(t(strings.diagnostics.liveStartFailed));
    }
  };

  const recording = phase === "recording";
  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-app-muted-foreground">{t(strings.diagnostics.oneshotHint)}</p>
      <div className="flex items-center gap-3">
        <Button onClick={() => (recording ? stop() : void start())} disabled={phase === "starting" || phase === "uploading"} aria-pressed={recording}>
          {recording ? (
            <>
              <Square className="h-4 w-4" aria-hidden="true" />
              {t(strings.diagnostics.oneshotStopUpload)}
            </>
          ) : phase === "starting" || phase === "uploading" ? (
            <>
              <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
              {t(phase === "starting" ? strings.dictationStudio.preparing : strings.diagnostics.oneshotUploading)}
            </>
          ) : (
            <>
              <Mic className="h-4 w-4" aria-hidden="true" />
              {t(strings.diagnostics.oneshotRecord)}
            </>
          )}
        </Button>
        <MicReadinessIndicator state={micPermission} />
      </div>
      {error ? (
        typeof error === "string" ? (
          <p className="text-sm text-app-danger">{error}</p>
        ) : (
          <ApiErrorState error={error} />
        )
      ) : null}
      {result && (result.text || result.speakerExtraction) ? (
        <TranscriptResult result={result} baseName="recorded-transcript" />
      ) : null}
    </div>
  );
}
