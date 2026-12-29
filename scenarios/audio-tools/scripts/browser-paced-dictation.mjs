#!/usr/bin/env node

// Browser-paced dictation qualification using Chrome's WAV-backed fake
// microphone and the product's metadata-only stream diagnostic global.
// No npm dependencies are required (Node 21+ provides WebSocket).
// Example: node scripts/browser-paced-dictation.mjs --attempts 30 --url http://127.0.0.1:23345/dictation-studio
// Recovery probes require an observed reconnect/replay transition and a
// complete, accounted final result. `--offline-after-partial-ms` closes the
// active product WebSocket while CDP network emulation is offline. Set
// `--offline-attempt all` to inject the interruption on every cohort turn.
// Use `--require-journal-cleanup` to verify that the captured turn was
// persisted and that its IndexedDB key is removed after successful delivery.

import { exercisePan, previousCaptureSession, scorePan } from './browser-pan-delivery.mjs';
import { createHash } from 'node:crypto';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import { capturePacing, observeBrowserTranscript, waitForBrowserCapture } from './browser-capture-progress.mjs';

const args = new Map();
for (let i = 2; i < process.argv.length; i += 1) {
  const key = process.argv[i];
  if (!key.startsWith('--')) throw new Error(`unexpected argument: ${key}`);
  const next = process.argv[i + 1];
  if (next === undefined || next.startsWith('--')) args.set(key.slice(2), true);
  else args.set(key.slice(2), process.argv[++i]);
}
const get = (key, fallback) => args.get(key) ?? fallback;
if (typeof WebSocket !== 'function') throw new Error('Node 21 or newer is required for the built-in WebSocket client');
const attempts = Number(get('attempts', '30'));
if (!Number.isInteger(attempts) || attempts < 1 || attempts > 1000) throw new Error('--attempts must be 1..1000');
const offlineDurationMs = Number(get('offline-after-partial-ms', '0'));
if (!Number.isFinite(offlineDurationMs) || offlineDurationMs < 0 || offlineDurationMs > 30000) {
  throw new Error('--offline-after-partial-ms must be 0..30000');
}
const offlineAttemptArg = String(get('offline-attempt', '1'));
const offlineAttempt = offlineAttemptArg === 'all' ? 'all' : Number(offlineAttemptArg);
if (offlineAttempt !== 'all' && (!Number.isInteger(offlineAttempt) || offlineAttempt < 0 || offlineAttempt > attempts)) {
  throw new Error('--offline-attempt must be all or 0..attempts (0 disables offline injection)');
}
const injectOfflineOnAttempt = (index) => offlineAttempt === 'all' || offlineAttempt === index;
const interruptAfterPartial = args.has('interrupt-after-partial');
const requireJournalCleanup = args.has('require-journal-cleanup');
const captureAtLeastMs = Number(get('capture-at-least-ms', '0'));
const interruptAtCaptureMs = Number(get('interrupt-at-capture-ms', '0'));
if (![captureAtLeastMs, interruptAtCaptureMs].every((value) => Number.isSafeInteger(value) && value >= 0)) {
  throw new Error('capture timing must be a nonnegative integer in milliseconds');
}
if (interruptAtCaptureMs > 0 && (interruptAtCaptureMs >= captureAtLeastMs || (!offlineDurationMs && !interruptAfterPartial))) {
  throw new Error('interrupt timing must precede the requested capture length and have an interruption configured');
}
const consumer = get('consumer', 'audio-tools');
const pan = consumer === 'pan';
const delivery = get('delivery', '');
const surfaces = {
  pan: { name: 'Pan Notes', button: '[data-testid="dictate-record"]' },
  'audio-tools': {
    name: 'Audio Tools Dictation Studio',
    button: '[data-testid="dictation-record-start"]',
    interim: '[data-testid="dictation-interim-transcript"]',
    final: '[data-testid="dictation-final-transcript"]',
    error: '[data-testid="dictation-record-error"]',
  },
  'web-console': {
    name: 'Web Console composer',
    button: '[role="dialog"] [data-testid="voice-mic-btn"]',
    interim: '[data-testid="composer-interim-overlay"]',
    final: '[data-testid="composer-input"]',
  },
};
if (!Object.hasOwn(surfaces, consumer)) throw new Error('--consumer must be pan, audio-tools or web-console');
const surface = surfaces[consumer];
if (consumer === 'web-console' && !args.has('url')) throw new Error('Web Console requires --url');
if (args.has('expected-text') && args.has('expected-text-file')) throw new Error('provide one expected transcript');
const expectedTextFile = get('expected-text-file', '');
if (typeof expectedTextFile !== 'string') throw new Error('--expected-text-file requires a path');
const expectedText = expectedTextFile ? await readFile(expectedTextFile, 'utf8') : get('expected-text', '');
if (typeof expectedText !== 'string') throw new Error('--expected-text requires a value');
const originalFile = get('original-text-file');
if (pan && delivery === 'edit' ? typeof originalFile !== 'string' || !originalFile : originalFile !== undefined) {
  throw new Error('Supply --original-text-file only for Pan edit delivery. Both references are required.');
}
const original = originalFile && await readFile(originalFile, 'utf8');
if (originalFile && (!original.trim() || original === expectedText)) {
  throw new Error('The original and edited references must contain different text');
}
const transcriptWords = (text) => text.toLocaleLowerCase().match(/[\p{L}\p{N}]+/gu)?.join(' ') ?? '';
const expectedWords = transcriptWords(expectedText);
const referencePrefix = expectedWords.split(' ').filter(Boolean).slice(0, 2);
const measureLexicalProgress = !pan && referencePrefix.length === 2;
const readFinal = (sessionId) => evaluate(`(() => {
  const element = document.querySelector(${JSON.stringify(surface.final)});
  return element?.value ?? element?.textContent ?? '';
})()`, sessionId);
const clickRecord = (sessionId) => evaluate(`document.querySelector(${JSON.stringify(surface.button)}).click()`, sessionId);
const baseUrl = get('url', process.env.AUDIO_TOOLS_UI_URL ?? (pan ? 'http://127.0.0.1:23345/' : 'http://127.0.0.1:23345/dictation-studio'));
const fixture = path.resolve(get('fixture', fileURLToPath(new URL('../bas/fixtures/dictation-reference.wav', import.meta.url))));
const expectedProvider = get('provider', pan ? 'whisper-stt' : 'sherpa-stt');
const expectedCause = get('expect-speaker-cause');
const speakerCauses = ['insufficient_speech', 'speaker_mismatch', 'verification_unavailable', 'separation_unavailable'];
if (expectedCause !== undefined && (!pan || !['review', 'rejected'].includes(delivery)
    || !speakerCauses.includes(expectedCause) || (delivery === 'rejected' && expectedCause === 'separation_unavailable'))) {
  throw Error('Invalid --expect-speaker-cause for this Pan delivery mode');
}
if (pan) {
  if (!['direct','review','edit','rejected','empty'].includes(delivery) || (['rejected','empty'].includes(delivery) ? expectedText : !expectedText.trim())) {
    throw Error('Pan requires --delivery direct, review or edit with exact expected text, or rejected or empty without text');
  }
  if (!captureAtLeastMs || interruptAfterPartial || offlineDurationMs || requireJournalCleanup) {
    throw Error('Pan requires --capture-at-least-ms and a delivery-only run');
  }
  if (!['localhost','127.0.0.1','[::1]'].includes(new URL(baseUrl).hostname)) throw Error('Pan delivery requires a loopback test target');
} else if (args.has('delivery')) throw Error('--delivery requires --consumer pan');
const chrome = get('chrome', process.env.CHROME_BIN ?? '/usr/bin/google-chrome');
const scenarioRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const output = path.resolve(get('output', path.join(scenarioRoot, 'coverage', `browser-paced-${new Date().toISOString().replaceAll(':', '').replaceAll('.', '')}.json`)));
const fixtureBytes = await readFile(fixture);
const fixtureSha256 = createHash('sha256').update(fixtureBytes).digest('hex');
const profile = await mkdtemp(path.join(os.tmpdir(), 'audio-tools-paced-chrome-'));
// Linux limits Unix socket paths to 107 bytes. Keep the profile in the
// requested workspace even if Chrome needs a shorter directory for its socket.
const socketPath = path.join(os.tmpdir(), '.org.chromium.Chromium.XXXXXX', 'SingletonSocket');
const chromeEnv = process.platform === 'linux' && Buffer.byteLength(socketPath) > 107
  ? { ...process.env, TMPDIR: '/tmp' } : process.env;
