// HOST DIFFERENCE: Audio Tools supplies the batch endpoint and owns legacy pre-warmed mic acquisition.
import { UnaryWhisperProvider, VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "@vrooli/audio-capture-browser";
import { transcribeAudioWithRetry } from "../../api/voice";

export class WhisperProvider extends UnaryWhisperProvider {
  constructor() {
    super(transcribeAudioWithRetry, {
      acquireLegacyStream: () => navigator.mediaDevices.getUserMedia({ audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS }),
    });
  }
}
