import { LocalRecordingReview } from "@vrooli/audio-capture-browser";
// MicButton — composer-side host that wires audio-tools' voice pipeline
// (useVoiceCore) to swarm-manager's themed VoiceMicButton. VAD timing is
// pulled from useVoiceConfigStore so the ring countdown matches audio-
// tools' actual server-side cut (`stt_stream_config.vad_silence_ms`).
//
// Used in:
//   - SessionConversation.tsx (Session Details composer)
//   - quick-capture-input.tsx (Quick Capture dialog)
//   - MessageComposer.tsx (generic composer)

import { useCallback, useEffect } from "react";

import { useVoiceCore, useAudioToolsVoiceCapabilityProbe, useVoiceConfigStore, useServerVadStateStore } from "../../audio-integration";
import VoiceMicButton from "./VoiceMicButton";

interface MicButtonProps {
  onTranscript: (text: string) => void;
  onTurnStart?: () => void;
  onTurnEnd?: () => void;
  onPartialTranscript?: (text: string) => void;
  disabled?: boolean;
  testId?: string;
}

export function MicButton({ onTurnStart, onTurnEnd, onTranscript, onPartialTranscript, disabled, testId }: MicButtonProps) {
  const voiceCapability = useAudioToolsVoiceCapabilityProbe();
  const vadSilenceTimeoutMs = useVoiceConfigStore((s) => s.vadSilenceTimeoutMs);
  const segmentSilenceMs = useVoiceConfigStore((s) => s.segmentSilenceMs);
  const persistentMode = useVoiceConfigStore((s) => s.persistentMode);
  const wakeWordEnabled = useVoiceConfigStore((s) => s.wakeWordEnabled);
  const wakeWordThreshold = useVoiceConfigStore((s) => s.wakeWordThreshold);
  const serverVad = useServerVadStateStore((s) => s);

  const voice = useVoiceCore({
    voiceEnabled: voiceCapability.inputAvailable && !disabled,
    voiceLanguage: "en",
    vadSilenceTimeoutMs,
    persistentMode,
    wakeWordEnabled,
    wakeWordThreshold,
    segmentSilenceMs,
    lowLatencyVoice: false,
    capabilityCheck: voiceCapability.capabilityCheck,
    deliveryMode: "turn",
    onTurnStart,
    onTranscript,
  });

  useEffect(() => {
    onPartialTranscript?.(voice.partialTranscript);
  }, [onPartialTranscript, voice.partialTranscript]);

  useEffect(() => {
    if (voice.voiceState === "idle") onTurnEnd?.();
  }, [voice.voiceState, onTurnEnd]);

  const handleStart = useCallback(() => {
    void voice.startRecording();
  }, [voice]);

  const handleStop = useCallback(() => {
    voice.stopRecording();
  }, [voice]);

  const rejection = voice.rejectedAudio;
  const excluded = rejection?.kind === "explanatory" || rejection?.cause === "speaker-rejected";
  const supported = voiceCapability.inputAvailable;
  const errorMessage = voiceCapability.inputReason
    ? `Voice input unavailable (${voiceCapability.inputReason})`
    : voice.error;

  return (
    <>
      <VoiceMicButton
        supported={supported}
        isPreparing={voice.isPreparing}
        isRecording={voice.isRecording}
        isListening={voice.isListening}
        isPassive={voice.isPassive}
        isTranscribing={voice.isTranscribing}
        error={errorMessage}
        backend={voice.backend}
        audioLevel={voice.audioLevel}
        voiceActivity={voice.voiceActivity}
        serverVad={serverVad}
        partialTranscript={voice.partialTranscript}
        onStart={handleStart}
        onStop={handleStop}
        onCancel={voice.cancelTranscription}
        onExitPassive={voice.exitPassiveMode}
        buttonClassName="mb-0.5"
        testId={testId}
      />
      {excluded && (
        <span role="alert" className="max-w-56 text-xs">
          Speaker filtering interrupted dictation. Check your draft before sending.{" "}
          <button type="button" className="underline" onClick={voice.dismissRejection}>Dismiss</button>
        </span>
      )}
      <LocalRecordingReview labels={{
        title: "Saved dictation",
        notice: "The speaker could not be verified. Audio stays in this browser for up to 24 hours and may be incomplete.",
        download: "Download WAV",
        remove: "Delete recording",
        close: "Close",
        unavailable: "Recording unavailable.",
      }} />
    </>
  );
}
