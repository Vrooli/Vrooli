export const capturePacing = { wallToCaptureRatio: 1.1, stallMs: 15_000 };

// This function is serialized to Chrome's Runtime.evaluate. Keep its
// dependencies in the browser or pass them as arguments.
export async function waitForBrowserCapture(turnId, targetMs, { wallToCaptureRatio, stallMs }) {
  const started = performance.now();
  let deadline = started + Math.round(targetMs * wallToCaptureRatio) + stallMs;
  let lastProgress = started;
  let progress = null;
  for (;;) {
    const now = performance.now();
    const diag = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
    if (diag?.sessionId === turnId && diag.streamSampleRateHz > 0) {
      const captureMs = diag.capturedSamples * 1000 / diag.streamSampleRateHz;
      if (!progress) {
        deadline = started + Math.round(Math.max(0, targetMs - captureMs) * wallToCaptureRatio) + stallMs;
      }
      if (!progress || diag.capturedSamples > progress.capturedSamples) lastProgress = now;
      progress = {
        captureMs, capturedSamples: diag.capturedSamples, sampleRateHz: diag.streamSampleRateHz,
        capturedSequence: diag.capturedSequence, sentSequence: diag.sentSequence,
        state: diag.state, terminalReason: diag.terminalReason ?? null,
      };
      if (['completed', 'failed', 'cancelled'].includes(diag.state)) {
        return { failure: 'turn ended before the capture target', targetMs, progress };
      }
      if (captureMs >= targetMs) return { captureMs };
    }
    if (now - lastProgress >= stallMs) return { failure: 'capture stopped advancing', targetMs, progress };
    if (now >= deadline) return { failure: 'capture exceeded its wall-clock budget', targetMs, progress };
    await new Promise(resolve => setTimeout(resolve, 50));
  }
}
