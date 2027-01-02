import { useCallback, useEffect, useRef, useState } from "react";

import { PcmVoiceStreamProvider, MicReadinessIndicator } from "../../audio-integration";
import { registerVoiceTransport } from "../../audio-integration/registerVoiceTransport";
import { VoiceInputButton } from "@vrooli/react-component-library/VoiceInputButton/4";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useMicPermission } from "../diagnostics/useMicPermission";
import { IndexedDBTurnJournalStore, TurnJournal } from "@vrooli/audio-capture-browser";

import { archiveSource } from "./sourceArchive";

const turnBytes = 32000 * 300;
const recordingCache = "audio-tools-device-recordings-v1";

registerVoiceTransport();

const copy = strings.deviceCapture;
const cache = async () => globalThis.caches.open(recordingCache);

function usePeak(input: MediaStream | null) {
  const [level, setLevel] = useState(-96);
  useEffect(() => {
    if (!input) return;
    let context: AudioContext | undefined;
    let timer: number | undefined;
    setLevel(-96);
    try {
      context = new AudioContext();
      const analyser = context.createAnalyser();
      context.createMediaStreamSource(input).connect(analyser);
      const samples = new Float32Array(analyser.fftSize);
      timer = window.setInterval(() => {
        analyser.getFloatTimeDomainData(samples);
        let peak = 1 / 65536;
        for (const sample of samples) peak = Math.max(peak, Math.abs(sample));
        setLevel(Math.round(20 * Math.log10(peak)));
      }, 200);
    } catch {
      // The level meter is optional. The shared provider owns capture.
    }
    return () => {
      window.clearInterval(timer);
      void context?.close();
    };
  }, [input]);
  return level;
}

