// HOST DIFFERENCE: Web Console owns the unary RPC and cancels discarded turns.
import { UnaryWhisperProvider } from "@vrooli/audio-capture-browser";
import { transcribeAudioWithRetryDetailed } from "../../api/voice";

export class WhisperProvider extends UnaryWhisperProvider {
  constructor() {
    super(transcribeAudioWithRetryDetailed, { settleEmptyCapture: true, discardOnDispose: true });
  }
}
