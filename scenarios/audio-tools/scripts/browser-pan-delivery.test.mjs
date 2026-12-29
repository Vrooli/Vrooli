import assert from 'node:assert/strict';
import test from 'node:test';
import { runInNewContext } from 'node:vm';
import { exercisePan, previousCaptureSession, scorePan } from './browser-pan-delivery.mjs';

test('a pre-connected socket can become the current capture, a previous turn cannot', () => {
  const warm = {sessionId: 'turn', state: 'preparing', startRequestedAtMs: null, capturedSamples: 0};
  assert.equal(previousCaptureSession(), null);
  assert.equal(previousCaptureSession(warm), null);
  assert.equal(previousCaptureSession({...warm, startRequestedAtMs: 0}), 'turn');
  assert.equal(previousCaptureSession({...warm, capturedSamples: 4096}), 'turn');
  for (const state of ['failed', 'cancelled', 'completed']) {
    assert.equal(previousCaptureSession({...warm, state}), 'turn');
  }
});

const reviewed = {
  sameTurn: true, state: 'completed', terminalReason: 'final', providerTier: 'local',
  providerId: 'whisper-stt', modelId: 'whisper-small', doneSent: true, errorCodes: [],
  capturedSamples: 24000, processedEndSample: 24000, capturedSequence: 29, sentSequence: 29, processedSequence: 29,
  outcome: 'review', draftMatches: true, writeCount: 1, beforeApproval: 0, approved: true, undone: true, matched: true,
  stopToReviewMs: 300, approvalToInsertionMs: 4, stopToDirectInsertionMs: null,
};
const score = (patch, mode = 'review') => scorePan({...reviewed, ...patch}, mode, 'whisper-stt');

test('review requires one approved exact write with undo and separate clocks', () => {
  assert.equal(score({}).passed, true);
  for (const patch of [
    {beforeApproval: 1}, {writeCount: 2}, {writeCount: 0}, {approved: false}, {undone: false},
    {draftMatches: false}, {matched: false}, {stopToReviewMs: null}, {approvalToInsertionMs: -1}, {approvalToInsertionMs: NaN},
  ]) assert.equal(score(patch).passed, false);
});

test('a proposed edit needs both preview references, approval, exact restoration and undo', () => {
  const edit = {outcome: 'edit', originalMatches: true, restored: true};
  assert.equal(score(edit, 'edit').passed, true);
  for (const patch of [
    {draftMatches: false}, {originalMatches: false}, {originalMatches: undefined},
    {writeCount: 2}, {beforeApproval: 1}, {approved: false}, {matched: false},
    {restored: false}, {restored: undefined}, {undone: false}, {stopToReviewMs: null},
    {outcome: 'direct'}, {outcome: 'review'},
  ]) assert.equal(score({...edit, ...patch}, 'edit').passed, false);
  assert.equal(score(edit, 'review').passed, false);
});

test('insertion success cannot compensate for incomplete coverage or the wrong route', () => {
  for (const patch of [
    {state: 'failed'}, {terminalReason: 'http_fallback'}, {processedEndSample: 23999}, {processedSequence: 28},
    {sentSequence: 28}, {providerTier: 'cloud'}, {providerId: 'other'}, {modelId: ''}, {doneSent: false},
    {sameTurn: false}, {errorCodes: ['dropped']}, {capturedSamples: 0, processedEndSample: 0},
  ]) assert.equal(score(patch).passed, false);
});

test('direct insertion, rejection and review cannot substitute for one another', () => {
  const direct = {...reviewed, outcome: 'direct', approved: false, beforeApproval: 1,
    stopToDirectInsertionMs: 42, stopToReviewMs: null, approvalToInsertionMs: null};
  const rejected = {...direct, outcome: 'rejected', writeCount: 0, beforeApproval: 0,
    stopToDirectInsertionMs: null, undone: false};
  for (const row of [reviewed, direct, rejected]) {
    for (const mode of ['review','direct','rejected']) assert.equal(score(row, mode).passed, row.outcome === mode);
  }
  assert.equal(score({...rejected, writeCount: 1}, 'rejected').passed, false);
  assert.equal(score({...direct, stopToDirectInsertionMs: null}, 'direct').passed, false);
});

test('a correct pending draft is measurable even when direct delivery fails', () => {
  for (const draftMatches of [true, false]) {
    const draft = {draftMatches, writeCount: 0, approved: false, matched: false, undone: false, approvalToInsertionMs: null};
    const result = score(draft, 'direct');
    assert.equal(result.expectedTextMatches, draftMatches);
    assert.equal(result.passed, false);
    assert.equal(score(draft).passed, false);
  }
  assert.equal(score({outcome: 'rejected', writeCount: 0, approved: false}, 'rejected').expectedTextMatches, null);
});