let browser;
let socket;
let nextId = 0;
const pending = new Map();
const pageErrors = [];
let chromeStderr = '';

function cdp(method, params = {}, sessionId) {
  const id = ++nextId;
  const message = { id, method, params };
  if (sessionId) message.sessionId = sessionId;
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    socket.send(JSON.stringify(message));
  });
}

function evaluate(expression, sessionId, timeout = 30000) {
  return cdp('Runtime.evaluate', {
    expression,
    awaitPromise: true,
    returnByValue: true,
    userGesture: true,
    timeout,
  }, sessionId).then((result) => {
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.text ?? 'page evaluation failed');
    return result.result?.value;
  });
}

async function inspectJournalInBrowser(turn, waitForRemoval) {
  const databaseName = 'vrooli-audio-turn-journal';
  if (!(await indexedDB.databases()).some(({name}) => name === databaseName)) return null;
  const key = turn.sessionId + ':' + turn.generation;
  const counts = () => new Promise((resolve, reject) => {
    const request = indexedDB.open(databaseName);
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      const stores = ['turns', 'turnMeta', 'turnRecords'];
      if (!stores.every(name => db.objectStoreNames.contains(name))) {
        db.close();
        reject(new Error('voice journal schema is incomplete'));
        return;
      }
      const transaction = db.transaction(stores, 'readonly');
      const snapshots = transaction.objectStore('turns').count(key);
      const metadata = transaction.objectStore('turnMeta').count(key);
      const records = transaction.objectStore('turnRecords').index('byKey').count(key);
      transaction.oncomplete = () => {
        db.close();
        resolve({snapshots: snapshots.result, metadata: metadata.result, records: records.result});
      };
      transaction.onabort = () => { db.close(); reject(transaction.error); };
    };
  });
  const deadline = performance.now() + 2_000;
  let observed;
  do {
    observed = await counts();
    if (!waitForRemoval || Object.values(observed).every(count => count === 0)) return observed;
    await new Promise(resolve => setTimeout(resolve, 50));
  } while (performance.now() < deadline);
  return observed;
}

