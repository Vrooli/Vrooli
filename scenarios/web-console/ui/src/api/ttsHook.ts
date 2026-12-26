// Claude-hook / Codex-tailer TTS routing state — a web-console-internal
// concern that does NOT belong in audio-integration (audio-tools knows
// nothing about Claude project settings or the Codex rollout tailer).
//
// All audio synthesis, voice listing, and summarize knobs go through
// audio-integration; this module exposes only the web-console-specific
// glue: routing status, ack ingestion, playback-event ingestion, and the
// auto/backend/startMuted preference triple.

import { authenticatedRestRequest } from "./client";

export type TTSBackendPreference = "auto" | "kokoro" | "browser";

export interface TTSHookConfig {
  autoEnabled: boolean;
  backend: TTSBackendPreference;
  startMuted: boolean;
}

export interface TTSRoutingResult {
  appended: boolean;
  code: string;
  reason: string;
  source: string;
  sessionId?: string;
  eventId?: string;
  sequence?: number;
  duplicate?: boolean;
}

export interface TTSClientAck {
  eventId: string;
  source: string;
  sessionId: string;
  stage: string;
  backend?: string;
  message?: string;
}

export interface TTSPlaybackEvent {
  source: string;
  stage: string;
  backend?: string;
  sessionId?: string;
  message?: string;
}

export interface TTSHookStatus {
  config: TTSHookConfig;
  hookRegistered: boolean;
  hookCode?: string;
  hookReason: string;
  hookSettingsPath?: string;
  lastHookRouting?: TTSRoutingResult;
  lastHookRoutingAt?: string;
  lastTailerRouting?: TTSRoutingResult;
  lastTailerRoutingAt?: string;
  lastHookAck?: TTSClientAck;
  lastHookAckAt?: string;
  lastTailerAck?: TTSClientAck;
  lastTailerAckAt?: string;
  lastPlaybackEvent?: TTSPlaybackEvent;
  lastPlaybackAt?: string;
  audioToolsCapability?: string;
  audioToolsCapabilityLabel?: string;
}

async function requestJSON<T>(path: string, init: RequestInit, operation: string): Promise<T> {
  const response = await authenticatedRestRequest(path, init, `${operation} failed`);
  return (await response.json()) as T;
}

export async function getTTSHookStatus(): Promise<TTSHookStatus> {
  return requestJSON<TTSHookStatus>("/api/v1/tts-hook/status", {
    method: "GET",
    headers: { Accept: "application/json" },
  }, "TTS hook status");
}

export async function updateTTSHookConfig(
  patch: Partial<TTSHookConfig>,
): Promise<TTSHookConfig> {
  return requestJSON<TTSHookConfig>("/api/v1/tts-hook/config", {
    method: "PUT",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify(patch),
  }, "TTS hook configuration");
}

export async function recordTTSHookAck(ack: TTSClientAck): Promise<void> {
  await authenticatedRestRequest("/api/v1/tts-hook/ack", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(ack),
  }, "TTS hook acknowledgement failed");
}

export async function recordTTSPlaybackEvent(event: TTSPlaybackEvent): Promise<void> {
  await authenticatedRestRequest("/api/v1/tts-hook/playback", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(event),
  }, "TTS playback event failed");
}
