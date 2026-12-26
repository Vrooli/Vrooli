import { holdSharedAudioContext } from "@vrooli/audio-capture-browser";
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
  onTranscript: (text: string, following: boolean) => Promise<boolean>;
  onCancel?: () => void;
  viewerReady?: boolean;
  disabled?: boolean;
}

export type FinalTranscriptState = { normalized: string; at: number };

/**
 * Accepts a finalized transcript once per short callback window. Audio Tools
 * can deliver the same final event from both its streaming and batch paths;
 * callers use the returned state only after acceptance.
 */
export function acceptFinalTranscript(
  text: string,
  previous: FinalTranscriptState | undefined,
  now: number,
  windowMs = 2_000,
): { value: string; state: FinalTranscriptState } | undefined {
  const value = text.trim();
  if (!value) return undefined;
  const normalized = value.replace(/\s+/g, " ").toLocaleLowerCase();
  if (previous && previous.normalized === normalized && now - previous.at <= windowMs) return undefined;
  return { value, state: { normalized, at: now } };
}

/** Optional Audio Tools voice control. Text entry remains independent. */
export function VoiceComposerButton({ onTranscript, onCancel, disabled = false, viewerReady = false }: VoiceComposerButtonProps) {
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
  const lastFinal = useRef<FinalTranscriptState>();
  const handleTranscript = useCallback((text: string) => {
    const accepted = acceptFinalTranscript(text, lastFinal.current, Date.now());
    if (!accepted) return;
    lastFinal.current = accepted.state;
    if (cancelled.current || document.hidden) return;
    if (/^stop listening[.!?]?$/i.test(accepted.value)) {
      cancel();
      return;
    }
    const turn = ++generation.current;
    setFollowing(false);
    void Promise.resolve(onTranscript(accepted.value, following)).then(resume => {
      if (!manualStop.current && turn === generation.current && resume && !document.hidden) setContinueListening(true);
    }).catch(cancel);
  }, [onTranscript, cancel, following]);
  const voice = useVoiceInput({
    services: portalVoice.services,
    voiceEnabled: portalVoice.enabled,
    voiceLanguage: "en",
    vadSilenceTimeoutMs: 700,
    persistentMode: false,
    wakeWordEnabled: false,
    segmentSilenceMs: 700,
    capabilityCheck: portalVoice.capabilityCheck,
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
  const toggle = useCallback(() => {
    cancel();
    const current = latestVoice.current;
    if (current.isActive || current.isPreparing) {
      // Stop a follow-up without treating ambient speech as a command.
      manualStop.current = true;
      cancelled.current = following;
      current.stopRecording();
    } else {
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
      onClick={toggle}

      >{active ? <MicOff aria-hidden className="mr-2 h-4 w-4" /> : <Mic aria-hidden className="mr-2 h-4 w-4" />}
      {label}
    </Button>
    {following && active && <span role="status">{t(strings.chat.composer.listening)}</span>}
    {voice.error && <span role="alert">{voice.error}</span>}
    </>
  );
}
