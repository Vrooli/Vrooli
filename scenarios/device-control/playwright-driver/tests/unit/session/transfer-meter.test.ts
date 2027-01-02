import { EventEmitter } from 'node:events';
import { monitorTransfers } from '../../../src/session/transfer-meter';
import { createMockContext } from '../../helpers';

it('accounts for known HTTP sizes while exposing failed and incomplete measurements', async () => {
  const events = new EventEmitter();
  const context = createMockContext();
  context.on.mockImplementation((event, listener) => {
    events.on(event, listener);
    return context;
  });
  const read = monitorTransfers(context);
  const request = {
    url: () => 'https://example.test',
    sizes: jest.fn()
      .mockRejectedValueOnce(new Error('unavailable'))
      .mockResolvedValueOnce({
        requestHeadersSize: 310, requestBodySize: 0,
        responseHeadersSize: 103, responseBodySize: -103,
      })
      .mockResolvedValueOnce({
        requestHeadersSize: 123, requestBodySize: 4,
        responseHeadersSize: 100, responseBodySize: -1,
      }),
  };
  events.emit('requestfailed', request);
  events.emit('requestfinished', { url: () => 'data:text/plain,local' });
  events.emit('requestfinished', request);
  events.emit('requestfinished', request);
  events.emit('requestfinished', request);
  const totals = { transfer_bytes: 640, transfer_errors: 2, transfer_failed: 1 };
  expect(await read()).toEqual(totals);
  expect(await read()).toEqual(totals);
});
