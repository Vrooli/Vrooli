//
// Voice Input Hook — Web-Console Adapter
// =======================================
// HOST DIFFERENCE: web-console owns capability probing and command parsing.
//
// Thin adapter over `useVoiceCore` (audio-integration). All of the state-
// machine, VAD, RAF loop, wake-word, and provider lifecycle lives in the
// generic core; this adapter wires in web-console-specific concerns:
//   - workspace store reads (voice settings)
//   - capability probe via the web-console `/api/capabilities` surface
//   - voice-command parsing via the local commandParser

import { useCallback, useEffect, useMemo } from "react";
import type { CommandSuggestion, VoiceProviderFailure } from "@vrooli/audio-capture-browser";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { parseCommandDirect } from "../../hooks/voice/commandParser";
import { logActionFailure } from "../../lib/errors";
import { getVoiceStreamConfig } from "../api/voice";
import { AUDIO_TOOLS_CAPABILITY_SLUG, featureSlug, AudioToolsFeature } from "../features";
import { useScenarioVoiceCore, type VoiceCapabilityProbe } from "./useVoiceCore";

// Re-export public types and utilities for consumers and tests
export type { TranscriptionProvider, VoiceBackend, VoiceState, VoiceMode, VoiceInputState, VoiceSegment, VoiceRejection, LastTurnAudio, CommandSuggestion, StartRecordingOpts, VoiceActivitySnapshot, VoiceActivityPhase } from "@vrooli/audio-capture-browser";
export { AUDIO_BITRATE, computeFinalTimeout } from "@vrooli/audio-capture-browser";
export { createAudioFilterChain } from "@vrooli/audio-capture-browser";
export type { VadState, VadRefs, VadAction, CachedNoiseFloor } from "@vrooli/audio-capture-browser";
export { VAD_FALLBACK_SILENCE_TIMEOUT_MS, VAD_FALLBACK_SEGMENT_SILENCE_MS, VAD_FLOOR_CACHE_MAX_AGE_MS, createVadRefs, createVadRefsFromCache, extractCacheableFloor, loadNoiseFloorCache, saveNoiseFloorCache, computeSlidingNoiseFloor, vadTick } from "@vrooli/audio-capture-browser";
export { buildVoiceActivitySnapshot, VAD_AUTO_STOP_VISUAL_GRACE_MS } from "@vrooli/audio-capture-browser";
export { getSharedAudioContext, closeSharedAudioContext } from "@vrooli/audio-capture-browser";

export interface UseVoiceInputCallbacks {
  /** Called when a completed transcript is available (both one-shot and persistent). */
  onTranscript: (text: string) => void;
  /** Called when a voice command is confirmed by the user. */
  onCommandExecute?: (suggestion: CommandSuggestion) => void;
}

type CapabilitiesApi = typeof import("../../api/capabilities");

let capabilitiesApiPromise: Promise<CapabilitiesApi> | undefined;
const providerFailureOperations = {
  capture: "voice.capture.failure",
  transcription: "voice.transcription.failure",
} as const;

function loadCapabilitiesApi(): Promise<CapabilitiesApi> {
  capabilitiesApiPromise ??= import("../../api/capabilities");
  return capabilitiesApiPromise;
}

/**
 * Probe the Web Console capabilities surface for server dictation. The
 * synchronous liveness snapshot is preferred when available; otherwise we
 * fall back to the full capabilities fetch on the first probe and let the
 * background refresh interval keep the snapshot warm.
 */
