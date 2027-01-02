import type { Page } from 'playwright-core';
import { clickWithPosition } from '../../../src/session/journey-input';

describe('optional contact observer', () => {
  afterEach(() => {
    jest.useRealTimers();
  });
  it('late attachment cannot delay input or start observing another turn', async () => {
    jest.useFakeTimers();
    let resolveWorld!: (world: { executionContextId: number }) => void;
    const world = new Promise<{ executionContextId: number }>((resolve) => {
      resolveWorld = resolve;
    });
    const send = jest.fn(async (method: string) => {
      if (method === 'Page.getFrameTree') return { frameTree: { frame: { id: 'main' } } };
      if (method === 'Page.createIsolatedWorld') return world;
      throw new Error('unexpected observer operation');
    });
    const page = { context: () => ({ newCDPSession: async () => ({ send }) }) } as unknown as Page;
    const perform = jest.fn(async () => {});
    const attempt = clickWithPosition(page, perform);
    await jest.advanceTimersByTimeAsync(60);
    await expect(attempt).resolves.toBeUndefined();
    expect(perform).toHaveBeenCalledTimes(1);
    resolveWorld({ executionContextId: 1 });
    await jest.advanceTimersByTimeAsync(0);
    expect(send.mock.calls.map(([method]) => method)).toEqual([
      'Page.getFrameTree',
      'Page.createIsolatedWorld',
    ]);
  });
});
