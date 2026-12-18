import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { capturePacing, observeBrowserTranscript, waitForBrowserCapture } from './browser-capture-progress.mjs';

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

function replayTranscript() {
  let now = 0;
  let text = "";
  let nextFrame;
  const diagnostic = { latest: { sessionId: "previous" } };
  const observer = vm.runInNewContext(
    `(${observeBrowserTranscript.toString()})("previous", ["the", "quick"], readText,
        text => text.toLowerCase().match(/[a-z]+/g)?.join(" ") ?? "")`,
    {
      readText: () => text,
      __VROOLI_AUDIO_STREAM_DIAGNOSTIC__: diagnostic,
      performance: { now: () => now },
      requestAnimationFrame: (fn) => { nextFrame = fn; return 1; },
      cancelAnimationFrame: () => { nextFrame = null; },
    },
  );
  return {
    frame(time, value, sessionId = "active") {
      now = time;
      text = value;
      diagnostic.latest.sessionId = sessionId;
      nextFrame();
    },
    stop: () => observer.markStop(),
    finish: () => ({ ...observer.finish() }),
  };
}

test('separates early guesses, first correct words, and the prefix that survives', () => {
  const replay = replayTranscript();
  replay.frame(10, "the quick", "previous");
  replay.frame(100, "a different guess");
  replay.frame(200, "the quick");
  replay.frame(250, "The quick.");
  replay.frame(300, "the quiet");
  replay.frame(400, "the quick brown");
  replay.stop();
  replay.frame(500, "the quick brown fox");
  const result = replay.finish();
  assert.deepEqual(result, {
    sessionId: "active", observedRevisions: 5, lexicalRewrites: 3, prefixRegressions: 1,
    firstUsefulPrefixAtMs: 200, stablePrefixAtMs: 400,
  });
});

test('word loss during drain invalidates stability even if the final restores the prefix', () => {
  const replay = replayTranscript();
  replay.frame(100, "the quick");
  replay.stop();
  replay.frame(200, "");
  replay.frame(300, "the quick brown fox", "different-session");
  replay.frame(400, "the quick brown fox");
  const result = replay.finish();
  assert.equal(result.firstUsefulPrefixAtMs, 100);
  assert.equal(result.stablePrefixAtMs, null);
  assert.equal(result.prefixRegressions, 1);
});

test('a final alone cannot qualify as useful or stable live text', () => {
  const replay = replayTranscript();
  replay.frame(100, "the");
  replay.stop();
  // Browser timestamp precision may put Stop and final in the same tick.
  replay.frame(100, "the quick brown fox");
  const result = replay.finish();
  assert.equal(result.firstUsefulPrefixAtMs, null);
  assert.equal(result.stablePrefixAtMs, null);
});
