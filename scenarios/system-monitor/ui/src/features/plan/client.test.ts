import { afterEach, expect, it, vi } from 'vitest';
import { currentClients } from './client';

afterEach(() => { vi.unstubAllGlobals(); });

it('asks for names in the language of the page, in the person’s own form of it', async () => {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['ja-JP', 'en-GB']);
  const fetched = vi.fn<typeof fetch>(() => Promise.resolve(Response.json({ placements: [] })));
  vi.stubGlobal('fetch', fetched);
  await currentClients().tasks.findPlaces({});
  expect(new Headers(fetched.mock.calls[0]?.[1]?.headers).get('Accept-Language')).toBe('en-GB');
});
