import { PlaywrightBlocker } from '@ghostery/adblocker-playwright';
import { applyAdBlocking } from '../../../src/browser-profile/ad-blocker';
import { createMockContext, createMockPage } from '../../helpers/playwright-mocks';

describe('ad blocker availability', () => {
  afterEach(() => {
    jest.restoreAllMocks();
    jest.useRealTimers();
  });

  it('admits concurrent contexts on timeout and reuses a successful retry', async () => {
    jest.useFakeTimers();
    const fetchFilter = jest.spyOn(globalThis, 'fetch').mockImplementation(async () => {
      return new Promise<Response>(() => {});
    });
    const load = jest.spyOn(PlaywrightBlocker, 'fromPrebuiltAdsOnly');
    const first = createMockContext();
    const second = createMockContext();

    expect(load).not.toHaveBeenCalled();
    const pending = Promise.all([
      applyAdBlocking(first, 'ads_only'),
      applyAdBlocking(second, 'ads_only'),
    ]);
    expect(load).toHaveBeenCalledTimes(1);
    await jest.advanceTimersByTimeAsync(2_000);
    await expect(pending).resolves.toEqual([false, false]);
    expect(fetchFilter.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
    expect(first.on).not.toHaveBeenCalled();
    expect(second.on).not.toHaveBeenCalled();
    await expect(applyAdBlocking(createMockContext(), 'ads_only')).resolves.toBe(false);
    expect(load).toHaveBeenCalledTimes(1);

    const blocker = PlaywrightBlocker.parse('||ads.example.test^');
    const enable = jest.spyOn(blocker, 'enableBlockingInPage');
    load.mockResolvedValueOnce(blocker);
    await jest.advanceTimersByTimeAsync(30_000);
    const page = createMockPage({ route: jest.fn().mockResolvedValue(undefined) });
    page.url.mockReturnValue('https://example.test/');
    const recovered = createMockContext();
    recovered.pages.mockReturnValue([page]);
    await expect(applyAdBlocking(recovered, 'ads_only')).resolves.toBe(true);
    const target = enable.mock.calls[0]?.[0];
    if (!target) throw new Error('Expected a live blocker target');
    expect(target).toBe(page);
    expect(blocker.isBlockingEnabled(target)).toBe(true);
    expect(recovered.on).toHaveBeenCalledWith('page', expect.any(Function));
    await expect(applyAdBlocking(createMockContext(), 'ads_only')).resolves.toBe(true);
    expect(load).toHaveBeenCalledTimes(2);
  });

  it('keeps a failed HTTP response out of the tracking filter cache', async () => {
    jest.useFakeTimers();
    jest.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('unavailable', { status: 503 }));
    const load = jest.spyOn(PlaywrightBlocker, 'fromPrebuiltAdsAndTracking');
    const context = createMockContext();
    const ready = applyAdBlocking(context, 'ads_and_tracking');

    await jest.advanceTimersByTimeAsync(2_000);
    await expect(ready).resolves.toBe(false);
    expect(load).toHaveBeenCalledTimes(1);
    expect(context.on).not.toHaveBeenCalled();
  });
});
