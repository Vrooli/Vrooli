import { createLogger, createNoOpLogger, logger, setLogger } from '../../../src/utils/logger';

describe('sidecar operational logs', () => {
  afterEach(() => setLogger(createNoOpLogger()));

  it.each(['json', 'text'] as const)('keeps diagnostics out of %s output', format => {
    const lines: string[] = [];
    setLogger(createLogger({ logging: { level: 'info', format } }, line => lines.push(line)));
    const context = {
      message: 'page.goto: https://private.test/?code=private', errorCode: 'INTERNAL_ERROR',
      sessionId: 'private-session', leaseId: 'private-lease', statusCode: 503, retryable: false,
      browser: { cookies: ['private'] }, stack: 'private', password: 847392,
      headers: { Authorization: 'private' }, error: new Error('private'),
    };
    logger.debug('debug event', context);
    logger.error('request: failed', context);
    logger.warn('https://example.org/?code=private', context);
    logger.info('line break\nprivate');
    expect(lines).toHaveLength(3);
    expect(lines.join('')).not.toMatch(/private|847392|debug event/);
    expect(lines[0]).toContain('request: failed');
    expect(lines[0]).toContain('503');
    expect(lines[0]).toContain('INTERNAL_ERROR');
    if (format === 'json') {
      expect(JSON.parse(lines[0])).toMatchObject({
        level: 'error', retryable: false, session: expect.stringMatching(/^[0-9a-f]{16}$/),
      });
      expect(JSON.parse(lines[0]).session).toEqual(JSON.parse(lines[1]).session);
    }
  });

  it('does not serialize arbitrary metadata', () => {
    const out = jest.fn();
    const metadata: Record<string, unknown> = { durationMs: 31 };
    metadata.cycle = metadata;
    metadata.toJSON = () => { throw new Error('must not serialize'); };
    createLogger({ logging: { level: 'debug', format: 'json' } }, out).debug('frame', metadata);
    expect(JSON.parse(out.mock.calls[0][0])).toMatchObject({ message: 'frame', durationMs: 31 });
  });
});
