// audio-integration — swarm-manager's audio surface.
//
// The browser uses Swarm Manager's same-origin Connect RPCs and WebSocket.
// Swarm Manager owns the inter-scenario hop to Audio Tools.
// HOST DIFFERENCE: swarm exports its local config/client context and
// scenario-specific RPC adapters; capture orchestration remains package-owned.

import { registerVoiceTransport as registerBrowserVoiceTransport } from "@vrooli/audio-capture-browser";
import { openVoiceStream, transcribeAudioWithRetry, transcribeAudioWithRetryDetailed } from "./api/voice";

export function registerScenarioVoiceTransport(): void {
  registerBrowserVoiceTransport({
    retainedRoutePolicy: "exact-model",
    openStream: (start, handlers) => openVoiceStream(start, handlers),
    transcribeRetainedWithIdentity: (blob, language, route) => transcribeAudioWithRetryDetailed(blob, 2, language, route),
    transcribeRetained: (blob, language, route) => transcribeAudioWithRetry(blob, 2, language, route),
  });
}

export { MicReadinessIndicator } from "./MicReadinessIndicator";
export type { MicReadinessIndicatorProps } from "./MicReadinessIndicator";
export { useVoiceConfigStore } from "./hooks/useVoiceConfigStore";
export type { VoiceConfigState } from "./hooks/useVoiceConfigStore";
export { useHydrateVoiceConfig } from "./hooks/useHydrateVoiceConfig";



// Connect client + React context for consumers calling audio-tools RPCs.
export {
  createAudioToolsClient,
  AudioToolsProvider,
  useAudioToolsClient,
  useAudioToolsUnavailableReason,
  useAudioToolsVoiceCapabilityProbe,
  getActiveAudioToolsClient,
  setActiveAudioToolsClientForTesting,
} from "./client";
export type {
  AudioToolsClient,
  CreateAudioToolsClientOptions,
  AudioToolsProviderProps,
} from "./client";

// =============================================================================
// Voice (STT) capability surface.
//
// The protocol, PCM provider, voice core, VAD, lifecycle, and wake-word
// substrate are exported from the shared browser package. Only the
// microphone readiness seam remains host-local where it exists.
export * from "@vrooli/audio-capture-browser";
export { WhisperProvider } from "./hooks/voice/WhisperProvider";

// TTS capability surface.
// =============================================================================

export type { TTSBackend, TTSPlaybackCapabilities, TTSPlaybackState, TTSProvider, TTSSpeakOptions, TTSVoiceInfo } from "@vrooli/audio-capture-browser";
export { KokoroProvider, BrowserTTSProvider } from "@vrooli/audio-capture-browser";

// =============================================================================
// API surfaces (audio operations against swarm-manager's own API).
// =============================================================================

export {
  synthesizeTTS,
  fetchCachedTTS,
  getTTSVoices,
  getTTSConfig,
  updateTTSConfig,
  getTTSSummarizeConfig,
  listTTSSummarizeModels,
  updateTTSSummarizeConfig,
  reportTTSEvent,
} from "./api/tts";
export type { TTSConfig, TTSSummarizeConfig, TTSSummarizeModel, TTSPlaybackEvent } from "./api/tts";

export {
  openVoiceStream,
  transcribeAudio,
  transcribeAudioBypassFilter,
  transcribeAudioWithRetry,
  getVoiceStreamConfig,
  updateVoiceStreamConfig,
  getWakeWordConfig,
  updateWakeWordConfig,
  deleteWakeWordConfig,
  getSpeakerVerificationConfig,
  updateSpeakerVerificationConfig,
  getSpeakerVerificationStatus,
  listSpeakerVerificationProfiles,
  enrollSpeakerVerificationProfile,
  clearSpeakerVerificationProfile,
  removeSpeakerVerificationProfile,
  deleteSpeakerVerificationProfile,
} from "./api/voice";
export type {
  VoiceStreamConfig,
  WakeWordConfig,
  WakeWordSampleData,
  WakeWordTemplateData,
  WakeWordSampleInput,
  WakeWordTemplateInput,
  SpeakerVerificationConfig,
  SpeakerVerificationProfile,
  SpeakerVerificationInfo,
  SpeakerVerificationStatusResponse,
  SpeakerVerificationEnrollmentResponse,
  SpeakerVerificationEnrollResult,
} from "./api/voice";

// =============================================================================
// Generic, scenario-agnostic core React hooks.
// =============================================================================

export { useScenarioVoiceCore as useVoiceCore } from "./hooks/useVoiceCore";
export type { UseVoiceCoreOptions, VoiceCapabilityProbe } from "./hooks/useVoiceCore";

export { useTextToSpeechCore } from "@vrooli/audio-capture-browser";
export type {
  UseTextToSpeechCoreOptions,
  TTSCoreSpeakSettings,
  TTSCoreState,
  TTSCorePlaybackEvent,
} from "@vrooli/audio-capture-browser";
