import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp, Keyboard, Mic, Plus, Volume2, VolumeX, X } from "lucide-react";
import { useVoiceInput } from "@vrooli/react-component-library/useVoiceInput/3";
import { MessageRole } from "@vrooli/proto-types/portal/v1/message/message_pb";
import { readPortalRemoteVoiceRequest } from "../chat/portalRemoteVoice";
import { portalSpeech, portalVoice } from "../chat/portalVoice";
import { useTvVoiceChat } from "./useTvVoiceChat";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import "./TvVoiceOverlay.css";

declare global {
  interface Window {
    PortalVoiceHost?: {
      ready?: () => void;
      close?: () => void;
      mode?: (mode: OverlayMode) => void;
    };
  }
}

type OverlayMode = "idle" | "hold" | "sidebar";
type SpeechState = "idle" | "checking" | "speaking" | "unavailable";

const HOLD_DELAY_MS = 320;
const STOP_FALLBACK_MS = 6_000;
const WAVE_BAR_COUNT = 92;
const WAVE_BAR_HEIGHT = 86;
const WAVE_BAR_SHAPES = Array.from({ length: WAVE_BAR_COUNT }, (_, index) => {
  const t = index / Math.max(1, WAVE_BAR_COUNT - 1);
  const arch = Math.sin(Math.PI * Math.min(1, Math.max(0, t)));
  const syllables = 0.5 + 0.5 * Math.sin(t * Math.PI * 7.2 - 0.4);
  const detail = 0.5 + 0.5 * Math.sin(index * 1.93 + 0.7) * Math.cos(index * 0.71);
  return Math.min(1, 0.15 + arch * (0.44 + 0.3 * syllables) + detail * 0.16 * arch);
});

function waveBarScale(index: number, level: number): number {
  const signal = Math.max(0, Math.min(1, level));
  return (8 + (WAVE_BAR_SHAPES[index] ?? 0) * (24 + signal * 56)) / WAVE_BAR_HEIGHT;
}

function transcriptWords(text: string) {
  const words = text.trim().split(/\s+/).filter(Boolean);
  return words.map((word, index) => ({
    word,
    live: index >= words.length - 2,
  }));
}

function useAssistantSpeech() {
  const [state, setState] = useState<SpeechState>("idle");
  const abortRef = useRef<AbortController | null>(null);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const objectUrlRef = useRef<string | null>(null);

  const stop = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    audioRef.current?.pause();
    audioRef.current = null;
    if (objectUrlRef.current) {
      URL.revokeObjectURL(objectUrlRef.current);
      objectUrlRef.current = null;
    }
    if (typeof window !== "undefined" && "speechSynthesis" in window) window.speechSynthesis.cancel();
    setState("idle");
  }, []);

  useEffect(() => () => { stop(); }, [stop]);

  const speak = useCallback(async (text: string) => {
    const trimmed = text.trim();
    if (!trimmed) return;
    stop();
    const controller = new AbortController();
    abortRef.current = controller;
    setState("checking");
    try {
      if (portalSpeech.enabled && await portalSpeech.capabilityCheck()) {
        const blob = await portalSpeech.synthesize(trimmed, controller.signal);
        if (controller.signal.aborted) return;
        const url = URL.createObjectURL(blob);
        objectUrlRef.current = url;
        const player = new Audio(url);
        audioRef.current = player;
        player.onended = () => { if (objectUrlRef.current === url) stop(); };
        setState("speaking");
        await player.play();
        return;
      }
      if (typeof window === "undefined" || !("speechSynthesis" in window)) {
        setState("unavailable");
        return;
      }
      const utterance = new SpeechSynthesisUtterance(trimmed);
      utterance.onend = () => { if (!controller.signal.aborted) setState("idle"); };
      utterance.onerror = (event) => { if (event.error !== "canceled" && !controller.signal.aborted) setState("unavailable"); };
      setState("speaking");
      window.speechSynthesis.speak(utterance);
    } catch (cause) {
      if (controller.signal.aborted || (cause instanceof Error && cause.name === "AbortError")) return;
      setState(portalSpeech.enabled ? "idle" : "unavailable");
    }
  }, [stop]);

  return { state, speak, stop };
}

