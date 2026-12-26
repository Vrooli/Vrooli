import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applicationErrorCode, createRequestAudit } from './request-audit.mjs';

test('application errors in successful HTTP envelopes remain failures without retaining payloads', () => {
  assert.equal(applicationErrorCode('{"error":{"code":"unavailable","message":"private detail"}}'), 'unavailable');
  assert.equal(applicationErrorCode('{"error":"not a structured API error"}'), undefined);
  assert.equal(applicationErrorCode('{bad json'), undefined);

  const entries = [];
  const request = {};
  const audit = createRequestAudit(entries);
  const entry = audit.begin(request, { path: '/metrics', result: 'fixture' });
  audit.response(request, 200, '{"error":{"code":"unavailable","message":"private detail"}}');
  assert.equal(entry.status, 200);
  assert.equal(entry.applicationError, 'unavailable');
  assert.equal(JSON.stringify(entry).includes('private detail'), false);
});

test('same-URL responses stay bound to their originating request when completion order changes', () => {
  const entries = [];
  const audit = createRequestAudit(entries);
  const first = {};
  const second = {};
  const firstEntry = audit.begin(first, { url: '/metrics', method: 'POST', result: 'fixture' });
  const secondEntry = audit.begin(second, { url: '/metrics', method: 'POST', result: 'fixture' });

  audit.response(second, 200);
  audit.response(first, 503);

  assert.deepEqual(entries, [firstEntry, secondEntry]);
  assert.equal(firstEntry.status, 503);
  assert.equal(secondEntry.status, 200);
});

test('request failures attach to the matching entry without borrowing another response', () => {
  const entries = [];
  const audit = createRequestAudit(entries);
  const failed = {};
  const succeeded = {};
  const failedEntry = audit.begin(failed, { url: '/metrics', result: 'fixture' });
  const succeededEntry = audit.begin(succeeded, { url: '/metrics', result: 'fixture' });

  audit.failure(failed, 'net::ERR_CONNECTION_RESET');
  audit.response(succeeded, 200);

  assert.equal(failedEntry.error, 'net::ERR_CONNECTION_RESET');
  assert.equal(failedEntry.status, undefined);
  assert.equal(succeededEntry.error, undefined);
  assert.equal(succeededEntry.status, 200);
});

test('late response events for untracked requests do not corrupt the audit', () => {
  const entries = [];
  const audit = createRequestAudit(entries);
  audit.response({}, 500);
  audit.failure({}, 'late event');
  assert.deepEqual(entries, []);
});