async function journalRows(sessionId, turn, waitForRemoval = false) {
  const key = {sessionId: turn.sessionId, generation: turn.generation};
  return evaluate(`(${inspectJournalInBrowser.toString()})(${JSON.stringify(key)}, ${waitForRemoval})`, sessionId, 4_000);
}

async function waitForChrome() {
  const deadline = Date.now() + 15000;
  while (Date.now() < deadline) {
    if (browser.exitCode !== null || browser.signalCode !== null) {
      const reason = browser.signalCode ?? `code ${browser.exitCode}`;
      throw new Error(`isolated Chrome exited with ${reason}${chromeStderr ? `: ${chromeStderr.trim()}` : ''}`);
    }
    try {
      const [portLine] = (await readFile(path.join(profile, 'DevToolsActivePort'), 'utf8')).split('\n');
      const port = Number(portLine);
      if (Number.isInteger(port) && port > 0 && port <= 65535) {
        return await (await fetch(`http://127.0.0.1:${port}/json/version`)).json();
      }
    }
    catch { await delay(100); }
  }
  throw new Error(`isolated Chrome did not open its debugging endpoint within 15 seconds${chromeStderr ? `: ${chromeStderr.trim()}` : ''}`);
}

async function waitForCapture(sessionId, turnId, targetMs) {
  const inputs = [turnId, targetMs, capturePacing].map(value => JSON.stringify(value)).join(', ');
  const timeout = Math.ceil(targetMs * capturePacing.wallToCaptureRatio) + capturePacing.stallMs + 5_000;
  const outcome = await evaluate(`(${waitForBrowserCapture.toString()})(${inputs})`, sessionId, timeout);
  if (outcome.failure) {
    throw Object.assign(new Error(outcome.failure), { captureFailure: outcome });
  }
  return outcome.captureMs;
}