// Complete 16 kHz WAVs and source-rate segments stay on this device.
export function DeviceCaptureRecorder() {
  const { t } = useTranslation();
  const micPermission = useMicPermission();
  const providerRef = useRef<PcmVoiceStreamProvider | null>(null);
  const [state, setState] = useState<"idle" | "preparing" | "recording" | "transcribing">("idle");
  const recording = state === "recording";
  const [input, setInput] = useState<MediaStream | null>(null);
  const level = usePeak(recording ? input : null);
  const [partial, setPartial] = useState("");
  const [finalText, setFinalText] = useState("");
  const [error, setError] = useState("");
  const [saveFailed, setSaveFailed] = useState(false);
  const [archiveError, setArchiveError] = useState(false);
  const [clips, setClips] = useState<string[]>([]);
  const [savedSeconds, setSavedSeconds] = useState(0);
  const [saving, setSaving] = useState(false);
  const savedBlob = useRef<Blob | null>(null);
  const [wav, setWav] = useState<Blob | null>(null);
  const [download, setDownload] = useState("");

  useEffect(() => {
    void cache().then(store => store.keys())
      .then(keys => setClips(current => [...new Set([...current, ...keys.map(key => key.url)])]))
      .catch(() => setError(t(copy.unavailable)));
  }, [t]);
  useEffect(() => {
    if (!wav) return;
    const url = URL.createObjectURL(wav);
    setDownload(url);
    return () => URL.revokeObjectURL(url);
  }, [wav]);

  async function downloadClip(url: string) {
    try {
      const response = await (await cache()).match(url);
      if (!response) throw new Error("Missing recording");
      const link = document.createElement("a");
      link.href = URL.createObjectURL(await response.blob());
      link.download = url.split("/").pop() ?? "capture.wav";
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    } catch {
      setError(t(copy.unavailable));
    }
  }

  const archive = useCallback(async (name: string, audio: Blob) => {
    const url = new URL("./device-capture/" + name, location.href).href;
    await (await cache()).put(url, new Response(audio));
    setClips(current => current.includes(url) ? current : [url, ...current]);
  }, []);

  const saveTurn = useCallback((provider: PcmVoiceStreamProvider) => {
    const turn = provider.getLastTurnAudio();
    if (!turn || savedBlob.current === turn.blob) return;
    savedBlob.current = turn.blob;
    setWav(turn.blob);
    setSaving(true);
    void archive(new Date().toISOString() + ".wav", turn.blob)
      .then(() => setSavedSeconds(Math.max(1, Math.round(turn.durationMs / 1000))))
      .catch(() => setSaveFailed(true))
      .finally(() => setSaving(false));
  }, [archive]);

  const start = async () => {
    if (providerRef.current || saving) return;
    setState("preparing");
    setError("");
    setArchiveError(false);
    setSaveFailed(false);
    setPartial("");
    setFinalText("");
    setSavedSeconds(0);
    const provider = new PcmVoiceStreamProvider({
      maxRetainedTurnAudioBytes: turnBytes,
      captureFactory: archiveSource(archive, () => setArchiveError(true)),
      journalFactory: id => new TurnJournal(
        new IndexedDBTurnJournalStore("audio-tools-device-journal-v1"),
        id, 0n, turnBytes, "persistent",
      ),
      getUserMedia: () => navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
      }),
    });
    providerRef.current = provider;
    const current = () => providerRef.current === provider;
    const finish = (text: string, failure = "") => {
      if (!current()) return;
      providerRef.current = null;
      saveTurn(provider);
      setPartial("");
      setFinalText(text);
      if (failure) setError(failure);
      else if (!provider.getLastTurnAudio()) setError(t(strings.dictationStudio.captureMissing));
      setState("idle");
      setInput(null);
      provider.dispose();
    };
    provider.onLocalCaptureReady = stream => { if (current()) setInput(stream); };
    provider.onPartial = text => { if (current()) setPartial(text); };
    provider.onResult = text => finish(text);
    provider.onError = failure => finish("", failure.message);
    try {
      await provider.start();
      if (current()) setState("recording");
    } catch {
      finish("", t(strings.diagnostics.liveStartFailed));
    }
  };

  const stop = useCallback(() => {
    const provider = providerRef.current;
    if (!provider) return;
    setState("transcribing");
    provider.stop();
    saveTurn(provider);
  }, [saveTurn]);

  useEffect(() => () => {
    const provider = providerRef.current;
    if (!provider) return;
    providerRef.current = null;
    // A route change can occur without a visibility event. Seal the input
    // before disposal clears the retained WAV. Repeated stops are idempotent.
    provider.stop();
    saveTurn(provider);
    provider.dispose();
  }, [saveTurn]);

  // Leave time to commit the local recording before the device tunnel closes.
  useEffect(() => {
    if (!recording) return;
    const timer = window.setTimeout(stop, 240_000);
    const onVisibility = () => { if (document.hidden) stop(); };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [recording, stop]);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <VoiceInputButton
          state={state === "idle" && error ? "error" : state}
          disabled={state === "preparing" || state === "transcribing" || saving}
          aria-label={recording ? t(strings.diagnostics.liveStop) : t(strings.diagnostics.liveStart)}
          onStart={() => void start()}
          onStop={stop}
        />
        <MicReadinessIndicator state={micPermission} />
      </div>

      {recording && <div>
        <meter min={-96} max={0} value={level} aria-label={t(copy.peak)} /> {t(copy.level, { level })}
        {level < -70 && t(copy.quiet)}
      </div>}
      {archiveError && <p role="alert">{t(copy.segmentFailed)}</p>}
      {saveFailed && <p role="alert">{t(copy.saveFailed)}</p>}
      {download && <a href={download} download="device-capture.wav">{t(copy.download)}</a>}
      {error ? <p role="alert" className="text-sm text-app-danger">{error}</p> : null}

      {partial ? (
        <div className="rounded-control border border-app-border bg-app-surface-muted/60 p-3 text-sm italic opacity-80">
          <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">{t(strings.diagnostics.partialLabel)}</p>
          <p className="whitespace-pre-wrap">{partial}</p>
        </div>
      ) : null}

      {finalText ? (
        <div className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
          <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">{t(strings.diagnostics.finalLabel)}</p>
          <p className="whitespace-pre-wrap font-mono text-sm">{finalText}</p>
        </div>
      ) : null}

      {savedSeconds ? (
        <div className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
          <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">
            {t(strings.dictationStudio.captureRetained, { seconds: savedSeconds })}
          </p>

        </div>
      ) : null}

      {clips.length > 0 && <details>
        <summary>{t(copy.count, { count: clips.length })}</summary>
        <p>{t(copy.hint)}</p>
        {clips.slice().sort().reverse().map(url => <button key={url} className="block" onClick={() => void downloadClip(url)}>
          {url.split("/").pop()}
        </button>)}
      </details>}
      {saving ? <p className="text-xs text-app-muted-foreground">{t(strings.common.loading)}</p> : null}
    </div>
  );
}