export async function probeWhisperHealth(): Promise<VoiceCapabilityProbe> {
  // Embedded viewers may delegate microphone access exclusively to the
  // parent. Do not reserve a streaming session for an unusable microphone.
  const policy = typeof document === "undefined" ? undefined :
    (document as Document & { featurePolicy?: { allowsFeature(name: string): boolean } }).featurePolicy;
  if (policy && !policy.allowsFeature("microphone")) {
    return { whisperHealthy: false, streamingAvailable: false,
      capabilityReason: "This document cannot access the microphone. Use the parent application's voice input." };
  }
  const {
    fetchCapabilities,
    getCapabilitiesLivenessSnapshot,
    refreshCapabilitiesLiveness,
  } = await loadCapabilitiesApi();
  // The capability is registered under audio-tools' scenario slug; the
  // STT features it exposes are sourced from the proto-backed slug map
  // in audio-integration/features.ts. Do NOT hard-code these strings —
  // a "whisper-stt" literal hung around for months after the audio-tools
  // extraction and silently degraded voice input to Web Speech.
  const voiceInputSlug = featureSlug(AudioToolsFeature.VOICE_INPUT);
  const voiceStreamingSlug = featureSlug(AudioToolsFeature.VOICE_STREAMING);
  const unavailable = (audio: { message?: string; operatorCommand?: string } | undefined): VoiceCapabilityProbe => ({
    whisperHealthy: false,
    streamingAvailable: false,
    capabilityReason: audio?.message || "audio-tools voice input is unavailable",
    operatorCommand: audio?.operatorCommand,
  });
  const fromAudio = (audio: { status?: string; reasonCode?: string; featureStatus?: Record<string, string>; featureReason?: Record<string, string>; featureOperatorCommand?: Record<string, string>; message?: string; operatorCommand?: string } | undefined): VoiceCapabilityProbe => {
    if (!audio) return unavailable(audio);
    if (audio.status !== "available" && audio.reasonCode !== "scenario_degraded") return unavailable(audio);
    const input = audio.featureStatus?.[voiceInputSlug] ?? "unknown";
    const streaming = audio.featureStatus?.[voiceStreamingSlug] ?? "unknown";
    const serverReady = input === "available" || streaming === "available";
    const streamReason = audio.featureReason?.[voiceStreamingSlug];
    const command = streamReason
      ? audio.featureOperatorCommand?.[voiceStreamingSlug]
      : audio.featureOperatorCommand?.[voiceInputSlug] || audio.operatorCommand;
    return {
      whisperHealthy: serverReady,
      streamingAvailable: streaming === "available",
      capabilityReason: serverReady ? undefined : streamReason || audio.featureReason?.[voiceInputSlug] || `voice input is ${input}`,
      operatorCommand: serverReady ? undefined : command,
    };
  };

  // Liveness snapshot is populated by refreshCapabilitiesLiveness on a 25s
  // interval. When it's available, prefer it to avoid a network roundtrip.
  const snapshot = getCapabilitiesLivenessSnapshot();
  if (snapshot) {
    const audio = snapshot.capabilities.find((c) => c.id === AUDIO_TOOLS_CAPABILITY_SLUG);
    return fromAudio(audio);
  }

  // No snapshot yet — fetch fresh capabilities. Also kick off a liveness
  // refresh so subsequent probes have a snapshot to read.
  refreshCapabilitiesLiveness().catch(() => {});
  const caps = await fetchCapabilities();
  const audio = caps.capabilities.find((c) => c.id === AUDIO_TOOLS_CAPABILITY_SLUG);
  return fromAudio(audio);
}

/**
 * Map a parsed-command result from `parseCommandDirect` into the
 * audio-integration `CommandSuggestion` shape the core expects.
 */
function buildSuggestion(text: string): CommandSuggestion | null {
  const parsed = parseCommandDirect(text);
  if (!parsed) return null;
  return {
    id: `cmd-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`,
    commandId: parsed.command.id,
    description: parsed.command.description,
    confidence: parsed.confidence,
    rawText: parsed.rawText,
    timestamp: Date.now(),
    args: parsed.args,
  };
}