/**
 * Portal's TV voice surface. Native Portal TV opens this route in a transparent
 * WebView and forwards the remote microphone key as down/up postMessages.
 * Press-and-hold renders only the live waveform and transcript. A short press
 * opens the floating sidebar with Portal chat and real controls.
 */
export function TvVoiceOverlay() {
  const [mode, setMode] = useState<OverlayMode>("idle");
  const [viewportScale, setViewportScale] = useState(1);
  const [input, setInput] = useState("");
  const [voiceError, setVoiceError] = useState<string | null>(null);
  const modeRef = useRef<OverlayMode>(mode);
  modeRef.current = mode;
  const { t } = useTranslation();
  const chat = useTvVoiceChat();
  const chatRef = useRef(chat);
  chatRef.current = chat;
  const inputRef = useRef<HTMLInputElement>(null);
  const chatScrollRef = useRef<HTMLDivElement>(null);
  const holdTimerRef = useRef<number | null>(null);
  const stopTimerRef = useRef<number | null>(null);
  const activeDownRef = useRef<string | null>(null);
  const holdRequestRef = useRef<string | null>(null);
  const finalHandledRef = useRef(false);
  const discardTurnRef = useRef(false);
  const voiceErrorBaselineRef = useRef<string | null>(null);
  const beginHoldRef = useRef<(requestId: string) => void>(() => undefined);
  const finishHoldRef = useRef<(requestId: string) => void>(() => undefined);
  const openSidebarRef = useRef<() => void>(() => undefined);
  const closeOverlayRef = useRef<() => void>(() => undefined);
  const speech = useAssistantSpeech();

  useEffect(() => {
    window.PortalVoiceHost?.mode?.(mode);
  }, [mode]);

  useEffect(() => {
    const updateScale = () => {
      const scale = Math.min(window.innerWidth / 1920, window.innerHeight / 1080);
      setViewportScale(Number.isFinite(scale) && scale > 0 ? scale : 1);
    };
    updateScale();
    window.addEventListener("resize", updateScale);
    return () => window.removeEventListener("resize", updateScale);
  }, []);

  const clearHoldTimer = useCallback(() => {
    if (holdTimerRef.current !== null) {
      window.clearTimeout(holdTimerRef.current);
      holdTimerRef.current = null;
    }
  }, []);

  const clearStopTimer = useCallback(() => {
    if (stopTimerRef.current !== null) {
      window.clearTimeout(stopTimerRef.current);
      stopTimerRef.current = null;
    }
  }, []);

  const handleVoiceFinal = useCallback((raw: string) => {
    const accepted = raw.trim();
    if (!accepted || finalHandledRef.current || discardTurnRef.current || modeRef.current !== "hold") return;
    finalHandledRef.current = true;
    clearStopTimer();
    setVoiceError(null);
    setMode("sidebar");
    void chatRef.current.sendMessage(accepted);
  }, [clearStopTimer]);

  const voice = useVoiceInput({
    services: portalVoice.services,
    voiceEnabled: portalVoice.enabled,
    voiceLanguage: "en",
    vadSilenceTimeoutMs: 900,
    persistentMode: false,
    wakeWordEnabled: false,
    segmentSilenceMs: 700,
    capabilityCheck: portalVoice.capabilityCheck,
    onTranscript: handleVoiceFinal,
  });
  const voiceRef = useRef(voice);
  voiceRef.current = voice;

  const beginHold = useCallback((requestId: string) => {
    holdRequestRef.current = requestId;
    finalHandledRef.current = false;
    discardTurnRef.current = false;
    clearStopTimer();
    setVoiceError(null);
    setInput("");
    const current = voiceRef.current;
    voiceErrorBaselineRef.current = current.error;
    setMode("hold");
    if (!portalVoice.enabled || !current.supported) {
      setVoiceError(current.capabilityReason || (portalVoice.enabled ? t(strings.tvVoice.voiceUnavailable) : t(strings.tvVoice.audioToolsNotConfigured)));
      setMode("sidebar");
      return;
    }
    void current.startRecording({ vadEnabled: true }).catch((cause: unknown) => {
      setVoiceError(cause instanceof Error ? cause.message : t(strings.tvVoice.startFailed));
      setMode("sidebar");
    });
  }, [clearStopTimer, t]);

  const finishHold = useCallback((requestId: string) => {
    clearStopTimer();
    if (modeRef.current !== "hold" || holdRequestRef.current !== requestId) return;
    const current = voiceRef.current;
    if (current.error && current.error !== voiceErrorBaselineRef.current) setVoiceError(current.error);
    if (!current.isActive && !current.isPreparing) {
      setMode("sidebar");
      return;
    }
    current.stopRecording({ reason: "user" });
    stopTimerRef.current = window.setTimeout(() => {
      if (modeRef.current === "hold") {
        setVoiceError(t(strings.tvVoice.noSpeech));
        setMode("sidebar");
      }
    }, STOP_FALLBACK_MS);
  }, [clearStopTimer, t]);

  const openSidebar = useCallback(() => {
    clearHoldTimer();
    holdRequestRef.current = null;
    setMode("sidebar");
    setVoiceError(null);
  }, [clearHoldTimer]);

  const closeOverlay = useCallback(() => {
    clearHoldTimer();
    clearStopTimer();
    activeDownRef.current = null;
    holdRequestRef.current = null;
    discardTurnRef.current = true;
    const current = voiceRef.current;
    if (current.isRecording || current.isListening) current.stopRecording({ reason: "user" });
    else if (current.isTranscribing) current.cancelTranscription();
    speech.stop();
    setMode("idle");
    setVoiceError(null);
    setInput("");
    window.PortalVoiceHost?.close?.();
  }, [clearHoldTimer, clearStopTimer, speech]);

  beginHoldRef.current = beginHold;
  finishHoldRef.current = finishHold;
  openSidebarRef.current = openSidebar;
  closeOverlayRef.current = closeOverlay;

  useEffect(() => {
    document.documentElement.classList.add("tv-voice-document");
    document.body.classList.add("tv-voice-document");
    const trustedSource = window.parent !== window ? window.parent : window;
    const handleMessage = (event: MessageEvent) => {
      const request = readPortalRemoteVoiceRequest(event, window.location.origin, trustedSource);
      if (!request) return;
      if (request.action === "press") {
        openSidebarRef.current();
        return;
      }
      if (request.action === "down") {
        if (activeDownRef.current === request.requestId) return;
        activeDownRef.current = request.requestId;
        clearHoldTimer();
        holdTimerRef.current = window.setTimeout(() => {
          holdTimerRef.current = null;
          if (activeDownRef.current === request.requestId) beginHoldRef.current(request.requestId);
        }, HOLD_DELAY_MS);
        return;
      }
      if (activeDownRef.current !== request.requestId) return;
      activeDownRef.current = null;
      const shortPress = holdTimerRef.current !== null;
      clearHoldTimer();
      if (modeRef.current === "hold" && holdRequestRef.current === request.requestId) {
        finishHoldRef.current(request.requestId);
      } else if (shortPress || modeRef.current === "idle") {
        openSidebarRef.current();
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && modeRef.current !== "idle") {
        event.preventDefault();
        closeOverlayRef.current();
      }
    };
    window.addEventListener("message", handleMessage);
    window.addEventListener("keydown", handleKeyDown);
    window.PortalVoiceHost?.ready?.();
    return () => {
      window.removeEventListener("message", handleMessage);
      window.removeEventListener("keydown", handleKeyDown);
      clearHoldTimer();
      clearStopTimer();
      document.documentElement.classList.remove("tv-voice-document");
      document.body.classList.remove("tv-voice-document");
    };
  }, [clearHoldTimer, clearStopTimer]);

  useEffect(() => {
    if (mode !== "hold" || !voice.error || voice.error === voiceErrorBaselineRef.current) return;
    // A soft microphone warning (for example "no audio detected yet") must not
    // collapse the held listening surface. Wait until capture is no longer
    // active/preparing before treating the error as fatal.
    if (voice.isActive || voice.isPreparing) return;
    clearStopTimer();
    setVoiceError(voice.error);
    setMode("sidebar");
  }, [clearStopTimer, mode, voice.error, voice.isActive, voice.isPreparing]);

  useEffect(() => {
    if (mode !== "hold" || !voice.rejectedAudio) return;
    clearStopTimer();
    setVoiceError(voice.rejectedAudio.kind === "retryable" ? t(strings.tvVoice.transcribeFailed) : voice.rejectedAudio.reason);
    setMode("sidebar");
  }, [clearStopTimer, mode, t, voice.rejectedAudio]);

  useEffect(() => {
    if (mode === "idle") return;
    const node = chatScrollRef.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [chat.messages.length, chat.streamText, mode]);

  const transcript = useMemo(() => {
    if (mode !== "hold") return "";
    const finalized = voice.segments.filter((segment) => segment.isFinal).map((segment) => segment.text.trim()).filter(Boolean).join(" ");
    const partial = voice.partialTranscript.trim();
    return `${finalized}${finalized && partial ? " " : ""}${partial}`.replace(/\s+/g, " ").trim();
  }, [mode, voice.partialTranscript, voice.segments]);
  const transcriptTokens = useMemo(() => transcriptWords(transcript), [transcript]);

  const chatDayLabel = useMemo(() => {
    const raw = chat.messages.at(-1)?.createdAt;
    if (!raw) return "";
    const parsed = new Date(raw);
    if (Number.isNaN(parsed.getTime())) return "";
    const now = new Date();
    const sameDay = parsed.getFullYear() === now.getFullYear()
      && parsed.getMonth() === now.getMonth()
      && parsed.getDate() === now.getDate();
    const dateLabel = sameDay
      ? t(strings.tvVoice.today)
      : parsed.toLocaleDateString(undefined, { month: "short", day: "numeric" });
    const timeLabel = parsed.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
    return `${dateLabel} · ${timeLabel}`;
  }, [chat.messages, t]);

  const lastAssistantText = useMemo(() => {
    for (let index = chat.messages.length - 1; index >= 0; index -= 1) {
      const message = chat.messages[index];
      if (message && message.role !== MessageRole.USER && message.content.trim()) return message.content;
    }
    return "";
  }, [chat.messages]);

  const submitInput = useCallback(() => {
    const text = input.trim();
    if (!text || chat.loading || chat.sending) return;
    setInput("");
    void chat.sendMessage(text);
  }, [chat, input]);

  if (mode === "idle") return null;

  const canvasStyle = { transform: `translate(-50%, -50%) scale(${String(viewportScale)})` };
  const speechActive = speech.state === "checking" || speech.state === "speaking";

  return (
    <div className="tv-voice-root" data-testid="tv-voice-root">
      <div className="tv-voice-canvas" style={canvasStyle}>
        {mode === "hold" ? (
          <div className="tv-voice-hold-root" data-testid="tv-voice-hold" aria-label={t(strings.tvVoice.listening)}>
            <div className="tv-voice-hold-veil" aria-hidden="true" />
            <div className="tv-voice-hold-center">
              <div className="tv-voice-wave" data-testid="tv-voice-wave" aria-hidden="true">
                {WAVE_BAR_SHAPES.map((_, index) => (
                  <i key={index} style={{ transform: `scaleY(${waveBarScale(index, voice.audioLevel).toFixed(3)})` }} />
                ))}
              </div>
              <p className="tv-voice-transcript" data-testid="tv-voice-transcript" aria-live="polite">
                {transcriptTokens.map((entry, index) => (
                  <span key={`${index}-${entry.word}`} className={entry.live ? "tv-voice-word tv-voice-word-live" : "tv-voice-word"}>
                    {entry.word}
                    {index < transcriptTokens.length - 1 ? " " : ""}
                  </span>
                ))}
                {transcript ? <span className="tv-voice-caret" aria-hidden="true" /> : null}
                {!transcript && voice.error ? <span className="tv-voice-hint">{voice.error}</span> : null}
              </p>
            </div>
          </div>
        ) : (
          <div className="tv-voice-sidebar-root" data-testid="tv-voice-sidebar-root">
            <aside className="tv-voice-sidebar" data-testid="tv-voice-sidebar" aria-label={t(strings.tvVoice.assistant)}>
              <header className="tv-voice-side-head">
                <div className="tv-voice-brand">
                  <span className="tv-voice-brand-orb" aria-hidden="true">
                    <svg viewBox="0 0 44 44" role="presentation">
                      <defs>
                        <radialGradient id="tvVoiceBrandCore" cx="0.42" cy="0.34" r="0.74">
                          <stop offset="0" stopColor="#e8fff9" stopOpacity="0.96" />
                          <stop offset="0.32" stopColor="#88f0d8" stopOpacity="0.7" />
                          <stop offset="0.72" stopColor="#0d3e44" />
                          <stop offset="1" stopColor="#06171f" />
                        </radialGradient>
                      </defs>
                      <circle cx="22" cy="22" r="19" stroke="rgba(164,245,229,.24)" strokeWidth="1" />
                      <circle cx="22" cy="22" r="14" fill="url(#tvVoiceBrandCore)" />
                      <circle cx="22" cy="22" r="14" stroke="rgba(211,255,247,.36)" strokeWidth="1" />
                      <rect x="14.5" y="19" width="2.4" height="6" rx="1.2" fill="#effffb" opacity="0.8" />
                      <rect x="18.8" y="15.5" width="2.4" height="13" rx="1.2" fill="#ffffff" />
                      <rect x="23.1" y="17.2" width="2.4" height="9.6" rx="1.2" fill="#effffb" opacity="0.9" />
                      <rect x="27.4" y="19.6" width="2.4" height="4.8" rx="1.2" fill="#effffb" opacity="0.7" />
                    </svg>
                  </span>
                  <div className="tv-voice-brand-copy">
                    <strong>{t(strings.tvVoice.brand)}</strong>
                    <span>
                      <i className={portalVoice.enabled && voice.supported ? "tv-voice-ready" : "tv-voice-offline"} aria-hidden="true" />
                      {portalVoice.enabled && voice.supported ? t(strings.tvVoice.statusReady) : t(strings.tvVoice.statusUnavailable)}
                    </span>
                  </div>
                </div>
                <div className="tv-voice-head-actions">
                  <button
                    type="button"
                    className="tv-voice-icon-button"
                    disabled={chat.loading}
                    aria-label={t(strings.tvVoice.newChat)}
                    title={t(strings.tvVoice.newChat)}
                    onClick={() => { chat.newChat(); setInput(""); setVoiceError(null); }}
                  >
                    <Plus aria-hidden="true" />
                  </button>
                  <button
                    type="button"
                    className="tv-voice-icon-button"
                    aria-label={t(strings.tvVoice.close)}
                    title={t(strings.tvVoice.close)}
                    data-testid="tv-voice-close"
                    onClick={closeOverlay}
                  >
                    <X aria-hidden="true" />
                  </button>
                </div>
              </header>

              {voiceError ? <p role="alert" className="tv-voice-alert" data-testid="tv-voice-voice-error">{voiceError}</p> : null}

              <div ref={chatScrollRef} className="tv-voice-chat" data-testid="tv-voice-chat" aria-label={t(strings.tvVoice.conversation)}>
                {chat.loading ? (
                  <p className="tv-voice-empty">{t(strings.tvVoice.loading)}</p>
                ) : chat.messages.length === 0 && !chat.streamText ? (
                  <p className="tv-voice-empty">{t(strings.tvVoice.empty)}</p>
                ) : (
                  <div className="tv-voice-messages">
                    {chatDayLabel ? <div className="tv-voice-chat-day">{chatDayLabel.toUpperCase()}</div> : null}
                    {chat.messages.map((message) => (
                      <article
                        key={message.id}
                        data-testid={`tv-voice-message-${message.id}`}
                        className={message.role === MessageRole.USER ? "tv-voice-message tv-voice-message-user" : "tv-voice-message tv-voice-message-assistant"}
                      >
                        {message.role !== MessageRole.USER ? (
                          <span className="tv-voice-message-mark" aria-hidden="true">
                            <svg viewBox="0 0 24 24" fill="none"><path d="M12 4.5c2.2 2.6 4.6 4.3 7.5 4.9-.5 5.1-3.3 8.4-7.5 10.1-4.2-1.7-7-5-7.5-10.1 2.9-.6 5.3-2.3 7.5-4.9Z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" /></svg>
                          </span>
                        ) : null}
                        <div className="tv-voice-message-stack">
                          <div className="tv-voice-bubble">{message.content}</div>
                        </div>
                      </article>
                    ))}
                    {chat.streamText ? (
                      <article className="tv-voice-message tv-voice-message-assistant">
                        <span className="tv-voice-message-mark" aria-hidden="true">
                          <svg viewBox="0 0 24 24" fill="none"><path d="M12 4.5c2.2 2.6 4.6 4.3 7.5 4.9-.5 5.1-3.3 8.4-7.5 10.1-4.2-1.7-7-5-7.5-10.1 2.9-.6 5.3-2.3 7.5-4.9Z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" /></svg>
                        </span>
                        <div className="tv-voice-message-stack">
                          <div className="tv-voice-bubble">{chat.streamText}</div>
                        </div>
                      </article>
                    ) : null}
                  </div>
                )}
              </div>

              {chat.error ? <p role="alert" className="tv-voice-alert" data-testid="tv-voice-chat-error">{chat.error}</p> : null}

              <div className="tv-voice-quick" aria-label={t(strings.tvVoice.suggestedPrompts)}>
                {[t(strings.tvVoice.promptTonight), t(strings.tvVoice.promptYouTube), t(strings.tvVoice.promptDimLights)].map((prompt) => (
                  <button
                    key={prompt}
                    type="button"
                    className="tv-voice-quick-chip"
                    disabled={chat.loading || chat.sending}
                    onClick={() => { void chat.sendMessage(prompt); }}
                  >
                    {prompt}
                  </button>
                ))}
              </div>

              <div className="tv-voice-composer">
                <div className="tv-voice-composer-main">
                  <span className="tv-voice-mic-indicator" aria-hidden="true"><Mic /></span>
                  <input
                    ref={inputRef}
                    className="tv-voice-input"
                    data-testid="tv-voice-input"
                    value={input}
                    onChange={(event) => setInput(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" && !event.shiftKey) {
                        event.preventDefault();
                        submitInput();
                      }
                    }}
                    placeholder={t(strings.tvVoice.inputPlaceholder)}
                    aria-label={t(strings.tvVoice.messageLabel)}
                    disabled={chat.loading || chat.sending}
                    autoComplete="off"
                  />
                  <button
                    type="button"
                    className="tv-voice-send"
                    aria-label={t(strings.tvVoice.send)}
                    title={t(strings.tvVoice.send)}
                    data-testid="tv-voice-send"
                    disabled={chat.loading || chat.sending || input.trim().length === 0}
                    onClick={submitInput}
                  >
                    <ArrowUp aria-hidden="true" />
                  </button>
                </div>
                <div className="tv-voice-tools">
                  <button type="button" className="tv-voice-tool" onClick={() => inputRef.current?.focus()}>
                    <Keyboard aria-hidden="true" />{t(strings.tvVoice.type)}
                  </button>
                  <button type="button" disabled={chat.loading} className="tv-voice-tool" onClick={() => { chat.newChat(); setInput(""); setVoiceError(null); }}>
                    <Plus aria-hidden="true" />{t(strings.tvVoice.newChat)}
                  </button>
                  <button
                    type="button"
                    className="tv-voice-tool"
                    data-testid="tv-voice-speak"
                    disabled={!lastAssistantText || speech.state === "unavailable"}
                    onClick={() => { if (speechActive) speech.stop(); else void speech.speak(lastAssistantText); }}
                  >
                    {speechActive ? <VolumeX aria-hidden="true" /> : <Volume2 aria-hidden="true" />}
                    {speechActive ? t(strings.tvVoice.stopSpeaking) : t(strings.tvVoice.speak)}
                  </button>
                  <span className="tv-voice-tool-status">{portalVoice.enabled ? t(strings.tvVoice.audioTools) : t(strings.tvVoice.audioToolsUnavailable)}</span>
                </div>
              </div>
            </aside>
          </div>
        )}
      </div>
    </div>
  );
}
