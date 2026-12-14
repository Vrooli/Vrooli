import { JourneyDiagnostics, waitForUsefulState } from '../journeys/diagnostics';

describe('privacy-safe journey diagnostics', () => {
  it('captures scoped HTTP, request, page and console failures without retaining URLs or messages', () => {
    const diagnostics = new JourneyDiagnostics('J26', ['https://bas.test']);
    diagnostics.observeRequestFailure(
      'https://bas.test/path?token=secret',
      'xhr',
      'net::ERR_CONNECTION_RESET'
    );
    diagnostics.observeResponse('https://bas.test/api?private=yes', 'fetch', 503);
    diagnostics.observePageError('https://bas.test/workspace');
    diagnostics.observeConsoleError('https://bas.test/workspace');
    diagnostics.observePageError('https://public.test/challenge');
    diagnostics.observeConsoleError('https://public.test/challenge');
    diagnostics.observeResponse('https://public.test/private?q=secret', 'document', 500);

    expect(diagnostics.snapshot()).toEqual([
      { kind: 'request-failed', resource: 'xhr', failure: 'network' },
      { kind: 'http-error', resource: 'fetch', status: 503 },
      { kind: 'page-error' },
      { kind: 'console-error' },
    ]);
    expect(() => diagnostics.assertClean()).toThrow('J26 first-party diagnostics failed');
    expect(() => diagnostics.assertClean()).toThrow(/503/);
    expect(JSON.stringify(diagnostics.snapshot())).not.toMatch(/secret|private|bas\.test/);
  });

  it('allows only an explicitly scoped intentional abort', () => {
    const diagnostics = new JourneyDiagnostics(
      'J28',
      ['https://bas.test'],
      [{ kind: 'request-failed', resource: 'document', failure: 'aborted' }]
    );
    diagnostics.observeRequestFailure('https://bas.test/route', 'document', 'net::ERR_ABORTED');
    diagnostics.assertClean();

    const unexpected = new JourneyDiagnostics(
      'J28',
      ['https://bas.test'],
      [{ kind: 'request-failed', resource: 'document', failure: 'aborted' }]
    );
    unexpected.observeRequestFailure('https://bas.test/api', 'xhr', 'net::ERR_ABORTED');
    expect(() => unexpected.assertClean()).toThrow('request-failed:xhr:aborted');
  });

  it('uses a monotonic budget and reports a bounded timeout without observed values', async () => {
    let time = 10;
    const onTimeout = jest.fn();
    await expect(
      waitForUsefulState(
        () => Promise.resolve({ secret: 'private payload' }),
        () => false,
        'execution result',
        {
          budgetMs: 25,
          intervalMs: 10,
          now: () => time,
          pause: (ms) => {
            time += ms;
            return Promise.resolve();
          },
          onTimeout,
        }
      )
    ).rejects.toThrow('Timed out waiting for execution result within 25 ms');
    expect(onTimeout).toHaveBeenCalledTimes(1);
    expect(time).toBe(35);
  });

  it('rejects a useful value when the read itself completes after the deadline', async () => {
    let time = 0;
    await expect(
      waitForUsefulState(
        () => {
          time = 26;
          return Promise.resolve('ready');
        },
        (value) => value === 'ready',
        'late state',
        { budgetMs: 25, now: () => time, pause: () => Promise.resolve() }
      )
    ).rejects.toThrow('Timed out waiting for late state within 25 ms');
  });

  it('returns the first useful state before the deadline', async () => {
    let reads = 0;
    await expect(
      waitForUsefulState(
        () => Promise.resolve(++reads),
        (value) => value === 3,
        'workspace ready',
        { budgetMs: 100, now: () => reads, pause: () => Promise.resolve() }
      )
    ).resolves.toBe(3);
  });
});
