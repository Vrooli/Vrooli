import { LocalRecordingReview, holdSharedAudioContext } from "@vrooli/audio-capture-browser";
import { voicePreference } from "../voice/preferences";
import { VoiceShortcut } from "../companion/VoiceShortcut";
import { Mic, MicOff } from "lucide-react";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { useVoiceInput } from "@vrooli/react-component-library/useVoiceInput/3";

import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { portalVoice } from "./portalVoice";

interface VoiceComposerButtonProps {
  onTurnStart?: () => void;
  onDictation?: (text: string) => void;
  onTranscript: (text: string, following: boolean) => Promise<boolean>;
  onCancel?: () => void;
  viewerReady?: boolean;
  disabled?: boolean;
}

/** Optional Audio Tools voice control. Text entry remains independent. */
export function VoiceComposerButton({ onTurnStart, onDictation, onTranscript, onCancel, disabled = false, viewerReady = false }: VoiceComposerButtonProps) {
  const { t } = useTranslation();
  const [continueListening, setContinueListening] = useState(false);
  const [following, setFollowing] = useState(false);
  const generation = useRef(0);
  const cancelled = useRef(false);
  const manualStop = useRef(false);
  const cancel = useCallback(() => {
    generation.current++;
    onCancel?.();
    cancelled.current = true;
    setContinueListening(false);
    setFollowing(false);
  }, [onCancel]);
  const commands = useRef(false);
  const handleTranscript = useCallback((text: string) => {
    const value = text.trim();
    if (cancelled.current || document.hidden || !value) return;
    // The next activation owns a fresh receipt even for identical words.
    cancelled.current = true;
    if (!commands.current && onDictation) {
      onDictation(value);
      return;
    }
    if (/^stop listening[.!?]?$/i.test(value)) {
      cancel();
      return;
    }
    const turn = ++generation.current;
    setFollowing(false);
    void Promise.resolve(onTranscript(value, following)).then(resume => {
      if (!manualStop.current && turn === generation.current && resume && !document.hidden) setContinueListening(true);
    }).catch(cancel);
  }, [onTranscript, onDictation, cancel, following]);
  const voice = useVoiceInput({
    services: portalVoice.services,
    voiceEnabled: portalVoice.enabled,
    voiceLanguage: "en",
    vadSilenceTimeoutMs: 700,
    persistentMode: false,
    wakeWordEnabled: false,
    segmentSilenceMs: 700,
    capabilityCheck: portalVoice.capabilityCheck,
    deliveryMode: "turn",
    onTurnStart,
    onTranscript: handleTranscript,
  });
  const active = voice.isActive || voice.isPreparing || voice.isTranscribing;
  // Preserve the gesture-unlocked Web Audio clock through transcription and
  // the handoff to a follow-up phrase. Capture still stops between turns.
  const needsAudio = active || continueListening;
  useEffect(() => {
    if (needsAudio) return holdSharedAudioContext();
  }, [needsAudio]);
  const unavailable = !voice.supported;
  const shortcut = useContext(VoiceShortcut);
  const button = useRef<HTMLButtonElement>(null);
  const latestVoice = useRef(voice);
  latestVoice.current = voice;
  const toggle = useCallback((commandMode = false) => {
    cancel();
    const current = latestVoice.current;
    if (current.isActive || current.isPreparing) {
      // Stop a follow-up without treating ambient speech as a command.
      manualStop.current = true;
      cancelled.current = following;
      current.stopRecording();
    } else {
      commands.current = commandMode;
      manualStop.current = false;
      cancelled.current = false;
      void current.startRecording({ vadEnabled: true }).catch(cancel);
    }
  }, [cancel, following]);
  useEffect(() => {
    if (!shortcut || disabled || (unavailable && voicePreference() !== "text") || voice.isTranscribing || !shortcut.claim()) return;
    if (voicePreference() !== "text") toggle();
    else button.current?.closest("form")?.querySelector("textarea")?.focus();
  }, [shortcut, disabled, unavailable, voice.isTranscribing, toggle]);
  useEffect(() => {
    if (!continueListening) return;
    if (!viewerReady || disabled || active || unavailable) {
      const expiry = window.setTimeout(cancel, 6000);
      return () => window.clearTimeout(expiry);
    }
    if (document.hidden) { cancel(); return; }
    setContinueListening(false);
    setFollowing(true);
    cancelled.current = false;
    void latestVoice.current.startRecording({ vadEnabled: true }).catch(cancel);
  }, [continueListening, viewerReady, disabled, active, unavailable, cancel]);
  useEffect(() => {
    const stop = () => {
      cancel();
      const current = latestVoice.current;
      if (current.isActive || current.isPreparing) current.stopRecording();
    };
    const onVisibility = () => { if (document.hidden) stop(); };
    const timer = active ? window.setTimeout(stop, following ? 15_000 : 60_000) : undefined;
    document.addEventListener("visibilitychange", onVisibility);
    if (following && !viewerReady) stop();
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [active, following, viewerReady, cancel]);
  useEffect(() => () => {
    generation.current++;
    cancelled.current = true;
  }, []);
  const label = unavailable
    ? t(strings.chat.composer.voiceUnavailable)
    : active
      ? t(strings.chat.composer.voiceStop)
      : t(strings.chat.composer.voiceStart);

  return (
    <>
    <Button ref={button} size="lg" shape="square"
      type="button"
      variant="outline"
      aria-label={label}
      title={label}
      disabled={(!active && disabled) || unavailable || voice.isTranscribing}
      onClick={() => toggle()}

      >{active ? <MicOff aria-hidden className="mr-2 h-4 w-4" /> : <Mic aria-hidden className="mr-2 h-4 w-4" />}
      {label}
    </Button>
    {onDictation && !active && !unavailable && (
      <Button type="button" variant="outline" disabled={disabled || continueListening}
        onClick={() => toggle(true)}>
        {t(strings.chat.composer.voiceCommands)}
      </Button>
    )}
    {following && active && <span role="status">{t(strings.chat.composer.listening)}</span>}
    <LocalRecordingReview labels={{
      title: t(strings.recordingReview.title),
      notice: t(strings.recordingReview.notice),
      download: t(strings.recordingReview.download),
      remove: t(strings.recordingReview.remove),
      close: t(strings.recordingReview.close),
      unavailable: t(strings.recordingReview.unavailable),
    }} />
    {voice.error && <span role="alert">{voice.error}</span>}
    </>
  );
}
