// HOST DIFFERENCE: Swarm Manager supplies the batch endpoint.
import { UnaryWhisperProvider } from "@vrooli/audio-capture-browser";
import { transcribeAudioWithRetry } from "../../api/voice";

export class WhisperProvider extends UnaryWhisperProvider {
  constructor() {
    super(transcribeAudioWithRetry);
  }
}
