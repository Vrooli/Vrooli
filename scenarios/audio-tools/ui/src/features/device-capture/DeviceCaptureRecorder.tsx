import { useEffect, useRef, useState } from "react";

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

// Store complete 16 kHz WAVs independently of the live transcript.
export function DeviceCaptureRecorder() {
  const { t } = useTranslation();
  const providerRef = useRef<PcmVoiceStreamProvider | null>(null);
  const [recording, setRecording] = useState(false);
  const [partial, setPartial] = useState("");
  const [finalText, setFinalText] = useState("");
  const [error, setError] = useState("");
  const [archiveError, setArchiveError] = useState("");
  const [clips, setClips] = useState<string[]>([]);
  useEffect(() => {
    void caches.open(recordingCache).then(cache => cache.keys())
      .then(keys => setClips(keys.map(key => key.url).reverse()))
      .catch(err => setError(String(err)));
  }, []);

  async function downloadClip(url: string) {
    try {
      const response = await (await caches.open(recordingCache)).match(url);
      if (!response) throw new Error("Recording unavailable on this device");
      const link = document.createElement("a");
      link.href = URL.createObjectURL(await response.blob());
      link.download = url.split("/").pop()!;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    } catch (err) {
      setError(String(err));
    }
  }
  const [savedSeconds, setSavedSeconds] = useState(0);
  const [saving, setSaving] = useState(false);
  const savedBlob = useRef<Blob | null>(null);
  const [wav, setWav] = useState<Blob | null>(null);
  const [download, setDownload] = useState("");
  useEffect(() => {
    if (!wav) return;
    const url = URL.createObjectURL(wav);
    setDownload(url);
    return () => URL.revokeObjectURL(url);
  }, [wav]);
  const micPermission = useMicPermission();

  async function saveTurn() {
    const turn = providerRef.current?.getLastTurnAudio();
    if (!turn || savedBlob.current === turn.blob) return;
    savedBlob.current = turn.blob;
    setWav(turn.blob);
    setSaving(true);
    try {
      const cache = await caches.open(recordingCache);
      const url = new URL("./device-capture/" + new Date().toISOString() + ".wav", location.href).href;
      await cache.put(url, new Response(turn.blob));
      setClips(previous => [url, ...previous]);
      setSavedSeconds(Math.max(1, Math.round(turn.durationMs / 1000)));
    } catch (e) {
      setError((e as Error).message || "Failed to retain audio");
    } finally {
      setSaving(false);
    }
  }

  const [level, setLevel] = useState(-96);
  const input = useRef<MediaStream | null>(null);
  useEffect(() => {
    if (!recording || !input.current) return;
    const context = new AudioContext();
    const analyser = context.createAnalyser();
    context.createMediaStreamSource(input.current).connect(analyser);
    const samples = new Float32Array(analyser.fftSize);
    const timer = window.setInterval(() => {
      analyser.getFloatTimeDomainData(samples);
      let peak = 1 / 65536;
      for (const sample of samples) peak = Math.max(peak, Math.abs(sample));
      setLevel(Math.round(20 * Math.log10(peak)));
    }, 200);
    return () => {
      clearInterval(timer);
      void context.close();
    };
  }, [recording]);

  function ensureProvider(): PcmVoiceStreamProvider {
    if (providerRef.current) return providerRef.current;
    const provider = new PcmVoiceStreamProvider({
      maxRetainedTurnAudioBytes: turnBytes,
      captureFactory: archiveSource(async (name, audio) => {
        const cache = await caches.open(recordingCache);
        const url = new URL("./device-capture/" + name, location.href).href;
        await cache.put(url, new Response(audio));
        setClips(previous => [url, ...previous]);
      }, reason => setArchiveError("Audio segment missing. " + String(reason))),
      journalFactory: id => new TurnJournal(
        new IndexedDBTurnJournalStore("audio-tools-device-journal-v1"),
        id, 0n, turnBytes, "persistent",
      ),
      // Preserve ambient sound instead of applying call processing.
      getUserMedia: () => navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
      }),
    });
    provider.onLocalCaptureReady = stream => { input.current = stream; };
    provider.onResult = (text) => {
      setPartial("");
      setFinalText(text);
      setRecording(false);
      // The retained turn is finalized in the same stop path; read it on the
      // next tick so the WAV blob is available for durable storage.
      setTimeout(() => void saveTurn(), 0);
    };
    provider.onError = (failure) => {
      setError(failure.message);
      void saveTurn();
      setRecording(false);
    };
    provider.onPartial = (text) => setPartial(text);
    providerRef.current = provider;
    return provider;
  }

  useEffect(() => {
    return () => {
      providerRef.current?.dispose();
      providerRef.current = null;
    };
  }, []);

  const start = async () => {
    setError("");
    setPartial("");
    setFinalText("");
    setSavedSeconds(0);
    try {
      await ensureProvider().start();
      setRecording(true);
    } catch (e) {
      setError((e as Error).message || t(strings.diagnostics.liveStartFailed));
    }
  };

  const stop = () => {
    providerRef.current?.stop();
    setRecording(false);
    void saveTurn();
  };

  // Finish before the governed tunnel closes, leaving time for the upload.
  useEffect(() => {
    if (!recording) return;
    const finish = () => {
      providerRef.current?.stop();
      setRecording(false);
      void saveTurn();
    };
    const timer = window.setTimeout(finish, 240_000);
    const onVisibility = () => { if (document.hidden) finish(); };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [recording]);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <VoiceInputButton
          state={recording ? "recording" : error ? "error" : "idle"}
          aria-label={recording ? t(strings.diagnostics.liveStop) : t(strings.diagnostics.liveStart)}
          onStart={() => void start()}
          onStop={stop}
        />
        <MicReadinessIndicator state={micPermission} />
      </div>

      {recording && <div>
        <meter min={-96} max={0} value={level} aria-label="Microphone peak" /> {level} dBFS
        {level < -70 && " · Very low input"}
      </div>}
      {archiveError && <p role="alert">{archiveError}</p>}
      {download && <a href={download} download="device-capture.wav">Download last WAV</a>}
      {error ? <p className="text-sm text-app-danger">{error}</p> : null}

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
        <summary>Saved on this browser ({clips.length})</summary>
        <p>Full speech WAVs and original-rate segments by starting sample. Stored only in this browser.</p>
        {clips.slice().sort().reverse().map(url => <button key={url} className="block" onClick={() => void downloadClip(url)}>
          {url.split("/").pop()}
        </button>)}
      </details>}
      {saving ? <p className="text-xs text-app-muted-foreground">{t(strings.common.loading)}</p> : null}
    </div>
  );
}
