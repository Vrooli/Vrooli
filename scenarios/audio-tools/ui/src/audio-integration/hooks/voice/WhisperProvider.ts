// HOST DIFFERENCE: Audio Tools supplies the batch endpoint and owns legacy pre-warmed mic acquisition.
import { UnaryWhisperProvider } from "@vrooli/audio-capture-browser";
import { transcribeAudioWithRetry } from "../../api/voice";

export class WhisperProvider extends UnaryWhisperProvider {
  constructor() {
    super(transcribeAudioWithRetry, {
      acquireLegacyStream: () => navigator.mediaDevices.getUserMedia({ audio: true }),
    });
  }
}
