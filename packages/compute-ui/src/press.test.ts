import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CannotRemember, openPresses, sendOnce } from './press.js';

afterEach(() => {
  vi.restoreAllMocks();
  sessionStorage.clear();
});

const failWith = (code: Code) => () => Promise.reject(new ConnectError('no', code));

/** The key each send used. */
async function send(subject: string, answer: () => Promise<unknown>): Promise<string> {
  let used = '';
  await sendOnce(subject, key => {
    used = key;
    return answer();
  }).catch(() => undefined);
  return used;
}

describe('a press', () => {
  it('keeps its key while nobody knows what became of it', async () => {
    const first = await send('rent:', failWith(Code.Unavailable));
    expect(openPresses().map(p => p.key)).toEqual([first]);
    expect(await send('rent:', failWith(Code.Unavailable))).toBe(first);
    expect(await send('rent:', () => Promise.resolve('done'))).toBe(first);
    expect(openPresses()).toEqual([]);
  });

  it('gets a new key once the earlier one was answered', async () => {
    const first = await send('rent:', () => Promise.resolve('done'));
    expect(await send('rent:', () => Promise.resolve('done'))).not.toBe(first);
  });

  it('works from another device at home, where plain http leaves out randomUUID', async () => {
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) });
    try {
      const first = await send('rent:', () => Promise.resolve('done'));
      expect(first).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
      expect(await send('rent:', () => Promise.resolve('done'))).not.toBe(first);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('lets go of its key when the server looked and said no', async () => {
    await send('rent:', failWith(Code.FailedPrecondition));
    expect(openPresses()).toEqual([]);
  });

  it('keeps an unanswered key when a later try is only turned away at the door', async () => {
    const first = await send('rent:', failWith(Code.Unavailable));
    await send('rent:', failWith(Code.Unauthenticated));
    expect(openPresses().map(p => p.key)).toEqual([first]);
  });

  it('keeps presses about different things apart', async () => {
    const one = await send('endNow:a', failWith(Code.Unavailable));
    const two = await send('endNow:b', failWith(Code.Unavailable));
    expect(one).not.toBe(two);
  });

  it('sends nothing when the browser can’t remember it', async () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('full'); });
    const call = vi.fn();
    await expect(sendOnce('rent:', call)).rejects.toBeInstanceOf(CannotRemember);
    expect(call).not.toHaveBeenCalled();
  });
});
