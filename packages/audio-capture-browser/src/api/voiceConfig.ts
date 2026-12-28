import {
  rejectBehaviorFromString,
  rejectBehaviorLabel,
  speakerModeFromString,
  speakerModeLabel,
  streamingModeLabel,
  strategyPreferenceLabel,
  streamingModeFromString,
  strategyPreferenceFromString,
  type StreamingModeLabel,
  type StrategyPreferenceLabel,
} from "./protomap";

// Server configuration supplies the VAD timing used by browser clients.
export interface VoiceStreamConfig {
  flushIntervalMs: number;
  minDeltaBytes: number;
  overlapBytes: number;
  persistentMode: boolean;
  wakeWordEnabled: boolean;
  wakeWordThreshold: number;
  segmentSilenceMs: number;
  streamingMode: StreamingModeLabel;
  strategyPreference: StrategyPreferenceLabel;
  vadSilenceMs: number;
  overlapWindowMs: number;
  overlapCommitRuns: number;
  denoiseEnabled: boolean;
}

export interface SpeakerVerificationConfig {
  enabled: boolean;
  profileIds: string[];
  threshold: number;
  mode: "off" | "filter" | "advisory";
  rejectBehavior: "drop" | "show-muted";
  fallbackWithoutVerification: boolean;
}

export type WireStreamConfig = Omit<VoiceStreamConfig, "streamingMode" | "strategyPreference" | "denoiseEnabled"> & {
  // Some same-origin relays predate the optional denoising control.
  denoiseEnabled?: boolean;
  streamingMode: number;
  strategyPreference: number;
};

export type WireSpeakerConfig = Omit<SpeakerVerificationConfig, "mode" | "rejectBehavior"> & {
  mode: number;
  rejectBehavior: number;
};

export function decodeVoiceStreamConfig(c: WireStreamConfig | undefined): VoiceStreamConfig {
  return {
    flushIntervalMs: c?.flushIntervalMs ?? 0,
    minDeltaBytes: c?.minDeltaBytes ?? 0,
    overlapBytes: c?.overlapBytes ?? 0,
    persistentMode: c?.persistentMode ?? false,
    wakeWordEnabled: c?.wakeWordEnabled ?? false,
    wakeWordThreshold: c?.wakeWordThreshold ?? 0,
    segmentSilenceMs: c?.segmentSilenceMs ?? 0,
    streamingMode: streamingModeLabel(c?.streamingMode),
    strategyPreference: strategyPreferenceLabel(c?.strategyPreference),
    vadSilenceMs: c?.vadSilenceMs ?? 0,
    overlapWindowMs: c?.overlapWindowMs ?? 0,
    overlapCommitRuns: c?.overlapCommitRuns ?? 0,
    denoiseEnabled: c?.denoiseEnabled ?? false,
  };
}

export function decodeSpeakerVerificationConfig(c: WireSpeakerConfig | undefined): SpeakerVerificationConfig {
  return {
    enabled: c?.enabled ?? false,
    profileIds: c?.profileIds ?? [],
    threshold: c?.threshold ?? 0,
    mode: speakerModeLabel(c?.mode),
    rejectBehavior: rejectBehaviorLabel(c?.rejectBehavior),
    fallbackWithoutVerification: c?.fallbackWithoutVerification ?? false,
  };
}

export function encodeVoiceStreamConfigPatch(patch: Partial<VoiceStreamConfig>) {
  const paths: string[] = [];
  const cfg: Partial<WireStreamConfig> = {};
  if (patch.flushIntervalMs !== undefined) {
    cfg.flushIntervalMs = patch.flushIntervalMs;
    paths.push("flush_interval_ms");
  }
  if (patch.minDeltaBytes !== undefined) {
    cfg.minDeltaBytes = patch.minDeltaBytes;
    paths.push("min_delta_bytes");
  }
  if (patch.overlapBytes !== undefined) {
    cfg.overlapBytes = patch.overlapBytes;
    paths.push("overlap_bytes");
  }
  if (patch.persistentMode !== undefined) {
    cfg.persistentMode = patch.persistentMode;
    paths.push("persistent_mode");
  }
  if (patch.wakeWordEnabled !== undefined) {
    cfg.wakeWordEnabled = patch.wakeWordEnabled;
    paths.push("wake_word_enabled");
  }
  if (patch.wakeWordThreshold !== undefined) {
    cfg.wakeWordThreshold = patch.wakeWordThreshold;
    paths.push("wake_word_threshold");
  }
  if (patch.segmentSilenceMs !== undefined) {
    cfg.segmentSilenceMs = patch.segmentSilenceMs;
    paths.push("segment_silence_ms");
  }
  if (patch.streamingMode !== undefined) {
    cfg.streamingMode = streamingModeFromString(patch.streamingMode);
    paths.push("streaming_mode");
  }
  if (patch.strategyPreference !== undefined) {
    cfg.strategyPreference = strategyPreferenceFromString(patch.strategyPreference);
    paths.push("strategy_preference");
  }
  if (patch.vadSilenceMs !== undefined) {
    cfg.vadSilenceMs = patch.vadSilenceMs;
    paths.push("vad_silence_ms");
  }
  if (patch.overlapWindowMs !== undefined) {
    cfg.overlapWindowMs = patch.overlapWindowMs;
    paths.push("overlap_window_ms");
  }
  if (patch.overlapCommitRuns !== undefined) {
    cfg.overlapCommitRuns = patch.overlapCommitRuns;
    paths.push("overlap_commit_runs");
  }
  if (patch.denoiseEnabled !== undefined) {
    cfg.denoiseEnabled = patch.denoiseEnabled;
    paths.push("denoise_enabled");
  }
  return { paths, config: cfg };
}

export function encodeSpeakerVerificationConfigPatch(patch: Partial<SpeakerVerificationConfig>) {
  const paths: string[] = [];
  const cfg: Partial<WireSpeakerConfig> = {};
  if (patch.enabled !== undefined) {
    cfg.enabled = patch.enabled;
    paths.push("enabled");
  }
  if (patch.profileIds !== undefined) {
    cfg.profileIds = patch.profileIds;
    paths.push("profile_ids");
  }
  if (patch.threshold !== undefined) {
    cfg.threshold = patch.threshold;
    paths.push("threshold");
  }
  if (patch.mode !== undefined) {
    cfg.mode = speakerModeFromString(patch.mode);
    paths.push("mode");
  }
  if (patch.rejectBehavior !== undefined) {
    cfg.rejectBehavior = rejectBehaviorFromString(patch.rejectBehavior);
    paths.push("reject_behavior");
  }
  if (patch.fallbackWithoutVerification !== undefined) {
    cfg.fallbackWithoutVerification = patch.fallbackWithoutVerification;
    paths.push("fallback_without_verification");
  }
  return { paths, config: cfg };
}