test('empty controls require a confirmed empty outcome without any write, recovery error or review', () => {
  const empty = {
    outcome: 'empty', emptyNotice: true, alert: false, approved: false, writeCount: 0,
    stopToReviewMs: null, providerId: '', modelId: '', providerTier: '', noSpeechDetected: true,
  };
  assert.equal(score(empty, 'empty').passed, true);
  for (const patch of [
    {emptyNotice: false}, {alert: true}, {stopToReviewMs: 0}, {noSpeechDetected: false},
    {writeCount: 1}, {outcome: 'rejected'}, {processedEndSample: 0}, {state: 'failed'},
    {errorCodes: ['retained_route_unavailable']}, {matched: false}, {approved: true},
  ]) assert.equal(score({...empty, ...patch}, 'empty').passed, false);
  assert.equal(score({...empty, providerId: 'whisper-stt', modelId: 'whisper-small',
    providerTier: 'local', noSpeechDetected: false}, 'empty').passed, true);
});

test('unexpected reviews and mismatched edits are discarded without approval between turns', async () => {
  let pressed = false, draft = null, turn = 0, discarded = 0;
  const diagnostic = {};
  const elements = {
    'dictate-notes': {get value() { return ''; }},
    'dictate-record': {
      getAttribute: () => String(pressed),
      click() {
        pressed = !pressed;
        if (pressed) {
          diagnostic.latest = {...reviewed, sessionId: String(++turn), streamSampleRateHz: 16000, state: 'capturing'};
        } else {
          diagnostic.latest.state = 'completed';
          if (turn <= 2) draft = {value: 'unverified'};
          else elements['dictate-proposal'] = {
            querySelector: tag => ({textContent: tag === 'del' ? 'original' : 'edited'}),
          };
        }
      },
    },
    'dictate-pending': {querySelector: () => draft},
  };
  const document = {
    querySelector: selector => elements[selector.split('"')[1]],
    querySelectorAll: selector => selector === 'button' ? [
      {textContent: 'Insert at selection', click: () => assert.fail('approved unexpected review')},
      {textContent: 'Apply edit', click: () => assert.fail('approved mismatched edit')},
      {textContent: 'Cancel edit', click() { delete elements['dictate-proposal']; draft = {value: 'original'}; }},
      {textContent: 'Discard transcript', click() { discarded++; draft = null; }},
    ] : [],
  };
  const run = runInNewContext(`input => (${exercisePan})(
    {...input, captureMs: 500}, ${previousCaptureSession})`,
  {document, performance, setTimeout: fn => fn(), __VROOLI_AUDIO_STREAM_DIAGNOSTIC__: diagnostic});
  const reject = {mode: 'rejected', expected: ''};
  const inputs = [reject, reject, {mode: 'edit', original: 'wrong', expected: 'edited'},
    {mode: 'edit', original: 'original', expected: 'wrong'}];
  for (const [index, input] of inputs.entries()) {
    const row = await run(input);
    assert.equal(row.sessionId, String(index + 1));
    assert.equal(row.outcome, input.mode === 'rejected' ? 'review' : 'edit');
    assert.equal(row.matched, false);
    assert.equal(row.approved, false);
    assert.equal(row.writeCount, 0);
    assert.equal(scorePan(row, input.mode, 'whisper-stt').failure, 'field delivery contract failed');
    assert.equal(discarded, index + 1);
  }
});

test('a requested speaker warning must be visible on the correct delivery path', () => {
  const verify = (record, mode, cause) => scorePan(record, mode, 'whisper-stt', cause);
  const reason = 'insufficient_speech';
  const row = {...reviewed, speakerPolicyCause: reason};
  assert.equal(verify(row, 'review', reason).passed, true);
  assert.equal(verify(reviewed, 'review', reason).passed, false);
  assert.equal(verify(row, 'review', 'verification_unavailable').passed, false);
  const rejected = {...row, outcome: 'rejected', writeCount: 0, approved: false, stopToReviewMs: null};
  assert.equal(verify(rejected, 'rejected', reason).passed, true);
  assert.equal(verify(rejected, 'rejected', 'speaker_mismatch').passed, false);
  assert.equal(verify({...rejected, stopToReviewMs: 40}, 'rejected', reason).passed, false);
});