async function runTurn(sessionId, index) {
  if (pan) {
    const startedAt = new Date().toISOString();
    const config = {mode: delivery, expected: expectedText, original, captureMs: captureAtLeastMs, speakerCauses, expectedCause};
    try {
      const row = await evaluate(`(${exercisePan.toString()})(${JSON.stringify(config)}, ${previousCaptureSession.toString()})`, sessionId, captureAtLeastMs + 85000);
      return {attempt: index, startedAt, finishedAt: new Date().toISOString(), ...row, ...scorePan(row, delivery, expectedProvider, expectedCause)};
    } catch (error) {
      // Retain lifecycle evidence even when the page timed out before a turn.
      // Never include a transcript, DOM text, device name or user identifier.
      error.captureFailure = await evaluate(`(() => {
        const record = document.querySelector('[data-testid="dictate-record"]');
        const d = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
        return {enabled: Boolean(record && !record.disabled), pressed: record?.getAttribute('aria-pressed'),
          state: d?.state, errorCodes: d?.errorCodes, statusCodes: d?.statusCodes,
          capturedSamples: d?.capturedSamples, processedEndSample: d?.processedEndSample,
          alert: Boolean(document.querySelector('[role=alert]')), focused: document.hasFocus()};
      })()`, sessionId).catch(() => ({pageUnavailable: true}));
      throw error;
    }
  }
  const isOfflineAttempt = injectOfflineOnAttempt(index);
  const turnOfflineDurationMs = isOfflineAttempt ? offlineDurationMs : 0;
  const startedAt = new Date().toISOString();
  const started = await evaluate('performance.now()', sessionId);
  const previousSession = await evaluate(`(${previousCaptureSession.toString()})(globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest)`, sessionId);
  const priorText = consumer === 'web-console' ? await readFinal(sessionId) : '';
  if (measureLexicalProgress) {
    await evaluate(`(() => {
      globalThis.__AUDIO_TOOLS_TEST_TRANSCRIPT_OBSERVER__?.finish();
      const readText = () => {
        const interim = document.querySelector(${JSON.stringify(surface.interim)});
        const final = document.querySelector(${JSON.stringify(surface.final)});
        if (${JSON.stringify(consumer)} === 'audio-tools') {
          return (final?.textContent ?? '') + ' ' + (interim?.textContent ?? '');
        }
        const combined = interim?.textContent ?? final?.value ?? '';
        const prior = ${JSON.stringify(priorText)};
        return combined.startsWith(prior) ? combined.slice(prior.length) : '';
      };
      globalThis.__AUDIO_TOOLS_TEST_TRANSCRIPT_OBSERVER__ = (${observeBrowserTranscript.toString()})(
        ${JSON.stringify(previousSession)}, ${JSON.stringify(referencePrefix)}, readText, ${transcriptWords.toString()});
    })()`, sessionId);
  }
  await clickRecord(sessionId);
  const observed = await evaluate(`(async (previousSession) => {
    const deadline = performance.now() + 15000;
    let firstVisibleAtMs = null;
    let visible = false;
    while (performance.now() < deadline) {
      const diag = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
      if (!diag || diag.sessionId === previousSession) { await new Promise(resolve => setTimeout(resolve, 20)); continue; }
      const preview = document.querySelector(${JSON.stringify(surface.interim)})?.textContent ?? '';
      const existing = ${JSON.stringify(priorText)};
      const text = (existing && preview.startsWith(existing) ? preview.slice(existing.length) : preview).trim();
      if (text) { visible = true; firstVisibleAtMs ??= performance.now(); }
      if (diag?.firstPartialAtMs != null && visible && diag.visibleRevisionCount >= 2) {
        return {
          firstVisibleAtMs, firstSignalAtMs: diag.firstSignalAtMs ?? null,
          visibleRevisionCount: diag.visibleRevisionCount, sessionId: diag.sessionId, generation: diag.generation,
          providerId: diag.providerId, modelId: diag.modelId, providerTier: diag.providerTier,
        };
      }
      const errorSelector = ${JSON.stringify(surface.error ?? '')};
      const error = errorSelector && document.querySelector(errorSelector)?.textContent;
      if (error) throw new Error('recorder error: ' + error);
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    throw new Error('timed out before first visible partial and second rendered revision');
  })(${JSON.stringify(previousSession)})`, sessionId, 20000);
  const closeProductSocket = async () => evaluate(`(() => {
      const socket = globalThis.__AUDIO_TOOLS_TEST_WEBSOCKET__;
      if (!socket || socket.readyState !== WebSocket.OPEN) return false;
      socket.close(4001, 'audio-tools deterministic recovery probe');
      return true;
    })()`, sessionId);
  const interruptedAtCaptureMs = interruptAtCaptureMs > 0 && (turnOfflineDurationMs > 0 || interruptAfterPartial)
    ? await waitForCapture(sessionId, observed.sessionId, interruptAtCaptureMs)
    : null;
  let socketClosed = false;
  if (turnOfflineDurationMs > 0) {
    await cdp('Network.enable', {}, sessionId);
    await cdp('Network.emulateNetworkConditions', {
      offline: true, latency: 0, downloadThroughput: 0, uploadThroughput: 0,
    }, sessionId);
    try {
      // CDP offline emulation does not close an established WebSocket. Close
      // the product socket while offline so reconnect must span the outage.
      socketClosed = await closeProductSocket();
      if (!socketClosed) throw new Error('could not close the active product WebSocket while offline');
      await delay(turnOfflineDurationMs);
    } finally {
      await cdp('Network.emulateNetworkConditions', {
        offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1,
      }, sessionId);
    }
  } else if (interruptAfterPartial) {
    socketClosed = await closeProductSocket();
    if (!socketClosed) throw new Error('could not close the active product WebSocket after the first visible partial');
  }
  // The short canary stops after two revisions and a fixed tail. Longer turns
  // use the actual captured sample clock.
  if (captureAtLeastMs > 0) {
    await waitForCapture(sessionId, observed.sessionId, captureAtLeastMs);
  } else {
    await delay(1200);
  }
  const journalBefore = requireJournalCleanup ? await journalRows(sessionId, observed) : null;
  await evaluate(`(() => {
    globalThis.__AUDIO_TOOLS_TEST_TRANSCRIPT_OBSERVER__?.markStop();
    document.querySelector(${JSON.stringify(surface.button)}).click();
  })()`, sessionId);
  const terminal = await evaluate(`(async (sessionId) => {
    const deadline = performance.now() + 15000;
    while (performance.now() < deadline) {
      const diag = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
      if (diag?.sessionId === sessionId && ['completed', 'failed', 'cancelled'].includes(diag.state)) return diag;
      await new Promise(resolve => setTimeout(resolve, 25));
    }
    throw new Error('timed out awaiting terminal stream diagnostic');
  })(${JSON.stringify(observed.sessionId)})`, sessionId, 20000);
  const finalText = await readFinal(sessionId);
  const progress = measureLexicalProgress ? await evaluate(`(() => {
    const observation = globalThis.__AUDIO_TOOLS_TEST_TRANSCRIPT_OBSERVER__?.finish() ?? null;
    delete globalThis.__AUDIO_TOOLS_TEST_TRANSCRIPT_OBSERVER__;
    return observation;
  })()`, sessionId) : null;
  const added = finalText.startsWith(priorText) ? finalText.slice(priorText.length).trim() : '';
  const visibleFinal = added.length > 0;
  const finalWords = transcriptWords(added);
  const textMatches = !expectedText || finalWords === expectedWords;
  const complete = terminal.state === 'completed' && terminal.terminalReason === 'final';
  const signalLatency = (at) => Number.isFinite(at) && Number.isFinite(terminal.firstSignalAtMs) && at >= terminal.firstSignalAtMs
    ? at - terminal.firstSignalAtMs : null;
  const finalTokens = finalWords.split(' ');
  const terminalPrefix = complete && referencePrefix.every((word, index) => finalTokens[index] === word);
  const lexicalProgress = progress?.sessionId === observed.sessionId ? {
    observedRevisions: progress.observedRevisions,
    lexicalRewrites: progress.lexicalRewrites,
    prefixRegressions: progress.prefixRegressions,
    signalToFirstUsefulPrefixMs: signalLatency(progress.firstUsefulPrefixAtMs),
    signalToStablePrefixMs: terminalPrefix ? signalLatency(progress.stablePrefixAtMs) : null,
  } : null;
  const journalAfter = requireJournalCleanup && complete ? await journalRows(sessionId, terminal, true) : null;
  const journalCleaned = requireJournalCleanup ? terminal.durability === 'persistent'
    && (journalBefore?.records > 0 || journalBefore?.snapshots > 0)
    && journalAfter !== null && Object.values(journalAfter).every(count => count === 0) : null;
  const accounted = terminal.capturedSamples === terminal.processedEndSample
    && terminal.capturedSequence === terminal.sentSequence
    && terminal.sentSequence === terminal.processedSequence
    && terminal.doneSent;
  const visibleGapsComplete = Array.isArray(terminal.visibleUpdateGapsMs)
    && terminal.visibleUpdateGapsMs.length === terminal.visibleRevisionCount - 1
    && terminal.visibleUpdateGapsMs.every((gap) => Number.isFinite(gap) && gap >= 0);
  const interruptionInjected = socketClosed;
  const injectedInterruptionObserved = !interruptionInjected || (terminal.statusCodes ?? []).includes('replaying');
  const routePreserved = Boolean(observed.providerId && observed.modelId && observed.providerTier)
    && observed.providerId === terminal.providerId
    && observed.modelId === terminal.modelId
    && observed.providerTier === terminal.providerTier;
  const transportPassed = complete && accounted && routePreserved && observed.visibleRevisionCount >= 2
    && visibleGapsComplete && visibleFinal && !terminal.errorCodes?.length && injectedInterruptionObserved
    && (expectedProvider === 'any' || terminal.providerId === expectedProvider);
  return {
    attempt: index,
    startedAt,
    finishedAt: new Date().toISOString(),
    sessionId: terminal.sessionId,
    state: terminal.state,
    terminalReason: terminal.terminalReason ?? null,
    providerId: terminal.providerId ?? null,
    providerTier: terminal.providerTier ?? null,
    modelId: terminal.modelId ?? null,
    signalToFirstVisiblePartialMs: observed.firstSignalAtMs != null ? observed.firstVisibleAtMs - observed.firstSignalAtMs : null,
    signalToPartialDiagnosticMs: terminal.firstPartialLatencyMs ?? null,
    firstPartialAvailableAudioMs: terminal.firstPartialAvailableAudioMs ?? null,
    firstPartialExcessLatencyMs: terminal.firstPartialExcessLatencyMs ?? null,
    startToCaptureReadyMs: terminal.startToCaptureReadyMs ?? null,
    stopToFinalTailMs: terminal.stopToFinalTailMs ?? null,
    capturedSequence: terminal.capturedSequence,
    sentSequence: terminal.sentSequence,
    processedSequence: terminal.processedSequence,
    capturedSamples: terminal.capturedSamples,
    committedSamples: terminal.committedSamples,
    processedEndSample: terminal.processedEndSample,
    retainedBytes: terminal.retainedBytes,
    durability: terminal.durability,
    visibleRevisionCount: terminal.visibleRevisionCount,
    visibleUpdateGapsMs: terminal.visibleUpdateGapsMs,
    visibleGapsComplete,
    injectedOfflineDurationMs: turnOfflineDurationMs,
    interruptedAtCaptureMs,
    injectedOfflineAttempt: isOfflineAttempt && turnOfflineDurationMs > 0,
    injectedWebSocketClose: socketClosed,
    injectedInterruptionObserved,
    visiblePartialObserved: true,
    visibleFinalObserved: visibleFinal,
    expectedTextMatches: expectedText ? textMatches : null,
    lexicalProgress,
    lexicalEvidence: expectedText ? {
      referenceWords: expectedWords ? expectedWords.split(' ').length : 0,
      finalWords: finalWords ? finalWords.split(' ').length : 0,
      normalizedReferenceSha256: createHash('sha256').update(expectedWords).digest('hex'),
      normalizedFinalSha256: createHash('sha256').update(finalWords).digest('hex'),
    } : null,
    routePreserved,
    doneSent: terminal.doneSent,
    statusCodes: terminal.statusCodes,
    errorCodes: terminal.errorCodes,
    clickToFirstVisiblePartialMs: observed.firstVisibleAtMs - started,
    startedAtMs: started,
    transportPassed,
    journalCleanup: requireJournalCleanup ? {before: journalBefore, after: journalAfter, passed: journalCleaned} : null,
    passed: transportPassed && textMatches && journalCleaned !== false,
    failure: !complete
      ? `terminal ${terminal.state} (${terminal.terminalReason ?? 'no terminal reason'})`
      : !textMatches
        ? 'the final text differed from the fixture transcript'
      : !accounted
        ? 'the server did not confirm the full capture sample and sequence'
      : !routePreserved
        ? 'could not confirm the same provider, tier and model from first partial to completion'
      : expectedProvider !== 'any' && terminal.providerId !== expectedProvider
      ? `expected provider ${expectedProvider}, received ${terminal.providerId ?? 'unknown'}`
      : !injectedInterruptionObserved
        ? 'the injected interruption did not produce a replay transition'
      : journalCleaned === false
        ? 'could not verify a persisted journal was removed after the final transcript'
        : undefined,
  };
}

