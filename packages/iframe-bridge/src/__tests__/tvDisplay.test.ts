import { describe, it, expect, afterEach } from 'vitest';
import {
  initTvDisplay,
  resolveDisplayMode,
  DISPLAY_ATTRIBUTE,
  TV_DISPLAY_VALUE,
  TV_DISPLAY_CSS,
} from '../tvDisplay.js';

function tvStyle(): HTMLStyleElement | null {
  return document.querySelector('style[data-tv-display-styles]');
}

describe('tvDisplay', () => {
  afterEach(() => {
    document.documentElement.removeAttribute(DISPLAY_ATTRIBUTE);
    tvStyle()?.remove();
    document.body.innerHTML = '';
  });

  describe('resolveDisplayMode', () => {
    it('defaults to desktop with no signal', () => {
      expect(resolveDisplayMode({}, '')).toBe('desktop');
    });

    it('reads ?display=tv and ?tv=1', () => {
      expect(resolveDisplayMode({}, '?display=tv')).toBe('tv');
      expect(resolveDisplayMode({}, '?tv=1')).toBe('tv');
      expect(resolveDisplayMode({}, '?display=television')).toBe('tv');
    });

    it('an explicit mode wins over the URL', () => {
      expect(resolveDisplayMode({ mode: 'desktop' }, '?display=tv')).toBe('desktop');
    });

    it('reads a television user agent when no URL signal is present', () => {
      const original = Object.getOwnPropertyDescriptor(window.navigator, 'userAgent');
      const setUa = (ua: string) =>
        Object.defineProperty(window.navigator, 'userAgent', { value: ua, configurable: true });
      try {
        setUa('Mozilla/5.0 (Linux; Android 11; SmartTV 4K Build/RTT2.220118.001; wv) AppleWebKit/537.36');
        expect(resolveDisplayMode({}, '')).toBe('tv');
        setUa('Mozilla/5.0 (Linux; Android 12; Chromecast Google TV) AppleWebKit/537.36');
        expect(resolveDisplayMode({}, '')).toBe('tv');
        setUa('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/120 Safari/537.36');
        expect(resolveDisplayMode({}, '')).toBe('desktop');
      } finally {
        if (original) Object.defineProperty(window.navigator, 'userAgent', original);
      }
    });

    it('an explicit desktop URL signal wins over a television user agent', () => {
      const original = Object.getOwnPropertyDescriptor(window.navigator, 'userAgent');
      try {
        Object.defineProperty(window.navigator, 'userAgent', { value: 'SmartTV 4K Build/RTT2; wv', configurable: true });
        expect(resolveDisplayMode({}, '?display=desktop')).toBe('desktop');
      } finally {
        if (original) Object.defineProperty(window.navigator, 'userAgent', original);
      }
    });
  });

  describe('initTvDisplay', () => {
    it('is a no-op on desktop', () => {
      const controller = initTvDisplay({ documentElement: document.documentElement });
      expect(controller.isTv()).toBe(false);
      expect(document.documentElement.hasAttribute(DISPLAY_ATTRIBUTE)).toBe(false);
      expect(tvStyle()).toBeNull();
      controller.dispose();
    });

    it('sets the attribute and injects the scale in tv mode', () => {
      const controller = initTvDisplay({ mode: 'tv', documentElement: document.documentElement });
      expect(controller.isTv()).toBe(true);
      expect(document.documentElement.getAttribute(DISPLAY_ATTRIBUTE)).toBe(TV_DISPLAY_VALUE);
      expect(tvStyle()?.textContent).toContain('[data-display="tv"]');
      controller.dispose();
    });

    it('reacts to a host display-mode message', () => {
      const controller = initTvDisplay({ documentElement: document.documentElement });
      expect(controller.isTv()).toBe(false);

      window.dispatchEvent(
        new MessageEvent('message', { data: { v: 1, t: 'DISPLAY', mode: 'tv' } }),
      );
      expect(controller.isTv()).toBe(true);
      expect(document.documentElement.getAttribute(DISPLAY_ATTRIBUTE)).toBe(TV_DISPLAY_VALUE);

      window.dispatchEvent(
        new MessageEvent('message', { data: { v: 1, t: 'DISPLAY', mode: 'desktop' } }),
      );
      expect(controller.isTv()).toBe(false);
      expect(document.documentElement.hasAttribute(DISPLAY_ATTRIBUTE)).toBe(false);

      controller.dispose();
    });

    it('dispose removes the attribute and injected style', () => {
      const controller = initTvDisplay({ mode: 'tv', documentElement: document.documentElement });
      expect(tvStyle()).not.toBeNull();
      controller.dispose();
      expect(document.documentElement.hasAttribute(DISPLAY_ATTRIBUTE)).toBe(false);
      expect(tvStyle()).toBeNull();
    });
  });

  it('exposes a scale keyed on the display attribute', () => {
    expect(TV_DISPLAY_CSS).toContain('[data-display="tv"]');
    expect(TV_DISPLAY_CSS).toContain('--text-body-size');
    expect(TV_DISPLAY_CSS).toContain('--touch-target');
  });
});
