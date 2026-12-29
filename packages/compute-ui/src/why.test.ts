import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { FilesFactSchema, Gate, OperationSchema, RefusalDetailSchema, ReviewSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { describe, expect, it } from 'vitest';
import { explain, explainTask } from './apply.js';
import { createFormat } from './format.js';
import { filesWhy, operationWhy, reviewWhy } from './why.js';
import { ar } from './words/ar.js';
import { en } from './words/en.js';
import { ja } from './words/ja.js';

describe('a reason', () => {
  const parked = create(ReviewSchema, { gate: Gate.CANNOT, gateReason: 'This provider cannot keep a copy of a computer.', gateCode: 'cannot_park' });

  it('is said in the person’s language, and names who it is about', () => {
    for (const w of [en, ja, ar]) {
      expect(reviewWhy(create(ReviewSchema, { gateReason: 'as the server wrote it', gateCode: 'no_tasks_yet' }), w)).toBe(w.why.no_tasks_yet);
      expect(reviewWhy(parked, w, 'Polar')).toBe(w.why.cannot_park('Polar'));
      expect(reviewWhy(parked, w, 'Polar')).toContain('Polar');
    }
  });

  it('without words here is shown as the server wrote it', () => {
    for (const code of ['', 'from_a_newer_server', 'toString']) {
      expect(reviewWhy(create(ReviewSchema, { gateReason: 'Something new.', gateCode: code }), ja)).toBe('Something new.');
    }
  });

  it('keeps what the provider itself said', () => {
    const refused = create(OperationSchema, { reason: 'The provider refused: No such region.', reasonCode: 'provider_refused', reasonDetail: 'No such region.' });
    expect(operationWhy(refused, ja, 'Polar')).toBe(`${ja.why.provider_refused('Polar')} No such region.`);
  });

  it('comes with a press that was refused', () => {
    const error = new ConnectError('this is not on', Code.FailedPrecondition, undefined, [{ desc: RefusalDetailSchema, value: { code: 'not_on' } }]);
    expect(explain(error, ar)).toBe(ar.why.not_on);
    expect(explain(new ConnectError('this is not on', Code.FailedPrecondition), ar)).toBe('This is not on');
  });

  it('that System Monitor gave for a press on a task is shown, not blamed on Compute Manager', () => {
    const away = new ConnectError('Attic has only just stopped answering. Try again in a minute', Code.Unavailable);
    expect(explainTask(away, en)).toBe('Attic has only just stopped answering. Try again in a minute');
    expect(explainTask(new ConnectError('HTTP 503', Code.Unavailable), en)).toBe(en.common.monitorSilent);
    expect(explainTask(new ConnectError('this is not on', Code.FailedPrecondition), en)).toBe('This is not on');
  });

  it('on a receipt says how old the copy is and what went wrong', () => {
    const f = createFormat({ locale: 'en-US', timeZone: 'UTC', now: () => new Date('2026-03-10T12:00:00Z'), words: en });
    const files = create(FilesFactSchema, { state: 'copied', place: 'Tower', reason: 'as the server wrote it', reasonCode: 'older_copy', causeCode: 'not_done_in_time', madeAt: { seconds: BigInt(Date.UTC(2026, 2, 10, 9) / 1000), nanos: 0 } });
    expect(filesWhy(files, { f, w: en })).toBe(`${en.why.older_copy(f.when({ seconds: BigInt(Date.UTC(2026, 2, 10, 9) / 1000), nanos: 0 } as never))} ${en.why.not_done_in_time}`);
    expect(filesWhy({ ...files, causeCode: 'from_a_newer_server' }, { f, w: en })).toBe('as the server wrote it');
  });
});