function percentile(values, p) {
  if (!values.length) return null;
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.ceil(p * sorted.length) - 1];
}

function summary(values) {
  const finite = values.filter(Number.isFinite);
  return finite.length ? {
    n: finite.length,
    p50: percentile(finite, .5),
    p95_nearest_rank: percentile(finite, .95),
    max: Math.max(...finite),
    min: Math.min(...finite),
  } : { n: 0, p50: null, p95_nearest_rank: null, max: null, min: null };
}

try {
  browser = spawn(chrome, [
    '--headless=new', '--no-sandbox', '--disable-dev-shm-usage', '--no-first-run',
    '--disable-background-networking', '--use-fake-device-for-media-stream',
    '--use-fake-ui-for-media-stream', `--use-file-for-fake-audio-capture=${fixture}${pan ? "%noloop" : ""}`,
    `--user-data-dir=${profile}`, '--remote-debugging-port=0', 'about:blank',
  ], { stdio: ['ignore', 'ignore', 'pipe'], env: chromeEnv });
  await once(browser, 'spawn');
  browser.stderr.setEncoding('utf8');
  browser.stderr.on('data', (chunk) => {
    chromeStderr = `${chromeStderr}${chunk}`.slice(-4000);
  });
  const version = await waitForChrome();
  socket = new WebSocket(version.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    socket.addEventListener('open', resolve, { once: true });
    socket.addEventListener('error', reject, { once: true });
  });
  socket.addEventListener('message', (event) => {
    const message = JSON.parse(event.data);
    if (message.method === 'Runtime.exceptionThrown') pageErrors.push(message.params.exceptionDetails?.text ?? 'uncaught page exception');
    if (message.id && pending.has(message.id)) {
      const p = pending.get(message.id); pending.delete(message.id);
      message.error ? p.reject(new Error(message.error.message)) : p.resolve(message.result);
    }
  });
  const { targetId } = await cdp('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await cdp('Target.attachToTarget', { targetId, flatten: true });
  await cdp('Runtime.enable', {}, sessionId);
  await cdp('Page.enable', {}, sessionId);
  if (consumer === 'web-console') await cdp('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false }, sessionId);
  await cdp('Page.addScriptToEvaluateOnNewDocument', { source: `(() => {
    if (${JSON.stringify(consumer)} === 'web-console') {
      localStorage.setItem('wc-workspace', JSON.stringify({
        version: 24, state: { agentVoiceMode: 'dictation', agentVoiceConfigured: true },
      }));
    }
    const NativeWebSocket = window.WebSocket;
    window.WebSocket = new Proxy(NativeWebSocket, {
      construct(target, args) {
        const socket = Reflect.construct(target, args, target);
        if (String(args[0]).includes('/transcribe-stream-v2')) {
          globalThis.__AUDIO_TOOLS_TEST_WEBSOCKET__ = socket;
        }
        return socket;
      },
    });
  })();` }, sessionId);
  await cdp('Page.navigate', { url: baseUrl }, sessionId);
  await evaluate(`(async () => {
    const end = performance.now() + 30000;
    let openedPan = false;
    while (performance.now() < end) {
      if (${pan} && !openedPan) {
        const card = document.querySelector('[data-testid="job-card-dictate"]');
        if (card) { openedPan = true; card.click(); }
      }
      const mic = document.querySelector(${JSON.stringify(surface.button)});
      if (mic && mic.getAttribute('data-state') !== 'unavailable') return true;
      if (${JSON.stringify(consumer)} === 'web-console' && !mic && document.querySelector('[data-rcl-voice-input]')) {
        window.dispatchEvent(new KeyboardEvent('keydown', {key: 'K', ctrlKey: true, shiftKey: true}));
      }
      await new Promise(resolve => setTimeout(resolve, 50));
    }
    throw new Error('Recorder did not render for ' + ${JSON.stringify(surface.name)} + ' at ' + location.href);
  })()`, sessionId, 35000);
  const startedAt = new Date().toISOString();
  let apiHealth = null;
  try {
    const response = await fetch(new URL('/health', baseUrl));
    if (response.ok) apiHealth = await response.json();
  } catch { /* build identity is useful context, not a run prerequisite */ }
  const runs = [];
  for (let i = 1; i <= attempts; i += 1) {
    try { runs.push(await runTurn(sessionId, i)); }
    catch (error) {
      runs.push({
        attempt: i, passed: false, state: 'failed', finishedAt: new Date().toISOString(),
        failure: String(error), captureFailure: error.captureFailure,
      });
    }
    if (i < attempts) await delay(250);
  }
  const successes = runs.filter((run) => run.passed);
  const transportRuns = runs.filter((run) => run.transportPassed);
  const allAccounted = runs.filter((run) => run.capturedSamples > 0 && run.capturedSamples === run.processedEndSample).length;
  const allProcessed = runs.filter((run) => run.capturedSequence >= 0 && run.capturedSequence === run.sentSequence && run.sentSequence === run.processedSequence).length;
  const doneSent = runs.filter((run) => run.doneSent).length;
  const revisionsCovered = runs.filter((run) => run.visibleRevisionCount >= 2).length;
  const gapsCovered = runs.filter((run) => run.visibleGapsComplete).length;
  const firstPartials = runs.filter((run) => run.visiblePartialObserved).length;
  const finalPartials = runs.filter((run) => run.visibleFinalObserved).length;
  const updateGaps = transportRuns.flatMap((run) => run.visibleUpdateGapsMs ?? []);
  const finishedAt = new Date().toISOString();
  const fixtureEvidence = path.relative(scenarioRoot, fixture);
  const report = {
    schemaVersion: 1,
    runId: `browser-paced-${startedAt.replaceAll(':', '').replaceAll('.', '')}`,
    observedAt: { startedAt, finishedAt },
    qualification: 'diagnostic_only',
    cohort: {
      consumer: surface.name,
      ...(pan ? {delivery, expectedSpeakerCause: expectedCause, expectedTextSha256: createHash('sha256').update(expectedText).digest('hex')} : {}),
      ...(original ? {originalTextSha256: createHash('sha256').update(original).digest('hex')} : {}),
      profile: 'synthetic browser fake microphone',
      browser: version.Browser,
      host: `${os.platform()}-${os.arch()}`,
      capture: 'Chrome file-backed fake microphone, paced by browser media device',
      minimumCaptureMs: captureAtLeastMs || null,
      capturePacing: pan ? {pollMs: 15, captureDeadlineMs: captureAtLeastMs + 15000} : captureAtLeastMs > 0 ? capturePacing : null,
      requireJournalCleanup,
      interruptionCaptureTargetMs: interruptAtCaptureMs || null,
      injectedInterruption: offlineDurationMs > 0 && offlineAttempt !== 0
        ? `Product WebSocket closed with code 4001 while Chrome was offline for ${offlineDurationMs} ms after the first visible partial on ${offlineAttempt === 'all' ? 'every attempt' : `attempt ${offlineAttempt}`}`
      : interruptAfterPartial ? 'Product WebSocket closed with code 4001 after the first visible partial' : null,
      route: baseUrl,
      providerId: transportRuns[0]?.providerId ?? null,
      fixture: path.basename(fixture),
      fixturePath: fixtureEvidence.startsWith('..') ? fixture : fixtureEvidence,
      fixtureSha256,
    },
    buildIdentity: { api: apiHealth?.build_identity ?? apiHealth?.upstream?.build_identity ?? null },
    attemptCount: attempts,
    journalCleanupPassedCount: requireJournalCleanup ? runs.filter(run => run.journalCleanup?.passed).length : null,
    completedFinalCount: runs.filter((run) => run.state === 'completed' && run.terminalReason === 'final').length,
    passedCount: successes.length,
    failedOrIncompleteCount: attempts - successes.length,
    transportCompleteCount: transportRuns.length,
    lexicalMatchCount: expectedText ? runs.filter((run) => run.expectedTextMatches).length : null,
    lexicalProgress: measureLexicalProgress ? {
      prefixWords: referencePrefix.length,
      attempts,
      observedCount: runs.filter((run) => run.lexicalProgress).length,
      usefulPrefixCount: runs.filter((run) => Number.isFinite(run.lexicalProgress?.signalToFirstUsefulPrefixMs)).length,
      stablePrefixCount: runs.filter((run) => Number.isFinite(run.lexicalProgress?.signalToStablePrefixMs)).length,
      lexicalRewrites: runs.reduce((count, run) => count + (run.lexicalProgress?.lexicalRewrites ?? 0), 0),
      prefixRegressions: runs.reduce((count, run) => count + (run.lexicalProgress?.prefixRegressions ?? 0), 0),
    } : null,
    latencyMs: {
      signalToFirstVisiblePartial: summary(transportRuns.map((run) => run.signalToFirstVisiblePartialMs)),
      signalToPartialDiagnostic: summary(transportRuns.map((run) => run.signalToPartialDiagnosticMs)),
      signalToFirstUsefulPrefix: summary(runs.map((run) => run.lexicalProgress?.signalToFirstUsefulPrefixMs)),
      signalToStablePrefix: summary(runs.map((run) => run.lexicalProgress?.signalToStablePrefixMs)),
      clickToFirstVisiblePartial: summary(transportRuns.map((run) => run.clickToFirstVisiblePartialMs)),
      postOnsetAudioAvailableAtFirstPartial: summary(transportRuns.map((run) => run.firstPartialAvailableAudioMs)),
      excessAfterAvailableAudio: summary(transportRuns.map((run) => run.firstPartialExcessLatencyMs)),
      clickToCaptureReady: summary(transportRuns.map((run) => run.startToCaptureReadyMs)),
      ...(pan ? {
        stopToDirectInsertion: summary(successes.map(run => run.stopToDirectInsertionMs)),
        stopToReview: summary(successes.map(run => run.stopToReviewMs)),
        approvalToInsertion: summary(successes.map(run => run.approvalToInsertionMs)),
      } : {}),
      stopToFinalTail: summary(transportRuns.map((run) => run.stopToFinalTailMs)),
      visibleUpdateGap: summary(updateGaps),
    },
    accounting: {
      attemptsWithCapturedSamplesEqualProcessedEndSample: allAccounted,
      attemptsWithAllSentSequenceProcessed: allProcessed,
      attemptsWithDoneSent: doneSent,
      attemptsWithAtLeastTwoVisibleRevisions: revisionsCovered,
      attemptsWithCompleteVisibleUpdateGaps: gapsCovered,
      attemptsWithFirstVisiblePartial: firstPartials,
      attemptsWithVisibleFinal: finalPartials,
      maxVisibleRevisionCount: Math.max(0, ...runs.map((run) => run.visibleRevisionCount ?? 0)),
      allPageErrors: pageErrors,
    },
    limitations: [
      'Synthetic media browser run; not a physical microphone/device qualification.',
      ...(pan ? ['Exact field delivery in a disposable profile. Review approvals are scripted. Partial progress and provider continuity are unmeasured.'] : []),
      pan && delivery === 'rejected' ? 'Speaker rejection control. No transcript is expected.' : expectedText
        ? 'Expected text is checked on this single fixture, without a general speech-quality verdict.'
        : 'Repeated WAV fixture supports timing and cursor accounting only; no independent speech-quality score was calculated.',
      'One cohort does not establish performance on other hosts, profiles, cold starts, or routes.',
      ...(interruptAfterPartial ? ['The active product WebSocket is closed with code 4001 after the first visible partial. This exercises client reconnect/replay behavior but is not a physical network or browser/device recovery qualification.'] : []),
      ...(offlineDurationMs > 0 ? ['The product WebSocket is explicitly closed while Chrome is offline because CDP offline emulation alone does not interrupt an established WebSocket. Reconnect/replay must be observed after connectivity returns. This is not a physical network or browser/device recovery qualification.'] : []),
    ],
    attempts: runs,
  };
  await writeFile(output, `${JSON.stringify(report, null, 2)}\n`);
  console.log(JSON.stringify({ output, attemptCount: attempts, completedCount: report.completedFinalCount, failureCount: report.failedOrIncompleteCount, ...(pan ? {delivery, stopToReviewMs: report.latencyMs.stopToReview, stopToDirectInsertionMs: report.latencyMs.stopToDirectInsertion}
    : {firstVisiblePartialMs: report.latencyMs.signalToFirstVisiblePartial}) }, null, 2));
  if (successes.length !== attempts || pageErrors.length) process.exitCode = 1;
} finally {
  socket?.close();
  if (browser?.pid && browser.exitCode === null && browser.signalCode === null) {
    const exited = once(browser, 'exit');
    browser.kill('SIGTERM');
    const force = setTimeout(() => browser.kill('SIGKILL'), 3000);
    try { await exited; } finally { clearTimeout(force); }
  }
  await rm(profile, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
}
