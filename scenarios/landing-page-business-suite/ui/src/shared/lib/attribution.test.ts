import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getAttributionContext, getSessionId, getVisitorId } from './attribution';

beforeEach(() => { sessionStorage.clear(); localStorage.clear(); window.history.replaceState({}, '', '/?utm_source=ad&utm_campaign=launch'); });

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('attribution', () => {
  const tagged = '/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=launch&utm_content=pl_0123456789abcdef';

  it('preserves an opaque placement across sign-in and checkout, without referrer paths or query strings', () => {
    window.history.replaceState({}, '', tagged + '#web');
    vi.spyOn(document, 'referrer', 'get').mockReturnValue('https://example.test/private?email=hidden');
    const first = getAttributionContext('control');
    expect(first).toMatchObject({ utm_content: 'pl_0123456789abcdef', landing_path: '/apps/aquila', referrer: 'https://example.test' });
    for (const path of ['/auth/login', '/download#aquila', '/checkout?price=fixture', '/thank-you?session=fixture']) {
      window.history.replaceState({}, '', path);
      expect(getAttributionContext('control')).toEqual(first);
    }
  });

  it('preserves a direct first touch even when an ad is visited later', () => {
    window.history.replaceState({}, '', '/');
    getAttributionContext('control');
    window.history.replaceState({}, '', tagged);
    expect(getAttributionContext('control')).toMatchObject({ utm_content: '', landing_path: '/' });
  });

  it.each(['utm_source', 'utm_medium', 'utm_campaign', 'utm_content'])('rejects duplicated %s', name => {
    window.history.replaceState({}, '', tagged + '&' + name + '=another');
    expect(getAttributionContext('control')).toMatchObject({ utm_content: '', utm_source: '', utm_medium: '', utm_campaign: '' });
  });

  it.each(['cm-97', 'pl_bad', 'pl_0123456789abcdef%0A', 'pl_' + 'x'.repeat(65)])('refuses invalid placement %s', key => {
    window.history.replaceState({}, '', '/?utm_content=' + key);
    expect(getAttributionContext('control').utm_content).toBe('');
  });

  it.each([{ globalPrivacyControl: true }, { doNotTrack: '1' }])('honors tracking preferences without blocking checkout', value => {
    vi.stubGlobal('navigator', value);
    window.history.replaceState({}, '', tagged);
    expect(getAttributionContext('control')).toMatchObject({ visitor_id: '', session_id: '', utm_content: '', landing_path: '' });
    expect(sessionStorage).toHaveLength(0);
    expect(localStorage).toHaveLength(0);
  });

  it('keeps session identity and first-touch campaign stable', () => {
    const first = getAttributionContext('control');
    window.history.replaceState({}, '', '/pricing?utm_source=other');
    const second = getAttributionContext('variant-a');
    expect(getSessionId()).toBe(first.session_id);
    expect(second.utm_source).toBe('ad');
    expect(second.utm_campaign).toBe('launch');
    expect(second.variant_slug).toBe('variant-a');
  });

  it('keeps the visitor id stable and accepts a server bootstrap id', () => {
    expect(getVisitorId()).toBe(getVisitorId());
    expect(getAttributionContext('control', 'server_visitor').visitor_id).toBe('server_visitor');
  });

  it('falls back to memory when session storage is unavailable', async () => {
    vi.resetModules();
    const { getAttributionContext } = await import('./attribution');
    window.history.replaceState({}, '', tagged);
    vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => { throw new Error('blocked'); });
    const first = getAttributionContext('control');
    window.history.replaceState({}, '', '/checkout');
    const second = getAttributionContext('control');
    expect(second.utm_content).toBe('pl_0123456789abcdef');
    expect(first.session_id).toBe(second.session_id);
    expect(first.visitor_id).toBeTruthy();
  });
});
