import assert from 'node:assert/strict';
import test from 'node:test';
import { scorePan } from './browser-pan-delivery.mjs';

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