export function useScenarioVoiceInput(onTranscript: (text: string) => void) {
  const voiceEnabled = useWorkspaceStore((s) => s.voiceEnabled);
  const voiceLanguage = useWorkspaceStore((s) => s.voiceLanguage);
  const vadSilenceTimeoutMs = useWorkspaceStore((s) => s.vadSilenceTimeoutMs);
  const persistentMode = useWorkspaceStore((s) => s.persistentMode);
  const wakeWordEnabled = useWorkspaceStore((s) => s.wakeWordEnabled);
  const wakeWordThreshold = useWorkspaceStore((s) => s.wakeWordThreshold);
  const segmentSilenceMs = useWorkspaceStore((s) => s.segmentSilenceMs);

  // Hydrate workspace store from backend voice-stream config on mount AND
  // whenever the Settings modal opens (cheap unary RPC, gives near-real-time
  // sync without WatchStreamConfig). audio-tools' vad_silence_ms is the
  // single source of truth for both vadSilenceTimeoutMs (auto-stop ring
  // countdown) and segmentSilenceMs (segment boundary emission); both
  // client-side concepts collapse to one server lever.
  const settingsModalOpen = useWorkspaceStore((s) => s.settingsModalOpen);
  useEffect(() => {
    if (!voiceEnabled) return;
    let cancelled = false;
    getVoiceStreamConfig()
      .then((cfg) => {
        if (cancelled) return;
        const store = useWorkspaceStore.getState();
        if (cfg.persistentMode !== store.persistentMode) store.setPersistentMode(cfg.persistentMode);
        if (cfg.wakeWordEnabled !== store.wakeWordEnabled) store.setWakeWordEnabled(cfg.wakeWordEnabled);
        // The server's wake_word_threshold is the durable source of truth for
        // match sensitivity; hydrate the store from it (guard against an unset
        // server value of 0, which would otherwise wipe the user's setting).
        if (cfg.wakeWordThreshold > 0 && cfg.wakeWordThreshold !== store.wakeWordThreshold) {
          store.setWakeWordThreshold(cfg.wakeWordThreshold);
        }
        // Prefer vad_silence_ms (the authoritative server VAD knob) over
        // the legacy segment_silence_ms field. Fall back when zero.
        const serverSilenceMs = cfg.vadSilenceMs > 0 ? cfg.vadSilenceMs : cfg.segmentSilenceMs;
        if (serverSilenceMs > 0) {
          if (serverSilenceMs !== store.segmentSilenceMs) store.setSegmentSilenceMs(serverSilenceMs);
          if (serverSilenceMs !== store.vadSilenceTimeoutMs) store.setVadSilenceTimeoutMs(serverSilenceMs);
        }
      })
      .catch((cause: unknown) => {
        if (!cancelled) logActionFailure("voice.stream_config.hydrate", cause, { region: "audio.voice_input" });
      });
    return () => { cancelled = true; };
  }, [voiceEnabled, settingsModalOpen]);

  // Capabilities probe is a stable, ref-driven function — recreating it on
  // every render would force the core to reinstall its capability refs.
  const capabilityCheck = useCallback(probeWhisperHealth, []);
  const parseCommand = useCallback(buildSuggestion, []);
  const onProviderFailure = useCallback((failure: VoiceProviderFailure) => {
    logActionFailure(providerFailureOperations[failure.source], failure, { region: "audio.voice_input" });
  }, []);

  return useScenarioVoiceCore(useMemo(() => ({
    voiceEnabled,
    voiceLanguage,
    vadSilenceTimeoutMs,
    persistentMode,
    wakeWordEnabled,
    wakeWordThreshold,
    segmentSilenceMs,
    capabilityCheck,
    parseCommand,
    onProviderFailure,
    onTranscript,
  }), [
    voiceEnabled,
    voiceLanguage,
    vadSilenceTimeoutMs,
    persistentMode,
    wakeWordEnabled,
    wakeWordThreshold,
    segmentSilenceMs,
    capabilityCheck,
    parseCommand,
    onProviderFailure,
    onTranscript,
  ])) as ReturnType<typeof useScenarioVoiceCore> & {
    capabilityReason?: string;
    operatorCommand?: string;
  };
}
