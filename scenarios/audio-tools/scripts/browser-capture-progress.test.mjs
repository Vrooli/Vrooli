import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { capturePacing, waitForBrowserCapture } from './browser-capture-progress.mjs';

async function replay(targetMs, readCapture) {
  let elapsedMs = 0;
  const result = await vm.runInNewContext(
    `(${waitForBrowserCapture.toString()})('turn-1', ${targetMs}, ${JSON.stringify(capturePacing)})`,
    {
      performance: { now: () => elapsedMs },
      setTimeout: (resume, ms) => { elapsedMs += ms; resume(); },
      __VROOLI_AUDIO_STREAM_DIAGNOSTIC__: {
        get latest() {
          const { capturedMs, state = 'streaming', sessionId = 'turn-1' } = readCapture(elapsedMs);
          return {
            sessionId, state, capturedSamples: Math.floor(capturedMs * 16), streamSampleRateHz: 16_000,
            capturedSequence: 1, sentSequence: 1,
          };
        },
      },
    },
  );
  return { elapsedMs, result };
}

test('lets a 3.5% slow sample clock reach the 30-minute interruption point', async () => {
  const targetMs = 1_800_000;
  const { elapsedMs, result } = await replay(targetMs, elapsed => ({ capturedMs: elapsed * .965 }));
  assert.ok(elapsedMs > targetMs + 15_000, 'would have exceeded the old fixed wall deadline');
  assert.ok(result.captureMs >= targetMs);
});

test('reports the last capture cursor when a matching turn stalls', async () => {
  const { elapsedMs, result } = await replay(1_800_000, elapsed => ({ capturedMs: Math.min(1_000, elapsed) }));
  assert.equal(elapsedMs, 16_000);
  assert.equal(result.failure, 'capture stopped advancing');
  assert.equal(result.progress.capturedSamples, 16_000);
});

test('retains a hard wall limit and rejects a terminal turn before its target', async () => {
  const slow = await replay(100_000, elapsed => ({ capturedMs: elapsed * .1 }));
  assert.equal(slow.elapsedMs, 125_000);
  assert.equal(slow.result.failure, 'capture exceeded its wall-clock budget');

  const ended = await replay(1_800_000, elapsed => ({
    capturedMs: elapsed, state: elapsed >= 500 ? 'failed' : 'streaming',
  }));
  assert.equal(ended.elapsedMs, 500);
  assert.equal(ended.result.failure, 'turn ended before the capture target');
  assert.equal(ended.result.progress.state, 'failed');
});
