import { TARGET_SAMPLE_RATE } from "../pcm";
import { createCanonicalPcmCapture, type PcmCapture } from "../pcmCapture";
import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "./audioConstraints";
import { acquireMicStream, releaseMicLease } from "./micOwnership";
import { getSharedAudioContext } from "./sharedAudioContext";
import type { WakeWordCaptureHandoff } from "./wakeword/passiveListener";

const MAX_PENDING_SAMPLES = 480_000;

type FrameSink = (samples: Float32Array, rate: number) => void;

/** Capture locally while the host confirms how this turn can be admitted. */
export async function prepareColdVoiceCapture(
  signal: AbortSignal,
  onLocalCaptureReady?: (stream: MediaStream, stopInput: () => void) => void,
): Promise<WakeWordCaptureHandoff> {
  let capture: PcmCapture | undefined;
  let sink: FrameSink | undefined;
  let frames: Array<{ samples: Float32Array; rate: number }> = [];
  let pendingSamples = 0;
  let overflowed = false;
  let claimed = false;

  const lease = await acquireMicStream("voice-stream", { audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS }, {
    signal,
    onRelease: () => {
      capture?.stop();
      frames = [];
      sink = undefined;
    },
  });
  const cancel = () => {
    if (!claimed) releaseMicLease(lease, "owner-replaced");
  };
  signal.addEventListener("abort", cancel, { once: true });
  try {
    capture = await createCanonicalPcmCapture(getSharedAudioContext(), lease.stream, (samples, rate) => {
      if (lease.released) return;
      if (sink) {
        sink(samples, rate);
        return;
      }
      pendingSamples += samples.length;
      if (pendingSamples > MAX_PENDING_SAMPLES) {
        overflowed = true;
        frames = [];
      } else {
        frames.push({ samples: samples.slice(), rate });
      }
    }, TARGET_SAMPLE_RATE);
    if (lease.released || signal.aborted) {
      capture.stop();
      throw signal.reason ?? new Error("Microphone access ended before voice readiness.");
    }
    onLocalCaptureReady?.(lease.stream, () => capture?.stop());
  } catch (error) {
    signal.removeEventListener("abort", cancel);
    cancel();
    throw error;
  }

  return {
    cancel() {
      signal.removeEventListener("abort", cancel);
      cancel();
    },
    claim() {
      if (claimed || lease.released || signal.aborted || overflowed) return null;
      claimed = true;
      signal.removeEventListener("abort", cancel);
      return {
        lease,
        captureFactory(_stream, onFrame) {
          if (lease.released || overflowed) {
            throw new Error("The first audio could not be retained while checking voice readiness. Try again.");
          }
          sink = onFrame;
          for (const { samples, rate } of frames) onFrame(samples, rate);
          frames = [];
          return { stop: () => capture?.stop() };
        },
      };
    },
  };
}
