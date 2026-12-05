import { useCallback, useEffect, useRef, useState } from "react";
import { Loader2, Send } from "lucide-react";
import { HostedSpeechFeature } from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import { Panel } from "../../../components/ui/panel";
import { Button } from "../../../components/ui/button";
import { Textarea } from "@vrooli/react-component-library/Textarea/1.1.1";
import { Select } from "../../../components/ui/select";
import { ApiErrorState } from "../../../components/composites/ApiErrorState";
import { listVoices, synthesize } from "../../../services/tts";
import type { ProviderTrace } from "../../../services/diagnostics";
import type { ApiError } from "../../../api/client";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { useHostedPreview } from "../useHostedPreview";

export function SynthesizeTryIt({ onTrace }: { onTrace: (t: ProviderTrace) => void }) {
  const { t } = useTranslation();
  const [text, setText] = useState("");
  const [voice, setVoice] = useState("voice.feminine.warm");
  const [voices, setVoices] = useState<{ id: string; name: string }[]>([]);
  const [selectedHostedVoice, setHostedVoice] = useState("");
  const [hosted, setHosted] = useState(false);
  const [audioUrl, setAudioUrl] = useState<string>("");
  const [error, setError] = useState<ApiError | null>(null);
  const preview = useRef<{ url: string; player: HTMLAudioElement | null } | null>(null);

  const releasePreview = useCallback(() => {
    const audio = preview.current;
    preview.current = null;
    if (audio) {
      if (audio.player) {
        audio.player.pause();
        audio.player.removeAttribute("src");
        audio.player.load();
      }
      URL.revokeObjectURL(audio.url);
    }
    setAudioUrl("");
  }, []);
  const { options, pending: pendingHosted, stillProcessing, busy, canceling, cancel, start, finish } = useHostedPreview(
    HostedSpeechFeature.PRESET_SYNTHESIS, setError, releasePreview,
  );
  const hostedVoices = options?.presetVoiceIds ?? [];
  const hostedVoice = selectedHostedVoice || hostedVoices[0] || "";

  useEffect(() => {
    let cancelled = false;
    void listVoices().then((r) => {
      if (cancelled) return;
      if (r.ok && r.data.length > 0) setVoices(r.data);
    });
    return () => { cancelled = true; };
  }, []);

  const run = async () => {
    if (!text.trim() || (hosted && !hostedVoice)) return;
    const attempt = start(hosted);
    if (!attempt) return;
    const { signal, operationId } = attempt;
    releasePreview();
    setError(null);
    const r = await (operationId
      ? synthesize(text, hostedVoice, 1.0, "wav", signal, operationId)
      : synthesize(text, voice, 1.0, "wav", signal));
    if (!finish(signal, r.ok ? undefined : r.error)) return;
    if (!r.ok) {
      setError(r.error);
      return;
    }
    const blob = new Blob([r.data.audio as Uint8Array<ArrayBuffer>], { type: r.data.contentType || "audio/wav" });
    const url = URL.createObjectURL(blob);
    preview.current = { url, player: null };
    setAudioUrl(url);
    onTrace({ providerTier: r.data.providerTier, providerId: r.data.providerId, modelId: r.data.modelId, latencyMs: r.data.latencyMs });
  };

  const visibleVoices = hosted
    ? hostedVoices.map((id) => ({ id, name: voices.find((entry) => entry.id === id)?.name ?? id }))
    : voices.length ? voices : [{ id: voice, name: voice }];

  return (
    <Panel title={t(strings.diagnostics.synthesizeTitle)} description={t(strings.diagnostics.synthesizeDescription)}>
      <div className="flex flex-col gap-3">
        <Textarea value={text} onChange={(e) => setText(e.currentTarget.value)} rows={4} disabled={pendingHosted} placeholder={t(strings.diagnostics.synthesizeTextPlaceholder)} />
        <div className="flex flex-wrap items-end gap-3">
          {hostedVoices.length > 0 ? (
            <label htmlFor="synthesize-destination" className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.diagnostics.synthesizeDestination)}
              <Select id="synthesize-destination" value={hosted ? "hosted" : "standard"}
                disabled={busy || pendingHosted} onChange={(e) => setHosted(e.currentTarget.value === "hosted")}>
                <option value="standard">{t(strings.diagnostics.processingStandard)}</option>
                <option value="hosted">{t(strings.diagnostics.processingHosted)}</option>
              </Select>
            </label>
          ) : null}
          <label htmlFor="synthesize-voice" className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.diagnostics.synthesizeVoiceLabel)}
            <Select id="synthesize-voice" value={hosted ? hostedVoice : voice} disabled={pendingHosted}
              onChange={(e) => (hosted ? setHostedVoice : setVoice)(e.currentTarget.value)} className="w-56">
              {visibleVoices.map((v) => (
                <option key={v.id} value={v.id}>{v.name}</option>
              ))}
            </Select>
          </label>
          {!hosted || !busy ? (
            <Button onClick={busy ? () => void cancel() : () => void run()} disabled={(!text.trim() && !busy) || canceling}>
              {busy ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <Send className="h-4 w-4" aria-hidden="true" />}
              {t(busy ? strings.diagnostics.synthesizeCancel : pendingHosted
                ? strings.diagnostics.synthesizeHostedRetry : strings.diagnostics.synthesizeAction)}
            </Button>
          ) : null}
          {pendingHosted ? (
            <Button variant="outline" onClick={() => void cancel()} disabled={canceling}>
              {canceling ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
              {t(canceling ? strings.diagnostics.synthesizeHostedCanceling : strings.diagnostics.synthesizeHostedCancel)}
            </Button>
          ) : null}
        </div>
        {hosted ? <p className="text-xs text-app-muted-foreground">{t(strings.diagnostics.synthesizeHostedCredits)}</p> : null}
        <p role="status" className={stillProcessing ? "text-sm text-app-muted-foreground" : "sr-only"}>
          {stillProcessing ? t(strings.diagnostics.hostedStillProcessing) : ""}
        </p>
        {error ? <ApiErrorState error={error} /> : null}
        {audioUrl ? (
          <audio ref={(player) => { if (player && preview.current?.url === audioUrl) preview.current.player = player; }}
            controls src={audioUrl} className="w-full">
            <track kind="captions" />
          </audio>
        ) : null}
      </div>
    </Panel>
  );
}
